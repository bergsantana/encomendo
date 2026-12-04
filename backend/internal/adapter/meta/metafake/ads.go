package metafake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// budgetLimitSubcode is the subcode the fake answers a fifth budget change
// of an hour with: adapter/meta's assumption (assumptions.go, check 22),
// kept equal by the adapter's tests.
const budgetLimitSubcode = 1885650

// budgetChangesPerHour is Meta's limit on an ad set's budget changes.
const budgetChangesPerHour = 4

// The review states of a fake ad.
const (
	reviewPending  = "pending"
	reviewApproved = "approved"
	reviewRejected = "rejected"
)

// object is one thing made through the fake's Graph: a campaign, an ad set,
// a creative, an ad or a lead form, in an ad account of a business.
type object struct {
	ID, Kind, Account string
	business          *business
	Status            string
	Budget            int64
	changes           []time.Time
	Parent            string // the campaign of an ad set, the ad set of an ad
	Creative          string // the creative of an ad
	Deleted           bool
	Review, Reason    string // ads only
	PrivacyURL        string // lead forms only: the privacy_policy.url sent
}

// DayResult is one day of an ad's results in the fake, spend in centavos.
type DayResult struct {
	Day                                                   string
	SpendCents, Reach, Impressions, Clicks, Convos, Leads int64
}

// adsState is the fake's ads side; Server.mu guards it.
type adsState struct {
	objects  map[string]*object
	byKey    map[string]string
	images   map[string]string
	minimum  map[string]int64
	accounts map[string]int
	results  map[string][]DayResult
}

func newAdsState() adsState {
	return adsState{
		objects: map[string]*object{}, byKey: map[string]string{}, images: map[string]string{},
		minimum: map[string]int64{}, accounts: map[string]int{}, results: map[string][]DayResult{},
	}
}

// now is the fake's clock.
func (s *Server) now() time.Time {
	if s.opts.Now != nil {
		return s.opts.Now()
	}
	return time.Now()
}

// accountOf returns the business's ad account id, or "" after writing
// Meta's refusal; the caller holds mu.
func accountOf(w http.ResponseWriter, b *business, id string) string {
	if b == nil {
		return "" // businessOf answered already
	}
	if !slices.ContainsFunc(b.adAccounts, func(a adAccount) bool { return a.ID == id }) {
		graphError(w, http.StatusBadRequest, 100, "GraphMethodException", "Unsupported request: the ad account is not reachable.")
		return ""
	}
	return id
}

// liveObject returns an object of the business that is not deleted, or nil
// after writing "does not exist"; the caller holds mu.
func (s *Server) liveObject(w http.ResponseWriter, b *business, id, kind string) *object {
	o := s.ads.objects[id]
	if o == nil || o.Deleted || o.business != b || (kind != "" && o.Kind != kind) {
		graphErrorSub(w, http.StatusBadRequest, 100, 33, "Object with ID '"+id+"' does not exist.")
		return nil
	}
	return o
}

// graphErrorSub writes Meta's error body with a subcode.
func graphErrorSub(w http.ResponseWriter, status, code, sub int, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"message": message, "type": "OAuthException", "code": code, "error_subcode": sub, "fbtrace_id": "FakeTrace",
	}})
}

// createBody is what the fake reads of a create's JSON body.
type createBody struct {
	Name                string    `json:"name"`
	Status              string    `json:"status"`
	SpecialAdCategories *[]string `json:"special_ad_categories"`
	CampaignID          string    `json:"campaign_id"`
	AdSetID             string    `json:"adset_id"`
	DailyBudget         int64     `json:"daily_budget"`
	Creative            struct {
		CreativeID string `json:"creative_id"`
	} `json:"creative"`
	ObjectStorySpec struct {
		LinkData struct {
			ImageHash string `json:"image_hash"`
		} `json:"link_data"`
	} `json:"object_story_spec"`
}

