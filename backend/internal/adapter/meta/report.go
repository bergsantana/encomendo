package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// insightFields are the numbers read for every row (check 1).
const insightFields = "spend,reach,impressions,clicks,actions"

// maxInsightDays is the longest period read at once: a page of 100 rows
// holds it whole.
const maxInsightDays = 100

// minimumBudgetsResponse is GET /{act_id}/minimum_budgets: one row per
// currency, the amounts in the currency's minor unit (check 2).
type minimumBudgetsResponse struct {
	Data []struct {
		Currency      string `json:"currency"`
		Impressions   int64  `json:"min_daily_budget_imp"`
		HighFrequency int64  `json:"min_daily_budget_high_freq"`
	} `json:"data"`
}

// MinimumBudget reads GET /{act_id}/minimum_budgets and returns the BRL
// row's minimum for the ad sets Encomendo makes: billed by impression and
// optimised for clicks, conversations or leads, so the larger of the
// impression and the high-frequency minimums (check 2).
func (cl *Client) MinimumBudget(ctx context.Context, access appads.Secret, adAccountID string) (shared.Money, error) {
	if adAccountID == "" {
		return shared.Money{}, missing("ad account id")
	}
	var out minimumBudgetsResponse
	path := "/" + url.PathEscape(adAccountID) + "/minimum_budgets"
	if err := cl.do(ctx, call{method: http.MethodGet, path: path, token: access, out: &out, read: true}); err != nil {
		return shared.Money{}, err
	}
	for _, row := range out.Data {
		if !strings.EqualFold(row.Currency, ads.Currency) {
			continue
		}
		cents := max(row.Impressions, row.HighFrequency)
		if cents <= 0 {
			break
		}
		return shared.NewMoney(cents, ads.Currency)
	}
	return shared.Money{}, fmt.Errorf("meta GET %s: %w", path, &appads.RefusedError{Message: "a Meta não informou o orçamento mínimo em reais"})
}

// Insights reads GET /{ad}/insights with time_increment=1 over from..to:
// one row per day with delivery, at the ad account's days.
func (cl *Client) Insights(ctx context.Context, access appads.Secret, metaAdID string, from, to shared.CivilDate) ([]ads.Results, error) {
	if metaAdID == "" {
		return nil, missing("ad id")
	}
	if from.IsZero() || to.Before(from) || from.DaysUntil(to) >= maxInsightDays {
		return nil, fmt.Errorf("meta: insights from %s to %s: %w", from, to, shared.ErrInvalid)
	}
	rangeJSON, err := json.Marshal(map[string]string{"since": from.String(), "until": to.String()})
	if err != nil {
		return nil, fmt.Errorf("meta: write the insights period: %w", err)
	}
	raw, err := cl.insights(ctx, access, metaAdID, url.Values{
		"time_increment": {"1"}, "time_range": {string(rangeJSON)}, "limit": {strconv.Itoa(maxInsightDays)},
	})
	if err != nil {
		return nil, err
	}
	return ParseInsights(raw)
}

// Lifetime reads GET /{ad}/insights with date_preset=maximum and no
// increment: one row for the ad's whole life, whose reach is Meta's own
// count of unique people. No row means no delivery yet: zero totals.
func (cl *Client) Lifetime(ctx context.Context, access appads.Secret, metaAdID string) (ads.Totals, error) {
	if metaAdID == "" {
		return ads.Totals{}, missing("ad id")
	}
	raw, err := cl.insights(ctx, access, metaAdID, url.Values{"date_preset": {"maximum"}})
	if err != nil {
		return ads.Totals{}, err
	}
	rows, err := ParseInsights(raw)
	switch {
	case err != nil:
		return ads.Totals{}, err
	case len(rows) > 1:
		return ads.Totals{}, fmt.Errorf("%w: %d rows for the whole life", ErrBadInsights, len(rows))
	case len(rows) == 0:
		t := ads.ZeroTotals()
		t.HasReach = true
		return t, nil
	}
	r := rows[0]
	return ads.Totals{Spend: r.Spend, Reach: r.Reach, HasReach: true, Impressions: r.Impressions, Clicks: r.Clicks,
		Conversations: r.Conversations, Leads: r.Leads}, nil
}

// insights sends one insights read and returns its raw body.
func (cl *Client) insights(ctx context.Context, access appads.Secret, metaAdID string, q url.Values) ([]byte, error) {
	q.Set("fields", insightFields)
	var raw json.RawMessage
	path := "/" + url.PathEscape(metaAdID) + "/insights"
	if err := cl.do(ctx, call{method: http.MethodGet, path: path, query: q, token: access, out: &raw, read: true}); err != nil {
		return nil, err
	}
	return raw, nil
}

// citiesResponse is GET /search?type=adgeolocation.
type citiesResponse struct {
	Data []struct {
		Key    string `json:"key"`
		Name   string `json:"name"`
		Type   string `json:"type"`
		Region string `json:"region"`
	} `json:"data"`
}

// maxCities bounds a search's answer.
const maxCities = 25

// SearchCities reads GET /search?type=adgeolocation for cities of Brazil
// whose name starts with query (check 21), at most limit of them, in Meta's
// order, which is its best match first.
func (cl *Client) SearchCities(ctx context.Context, access appads.Secret, query string, limit int) ([]appads.City, error) {
	query = strings.TrimSpace(query)
	if query == "" || limit < 1 {
		return []appads.City{}, nil
	}
	limit = min(limit, maxCities)
	var out citiesResponse
	err := cl.do(ctx, call{method: http.MethodGet, path: "/search", token: access, out: &out, read: true, query: url.Values{
		"type": {"adgeolocation"}, "location_types": {`["city"]`}, "country_code": {"BR"}, "q": {query},
		"limit": {strconv.Itoa(limit)}, "locale": {reviewLocale},
	}})
	if err != nil {
		return nil, err
	}
	cities := make([]appads.City, 0, len(out.Data))
	for _, d := range out.Data {
		if d.Key == "" || d.Name == "" || (d.Type != "" && d.Type != "city") || len(cities) == limit {
			continue
		}
		cities = append(cities, appads.City{Key: d.Key, Name: d.Name, Region: d.Region})
	}
	return cities, nil
}
