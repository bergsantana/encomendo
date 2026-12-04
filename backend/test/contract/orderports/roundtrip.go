package orderports

import (
	"context"
	"errors"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

var roundTripCases = []contractCase{
	{"a plain order reads back whole", roundTripPlain},
	{"kit snapshot, options, sourcing, backup, delivery address and freight survive", roundTripRich},
	{"a released order with payments, a void, an arrived item and a frozen deposit", roundTripReleased},
	{"a cancelled order keeps the status it left", roundTripCancelled},
	{"a handed over order", roundTripHandedOver},
	{"a store page order: no user, its contact, sourcing pending", roundTripStoreOrder},
	{"an order keeps its own CPF or CNPJ", roundTripDocument},
	{"an unknown order is not found", byIDUnknown},
	{"another store's order is not found", byIDOtherStore},
	{"ByIDs reads whole orders in the order asked, each once", byIDsRoundTrip},
	{"ByIDs leaves out an unknown id and another store's order", byIDsSkipsMissing},
	{"ByIDs of no id reads nothing", byIDsEmpty},
}

func roundTripPlain(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insert(t, s)
	sameRecord(t, h.record(t, s, o.ID()), o.Record())
}

func roundTripRich(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insert(t, s, rich())
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	if got.Terms.Address == nil || got.Lines[0].Kit == nil || len(got.Lines[0].Kit.Swaps) != 1 {
		t.Errorf("address or kit snapshot lost: %+v", got)
	}
}

func roundTripReleased(t *testing.T, h Harness) {
	s := h.newStore(t)
	deposit := int64(39000)
	o := h.insertAs(t, s, func(r *order.Record) {
		r.ReleaseDate, r.ReleasedBy, r.DepositConfirmedCents = date(t, "2026-12-01"), s.user, &deposit
		r.PromiseChangedByHand = true
		r.StatusKey = h.status(t, workflow.PhaseSourcing).Key
		check := order.CheckOK
		item := &r.Lines[0].Items[0]
		item.Status, item.Check, item.ArrivedOn = order.ItemReceived, &check, date(t, "2026-12-03")
		r.Payments = []order.PaymentRecord{
			{ID: shared.PaymentID(h.NewID()), Kind: order.PaymentDeposit, Amount: brl(t, 39000), Method: order.MethodPix, By: s.user, At: epoch.Add(time.Hour)},
			{
				ID: shared.PaymentID(h.NewID()), Kind: order.PaymentBalance, Amount: brl(t, 500), Method: order.MethodCash,
				At: epoch.Add(2 * time.Hour), VoidedBy: s.user, VoidedAt: epoch.Add(3 * time.Hour), VoidReason: "Lançado errado",
			},
		}
	}, rich())
	sameRecord(t, h.record(t, s, o.ID()), o.Record())
}

func roundTripCancelled(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insertAs(t, s, func(r *order.Record) {
		r.CancelledAt, r.CancelReason = epoch.Add(time.Hour), "Desistiu"
	})
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	if got.StatusKey != h.Workflow.First().Key {
		t.Errorf("status key = %q, want the one the order left, %q", got.StatusKey, h.Workflow.First().Key)
	}
}

func roundTripHandedOver(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insertAs(t, s, handOver(h, epoch.Add(time.Hour)))
	sameRecord(t, h.record(t, s, o.ID()), o.Record())
}

func roundTripStoreOrder(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insert(t, s, fromStore())
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	if !got.CreatedBy.IsZero() || got.Origin != order.OriginStore || got.Contact == nil {
		t.Errorf("created by %v, origin %q, contact %v; want none, store and the client's", got.CreatedBy, got.Origin, got.Contact)
	}
	for _, l := range got.Lines {
		for _, it := range l.Items {
			if !it.SourcingPending {
				t.Errorf("item %s: sourcing not pending before the team's first save", it.ID)
			}
		}
	}
}

func (h Harness) byIDErr(s store, id shared.OrderID) error {
	return h.try(s.scope(), func(ctx context.Context) error {
		_, err := h.Orders.ByID(ctx, s.id, id)
		return err
	})
}

func byIDUnknown(t *testing.T, h Harness) {
	s := h.newStore(t)
	err := h.byIDErr(s, shared.OrderID(h.NewID()))
	if !errors.Is(err, apporder.ErrNotFound) || !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("ByID err = %v, want apporder.ErrNotFound", err)
	}
}

func byIDOtherStore(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	o := h.insert(t, s)
	if err := h.byIDErr(other, o.ID()); !errors.Is(err, apporder.ErrNotFound) {
		t.Errorf("ByID in another store err = %v, want apporder.ErrNotFound", err)
	}
}

// handOver returns a change that makes the order handed over at at, on the
// workflow's last status.
func handOver(h Harness, at time.Time) func(*order.Record) {
	statuses := h.Workflow.Statuses()
	return func(r *order.Record) {
		r.StatusKey = statuses[len(statuses)-1].Key
		r.HandedOverAs, r.HandedOverAt = order.HandoverPickup, at
	}
}

// byIDsRoundTrip: what ByIDs returns is what ByID returns for each order,
// in the order of the ids asked (not the insert order), with a repeated id
// once.
func byIDsRoundTrip(t *testing.T, h Harness) {
	s := h.newStore(t)
	a, b, c := h.insert(t, s), h.insert(t, s, rich()), h.insert(t, s)
	ids := []shared.OrderID{c.ID(), a.ID(), b.ID(), c.ID()}
	got := h.records(t, s, ids)
	want := []order.Record{c.Record(), a.Record(), b.Record()}
	if len(got) != len(want) {
		t.Fatalf("ByIDs returned %d orders, want %d", len(got), len(want))
	}
	for i := range want {
		sameRecord(t, got[i], want[i])
		sameRecord(t, got[i], h.record(t, s, want[i].ID))
	}
}

func byIDsSkipsMissing(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	mine, theirs := h.insert(t, s), h.insert(t, other)
	got := h.records(t, s, []shared.OrderID{shared.OrderID(h.NewID()), theirs.ID(), mine.ID()})
	if len(got) != 1 || got[0].ID != mine.ID() {
		t.Errorf("ByIDs = %d orders, want only the store's own", len(got))
	}
}

func byIDsEmpty(t *testing.T, h Harness) {
	s := h.newStore(t)
	if got := h.records(t, s, nil); len(got) != 0 {
		t.Errorf("ByIDs(nil) = %d orders, want none", len(got))
	}
}

// The order's own document reads back as stored (ADR 0042), and an order
// without one reads back without one.
func roundTripDocument(t *testing.T, h Harness) {
	s := h.newStore(t)
	doc := contractDocument(t, "cnpj", "12.ABC.345/01DE-35")
	o := h.insert(t, s, withDocument(doc, false))
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	if !got.Document.Equal(doc) || got.DocumentDiffers {
		t.Errorf("document = %s, differs %v", got.Document.Masked(), got.DocumentDiffers)
	}
	if bare := h.record(t, s, h.insert(t, s).ID()); !bare.Document.IsZero() {
		t.Errorf("an order without one reads back with %s", bare.Document.Masked())
	}
}
