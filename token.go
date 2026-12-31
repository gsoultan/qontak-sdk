package qontak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// LegacyBaseURL is Qontak's own Omnichannel host, which takes the access
// token and refresh token shown in the Qontak dashboard (Settings > API
// Token > Omnichannel). Qontak stops this host on 31 January 2027; after
// that only the Mekari gateway (DefaultBaseURL, HMAC credentials) works.
const LegacyBaseURL = "https://service-chat.qontak.com"

// LegacyShutdown is the day Qontak's documentation gives for the end of the
// legacy, token-authenticated API.
var LegacyShutdown = time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC)

// legacyPrefix is the path the legacy host serves the chat API under; the
// endpoints after it are the same as after chatPrefix on the gateway.
const legacyPrefix = "/api/open/v1"

// tokenPath is where a refresh token is exchanged for a new pair.
const tokenPath = "/oauth/token"

// The client ID and secret Qontak's documentation gives for refreshing
// dashboard tokens. They are the same for every account ("do not change"),
// and are not the Mekari client ID and secret.
const (
	LegacyRefreshClientID     = "RRrn6uIxalR_QaHFlcKOqbjHMG63elEdPTair9B9YdY"
	LegacyRefreshClientSecret = "Sa8IGIh_HpVK1ZLAF0iFf7jU760osaUNV659pBIZR00"
)

// refreshMargin is how long before its expiry an access token is renewed.
const refreshMargin = time.Hour

// Token is a Qontak dashboard access token and its refresh token.
type Token struct {
	AccessToken  string
	RefreshToken string
	// ExpiresAt is when AccessToken lapses. Zero when unknown: the client
	// then refreshes when Qontak answers 401.
	ExpiresAt time.Time
}

func (t Token) expiring(now time.Time) bool {
	return !t.ExpiresAt.IsZero() && !now.Add(refreshMargin).Before(t.ExpiresAt)
}

type tokenAuth struct {
	mu  sync.Mutex // guards tok
	tok Token

	// refreshing serializes refreshes: Qontak issues a new refresh token
	// with each one, so two at once would race to spend the same one.
	refreshing sync.Mutex

	clientID     string
	clientSecret string
	onRefresh    func(context.Context, Token)
}

func (a *tokenAuth) current() Token {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tok
}

// NewWithToken builds a client for Qontak's legacy API, authenticated with
// a dashboard access token and refreshed with its refresh token. The access
// token is renewed an hour before ExpiresAt, and whenever Qontak answers
// 401, with the request then sent once more. Each renewal returns a new
// pair; give OnTokenRefresh to store it, or the stored refresh token goes
// stale.
//
// Qontak stops the legacy API on 31 January 2027 (LegacyShutdown); New with
// Mekari HMAC credentials is the lasting way in.
func NewWithToken(tok Token, opts ...Option) (*Client, error) {
	tok.AccessToken = strings.TrimSpace(tok.AccessToken)
	tok.RefreshToken = strings.TrimSpace(tok.RefreshToken)
	if tok.AccessToken == "" && tok.RefreshToken == "" {
		return nil, errors.New("qontak: an access token or a refresh token is required")
	}
	c := newClient(LegacyBaseURL)
	c.prefix = legacyPrefix
	c.tokens = &tokenAuth{tok: tok, clientID: LegacyRefreshClientID, clientSecret: LegacyRefreshClientSecret}
	return c.finish(opts)
}

// WithRefreshClient replaces the client ID and secret sent with a refresh,
// for a token client. Qontak's documentation says to keep its defaults.
func WithRefreshClient(clientID, clientSecret string) Option {
	return func(c *Client) error {
		if c.tokens == nil {
			return errors.New("qontak: WithRefreshClient is for a client built with NewWithToken")
		}
		if strings.TrimSpace(clientID) == "" || clientSecret == "" {
			return errors.New("qontak: refresh client ID and secret are required")
		}
		c.tokens.clientID, c.tokens.clientSecret = clientID, clientSecret
		return nil
	}
}

// OnTokenRefresh calls fn with each new pair, for a token client, so it can
// be stored. Qontak's refresh issues a new refresh token, so the old one
// should not be kept. fn runs while other refreshes wait, with a context
// that is not cancelled with the request's.
func OnTokenRefresh(fn func(ctx context.Context, t Token)) Option {
	return func(c *Client) error {
		if c.tokens == nil {
			return errors.New("qontak: OnTokenRefresh is for a client built with NewWithToken")
		}
		if fn == nil {
			return errors.New("qontak: nil token refresh hook")
		}
		c.tokens.onRefresh = fn
		return nil
	}
}

