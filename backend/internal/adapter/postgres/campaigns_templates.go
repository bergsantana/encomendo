package postgres

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MessageTemplates implements appcampaigns.TemplateStore on
// message_templates (0039), in a staff or system scope of a store.
type MessageTemplates struct{}

var _ appcampaigns.TemplateStore = (*MessageTemplates)(nil)

// NewMessageTemplates returns the repository.
func NewMessageTemplates() *MessageTemplates { return &MessageTemplates{} }

func restoreTemplate(m models.MessageTemplate) (*campaigns.Template, error) {
	rec, err := m.ToRecord()
	if err != nil {
		return nil, err
	}
	t, err := campaigns.RestoreTemplate(rec)
	if err != nil {
		return nil, fmt.Errorf("stored template %s: %w", m.ID, err)
	}
	return t, nil
}

func (r *MessageTemplates) find(ctx context.Context, where string, args ...any) ([]*campaigns.Template, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.MessageTemplate
	err = db.Table("message_templates").Select(models.MessageTemplateColumns).
		Where("tenant_id = ?", tenant.String()).Where(where, args...).Order("created_at DESC, id DESC").Find(&rows).Error
	if err != nil {
		return nil, wrap("read the templates", err)
	}
	out := make([]*campaigns.Template, 0, len(rows))
	for _, m := range rows {
		t, err := restoreTemplate(m)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// ByID implements appcampaigns.TemplateStore.
func (r *MessageTemplates) ByID(ctx context.Context, id shared.ID) (*campaigns.Template, error) {
	found, err := r.find(ctx, "id = ?", id.String())
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, appcampaigns.ErrTemplateNotFound
	}
	return found[0], nil
}

// ByMetaID implements appcampaigns.TemplateStore.
func (r *MessageTemplates) ByMetaID(ctx context.Context, metaID string) (*campaigns.Template, bool, error) {
	if metaID == "" {
		return nil, false, nil
	}
	found, err := r.find(ctx, "meta_id = ?", metaID)
	if err != nil || len(found) == 0 {
		return nil, false, err
	}
	return found[0], true, nil
}

// List implements appcampaigns.TemplateStore: not deleted, newest first.
func (r *MessageTemplates) List(ctx context.Context) ([]*campaigns.Template, error) {
	return r.find(ctx, "deleted_at IS NULL")
}

// Insert implements appcampaigns.TemplateStore. A button target that is not
// the store's item or kit is ErrTargetGone; Meta's name or id taken in the
// store is shared.ErrConflict.
func (*MessageTemplates) Insert(ctx context.Context, t *campaigns.Template) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if t.TenantID() != tenant {
		return fmt.Errorf("insert another store's template: %w", shared.ErrForbidden)
	}
	m := models.MessageTemplateFromRecord(t.Record(), t.MetaName())
	err = db.Create(&m).Error
	if code, _ := pgCode(err); code == "23503" {
		return appcampaigns.ErrTargetGone
	}
	return wrap("insert the template", err)
}

// Update implements appcampaigns.TemplateStore: status, reason, Meta id and
// deletion.
func (*MessageTemplates) Update(ctx context.Context, t *campaigns.Template) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	m := models.MessageTemplateFromRecord(t.Record(), t.MetaName())
	res := db.Table("message_templates").Where("tenant_id = ? AND id = ?", tenant.String(), m.ID).Updates(m.Update())
	ok, err := affected(res, "update the template")
	if err != nil {
		return err
	}
	if !ok {
		return appcampaigns.ErrTemplateNotFound
	}
	return nil
}

// InUse implements appcampaigns.TemplateStore.
func (*MessageTemplates) InUse(ctx context.Context, id shared.ID) ([]appcampaigns.Ref, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	err = db.Table("campaigns").Select("id, name").
		Where("tenant_id = ? AND template_id = ? AND status IN ('draft', 'sending')", tenant.String(), id.String()).
		Order("created_at DESC, id DESC").Find(&rows).Error
	if err != nil {
		return nil, wrap("read the campaigns using the template", err)
	}
	out := make([]appcampaigns.Ref, 0, len(rows))
	for _, r := range rows {
		cid, err := shared.ParseID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored campaign id: %w", err)
		}
		out = append(out, appcampaigns.Ref{ID: cid, Name: r.Name})
	}
	return out, nil
}

// Names implements appcampaigns.TemplateStore.
func (r *MessageTemplates) Names(ctx context.Context, ids []shared.ID) (map[shared.ID]*campaigns.Template, error) {
	out := map[shared.ID]*campaigns.Template{}
	if len(ids) == 0 {
		return out, nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = id.String()
	}
	found, err := r.find(ctx, "id IN ?", keys)
	if err != nil {
		return nil, err
	}
	for _, t := range found {
		out[t.ID()] = t
	}
	return out, nil
}

// Campaigns implements appcampaigns.CampaignStore on campaigns (0039), in a
// staff or system scope of a store.
type Campaigns struct{}

var _ appcampaigns.CampaignStore = (*Campaigns)(nil)

// NewCampaigns returns the repository.
func NewCampaigns() *Campaigns { return &Campaigns{} }

