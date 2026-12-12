package qontak

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// MessageInteractions turns the message webhooks on or off. Qontak keeps one
// URL per organization for them, and each call replaces it.
type MessageInteractions struct {
	ReceiveMessageFromAgent    bool   `json:"receive_message_from_agent"`
	ReceiveMessageFromCustomer bool   `json:"receive_message_from_customer"`
	BroadcastLogStatus         bool   `json:"broadcast_log_status"`
	StatusMessage              bool   `json:"status_message"`
	URL                        string `json:"url"`
}

// WebhookToggle is one webhook setting as Qontak reports it.
type WebhookToggle struct {
	Enabled  bool `json:"enabled"`
	Webhooks []struct {
		ID    string `json:"id"`
		Event string `json:"event"`
		URL   string `json:"url"`
	} `json:"webhooks"`
}

// URL returns the first URL the setting sends to, or "".
func (t WebhookToggle) URL() string {
	if len(t.Webhooks) == 0 {
		return ""
	}
	return t.Webhooks[0].URL
}

// WebhookSettings are the webhook parts of the organization's settings.
// Qontak returns more, which the client does not decode.
type WebhookSettings struct {
	ReceiveMessageFromAgent    WebhookToggle `json:"receive_message_from_agent"`
	ReceiveMessageFromCustomer WebhookToggle `json:"receive_message_from_customer"`
	BroadcastLogStatus         WebhookToggle `json:"broadcast_log_status"`
	StatusMessage              WebhookToggle `json:"status_message"`
	StatusTemplate             WebhookToggle `json:"status_template"`
	RoomResolved               WebhookToggle `json:"room_resolved"`
}

func checkWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("qontak: webhook URL must be a full http(s) URL")
	}
	return nil
}

// SetMessageInteractions sets the message webhooks and their URL. Qontak
// first POSTs {"verify_info": ...} to the URL and expects a 2xx.
func (c *Client) SetMessageInteractions(ctx context.Context, m MessageInteractions) (WebhookSettings, error) {
	if err := checkWebhookURL(m.URL); err != nil {
		return WebhookSettings{}, err
	}
	var out WebhookSettings
	_, err := c.do(ctx, call{method: http.MethodPut, path: "/message_interactions", jsonBody: m}, &out)
	return out, err
}

// SetWABAInteractions turns the template-status webhook on or off. It fires
// each time Meta changes a template's review status. Every call replaces the
// saved URL; an empty URL clears it and turns the webhook off.
func (c *Client) SetWABAInteractions(ctx context.Context, statusTemplate bool, webhookURL string) (WebhookSettings, error) {
	if webhookURL != "" {
		if err := checkWebhookURL(webhookURL); err != nil {
			return WebhookSettings{}, err
		}
	}
	body := struct {
		StatusTemplate bool   `json:"status_template"`
		URL            string `json:"url"`
	}{statusTemplate, webhookURL}
	var out WebhookSettings
	_, err := c.do(ctx, call{method: http.MethodPut, path: "/waba_interactions", jsonBody: body}, &out)
	return out, err
}

// GetWABAInteractions reads the webhook settings.
func (c *Client) GetWABAInteractions(ctx context.Context) (WebhookSettings, error) {
	var out WebhookSettings
	_, err := c.do(ctx, call{method: http.MethodGet, path: "/waba_interactions"}, &out)
	return out, err
}
