package billingports

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func rates(t *testing.T) charge.Rates {
	t.Helper()
	r, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// newPayment prices a payment being created for inv, made at at.
func newPayment(t *testing.T, h Harness, inv *billing.Invoice, source billing.PaymentSource, n int, at time.Time) *billing.Payment {
	t.Helper()
	p, err := billing.NewPayment(billing.PaymentSpec{ID: h.NewID(), Invoice: inv, Source: source, Installments: n, Rates: rates(t), Now: at})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// openYearly stores an active yearly subscription and its open first
// invoice.
func openYearly(t *testing.T, h Harness, s Store) *billing.Invoice {
	t.Helper()
	sub := active(t, h, s, basicoMensal)
	inv := invoice(t, h, sub, billing.InvoiceProration, profissionalAnual, "2027-03-10", "2027-04-01", 80000)
	insert(t, h, s, inv)
	return inv
}

func paymentIDs(ps []*billing.Payment) []shared.ID {
	out := make([]shared.ID, len(ps))
	for i, p := range ps {
		out[i] = p.ID()
	}
	return out
}

var paymentCases = []contractCase{
	{"staff make a payment being created, the system records Asaas's answer", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		inv := openYearly(t, h, s)
		p := newPayment(t, h, inv, billing.PaymentInstallments, 12, at(t, "2027-03-10"))
		must(t, h, s.Staff(), func(ctx context.Context) error { return h.Repo.InsertPayment(ctx, p) })
		if err := p.MarkCreated(billing.AsaasRef{PaymentID: "pay_" + p.ID().String(), InstallmentID: "ins_" + p.ID().String(), InvoiceURL: "https://asaas.test/i/1"}); err != nil {
			t.Fatal(err)
		}
		refused(t, h, s.Staff(), "staff record Asaas's answer", func(ctx context.Context) error { return h.Repo.SavePayment(ctx, p) })
		must(t, h, s.System(), func(ctx context.Context) error { return h.Repo.SavePayment(ctx, p) })
		err := in(h, s.System(), func(ctx context.Context) error { return h.Repo.SavePayment(ctx, p) })
		wantIs(t, "a stale save", err, shared.ErrVersionConflict)
		must(t, h, s.Staff(), func(ctx context.Context) error {
			for _, id := range []string{"pay_" + p.ID().String(), "ins_" + p.ID().String()} {
				got, err := h.Repo.PaymentByAsaas(ctx, s.Tenant, id)
				if err != nil {
					return err
				}
				if got.ID() != p.ID() || got.State() != billing.PaymentPending || got.Surcharge().Cents() != 834 || got.Version() != 2 ||
					got.Asaas().InvoiceURL != "https://asaas.test/i/1" || got.Installments() != 12 {
					t.Errorf("by %s = %+v", id, got)
				}
			}
			_, err := h.Repo.PaymentByAsaas(ctx, s.Tenant, "pay_unknown")
			wantIs(t, "an unknown Asaas id", err, appbilling.ErrPaymentNotFound)
			_, err = h.Repo.Payment(ctx, s.Tenant, h.NewID())
			wantIs(t, "an unknown payment", err, appbilling.ErrPaymentNotFound)
			return nil
		})
	}},
	{"staff insert nothing but a payment being created", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		inv := openYearly(t, h, s)
		pending := newPayment(t, h, inv, billing.PaymentOneOff, 1, at(t, "2027-03-10"))
		if err := pending.MarkCreated(billing.AsaasRef{PaymentID: "pay_x" + pending.ID().String(), InvoiceURL: "https://asaas.test/i/x"}); err != nil {
			t.Fatal(err)
		}
		refused(t, h, s.Staff(), "staff insert a pending payment", func(ctx context.Context) error { return h.Repo.InsertPayment(ctx, pending) })
		must(t, h, s.System(), func(ctx context.Context) error { return h.Repo.InsertPayment(ctx, pending) })
		twin := newPayment(t, h, inv, billing.PaymentOneOff, 1, at(t, "2027-03-10"))
		if err := twin.MarkCreated(pending.Asaas()); err != nil {
			t.Fatal(err)
		}
		err := in(h, s.System(), func(ctx context.Context) error { return h.Repo.InsertPayment(ctx, twin) })
		wantIs(t, "another row with Asaas's id", err, shared.ErrConflict)
	}},
	{"the unsettled payments, oldest first", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		inv := openYearly(t, h, s)
		first := newPayment(t, h, inv, billing.PaymentOneOff, 1, at(t, "2027-03-10"))
		second := newPayment(t, h, inv, billing.PaymentInstallments, 3, at(t, "2027-03-10").Add(time.Minute))
		late := newPayment(t, h, inv, billing.PaymentOneOff, 1, at(t, "2027-03-11"))
		done := newPayment(t, h, inv, billing.PaymentOneOff, 1, at(t, "2027-03-09"))
		if err := done.Cancel(); err != nil {
			t.Fatal(err)
		}
		must(t, h, s.System(), func(ctx context.Context) error {
			for _, p := range []*billing.Payment{late, second, first, done} {
				if err := h.Repo.InsertPayment(ctx, p); err != nil {
					return err
				}
			}
			return nil
		})
		must(t, h, s.System(), func(ctx context.Context) error {
			got, err := h.Repo.Unsettled(ctx, s.Tenant, at(t, "2027-03-11"), 0)
			if want := []shared.ID{first.ID(), second.ID()}; err == nil && !slices.Equal(paymentIDs(got), want) {
				t.Errorf("unsettled = %v, want %v", paymentIDs(got), want)
			}
			if err != nil {
				return err
			}
			got, err = h.Repo.Unsettled(ctx, s.Tenant, at(t, "2027-03-12"), 1)
			if err == nil && !slices.Equal(paymentIDs(got), []shared.ID{first.ID()}) {
				t.Errorf("unsettled, limit 1 = %v", paymentIDs(got))
			}
			all, err := h.Repo.InvoicePayments(ctx, s.Tenant, inv.ID())
			if want := []shared.ID{done.ID(), first.ID(), second.ID(), late.ID()}; err == nil && !slices.Equal(paymentIDs(all), want) {
				t.Errorf("invoice payments = %v, want %v", paymentIDs(all), want)
			}
			return err
		})
	}},
}

