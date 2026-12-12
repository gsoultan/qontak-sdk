package qontak

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// Message types a session message can have.
const (
	MessageText     = "text"
	MessageImage    = "image"
	MessageDocument = "document"
	MessageAudio    = "audio"
	MessageVideo    = "video"
)

// Sender says who a session message is sent as.
type Sender int

const (
	// AsAgent sends as the Qontak user the credentials belong to (or the
	// organization's API user).
	AsAgent Sender = iota
	// AsBot sends as the bot. The credentials need the messages:bot scope.
	AsBot
)

// SessionMessage is a message into an open conversation (a room). WhatsApp
// takes free text and media only within 24 hours of the customer's last
// message; after that only a template can be sent.
type SessionMessage struct {
	RoomID string
	// Cloud selects the WhatsApp Cloud API endpoints. Take it from the
	// room's channel or the integration (Integration.Cloud).
	Cloud bool
	As    Sender
	// Type is MessageText or a media type.
	Type string
	// Text is the message, for MessageText, or the caption.
	Text string
	// FileURL or File carries the media. Qontak fetches FileURL itself and
	// fails a send when the host takes more than about two seconds, so a
	// file uploaded with UploadFile is safer.
	FileURL  string
	File     io.Reader
	FileName string
	// ReplyID quotes an earlier message of the room.
	ReplyID string
	// LocalID is the caller's own ID, echoed back on the message.
	LocalID string
}

func (m SessionMessage) path() string {
	p := "/messages/whatsapp"
	if m.Cloud {
		p = "/messages/wa_cloud"
	}
	if m.As == AsBot {
		p += "/bot"
	}
	return p
}

func (m SessionMessage) validate() error {
	switch {
	case m.RoomID == "":
		return errors.New("qontak: room_id is required")
	case m.Type == "":
		return errors.New("qontak: message type is required")
	case m.Type == MessageText && m.Text == "":
		return errors.New("qontak: a text message needs text")
	case m.Type != MessageText && m.FileURL == "" && m.File == nil:
		return errors.New("qontak: a media message needs a file or a file URL")
	case m.File != nil && m.FileName == "":
		return errors.New("qontak: a file needs a file name")
	}
	return nil
}

// Message is a message in a room, as Qontak returns it after a send.
type Message struct {
	ID              string    `json:"id"`
	Type            string    `json:"type"`
	RoomID          string    `json:"room_id"`
	SenderID        string    `json:"sender_id"`
	SenderType      string    `json:"sender_type"`
	ParticipantType string    `json:"participant_type"`
	Text            string    `json:"text"`
	Status          string    `json:"status"`
	ExternalID      *string   `json:"external_id"`
	LocalID         *string   `json:"local_id"`
	URL             string    `json:"url"`
	CreatedAt       time.Time `json:"created_at"`
	Room            *Room     `json:"room,omitempty"`
}

// SendSessionMessage sends a text or media message into a room.
//
// A transport error leaves the outcome unknown: sending again may deliver
// the message twice. Set LocalID to recognise it on the webhook.
func (c *Client) SendSessionMessage(ctx context.Context, m SessionMessage) (Message, error) {
	if err := m.validate(); err != nil {
		return Message{}, err
	}
	f := &formBody{}
	f.set("room_id", m.RoomID)
	f.set("type", m.Type)
	f.set("text", m.Text)
	f.set("file_url", m.FileURL)
	f.set("reply_id", m.ReplyID)
	f.set("local_id", m.LocalID)
	f.file("file", m.FileName, m.File)
	var out Message
	_, err := c.do(ctx, call{method: http.MethodPost, path: m.path(), form: f}, &out)
	return out, err
}

// UploadedFile is a file stored on Qontak's CDN.
type UploadedFile struct {
	Filename string `json:"filename"`
	URL      string `json:"url"`
}

// UploadFile stores a file on Qontak's CDN, for a template header or a
// session message.
func (c *Client) UploadFile(ctx context.Context, filename string, r io.Reader) (UploadedFile, error) {
	if filename == "" || r == nil {
		return UploadedFile{}, errors.New("qontak: a file name and content are required")
	}
	f := &formBody{}
	f.file("file", filename, r)
	var out UploadedFile
	_, err := c.do(ctx, call{method: http.MethodPost, path: "/file_uploader", form: f}, &out)
	return out, err
}
