//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// insertWithFee stores a staff order whose frete is a Melhor Envio SEDEX of
// R$ 28,90 with a posting fee of R$ 4,89 inside it (ADR 0040).
func (e *orderEnv) insertWithFee(t *testing.T) *order.Order {
	t.Helper()
	var o *order.Order
	e.must(e.staff(), func(ctx context.Context) error {
		n, err := e.repo.NextNumber(ctx, e.tenant)
		if err != nil {
			return err
		}
		spec := testkit.NewOrder().WithItem(testkit.ItemOpts{LeadDays: 5}).WithFreight(0).Spec(t)
		c := meChoice(t, 2890, spec.Terms.Address.CEP, order.LinesKey(spec.Lines))
		c.Option.Fee = testkit.BRL(t, 489)
		spec.Terms.Shipping, spec.Terms.Freight = &c, c.Option.Price
		spec.Tenant, spec.Customer, spec.Workflow, spec.Number = e.tenant, e.customer, e.wf, n
		spec.Tracking, spec.By = shared.SecretHash(pgtest.RandomHash()), e.principal()
		if o, err = order.New(spec); err != nil {
			return err
		}
		return e.repo.Insert(ctx, o)
	})
	return o
}

// TestOrders_PostingFeeRoundTrips: the fee inside the order's Melhor Envio
// frete is kept in shipping_fee_cents and read back whole, and the owner's
// view of the shipments reads it with the frete through ShippingFreights.
func TestOrders_PostingFeeRoundTrips(t *testing.T) {
	t.Parallel()
	e := newOrderEnv(t)
	o := e.insertWithFee(t)
	got := e.byID(o.ID()).Terms
	if got.Shipping == nil || !reflect.DeepEqual(got.Shipping, o.Terms().Shipping) || got.Shipping.Option.Fee.Cents() != 489 {
		t.Fatalf("stored choice = %+v, want %+v", got.Shipping, o.Terms().Shipping)
	}
	if n := e.count(`SELECT count(*) FROM orders WHERE id = $1 AND shipping_fee_cents = 489`, o.ID().String()); n != 1 {
		t.Errorf("rows with the fee = %d, want 1", n)
	}

	freights := postgres.NewShippingFreights()
	e.must(e.staff(), func(ctx context.Context) error {
		f, ok, err := freights.Freight(ctx, o.ID())
		if err != nil || !ok || f.Freight.Cents() != 2890 || f.PostingFee.Cents() != 489 || f.PostingFee.Currency() != "BRL" {
			t.Errorf("Freight = %+v, %v, %v; want R$ 28,90 with R$ 4,89", f, ok, err)
		}
		plain := e.insert()
		f, ok, err = freights.Freight(ctx, plain.ID())
		if err != nil || !ok || !f.PostingFee.IsZero() {
			t.Errorf("an order with no choice = %+v, %v, %v; want a zero fee", f, ok, err)
		}
		return nil
	})

	// Another store's staff do not find it, and the store page cannot ask.
	other := newOrderEnv(t)
	other.must(other.staff(), func(ctx context.Context) error {
		if _, ok, err := freights.Freight(ctx, o.ID()); err != nil || ok {
			t.Errorf("another store reads the frete: %v, %v", ok, err)
		}
		return nil
	})
	err := e.tx.WithinTx(appshared.WithScope(context.Background(), e.storePage()), func(ctx context.Context) error {
		_, _, err := freights.Freight(ctx, o.ID())
		return err
	})
	if err == nil {
		t.Error("the store page read an order's frete")
	}
}

