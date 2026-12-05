package fake

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type rowKey struct {
	tenant shared.TenantID
	id     shared.ID
}

// Templates is appcampaigns.TemplateStore in memory. Meta's name and id are
// unique per store. Gone holds button targets the catalog does not have:
// inserting a template that points at one is ErrTargetGone, as the
// target trigger refuses it.
type Templates struct {
	mu        sync.Mutex
	rows      map[rowKey]campaigns.TemplateRecord
	campaigns *Campaigns
	Gone      map[shared.ID]bool
}

var _ appcampaigns.TemplateStore = (*Templates)(nil)

// NewTemplates returns an empty store; InUse reads c.
func NewTemplates(c *Campaigns) *Templates {
	t := &Templates{rows: map[rowKey]campaigns.TemplateRecord{}, campaigns: c, Gone: map[shared.ID]bool{}}
	c.templates = t
	return t
}

// ByID implements appcampaigns.TemplateStore.
func (r *Templates) ByID(ctx context.Context, id shared.ID) (*campaigns.Template, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	rec, ok := r.rows[rowKey{t, id}]
	r.mu.Unlock()
	if !ok {
		return nil, appcampaigns.ErrTemplateNotFound
	}
	return campaigns.RestoreTemplate(rec)
}

// ByMetaID implements appcampaigns.TemplateStore.
func (r *Templates) ByMetaID(ctx context.Context, metaID string) (*campaigns.Template, bool, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, rec := range r.rows {
		if k.tenant == t && metaID != "" && rec.MetaID == metaID {
			tpl, err := campaigns.RestoreTemplate(rec)
			return tpl, err == nil, err
		}
	}
	return nil, false, nil
}

// List implements appcampaigns.TemplateStore: not deleted, newest first.
func (r *Templates) List(ctx context.Context) ([]*campaigns.Template, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	var recs []campaigns.TemplateRecord
	for k, rec := range r.rows {
		if k.tenant == t && rec.DeletedAt.IsZero() {
			recs = append(recs, rec)
		}
	}
	r.mu.Unlock()
	slices.SortFunc(recs, func(a, b campaigns.TemplateRecord) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), strings.Compare(b.ID.String(), a.ID.String()))
	})
	out := make([]*campaigns.Template, 0, len(recs))
	for _, rec := range recs {
		tpl, err := campaigns.RestoreTemplate(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, tpl)
	}
	return out, nil
}

// Insert implements appcampaigns.TemplateStore.
func (r *Templates) Insert(ctx context.Context, tpl *campaigns.Template) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	if tpl.TenantID() != t {
		return ErrWrongScope
	}
	if b := tpl.Button(); b != nil && !b.Target.ID.IsZero() && r.Gone[b.Target.ID] {
		return appcampaigns.ErrTargetGone
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := rowKey{t, tpl.ID()}
	if _, ok := r.rows[k]; ok {
		return shared.ErrConflict
	}
	if r.clash(t, tpl.ID(), tpl.MetaName(), tpl.MetaID()) {
		return shared.ErrConflict
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	r.rows[k] = tpl.Record()
	return nil
}

// clash reports whether another template of the store has the Meta name or
// id. Call it with mu held.
func (r *Templates) clash(t shared.TenantID, id shared.ID, metaName, metaID string) bool {
	for k, rec := range r.rows {
		if k.tenant != t || k.id == id {
			continue
		}
		if campaigns.MetaNameOf(rec.Name, rec.ID) == metaName || (metaID != "" && rec.MetaID == metaID) {
			return true
		}
	}
	return false
}

// Update implements appcampaigns.TemplateStore.
func (r *Templates) Update(ctx context.Context, tpl *campaigns.Template) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := rowKey{t, tpl.ID()}
	if _, ok := r.rows[k]; !ok {
		return appcampaigns.ErrTemplateNotFound
	}
	if r.clash(t, tpl.ID(), tpl.MetaName(), tpl.MetaID()) {
		return shared.ErrConflict
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	r.rows[k] = tpl.Record()
	return nil
}

// InUse implements appcampaigns.TemplateStore.
func (r *Templates) InUse(ctx context.Context, id shared.ID) ([]appcampaigns.Ref, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	var out []appcampaigns.Ref
	for _, rec := range r.campaigns.records(t) {
		if rec.TemplateID == id && (rec.Status == campaigns.CampaignDraft || rec.Status == campaigns.CampaignSending) {
			out = append(out, appcampaigns.Ref{ID: rec.ID, Name: rec.Name})
		}
	}
	return out, nil
}

// Names implements appcampaigns.TemplateStore.
func (r *Templates) Names(ctx context.Context, ids []shared.ID) (map[shared.ID]*campaigns.Template, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[shared.ID]*campaigns.Template{}
	for _, id := range ids {
		if rec, ok := r.rows[rowKey{t, id}]; ok {
			tpl, err := campaigns.RestoreTemplate(rec)
			if err != nil {
				return nil, err
			}
			out[id] = tpl
		}
	}
	return out, nil
}

func (r *Templates) exists(t shared.TenantID, id shared.ID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.rows[rowKey{t, id}]
	return ok
}
