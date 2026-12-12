package qontak

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// APIError is a response from Qontak with a status outside 2xx.
type APIError struct {
	// StatusCode is the HTTP status.
	StatusCode int
	// Message is Qontak's explanation, when the body carried one.
	Message string
	// RequestID is the x-request-id header, for Qontak support.
	RequestID string
	// RetryAfter is the wait the response asked for, zero if none.
	RetryAfter time.Duration
	// Body is the start of the response body, at most 2 KiB.
	Body string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.StatusCode)
	}
	if e.RequestID != "" {
		return fmt.Sprintf("qontak: %d %s (request %s)", e.StatusCode, msg, e.RequestID)
	}
	return fmt.Sprintf("qontak: %d %s", e.StatusCode, msg)
}

// Temporary reports whether the same request may succeed later: rate
// limits, timeouts and server errors.
func (e *APIError) Temporary() bool {
	switch {
	case e.StatusCode == http.StatusTooManyRequests,
		e.StatusCode == http.StatusRequestTimeout,
		e.StatusCode >= 500:
		return true
	}
	return false
}

// Unauthorized reports whether the credentials or their scopes were refused.
func (e *APIError) Unauthorized() bool {
	return e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden
}

// IsTemporary reports whether err is an APIError that may pass, or a
// transport failure (which, for a send, leaves the outcome unknown).
func IsTemporary(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Temporary()
	}
	return err != nil
}

const maxErrorBody = 2 << 10

func newAPIError(resp *http.Response, body []byte) *APIError {
	e := &APIError{
		StatusCode: resp.StatusCode,
		RequestID:  resp.Header.Get("X-Request-Id"),
		RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After")),
	}
	if len(body) > maxErrorBody {
		e.Body = string(body[:maxErrorBody])
	} else {
		e.Body = string(body)
	}
	e.Message = errorMessage(body)
	return e
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

// errorMessage pulls a human message out of the shapes Qontak and the
// gateway answer with: {"message": ...}, {"error": "..."},
// {"error": {"messages": [...]}} and {"errors": [...]}.
func errorMessage(body []byte) string {
	var v struct {
		Message string          `json:"message"`
		Error   json.RawMessage `json:"error"`
		Errors  json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	if v.Message != "" {
		return v.Message
	}
	if m := rawMessage(v.Error); m != "" {
		return m
	}
	return rawMessage(v.Errors)
}

func rawMessage(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			if m := rawMessage(item); m != "" {
				parts = append(parts, m)
			}
		}
		return strings.Join(parts, "; ")
	}
	var obj struct {
		Message  string          `json:"message"`
		Messages json.RawMessage `json:"messages"`
		Title    string          `json:"title"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if obj.Message != "" {
			return obj.Message
		}
		if m := rawMessage(obj.Messages); m != "" {
			return m
		}
		return obj.Title
	}
	return ""
}