// TestOrders_PostingFeeChecks: the fee is part of the price, only a Melhor
// Envio choice has one, and an order without a choice has none (0031).
func TestOrders_PostingFeeChecks(t *testing.T) {
	t.Parallel()
	e := newOrderEnv(t)
	o := e.insertWithFee(t)
	plain := e.insert()
	for name, c := range map[string]struct {
		sql, id, constraint string
	}{
		"a fee above the price":    {`UPDATE orders SET shipping_fee_cents = shipping_price_cents + 1 WHERE id = $1`, o.ID().String(), "orders_shipping_fee_price"},
		"a negative fee":           {`UPDATE orders SET shipping_fee_cents = -1 WHERE id = $1`, o.ID().String(), "shipping_fee_cents_check"},
		"a fee on a table choice":  {`UPDATE orders SET shipping_source = 'table' WHERE id = $1`, o.ID().String(), "orders_shipping_fee_source"},
		"a fee without any choice": {`UPDATE orders SET shipping_fee_cents = 0 WHERE id = $1`, plain.ID().String(), "orders_shipping_fee_choice"},
	} {
		_, err := e.seed.DB().ExecContext(t.Context(), c.sql, c.id)
		if err == nil || !strings.Contains(err.Error(), c.constraint) {
			t.Errorf("%s: %v, want a violation of %s", name, err, c.constraint)
		}
	}
	// A choice from before 0031 has no fee at all, and a table choice zero.
	if _, err := e.seed.DB().ExecContext(t.Context(), `UPDATE orders SET shipping_fee_cents = NULL WHERE id = $1`, o.ID().String()); err != nil {
		t.Fatal(err)
	}
	if fee := e.byID(o.ID()).Terms.Shipping.Option.Fee; fee.Cents() != 0 || fee.Currency() != "BRL" {
		t.Errorf("a null fee reads as %#v, want zero in BRL", fee)
	}
	if _, err := e.seed.DB().ExecContext(t.Context(), `UPDATE orders SET shipping_source = 'table', shipping_fee_cents = 0 WHERE id = $1`, o.ID().String()); err != nil {
		t.Errorf("a table choice with a zero fee: %v", err)
	}
}

