package event_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/gsoultan/qontak-sdk/event"
	"github.com/gsoultan/qontak-sdk/qontaktest"
)

func TestParse(t *testing.T) {
	at := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		body  []byte
		kind  event.Kind
		check func(t *testing.T, ev event.Event)
	}{
		{"verify", qontaktest.Verify(), event.KindVerify, nil},
		{"customer message", qontaktest.CustomerMessage("room-1", "msg-1", "6281234", "Budi", "halo", true, at), event.KindCustomerMessage,
			func(t *testing.T, ev event.Event) {
				m := ev.Message
				if m.Text != "halo" || m.RoomID != "room-1" || m.Room.AccountUniqID != "6281234" || !m.Room.Cloud() || m.Sender.Name != "Budi" || !m.CreatedAt.Equal(at) {
					t.Fatalf("message = %+v", m)
				}
			}},
		{"message status", qontaktest.MessageStatus("room-1", "msg-2", "read", at), event.KindMessageStatus,
			func(t *testing.T, ev event.Event) {
				if ev.Message.Status != "read" || ev.Message.ID != "msg-2" {
					t.Fatalf("message = %+v", ev.Message)
				}
			}},
		{"broadcast failed", qontaktest.BroadcastStatus("b-1", "log-1", "6281", "failed", "number not on WhatsApp", at), event.KindBroadcastStatus,
			func(t *testing.T, ev event.Event) {
				b := ev.Broadcast
				if b.Status != "failed" || b.ErrorText() != "number not on WhatsApp" || len(b.Errors()) != 1 || b.Errors()[0].Code != 131026 {
					t.Fatalf("broadcast = %+v", b)
				}
			}},
		{"broadcast delivered", qontaktest.BroadcastStatus("b-1", "log-1", "6281", "delivered", "", at), event.KindBroadcastStatus,
			func(t *testing.T, ev event.Event) {
				if ev.Broadcast.ErrorText() != "" {
					t.Fatal("delivered has an error")
				}
			}},
		{"template", qontaktest.TemplateStatus("t-1", "order_ready", "APPROVED"), event.KindTemplateStatus,
			func(t *testing.T, ev event.Event) {
				if !ev.Template.Approved() || ev.Template.Name != "order_ready" {
					t.Fatalf("template = %+v", ev.Template)
				}
			}},
		{"room", []byte(`{"id":"r","data_event":"room_resolved","webhook_event":"room_interaction"}`), event.KindRoom, nil},
		{"unknown", []byte(`{"hello":"world"}`), event.KindUnknown, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := event.Parse(tc.body)
			if err != nil {
				t.Fatal(err)
			}
			if ev.Kind != tc.kind {
				t.Fatalf("kind = %v, want %v", ev.Kind, tc.kind)
			}
			if !bytes.Equal(ev.Raw, tc.body) {
				t.Fatal("raw not kept")
			}
			if tc.check != nil {
				tc.check(t, ev)
			}
		})
	}
}

func TestParseRejects(t *testing.T) {
	if _, err := event.Parse([]byte(`not json`)); err == nil {
		t.Fatal("bad JSON accepted")
	}
	if _, err := event.Parse(bytes.Repeat([]byte(" "), event.MaxPayloadBytes+1)); err != event.ErrTooLarge {
		t.Fatalf("err = %v", err)
	}
}
