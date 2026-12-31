package qontak_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	qontak "github.com/gsoultan/qontak-sdk"
	"github.com/gsoultan/qontak-sdk/qontaktest"
)

func TestSignatureMatchesIndependentVectors(t *testing.T) {
	// Vectors computed with Python's hmac module, outside this code.
	s := qontak.NewSigner("client", "secret-123")
	date := "Fri, 02 Oct 2026 08:00:00 GMT"
	tests := []struct {
		name, method, target, want string
	}{
		{"post", "POST", "/qontak/chat/v1/broadcasts/whatsapp/direct", "mhYsMoEpyQkBCtSSTNJM2UNSVIS8lqpR1FKWJT6qReg="},
		{"get with query", "GET", "/qontak/chat/v1/integrations?limit=10&target_channel=wa", "mKzDiUv+tLN1Mp9f/c/lPwJQTATFLHE1exWDwSkA6jE="},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.Signature(date, tc.method, tc.target); got != tc.want {
				t.Fatalf("signature = %s, want %s", got, tc.want)
			}
		})
	}
	h := s.Authorization(date, "POST", "/x")
	if !strings.HasPrefix(h, `hmac username="client", algorithm="hmac-sha256", headers="date request-line", signature="`) {
		t.Fatalf("authorization header = %s", h)
	}
}

func TestNewRefusesUnsafeConfig(t *testing.T) {
	tests := []struct {
		name string
		id   string
		sec  string
		opts []qontak.Option
	}{
		{"no id", "", "s", nil},
		{"no secret", "i", "", nil},
		{"plain http", "i", "s", []qontak.Option{qontak.WithBaseURL("http://example.com")}},
		{"userinfo", "i", "s", []qontak.Option{qontak.WithBaseURL("https://u:p@example.com")}},
		{"query", "i", "s", []qontak.Option{qontak.WithBaseURL("https://example.com?x=1")}},
		{"ftp", "i", "s", []qontak.Option{qontak.WithBaseURL("ftp://example.com")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := qontak.New(tc.id, tc.sec, tc.opts...); err == nil {
				t.Fatal("New accepted an unsafe configuration")
			}
		})
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("signed request reached the redirect target")
		}
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer srv.Close()
	c, err := qontak.New("i", "s", qontak.WithBaseURL(srv.URL), qontak.WithInsecureHTTP())
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.ListIntegrations(t.Context(), qontak.ListIntegrationsParams{})
	var ae *qontak.APIError
	if !errors.As(err, &ae) || ae.StatusCode != http.StatusFound {
		t.Fatalf("err = %v, want a 302 APIError", err)
	}
}

func TestResponseIsBounded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("a"), 4096))
	}))
	defer srv.Close()
	c, _ := qontak.New("i", "s", qontak.WithBaseURL(srv.URL), qontak.WithInsecureHTTP(), qontak.WithMaxResponseBytes(1024))
	if _, err := c.GetRoom(t.Context(), "r"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("err = %v, want a size error", err)
	}
}

func TestErrorClassification(t *testing.T) {
	srv := qontaktest.New()
	defer srv.Close()
	c := srv.Client()
	tests := []struct {
		name      string
		status    int
		body      string
		temporary bool
		message   string
	}{
		{"rate limited", 429, `{"message":"Too many requests"}`, true, "Too many requests"},
		{"server error", 502, `<html>bad gateway</html>`, true, ""},
		{"validation", 422, `{"status":"error","error":{"code":422,"messages":["to_number is invalid"]}}`, false, "to_number is invalid"},
		{"unauthorized", 401, `{"message":"HMAC signature cannot be verified"}`, false, "HMAC signature cannot be verified"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv.Fail("GET /integrations", qontaktest.Failure{Status: tc.status, Body: tc.body})
			_, err := c.ListIntegrations(t.Context(), qontak.ListIntegrationsParams{})
			var ae *qontak.APIError
			if !errors.As(err, &ae) {
				t.Fatalf("err = %v, want APIError", err)
			}
			if ae.Temporary() != tc.temporary || qontak.IsTemporary(err) != tc.temporary {
				t.Fatalf("temporary = %v, want %v", ae.Temporary(), tc.temporary)
			}
			if ae.Message != tc.message {
				t.Fatalf("message = %q, want %q", ae.Message, tc.message)
			}
			if tc.status == 429 && ae.RetryAfter != time.Second {
				t.Fatalf("retry after = %v", ae.RetryAfter)
			}
		})
	}
}

