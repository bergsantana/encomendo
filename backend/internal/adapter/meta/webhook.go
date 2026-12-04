package meta

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The webhook's object and field that carry a lead (check 10).
const (
	webhookObjectPage = "page"
	webhookFieldLead  = "leadgen"
)

// metaIDPattern is the shape of Meta's ids a leadgen change names: digits
// only, as meta_events keeps them.
var metaIDPattern = regexp.MustCompile(`^[0-9]{1,30}$`)

type webhookBody struct {
	Object *string `json:"object"`
	Entry  *[]struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				LeadgenID   webhookID `json:"leadgen_id"`
				PageID      webhookID `json:"page_id"`
				FormID      webhookID `json:"form_id"`
				AdID        webhookID `json:"ad_id"`
				CreatedTime webhookID `json:"created_time"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// ParseWebhook reads the leadgen changes of a Meta webhook body, already
// checked with VerifySignature. Only object "page" and field "leadgen"
// become changes, with Meta's ids and nothing of the person: the worker
// reads the lead from Meta itself. A change whose leadgen or Page id is not
// one of Meta's ids (digits only), or whose form or ad id is malformed, is
// dropped; another object or field gives no change and no error. A body that
// is not JSON, or has no object or no entry list, is an error matching
// shared.ErrInvalid. Ids may come as strings or numbers.
func ParseWebhook(body []byte) ([]appleads.Change, error) {
	var b webhookBody
	if err := json.Unmarshal(body, &b); err != nil || b.Object == nil || b.Entry == nil {
		return nil, fmt.Errorf("meta webhook: not a notification: %w", shared.ErrInvalid)
	}
	if *b.Object != webhookObjectPage {
		return nil, nil
	}
	var out []appleads.Change
	for _, e := range *b.Entry {
		for _, c := range e.Changes {
			if c.Field != webhookFieldLead {
				continue
			}
			v := c.Value
			ch := appleads.Change{
				PageID: string(v.PageID), LeadgenID: string(v.LeadgenID), FormID: string(v.FormID), MetaAdID: string(v.AdID),
			}
			if ch.PageID == "" {
				ch.PageID = e.ID
			}
			if secs, err := strconv.ParseInt(string(v.CreatedTime), 10, 64); err == nil && secs > 0 {
				ch.CreatedAt = time.Unix(secs, 0).UTC()
			}
			if validChange(ch) {
				out = append(out, ch)
			}
		}
	}
	return out, nil
}

// webhookID is an id of the webhook's value, which Meta writes as a string
// or a number; anything else reads as no id, and the change is dropped.
type webhookID string

// UnmarshalJSON keeps a JSON string or number as written.
func (id *webhookID) UnmarshalJSON(raw []byte) error {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		*id = webhookID(s)
		return nil
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		*id = webhookID(n.String())
		return nil
	}
	*id = ""
	return nil
}

// validChange keeps a change whose ids are Meta's: the leadgen and Page ids
// always, the form and ad ids when present.
func validChange(c appleads.Change) bool {
	optional := func(s string) bool { return s == "" || metaIDPattern.MatchString(s) }
	return metaIDPattern.MatchString(c.LeadgenID) && metaIDPattern.MatchString(c.PageID) &&
		optional(c.FormID) && optional(c.MetaAdID)
}
