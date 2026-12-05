package billingports

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// withState returns inv as stored in state, at version: paid at 10:00 on
// its start, or void as re-issued.
func withState(t *testing.T, inv *billing.Invoice, state billing.InvoiceState, version int) *billing.Invoice {
	t.Helper()
	r := billing.InvoiceRecord{
		Tenant: inv.TenantID(), ID: inv.ID(), Subscription: inv.Subscription(), Kind: inv.Kind(), Plan: inv.Plan(),
		PeriodStart: inv.PeriodStart(), PeriodEnd: inv.PeriodEnd(), Amount: inv.Amount(), Due: inv.Due(), State: state,
		IssuedAt: inv.IssuedAt(), Version: version,
	}
	switch state {
	case billing.InvoiceStatePaid:
		r.PaidAt = billing.StartOf(inv.PeriodStart()).Add(10 * time.Hour).UTC()
	case billing.InvoiceStateVoid:
		r.VoidReason = billing.VoidReissued
	}
	out, err := billing.RestoreInvoice(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func insert(t *testing.T, h Harness, s Store, invs ...*billing.Invoice) {
	t.Helper()
	must(t, h, s.System(), func(ctx context.Context) error {
		for _, inv := range invs {
			if err := h.Repo.InsertInvoice(ctx, inv); err != nil {
				return err
			}
		}
		return nil
	})
}

func ids(invs []*billing.Invoice) []shared.ID {
	out := make([]shared.ID, len(invs))
	for i, inv := range invs {
		out[i] = inv.ID()
	}
	return out
}

var invoiceCases = []contractCase{
	{"the system issues and voids, staff only a proration", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		sub := active(t, h, s, basicoMensal)
		renewal := invoice(t, h, sub, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", 5000)
		insert(t, h, s, renewal)
		err := in(h, s.System(), func(ctx context.Context) error {
			return h.Repo.InsertInvoice(ctx, invoice(t, h, sub, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", 5000))
		})
		wantIs(t, "a second invoice of the period", err, shared.ErrConflict)
		refused(t, h, s.Staff(), "staff issue a renewal", func(ctx context.Context) error {
			return h.Repo.InsertInvoice(ctx, invoice(t, h, sub, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", 5000))
		})
		proration := invoice(t, h, sub, billing.InvoiceProration, profissionalMensal, "2027-03-10", "2027-04-01", 4258)
		must(t, h, s.Staff(), func(ctx context.Context) error { return h.Repo.InsertInvoice(ctx, proration) })

		void := withState(t, renewal, billing.InvoiceStateVoid, 1)
		refused(t, h, s.Staff(), "staff void an invoice", func(ctx context.Context) error { return h.Repo.SaveInvoice(ctx, void) })
		must(t, h, s.System(), func(ctx context.Context) error { return h.Repo.SaveInvoice(ctx, void) })
		err = in(h, s.System(), func(ctx context.Context) error { return h.Repo.SaveInvoice(ctx, void) })
		wantIs(t, "a stale save", err, shared.ErrVersionConflict)
		insert(t, h, s, invoice(t, h, sub, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", 5000))
		must(t, h, s.Staff(), func(ctx context.Context) error {
			got, err := h.Repo.Invoice(ctx, s.Tenant, renewal.ID())
			if err == nil && (got.State() != billing.InvoiceStateVoid || got.VoidReason() != billing.VoidReissued || got.Version() != 2) {
				t.Errorf("voided invoice = %+v", got)
			}
			if err == nil {
				_, err = h.Repo.Invoice(ctx, s.Tenant, h.NewID())
				wantIs(t, "an unknown invoice", err, appbilling.ErrInvoiceNotFound)
			}
			return nil
		})
	}},
	{"the ledger is the open invoices and the paid ones of the period", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		sub := active(t, h, s, basicoMensal)
		old := withState(t, invoice(t, h, sub, billing.InvoiceFirst, basicoMensal, "2027-02-01", "2027-03-01", 5000), billing.InvoiceStatePaid, 1)
		current := withState(t, invoice(t, h, sub, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", 5000), billing.InvoiceStatePaid, 1)
		next := invoice(t, h, sub, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", 5000)
		void := withState(t, invoice(t, h, sub, billing.InvoiceProration, profissionalMensal, "2027-03-10", "2027-04-01", 4258), billing.InvoiceStateVoid, 1)
		insert(t, h, s, old, current, next, void)
		must(t, h, s.System(), func(ctx context.Context) error {
			got, err := h.Repo.Ledger(ctx, sub)
			if want := []shared.ID{current.ID(), next.ID()}; err == nil && !slices.Equal(ids(got), want) {
				t.Errorf("ledger = %v, want %v (oldest issued first)", ids(got), want)
			}
			return err
		})
	}},
	{"invoices page newest first", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		sub := active(t, h, s, basicoMensal)
		var all []*billing.Invoice
		for _, p := range [][2]string{{"2027-01-01", "2027-02-01"}, {"2027-02-01", "2027-03-01"}, {"2027-03-01", "2027-04-01"}} {
			all = append(all, withState(t, invoice(t, h, sub, billing.InvoiceRenewal, basicoMensal, p[0], p[1], 5000), billing.InvoiceStatePaid, 1))
		}
		insert(t, h, s, all...)
		must(t, h, s.Staff(), func(ctx context.Context) error {
			first, next, err := h.Repo.Invoices(ctx, s.Tenant, "", 2)
			if err != nil {
				return err
			}
			if want := []shared.ID{all[2].ID(), all[1].ID()}; !slices.Equal(ids(first), want) || next == "" {
				t.Errorf("first page = %v (next %q), want %v", ids(first), next, want)
			}
			second, last, err := h.Repo.Invoices(ctx, s.Tenant, next, 2)
			if err != nil {
				return err
			}
			if !slices.Equal(ids(second), []shared.ID{all[0].ID()}) || last != "" {
				t.Errorf("second page = %v (next %q)", ids(second), last)
			}
			return nil
		})
		err := in(h, s.Staff(), func(ctx context.Context) error {
			_, _, err := h.Repo.Invoices(ctx, s.Tenant, "not-a-cursor", 2)
			return err
		})
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != "cursor" {
			t.Errorf("a bad cursor: err = %v, want a ValidationError on cursor", err)
		}
	}},
}
