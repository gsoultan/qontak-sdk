// Package qontaktest is a fake Qontak API for tests. It checks every
// request's HMAC signature, keeps what was sent, answers like Qontak does,
// and can be told to fail a route.
package qontaktest

import (
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	qontak "github.com/gsoultan/qontak-sdk"
)

// Credentials the fake server accepts.
const (
	ClientID     = "test-client"
	ClientSecret = "test-secret"
)

// IntegrationID and TemplateID name the integration and template the
// server starts with.
const (
	IntegrationID = "c3370195-3451-4645-99a1-578c47b24d41"
	TemplateID    = "cf7a16bd-e84f-4f72-8cce-70934edfc585"
)

// Failure is a scripted error answer.
type Failure struct {
	Status int
	Body   string
	// Times is how many requests it answers; 0 means one.
	Times int
}

// Request is one request the server took, signature checked.
type Request struct {
	Method string
	Path   string
	Query  string
	// JSON is the body of a JSON request.
	JSON json.RawMessage
	// Form holds a multipart request's fields; Files its files' contents.
	Form  map[string]string
	Files map[string][]byte
}

// Server is the fake API. Its fields may be changed between requests under
// Lock and Unlock.
type Server struct {
	*httptest.Server

	mu           sync.Mutex
	Integrations []qontak.Integration
	Templates    []qontak.Template
	ContactLists map[string]qontak.ContactList
	Broadcasts   map[string]qontak.Broadcast
	Logs         map[string][]qontak.BroadcastLogEntry
	Rooms        map[string]qontak.Room
	Webhooks     map[string]any
	requests     []Request
	failures     map[string]*Failure
	seq          int
	// ContactListDone makes a new contact list finish at once.
	ContactListDone bool
}

// New starts a fake server with one WhatsApp integration and one approved
// template. Close it when done.
func New() *Server {
	s := &Server{
		ContactLists:    map[string]qontak.ContactList{},
		Broadcasts:      map[string]qontak.Broadcast{},
		Logs:            map[string][]qontak.BroadcastLogEntry{},
		Rooms:           map[string]qontak.Room{},
		Webhooks:        map[string]any{},
		failures:        map[string]*Failure{},
		ContactListDone: true,
	}
	in := qontak.Integration{ID: IntegrationID, TargetChannel: qontak.ChannelWhatsApp, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	in.Settings.AccountName = "Test Account"
	in.Settings.ServerWaID = "6281100000000"
	s.Integrations = []qontak.Integration{in}
	s.Templates = []qontak.Template{{
		ID: TemplateID, Name: "invoice_ready", Language: "id", Status: qontak.TemplateApproved,
		Category: "UTILITY", Body: "Hi {{1}}, your invoice {{2}} is ready.",
	}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Client returns a client for the server.
func (s *Server) Client(opts ...qontak.Option) *qontak.Client {
	all := append([]qontak.Option{qontak.WithBaseURL(s.URL), qontak.WithInsecureHTTP()}, opts...)
	c, err := qontak.New(ClientID, ClientSecret, all...)
	if err != nil {
		panic(err)
	}
	return c
}

// Lock and Unlock guard the exported fields.
func (s *Server) Lock()   { s.mu.Lock() }
func (s *Server) Unlock() { s.mu.Unlock() }

// Fail makes the route "METHOD /path" (the path after /qontak/chat/v1,
// with {id} for an ID) answer f.
func (s *Server) Fail(route string, f Failure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.Times == 0 {
		f.Times = 1
	}
	s.failures[route] = &f
}

// Requests returns the requests taken so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// RequestsTo returns the requests to one route, "METHOD /path".
func (s *Server) RequestsTo(route string) []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Method+" "+routeOf(r.Path) == route {
			out = append(out, r)
		}
	}
	return out
}

// AddRoom adds a room the server knows.
func (s *Server) AddRoom(r qontak.Room) {
	s.mu.Lock()
	s.Rooms[r.ID] = r
	s.mu.Unlock()
}

const prefix = "/qontak/chat/v1"

// routeOf replaces IDs in a path with {id}.
func routeOf(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	for i, p := range parts {
		if len(p) >= 8 && strings.Contains(p, "-") {
			parts[i] = "{id}"
		}
	}
	return strings.Join(parts, "/")
}

func (s *Server) nextID() string {
	s.seq++
	return fmt.Sprintf("id-%08d-0000-4000-8000-000000000000", s.seq)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, prefix) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if !s.verify(r) {
		writeErr(w, http.StatusUnauthorized, "HMAC signature cannot be verified")
		return
	}
	req, err := record(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, req)
	route := r.Method + " " + routeOf(r.URL.Path)
	if f := s.failures[route]; f != nil {
		f.Times--
		if f.Times <= 0 {
			delete(s.failures, route)
		}
		w.Header().Set("Content-Type", "application/json")
		if f.Status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "1")
		}
		w.WriteHeader(f.Status)
		_, _ = io.WriteString(w, f.Body)
		return
	}
	s.route(w, r, req)
}

func (s *Server) verify(r *http.Request) bool {
	date := r.Header.Get("Date")
	t, err := http.ParseTime(date)
	if err != nil || time.Since(t).Abs() > 5*time.Minute {
		return false
	}
	want := qontak.NewSigner(ClientID, ClientSecret).Authorization(date, r.Method, r.URL.RequestURI())
	return hmac.Equal([]byte(r.Header.Get("Authorization")), []byte(want))
}

func record(r *http.Request) (Request, error) {
	req := Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery}
	ct := r.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(ct, "application/json"):
		b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			return req, err
		}
		if !json.Valid(b) {
			return req, fmt.Errorf("invalid JSON")
		}
		req.JSON = b
	case strings.HasPrefix(ct, "multipart/form-data"):
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return req, err
		}
		req.Form = map[string]string{}
		for k, v := range r.MultipartForm.Value {
			req.Form[k] = v[0]
		}
		req.Files = map[string][]byte{}
		for k, fhs := range r.MultipartForm.File {
			f, err := fhs[0].Open()
			if err != nil {
				return req, err
			}
			b, err := io.ReadAll(f)
			f.Close()
			if err != nil {
				return req, err
			}
			req.Files[k] = b
		}
	}
	return req, nil
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "error": map[string]any{"code": status, "messages": []string{msg}}})
}

func writeData(w http.ResponseWriter, status int, data any, total int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", "fake-request")
	w.WriteHeader(status)
	body := map[string]any{"status": "success", "data": data}
	if total >= 0 {
		body["meta"] = map[string]any{"pagination": map[string]any{"offset": 1, "limit": total, "total": total}}
	}
	_ = json.NewEncoder(w).Encode(body)
}
