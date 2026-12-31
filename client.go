// Package qontak is a Go client for the Qontak Omnichannel Hub API, served
// through the Mekari API gateway at https://api.mekari.com.
//
// Every request is signed with Mekari HMAC credentials (a client ID and a
// client secret created at https://developers.mekari.com), built with New.
// Until Qontak stops its legacy API on 31 January 2027, NewWithToken instead
// takes the access token and refresh token shown in the Qontak dashboard.
// The client covers
// the WhatsApp side of Qontak Chat: channel integrations, message templates,
// template broadcasts to one number or to a contact list, contact lists,
// session messages in a room, rooms, the file uploader and the webhook
// settings. Inbound webhook payloads are parsed by the event package.
//
// A Client is safe for concurrent use.
package qontak

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the Mekari API gateway.
const DefaultBaseURL = "https://api.mekari.com"

// chatPrefix is the path every Qontak Chat call starts with.
const chatPrefix = "/qontak/chat/v1"

// DefaultTimeout bounds one request when the caller's context has no
// deadline of its own.
const DefaultTimeout = 30 * time.Second

// DefaultMaxResponseBytes bounds how much of one response the client reads.
const DefaultMaxResponseBytes = 8 << 20

// Client calls the Qontak API with one set of credentials: Mekari HMAC
// credentials, or a dashboard token pair on the legacy API.
type Client struct {
	base     *url.URL
	prefix   string
	clientID string
	signer   *Signer    // HMAC credentials; nil for a token client
	tokens   *tokenAuth // a token pair; nil for an HMAC client
	http     *http.Client
	now      func() time.Time
	maxBody  int64
	agent    string
	insecure bool
}

// Option changes a Client as it is built.
type Option func(*Client) error

// WithBaseURL points the client at another gateway, such as a test server.
// The URL must be https unless WithInsecureHTTP is also given.
func WithBaseURL(raw string) Option {
	return func(c *Client) error {
		u, err := url.Parse(strings.TrimRight(raw, "/"))
		if err != nil {
			return err
		}
		if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("qontak: base URL must be scheme://host[/path] with no credentials, query or fragment")
		}
		c.base = u
		return nil
	}
}

// WithHTTPClient sets the HTTP client. Redirects are refused whatever the
// given client says, so a signature can never be replayed on another host.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) error {
		if h == nil {
			return errors.New("qontak: nil http client")
		}
		cp := *h
		c.http = &cp
		return nil
	}
}

// WithInsecureHTTP allows a plain http base URL. Use it only for a local test
// server.
func WithInsecureHTTP() Option {
	return func(c *Client) error {
		c.insecure = true
		return nil
	}
}

// WithClock sets the clock used for the Date header and token expiry. Tests
// use it.
func WithClock(now func() time.Time) Option {
	return func(c *Client) error {
		if now == nil {
			return errors.New("qontak: nil clock")
		}
		c.now = now
		return nil
	}
}

// WithMaxResponseBytes bounds how much of one response is read.
func WithMaxResponseBytes(n int64) Option {
	return func(c *Client) error {
		if n <= 0 {
			return errors.New("qontak: max response bytes must be positive")
		}
		c.maxBody = n
		return nil
	}
}

// WithUserAgent sets the User-Agent header.
func WithUserAgent(ua string) Option {
	return func(c *Client) error {
		if strings.TrimSpace(ua) == "" {
			return errors.New("qontak: empty user agent")
		}
		c.agent = ua
		return nil
	}
}

const defaultAgent = "qontak-sdk-go"

// New builds a client for the given Mekari HMAC credentials.
func New(clientID, clientSecret string, opts ...Option) (*Client, error) {
	if strings.TrimSpace(clientID) == "" || clientSecret == "" {
		return nil, errors.New("qontak: client ID and client secret are required")
	}
	c := newClient(DefaultBaseURL)
	c.clientID = clientID
	c.signer = NewSigner(clientID, clientSecret)
	return c.finish(opts)
}

func newClient(base string) *Client {
	u, _ := url.Parse(base)
	return &Client{
		base:    u,
		prefix:  chatPrefix,
		http:    &http.Client{Timeout: DefaultTimeout},
		now:     time.Now,
		maxBody: DefaultMaxResponseBytes,
		agent:   defaultAgent,
	}
}

// finish applies the options and checks what they left.
func (c *Client) finish(opts []Option) (*Client, error) {
	for _, o := range opts {
		if err := o(c); err != nil {
			return nil, err
		}
	}
	switch c.base.Scheme {
	case "https":
	case "http":
		if !c.insecure {
			return nil, errors.New("qontak: base URL must be https (WithInsecureHTTP allows http for tests)")
		}
	default:
		return nil, errors.New("qontak: base URL must be https")
	}
	c.http.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return c, nil
}

// ClientID is the Mekari client ID the client signs with; empty for a token
// client.
func (c *Client) ClientID() string { return c.clientID }
