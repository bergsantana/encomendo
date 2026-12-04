package meta

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type insightsBody struct {
	Data []insightRow `json:"data"`
}

// insightRow is one day of GET /{ad}/insights with time_increment=1. Meta
// writes every number as a string and leaves out a field with no value.
type insightRow struct {
	DateStart   string          `json:"date_start"`
	Spend       string          `json:"spend"`
	Reach       string          `json:"reach"`
	Impressions string          `json:"impressions"`
	Clicks      string          `json:"clicks"`
	Actions     []insightAction `json:"actions"`
}

type insightAction struct {
	Type  string `json:"action_type"`
	Value string `json:"value"`
}

// ParseInsights reads the body of an insights call into one ads.Results per
// day, in the order Meta sent. The spend becomes centavos of BRL by string
// arithmetic, rounding half up at the third decimal, never through a float.
// A missing number is zero. It returns ErrBadInsights for a body that is not
// the documented shape, a date that is not YYYY-MM-DD or a number that is not
// a non-negative integer.
func ParseInsights(body []byte) ([]ads.Results, error) {
	var in insightsBody
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadInsights, err)
	}
	out := make([]ads.Results, 0, len(in.Data))
	for i, row := range in.Data {
		r, err := row.results()
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", i, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func (r insightRow) results() (ads.Results, error) {
	day, err := shared.ParseCivilDate(r.DateStart)
	if err != nil {
		return ads.Results{}, fmt.Errorf("%w: date_start %q", ErrBadInsights, r.DateStart)
	}
	cents, err := parseCents(r.Spend)
	if err != nil {
		return ads.Results{}, err
	}
	spend, err := shared.NewMoney(cents, ads.Currency)
	if err != nil {
		return ads.Results{}, fmt.Errorf("%w: %w", ErrBadInsights, err)
	}
	res := ads.Results{Day: day, Spend: spend}
	for _, f := range []struct {
		dst  *int64
		text string
	}{{&res.Reach, r.Reach}, {&res.Impressions, r.Impressions}, {&res.Clicks, r.Clicks}} {
		if *f.dst, err = parseCount(f.text); err != nil {
			return ads.Results{}, err
		}
	}
	for _, a := range r.Actions {
		if err := addAction(&res, a); err != nil {
			return ads.Results{}, err
		}
	}
	return ads.NewResults(res)
}

func parseCount(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: number %q", ErrBadInsights, s)
	}
	return n, nil
}

// parseCents reads a decimal amount such as "12.34" into centavos. More than
// two decimals round half up on the third.
func parseCents(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	whole, frac, _ := strings.Cut(s, ".")
	w, err := parseCount(whole)
	if err != nil || w > (1<<63-1)/100-1 {
		return 0, fmt.Errorf("%w: amount %q", ErrBadInsights, s)
	}
	if frac != "" && shared.Digits(frac) != frac {
		return 0, fmt.Errorf("%w: amount %q", ErrBadInsights, s)
	}
	frac += "000"
	cents, _ := strconv.ParseInt(frac[:2], 10, 64) // two digits, checked above
	if frac[2] >= '5' {
		cents++
	}
	return w*100 + cents, nil
}

// addAction adds one entry of "actions" to the matching count, and ignores
// the action types the store does not see (assumptions.go, check 1).
func addAction(res *ads.Results, a insightAction) error {
	var dst *int64
	switch a.Type {
	case actionConversation:
		dst = &res.Conversations
	case actionLead:
		dst = &res.Leads
	default:
		return nil
	}
	n, err := parseCount(a.Value)
	if err != nil {
		return err
	}
	*dst += n
	return nil
}