var inboxCases = []contractCase{
	{"the inbox is the system's", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		if !h.Deliver(t, s, "evt_1", `{"id":"evt_1"}`) || h.Deliver(t, s, "evt_1", `{"id":"evt_1"}`) {
			t.Fatal("deliver: want the first stored and the repeat refused")
		}
		h.Deliver(t, s, "evt_2", `{"id":"evt_2"}`)
		refused(t, h, s.Staff(), "staff read the inbox", func(ctx context.Context) error {
			_, err := h.Inbox.Pending(ctx, s.Tenant, time.Now(), 0)
			return err
		})
		var events []appbilling.InboxEvent
		now := time.Now().Add(time.Minute)
		must(t, h, s.System(), func(ctx context.Context) error {
			var err error
			events, err = h.Inbox.Pending(ctx, s.Tenant, now, 0)
			return err
		})
		body := strings.ReplaceAll(string(events[0].Body), " ", "") // jsonb prints a space after the colon
		if len(events) != 2 || events[0].AsaasID != "evt_1" || body != `{"id":"evt_1"}` {
			t.Fatalf("pending = %+v", events)
		}
		must(t, h, s.System(), func(ctx context.Context) error {
			if err := h.Inbox.Failed(ctx, s.Tenant, events[0].ID, "a conflict", now.Add(time.Hour)); err != nil {
				return err
			}
			return h.Inbox.Processed(ctx, s.Tenant, events[1].ID, now)
		})
		must(t, h, s.System(), func(ctx context.Context) error {
			got, err := h.Inbox.Pending(ctx, s.Tenant, now, 0)
			if err == nil && len(got) != 0 {
				t.Errorf("pending before the retry = %+v", got)
			}
			got, err = h.Inbox.Pending(ctx, s.Tenant, now.Add(2*time.Hour), 0)
			if err == nil && (len(got) != 1 || got[0].Attempts != 1) {
				t.Errorf("pending at the retry = %+v", got)
			}
			return err
		})
		err := in(h, s.System(), func(ctx context.Context) error { return h.Inbox.Processed(ctx, s.Tenant, events[1].ID, now) })
		wantIs(t, "closing a closed event", err, shared.ErrNotFound)
		must(t, h, s.System(), func(ctx context.Context) error {
			if err := h.Inbox.Postpone(ctx, s.Tenant, events[0].ID, now); err != nil {
				return err
			}
			return h.Inbox.GaveUp(ctx, s.Tenant, events[0].ID, "gave up", now)
		})
		must(t, h, s.System(), func(ctx context.Context) error {
			got, err := h.Inbox.Pending(ctx, s.Tenant, now.Add(24*time.Hour), 0)
			if err == nil && len(got) != 0 {
				t.Errorf("pending after giving up = %+v", got)
			}
			return err
		})
	}},
}
