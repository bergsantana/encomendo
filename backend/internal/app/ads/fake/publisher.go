package fake

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"strings"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// DefaultCities are the cities SearchCities knows.
var DefaultCities = []appads.City{
	{Key: "2673660", Name: "Campinas", Region: "São Paulo"},
	{Key: "2675401", Name: "Campina Grande", Region: "Paraíba"},
	{Key: "2671904", Name: "Manaus", Region: "Amazonas"},
	{Key: "2676360", Name: "São Paulo", Region: "São Paulo"},
}

// DefaultMinimumCents is the minimum daily budget every ad account answers
// until SetMinimum changes it.
const DefaultMinimumCents = 600

// object is one thing the fake made at Meta.
type object struct {
	kind   string
	status appads.RunState
	budget int64
	gone   bool
}

// publisherState is the Publisher's, Reporter's and Locator's side of the
// Connector; the Connector's mu guards it.
type publisherState struct {
	objects     map[string]*object
	byKey       map[appads.IdempotencyKey]string
	images      map[string]int
	minimum     int64
	budgetLimit bool
	review      map[string]appads.AdState
	days        map[string][]ads.Results
	lifetime    map[string]ads.Totals
	// forms are the lead forms made, by id, with the form as sent; leads
	// are the contacts Meta holds, by leadgen id, with their Page.
	forms map[string]appads.LeadForm
	leads map[string]heldLead
}

// heldLead is a contact Meta holds for a Page.
type heldLead struct {
	page string
	lead appads.MetaLead
}

func newPublisherState() publisherState {
	return publisherState{
		objects: map[string]*object{}, byKey: map[appads.IdempotencyKey]string{}, images: map[string]int{},
		minimum: DefaultMinimumCents, review: map[string]appads.AdState{}, days: map[string][]ads.Results{},
		lifetime: map[string]ads.Totals{}, forms: map[string]appads.LeadForm{}, leads: map[string]heldLead{},
	}
}

var (
	_ appads.Publisher = (*Connector)(nil)
	_ appads.Reporter  = (*Connector)(nil)
	_ appads.Locator   = (*Connector)(nil)
	_ appads.Graph     = (*Connector)(nil)
)

// SetMinimum sets the minimum daily budget, in centavos.
func (c *Connector) SetMinimum(cents int64) { c.mu.Lock(); c.pub.minimum = cents; c.mu.Unlock() }

// LimitBudgets makes SetDailyBudget answer ErrBudgetLimitAtMeta (on), as
// changes made in Ads Manager would, or heals it (off).
func (c *Connector) LimitBudgets(on bool) { c.mu.Lock(); c.pub.budgetLimit = on; c.mu.Unlock() }

// SetAdState sets what AdState reads for the Meta ad metaAdID.
func (c *Connector) SetAdState(metaAdID string, s appads.AdState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pub.review[metaAdID] = s
}

// SetResults sets the days and the lifetime totals of the Meta ad metaAdID.
func (c *Connector) SetResults(metaAdID string, days []ads.Results, lifetime ads.Totals) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pub.days[metaAdID], c.pub.lifetime[metaAdID] = append([]ads.Results{}, days...), lifetime
}

// Status returns the status of a Meta object and whether it exists.
func (c *Connector) Status(metaID string) (appads.RunState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.pub.objects[metaID]
	if !ok || o.gone {
		return "", false
	}
	return o.status, true
}

// Budget returns the daily budget of a Meta ad set, in centavos.
func (c *Connector) Budget(metaID string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if o, ok := c.pub.objects[metaID]; ok {
		return o.budget
	}
	return 0
}

// Objects returns how many objects of kind the fake made and still holds.
func (c *Connector) Objects(kind string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, o := range c.pub.objects {
		if o.kind == kind && !o.gone {
			n++
		}
	}
	return n
}

// enter counts the call, checks its failure and the token; the caller
// holds mu.
func (c *Connector) enter(ctx context.Context, method string, access appads.Secret) error {
	if err := c.begin(ctx, method); err != nil {
		return err
	}
	return c.check(access)
}

