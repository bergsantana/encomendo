package models

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdColumns reads an ads row (0035, paused_for from 0047) into Ad. budget_changes, a
// timestamptz[], is read as a JSON list of RFC 3339 instants.
const AdColumns = "tenant_id, id, kind, name, text, headline, welcome_message, lead_form_asks_email, " +
	"lead_form_asks_opt_in, target_kind, target_id, photo_source, photo_id, status, rejection_reason, issue, paused_for, " +
	"daily_budget_cents, currency, area_city_key, area_city_name, area_region, area_radius_km, area_lat, area_lng, " +
	"starts_on, ends_on, meta_image_hash, meta_lead_form_id, meta_campaign_id, meta_adset_id, meta_creative_id, " +
	"meta_ad_id, submitting_since, COALESCE(array_to_json(budget_changes)::text, '[]') AS budget_changes, " +
	"total_spend_cents, total_reach, total_impressions, total_clicks, total_conversations, total_leads, " +
	"results_fetched_at, ended_at, created_by, version, created_at, updated_at"

// Ad maps ads (0035): one ad of the store with what Meta made for it and
// the worker's whole-life totals (ADR 0043, phase 2).
type Ad struct {
	TenantID           string     `gorm:"column:tenant_id"`
	ID                 string     `gorm:"column:id"`
	Kind               string     `gorm:"column:kind"`
	Name               string     `gorm:"column:name"`
	Text               string     `gorm:"column:text"`
	Headline           *string    `gorm:"column:headline"`
	WelcomeMessage     *string    `gorm:"column:welcome_message"`
	LeadFormAsksEmail  *bool      `gorm:"column:lead_form_asks_email"`
	LeadFormAsksOptIn  *bool      `gorm:"column:lead_form_asks_opt_in"`
	TargetKind         string     `gorm:"column:target_kind"`
	TargetID           *string    `gorm:"column:target_id"`
	PhotoSource        string     `gorm:"column:photo_source"`
	PhotoID            *string    `gorm:"column:photo_id"`
	Status             string     `gorm:"column:status"`
	RejectionReason    *string    `gorm:"column:rejection_reason"`
	Issue              *string    `gorm:"column:issue"`
	PausedFor          *string    `gorm:"column:paused_for"`
	DailyBudgetCents   int64      `gorm:"column:daily_budget_cents"`
	Currency           string     `gorm:"column:currency"`
	AreaCityKey        string     `gorm:"column:area_city_key"`
	AreaCityName       string     `gorm:"column:area_city_name"`
	AreaRegion         *string    `gorm:"column:area_region"`
	AreaRadiusKm       int        `gorm:"column:area_radius_km"`
	AreaLat            *float64   `gorm:"column:area_lat"`
	AreaLng            *float64   `gorm:"column:area_lng"`
	StartsOn           time.Time  `gorm:"column:starts_on"`
	EndsOn             *time.Time `gorm:"column:ends_on"`
	MetaImageHash      *string    `gorm:"column:meta_image_hash"`
	MetaLeadFormID     *string    `gorm:"column:meta_lead_form_id"`
	MetaCampaignID     *string    `gorm:"column:meta_campaign_id"`
	MetaAdSetID        *string    `gorm:"column:meta_adset_id"`
	MetaCreativeID     *string    `gorm:"column:meta_creative_id"`
	MetaAdID           *string    `gorm:"column:meta_ad_id"`
	SubmittingSince    *time.Time `gorm:"column:submitting_since"`
	BudgetChanges      string     `gorm:"column:budget_changes"`
	TotalSpendCents    int64      `gorm:"column:total_spend_cents"`
	TotalReach         *int64     `gorm:"column:total_reach"`
	TotalImpressions   int64      `gorm:"column:total_impressions"`
	TotalClicks        int64      `gorm:"column:total_clicks"`
	TotalConversations int64      `gorm:"column:total_conversations"`
	TotalLeads         int64      `gorm:"column:total_leads"`
	ResultsFetchedAt   *time.Time `gorm:"column:results_fetched_at"`
	EndedAt            *time.Time `gorm:"column:ended_at"`
	CreatedBy          string     `gorm:"column:created_by"`
	Version            int        `gorm:"column:version"`
	CreatedAt          time.Time  `gorm:"column:created_at"`
	UpdatedAt          time.Time  `gorm:"column:updated_at"`
}

