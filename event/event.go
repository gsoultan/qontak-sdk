// Package event parses the webhooks Qontak sends: message interactions
// (customer and agent messages, message status, broadcast status), the WABA
// interaction (template review status) and Qontak's URL check.
//
// Qontak does not sign its webhooks. Protect the receiving URL yourself, for
// example with a long random secret in its path, and answer within five
// seconds: parse, store, return 2xx, and do the work afterwards.
package event

import (
	"encoding/json"
	"errors"
	"time"

	qontak "github.com/gsoultan/qontak-sdk"
)

// Kind says what a webhook is.
type Kind int

const (
	// KindUnknown is a payload this package does not recognise. Raw holds it.
	KindUnknown Kind = iota
	// KindVerify is Qontak checking the URL. Answer 2xx and do nothing.
	KindVerify
	// KindCustomerMessage is a message from a customer.
	KindCustomerMessage
	// KindAgentMessage is a message an agent or bot sent in Qontak.
	KindAgentMessage
	// KindMessageStatus is a sent message's new status.
	KindMessageStatus
	// KindBroadcastStatus is a broadcast recipient's new status.
	KindBroadcastStatus
	// KindTemplateStatus is a template's new review status.
	KindTemplateStatus
	// KindRoom is a room interaction, such as a room being resolved.
	KindRoom
)

func (k Kind) String() string {
	switch k {
	case KindVerify:
		return "verify"
	case KindCustomerMessage:
		return "customer_message"
	case KindAgentMessage:
		return "agent_message"
	case KindMessageStatus:
		return "message_status"
	case KindBroadcastStatus:
		return "broadcast_status"
	case KindTemplateStatus:
		return "template_status"
	case KindRoom:
		return "room"
	}
	return "unknown"
}

// data_event values.
const (
	EventReceiveFromCustomer = "receive_message_from_customer"
	EventReceiveFromAgent    = "receive_message_from_agent"
	EventStatusMessage       = "status_message"
	EventBroadcastLogStatus  = "broadcast_log_status"
)

// Event is one parsed webhook. Exactly one of Message, Broadcast and
// Template is set, according to Kind; KindVerify, KindRoom and KindUnknown
// set none.
type Event struct {
	Kind Kind
	// DataEvent and WebhookEvent are Qontak's own names for the event.
	DataEvent    string
	WebhookEvent string

	Message   *Message
	Broadcast *BroadcastStatus
	Template  *qontak.Template

	// Raw is the payload as received.
	Raw json.RawMessage
}

// File is a message's media, when it has some.
type File struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
}

// Reply is the earlier message a message quotes.
type Reply struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Text string `json:"text"`
}

// SenderInfo names who sent a message.
type SenderInfo struct {
	Name string `json:"name"`
}

// ChannelIntegration is the channel account a message came through.
type ChannelIntegration struct {
	ID            string `json:"id"`
	TargetChannel string `json:"target_channel"`
}

// Message is a message interaction: a customer's or an agent's message, or
// a sent message's status.
type Message struct {
	ID              string             `json:"id"`
	Type            string             `json:"type"`
	RoomID          string             `json:"room_id"`
	IsCampaign      bool               `json:"is_campaign"`
	SenderID        string             `json:"sender_id"`
	SenderType      string             `json:"sender_type"`
	ParticipantID   string             `json:"participant_id"`
	ParticipantType string             `json:"participant_type"`
	OrganizationID  string             `json:"organization_id"`
	Text            string             `json:"text"`
	Status          string             `json:"status"`
	ExternalID      *string            `json:"external_id"`
	LocalID         *string            `json:"local_id"`
	URL             string             `json:"url"`
	File            *File              `json:"file,omitempty"`
	CreatedAt       time.Time          `json:"created_at"`
	Reply           *Reply             `json:"reply"`
	Room            qontak.Room        `json:"room"`
	Sender          SenderInfo         `json:"sender"`
	Channel         ChannelIntegration `json:"channel_integration"`
}

// MediaURL is the message's media URL, if any.
func (m *Message) MediaURL() string {
	if m.File != nil && m.File.URL != "" {
		return m.File.URL
	}
	return m.URL
}

