package qontaktest

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	qontak "github.com/gsoultan/qontak-sdk"
)

// route answers a request whose signature passed. s.mu is held.
func (s *Server) route(w http.ResponseWriter, r *http.Request, req Request) {
	path := strings.TrimPrefix(r.URL.Path, prefix)
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && path == "/integrations":
		var out []qontak.Integration
		want := r.URL.Query().Get("target_channel")
		for _, in := range s.Integrations {
			if want == "" || in.TargetChannel == want {
				out = append(out, in)
			}
		}
		writeData(w, http.StatusOK, nonNil(out), len(out))
	case r.Method == http.MethodGet && len(parts) == 2 && parts[0] == "integrations":
		for _, in := range s.Integrations {
			if in.ID == parts[1] {
				writeData(w, http.StatusOK, in, -1)
				return
			}
		}
		writeErr(w, http.StatusNotFound, "integration not found")

	case r.Method == http.MethodGet && path == "/templates/whatsapp":
		writeData(w, http.StatusOK, nonNil(s.Templates), len(s.Templates))
	case r.Method == http.MethodPost && path == "/templates/whatsapp":
		var body qontak.CreateTemplateRequest
		if json.Unmarshal(req.JSON, &body) != nil || body.Name == "" || len(body.Attributes) == 0 {
			writeErr(w, http.StatusUnprocessableEntity, "name and attributes are required")
			return
		}
		t := qontak.Template{ID: s.nextID(), Name: body.Name, Category: body.Category, Status: qontak.TemplatePending, Language: body.Attributes[0].Language}
		for _, c := range body.Attributes[0].Components {
			if c.Type == "BODY" {
				t.Body = c.Text
			}
		}
		s.Templates = append(s.Templates, t)
		writeData(w, http.StatusCreated, t, -1)
	case r.Method == http.MethodGet && path == "/templates/category":
		writeData(w, http.StatusOK, []map[string]string{{"name": "Utility", "value": "UTILITY"}, {"name": "Marketing", "value": "MARKETING"}, {"name": "Authentication", "value": "AUTHENTICATION"}}, -1)
	case r.Method == http.MethodGet && path == "/templates/language":
		writeData(w, http.StatusOK, []map[string]string{{"name": "Indonesian", "value": "id"}, {"name": "English", "value": "en"}}, -1)
	case r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "templates" && parts[2] == "whatsapp":
		for _, t := range s.Templates {
			if t.ID == parts[1] {
				writeData(w, http.StatusOK, t, -1)
				return
			}
		}
		writeErr(w, http.StatusNotFound, "template not found")

	case r.Method == http.MethodPost && path == "/broadcasts/whatsapp/direct":
		s.direct(w, req)
	case r.Method == http.MethodPost && path == "/broadcasts/whatsapp":
		s.bulk(w, req)
	case r.Method == http.MethodGet && path == "/broadcasts/whatsapp":
		out := make([]qontak.Broadcast, 0, len(s.Broadcasts))
		for _, b := range s.Broadcasts {
			out = append(out, b)
		}
		writeData(w, http.StatusOK, out, len(out))
	case r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "broadcasts" && parts[2] == "whatsapp":
		b, ok := s.Broadcasts[parts[1]]
		if !ok {
			writeErr(w, http.StatusNotFound, "broadcast not found")
			return
		}
		writeData(w, http.StatusOK, b, -1)
	case r.Method == http.MethodGet && len(parts) == 4 && parts[0] == "broadcasts" && parts[3] == "log":
		logs := s.Logs[parts[1]]
		writeData(w, http.StatusOK, nonNil(logs), len(logs))

	case r.Method == http.MethodPost && path == "/contacts/contact_lists/async":
		s.contactList(w, req)
	case r.Method == http.MethodGet && path == "/contacts/contact_lists":
		out := make([]qontak.ContactList, 0, len(s.ContactLists))
		for _, l := range s.ContactLists {
			out = append(out, l)
		}
		writeData(w, http.StatusOK, out, len(out))
	case r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "contacts" && parts[1] == "contact_lists":
		l, ok := s.ContactLists[parts[2]]
		if !ok {
			writeErr(w, http.StatusNotFound, "contact list not found")
			return
		}
		writeData(w, http.StatusOK, l, -1)

	case r.Method == http.MethodPost && parts[0] == "messages":
		s.message(w, req, parts)
	case r.Method == http.MethodPost && path == "/file_uploader":
		name := "upload.bin"
		if len(req.Files["file"]) == 0 {
			writeErr(w, http.StatusUnprocessableEntity, "file is required")
			return
		}
		writeData(w, http.StatusCreated, qontak.UploadedFile{Filename: name, URL: s.URL + "/cdn/" + s.nextID()}, -1)

	case r.Method == http.MethodGet && path == "/rooms":
		out := make([]qontak.Room, 0, len(s.Rooms))
		for _, rm := range s.Rooms {
			out = append(out, rm)
		}
		writeData(w, http.StatusOK, out, len(out))
	case len(parts) >= 2 && parts[0] == "rooms":
		rm, ok := s.Rooms[parts[1]]
		if !ok {
			writeErr(w, http.StatusNotFound, "room not found")
			return
		}
		switch {
		case r.Method == http.MethodGet && len(parts) == 2:
			writeData(w, http.StatusOK, rm, -1)
		case r.Method == http.MethodGet && len(parts) == 3 && parts[2] == "histories":
			writeData(w, http.StatusOK, []any{}, 0)
		case r.Method == http.MethodPut && len(parts) == 3 && parts[2] == "mark_all_as_read":
			rm.UnreadCount = 0
			s.Rooms[rm.ID] = rm
			writeData(w, http.StatusOK, rm, -1)
		case r.Method == http.MethodPut && len(parts) == 3 && parts[2] == "resolve":
			rm.Status = "resolved"
			s.Rooms[rm.ID] = rm
			writeData(w, http.StatusOK, rm, -1)
		default:
			writeErr(w, http.StatusNotFound, "not found")
		}

	case r.Method == http.MethodPut && path == "/message_interactions":
		var m qontak.MessageInteractions
		_ = json.Unmarshal(req.JSON, &m)
		s.Webhooks["receive_message_from_customer"] = toggle(m.ReceiveMessageFromCustomer, "message_interaction", m.URL)
		s.Webhooks["receive_message_from_agent"] = toggle(m.ReceiveMessageFromAgent, "message_interaction", m.URL)
		s.Webhooks["status_message"] = toggle(m.StatusMessage, "message_interaction", m.URL)
		s.Webhooks["broadcast_log_status"] = toggle(m.BroadcastLogStatus, "message_interaction", m.URL)
		writeData(w, http.StatusOK, s.Webhooks, -1)
	case r.Method == http.MethodPut && path == "/waba_interactions":
		var b struct {
			StatusTemplate bool   `json:"status_template"`
			URL            string `json:"url"`
		}
		_ = json.Unmarshal(req.JSON, &b)
		s.Webhooks["status_template"] = toggle(b.StatusTemplate && b.URL != "", "waba_interaction", b.URL)
		writeData(w, http.StatusOK, s.Webhooks, -1)
	case r.Method == http.MethodGet && path == "/waba_interactions":
		writeData(w, http.StatusOK, s.Webhooks, -1)
	default:
		writeErr(w, http.StatusNotFound, "not found")
	}
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func toggle(on bool, event, url string) map[string]any {
	hooks := []map[string]string{}
	if url != "" {
		hooks = append(hooks, map[string]string{"id": "hook-" + event, "event": event, "url": url})
	}
	return map[string]any{"enabled": on, "webhooks": hooks}
}