// UsesToken reports whether the client authenticates with a dashboard token
// on the legacy API rather than with Mekari HMAC credentials.
func (c *Client) UsesToken() bool { return c.tokens != nil }

// Token returns a token client's current pair; zero for an HMAC client.
func (c *Client) Token() Token {
	if c.tokens == nil {
		return Token{}
	}
	return c.tokens.current()
}

// RefreshToken exchanges the refresh token for a new pair now.
func (c *Client) RefreshToken(ctx context.Context) (Token, error) {
	if c.tokens == nil {
		return Token{}, errors.New("qontak: RefreshToken is for a client built with NewWithToken")
	}
	return c.refresh(ctx, c.tokens.current().AccessToken)
}

// accessToken returns the token to send, renewing it first when it is about
// to lapse. A failed early renewal keeps the old token while it is valid.
func (c *Client) accessToken(ctx context.Context) (string, error) {
	tok := c.tokens.current()
	now := c.now()
	if tok.AccessToken != "" && !tok.expiring(now) {
		return tok.AccessToken, nil
	}
	fresh, err := c.refresh(ctx, tok.AccessToken)
	if err != nil {
		if tok.AccessToken != "" && now.Before(tok.ExpiresAt) {
			return tok.AccessToken, nil
		}
		return "", err
	}
	return fresh.AccessToken, nil
}

// refresh renews the pair unless another caller already replaced stale.
func (c *Client) refresh(ctx context.Context, stale string) (Token, error) {
	a := c.tokens
	a.refreshing.Lock()
	defer a.refreshing.Unlock()
	cur := a.current()
	if cur.AccessToken != stale && cur.AccessToken != "" {
		return cur, nil
	}
	if cur.RefreshToken == "" {
		return Token{}, errors.New("qontak: the access token was refused or has expired, and there is no refresh token")
	}
	fresh, err := c.exchange(ctx, cur.RefreshToken)
	if err != nil {
		return Token{}, err
	}
	a.mu.Lock()
	a.tok = fresh
	a.mu.Unlock()
	if a.onRefresh != nil {
		a.onRefresh(context.WithoutCancel(ctx), fresh)
	}
	return fresh, nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	CreatedAt    int64  `json:"created_at"`
}

// exchange posts the refresh token to /oauth/token.
func (c *Client) exchange(ctx context.Context, refreshToken string) (Token, error) {
	body, err := json.Marshal(map[string]string{
		"refresh_token": refreshToken,
		"grant_type":    "refresh_token",
		"client_id":     c.tokens.clientID,
		"client_secret": c.tokens.clientSecret,
	})
	if err != nil {
		return Token{}, err
	}
	u := *c.base
	u.Path = c.base.Path + tokenPath
	u.RawPath = ""
	ctx, cancel := c.bound(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.agent)
	resp, err := c.http.Do(req)
	if err != nil {
		return Token{}, fmt.Errorf("qontak: refresh token: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBody+1))
	if err != nil {
		return Token{}, fmt.Errorf("qontak: refresh token: read response: %w", err)
	}
	if int64(len(raw)) > c.maxBody {
		return Token{}, fmt.Errorf("qontak: refresh token: response larger than %d bytes", c.maxBody)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := newAPIError(resp, raw)
		if e.Message == "" {
			e.Message = oauthError(raw)
		}
		return Token{}, fmt.Errorf("qontak: refresh token: %w", e)
	}
	var tr tokenResponse
	if err := json.Unmarshal(raw, &tr); err != nil {
		return Token{}, fmt.Errorf("qontak: refresh token: decode response: %w", err)
	}
	if tr.AccessToken == "" {
		return Token{}, errors.New("qontak: refresh token: the answer has no access token")
	}
	if tr.TokenType != "" && !strings.EqualFold(tr.TokenType, "bearer") {
		return Token{}, fmt.Errorf("qontak: refresh token: unexpected token type %q", tr.TokenType)
	}
	out := Token{AccessToken: tr.AccessToken, RefreshToken: tr.RefreshToken}
	if out.RefreshToken == "" {
		out.RefreshToken = refreshToken
	}
	if tr.ExpiresIn > 0 {
		start := c.now()
		if tr.CreatedAt > 0 {
			start = time.Unix(tr.CreatedAt, 0)
		}
		out.ExpiresAt = start.Add(time.Duration(tr.ExpiresIn) * time.Second).UTC()
	}
	return out, nil
}

// oauthError reads an OAuth error answer: {"error": "...", "error_description": "..."}.
func oauthError(raw []byte) string {
	var v struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	if v.Description != "" {
		return v.Description
	}
	return v.Error
}
