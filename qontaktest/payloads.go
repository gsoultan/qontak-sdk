package qontaktest

import (
	"encoding/json"
	"time"
)

// CustomerMessage builds a receive_message_from_customer webhook body for a
// text message from the given number in the given room.
func CustomerMessage(roomID, messageID, fromNumber, fromName, text string, cloud bool, at time.Time) []byte {
	channel := "wa"
	if cloud {
		channel = "wa_cloud"
	}
	return mustJSON(map[string]any{
		"id": messageID, "type": "text", "room_id": roomID, "is_campaign": false,
		"sender_id": "customer-" + fromNumber, "sender_type": "Models::Customer",
		"participant_type": "customer", "text": text, "status": "received",
		"external_id": "wamid." + messageID, "local_id": nil, "created_at": at.UTC().Format(time.RFC3339Nano),
		"url": "", "reply": nil,
		"room": map[string]any{
			"id": roomID, "name": fromName, "status": "unassigned", "channel": channel,
			"account_uniq_id": fromNumber, "channel_integration_id": IntegrationID,
			"session_at": at.UTC().Format(time.RFC3339Nano), "unread_count": 1,
			"created_at": at.UTC().Format(time.RFC3339Nano), "updated_at": at.UTC().Format(time.RFC3339Nano),
		},
		"sender":              map[string]any{"name": fromName},
		"channel_integration": map[string]any{"id": IntegrationID, "target_channel": channel},
		"data_event":          "receive_message_from_customer",
		"webhook_event":       "message_interaction",
	})
}

// MessageStatus builds a status_message webhook body.
func MessageStatus(roomID, messageID, status string, at time.Time) []byte {
	return mustJSON(map[string]any{
		"id": messageID, "type": "text", "room_id": roomID, "status": status,
		"created_at":    at.UTC().Format(time.RFC3339Nano),
		"room":          map[string]any{"id": roomID, "channel": "wa", "channel_integration_id": IntegrationID},
		"data_event":    "status_message",
		"webhook_event": "message_interaction",
	})
}

// BroadcastStatus builds a broadcast_log_status webhook body. errText is
// used for a failed status.
func BroadcastStatus(broadcastID, logID, number, status, errText string, at time.Time) []byte {
	body := map[string]any{
		"id": logID, "messages_broadcast_id": broadcastID, "contact_phone_number": number,
		"status": status, "whatsapp_message_id": "wamid." + logID,
		"channel_integration_id": IntegrationID, "created_at": at.UTC().Format(time.RFC3339Nano),
		"data_event": "broadcast_log_status", "webhook_event": "message_interaction",
	}
	if status == "failed" {
		body["whatsapp_error_message"] = errText
		body["messages_response"] = map[string]any{"failed": map[string]any{"statuses": []any{map[string]any{
			"id": "wamid." + logID, "status": "failed", "recipient_id": number,
			"errors": []any{map[string]any{"code": 131026, "title": "Message undeliverable", "message": errText}},
		}}}}
	}
	return mustJSON(body)
}

// TemplateStatus builds a WABA interaction body for a template.
func TemplateStatus(id, name, status string) []byte {
	return mustJSON(map[string]any{
		"id": id, "name": name, "language": "id", "status": status, "category": "UTILITY",
		"body": "Hi {{1}}", "header": nil, "footer": nil, "buttons": []any{},
	})
}

// Verify is the body Qontak sends to check a webhook URL.
func Verify() []byte { return []byte(`{"verify_info":"test_validation_payload"}`) }

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