func (s *Server) template(id string) (qontak.Template, bool) {
	for _, t := range s.Templates {
		if t.ID == id {
			return t, true
		}
	}
	return qontak.Template{}, false
}

func (s *Server) integration(id string) bool {
	for _, in := range s.Integrations {
		if in.ID == id {
			return true
		}
	}
	return false
}

func (s *Server) direct(w http.ResponseWriter, req Request) {
	var d qontak.DirectBroadcast
	if json.Unmarshal(req.JSON, &d) != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	t, ok := s.template(d.MessageTemplateID)
	switch {
	case !ok:
		writeErr(w, http.StatusUnprocessableEntity, "message template not found")
		return
	case !t.Approved():
		writeErr(w, http.StatusUnprocessableEntity, "message template is not approved")
		return
	case !s.integration(d.ChannelIntegrationID):
		writeErr(w, http.StatusUnprocessableEntity, "channel integration not found")
		return
	case d.ToNumber == "" && d.ToExtUserID == "":
		writeErr(w, http.StatusUnprocessableEntity, "to_number is required")
		return
	case len(d.Parameters.Body) != len(t.BodyVariables()):
		writeErr(w, http.StatusUnprocessableEntity, "parameters do not match the template")
		return
	}
	b := qontak.Broadcast{
		ID: s.nextID(), Name: d.ToName, ChannelIntegrationID: d.ChannelIntegrationID,
		ContactID: s.nextID(), TargetChannel: qontak.ChannelWhatsApp, CreatedAt: time.Now().UTC(),
		MessageStatusCount: qontak.StatusCount{Pending: 1}, MessageTemplate: &t,
	}
	s.Broadcasts[b.ID] = b
	s.Logs[b.ID] = []qontak.BroadcastLogEntry{{
		ID: s.nextID(), MessagesBroadcastID: b.ID, ContactPhoneNumber: d.ToNumber,
		ContactFullName: d.ToName, Status: qontak.DeliveryPending, CreatedAt: b.CreatedAt,
	}}
	writeData(w, http.StatusCreated, b, -1)
}

