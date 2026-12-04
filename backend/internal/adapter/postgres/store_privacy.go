package postgres

import (
	"context"
	"errors"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
)

// errPrivacyScope is a read of the privacy notice's data outside a store
// page scope: store_privacy refuses it too.
var errPrivacyScope = errors.New("postgres: store_privacy runs in a store page scope")

// StorePrivacy implements appleads.PrivacySource over store_privacy (0036),
// owned by encomendo_store_fn: the store page's own store, and a CNPJ only
// (never a CPF).
type StorePrivacy struct{}

var _ appleads.PrivacySource = (*StorePrivacy)(nil)

// NewStorePrivacy returns the read.
func NewStorePrivacy() *StorePrivacy { return &StorePrivacy{} }

// Privacy implements appleads.PrivacySource. A store with no row (gone
// since its Host resolved) is shared.ErrNotFound.
func (*StorePrivacy) Privacy(ctx context.Context) (appleads.PrivacyFacts, error) {
	if s := appshared.ScopeFrom(ctx); !s.Store || s.TenantID.IsZero() {
		return appleads.PrivacyFacts{}, errPrivacyScope
	}
	db, err := conn(ctx)
	if err != nil {
		return appleads.PrivacyFacts{}, err
	}
	var rows []struct {
		StoreName string  `gorm:"column:store_name"`
		CNPJ      *string `gorm:"column:cnpj"`
		WhatsApp  *string `gorm:"column:whatsapp"`
		Email     *string `gorm:"column:email"`
	}
	if err := db.Raw(`SELECT store_name, cnpj, whatsapp, email FROM store_privacy()`).Scan(&rows).Error; err != nil {
		return appleads.PrivacyFacts{}, wrap("read the privacy notice's data", err)
	}
	if len(rows) == 0 {
		return appleads.PrivacyFacts{}, notFound("read the privacy notice's data")
	}
	r := rows[0]
	return appleads.PrivacyFacts{StoreName: r.StoreName, CNPJ: textOf(r.CNPJ), WhatsApp: textOf(r.WhatsApp), Email: textOf(r.Email)}, nil
}