func restoreCampaign(m models.Campaign) (*campaigns.Campaign, error) {
	rec, err := m.ToRecord()
	if err != nil {
		return nil, err
	}
	c, err := campaigns.RestoreCampaign(rec)
	if err != nil {
		return nil, fmt.Errorf("stored campaign %s: %w", m.ID, err)
	}
	return c, nil
}

func (*Campaigns) find(ctx context.Context, where string, args ...any) ([]*campaigns.Campaign, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Campaign
	err = db.Table("campaigns").Select(models.CampaignColumns).Where("tenant_id = ?", tenant.String()).
		Where(where, args...).Order("created_at DESC, id DESC").Find(&rows).Error
	if err != nil {
		return nil, wrap("read the campaigns", err)
	}
	out := make([]*campaigns.Campaign, 0, len(rows))
	for _, m := range rows {
		c, err := restoreCampaign(m)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// ByID implements appcampaigns.CampaignStore.
func (r *Campaigns) ByID(ctx context.Context, id shared.ID) (*campaigns.Campaign, error) {
	found, err := r.find(ctx, "id = ?", id.String())
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, appcampaigns.ErrCampaignNotFound
	}
	return found[0], nil
}

// List implements appcampaigns.CampaignStore: newest first, by created_at
// then id, one page past the cursor.
func (*Campaigns) List(ctx context.Context, status campaigns.CampaignStatus, page shared.PageRequest) (shared.Page[*campaigns.Campaign], error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return shared.Page[*campaigns.Campaign]{}, err
	}
	after, paged, err := parseCursor(page.Cursor())
	if err != nil {
		return shared.Page[*campaigns.Campaign]{}, err
	}
	q := db.Table("campaigns").Select(models.CampaignColumns).Where("tenant_id = ?", tenant.String())
	if status != "" {
		q = q.Where("status = ?", string(status))
	}
	if paged {
		q = q.Where("(created_at, id) < (?, ?)", after.time(), after.id)
	}
	var rows []models.Campaign
	if err := q.Order("created_at DESC, id DESC").Limit(page.Limit() + 1).Find(&rows).Error; err != nil {
		return shared.Page[*campaigns.Campaign]{}, wrap("list the campaigns", err)
	}
	return pageOf(rows, page, func(m models.Campaign) position { return positionOf(m.CreatedAt, m.ID) }, restoreCampaign)
}

// Insert implements appcampaigns.CampaignStore. A template that is not the
// store's is ErrTemplateNotFound.
func (*Campaigns) Insert(ctx context.Context, c *campaigns.Campaign) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if c.TenantID() != tenant || c.Version() != 0 {
		return fmt.Errorf("insert another store's campaign, or one already stored: %w", shared.ErrForbidden)
	}
	m := models.CampaignFromRecord(c.Record())
	m.Version = 1
	return campaignError("insert the campaign", db.Create(&m).Error)
}

// campaignError maps a campaign write's errors: a second campaign sending
// is ErrCampaignSending, a template of no store ErrTemplateNotFound.
func campaignError(doing string, err error) error {
	switch code, constraint := pgCode(err); {
	case err == nil:
		return nil
	case code == "23505" && constraint == constraintOneSending:
		return appcampaigns.ErrCampaignSending
	case code == "23503":
		return appcampaigns.ErrTemplateNotFound
	}
	return wrap(doing, err)
}

// Update implements appcampaigns.CampaignStore.
func (*Campaigns) Update(ctx context.Context, c *campaigns.Campaign) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	m := models.CampaignFromRecord(c.Record())
	res := db.Table("campaigns").Where("tenant_id = ? AND id = ? AND version = ?", tenant.String(), m.ID, c.Version()).
		Updates(m.Update(c.Version() + 1))
	if res.Error != nil {
		return campaignError("update the campaign", res.Error)
	}
	if res.RowsAffected == 0 {
		return shared.ErrVersionConflict
	}
	return nil
}

// DeleteDraft implements appcampaigns.CampaignStore: only a draft at its
// version. No campaign is ErrCampaignNotFound; another version or a
// campaign that started is shared.ErrVersionConflict.
func (r *Campaigns) DeleteDraft(ctx context.Context, id shared.ID, version int) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	res := db.Exec(`DELETE FROM campaigns WHERE tenant_id = ? AND id = ? AND version = ? AND status = 'draft'`,
		tenant.String(), id.String(), version)
	ok, err := affected(res, "delete the draft")
	if err != nil || ok {
		return err
	}
	if _, err := r.ByID(ctx, id); err != nil {
		return err
	}
	return shared.ErrVersionConflict
}

// Sending implements appcampaigns.CampaignStore.
func (r *Campaigns) Sending(ctx context.Context) (*campaigns.Campaign, bool, error) {
	found, err := r.find(ctx, "status = 'sending'")
	if err != nil || len(found) == 0 {
		return nil, false, err
	}
	return found[0], true, nil
}

// SendingWith implements appcampaigns.CampaignStore.
func (r *Campaigns) SendingWith(ctx context.Context, template shared.ID) ([]*campaigns.Campaign, error) {
	return r.find(ctx, "status = 'sending' AND template_id = ?", template.String())
}
