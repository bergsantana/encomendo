package postgres

import (
	"context"
	"fmt"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// LeadRefs implements appleads.Refs over the store's ads (0035), under the
// caller's staff or system scope: an ad of another store is never found.
type LeadRefs struct{}

var _ appleads.Refs = (*LeadRefs)(nil)

// NewLeadRefs returns the reads.
func NewLeadRefs() *LeadRefs { return &LeadRefs{} }

// AdByMetaID implements appleads.Refs.
func (*LeadRefs) AdByMetaID(ctx context.Context, metaAdID string) (shared.ID, bool, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return shared.ID{}, false, err
	}
	var ids []string
	err = db.Table("ads").Where("tenant_id = ? AND meta_ad_id = ?", tenant.String(), metaAdID).Limit(1).Pluck("id", &ids).Error
	if err != nil {
		return shared.ID{}, false, wrap("find the ad by its Meta id", err)
	}
	if len(ids) == 0 {
		return shared.ID{}, false, nil
	}
	id, err := shared.ParseID(ids[0])
	if err != nil {
		return shared.ID{}, false, fmt.Errorf("stored ad id: %w", err)
	}
	return id, true, nil
}

// AdNames implements appleads.Refs.
func (*LeadRefs) AdNames(ctx context.Context, ids []shared.ID) (map[shared.ID]string, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	want := make([]string, 0, len(ids))
	for _, id := range ids {
		want = append(want, id.String())
	}
	var rows []struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if err := db.Table("ads").Select("id, name").Where("tenant_id = ? AND id IN ?", tenant.String(), want).Find(&rows).Error; err != nil {
		return nil, wrap("read the ads' names", err)
	}
	out := make(map[shared.ID]string, len(rows))
	for _, r := range rows {
		id, err := shared.ParseID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored ad id: %w", err)
		}
		out[id] = r.Name
	}
	return out, nil
}
