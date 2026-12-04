package metafake

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// ErrUnknownPage means a lead was sent for a Page no business of the fake
// has.
var ErrUnknownPage = errors.New("metafake: unknown page")

// optInKey is the opt-in checkbox's key, as adapter/meta's lead forms send
// it.
const optInKey = "novidades_whatsapp"

// webhookTimeout bounds one webhook delivery to the API.
const webhookTimeout = 10 * time.Second

// LeadInput is a contact sent through one of a Page's lead forms. FormID
// and AdID are optional; OptIn nil means the form had no opt-in box.
type LeadInput struct {
	PageID string `json:"pageId"`
	FormID string `json:"formId"`
	AdID   string `json:"adId"`
	Name   string `json:"name"`
	Phone  string `json:"phone"`
	Email  string `json:"email"`
	OptIn  *bool  `json:"optIn"`
}

// lead is a contact the fake holds for a Page.
type lead struct {
	id      string
	in      LeadInput
	created time.Time
}

// SubmitLead keeps a contact of in.PageID's forms, as a person filling a
// form does, and returns its numeric leadgen id. An empty PageID takes the
// newest business's Page. It does not post the webhook: SendLead does.
func (s *Server) SubmitLead(in LeadInput) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.PageID == "" && len(s.businesses) > 0 {
		in.PageID = s.businesses[len(s.businesses)-1].pages[0].ID
	}
	if !s.hasPage(in.PageID) {
		return "", ErrUnknownPage
	}
	id := strconv.Itoa(880000000 + s.next())
	s.leads[id] = &lead{id: id, in: in, created: s.now().UTC().Truncate(time.Second)}
	return id, nil
}

// hasPage reports whether a business of the fake has the Page; the caller
// holds mu.
func (s *Server) hasPage(id string) bool {
	for _, b := range s.businesses {
		if slices.ContainsFunc(b.pages, func(p asset) bool { return p.ID == id }) {
			return true
		}
	}
	return false
}

// SentLead is what SendLead did: the lead's id, and the webhook's answer (0
// when no webhook URL is set or the post failed).
type SentLead struct {
	LeadgenID string `json:"leadgenId"`
	Delivered bool   `json:"delivered"`
	Status    int    `json:"status"`
}

// SendLead keeps the contact (SubmitLead) and posts the signed leadgen
// webhook to Options.WebhookURL, as Meta does for a subscribed Page.
func (s *Server) SendLead(ctx context.Context, in LeadInput) (SentLead, error) {
	id, err := s.SubmitLead(in)
	if err != nil {
		return SentLead{}, err
	}
	out := SentLead{LeadgenID: id}
	if s.opts.WebhookURL == "" {
		return out, nil
	}
	body, err := s.webhookBody(id)
	if err != nil {
		return out, err
	}
	out.Status, err = s.post(ctx, body)
	out.Delivered = err == nil && out.Status == http.StatusOK
	return out, err
}

// webhookBody is Meta's leadgen notification for the lead id.
func (s *Server) webhookBody(id string) ([]byte, error) {
	s.mu.Lock()
	l := s.leads[id]
	s.mu.Unlock()
	value := map[string]any{"leadgen_id": l.id, "page_id": l.in.PageID, "created_time": l.created.Unix()}
	if l.in.FormID != "" {
		value["form_id"] = l.in.FormID
	}
	if l.in.AdID != "" {
		value["ad_id"], value["adgroup_id"] = l.in.AdID, l.in.AdID
	}
	return json.Marshal(map[string]any{"object": "page", "entry": []any{map[string]any{
		"id": l.in.PageID, "time": l.created.Unix(), "changes": []any{map[string]any{"field": "leadgen", "value": value}},
	}}})
}

// post sends body to the webhook URL signed with the app secret, and
// returns the answer's status.
func (s *Server) post(ctx context.Context, body []byte) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, webhookTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.opts.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("metafake: webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", Sign(body, s.opts.AppSecret))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("metafake: post the webhook: %w", err)
	}
	_ = resp.Body.Close() // the answer has no body to read
	return resp.StatusCode, nil
}

// Sign is X-Hub-Signature-256 of body under secret: "sha256=" and the hex
// HMAC-SHA256, as Meta signs its webhooks (adapter/meta.Sign).
func Sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// readLead answers GET /{version}/{id} for a lead, which only its Page's
// own token reads, and for any read with a Page token, which reaches nothing
// else here; it reports whether it answered. Another token, or an id that is
// no lead of the Page, gets Meta's "object does not exist".
func (s *Server) readLead(w http.ResponseWriter, id string, t *token) bool {
	s.mu.Lock()
	l, ok := s.leads[id]
	s.mu.Unlock()
	if !ok && t.page == "" {
		return false
	}
	if !ok || t.page != l.in.PageID {
		graphErrorSub(w, http.StatusBadRequest, 100, 33, "Unsupported get request.")
		return true
	}
	writeJSON(w, http.StatusOK, l.graph())
	return true
}

// graph is the lead as Graph answers it (adapter/meta, check 26).
func (l *lead) graph() map[string]any {
	fields := []map[string]any{
		{"name": "full_name", "values": []string{l.in.Name}}, {"name": "phone_number", "values": []string{l.in.Phone}},
	}
	if l.in.Email != "" {
		fields = append(fields, map[string]any{"name": "email", "values": []string{l.in.Email}})
	}
	out := map[string]any{
		"id": l.id, "created_time": l.created.Format("2006-01-02T15:04:05-0700"), "field_data": fields,
		"form_id": l.in.FormID, "ad_id": l.in.AdID,
	}
	if l.in.OptIn != nil {
		out["custom_disclaimer_responses"] = []map[string]any{{"checkbox_key": optInKey, "is_checked": *l.in.OptIn}}
	}
	return out
}
