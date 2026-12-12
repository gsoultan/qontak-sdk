# qontak-sdk

A Go client for the [Qontak Omnichannel Hub API](https://docs.qontak.com/docs/omnichannel-hub/cd5e0c8aa2bc1-overview),
served through the Mekari API gateway at `https://api.mekari.com`.

It covers WhatsApp on Qontak Chat:

| Area | Calls |
| --- | --- |
| Channel integrations | `ListIntegrations`, `GetIntegration`, `ListWhatsAppIntegrations` |
| Message templates | `ListWhatsAppTemplates`, `AllWhatsAppTemplates`, `GetWhatsAppTemplate`, `CreateWhatsAppTemplate`, `ListTemplateCategories`, `ListTemplateLanguages` |
| Template sends | `SendDirect` (one number), `SendBulk` (a contact list), `GetBroadcast`, `ListBroadcasts`, `BroadcastLog` |
| Contact lists | `CreateContactList`, `GetContactList`, `ListContactLists`, and `ContactListCSV` to write the file |
| Conversations | `SendSessionMessage` (text or media into a room, as agent or bot, WhatsApp or WhatsApp Cloud), `ListRooms`, `GetRoom`, `RoomHistory`, `MarkRoomRead`, `ResolveRoom` |
| Files | `UploadFile` (Qontak's CDN) |
| Webhook settings | `SetMessageInteractions`, `SetWABAInteractions`, `GetWABAInteractions` |

The `event` package parses the webhooks Qontak sends, and `qontaktest` is a
fake Qontak API for tests.

## Credentials

Create an application at <https://developers.mekari.com>, choose the Qontak
Chat scopes it needs, and note its client ID and client secret. Every request
is signed with them (Mekari HMAC: an HMAC-SHA256 over the `Date` header and the
request line).

## Sending

```go
c, err := qontak.New(clientID, clientSecret)

// The WhatsApp number to send from. Cloud() tells which API it is on.
numbers, err := c.ListWhatsAppIntegrations(ctx)

// An approved template to one number, with literal values.
b, err := c.SendDirect(ctx, qontak.DirectBroadcast{
	ToName:               "Budi",
	ToNumber:             "6281234567890",
	MessageTemplateID:    templateID,
	ChannelIntegrationID: numbers[0].ID,
	Language:             qontak.Language{Code: "id"},
	Parameters: qontak.Parameters{Body: []qontak.BodyParam{
		{Key: "1", Value: "name", ValueText: "Budi"},
	}},
})
```

To many numbers at once, upload a contact list and broadcast to it. Qontak
takes one upload per organization every five minutes, up to 20,000 rows, and
fills each `{{n}}` from a column of the list:

```go
data, err := qontak.ContactListCSV([]string{"invoice"}, recipients)
list, err := c.CreateContactList(ctx, "April invoices", bytes.NewReader(data))
// Wait for GetContactList(...).Done(), then:
b, err := c.SendBulk(ctx, qontak.BulkBroadcast{
	Name: "April invoices", MessageTemplateID: templateID,
	ContactListID: list.ID, ChannelIntegrationID: numbers[0].ID,
	Parameters: qontak.Parameters{Body: []qontak.BodyParam{
		{Key: "1", Value: "full_name"}, {Key: "2", Value: "invoice"},
	}},
})
```

## Replying

WhatsApp takes free text and media only within 24 hours of the customer's last
message. Reply into the customer's room (its ID arrives on the webhook):

```go
_, err := c.SendSessionMessage(ctx, qontak.SessionMessage{
	RoomID: roomID,
	Cloud:  room.Cloud(),
	Type:   qontak.MessageText,
	Text:   "Thanks, we are on it.",
})
```

## Receiving

Point the message webhooks at your URL, then parse what arrives:

```go
_, err := c.SetMessageInteractions(ctx, qontak.MessageInteractions{
	ReceiveMessageFromCustomer: true,
	StatusMessage:              true,
	BroadcastLogStatus:         true,
	URL:                        "https://example.com/hooks/qontak/<long random secret>",
})

ev, err := event.Parse(body)
switch ev.Kind {
case event.KindVerify: // Qontak checking the URL: answer 200.
case event.KindCustomerMessage: // ev.Message
case event.KindMessageStatus: // ev.Message.Status
case event.KindBroadcastStatus: // ev.Broadcast
case event.KindTemplateStatus: // ev.Template
}
```

Qontak does not sign webhooks, so keep the URL secret, and answer within five
seconds.

## Errors

A non-2xx answer is an `*qontak.APIError`. `Temporary()` is true for 429,
408 and 5xx. A transport error on a send leaves its outcome unknown: sending
again can deliver the message twice.