// create makes an object of kind once per key; the caller holds mu.
func (c *Connector) create(kind string, key appads.IdempotencyKey, budget int64) string {
	if id, ok := c.pub.byKey[key]; ok && key != "" {
		return id
	}
	c.seq++
	id := fmt.Sprintf("%d%06d", 238, c.seq)
	c.pub.objects[id] = &object{kind: kind, status: appads.RunPaused, budget: budget}
	if key != "" {
		c.pub.byKey[key] = id
	}
	return id
}

// MinimumBudget implements appads.Publisher.
func (c *Connector) MinimumBudget(ctx context.Context, access appads.Secret, _ string) (shared.Money, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "MinimumBudget", access); err != nil {
		return shared.Money{}, err
	}
	return shared.NewMoney(c.pub.minimum, ads.Currency)
}

// UploadImage implements appads.Publisher: the hash is the photo's size and
// name, so the same photo gives the same hash.
func (c *Connector) UploadImage(ctx context.Context, access appads.Secret, _ string, img appads.Image) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "UploadImage", access); err != nil {
		return "", err
	}
	if !isPhoto(img.Data) {
		// As adapter/meta: what is not a photo never reaches Meta.
		return "", fmt.Errorf("fake meta: not a JPEG, PNG or WebP photo: %w", shared.ErrInvalid)
	}
	hash := fmt.Sprintf("hash-%s-%d", img.Name, len(img.Data))
	c.pub.images[hash]++
	return hash, nil
}

// CreateLeadForm implements appads.Publisher.
func (c *Connector) CreateLeadForm(ctx context.Context, access appads.Secret, _ string, form appads.LeadForm, key appads.IdempotencyKey) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "CreateLeadForm", access); err != nil {
		return "", err
	}
	if form.PrivacyURL == "" {
		return "", &appads.RefusedError{Code: 100, Message: "privacy_policy is required."}
	}
	id := c.create("leadform", key, 0)
	c.pub.forms[id] = form
	return id, nil
}

// LeadForms returns the lead forms made, by Meta id, as they were sent.
func (c *Connector) LeadForms() map[string]appads.LeadForm {
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.pub.forms)
}

// PutLead makes Meta hold a contact of pageID's forms.
func (c *Connector) PutLead(pageID, leadgenID string, l appads.MetaLead) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pub.leads[leadgenID] = heldLead{page: pageID, lead: l}
}

// FetchLead implements appads.LeadReader: the business token must be
// valid, and a contact Meta does not hold for the Page is shared.ErrNotFound.
func (c *Connector) FetchLead(ctx context.Context, access appads.Secret, pageID, leadgenID string) (appads.MetaLead, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.begin(ctx, "FetchLead"); err != nil {
		return appads.MetaLead{}, err
	}
	if err := c.check(access); err != nil {
		return appads.MetaLead{}, err
	}
	h, ok := c.pub.leads[leadgenID]
	if !ok || h.page != pageID {
		return appads.MetaLead{}, fmt.Errorf("fake meta: no lead %s: %w", leadgenID, shared.ErrNotFound)
	}
	return h.lead, nil
}

// CreateCampaign implements appads.Publisher.
func (c *Connector) CreateCampaign(ctx context.Context, access appads.Secret, in appads.CreateInput) (string, error) {
	return c.createStep(ctx, "CreateCampaign", access, in, "campaign")
}

// CreateAdSet implements appads.Publisher: it needs the campaign.
func (c *Connector) CreateAdSet(ctx context.Context, access appads.Secret, in appads.CreateInput) (string, error) {
	return c.createStep(ctx, "CreateAdSet", access, in, "adset")
}

// CreateCreative implements appads.Publisher: it needs the photo's hash.
func (c *Connector) CreateCreative(ctx context.Context, access appads.Secret, in appads.CreateInput) (string, error) {
	return c.createStep(ctx, "CreateCreative", access, in, "creative")
}

// CreateAd implements appads.Publisher: it needs the ad set and the
// creative.
func (c *Connector) CreateAd(ctx context.Context, access appads.Secret, in appads.CreateInput) (string, error) {
	return c.createStep(ctx, "CreateAd", access, in, "ad")
}

