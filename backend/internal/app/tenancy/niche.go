package tenancy

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
)

// SetNiche stores key as the store's niche, the template the store's words
// come from: what "Usar este modelo" sets (ADR 0033). It needs portal:write
// (owner and admin), the permission of the page builder that calls it
// through adapter/inproc, and joins the caller's transaction, so the
// template, the catalog it seeds and the page settings change together. It
// is not on UseCases: no route of its own sets the niche. It returns
// portal.ErrInvalidTemplate for a malformed key and an error matching
// shared.ErrInvalid for one that names no template.
func (s *Service) SetNiche(ctx context.Context, key portal.TemplateKey) error {
	by, err := authz.Require(ctx, identity.PermPortalWrite)
	if err != nil {
		return err
	}
	if _, err := portal.ParseTemplateKey(string(key)); err != nil {
		return err
	}
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.tenants.SetNiche(ctx, by.TenantID(), string(key)); err != nil {
			return mustExist(fmt.Sprintf("set the niche to %s", key), err)
		}
		return nil
	})
}
