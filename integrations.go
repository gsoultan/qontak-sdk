package qontak

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"time"
)

// Channel names a Qontak channel as target_channel spells it.
const (
	ChannelWhatsApp      = "wa"
	ChannelWhatsAppCloud = "wa_cloud"
)

// Integration is one connected channel account, such as one WhatsApp
// number. Its ID is the channel_integration_id that sends name.
//
// Only the fields a sender needs are decoded: the integration's settings
// also carry the WhatsApp server's credentials, which the client never
// reads.
type Integration struct {
	ID             string    `json:"id"`
	TargetChannel  string    `json:"target_channel"`
	OrganizationID string    `json:"organization_id"`
	CreatedAt      time.Time `json:"created_at"`
	Settings       struct {
		AccountName string `json:"account_name"`
		// ServerWaID is the business phone number of an on-premise ("wa")
		// integration, in international form.
		ServerWaID string `json:"server_wa_id"`
		// PhoneNumber is the business phone number of a WhatsApp Cloud
		// ("wa_cloud") integration, as Meta displays it:
		// "+62 851-0000-0000".
		PhoneNumber string `json:"phone_number"`
	} `json:"settings"`
}

// Phone is the integration's business phone number as Qontak words it, with
// or without a plus, spaces and dashes, or "" when Qontak gives none. The two
// WhatsApp APIs keep it in different settings.
func (i Integration) Phone() string {
	if i.Cloud() {
		return cmp.Or(i.Settings.PhoneNumber, i.Settings.ServerWaID)
	}
	return cmp.Or(i.Settings.ServerWaID, i.Settings.PhoneNumber)
}

// IsWhatsApp reports whether the integration is a WhatsApp number of either
// kind.
func (i Integration) IsWhatsApp() bool {
	return i.TargetChannel == ChannelWhatsApp || i.TargetChannel == ChannelWhatsAppCloud
}

// Cloud reports whether the number is on the WhatsApp Cloud API, whose
// session messages go to the wa_cloud endpoints.
func (i Integration) Cloud() bool { return i.TargetChannel == ChannelWhatsAppCloud }

// ListIntegrationsParams filters ListIntegrations.
type ListIntegrationsParams struct {
	ListParams
	// TargetChannel keeps one channel, such as ChannelWhatsApp.
	TargetChannel string
}

// ListIntegrations lists the organization's channel integrations.
func (c *Client) ListIntegrations(ctx context.Context, p ListIntegrationsParams) (Page[Integration], error) {
	q := url.Values{}
	p.apply(q)
	if p.TargetChannel != "" {
		q.Set("target_channel", p.TargetChannel)
	}
	var out []Integration
	pg, err := c.do(ctx, call{method: http.MethodGet, path: "/integrations", query: q}, &out)
	return Page[Integration]{Items: out, Pagination: pg}, err
}

// GetIntegration reads one channel integration.
func (c *Client) GetIntegration(ctx context.Context, id string) (Integration, error) {
	var out Integration
	_, err := c.do(ctx, call{method: http.MethodGet, path: "/integrations/" + segment(id)}, &out)
	return out, err
}

// ListWhatsAppIntegrations returns every WhatsApp number, on either API,
// reading all pages (up to 20 pages of 100).
func (c *Client) ListWhatsAppIntegrations(ctx context.Context) ([]Integration, error) {
	var all []Integration
	p := ListIntegrationsParams{ListParams: ListParams{Limit: 100}}
	for page := 1; page <= 20; page++ {
		p.Offset = page
		res, err := c.ListIntegrations(ctx, p)
		if err != nil {
			return nil, err
		}
		for _, it := range res.Items {
			if it.IsWhatsApp() {
				all = append(all, it)
			}
		}
		if len(res.Items) < p.Limit || (res.Pagination.Total > 0 && page*p.Limit >= res.Pagination.Total) {
			break
		}
	}
	return all, nil
}
