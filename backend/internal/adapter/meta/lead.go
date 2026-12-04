package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// leadFields are the fields FetchLead asks of a lead (check 26).
const leadFields = "created_time,ad_id,form_id,field_data,custom_disclaimer_responses"

// leadTimeLayout is how Graph writes a lead's created_time.
const leadTimeLayout = "2006-01-02T15:04:05-0700"

type leadResponse struct {
	CreatedTime string `json:"created_time"`
	AdID        string `json:"ad_id"`
	FormID      string `json:"form_id"`
	FieldData   []struct {
		Name   string   `json:"name"`
		Values []string `json:"values"`
	} `json:"field_data"`
	Disclaimers []struct {
		Key     string          `json:"checkbox_key"`
		Checked json.RawMessage `json:"is_checked"`
	} `json:"custom_disclaimer_responses"`
}

// FetchLead reads a lead back from Meta: it reads the Page's own token with
// the business token, as Meta gives a Page's leads only with it, then sends
// GET /{leadgen_id} (check 26). It is a read, retried once after an outage.
// A lead Meta no longer holds (code 100, subcode 33) is an error matching
// shared.ErrNotFound.
func (cl *Client) FetchLead(ctx context.Context, access appads.Secret, pageID, leadgenID string) (appads.MetaLead, error) {
	if pageID == "" || leadgenID == "" {
		return appads.MetaLead{}, missing("page id or leadgen id")
	}
	page, err := cl.PageAccess(ctx, access, pageID)
	if err != nil {
		return appads.MetaLead{}, err
	}
	var out leadResponse
	path := "/" + url.PathEscape(leadgenID)
	err = cl.do(ctx, call{method: http.MethodGet, path: path, query: url.Values{"fields": {leadFields}},
		token: page, out: &out, read: true})
	if gone(err) {
		return appads.MetaLead{}, fmt.Errorf("meta GET %s: the lead is gone: %w", path, shared.ErrNotFound)
	}
	if err != nil {
		return appads.MetaLead{}, err
	}
	return out.lead(), nil
}

func (r leadResponse) lead() appads.MetaLead {
	out := appads.MetaLead{FormID: r.FormID, MetaAdID: r.AdID}
	if t, err := time.Parse(leadTimeLayout, r.CreatedTime); err == nil {
		out.CreatedAt = t.UTC()
	}
	for _, f := range r.FieldData {
		out.Fields = append(out.Fields, appads.LeadField{Name: f.Name, Values: append([]string(nil), f.Values...)})
	}
	for _, d := range r.Disclaimers {
		if d.Key == optInKey {
			on := checked(d.Checked)
			out.OptIn = &on
		}
	}
	return out
}

// checked reads is_checked, which Meta may write as a boolean, "1" or
// "true" (check 26).
func checked(raw json.RawMessage) bool {
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s == "1" || strings.EqualFold(s, "true")
	}
	return false
}