func (c *Connector) createStep(ctx context.Context, method string, access appads.Secret, in appads.CreateInput, kind string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, method, access); err != nil {
		return "", err
	}
	missing := map[string]bool{
		"adset":    in.Parents.CampaignID == "",
		"creative": in.Facts.ImageHash == "" || (in.Ad.Kind() == ads.KindLeadForm && in.Facts.LeadFormID == ""),
		"ad":       in.Parents.AdSetID == "" || in.Parents.CreativeID == "",
	}[kind]
	if missing || in.Key == "" {
		return "", &appads.RefusedError{Code: 100, Message: "Invalid parameter for " + kind + "."}
	}
	return c.create(kind, in.Key, in.Ad.Budget().Daily().Cents()), nil
}

// object returns a live object; the caller holds mu.
func (c *Connector) object(metaID string) (*object, error) {
	o, ok := c.pub.objects[metaID]
	if !ok || o.gone {
		return nil, &appads.RefusedError{Code: 100, Subcode: 33, Message: "Object does not exist."}
	}
	return o, nil
}

// SetStatus implements appads.Publisher.
func (c *Connector) SetStatus(ctx context.Context, access appads.Secret, metaID string, state appads.RunState) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "SetStatus", access); err != nil {
		return err
	}
	o, err := c.object(metaID)
	if err != nil {
		return err
	}
	if o.status == appads.RunArchived && state != appads.RunArchived {
		return &appads.RefusedError{Code: 100, Message: "An archived object cannot be switched on."}
	}
	o.status = state
	return nil
}

// SetDailyBudget implements appads.Publisher.
func (c *Connector) SetDailyBudget(ctx context.Context, access appads.Secret, adSetID string, b ads.Budget) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "SetDailyBudget", access); err != nil {
		return err
	}
	if c.pub.budgetLimit {
		return fmt.Errorf("fake meta: %w", appads.ErrBudgetLimitAtMeta)
	}
	o, err := c.object(adSetID)
	if err != nil {
		return err
	}
	o.budget = b.Daily().Cents()
	return nil
}

// Delete implements appads.Publisher.
func (c *Connector) Delete(ctx context.Context, access appads.Secret, metaID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "Delete", access); err != nil {
		return err
	}
	if o, ok := c.pub.objects[metaID]; ok {
		o.gone = true
	}
	return nil
}

// AdState implements appads.Publisher: what SetAdState set, else a pending
// review; the campaign's status is the fake's own.
func (c *Connector) AdState(ctx context.Context, access appads.Secret, _ string, refs ads.MetaRefs) (appads.AdState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "AdState", access); err != nil {
		return appads.AdState{}, err
	}
	st, ok := c.pub.review[refs.AdID]
	if !ok {
		st = appads.AdState{Review: appads.ReviewPending}
	}
	st.Campaign = appads.RunDeleted
	if o, ok := c.pub.objects[refs.CampaignID]; ok && !o.gone {
		st.Campaign = o.status
	}
	return st, nil
}

// Insights implements appads.Reporter: the days SetResults set, from through
// to.
func (c *Connector) Insights(ctx context.Context, access appads.Secret, metaAdID string, from, to shared.CivilDate) ([]ads.Results, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "Insights", access); err != nil {
		return nil, err
	}
	out := []ads.Results{}
	for _, d := range c.pub.days[metaAdID] {
		if !d.Day.Before(from) && !d.Day.After(to) {
			out = append(out, d)
		}
	}
	return out, nil
}

// Lifetime implements appads.Reporter.
func (c *Connector) Lifetime(ctx context.Context, access appads.Secret, metaAdID string) (ads.Totals, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "Lifetime", access); err != nil {
		return ads.Totals{}, err
	}
	t, ok := c.pub.lifetime[metaAdID]
	if !ok {
		t = ads.ZeroTotals()
		t.HasReach = true
	}
	return t, nil
}

// SearchCities implements appads.Locator: the DefaultCities whose name
// starts with query, ignoring case.
func (c *Connector) SearchCities(ctx context.Context, access appads.Secret, query string, limit int) ([]appads.City, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(ctx, "SearchCities", access); err != nil {
		return nil, err
	}
	out := []appads.City{}
	for _, city := range DefaultCities {
		if strings.HasPrefix(strings.ToLower(city.Name), strings.ToLower(query)) && len(out) < limit {
			out = append(out, city)
		}
	}
	return out, nil
}

// isPhoto reports whether data starts as a JPEG, a PNG or a WebP does.
func isPhoto(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) || bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) ||
		(len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && string(data[8:12]) == "WEBP")
}
