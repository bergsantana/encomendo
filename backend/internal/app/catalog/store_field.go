package catalog

import (
	"context"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// FieldForStore returns one item field of the store in the scope with its
// values in order: what the portal reads to show and check the store page's
// filter ("Qual a sua moto?"). It needs only a tenant in the scope, so the
// store page can call it, and a staff scope may too; it returns
// authz.ErrTenantRequired without a tenant and appshared.ErrInvalidScope for
// a scope that mixes a client account with a tenant.
//
// It reads the field and its values, nothing else: no usage counts and no
// item. A field that does not exist, or is another store's, is
// catalog.ErrAttributeNotFound (matching shared.ErrNotFound), the same
// answer for both. It is not cached: the portal caches the page that
// carries it.
func (s *Service) FieldForStore(ctx context.Context, id shared.AttributeID) (StoreAttribute, error) {
	scope := appshared.ScopeFrom(ctx)
	if err := scope.Validate(); err != nil {
		return StoreAttribute{}, err
	}
	if scope.TenantID.IsZero() {
		return StoreAttribute{}, authz.ErrTenantRequired
	}
	var placed PlacedAttribute
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		read, err := s.attributes.ByID(ctx, scope.TenantID, id)
		if err != nil {
			return fmt.Errorf("read field %s: %w", id, err)
		}
		placed = read
		return nil
	})
	if err != nil {
		return StoreAttribute{}, err
	}
	values := placed.Attribute.Values()
	out := StoreAttribute{
		ID: placed.Attribute.ID(), Name: placed.Attribute.Name(), Position: placed.Position,
		Values: make([]StoreAttributeValue, 0, len(values)),
	}
	for _, v := range values {
		out.Values = append(out.Values, StoreAttributeValue{ID: v.ID(), Label: v.Label()})
	}
	return out, nil
}
