package qontak

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// Room is a Qontak conversation with one customer on one channel.
type Room struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Status is unassigned, assigned or resolved.
	Status         string `json:"status"`
	Type           string `json:"type"`
	Channel        string `json:"channel"`
	ChannelAccount string `json:"channel_account"`
	OrganizationID string `json:"organization_id"`
	// AccountUniqID is the customer's WhatsApp number.
	AccountUniqID        string     `json:"account_uniq_id"`
	ChannelIntegrationID string     `json:"channel_integration_id"`
	SessionAt            *time.Time `json:"session_at"`
	LastMessageAt        *time.Time `json:"last_message_at,omitempty"`
	UnreadCount          int        `json:"unread_count"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
	ResolvedAt           *time.Time `json:"resolved_at"`
	ExternalID           *string    `json:"external_id"`
	Tags                 []string   `json:"tags"`
}

// Cloud reports whether the room is on the WhatsApp Cloud API.
func (r Room) Cloud() bool { return r.Channel == ChannelWhatsAppCloud }

// ListRoomsParams filters ListRooms. Zero values are left out.
type ListRoomsParams struct {
	ListParams
	Query    string
	Status   string
	Channels []string
}

// ListRooms lists or searches rooms.
func (c *Client) ListRooms(ctx context.Context, p ListRoomsParams) (Page[Room], error) {
	q := url.Values{}
	p.apply(q)
	if p.Query != "" {
		q.Set("query", p.Query)
	}
	if p.Status != "" {
		q.Set("status", p.Status)
	}
	for _, ch := range p.Channels {
		q.Add("channels[]", ch)
	}
	var out []Room
	pg, err := c.do(ctx, call{method: http.MethodGet, path: "/rooms", query: q}, &out)
	return Page[Room]{Items: out, Pagination: pg}, err
}

// GetRoom reads one room.
func (c *Client) GetRoom(ctx context.Context, id string) (Room, error) {
	var out Room
	_, err := c.do(ctx, call{method: http.MethodGet, path: "/rooms/" + segment(id)}, &out)
	return out, err
}

// RoomHistory lists a room's messages. The entries are returned as Qontak
// sent them, because their shape varies with the message type.
func (c *Client) RoomHistory(ctx context.Context, id string, p ListParams) (Page[json.RawMessage], error) {
	q := url.Values{}
	p.apply(q)
	var out []json.RawMessage
	pg, err := c.do(ctx, call{method: http.MethodGet, path: "/rooms/" + segment(id) + "/histories", query: q}, &out)
	return Page[json.RawMessage]{Items: out, Pagination: pg}, err
}

// MarkRoomRead marks every message of a room as read.
func (c *Client) MarkRoomRead(ctx context.Context, id string) error {
	_, err := c.do(ctx, call{method: http.MethodPut, path: "/rooms/" + segment(id) + "/mark_all_as_read"}, nil)
	return err
}

// ResolveRoom marks a room as resolved.
func (c *Client) ResolveRoom(ctx context.Context, id string) error {
	_, err := c.do(ctx, call{method: http.MethodPut, path: "/rooms/" + segment(id) + "/resolve"}, nil)
	return err
}
