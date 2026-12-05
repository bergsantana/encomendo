package fake

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Campaigns is appcampaigns.CampaignStore in memory: versions, one campaign
// sending per store, and a template of the store (the foreign key).
type Campaigns struct {
	mu        sync.Mutex
	rows      map[rowKey]campaigns.CampaignRecord
	templates *Templates
}

var _ appcampaigns.CampaignStore = (*Campaigns)(nil)

// NewCampaigns returns an empty store; pass it to NewTemplates.
func NewCampaigns() *Campaigns { return &Campaigns{rows: map[rowKey]campaigns.CampaignRecord{}} }

func (r *Campaigns) records(t shared.TenantID) []campaigns.CampaignRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []campaigns.CampaignRecord
	for k, rec := range r.rows {
		if k.tenant == t {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b campaigns.CampaignRecord) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), strings.Compare(b.ID.String(), a.ID.String()))
	})
	return out
}

// finishedBefore returns the store's campaigns that ended before before.
func (r *Campaigns) finishedBefore(t shared.TenantID, before time.Time) map[shared.ID]bool {
	out := map[shared.ID]bool{}
	for _, rec := range r.records(t) {
		if !rec.FinishedAt.IsZero() && rec.FinishedAt.Before(before) {
			out[rec.ID] = true
		}
	}
	return out
}

// ByID implements appcampaigns.CampaignStore.
func (r *Campaigns) ByID(ctx context.Context, id shared.ID) (*campaigns.Campaign, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	rec, ok := r.rows[rowKey{t, id}]
	r.mu.Unlock()
	if !ok {
		return nil, appcampaigns.ErrCampaignNotFound
	}
	return campaigns.RestoreCampaign(rec)
}

// List implements appcampaigns.CampaignStore. The cursor is the offset.
func (r *Campaigns) List(ctx context.Context, status campaigns.CampaignStatus, page shared.PageRequest) (shared.Page[*campaigns.Campaign], error) {
	t, err := tenant(ctx)
	if err != nil {
		return shared.Page[*campaigns.Campaign]{}, err
	}
	var recs []campaigns.CampaignRecord
	for _, rec := range r.records(t) {
		if status == "" || rec.Status == status {
			recs = append(recs, rec)
		}
	}
	from, _ := strconv.Atoi(page.Cursor())
	var out shared.Page[*campaigns.Campaign]
	for i := from; i < len(recs) && len(out.Items) < page.Limit(); i++ {
		c, err := campaigns.RestoreCampaign(recs[i])
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, c)
		if i+1 < len(recs) && len(out.Items) == page.Limit() {
			out.NextCursor = strconv.Itoa(i + 1)
		}
	}
	return out, nil
}

// Insert implements appcampaigns.CampaignStore.
func (r *Campaigns) Insert(ctx context.Context, c *campaigns.Campaign) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	if c.TenantID() != t || c.Version() != 0 {
		return ErrWrongScope
	}
	if r.templates != nil && !r.templates.exists(t, c.TemplateID()) {
		return appcampaigns.ErrTemplateNotFound
	}
	return r.save(ctx, t, c, false)
}

// Update implements appcampaigns.CampaignStore.
func (r *Campaigns) Update(ctx context.Context, c *campaigns.Campaign) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	if r.templates != nil && !r.templates.exists(t, c.TemplateID()) {
		return appcampaigns.ErrTemplateNotFound
	}
	return r.save(ctx, t, c, true)
}

func (r *Campaigns) save(ctx context.Context, t shared.TenantID, c *campaigns.Campaign, update bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := rowKey{t, c.ID()}
	stored, had := r.rows[k]
	if had != update || (update && stored.Version != c.Version()) {
		return shared.ErrVersionConflict
	}
	if c.Status() == campaigns.CampaignSending {
		for k2, rec := range r.rows {
			if k2.tenant == t && k2.id != c.ID() && rec.Status == campaigns.CampaignSending {
				return appcampaigns.ErrCampaignSending
			}
		}
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	rec := c.Record()
	rec.Version = c.Version() + 1
	r.rows[k] = rec
	return nil
}

// DeleteDraft implements appcampaigns.CampaignStore.
func (r *Campaigns) DeleteDraft(ctx context.Context, id shared.ID, version int) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := rowKey{t, id}
	rec, ok := r.rows[k]
	switch {
	case !ok:
		return appcampaigns.ErrCampaignNotFound
	case rec.Version != version || rec.Status != campaigns.CampaignDraft:
		return shared.ErrVersionConflict
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	delete(r.rows, k)
	return nil
}

// Sending implements appcampaigns.CampaignStore.
func (r *Campaigns) Sending(ctx context.Context) (*campaigns.Campaign, bool, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, rec := range r.records(t) {
		if rec.Status == campaigns.CampaignSending {
			c, err := campaigns.RestoreCampaign(rec)
			return c, err == nil, err
		}
	}
	return nil, false, nil
}

// SendingWith implements appcampaigns.CampaignStore.
func (r *Campaigns) SendingWith(ctx context.Context, template shared.ID) ([]*campaigns.Campaign, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	var out []*campaigns.Campaign
	for _, rec := range r.records(t) {
		if rec.Status == campaigns.CampaignSending && rec.TemplateID == template {
			c, err := campaigns.RestoreCampaign(rec)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
	}
	return out, nil
}
