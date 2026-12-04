package meta

import (
	"encoding/json"
	"fmt"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

// statusPaused is the status every object is created with: the ad is
// switched on only after the whole chain exists (ADR 0043).
const statusPaused = "PAUSED"

// CampaignRequest is the body of POST /act_{id}/campaigns.
type CampaignRequest struct {
	Name      string `json:"name"`
	Objective string `json:"objective"`
	Status    string `json:"status"`
	// SpecialAdCategories is always sent, empty: the ads are for a store's
	// own products, never credit, housing, employment or politics.
	SpecialAdCategories []string `json:"special_ad_categories"`
}

// PromotedObject names the Page an ad set promotes.
type PromotedObject struct {
	PageID string `json:"page_id"`
}

// CityTarget is a city of Meta's targeting search with a radius.
type CityTarget struct {
	Key          string `json:"key"`
	Radius       int    `json:"radius"`
	DistanceUnit string `json:"distance_unit"`
}

// CircleTarget is a circle on the map, used when the area has coordinates.
type CircleTarget struct {
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	Radius       int     `json:"radius"`
	DistanceUnit string  `json:"distance_unit"`
}

// GeoLocations is where an ad set delivers.
type GeoLocations struct {
	Cities          []CityTarget   `json:"cities,omitempty"`
	CustomLocations []CircleTarget `json:"custom_locations,omitempty"`
}

// IndividualSetting turns Meta's automatic expansions on (1) or off (0).
type IndividualSetting struct {
	Device int `json:"device"`
}

// TargetingAutomation switches off what Meta v27 expands on its own, so the
// store gets exactly what it asked for.
type TargetingAutomation struct {
	IndividualSetting IndividualSetting `json:"individual_setting"`
}

// Targeting is who an ad set reaches.
type Targeting struct {
	GeoLocations        GeoLocations        `json:"geo_locations"`
	TargetingAutomation TargetingAutomation `json:"targeting_automation"`
}

// AdSetRequest is the body of POST /act_{id}/adsets. DailyBudget is in
// centavos, Meta's minor unit for BRL.
type AdSetRequest struct {
	Name             string          `json:"name"`
	CampaignID       string          `json:"campaign_id"`
	Status           string          `json:"status"`
	DailyBudget      int64           `json:"daily_budget"`
	BillingEvent     string          `json:"billing_event"`
	OptimizationGoal string          `json:"optimization_goal"`
	BidStrategy      string          `json:"bid_strategy"`
	DestinationType  string          `json:"destination_type,omitempty"`
	PromotedObject   *PromotedObject `json:"promoted_object,omitempty"`
	Targeting        Targeting       `json:"targeting"`
	StartTime        string          `json:"start_time"`
	EndTime          string          `json:"end_time,omitempty"`
}

// CallToActionValue is where the button leads.
type CallToActionValue struct {
	Link           string `json:"link,omitempty"`
	AppDestination string `json:"app_destination,omitempty"`
	LeadGenFormID  string `json:"lead_gen_form_id,omitempty"`
}

// CallToAction is the ad's button.
type CallToAction struct {
	Type  string            `json:"type"`
	Value CallToActionValue `json:"value"`
}

// LinkData is the ad's content: photo, text, link and button.
type LinkData struct {
	Link               string       `json:"link"`
	Message            string       `json:"message"`
	ImageHash          string       `json:"image_hash"`
	Name               string       `json:"name,omitempty"`
	CallToAction       CallToAction `json:"call_to_action"`
	PageWelcomeMessage string       `json:"page_welcome_message,omitempty"`
}

// ObjectStorySpec is the post an ad shows, from the store's Page.
type ObjectStorySpec struct {
	PageID   string   `json:"page_id"`
	LinkData LinkData `json:"link_data"`
}

// ProductExtensions is Meta's automatic product showcase.
type ProductExtensions struct {
	EnrollStatus string `json:"enroll_status"`
}

// CreativeFeaturesSpec lists the creative enhancements Meta may add.
type CreativeFeaturesSpec struct {
	ProductExtensions ProductExtensions `json:"product_extensions"`
}

// DegreesOfFreedomSpec says which creative enhancements the ad accepts.
type DegreesOfFreedomSpec struct {
	CreativeFeaturesSpec CreativeFeaturesSpec `json:"creative_features_spec"`
}

// CreativeRequest is the body of POST /act_{id}/adcreatives. A creative is
// immutable at Meta, so a change means a new creative and a new ad.
type CreativeRequest struct {
	Name                 string               `json:"name"`
	ObjectStorySpec      ObjectStorySpec      `json:"object_story_spec"`
	DegreesOfFreedomSpec DegreesOfFreedomSpec `json:"degrees_of_freedom_spec"`
}

// CreativeRef names the creative an ad shows.
type CreativeRef struct {
	CreativeID string `json:"creative_id"`
}

// AdRequest is the body of POST /act_{id}/ads.
type AdRequest struct {
	Name     string      `json:"name"`
	AdSetID  string      `json:"adset_id"`
	Creative CreativeRef `json:"creative"`
	Status   string      `json:"status"`
}

// kindSpec is what differs between the three kinds in Meta's terms (ADR
// 0043, "What each kind is in Meta's terms").
type kindSpec struct {
	objective        string
	optimizationGoal string
	destinationType  string
	promotesPage     bool
}

func specOf(k ads.Kind) (kindSpec, error) {
	switch k {
	case ads.KindTraffic:
		return kindSpec{objective: "OUTCOME_TRAFFIC", optimizationGoal: "LINK_CLICKS"}, nil
	case ads.KindWhatsApp:
		return kindSpec{objective: "OUTCOME_ENGAGEMENT", optimizationGoal: "CONVERSATIONS",
			destinationType: "WHATSAPP", promotesPage: true}, nil
	case ads.KindLeadForm:
		return kindSpec{objective: "OUTCOME_LEADS", optimizationGoal: "LEAD_GENERATION",
			destinationType: "ON_AD", promotesPage: true}, nil
	}
	return kindSpec{}, ads.ErrInvalidKind
}

// NewCampaignRequest returns the campaign body of in.Ad. It returns
// ads.ErrInvalidKind for a kind it does not know.
func NewCampaignRequest(in appads.CreateInput) (CampaignRequest, error) {
	spec, err := specOf(in.Ad.Kind())
	if err != nil {
		return CampaignRequest{}, err
	}
	return CampaignRequest{
		Name: in.Ad.Name(), Objective: spec.objective, Status: statusPaused,
		SpecialAdCategories: []string{},
	}, nil
}

// NewAdSetRequest returns the ad set body of in.Ad, under in.Parents.CampaignID.
// It returns ErrMissingFact when the campaign id, the Page (for the kinds
// that promote it) or the store's time zone is missing.
func NewAdSetRequest(in appads.CreateInput) (AdSetRequest, error) {
	spec, err := specOf(in.Ad.Kind())
	if err != nil {
		return AdSetRequest{}, err
	}
	switch {
	case in.Parents.CampaignID == "":
		return AdSetRequest{}, missing("campaign id")
	case in.Facts.Location == nil:
		return AdSetRequest{}, missing("time zone")
	case spec.promotesPage && in.Facts.PageID == "":
		return AdSetRequest{}, missing("page id")
	}
	start, end := instants(in.Ad.Schedule(), in.Facts.Location)
	req := AdSetRequest{
		Name: in.Ad.Name(), CampaignID: in.Parents.CampaignID, Status: statusPaused,
		DailyBudget: in.Ad.Budget().Daily().Cents(), BillingEvent: "IMPRESSIONS",
		OptimizationGoal: spec.optimizationGoal, BidStrategy: "LOWEST_COST_WITHOUT_CAP",
		DestinationType: spec.destinationType, Targeting: targetingOf(in.Ad.Area()),
		StartTime: start, EndTime: end,
	}
	if spec.promotesPage {
		req.PromotedObject = &PromotedObject{PageID: in.Facts.PageID}
	}
	return req, nil
}

// instants turns the schedule's civil dates into RFC 3339 instants in the
// store's zone: the start at 00:00 of its first day, and the end at 00:00 of
// the day after its last, so the last day runs whole. The end is empty for
// an ad with no end date.
func instants(s ads.Schedule, loc *time.Location) (start, end string) {
	at := func(date string) time.Time {
		t, err := time.ParseInLocation(time.DateOnly, date, loc)
		if err != nil {
			// A CivilDate always prints as YYYY-MM-DD, so this cannot happen.
			panic(fmt.Sprintf("meta: civil date %q: %v", date, err))
		}
		return t
	}
	start = at(s.Start().String()).Format(time.RFC3339)
	if s.HasEnd() {
		end = at(s.End().String()).AddDate(0, 0, 1).Format(time.RFC3339)
	}
	return start, end
}

// targetingOf builds the geography and switches the automatic expansions
// off. An area with coordinates targets a circle; one without targets the
// city by its Meta key (assumptions.go, check 3).
func targetingOf(a ads.Area) Targeting {
	t := Targeting{TargetingAutomation: TargetingAutomation{IndividualSetting{Device: 0}}}
	if p, ok := a.Centre(); ok {
		t.GeoLocations.CustomLocations = []CircleTarget{{
			Latitude: p.Lat, Longitude: p.Lng, Radius: a.RadiusKm(), DistanceUnit: distanceUnit,
		}}
		return t
	}
	t.GeoLocations.Cities = []CityTarget{{Key: a.CityKey(), Radius: a.RadiusKm(), DistanceUnit: distanceUnit}}
	return t
}

// NewCreativeRequest returns the creative body of in.Ad: the store's photo
// and text, and the button of the kind. It returns ErrMissingFact when the
// Page, the photo hash or what the kind needs (the link, the welcome text or
// the lead form id) is missing.
func NewCreativeRequest(in appads.CreateInput) (CreativeRequest, error) {
	if _, err := specOf(in.Ad.Kind()); err != nil {
		return CreativeRequest{}, err
	}
	if in.Facts.PageID == "" {
		return CreativeRequest{}, missing("page id")
	}
	if in.Facts.ImageHash == "" {
		return CreativeRequest{}, missing("image hash")
	}
	link := LinkData{
		Message: in.Ad.Text(), ImageHash: in.Facts.ImageHash, Name: in.Facts.Headline,
	}
	if err := setButton(&link, in); err != nil {
		return CreativeRequest{}, err
	}
	return CreativeRequest{
		Name:            in.Ad.Name(),
		ObjectStorySpec: ObjectStorySpec{PageID: in.Facts.PageID, LinkData: link},
		DegreesOfFreedomSpec: DegreesOfFreedomSpec{CreativeFeaturesSpec{
			ProductExtensions: ProductExtensions{EnrollStatus: productExtensionsOptOut},
		}},
	}, nil
}

// setButton fills the link and the call to action of the kind.
func setButton(l *LinkData, in appads.CreateInput) error {
	switch in.Ad.Kind() {
	case ads.KindTraffic:
		if in.Facts.LinkURL == "" {
			return missing("link url")
		}
		l.Link = in.Facts.LinkURL
		l.CallToAction = CallToAction{Type: ctaTraffic, Value: CallToActionValue{Link: in.Facts.LinkURL}}
	case ads.KindWhatsApp:
		if in.Facts.WelcomeText == "" {
			return missing("welcome text")
		}
		welcome, err := welcomeMessage(in.Facts.WelcomeText)
		if err != nil {
			return err
		}
		l.Link = whatsAppLink
		l.CallToAction = CallToAction{Type: ctaWhatsApp, Value: CallToActionValue{AppDestination: "WHATSAPP"}}
		l.PageWelcomeMessage = welcome
	case ads.KindLeadForm:
		if in.Facts.LeadFormID == "" {
			return missing("lead form id")
		}
		l.Link = leadFormLink
		l.CallToAction = CallToAction{Type: ctaLeadForm, Value: CallToActionValue{LeadGenFormID: in.Facts.LeadFormID}}
	}
	return nil
}

// welcomeMessage writes the page_welcome_message value, which Meta takes as
// a JSON document inside a string (assumptions.go, check 7).
func welcomeMessage(text string) (string, error) {
	doc := map[string]any{
		"type": "VISUAL_EDITOR", "version": 2, "landing_screen_type": "welcome_message", "media_type": "text",
		"text_format": map[string]any{
			"customer_action_type": "autofill_message",
			"message": map[string]any{
				"text":             text,
				"autofill_message": map[string]any{"content": welcomeAutofill},
			},
		},
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("write welcome message: %w", err)
	}
	return string(b), nil
}

// NewAdRequest returns the ad body: the creative shown in the ad set. It
// returns ErrMissingFact when in.Parents lacks the ad set or the creative.
func NewAdRequest(in appads.CreateInput) (AdRequest, error) {
	if _, err := specOf(in.Ad.Kind()); err != nil {
		return AdRequest{}, err
	}
	switch {
	case in.Parents.AdSetID == "":
		return AdRequest{}, missing("ad set id")
	case in.Parents.CreativeID == "":
		return AdRequest{}, missing("creative id")
	}
	return AdRequest{
		Name: in.Ad.Name(), AdSetID: in.Parents.AdSetID,
		Creative: CreativeRef{CreativeID: in.Parents.CreativeID}, Status: statusPaused,
	}, nil
}