func (s *Server) bulk(w http.ResponseWriter, req Request) {
	var bb qontak.BulkBroadcast
	if json.Unmarshal(req.JSON, &bb) != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	t, ok := s.template(bb.MessageTemplateID)
	l, lok := s.ContactLists[bb.ContactListID]
	switch {
	case !ok || !t.Approved():
		writeErr(w, http.StatusUnprocessableEntity, "message template is not approved")
		return
	case !lok || l.Progress != qontak.ListSuccess:
		writeErr(w, http.StatusUnprocessableEntity, "contact list is not ready")
		return
	case !s.integration(bb.ChannelIntegrationID):
		writeErr(w, http.StatusUnprocessableEntity, "channel integration not found")
		return
	}
	id := l.ID
	b := qontak.Broadcast{
		ID: s.nextID(), Name: bb.Name, ChannelIntegrationID: bb.ChannelIntegrationID, ContactListID: &id,
		TargetChannel: qontak.ChannelWhatsApp, ExecuteStatus: "todo", ExecuteType: bb.ExecuteType,
		SendAt: bb.SendAt, CreatedAt: time.Now().UTC(), MessageTemplate: &t,
		MessageStatusCount: qontak.StatusCount{Pending: l.ContactsCountSuccess},
	}
	s.Broadcasts[b.ID] = b
	writeData(w, http.StatusOK, b, -1)
}

func (s *Server) contactList(w http.ResponseWriter, req Request) {
	csv := req.Files["file"]
	if req.Form["name"] == "" || req.Form["source_type"] != "spreadsheet" || len(csv) == 0 {
		writeErr(w, http.StatusUnprocessableEntity, "name, source_type and file are required")
		return
	}
	lines := strings.Split(strings.TrimSpace(string(csv)), "\n")
	header := strings.Split(strings.TrimSpace(lines[0]), ",")
	l := qontak.ContactList{
		ID: s.nextID(), Name: req.Form["name"], SourceType: "spreadsheet",
		ContactsCount: len(lines) - 1, Progress: qontak.ListProcessing, CreatedAt: time.Now().UTC(),
	}
	if len(header) > 2 {
		l.ContactVariables = header[2:]
	}
	if s.ContactListDone {
		now := time.Now().UTC()
		l.Progress, l.ContactsCountSuccess, l.FinishedAt = qontak.ListSuccess, l.ContactsCount, &now
	}
	s.ContactLists[l.ID] = l
	writeData(w, http.StatusCreated, l, -1)
}

func (s *Server) message(w http.ResponseWriter, req Request, parts []string) {
	if len(parts) < 2 || (parts[1] != "whatsapp" && parts[1] != "wa_cloud") || (len(parts) == 3 && parts[2] != "bot") || len(parts) > 3 {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	rm, ok := s.Rooms[req.Form["room_id"]]
	if !ok {
		writeErr(w, http.StatusUnprocessableEntity, "room not found")
		return
	}
	cloud := parts[1] == "wa_cloud"
	if rm.Cloud() != cloud {
		writeErr(w, http.StatusUnprocessableEntity, "room channel does not match the endpoint")
		return
	}
	typ := req.Form["type"]
	if typ == qontak.MessageText && req.Form["text"] == "" {
		writeErr(w, http.StatusUnprocessableEntity, "text is required")
		return
	}
	participant, sender := "agent", "Models::User"
	if len(parts) == 3 {
		participant, sender = "bot", "Models::SystemAccount"
	}
	m := qontak.Message{
		ID: s.nextID(), Type: typ, RoomID: rm.ID, SenderType: sender, ParticipantType: participant,
		Text: req.Form["text"], Status: "created", URL: req.Form["file_url"], CreatedAt: time.Now().UTC(), Room: &rm,
	}
	if v := req.Form["local_id"]; v != "" {
		m.LocalID = &v
	}
	writeData(w, http.StatusCreated, m, -1)
}
