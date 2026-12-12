package qontak

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

// Contact list progress values.
const (
	ListProcessing = "processing"
	ListSuccess    = "success"
	ListFailure    = "failure"
)

// MaxContactListRows is the most rows Qontak takes in one contact list.
const MaxContactListRows = 20000

// ContactListCooldown is how long Qontak makes an organization wait between
// two contact-list uploads.
const ContactListCooldown = 300 * time.Second

// ContactList is a list of broadcast recipients.
type ContactList struct {
	ID                   string          `json:"id"`
	Name                 string          `json:"name"`
	SourceType           string          `json:"source_type"`
	ContactsCount        int             `json:"contacts_count"`
	ContactsCountSuccess int             `json:"contacts_count_success"`
	ContactsCountFailed  int             `json:"contacts_count_failed"`
	ContactVariables     []string        `json:"contact_variables"`
	ErrorMessages        json.RawMessage `json:"error_messages,omitempty"`
	Progress             string          `json:"progress"`
	CreatedAt            time.Time       `json:"created_at"`
	FinishedAt           *time.Time      `json:"finished_at"`
}

// Done reports whether Qontak has finished importing the list.
func (l ContactList) Done() bool { return l.Progress == ListSuccess || l.Progress == ListFailure }

// CreateContactList uploads a CSV of recipients (see ContactListCSV). Qontak
// imports it in the background: the list comes back with progress
// "processing", and GetContactList reports when it is done. Qontak accepts
// one upload per organization every five minutes and one import at a time;
// it answers 429 and 422 otherwise.
func (c *Client) CreateContactList(ctx context.Context, name string, csvFile io.Reader) (ContactList, error) {
	if name == "" {
		return ContactList{}, errors.New("qontak: contact list name is required")
	}
	if csvFile == nil {
		return ContactList{}, errors.New("qontak: contact list file is required")
	}
	f := &formBody{}
	f.set("name", name)
	f.set("source_type", "spreadsheet")
	f.file("file", "contacts.csv", csvFile)
	var out ContactList
	_, err := c.do(ctx, call{method: http.MethodPost, path: "/contacts/contact_lists/async", form: f}, &out)
	return out, err
}

// GetContactList reads one contact list.
func (c *Client) GetContactList(ctx context.Context, id string) (ContactList, error) {
	var out ContactList
	_, err := c.do(ctx, call{method: http.MethodGet, path: "/contacts/contact_lists/" + segment(id)}, &out)
	return out, err
}

// ListContactLists lists contact lists, newest first.
func (c *Client) ListContactLists(ctx context.Context, p ListParams) (Page[ContactList], error) {
	q := url.Values{}
	p.apply(q)
	var out []ContactList
	pg, err := c.do(ctx, call{method: http.MethodGet, path: "/contacts/contact_lists", query: q}, &out)
	return Page[ContactList]{Items: out, Pagination: pg}, err
}

// Recipient is one row of a contact list.
type Recipient struct {
	// PhoneNumber is the number in international form without "+", such as
	// 6281234567890.
	PhoneNumber string
	FullName    string
	// Variables fills the list's extra columns, by column name.
	Variables map[string]string
}

var columnName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// ContactListCSV writes recipients as the CSV Qontak's spreadsheet import
// takes: phone_number, full_name, then one column per variable, in the
// order given. A bulk broadcast refers to these columns by name in
// BodyParam.Value.
func ContactListCSV(columns []string, rows []Recipient) ([]byte, error) {
	if len(rows) == 0 {
		return nil, errors.New("qontak: a contact list needs at least one recipient")
	}
	if len(rows) > MaxContactListRows {
		return nil, fmt.Errorf("qontak: a contact list takes at most %d rows, got %d", MaxContactListRows, len(rows))
	}
	seen := map[string]bool{"phone_number": true, "full_name": true}
	for _, col := range columns {
		if !columnName.MatchString(col) {
			return nil, fmt.Errorf("qontak: column %q must be lowercase letters, digits and underscores", col)
		}
		if seen[col] {
			return nil, fmt.Errorf("qontak: column %q given twice", col)
		}
		seen[col] = true
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := append([]string{"phone_number", "full_name"}, columns...)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	rec := make([]string, len(header))
	for i, r := range rows {
		if r.PhoneNumber == "" {
			return nil, fmt.Errorf("qontak: row %d has no phone number", i+1)
		}
		rec[0], rec[1] = r.PhoneNumber, r.FullName
		for j, col := range columns {
			rec[2+j] = r.Variables[col]
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}