func TestIntegrationPhone(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"on-premise", `{"target_channel":"wa","settings":{"server_wa_id":"6281100000000"}}`, "6281100000000"},
		{"cloud", `{"target_channel":"wa_cloud","settings":{"account_name":"Test","phone_number":"+62 851-0000-0000","phone_number_id":"3740060059368798"}}`, "+62 851-0000-0000"},
		{"none", `{"target_channel":"wa_cloud","settings":{}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in qontak.Integration
			if err := json.Unmarshal([]byte(tc.body), &in); err != nil {
				t.Fatal(err)
			}
			if got := in.Phone(); got != tc.want {
				t.Errorf("Phone() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIntegrationsAndTemplates(t *testing.T) {
	srv := qontaktest.New()
	defer srv.Close()
	c := srv.Client()
	ins, err := c.ListWhatsAppIntegrations(t.Context())
	if err != nil || len(ins) != 1 {
		t.Fatalf("integrations = %v, %v", ins, err)
	}
	if ins[0].Cloud() || ins[0].Settings.ServerWaID == "" {
		t.Fatalf("integration = %+v", ins[0])
	}
	tpls, err := c.AllWhatsAppTemplates(t.Context())
	if err != nil || len(tpls) != 1 {
		t.Fatalf("templates = %v, %v", tpls, err)
	}
	if got := strings.Join(tpls[0].BodyVariables(), ","); got != "1,2" {
		t.Fatalf("variables = %s", got)
	}
	one, err := c.GetWhatsAppTemplate(t.Context(), qontaktest.TemplateID)
	if err != nil || one.Name != "invoice_ready" {
		t.Fatalf("template = %+v, %v", one, err)
	}
	if _, err := c.CreateWhatsAppTemplate(t.Context(), qontak.CreateTemplateRequest{
		Name: "order_ready", Category: "UTILITY",
		Attributes: []qontak.TemplateTranslation{{Language: "id", Components: []qontak.TemplateComponent{{Type: "BODY", Text: "Order {{1}} is ready"}}}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListTemplateCategories(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListTemplateLanguages(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestPlaceholders(t *testing.T) {
	tests := []struct{ in, want string }{
		{"no vars", ""},
		{"{{2}} then {{1}} and {{ 2 }}", "1,2"},
		{"{{10}} {{9}}", "9,10"},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			if got := strings.Join(qontak.Placeholders(tc.in), ","); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSendDirect(t *testing.T) {
	srv := qontaktest.New()
	defer srv.Close()
	c := srv.Client()
	b, err := c.SendDirect(t.Context(), qontak.DirectBroadcast{
		ToName: "Budi", ToNumber: "6281234567890",
		MessageTemplateID: qontaktest.TemplateID, ChannelIntegrationID: qontaktest.IntegrationID,
		Language: qontak.Language{Code: "id"},
		Parameters: qontak.Parameters{Body: []qontak.BodyParam{
			{Key: "1", Value: "name", ValueText: "Budi"}, {Key: "2", Value: "invoice", ValueText: "INV-1"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.ID == "" {
		t.Fatal("no broadcast id")
	}
	reqs := srv.RequestsTo("POST /broadcasts/whatsapp/direct")
	if len(reqs) != 1 {
		t.Fatalf("requests = %d", len(reqs))
	}
	var sent map[string]any
	_ = json.Unmarshal(reqs[0].JSON, &sent)
	if sent["to_number"] != "6281234567890" || sent["language"].(map[string]any)["code"] != "id" {
		t.Fatalf("sent = %s", reqs[0].JSON)
	}
	log, err := c.BroadcastLog(t.Context(), b.ID, qontak.ListParams{})
	if err != nil || len(log.Items) != 1 || log.Items[0].Status != qontak.DeliveryPending {
		t.Fatalf("log = %+v, %v", log, err)
	}

	if _, err := c.SendDirect(t.Context(), qontak.DirectBroadcast{ToNumber: "1"}); err == nil {
		t.Fatal("SendDirect accepted a request without a template")
	}
}

func TestBulkThroughContactList(t *testing.T) {
	srv := qontaktest.New()
	defer srv.Close()
	c := srv.Client()
	csvData, err := qontak.ContactListCSV([]string{"invoice"}, []qontak.Recipient{
		{PhoneNumber: "6281", FullName: "A, Jr.", Variables: map[string]string{"invoice": "INV-1"}},
		{PhoneNumber: "6282", FullName: "B", Variables: map[string]string{"invoice": "INV-2"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(csvData), "phone_number,full_name,invoice\n6281,\"A, Jr.\",INV-1\n") {
		t.Fatalf("csv = %q", csvData)
	}
	list, err := c.CreateContactList(t.Context(), "april invoices", bytes.NewReader(csvData))
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.GetContactList(t.Context(), list.ID)
	if err != nil || !got.Done() || got.ContactsCountSuccess != 2 {
		t.Fatalf("list = %+v, %v", got, err)
	}
	b, err := c.SendBulk(t.Context(), qontak.BulkBroadcast{
		Name: "april", MessageTemplateID: qontaktest.TemplateID, ContactListID: list.ID,
		ChannelIntegrationID: qontaktest.IntegrationID,
		Parameters:           qontak.Parameters{Body: []qontak.BodyParam{{Key: "1", Value: "full_name"}, {Key: "2", Value: "invoice"}}},
	})
	if err != nil || b.ExecuteStatus != "todo" {
		t.Fatalf("broadcast = %+v, %v", b, err)
	}
	if _, err := c.GetBroadcast(t.Context(), b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendBulk(t.Context(), qontak.BulkBroadcast{Name: "x", MessageTemplateID: "t", ContactListID: "l", ChannelIntegrationID: "c", ExecuteType: qontak.ExecuteSpecific}); err == nil {
		t.Fatal("scheduled bulk without send_at was accepted")
	}
}

func TestContactListCSVRejectsBadInput(t *testing.T) {
	tests := []struct {
		name string
		cols []string
		rows []qontak.Recipient
	}{
		{"empty", nil, nil},
		{"bad column", []string{"Customer Name"}, []qontak.Recipient{{PhoneNumber: "1"}}},
		{"reserved column", []string{"phone_number"}, []qontak.Recipient{{PhoneNumber: "1"}}},
		{"no number", nil, []qontak.Recipient{{FullName: "x"}}},
		{"too many", nil, make([]qontak.Recipient, qontak.MaxContactListRows+1)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := qontak.ContactListCSV(tc.cols, tc.rows); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestSessionMessagesPickTheEndpoint(t *testing.T) {
	srv := qontaktest.New()
	defer srv.Close()
	c := srv.Client()
	srv.AddRoom(qontak.Room{ID: "room-0000-on-prem", Channel: qontak.ChannelWhatsApp})
	srv.AddRoom(qontak.Room{ID: "room-0000-cloud", Channel: qontak.ChannelWhatsAppCloud})
	tests := []struct {
		name  string
		msg   qontak.SessionMessage
		route string
	}{
		{"agent text", qontak.SessionMessage{RoomID: "room-0000-on-prem", Type: qontak.MessageText, Text: "hi"}, "POST /messages/whatsapp"},
		{"bot text", qontak.SessionMessage{RoomID: "room-0000-on-prem", As: qontak.AsBot, Type: qontak.MessageText, Text: "hi"}, "POST /messages/whatsapp/bot"},
		{"cloud text", qontak.SessionMessage{RoomID: "room-0000-cloud", Cloud: true, Type: qontak.MessageText, Text: "hi", LocalID: "l1"}, "POST /messages/wa_cloud"},
		{"cloud file", qontak.SessionMessage{RoomID: "room-0000-cloud", Cloud: true, Type: qontak.MessageDocument, File: strings.NewReader("%PDF"), FileName: "a.pdf"}, "POST /messages/wa_cloud"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := len(srv.RequestsTo(tc.route))
			m, err := c.SendSessionMessage(t.Context(), tc.msg)
			if err != nil {
				t.Fatal(err)
			}
			if m.RoomID != tc.msg.RoomID {
				t.Fatalf("room = %s", m.RoomID)
			}
			reqs := srv.RequestsTo(tc.route)
			if len(reqs) != before+1 {
				t.Fatalf("no request to %s", tc.route)
			}
			if tc.msg.File != nil && string(reqs[len(reqs)-1].Files["file"]) != "%PDF" {
				t.Fatal("file not sent")
			}
		})
	}
	if _, err := c.SendSessionMessage(t.Context(), qontak.SessionMessage{RoomID: "r", Type: qontak.MessageImage}); err == nil {
		t.Fatal("media message without media accepted")
	}
}

func TestRoomsUploadAndWebhookSettings(t *testing.T) {
	srv := qontaktest.New()
	defer srv.Close()
	c := srv.Client()
	srv.AddRoom(qontak.Room{ID: "room-0000-a", Channel: qontak.ChannelWhatsApp, UnreadCount: 3})
	if err := c.MarkRoomRead(t.Context(), "room-0000-a"); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveRoom(t.Context(), "room-0000-a"); err != nil {
		t.Fatal(err)
	}
	rm, err := c.GetRoom(t.Context(), "room-0000-a")
	if err != nil || rm.Status != "resolved" || rm.UnreadCount != 0 {
		t.Fatalf("room = %+v, %v", rm, err)
	}
	if _, err := c.RoomHistory(t.Context(), "room-0000-a", qontak.ListParams{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListRooms(t.Context(), qontak.ListRoomsParams{Channels: []string{"wa"}}); err != nil {
		t.Fatal(err)
	}
	up, err := c.UploadFile(t.Context(), "a.png", strings.NewReader("png"))
	if err != nil || up.URL == "" {
		t.Fatalf("upload = %+v, %v", up, err)
	}
	ws, err := c.SetMessageInteractions(t.Context(), qontak.MessageInteractions{
		ReceiveMessageFromCustomer: true, StatusMessage: true, BroadcastLogStatus: true, URL: "https://panmail.example/hook",
	})
	if err != nil || !ws.ReceiveMessageFromCustomer.Enabled || ws.ReceiveMessageFromCustomer.URL() != "https://panmail.example/hook" {
		t.Fatalf("settings = %+v, %v", ws, err)
	}
	ws, err = c.SetWABAInteractions(t.Context(), true, "https://panmail.example/hook")
	if err != nil || !ws.StatusTemplate.Enabled {
		t.Fatalf("waba = %+v, %v", ws, err)
	}
	if _, err := c.SetMessageInteractions(t.Context(), qontak.MessageInteractions{URL: "not a url"}); err == nil {
		t.Fatal("bad webhook URL accepted")
	}
}

func TestBadSignatureIsRefused(t *testing.T) {
	srv := qontaktest.New()
	defer srv.Close()
	c, _ := qontak.New(qontaktest.ClientID, "wrong", qontak.WithBaseURL(srv.URL), qontak.WithInsecureHTTP())
	_, err := c.ListIntegrations(t.Context(), qontak.ListIntegrationsParams{})
	var ae *qontak.APIError
	if !errors.As(err, &ae) || !ae.Unauthorized() {
		t.Fatalf("err = %v, want 401", err)
	}
}