// TestShippingSettings_PostingFeeChecks: the store's fee is 0 to 100% and
// R$ 0,00 to R$ 100,00, whoever writes it (0031).
func TestShippingSettings_PostingFeeChecks(t *testing.T) {
	t.Parallel()
	e := newOrderEnv(t)
	repo := postgres.NewShippingSettings()
	e.must(e.staff(), func(ctx context.Context) error {
		st, err := repo.Get(ctx)
		if err != nil {
			return err
		}
		fee, err := shipping.NewPostingFee(shipping.PostingFeeInput{BasisPoints: 10_000, FixedCents: 10_000})
		if err != nil {
			return err
		}
		st.SetPostingFee(fee)
		return repo.Save(ctx, st)
	})
	if n := e.count(`SELECT count(*) FROM shipping_settings WHERE tenant_id = $1 AND posting_fee_basis_points = 10000
		AND posting_fee_fixed_cents = 10000`, e.tenant.String()); n != 1 {
		t.Errorf("rows with the largest fee = %d, want 1", n)
	}
	for name, sql := range map[string]string{
		"a percent above 100%":     `UPDATE shipping_settings SET posting_fee_basis_points = 10001 WHERE tenant_id = $1`,
		"a negative percent":       `UPDATE shipping_settings SET posting_fee_basis_points = -1 WHERE tenant_id = $1`,
		"a fixed above R$ 100,00":  `UPDATE shipping_settings SET posting_fee_fixed_cents = 10001 WHERE tenant_id = $1`,
		"a negative fixed amount":  `UPDATE shipping_settings SET posting_fee_fixed_cents = -1 WHERE tenant_id = $1`,
		"no percent at all (null)": `UPDATE shipping_settings SET posting_fee_basis_points = NULL WHERE tenant_id = $1`,
	} {
		if _, err := e.seed.DB().ExecContext(t.Context(), sql, e.tenant.String()); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
}

// TestShippingSettings_NarrowSavesAuditOnlyTheirPart: an Admin's fee save
// writes the two fee columns and the version only, so Atividade shows the
// fee changed once, by the Admin, and no Tabela de frete row removed or
// added; the Dono's sender save writes no rule either (ADR 0040, M1).
func TestShippingSettings_NarrowSavesAuditOnlyTheirPart(t *testing.T) {
	t.Parallel()
	e := newOrderEnv(t)
	repo := postgres.NewShippingSettings()
	e.must(e.staff(), func(ctx context.Context) error {
		st, err := repo.Get(ctx)
		if err != nil {
			return err
		}
		if err := st.ReplaceRules([]shipping.RuleInput{
			{Label: "Entrega local", Region: shipping.RegionAll, PriceCents: 1500, Days: 2},
			{Label: "Sudeste", Region: shipping.RegionStates, States: []string{"SP"}, PriceCents: 3000, Days: 4},
		}, func() shared.ShippingRuleID { return shared.ShippingRuleID(orderedID()) }); err != nil {
			return err
		}
		return repo.Save(ctx, st)
	})
	audited := func(table, actor string) int {
		return e.count(`SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND table_name = $2
			AND ($3 = '' OR actor_user_id::text = $3)`, e.tenant.String(), table, actor)
	}
	rulesBefore := audited("shipping_rules", "")

	admin := e.seed.User()
	adminScope := appshared.Scope{TenantID: e.tenant, UserID: admin}
	e.must(adminScope, func(ctx context.Context) error {
		st, err := repo.Get(ctx)
		if err != nil {
			return err
		}
		fee, err := shipping.NewPostingFee(shipping.PostingFeeInput{BasisPoints: 1000, FixedCents: 200})
		if err != nil {
			return err
		}
		st.SetPostingFee(fee)
		return repo.SavePostingFee(ctx, st)
	})
	if n := audited("shipping_rules", ""); n != rulesBefore {
		t.Errorf("shipping_rules audit rows went from %d to %d on a fee save", rulesBefore, n)
	}
	if n := audited("shipping_settings", admin.String()); n != 1 {
		t.Errorf("the Admin's settings audit rows = %d, want the one fee change", n)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND table_name = 'shipping_settings'
		AND actor_user_id = $2 AND old_row ->> 'posting_fee_basis_points' = '0'
		AND new_row ->> 'posting_fee_basis_points' = '1000' AND old_row ->> 'origin_name' IS NOT DISTINCT FROM new_row ->> 'origin_name'`,
		e.tenant.String(), admin.String()); n != 1 {
		t.Errorf("the Admin's entry is not the fee change alone: %d", n)
	}

	e.must(e.staff(), func(ctx context.Context) error {
		st, err := repo.Get(ctx)
		if err != nil {
			return err
		}
		st.SetDeclareValue(false)
		return repo.SaveOrigin(ctx, st)
	})
	if n := audited("shipping_rules", ""); n != rulesBefore {
		t.Errorf("shipping_rules audit rows went from %d to %d on a sender save", rulesBefore, n)
	}
}

// TestShippingSettings_FirstSavesAtOnceConflict: two first saves of a store
// that race (two roles, both at version 1) end in one save and one version
// conflict, never a primary key error (M1 review, L2).
func TestShippingSettings_FirstSavesAtOnceConflict(t *testing.T) {
	t.Parallel()
	e := newOrderEnv(t)
	repo := postgres.NewShippingSettings()
	fresh := func() *shipping.Settings { return shipping.NewSettings(e.tenant) }
	inserted, release := make(chan struct{}), make(chan struct{})
	first := make(chan error, 1)
	go func() {
		first <- e.tx.WithinTx(appshared.WithScope(context.Background(), e.staff()), func(ctx context.Context) error {
			if err := repo.SavePostingFee(ctx, fresh()); err != nil {
				close(inserted)
				return err
			}
			close(inserted)
			<-release
			return nil
		})
	}()
	<-inserted
	second := make(chan error, 1)
	go func() {
		second <- e.tx.WithinTx(appshared.WithScope(context.Background(), e.staff()), func(ctx context.Context) error {
			return repo.SaveOrigin(ctx, fresh())
		})
	}()
	close(release)
	if err := <-first; err != nil {
		t.Fatalf("the first save: %v", err)
	}
	if err := <-second; !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("the second first save = %v, want a version conflict", err)
	}
	if n := e.count(`SELECT count(*) FROM shipping_settings WHERE tenant_id = $1 AND version = 2`, e.tenant.String()); n != 1 {
		t.Errorf("settings rows at version 2 = %d, want 1", n)
	}
}
