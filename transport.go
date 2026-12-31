package qontak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Pagination is the meta.pagination block of a list response.
type Pagination struct {
	Cursor struct {
		Next string `json:"next"`
		Prev string `json:"prev"`
	} `json:"cursor"`
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
	Total  int `json:"total"`
}

// Page is one page of a list.
type Page[T any] struct {
	Items      []T
	Pagination Pagination
}

// ListParams pages through a list. Zero values are left out.
type ListParams struct {
	Offset int
	Limit  int
	// Cursor is a value from Pagination.Cursor.
	Cursor string
	// CursorDirection is "after" or "before", used with Cursor.
	CursorDirection string
}

func (p ListParams) apply(q url.Values) {
	if p.Offset > 0 {
		q.Set("offset", strconv.Itoa(p.Offset))
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Cursor != "" {
		q.Set("cursor", p.Cursor)
	}
	if p.CursorDirection != "" {
		q.Set("cursor_direction", p.CursorDirection)
	}
}

type envelope struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
	Meta   struct {
		Pagination Pagination `json:"pagination"`
	} `json:"meta"`
}

// segment escapes one path segment taken from a caller.
func segment(s string) string { return url.PathEscape(s) }

// call is one request: method, chat path (after /qontak/chat/v1), query
// and body. Exactly one of jsonBody and form may be set.
type call struct {
	method   string
	path     string
	query    url.Values
	jsonBody any
	form     *formBody
}

type formBody struct {
	fields []formField
}

type formField struct {
	name     string
	value    string
	filename string
	file     io.Reader
}

func (f *formBody) set(name, value string) {
	if value != "" {
		f.fields = append(f.fields, formField{name: name, value: value})
	}
}

func (f *formBody) file(name, filename string, r io.Reader) {
	if r != nil {
		f.fields = append(f.fields, formField{name: name, filename: filename, file: r})
	}
}

func (f *formBody) encode() ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, fld := range f.fields {
		if fld.file == nil {
			if err := w.WriteField(fld.name, fld.value); err != nil {
				return nil, "", err
			}
			continue
		}
		part, err := w.CreateFormFile(fld.name, fld.filename)
		if err != nil {
			return nil, "", err
		}
		if _, err := io.Copy(part, fld.file); err != nil {
			return nil, "", fmt.Errorf("qontak: read %s: %w", fld.name, err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

// do sends c and decodes the envelope's data into out (when out is not nil)
// and returns the pagination.
func (c *Client) do(ctx context.Context, k call, out any) (Pagination, error) {
	u := *c.base
	u.Path = c.base.Path + c.prefix + k.path
	u.RawPath = ""
	if len(k.query) > 0 {
		u.RawQuery = k.query.Encode()
	}

	// The body is read into memory once, so it can be hashed for the
	// Digest header and sent again after a token refresh.
	var body []byte
	contentType := ""
	switch {
	case k.form != nil:
		r, ct, err := k.form.encode()
		if err != nil {
			return Pagination{}, err
		}
		body, contentType = r, ct
	case k.jsonBody != nil:
		b, err := json.Marshal(k.jsonBody)
		if err != nil {
			return Pagination{}, fmt.Errorf("qontak: encode request: %w", err)
		}
		body, contentType = b, "application/json"
	}

	ctx, cancel := c.bound(ctx)
	defer cancel()

	resp, raw, err := c.send(ctx, k, u.String(), body, contentType)
	if err != nil {
		return Pagination{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Pagination{}, newAPIError(resp, raw)
	}
	if out == nil {
		return Pagination{}, nil
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return Pagination{}, fmt.Errorf("qontak: decode response: %w", err)
	}
	if strings.EqualFold(env.Status, "error") || strings.EqualFold(env.Status, "failed") {
		return Pagination{}, &APIError{StatusCode: resp.StatusCode, Message: errorMessage(raw), Body: string(raw[:min(len(raw), maxErrorBody)])}
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return env.Meta.Pagination, errors.New("qontak: response has no data")
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return Pagination{}, fmt.Errorf("qontak: decode data: %w", err)
	}
	return env.Meta.Pagination, nil
}

// bound gives ctx the default timeout when neither it nor the HTTP client
// has one.
func (c *Client) bound(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); !ok && c.http.Timeout == 0 {
		return context.WithTimeout(ctx, DefaultTimeout)
	}
	return ctx, func() {}
}

// send makes the request and reads the response. A token client whose
// token Qontak refuses with 401 refreshes it and sends once more.
func (c *Client) send(ctx context.Context, k call, target string, body []byte, contentType string) (*http.Response, []byte, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, k.method, target, bytes.NewReader(body))
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.agent)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		sent := ""
		if c.tokens != nil {
			sent, err = c.accessToken(ctx)
			if err != nil {
				return nil, nil, err
			}
			req.Header.Set("Authorization", "Bearer "+sent)
		} else {
			if hasBody(k.method) {
				req.Header.Set("Digest", Digest(body))
			}
			c.signer.Sign(req, c.now())
		}

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, nil, fmt.Errorf("qontak: %s %s: %w", k.method, k.path, err)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBody+1))
		resp.Body.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("qontak: read response: %w", err)
		}
		if int64(len(raw)) > c.maxBody {
			return nil, nil, fmt.Errorf("qontak: response larger than %d bytes", c.maxBody)
		}
		if c.tokens == nil || resp.StatusCode != http.StatusUnauthorized || attempt > 0 {
			return resp, raw, nil
		}
		if _, err := c.refresh(ctx, sent); err != nil {
			return nil, nil, err
		}
	}
}

// hasBody reports whether Mekari wants a Digest header on the method.
func hasBody(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}
