package qontak

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// Broadcast delivery status values, as the log and the
// broadcast_log_status webhook report them.
const (
	DeliveryPending   = "pending"
	DeliverySent      = "sent"
	DeliveryDelivered = "delivered"
	DeliveryRead      = "read"
	DeliveryFailed    = "failed"
)

// Language picks a template's language by code, such as "id" or "en".
type Language struct {
	Code string `json:"code"`
}

// BodyParam fills one {{n}} of the template body.
//
// Key is the position as a string ("1" for {{1}}). On a direct send
// ValueText is the literal text and Value a label for it. On a bulk send
// Value names a contact-list column, resolved per recipient, and ValueText
// is ignored.
type BodyParam struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	ValueText string `json:"value_text,omitempty"`
}

// HeaderParams fills a media or text header.
type HeaderParams struct {
	// Format is DOCUMENT, IMAGE, VIDEO or TEXT.
	Format string     `json:"format"`
	Params []KeyValue `json:"params"`
}

// KeyValue is one header parameter. For a media header the keys are "url"
// and "filename".
type KeyValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ButtonParam fills a dynamic button.
type ButtonParam struct {
	Index string `json:"index"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// Parameters are the values put into a template.
type Parameters struct {
	Header  *HeaderParams `json:"header,omitempty"`
	Body    []BodyParam   `json:"body"`
	Buttons []ButtonParam `json:"buttons,omitempty"`
}

// DirectBroadcast sends an approved template to one number.
type DirectBroadcast struct {
	ToName   string `json:"to_name"`
	ToNumber string `json:"to_number"`
	// ToExtUserID is the contact's BSUID, for a contact without a number.
	ToExtUserID          string     `json:"to_ext_user_id,omitempty"`
	MessageTemplateID    string     `json:"message_template_id"`
	ChannelIntegrationID string     `json:"channel_integration_id"`
	Language             Language   `json:"language"`
	Parameters           Parameters `json:"parameters"`
}

func (d DirectBroadcast) validate() error {
	switch {
	case d.ToNumber == "" && d.ToExtUserID == "":
		return errors.New("qontak: to_number or to_ext_user_id is required")
	case d.MessageTemplateID == "":
		return errors.New("qontak: message_template_id is required")
	case d.ChannelIntegrationID == "":
		return errors.New("qontak: channel_integration_id is required")
	case d.Language.Code == "":
		return errors.New("qontak: language code is required")
	}
	return nil
}

// StatusCount counts a broadcast's messages by status.
type StatusCount struct {
	Failed    int `json:"failed"`
	Delivered int `json:"delivered"`
	Read      int `json:"read"`
	Pending   int `json:"pending"`
	Sent      int `json:"sent"`
}

// Broadcast is a template send, direct or to a contact list.
type Broadcast struct {
	ID                   string      `json:"id"`
	Name                 string      `json:"name"`
	OrganizationID       string      `json:"organization_id"`
	ChannelIntegrationID string      `json:"channel_integration_id"`
	ContactListID        *string     `json:"contact_list_id"`
	ContactID            string      `json:"contact_id"`
	TargetChannel        string      `json:"target_channel"`
	ExecuteStatus        string      `json:"execute_status,omitempty"`
	ExecuteType          string      `json:"execute_type,omitempty"`
	SendAt               *time.Time  `json:"send_at,omitempty"`
	CreatedAt            time.Time   `json:"created_at"`
	MessageStatusCount   StatusCount `json:"message_status_count"`
	MessageTemplate      *Template   `json:"message_template,omitempty"`
}

// SendDirect sends a template to one number. Qontak limits it to about 100
// requests a minute. The answer means Qontak accepted the send; delivery is
// reported by the broadcast log and the broadcast_log_status webhook.
//
// A transport error leaves the outcome unknown: sending again may deliver
// the message twice.
func (c *Client) SendDirect(ctx context.Context, d DirectBroadcast) (Broadcast, error) {
	if err := d.validate(); err != nil {
		return Broadcast{}, err
	}
	if d.Parameters.Body == nil {
		d.Parameters.Body = []BodyParam{}
	}
	var out Broadcast
	_, err := c.do(ctx, call{method: http.MethodPost, path: "/broadcasts/whatsapp/direct", jsonBody: d}, &out)
	return out, err
}

// Execute types for a bulk broadcast.
const (
	ExecuteImmediately = "immediately"
	ExecuteSpecific    = "specific"
)

// BulkBroadcast sends an approved template to every contact of a list.
type BulkBroadcast struct {
	Name                 string `json:"name"`
	MessageTemplateID    string `json:"message_template_id"`
	ContactListID        string `json:"contact_list_id"`
	ChannelIntegrationID string `json:"channel_integration_id"`
	// ExecuteType is ExecuteImmediately (the default) or ExecuteSpecific,
	// which needs SendAt.
	ExecuteType string     `json:"execute_type,omitempty"`
	SendAt      *time.Time `json:"send_at,omitempty"`
	DivisionID  string     `json:"division_id,omitempty"`
	Parameters  Parameters `json:"parameters"`
}

func (b BulkBroadcast) validate() error {
	switch {
	case b.Name == "":
		return errors.New("qontak: broadcast name is required")
	case b.MessageTemplateID == "":
		return errors.New("qontak: message_template_id is required")
	case b.ContactListID == "":
		return errors.New("qontak: contact_list_id is required")
	case b.ChannelIntegrationID == "":
		return errors.New("qontak: channel_integration_id is required")
	case b.ExecuteType == ExecuteSpecific && b.SendAt == nil:
		return errors.New("qontak: send_at is required for a scheduled broadcast")
	}
	return nil
}

// SendBulk creates a broadcast to a contact list. It returns at once with
// execute_status "todo"; GetBroadcast and BroadcastLog follow its progress.
func (c *Client) SendBulk(ctx context.Context, b BulkBroadcast) (Broadcast, error) {
	if err := b.validate(); err != nil {
		return Broadcast{}, err
	}
	if b.Parameters.Body == nil {
		b.Parameters.Body = []BodyParam{}
	}
	var out Broadcast
	_, err := c.do(ctx, call{method: http.MethodPost, path: "/broadcasts/whatsapp", jsonBody: b}, &out)
	return out, err
}

// GetBroadcast reads a broadcast and its status counts.
func (c *Client) GetBroadcast(ctx context.Context, id string) (Broadcast, error) {
	var out Broadcast
	_, err := c.do(ctx, call{method: http.MethodGet, path: "/broadcasts/" + segment(id) + "/whatsapp"}, &out)
	return out, err
}

// ListBroadcasts lists WhatsApp broadcasts, newest first.
func (c *Client) ListBroadcasts(ctx context.Context, p ListParams) (Page[Broadcast], error) {
	q := url.Values{}
	p.apply(q)
	var out []Broadcast
	pg, err := c.do(ctx, call{method: http.MethodGet, path: "/broadcasts/whatsapp", query: q}, &out)
	return Page[Broadcast]{Items: out, Pagination: pg}, err
}

// BroadcastLogEntry is what became of one recipient of a broadcast.
type BroadcastLogEntry struct {
	ID                   string    `json:"id"`
	MessagesBroadcastID  string    `json:"messages_broadcast_id"`
	ContactPhoneNumber   string    `json:"contact_phone_number"`
	ContactFullName      string    `json:"contact_full_name"`
	Status               string    `json:"status"`
	WhatsAppMessageID    string    `json:"whatsapp_message_id"`
	WhatsAppErrorMessage string    `json:"whatsapp_error_message"`
	CreatedAt            time.Time `json:"created_at"`
}

// Failed reports whether WhatsApp refused the message.
func (e BroadcastLogEntry) Failed() bool { return e.Status == DeliveryFailed }

// BroadcastLog lists each recipient's status for a broadcast.
func (c *Client) BroadcastLog(ctx context.Context, id string, p ListParams) (Page[BroadcastLogEntry], error) {
	q := url.Values{}
	p.apply(q)
	var out []BroadcastLogEntry
	pg, err := c.do(ctx, call{method: http.MethodGet, path: "/broadcasts/" + segment(id) + "/whatsapp/log", query: q}, &out)
	return Page[BroadcastLogEntry]{Items: out, Pagination: pg}, err
}
