package postgres

import (
	"context"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ShippingFreights implements appshipping.OrderFreights on orders: the
// order's frete and the "Remuneração por postagem" of its Melhor Envio
// choice (0031, ADR 0040), for the owner's view of the order's shipments. It
// reads in a staff or system scope only, under the orders' RLS, so another
// store's order is not found.
type ShippingFreights struct{}

var _ appshipping.OrderFreights = (*ShippingFreights)(nil)

// NewShippingFreights returns the orders' frete reader.
func NewShippingFreights() *ShippingFreights { return &ShippingFreights{} }

type orderFreightRow struct {
	FreightCents int64  `gorm:"column:freight_cents"`
	FeeCents     int64  `gorm:"column:fee_cents"`
	Currency     string `gorm:"column:currency"`
}

// Freight implements appshipping.OrderFreights. An order without a choice,
// or one from before 0031, has a zero fee.
func (*ShippingFreights) Freight(ctx context.Context, order shared.OrderID) (appshipping.OrderFreight, bool, error) {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return appshipping.OrderFreight{}, false, err
	}
	var rows []orderFreightRow
	err = db.Raw(`SELECT freight_cents, coalesce(shipping_fee_cents, 0) AS fee_cents, currency
		FROM orders WHERE tenant_id = ? AND id = ?`, tenant.String(), order.String()).Scan(&rows).Error
	if err != nil {
		return appshipping.OrderFreight{}, false, wrap("read the frete of the order", err)
	}
	if len(rows) == 0 {
		return appshipping.OrderFreight{}, false, nil
	}
	r := rows[0]
	freight, err := shared.NewMoney(r.FreightCents, r.Currency)
	if err != nil {
		return appshipping.OrderFreight{}, false, err
	}
	fee, err := shared.NewMoney(r.FeeCents, r.Currency)
	if err != nil {
		return appshipping.OrderFreight{}, false, err
	}
	return appshipping.OrderFreight{Freight: freight, PostingFee: fee}, true, nil
}
