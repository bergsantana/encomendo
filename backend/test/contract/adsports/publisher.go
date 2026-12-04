package adsports

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// GraphPorts is the Connector with the ports of phase 2: what one store's
// token reaches at Meta.
type GraphPorts interface {
	appads.Connector
	appads.Publisher
	appads.Reporter
	appads.Locator
	appads.LeadReader
}

// PublisherHarness is the Meta Graph under test, with the levers the suite
// pulls to play what only Meta, or the store in Ads Manager, does.
type PublisherHarness struct {
	Graph GraphPorts
	// Code returns an authorization code ExchangeCode accepts once.
	Code func(t *testing.T) string
	// Approve and Reject play Meta's review of a Meta ad.
	Approve func(t *testing.T, metaAdID string)
	Reject  func(t *testing.T, metaAdID, reason string)
	// Billing plays the ad account's payment failing, for the Meta ad.
	Billing func(t *testing.T, adAccountID, metaAdID string)
	// AddDay adds one day of delivery to the Meta ad.
	AddDay func(t *testing.T, metaAdID string, day ads.Results)
	// UseBudgetChanges uses up the hour's budget changes of the ad set, as
	// changes in Ads Manager would.
	UseBudgetChanges func(t *testing.T, access appads.Secret, adSetID string)
	// Revoke makes every token fail; Break makes Meta answer an outage (on)
	// or heals it (off).
	Revoke func(t *testing.T)
	Break  func(t *testing.T, on bool)
	// SendLead plays a person filling a form of the Page with the name
	// "Maria Souza", the phone "+55 92 99123-4567" and the opt-in checked,
	// and returns the lead's leadgen id.
	SendLead func(t *testing.T, pageID string) string
}

type publisherCase struct {
	name string
	run  func(*testing.T, PublisherHarness)
}

// PublisherCases are the contract of appads.Publisher, Reporter and
// Locator.
var PublisherCases = []publisherCase{
	{"MinimumBudget is in BRL and above zero", publisherMinimum},
	{"the chain makes every object PAUSED, once per key", publisherChain},
	{"SetStatus switches the campaign, and an archived one stays archived", publisherStatus},
	{"SetDailyBudget changes the ad set until the hour's limit", publisherBudget},
	{"Delete removes an object, and again is no error", publisherDelete},
	{"AdState follows Meta's review and the account", publisherReview},
	{"Insights reads the period's days and Lifetime the whole life", publisherInsights},
	{"CreateLeadForm makes one form per key and needs a privacy link", publisherLeadForm},
	{"UploadImage refuses what is not a photo", publisherBadImage},
	{"SearchCities finds Brazilian cities by the start of the name", publisherCities},
	{"FetchLead reads a contact of the Page, and one Meta does not hold is not found", publisherFetchLead},
	{"a revoked token and an outage keep their meaning", publisherFailures},
}