// TableName returns ads.
func (Ad) TableName() string { return "ads" }

func textOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// AdFromRecord returns the row of the ad.
func AdFromRecord(r ads.Record) Ad {
	s := r.Spec
	m := Ad{
		TenantID: s.TenantID.String(), ID: s.ID.String(), Kind: string(s.Kind), Name: s.Name, Text: s.Text,
		Headline: textOrNil(s.Creative.Headline), WelcomeMessage: textOrNil(s.Creative.WelcomeMessage),
		TargetKind: string(s.Target.Kind), PhotoSource: string(s.Photo.Source), Status: string(r.Status),
		RejectionReason: textOrNil(r.Reason), Issue: textOrNil(string(r.Issue)), PausedFor: textOrNil(string(r.PausedFor)),
		DailyBudgetCents: s.Budget.Daily().Cents(), Currency: s.Budget.Daily().Currency(),
		AreaCityKey: s.Area.CityKey(), AreaCityName: s.Area.Name(),
		AreaRegion: textOrNil(s.Area.Region()), AreaRadiusKm: s.Area.RadiusKm(), StartsOn: dateValue(s.Schedule.Start()),
		EndsOn: dateOrNil(s.Schedule.End()), SubmittingSince: timeOrNil(r.Submitting), BudgetChanges: changesText(r.BudgetChanges),
		ResultsFetchedAt: timeOrNil(r.FetchedAt), EndedAt: timeOrNil(r.EndedAt), CreatedBy: s.CreatedBy.String(),
		Version: r.Version, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
	if !s.Target.ID.IsZero() {
		m.TargetID = textOrNil(s.Target.ID.String())
	}
	if !s.Photo.ID.IsZero() {
		m.PhotoID = textOrNil(s.Photo.ID.String())
	}
	if f := s.Creative.LeadForm; f != nil {
		m.LeadFormAsksEmail, m.LeadFormAsksOptIn = &f.AsksEmail, &f.AsksOptIn
	}
	if p, ok := s.Area.Centre(); ok {
		m.AreaLat, m.AreaLng = &p.Lat, &p.Lng
	}
	m.setProgress(r.Progress)
	m.setTotals(r.Totals)
	return m
}

func (m *Ad) setProgress(p ads.Progress) {
	m.MetaImageHash, m.MetaLeadFormID = textOrNil(p.ImageHash), textOrNil(p.LeadFormID)
	m.MetaCampaignID, m.MetaAdSetID = textOrNil(p.Refs.CampaignID), textOrNil(p.Refs.AdSetID)
	m.MetaCreativeID, m.MetaAdID = textOrNil(p.Refs.CreativeID), textOrNil(p.Refs.AdID)
}

func (m *Ad) setTotals(t ads.Totals) {
	m.TotalSpendCents, m.TotalImpressions, m.TotalClicks = t.Spend.Cents(), t.Impressions, t.Clicks
	m.TotalConversations, m.TotalLeads = t.Conversations, t.Leads
	if t.HasReach {
		reach := t.Reach
		m.TotalReach = &reach
	}
}

// changesText writes budget change times as a Postgres array literal of
// RFC 3339 instants, which InsertValues and UpdateValues cast.
func changesText(ts []time.Time) string {
	parts := make([]string, 0, len(ts))
	for _, t := range ts {
		parts = append(parts, `"`+t.UTC().Format(time.RFC3339Nano)+`"`)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// InsertValues returns every column of a new row, at version 1.
func (m Ad) InsertValues() map[string]any {
	v := m.UpdateValues(1)
	for k, val := range map[string]any{
		"tenant_id": m.TenantID, "id": m.ID, "kind": m.Kind, "name": m.Name, "text": m.Text,
		"headline": nilable(m.Headline), "welcome_message": nilable(m.WelcomeMessage),
		"lead_form_asks_email": nilable(m.LeadFormAsksEmail), "lead_form_asks_opt_in": nilable(m.LeadFormAsksOptIn),
		"target_kind": m.TargetKind, "target_id": nilable(m.TargetID), "photo_source": m.PhotoSource,
		"photo_id": nilable(m.PhotoID), "currency": m.Currency, "area_city_key": m.AreaCityKey,
		"area_city_name": m.AreaCityName, "area_region": nilable(m.AreaRegion), "area_radius_km": m.AreaRadiusKm,
		"area_lat": nilable(m.AreaLat), "area_lng": nilable(m.AreaLng), "starts_on": m.StartsOn, "ends_on": nilable(m.EndsOn),
		"created_by": m.CreatedBy, "created_at": m.CreatedAt,
	} {
		v[k] = val
	}
	return v
}

// UpdateValues returns the columns an update may change (0035's grant,
// paused_for from 0047's), with the new version.
func (m Ad) UpdateValues(version int) map[string]any {
	return map[string]any{
		"status": m.Status, "rejection_reason": nilable(m.RejectionReason), "issue": nilable(m.Issue),
		"daily_budget_cents": m.DailyBudgetCents, "meta_image_hash": nilable(m.MetaImageHash),
		"meta_lead_form_id": nilable(m.MetaLeadFormID), "meta_campaign_id": nilable(m.MetaCampaignID),
		"meta_adset_id": nilable(m.MetaAdSetID), "meta_creative_id": nilable(m.MetaCreativeID),
		"meta_ad_id": nilable(m.MetaAdID), "submitting_since": nilable(m.SubmittingSince),
		"budget_changes": gorm.Expr("CAST(? AS timestamptz[])", m.BudgetChanges), "total_spend_cents": m.TotalSpendCents,
		"total_reach": nilable(m.TotalReach), "total_impressions": m.TotalImpressions, "total_clicks": m.TotalClicks,
		"total_conversations": m.TotalConversations, "total_leads": m.TotalLeads,
		"results_fetched_at": nilable(m.ResultsFetchedAt), "ended_at": nilable(m.EndedAt), "version": version,
		"updated_at": m.UpdatedAt, "paused_for": nilable(m.PausedFor),
	}
}

// ToRecord returns the stored ad, for ads.Restore.
func (m Ad) ToRecord() (ads.Record, error) {
	spec, err := m.spec()
	if err != nil {
		return ads.Record{}, err
	}
	changes, err := parseChanges(m.BudgetChanges)
	if err != nil {
		return ads.Record{}, err
	}
	spend, err := shared.NewMoney(m.TotalSpendCents, m.Currency)
	if err != nil {
		return ads.Record{}, err
	}
	totals := ads.Totals{Spend: spend, Impressions: m.TotalImpressions, Clicks: m.TotalClicks,
		Conversations: m.TotalConversations, Leads: m.TotalLeads}
	if m.TotalReach != nil {
		totals.Reach, totals.HasReach = *m.TotalReach, true
	}
	return ads.Record{
		Spec: spec, Status: ads.Status(m.Status), Reason: deref(m.RejectionReason), Issue: ads.Issue(deref(m.Issue)),
		PausedFor: ads.PauseCause(deref(m.PausedFor)),
		Progress: ads.Progress{ImageHash: deref(m.MetaImageHash), LeadFormID: deref(m.MetaLeadFormID), Refs: ads.MetaRefs{
			CampaignID: deref(m.MetaCampaignID), AdSetID: deref(m.MetaAdSetID), CreativeID: deref(m.MetaCreativeID), AdID: deref(m.MetaAdID),
		}},
		Submitting: zeroTime(m.SubmittingSince), EndedAt: zeroTime(m.EndedAt), CreatedAt: m.CreatedAt.UTC(),
		UpdatedAt: m.UpdatedAt.UTC(), Version: m.Version, Totals: totals, FetchedAt: zeroTime(m.ResultsFetchedAt),
		BudgetChanges: changes,
	}, nil
}

func parseChanges(s string) ([]time.Time, error) {
	var out []time.Time
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, fmt.Errorf("budget_changes %q: %w", s, err)
	}
	for i := range out {
		out[i] = out[i].UTC()
	}
	return out, nil
}

// spec rebuilds what the store wrote; ads.Restore checks it.
func (m Ad) spec() (ads.Spec, error) {
	ids, err := m.ids()
	if err != nil {
		return ads.Spec{}, err
	}
	daily, err := shared.NewMoney(m.DailyBudgetCents, m.Currency)
	if err != nil {
		return ads.Spec{}, err
	}
	budget, err := ads.RestoreBudget(daily)
	if err != nil {
		return ads.Spec{}, err
	}
	area, err := m.area()
	if err != nil {
		return ads.Spec{}, err
	}
	sched, err := ads.NewSchedule(dateOfValue(m.StartsOn), dateOf(m.EndsOn))
	if err != nil {
		return ads.Spec{}, err
	}
	c := ads.Creative{Headline: deref(m.Headline), WelcomeMessage: deref(m.WelcomeMessage)}
	if m.LeadFormAsksEmail != nil && m.LeadFormAsksOptIn != nil {
		c.LeadForm = &ads.LeadForm{AsksEmail: *m.LeadFormAsksEmail, AsksOptIn: *m.LeadFormAsksOptIn}
	}
	return ads.Spec{
		TenantID: ids.tenant, ID: ids.id, Kind: ads.Kind(m.Kind), Name: m.Name, Text: m.Text,
		Target: ads.Target{Kind: ads.TargetKind(m.TargetKind), ID: ids.target},
		Photo:  ads.Photo{Source: ads.PhotoSource(m.PhotoSource), ID: ids.photo}, Creative: c,
		Budget: budget, Area: area, Schedule: sched, CreatedBy: ids.by,
	}, nil
}

type adIDs struct {
	tenant shared.TenantID
	id     shared.ID
	target shared.ID
	photo  shared.PhotoID
	by     shared.UserID
}

func (m Ad) ids() (adIDs, error) {
	var out adIDs
	var err error
	if out.tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return adIDs{}, err
	}
	if out.id, err = parseID[shared.ID](m.ID); err != nil {
		return adIDs{}, err
	}
	if out.by, err = parseID[shared.UserID](m.CreatedBy); err != nil {
		return adIDs{}, err
	}
	if m.TargetID != nil {
		if out.target, err = parseID[shared.ID](*m.TargetID); err != nil {
			return adIDs{}, err
		}
	}
	if m.PhotoID != nil {
		if out.photo, err = parseID[shared.PhotoID](*m.PhotoID); err != nil {
			return adIDs{}, err
		}
	}
	return out, nil
}

func (m Ad) area() (ads.Area, error) {
	var centre *ads.Point
	if m.AreaLat != nil && m.AreaLng != nil {
		centre = &ads.Point{Lat: *m.AreaLat, Lng: *m.AreaLng}
	}
	a, err := ads.NewArea(m.AreaCityKey, m.AreaCityName, m.AreaRadiusKm, centre)
	if err != nil {
		return ads.Area{}, err
	}
	return a.WithRegion(deref(m.AreaRegion))
}

// AdResult maps ad_results (0035): one ad's results of one day.
type AdResult struct {
	TenantID      string    `gorm:"column:tenant_id"`
	AdID          string    `gorm:"column:ad_id"`
	Day           time.Time `gorm:"column:day"`
	SpendCents    int64     `gorm:"column:spend_cents"`
	Currency      string    `gorm:"column:currency"`
	Reach         int64     `gorm:"column:reach"`
	Impressions   int64     `gorm:"column:impressions"`
	Clicks        int64     `gorm:"column:clicks"`
	Conversations int64     `gorm:"column:conversations"`
	Leads         int64     `gorm:"column:leads"`
	FetchedAt     time.Time `gorm:"column:fetched_at"`
}

// TableName returns ad_results.
func (AdResult) TableName() string { return "ad_results" }

// AdResultFrom returns the row of one day.
func AdResultFrom(tenant shared.TenantID, ad shared.ID, r ads.Results, fetchedAt time.Time) AdResult {
	return AdResult{
		TenantID: tenant.String(), AdID: ad.String(), Day: dateValue(r.Day), SpendCents: r.Spend.Cents(),
		Currency: r.Spend.Currency(), Reach: r.Reach, Impressions: r.Impressions, Clicks: r.Clicks,
		Conversations: r.Conversations, Leads: r.Leads, FetchedAt: fetchedAt.UTC(),
	}
}

// ToResults returns the stored day.
func (m AdResult) ToResults() (ads.Results, error) {
	spend, err := shared.NewMoney(m.SpendCents, m.Currency)
	if err != nil {
		return ads.Results{}, err
	}
	return ads.NewResults(ads.Results{
		Day: dateOfValue(m.Day), Spend: spend, Reach: m.Reach, Impressions: m.Impressions, Clicks: m.Clicks,
		Conversations: m.Conversations, Leads: m.Leads,
	})
}
