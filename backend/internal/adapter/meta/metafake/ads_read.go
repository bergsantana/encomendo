package metafake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// readAd answers GET /{version}/{ad}: its effective status, its review
// feedback in Portuguese, and its campaign's status; the caller holds mu.
func (s *Server) readAd(w http.ResponseWriter, o *object) {
	adSet := s.ads.objects[o.Parent]
	campaign := &object{Status: "DELETED"}
	if adSet != nil && s.ads.objects[adSet.Parent] != nil {
		campaign = s.ads.objects[adSet.Parent]
	}
	campaignStatus := campaign.Status
	if campaign.Deleted {
		campaignStatus = "DELETED"
	}
	out := map[string]any{"id": o.ID, "effective_status": s.effective(o, campaignStatus),
		"campaign": map[string]string{"id": campaign.ID, "status": campaignStatus}}
	if o.Review == reviewRejected {
		out["ad_review_feedback"] = map[string]any{"global": map[string]string{"Políticas de publicidade": o.Reason}}
	}
	writeJSON(w, http.StatusOK, out)
}

// effective is the ad's effective_status as Meta derives it.
func (s *Server) effective(o *object, campaignStatus string) string {
	switch {
	case o.Deleted:
		return "DELETED"
	case o.Review == reviewPending:
		return "PENDING_REVIEW"
	case o.Review == reviewRejected:
		return "DISAPPROVED"
	case s.ads.accounts[o.Account] == 3:
		return "PENDING_BILLING_INFO"
	case campaignStatus != "ACTIVE":
		return "CAMPAIGN_PAUSED"
	case o.Status != "ACTIVE":
		return "PAUSED"
	}
	return "ACTIVE"
}

// readAccount answers GET /{version}/{act}: its status, 1 (active) unless
// SetAccountStatus changed it.
func (s *Server) readAccount(w http.ResponseWriter, act string) {
	status, ok := s.ads.accounts[act]
	if !ok {
		status = 1
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": act, "account_status": status, "disable_reason": 0})
}

// insights is GET /{version}/{ad}/insights: one row per day of the period
// with time_increment=1, or one row for the whole life with
// date_preset=maximum; amounts and counts as strings, as Meta writes them.
func (s *Server) insights(w http.ResponseWriter, r *http.Request, t *token) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := businessOf(w, t)
	if b == nil || s.liveOrDeletedAd(w, b, r.PathValue("id")) == nil {
		return
	}
	days := s.ads.results[r.PathValue("id")]
	q := r.URL.Query()
	if q.Get("date_preset") == "maximum" {
		writeJSON(w, http.StatusOK, map[string]any{"data": lifetimeRows(days)})
		return
	}
	var period struct{ Since, Until string }
	if q.Get("time_increment") != "1" || json.Unmarshal([]byte(q.Get("time_range")), &period) != nil || period.Since == "" {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Invalid time_range.")
		return
	}
	rows := []map[string]any{}
	for _, d := range days {
		if d.Day >= period.Since && d.Day <= period.Until {
			rows = append(rows, row(d, d.Day, d.Day))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": rows})
}

// liveOrDeletedAd returns an ad of the business, deleted or not: Meta keeps
// the results of an archived or deleted ad readable.
func (s *Server) liveOrDeletedAd(w http.ResponseWriter, b *business, id string) *object {
	o := s.ads.objects[id]
	if o == nil || o.business != b || o.Kind != "ad" {
		graphErrorSub(w, http.StatusBadRequest, 100, 33, "Object with ID '"+id+"' does not exist.")
		return nil
	}
	return o
}

// lifetimeRows sums the days into one row; the fake's reach of the whole
// life is the largest day's, never the sum, as a unique count would be.
func lifetimeRows(days []DayResult) []map[string]any {
	if len(days) == 0 {
		return []map[string]any{}
	}
	var sum DayResult
	for _, d := range days {
		sum.SpendCents += d.SpendCents
		sum.Reach = max(sum.Reach, d.Reach)
		sum.Impressions += d.Impressions
		sum.Clicks += d.Clicks
		sum.Convos += d.Convos
		sum.Leads += d.Leads
	}
	return []map[string]any{row(sum, days[0].Day, days[len(days)-1].Day)}
}

func row(d DayResult, start, stop string) map[string]any {
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	return map[string]any{
		"date_start": start, "date_stop": stop, "spend": fmt.Sprintf("%d.%02d", d.SpendCents/100, d.SpendCents%100),
		"reach": n(d.Reach), "impressions": n(d.Impressions), "clicks": n(d.Clicks),
		"actions": []map[string]string{
			{"action_type": "onsite_conversion.messaging_conversation_started_7d", "value": n(d.Convos)},
			{"action_type": "lead", "value": n(d.Leads)}, {"action_type": "link_click", "value": n(d.Clicks)},
		},
	}
}

// city is one city of the fake's targeting search.
type city struct{ Key, Name, Region string }

// cities are what the fake's search knows: a few of Brazil's.
var cities = []city{
	{"269969", "Campinas", "São Paulo"}, {"269970", "Campina Grande", "Paraíba"}, {"265535", "Manaus", "Amazonas"},
	{"270200", "São Paulo", "São Paulo"}, {"266871", "Rio de Janeiro", "Rio de Janeiro"},
	{"263998", "Belo Horizonte", "Minas Gerais"}, {"268280", "São José dos Campos", "São Paulo"},
	{"264486", "Curitiba", "Paraná"}, {"265115", "Goiânia", "Goiás"}, {"262994", "Brasília", "Distrito Federal"},
}

// fold lower-cases s and drops the accents Portuguese uses.
var fold = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o",
	"õ", "o", "ú", "u", "ç", "c")

// search is GET /{version}/search?type=adgeolocation: cities of Brazil whose
// name starts with q, ignoring case and accents.
func (s *Server) search(w http.ResponseWriter, r *http.Request, _ *token) {
	q := r.URL.Query()
	if q.Get("type") != "adgeolocation" || q.Get("country_code") != "BR" || !strings.Contains(q.Get("location_types"), "city") {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Unsupported search.")
		return
	}
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 {
		limit = 25
	}
	want := fold.Replace(strings.ToLower(q.Get("q")))
	data := []map[string]any{}
	for _, c := range cities {
		if strings.HasPrefix(fold.Replace(strings.ToLower(c.Name)), want) && len(data) < limit {
			data = append(data, map[string]any{"key": c.Key, "name": c.Name, "type": "city", "country_code": "BR",
				"region": c.Region, "supports_city": true})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

// isAccount reports whether id is one of the business's ad accounts.
func isAccount(b *business, id string) bool {
	return slices.ContainsFunc(b.adAccounts, func(a adAccount) bool { return a.ID == id })
}