// RunPublisher runs every case; fresh makes a new harness for each.
func RunPublisher(t *testing.T, fresh func(t *testing.T) PublisherHarness) {
	t.Helper()
	for _, c := range PublisherCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

// store is one logged-in store at Meta, with its Page and BRL ad account.
type store struct {
	access  appads.Secret
	page    string
	account string
}

func storeOf(t *testing.T, h PublisherHarness) store {
	t.Helper()
	l, err := h.Graph.ExchangeCode(t.Context(), h.Code(t))
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	pages, err := h.Graph.ListPages(t.Context(), l.Access)
	if err != nil || len(pages) == 0 {
		t.Fatalf("ListPages = %v, %v", pages, err)
	}
	accounts, err := h.Graph.ListAdAccounts(t.Context(), l.Access)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range accounts {
		if a.Currency == ads.Currency {
			return store{access: l.Access, page: pages[0].ID, account: a.ID}
		}
	}
	t.Fatal("no ad account in BRL")
	return store{}
}

// photo is a small PNG.
func photo(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := range 8 {
		img.Set(i, i, color.RGBA{R: 200, A: 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func money(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, ads.Currency)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// newAd is a traffic ad of the store page, as a draft.
func newAd(t *testing.T, id byte) *ads.Ad {
	t.Helper()
	budget, err := ads.NewBudget(money(t, 2500), money(t, 600))
	if err != nil {
		t.Fatal(err)
	}
	area, err := ads.NewArea("269969", "Campinas", 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	start, _ := shared.ParseCivilDate("2026-12-10")
	sched, err := ads.NewSchedule(start, shared.CivilDate{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := ads.New(ads.Spec{
		TenantID: shared.TenantID{1}, ID: shared.ID{id}, Kind: ads.KindTraffic, Name: "Kit Natal", Text: "Monte o seu kit.",
		Target: ads.Target{Kind: ads.TargetPage}, Photo: ads.Photo{Source: ads.PhotoStoreCover}, Budget: budget, Area: area,
		Schedule: sched, CreatedBy: shared.UserID{9},
	}, time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// chain makes the whole chain of a new ad and returns its ids.
func chain(t *testing.T, h PublisherHarness, s store, id byte) ads.MetaRefs {
	t.Helper()
	ctx := t.Context()
	a := newAd(t, id)
	hash, err := h.Graph.UploadImage(ctx, s.access, s.account, appads.Image{Name: "capa", Data: photo(t)})
	if err != nil || hash == "" {
		t.Fatalf("UploadImage = %q, %v", hash, err)
	}
	in := appads.CreateInput{Ad: a, Facts: appads.Facts{
		PageID: s.page, AdAccountID: s.account, ImageHash: hash, Location: time.UTC,
		LinkURL: "https://loja.encomendo.com.br/?utm_source=meta",
	}}
	var refs ads.MetaRefs
	for _, step := range []struct {
		key  appads.Step
		make func() (string, error)
		dst  *string
	}{
		{appads.StepCampaign, func() (string, error) { return h.Graph.CreateCampaign(ctx, s.access, in) }, &refs.CampaignID},
		{appads.StepAdSet, func() (string, error) { return h.Graph.CreateAdSet(ctx, s.access, in) }, &refs.AdSetID},
		{appads.StepCreative, func() (string, error) { return h.Graph.CreateCreative(ctx, s.access, in) }, &refs.CreativeID},
		{appads.StepAd, func() (string, error) { return h.Graph.CreateAd(ctx, s.access, in) }, &refs.AdID},
	} {
		in.Key, in.Parents = appads.NewKey(a.ID(), step.key), refs
		got, err := step.make()
		if err != nil || got == "" {
			t.Fatalf("create %s = %q, %v", step.key, got, err)
		}
		*step.dst = got
	}
	return refs
}

func publisherMinimum(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	m, err := h.Graph.MinimumBudget(t.Context(), s.access, s.account)
	if err != nil || m.Currency() != ads.Currency || m.Cents() <= 0 {
		t.Errorf("MinimumBudget = %v, %v", m, err)
	}
}

func publisherChain(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	refs := chain(t, h, s, 1)
	st, err := h.Graph.AdState(t.Context(), s.access, s.account, refs)
	if err != nil || st.Campaign != appads.RunPaused || st.Review != appads.ReviewPending {
		t.Errorf("AdState of a new chain = %+v, %v; want a PAUSED campaign in review", st, err)
	}
	a := newAd(t, 1)
	in := appads.CreateInput{Ad: a, Key: appads.NewKey(a.ID(), appads.StepCampaign), Facts: appads.Facts{AdAccountID: s.account, Location: time.UTC}}
	again, err := h.Graph.CreateCampaign(t.Context(), s.access, in)
	if err != nil || again != refs.CampaignID {
		t.Errorf("the same key = %q, %v; want the first campaign %q", again, err, refs.CampaignID)
	}
	other := chain(t, h, s, 2)
	if other.CampaignID == refs.CampaignID || other.AdID == refs.AdID {
		t.Error("another ad's keys gave the same objects")
	}
}

func publisherStatus(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	refs := chain(t, h, s, 1)
	ctx := t.Context()
	for _, want := range []appads.RunState{appads.RunActive, appads.RunPaused, appads.RunPaused, appads.RunArchived} {
		if err := h.Graph.SetStatus(ctx, s.access, refs.CampaignID, want); err != nil {
			t.Fatalf("SetStatus(%s) = %v", want, err)
		}
		if st, err := h.Graph.AdState(ctx, s.access, s.account, refs); err != nil || st.Campaign != want {
			t.Errorf("after SetStatus(%s): %+v, %v", want, st, err)
		}
	}
	if err := h.Graph.SetStatus(ctx, s.access, refs.CampaignID, appads.RunActive); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("switching an archived campaign on = %v, want a refusal", err)
	}
}

func publisherBudget(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	refs := chain(t, h, s, 1)
	b, err := ads.NewBudget(money(t, 4000), money(t, 600))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Graph.SetDailyBudget(t.Context(), s.access, refs.AdSetID, b); err != nil {
		t.Fatalf("SetDailyBudget = %v", err)
	}
	h.UseBudgetChanges(t, s.access, refs.AdSetID)
	err = h.Graph.SetDailyBudget(t.Context(), s.access, refs.AdSetID, b)
	if !errors.Is(err, appads.ErrBudgetLimitAtMeta) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a change past the hour's limit = %v, want ErrBudgetLimitAtMeta", err)
	}
}

func publisherDelete(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	refs := chain(t, h, s, 1)
	for range 2 {
		if err := h.Graph.Delete(t.Context(), s.access, refs.CampaignID); err != nil {
			t.Fatalf("Delete = %v", err)
		}
	}
	if st, err := h.Graph.AdState(t.Context(), s.access, s.account, refs); err != nil || st.Campaign != appads.RunDeleted {
		t.Errorf("AdState after the campaign's delete = %+v, %v", st, err)
	}
}

func publisherReview(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	ok, bad := chain(t, h, s, 1), chain(t, h, s, 2)
	h.Approve(t, ok.AdID)
	if st, err := h.Graph.AdState(t.Context(), s.access, s.account, ok); err != nil || st.Review != appads.ReviewApproved || st.Issue != ads.IssueNone {
		t.Errorf("an approved ad = %+v, %v", st, err)
	}
	const reason = "O anúncio não segue os Padrões de Publicidade."
	h.Reject(t, bad.AdID, reason)
	if st, err := h.Graph.AdState(t.Context(), s.access, s.account, bad); err != nil || st.Review != appads.ReviewRejected || !strings.Contains(st.Reason, reason) {
		t.Errorf("a rejected ad = %+v, %v", st, err)
	}
	h.Billing(t, s.account, ok.AdID)
	if st, err := h.Graph.AdState(t.Context(), s.access, s.account, ok); err != nil || st.Issue != ads.IssueBilling {
		t.Errorf("an account with a payment issue = %+v, %v", st, err)
	}
}

func publisherInsights(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	refs := chain(t, h, s, 1)
	ctx := t.Context()
	if life, err := h.Graph.Lifetime(ctx, s.access, refs.AdID); err != nil || !life.HasReach || life.Spend.Cents() != 0 {
		t.Errorf("Lifetime before delivery = %+v, %v", life, err)
	}
	day := func(s string) shared.CivilDate { d, _ := shared.ParseCivilDate(s); return d }
	for i, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		h.AddDay(t, refs.AdID, ads.Results{Day: day(d), Spend: money(t, int64(1000+i)), Reach: 50, Impressions: 80, Clicks: int64(i + 1)})
	}
	got, err := h.Graph.Insights(ctx, s.access, refs.AdID, day("2026-12-02"), day("2026-12-03"))
	if err != nil || len(got) != 2 || got[0].Day != day("2026-12-02") || got[1].Spend.Cents() != 1002 || got[1].Clicks != 3 {
		t.Fatalf("Insights = %+v, %v", got, err)
	}
	life, err := h.Graph.Lifetime(ctx, s.access, refs.AdID)
	if err != nil || !life.HasReach || life.Spend.Cents() != 3003 || life.Clicks != 6 || life.Reach <= 0 {
		t.Errorf("Lifetime = %+v, %v", life, err)
	}
}

func publisherLeadForm(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	form := appads.LeadForm{Name: "Kit Natal", PrivacyURL: "https://loja.encomendo.com.br/privacidade",
		ThankYouURL: "https://loja.encomendo.com.br/", AsksEmail: true, AsksOptIn: true, OptInText: "Quero receber novidades"}
	key := appads.NewKey(shared.ID{7}, appads.StepLeadForm)
	first, err := h.Graph.CreateLeadForm(t.Context(), s.access, s.page, form, key)
	if err != nil || first == "" {
		t.Fatalf("CreateLeadForm = %q, %v", first, err)
	}
	if again, err := h.Graph.CreateLeadForm(t.Context(), s.access, s.page, form, key); err != nil || again != first {
		t.Errorf("the same key = %q, %v; want %q", again, err, first)
	}
	form.PrivacyURL = ""
	if _, err := h.Graph.CreateLeadForm(t.Context(), s.access, s.page, form, appads.NewKey(shared.ID{8}, appads.StepLeadForm)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a form without a privacy link = %v, want a refusal", err)
	}
}

func publisherBadImage(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	_, err := h.Graph.UploadImage(t.Context(), s.access, s.account, appads.Image{Name: "x", Data: []byte("not a photo at all")})
	if !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("UploadImage of text = %v, want a refusal", err)
	}
}

func publisherCities(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	got, err := h.Graph.SearchCities(t.Context(), s.access, "camp", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range got {
		if c.Key == "" || !strings.HasPrefix(strings.ToLower(c.Name), "camp") {
			t.Errorf("city %+v", c)
		}
		found = found || (c.Name == "Campinas" && c.Region == "São Paulo")
	}
	if !found {
		t.Errorf("SearchCities(camp) = %+v, want Campinas, São Paulo", got)
	}
	if one, err := h.Graph.SearchCities(t.Context(), s.access, "camp", 1); err != nil || len(one) != 1 {
		t.Errorf("a limit of 1 = %+v, %v", one, err)
	}
}

func publisherFailures(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	h.Break(t, true)
	if _, err := h.Graph.MinimumBudget(t.Context(), s.access, s.account); !errors.Is(err, appads.ErrMetaUnavailable) {
		t.Errorf("an outage = %v", err)
	}
	h.Break(t, false)
	h.Revoke(t)
	_, err := h.Graph.MinimumBudget(t.Context(), s.access, s.account)
	if !errors.Is(err, appads.ErrMetaUnauthorized) || strings.Contains(err.Error(), s.access.Reveal()) {
		t.Errorf("a revoked token = %v", err)
	}
}

func publisherFetchLead(t *testing.T, h PublisherHarness) {
	s := storeOf(t, h)
	id := h.SendLead(t, s.page)
	got, err := h.Graph.FetchLead(t.Context(), s.access, s.page, id)
	if err != nil || got.OptIn == nil || !*got.OptIn {
		t.Fatalf("FetchLead = %+v, %v", got, err)
	}
	values := map[string]string{}
	for _, f := range got.Fields {
		values[f.Name] = strings.Join(f.Values, ",")
	}
	if values["full_name"] != "Maria Souza" || values["phone_number"] != "+55 92 99123-4567" {
		t.Errorf("fields = %v", values)
	}
	if _, err := h.Graph.FetchLead(t.Context(), s.access, s.page, "880999999999"); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("a lead Meta does not hold = %v, want ErrNotFound", err)
	}
}
