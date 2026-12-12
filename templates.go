package qontak

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
)

// Template status values Meta and Qontak use.
const (
	TemplateApproved = "APPROVED"
	TemplatePending  = "PENDING"
	TemplateRejected = "REJECTED"
)

// Template is a WhatsApp message template.
type Template struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Language string `json:"language"`
	Status   string `json:"status"`
	Category string `json:"category"`
	Body     string `json:"body"`
	// Header and Footer are null for a template without them. Header is a
	// text or a media description; it is kept as Qontak sent it.
	Header  json.RawMessage `json:"header,omitempty"`
	Footer  *string         `json:"footer"`
	Buttons json.RawMessage `json:"buttons,omitempty"`
	// QualityRating is Meta's rating, when Qontak reports it.
	QualityRating string `json:"quality_rating,omitempty"`
	ExternalID    string `json:"external_id,omitempty"`
}

// Approved reports whether the template can be sent.
func (t Template) Approved() bool { return t.Status == TemplateApproved }

var placeholder = regexp.MustCompile(`\{\{\s*(\d+)\s*\}\}`)

// BodyVariables returns the positions of the {{n}} placeholders in the body,
// in ascending order without repeats, as the keys parameters.body takes.
func (t Template) BodyVariables() []string { return Placeholders(t.Body) }

// Placeholders returns the positions of the {{n}} placeholders in s.
func Placeholders(s string) []string {
	seen := map[int]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			seen[n] = true
		}
	}
	nums := make([]int, 0, len(seen))
	for n := range seen {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	out := make([]string, len(nums))
	for i, n := range nums {
		out[i] = strconv.Itoa(n)
	}
	return out
}

// ListTemplatesParams filters ListWhatsAppTemplates.
type ListTemplatesParams struct {
	ListParams
	// Query searches template names.
	Query string
	// Status keeps one status, such as TemplateApproved.
	Status string
}

// ListWhatsAppTemplates lists WhatsApp message templates.
func (c *Client) ListWhatsAppTemplates(ctx context.Context, p ListTemplatesParams) (Page[Template], error) {
	q := url.Values{}
	p.apply(q)
	if p.Query != "" {
		q.Set("query", p.Query)
	}
	if p.Status != "" {
		q.Set("status", p.Status)
	}
	var out []Template
	pg, err := c.do(ctx, call{method: http.MethodGet, path: "/templates/whatsapp", query: q}, &out)
	return Page[Template]{Items: out, Pagination: pg}, err
}

// AllWhatsAppTemplates reads every template page (up to 50 pages of 100).
func (c *Client) AllWhatsAppTemplates(ctx context.Context) ([]Template, error) {
	var all []Template
	p := ListTemplatesParams{ListParams: ListParams{Limit: 100}}
	for page := 1; page <= 50; page++ {
		p.Offset = page
		res, err := c.ListWhatsAppTemplates(ctx, p)
		if err != nil {
			return nil, err
		}
		all = append(all, res.Items...)
		if len(res.Items) < p.Limit || (res.Pagination.Total > 0 && page*p.Limit >= res.Pagination.Total) {
			break
		}
	}
	return all, nil
}

// GetWhatsAppTemplate reads one template.
func (c *Client) GetWhatsAppTemplate(ctx context.Context, id string) (Template, error) {
	var out Template
	_, err := c.do(ctx, call{method: http.MethodGet, path: "/templates/" + segment(id) + "/whatsapp"}, &out)
	return out, err
}

// TemplateComponent is one part of a template being created: HEADER, BODY,
// FOOTER or BUTTONS.
type TemplateComponent struct {
	Type string `json:"type"`
	// Format is TEXT, IMAGE, VIDEO or DOCUMENT, for a HEADER.
	Format  string           `json:"format,omitempty"`
	Text    string           `json:"text,omitempty"`
	Example *TemplateExample `json:"example,omitempty"`
	Buttons []TemplateButton `json:"buttons,omitempty"`
}

// TemplateExample gives Meta's reviewers sample values.
type TemplateExample struct {
	HeaderHandle []string   `json:"header_handle,omitempty"`
	HeaderText   []string   `json:"header_text,omitempty"`
	BodyText     [][]string `json:"body_text,omitempty"`
}

// TemplateButton is one button of a BUTTONS component.
type TemplateButton struct {
	// Type is QUICK_REPLY, URL or PHONE_NUMBER.
	Type        string   `json:"type"`
	Text        string   `json:"text"`
	URL         string   `json:"url,omitempty"`
	PhoneNumber string   `json:"phone_number,omitempty"`
	Example     []string `json:"example,omitempty"`
}

// TemplateTranslation is one language of a template being created.
type TemplateTranslation struct {
	Language   string              `json:"language"`
	Components []TemplateComponent `json:"components"`
}

// CreateTemplateRequest submits a template to Meta for review. Name may hold
// only lowercase letters, digits and underscores, and a submitted template
// cannot be edited.
type CreateTemplateRequest struct {
	Name       string                `json:"name"`
	Category   string                `json:"category"`
	Attributes []TemplateTranslation `json:"attributes"`
	HSM        bool                  `json:"hsm"`
}

// CreateWhatsAppTemplate submits a template. It starts PENDING; the WABA
// interaction webhook reports Meta's decision.
func (c *Client) CreateWhatsAppTemplate(ctx context.Context, r CreateTemplateRequest) (json.RawMessage, error) {
	var out json.RawMessage
	_, err := c.do(ctx, call{method: http.MethodPost, path: "/templates/whatsapp", jsonBody: r}, &out)
	return out, err
}

// ListTemplateCategories lists the template categories Qontak accepts. The
// list's shape is not documented, so it is returned as Qontak sent it.
func (c *Client) ListTemplateCategories(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	_, err := c.do(ctx, call{method: http.MethodGet, path: "/templates/category"}, &out)
	return out, err
}

// ListTemplateLanguages lists the template languages Qontak accepts, returned
// as Qontak sent it.
func (c *Client) ListTemplateLanguages(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	_, err := c.do(ctx, call{method: http.MethodGet, path: "/templates/language"}, &out)
	return out, err
}
