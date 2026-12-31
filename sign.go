package qontak

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"hash"
	"net/http"
	"sync"
	"time"
)

// Signer makes Mekari HMAC Authorization headers. The signature is an
// HMAC-SHA256, keyed with the client secret, over two lines:
//
//	date: <the Date header>
//	<METHOD> <path and query> HTTP/1.1
//
// and the header is
//
//	hmac username="<client id>", algorithm="hmac-sha256", headers="date request-line", signature="<base64>"
//
// A Signer is safe for concurrent use.
type Signer struct {
	clientID string
	pool     sync.Pool
}

// NewSigner builds a signer for one set of credentials.
func NewSigner(clientID, clientSecret string) *Signer {
	key := []byte(clientSecret)
	s := &Signer{clientID: clientID}
	s.pool.New = func() any { return hmac.New(sha256.New, key) }
	return s
}

// FormatDate formats t as the Date header wants it (RFC 7231, GMT).
func FormatDate(t time.Time) string { return t.UTC().Format(http.TimeFormat) }

// Signature returns the base64 signature for a date header value, a method
// and a request target (the path with its query, as it is sent).
func (s *Signer) Signature(date, method, target string) string {
	h := s.pool.Get().(hash.Hash)
	h.Reset()
	buf := make([]byte, 0, 64+len(date)+len(method)+len(target))
	buf = append(buf, "date: "...)
	buf = append(buf, date...)
	buf = append(buf, '\n')
	buf = append(buf, method...)
	buf = append(buf, ' ')
	buf = append(buf, target...)
	buf = append(buf, " HTTP/1.1"...)
	h.Write(buf)
	sum := h.Sum(nil)
	s.pool.Put(h)
	return base64.StdEncoding.EncodeToString(sum)
}

// Authorization returns the Authorization header value.
func (s *Signer) Authorization(date, method, target string) string {
	return `hmac username="` + s.clientID + `", algorithm="hmac-sha256", headers="date request-line", signature="` +
		s.Signature(date, method, target) + `"`
}

// Digest returns the Digest header Mekari wants on POST, PUT, PATCH and
// DELETE requests: "SHA-256=" and the base64 SHA-256 of the body.
func Digest(body []byte) string {
	sum := sha256.Sum256(body)
	return "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
}

// Sign sets the Date and Authorization headers on r, dated now.
func (s *Signer) Sign(r *http.Request, now time.Time) {
	date := FormatDate(now)
	r.Header.Set("Date", date)
	r.Header.Set("Authorization", s.Authorization(date, r.Method, r.URL.RequestURI()))
}