// StatusError is one error WhatsApp gave for a failed message.
type StatusError struct {
	Code    int    `json:"code"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

type statusEntry struct {
	ID          string        `json:"id"`
	RecipientID string        `json:"recipient_id"`
	Status      string        `json:"status"`
	Timestamp   string        `json:"timestamp"`
	Errors      []StatusError `json:"errors"`
}

type statusGroup struct {
	Statuses []statusEntry `json:"statuses"`
}

// BroadcastStatus is one broadcast recipient's status.
type BroadcastStatus struct {
	ID                   string    `json:"id"`
	OrganizationID       string    `json:"organization_id"`
	MessagesBroadcastID  string    `json:"messages_broadcast_id"`
	ContactPhoneNumber   string    `json:"contact_phone_number"`
	ContactFullName      string    `json:"contact_full_name"`
	Status               string    `json:"status"`
	WhatsAppMessageID    string    `json:"whatsapp_message_id"`
	WhatsAppErrorMessage *string   `json:"whatsapp_error_message"`
	ChannelIntegrationID string    `json:"channel_integration_id"`
	CreatedAt            time.Time `json:"created_at"`
	MessagesResponse     struct {
		Failed *statusGroup `json:"failed"`
	} `json:"messages_response"`
}

// Errors returns WhatsApp's errors for a failed recipient.
func (b *BroadcastStatus) Errors() []StatusError {
	if b.MessagesResponse.Failed == nil {
		return nil
	}
	var out []StatusError
	for _, s := range b.MessagesResponse.Failed.Statuses {
		out = append(out, s.Errors...)
	}
	return out
}

// ErrorText is the best explanation of a failure, or "".
func (b *BroadcastStatus) ErrorText() string {
	if b.WhatsAppErrorMessage != nil && *b.WhatsAppErrorMessage != "" && *b.WhatsAppErrorMessage != "n/a" {
		return *b.WhatsAppErrorMessage
	}
	for _, e := range b.Errors() {
		if e.Message != "" {
			return e.Message
		}
		if e.Title != "" {
			return e.Title
		}
	}
	return ""
}

// MaxPayloadBytes is the largest webhook body Parse accepts.
const MaxPayloadBytes = 1 << 20

// ErrTooLarge is returned for a body over MaxPayloadBytes.
var ErrTooLarge = errors.New("event: payload too large")

type probe struct {
	VerifyInfo   json.RawMessage `json:"verify_info"`
	DataEvent    string          `json:"data_event"`
	WebhookEvent string          `json:"webhook_event"`
	// Template fields, for the unwrapped WABA payload.
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Status   string  `json:"status"`
	Body     *string `json:"body"`
}

// Parse reads one webhook body.
func Parse(body []byte) (Event, error) {
	if len(body) > MaxPayloadBytes {
		return Event{}, ErrTooLarge
	}
	var p probe
	if err := json.Unmarshal(body, &p); err != nil {
		return Event{}, err
	}
	ev := Event{DataEvent: p.DataEvent, WebhookEvent: p.WebhookEvent, Raw: append(json.RawMessage(nil), body...)}
	switch {
	case len(p.VerifyInfo) > 0 && p.DataEvent == "":
		ev.Kind = KindVerify
	case p.DataEvent == EventReceiveFromCustomer, p.DataEvent == EventReceiveFromAgent, p.DataEvent == EventStatusMessage:
		var m Message
		if err := json.Unmarshal(body, &m); err != nil {
			return Event{}, err
		}
		ev.Message = &m
		switch p.DataEvent {
		case EventReceiveFromCustomer:
			ev.Kind = KindCustomerMessage
		case EventReceiveFromAgent:
			ev.Kind = KindAgentMessage
		default:
			ev.Kind = KindMessageStatus
		}
	case p.DataEvent == EventBroadcastLogStatus:
		var b BroadcastStatus
		if err := json.Unmarshal(body, &b); err != nil {
			return Event{}, err
		}
		ev.Broadcast = &b
		ev.Kind = KindBroadcastStatus
	case p.WebhookEvent == "room_interaction":
		ev.Kind = KindRoom
	case p.DataEvent == "" && p.Name != "" && p.Category != "" && p.Status != "" && p.Body != nil:
		var t qontak.Template
		if err := json.Unmarshal(body, &t); err != nil {
			return Event{}, err
		}
		ev.Template = &t
		ev.Kind = KindTemplateStatus
	}
	return ev, nil
}