// create is POST /{version}/{act}/{campaigns|adsets|adcreatives|ads}: the
// key makes a retried create answer the first object, and every object is
// made PAUSED, as ADR 0043 asks; anything else is refused.
func (s *Server) create(kind string) func(http.ResponseWriter, *http.Request, *token) {
	return func(w http.ResponseWriter, r *http.Request, t *token) {
		var body createBody
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			graphError(w, http.StatusBadRequest, 100, "OAuthException", "The body must be JSON.")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		b := businessOf(w, t)
		act := accountOf(w, b, r.PathValue("id"))
		if act == "" {
			return
		}
		key := r.Header.Get("X-Client-Idempotent-Key")
		if id, ok := s.ads.byKey[b.id+"|"+key]; ok && key != "" {
			writeJSON(w, http.StatusOK, map[string]string{"id": id})
			return
		}
		o, msg := s.newObject(kind, b, act, body)
		if o == nil {
			graphError(w, http.StatusBadRequest, 100, "OAuthException", msg)
			return
		}
		if key != "" {
			s.ads.byKey[b.id+"|"+key] = o.ID
		}
		writeJSON(w, http.StatusOK, map[string]string{"id": o.ID})
	}
}

// newObject checks a create's body and makes the object, or returns why
// Meta would refuse it; the caller holds mu.
func (s *Server) newObject(kind string, b *business, act string, body createBody) (*object, string) {
	parent := func(id, want string) bool {
		o := s.ads.objects[id]
		return o != nil && !o.Deleted && o.business == b && o.Kind == want
	}
	switch {
	case body.Name == "":
		return nil, "name is required."
	case kind != "creative" && body.Status != "PAUSED":
		return nil, "The fake makes every object PAUSED, as Encomendo must."
	case kind == "campaign" && (body.SpecialAdCategories == nil || len(*body.SpecialAdCategories) != 0):
		return nil, "special_ad_categories must be sent, empty."
	case kind == "adset" && (!parent(body.CampaignID, "campaign") || body.DailyBudget <= 0):
		return nil, "Invalid campaign_id or daily_budget."
	case kind == "creative" && s.ads.images[body.ObjectStorySpec.LinkData.ImageHash] != act:
		return nil, "Invalid image_hash."
	case kind == "ad" && (!parent(body.AdSetID, "adset") || !parent(body.Creative.CreativeID, "creative")):
		return nil, "Invalid adset_id or creative."
	}
	o := &object{ID: strconv.Itoa(238000000 + s.next()), Kind: kind, Account: act, business: b, Status: body.Status,
		Budget: body.DailyBudget, Parent: body.CampaignID + body.AdSetID, Creative: body.Creative.CreativeID}
	if kind == "ad" {
		o.Review = reviewPending
	}
	s.ads.objects[o.ID] = o
	return o, ""
}

// minimumBudgets is GET /{version}/{act}/minimum_budgets: 6,00 for a BRL
// account unless SetMinimum changed it, in the documented row shape.
func (s *Server) minimumBudgets(w http.ResponseWriter, r *http.Request, t *token) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := businessOf(w, t)
	act := accountOf(w, b, r.PathValue("id"))
	if act == "" {
		return
	}
	currency := "BRL"
	for _, a := range b.adAccounts {
		if a.ID == act {
			currency = a.Currency
		}
	}
	minimum, ok := s.ads.minimum[act]
	if !ok {
		minimum = 600
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{{
		"currency": currency, "min_daily_budget_imp": minimum / 6, "min_daily_budget_high_freq": minimum,
		"min_daily_budget_low_freq": minimum * 7, "min_daily_budget_video_views": minimum,
	}}})
}

// adImages is POST /{version}/{act}/adimages: the hash is the content's.
func (s *Server) adImages(w http.ResponseWriter, r *http.Request, t *token) {
	if err := r.ParseForm(); err != nil || r.PostForm.Get("bytes") == "" {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "bytes is required.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	act := accountOf(w, businessOf(w, t), r.PathValue("id"))
	if act == "" {
		return
	}
	data := r.PostForm.Get("bytes")
	hash := fmt.Sprintf("%x", len(data)) + proof("image", data)[:24]
	s.ads.images[hash] = act
	name := r.PostForm.Get("name")
	writeJSON(w, http.StatusOK, map[string]any{"images": map[string]any{name: map[string]string{"hash": hash, "url": "https://fake.meta/" + hash}}})
}
