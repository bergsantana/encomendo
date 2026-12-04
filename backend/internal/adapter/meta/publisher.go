package meta

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

// idResponse is Graph's answer to a create: {"id": "..."}.
type idResponse struct {
	ID string `json:"id"`
}

// create sends one create of the chain to /{act_id}/{edge} as JSON with
// in.Key as X-Client-Idempotent-Key, so its one retry, and a later send of
// the same draft, returns the object the first try made.
func (cl *Client) create(ctx context.Context, access appads.Secret, in appads.CreateInput, edge string, body any) (string, error) {
	if in.Facts.AdAccountID == "" {
		return "", missing("ad account id")
	}
	if in.Key == "" {
		return "", missing("idempotency key")
	}
	var out idResponse
	path := "/" + url.PathEscape(in.Facts.AdAccountID) + "/" + edge
	err := cl.do(ctx, call{method: http.MethodPost, path: path, body: body, token: access, out: &out, idem: in.Key})
	if err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("meta POST %s: %w: the answer has no id", path, appads.ErrMetaUnavailable)
	}
	return out.ID, nil
}

// CreateCampaign sends POST /{act_id}/campaigns with NewCampaignRequest's
// body.
func (cl *Client) CreateCampaign(ctx context.Context, access appads.Secret, in appads.CreateInput) (string, error) {
	body, err := NewCampaignRequest(in)
	if err != nil {
		return "", err
	}
	return cl.create(ctx, access, in, "campaigns", body)
}

// CreateAdSet sends POST /{act_id}/adsets with NewAdSetRequest's body.
func (cl *Client) CreateAdSet(ctx context.Context, access appads.Secret, in appads.CreateInput) (string, error) {
	body, err := NewAdSetRequest(in)
	if err != nil {
		return "", err
	}
	return cl.create(ctx, access, in, "adsets", body)
}

// CreateCreative sends POST /{act_id}/adcreatives with NewCreativeRequest's
// body.
func (cl *Client) CreateCreative(ctx context.Context, access appads.Secret, in appads.CreateInput) (string, error) {
	body, err := NewCreativeRequest(in)
	if err != nil {
		return "", err
	}
	return cl.create(ctx, access, in, "adcreatives", body)
}

// CreateAd sends POST /{act_id}/ads with NewAdRequest's body.
func (cl *Client) CreateAd(ctx context.Context, access appads.Secret, in appads.CreateInput) (string, error) {
	body, err := NewAdRequest(in)
	if err != nil {
		return "", err
	}
	return cl.create(ctx, access, in, "ads", body)
}

// SetStatus sends POST /{id} with status=state. Switching an object to the
// state it is in changes nothing, so the call is repeated once after an
// outage.
func (cl *Client) SetStatus(ctx context.Context, access appads.Secret, metaID string, state appads.RunState) error {
	switch state {
	case appads.RunActive, appads.RunPaused, appads.RunArchived:
	default:
		return fmt.Errorf("meta: status %q is not one the store sets: %w", state, ErrMissingFact)
	}
	return cl.update(ctx, access, metaID, url.Values{"status": {string(state)}}, true)
}

// SetDailyBudget sends POST /{adset} with daily_budget in centavos. It is
// sent once: a change Meta made but did not answer would count twice
// against its 4 per hour. Meta refusing for that limit is
// ErrBudgetLimitAtMeta (assumptions.go, check 22).
func (cl *Client) SetDailyBudget(ctx context.Context, access appads.Secret, adSetID string, b ads.Budget) error {
	if b.IsZero() {
		return missing("budget")
	}
	form := url.Values{"daily_budget": {strconv.FormatInt(b.Daily().Cents(), 10)}}
	return cl.update(ctx, access, adSetID, form, false)
}

// update sends POST /{id} with form and checks Meta's {"success": true}.
func (cl *Client) update(ctx context.Context, access appads.Secret, metaID string, form url.Values, repeatable bool) error {
	if metaID == "" {
		return missing("object id")
	}
	var out successResponse
	path := "/" + url.PathEscape(metaID)
	err := cl.do(ctx, call{method: http.MethodPost, path: path, form: form, token: access, out: &out, repeatable: repeatable})
	if err != nil {
		return err
	}
	if !out.Success {
		return fmt.Errorf("meta POST %s: %w", path, &appads.RefusedError{Message: "a Meta não confirmou a mudança"})
	}
	return nil
}

// Delete sends DELETE /{id}. An object Meta no longer knows (code 100,
// subcode 33) is already gone, which is what was asked.
func (cl *Client) Delete(ctx context.Context, access appads.Secret, metaID string) error {
	if metaID == "" {
		return missing("object id")
	}
	var out successResponse
	path := "/" + url.PathEscape(metaID)
	err := cl.do(ctx, call{method: http.MethodDelete, path: path, token: access, out: &out, repeatable: true})
	if gone(err) {
		return nil
	}
	return err
}

// gone reports whether err is Meta saying the object does not exist.
func gone(err error) bool {
	r, ok := appads.IsRefused(err)
	return ok && r.Code == codeInvalidParameter && r.Subcode == subcodeNoObject
}
