package chargeports

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var chargeCases = []reposCase{
	{"a charge round-trips with its attempts, oldest first", chargeRoundTrip},
	{"an attempt keeps its fee rate and anticipation estimate, created or saved", chargeFeeRateAndAnticipation},
	{"charges of an order come newest first, and open ones alone on request", chargeLists},
	{"a charge is found by its provider payment or installment", chargeByProvider},
	{"Save writes the states, adds an attempt and checks the version", chargeSave},
	{"a provider payment id is used once per store", chargeProviderUnique},
	{"Attention lists the charges Hoje shows and Stale the pending attempts", chargeAttentionStale},
	{"Expiring lists the open charges past their expiry, oldest expiry first", chargeExpiring},
	{"Holding lists the charges whose money the provider accepted since a time, newest first", chargeHolding},
	{"notes are appended, listed by order oldest first and kept per store", chargeNotes},
	{"a refund the system asks names its attempt (ADR 0046)", chargeSystemRefundNote},
	{"another store, the store page and a missing transaction are refused", chargeScopes},
	{"the system scope reads and saves the charges of its store", chargeSystem},
}

func chargeRoundTrip(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord := h.NewOrder(t, s.Tenant)
	c := h.newCharge(t, s, ord, 40000, when)
	h.addPix(t, c, "pay_a", when)
	h.addCard(t, c, "pay_b", "ins_b", 3, when.Add(time.Minute))
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Charges.ByID(ctx, s.Tenant, c.ID())
		if err != nil {
			return err
		}
		want, have := c.Record(), got.Record()
		if len(have.Attempts) != 2 || have.State != want.State || have.Amount != want.Amount || have.ExpiresAt.Unix() != want.ExpiresAt.Unix() ||
			have.CreatedBy != want.CreatedBy || have.Order != ord || have.Version != 1 {
			t.Errorf("charge = %+v, want %+v", have, want)
		}
		for i, a := range have.Attempts {
			w := want.Attempts[i]
			if a.ID != w.ID || a.Method != w.Method || a.Installments != w.Installments || a.Price != w.Price || a.State != w.State ||
				a.Provider.Payment != w.Provider.Payment || a.Provider.Installment != w.Provider.Installment || a.Provider.InvoiceURL != w.Provider.InvoiceURL ||
				a.Provider.PixExpiry.Unix() != w.Provider.PixExpiry.Unix() {
				t.Errorf("attempt %d = %+v, want %+v", i, a, w)
			}
		}
		return nil
	})
	err := h.in(t, s.Staff(), func(ctx context.Context) error {
		_, err := h.Charges.ByID(ctx, s.Tenant, shared.ChargeID(h.NewID()))
		return err
	})
	if !errors.Is(err, appcharge.ErrChargeNotFound) {
		t.Errorf("unknown charge: %v", err)
	}
}

func chargeFeeRateAndAnticipation(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord := h.NewOrder(t, s.Tenant)
	c := h.newCharge(t, s, ord, 40000, when)
	add := func(m charge.Method, n int, payment string, at time.Time) charge.Attempt {
		refs := charge.ProviderRefs{Payment: payment, PixExpiry: at.Add(time.Hour)}
		if m == charge.MethodCard {
			refs = charge.ProviderRefs{Payment: payment, Installment: "ins_" + payment, InvoiceURL: "https://asaas.test/i/" + payment}
		}
		a, err := c.AddAttempt(charge.AttemptSpec{
			ID: shared.ChargeAttemptID(h.NewID()), Method: m, Installments: n, FeeRate: 250, Terms: anticipatedTerms(t),
			Provider: refs, Now: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	pix := add(charge.MethodPix, 1, "pay_rate_pix", when)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	card := add(charge.MethodCard, 3, "pay_rate_card", when.Add(time.Minute))
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Save(ctx, c) })
	if pix.Price().AnticipationSource != "" || card.Price().AnticipationSource != charge.AnticipationFromTable || card.Price().Anticipation.IsZero() {
		t.Fatalf("prices: Pix %+v, card %+v", pix.Price(), card.Price())
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Charges.ByID(ctx, s.Tenant, c.ID())
		if err != nil {
			return err
		}
		atts := got.Attempts()
		if len(atts) != 2 {
			t.Fatalf("attempts = %d, want 2", len(atts))
		}
		for i, want := range []charge.Attempt{pix, card} {
			if p := atts[i].Price(); p != want.Price() || p.FeeRate != 250 {
				t.Errorf("attempt %d price = %+v, want %+v", i, p, want.Price())
			}
		}
		return nil
	})
}

func chargeLists(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord, other := h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant)
	first := h.newCharge(t, s, ord, 10000, when)
	second := h.newCharge(t, s, ord, 20000, when.Add(time.Hour))
	third := h.newCharge(t, s, other, 30000, when.Add(2*time.Hour))
	for _, c := range []*charge.Charge{first, second, third} {
		c := c
		h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	}
	if err := second.Cancel(); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Save(ctx, second) })
	h.must(t, s.Staff(), func(ctx context.Context) error {
		all, err := h.Charges.ByOrder(ctx, s.Tenant, ord)
		if err != nil {
			return err
		}
		if len(all) != 2 || all[0].ID() != second.ID() || all[1].ID() != first.ID() {
			t.Errorf("ByOrder = %d charges, want the second then the first", len(all))
		}
		open, err := h.Charges.OpenByOrder(ctx, s.Tenant, ord)
		if err != nil {
			return err
		}
		if len(open) != 1 || open[0].ID() != first.ID() {
			t.Errorf("OpenByOrder = %d charges, want the first", len(open))
		}
		return nil
	})
}

func chargeByProvider(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	c := h.newCharge(t, s, h.NewOrder(t, s.Tenant), 40000, when)
	h.addCard(t, c, "pay_card", "ins_card", 3, when)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	h.must(t, s.Staff(), func(ctx context.Context) error {
		byPay, err := h.Charges.ByProviderPayment(ctx, s.Tenant, "pay_card")
		if err != nil || byPay.ID() != c.ID() {
			t.Errorf("ByProviderPayment = %v, %v", byPay, err)
		}
		byIns, err := h.Charges.ByProviderInstallment(ctx, s.Tenant, "ins_card")
		if err != nil || byIns.ID() != c.ID() {
			t.Errorf("ByProviderInstallment = %v, %v", byIns, err)
		}
		if _, err := h.Charges.ByProviderPayment(ctx, s.Tenant, "pay_nope"); !errors.Is(err, appcharge.ErrChargeNotFound) {
			t.Errorf("unknown payment: %v", err)
		}
		if _, err := h.Charges.ByProviderInstallment(ctx, s.Tenant, "ins_nope"); !errors.Is(err, appcharge.ErrChargeNotFound) {
			t.Errorf("unknown installment: %v", err)
		}
		return nil
	})
	other := h.NewStore(t)
	err := h.in(t, other.Staff(), func(ctx context.Context) error {
		_, err := h.Charges.ByProviderPayment(ctx, other.Tenant, "pay_card")
		return err
	})
	if !errors.Is(err, appcharge.ErrChargeNotFound) {
		t.Errorf("another store found the payment: %v", err)
	}
}

func chargeSave(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	c := h.newCharge(t, s, h.NewOrder(t, s.Tenant), 40000, when)
	first := h.addPix(t, c, "pay_1", when)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })

	var stale *charge.Charge
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Charges.ByID(ctx, s.Tenant, c.ID())
		stale = got
		return err
	})
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Charges.ByID(ctx, s.Tenant, c.ID())
		if err != nil {
			return err
		}
		h.addCard(t, got, "pay_2", "", 1, when.Add(time.Hour)) // an attempt the store does not have yet
		if err := got.MarkToRefund(first.ID()); err != nil {
			return err
		}
		return h.Charges.Save(ctx, got)
	})
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Charges.ByID(ctx, s.Tenant, c.ID())
		if err != nil {
			return err
		}
		atts := got.Attempts()
		if got.State() != charge.StateToRefund || got.Version() != 2 || len(atts) != 2 || atts[0].State() != charge.AttemptToRefund ||
			atts[1].State() != charge.AttemptCancelled || atts[1].Provider().Payment != "pay_2" {
			t.Errorf("saved charge = %+v", got.Record())
		}
		return nil
	})
	if err := h.in(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Save(ctx, stale) }); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale save: %v, want a version conflict", err)
	}
	gone := h.newCharge(t, s, h.NewOrder(t, s.Tenant), 40000, when)
	if err := h.in(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Save(ctx, gone) }); !errors.Is(err, appcharge.ErrChargeNotFound) {
		t.Errorf("a charge never created: %v", err)
	}
}

func chargeProviderUnique(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord := h.NewOrder(t, s.Tenant)
	a := h.newCharge(t, s, ord, 40000, when)
	h.addPix(t, a, "pay_same", when)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, a) })
	b := h.newCharge(t, s, ord, 40000, when)
	h.addPix(t, b, "pay_same", when)
	if err := h.in(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, b) }); !isConflict(err) {
		t.Errorf("a payment id used twice: %v, want a conflict", err)
	}
	// Another store may use the same provider id: they are opaque per account.
	o := h.NewStore(t)
	c := h.newCharge(t, o, h.NewOrder(t, o.Tenant), 40000, when)
	h.addPix(t, c, "pay_same", when)
	h.must(t, o.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
}

func chargeAttentionStale(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord := h.NewOrder(t, s.Tenant)
	refund := h.newCharge(t, s, ord, 10000, when)
	a := h.addPix(t, refund, "pay_r", when)
	if err := refund.MarkToRefund(a.ID()); err != nil {
		t.Fatal(err)
	}
	pending := h.newCharge(t, s, ord, 20000, when.Add(time.Hour))
	h.addPix(t, pending, "pay_p", when.Add(time.Hour))
	quiet := h.newCharge(t, s, ord, 30000, when.Add(2*time.Hour))
	for _, c := range []*charge.Charge{refund, pending, quiet} {
		c := c
		h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		att, err := h.Charges.Attention(ctx, s.Tenant)
		if err != nil {
			return err
		}
		if len(att) != 1 || att[0].ID() != refund.ID() {
			t.Errorf("Attention = %d charges", len(att))
		}
		stale, err := h.Charges.Stale(ctx, s.Tenant, when.Add(3*time.Hour), 10)
		if err != nil {
			return err
		}
		if len(stale) != 1 || stale[0].ID() != pending.ID() {
			t.Errorf("Stale = %d charges, want the one with a pending attempt", len(stale))
		}
		none, err := h.Charges.Stale(ctx, s.Tenant, when, 10)
		if err != nil || len(none) != 0 {
			t.Errorf("Stale before it was made = %d, %v", len(none), err)
		}
		return nil
	})
}

func chargeExpiring(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord := h.NewOrder(t, s.Tenant)
	// Staff charges expire 3 days after they are made.
	older := h.newCharge(t, s, ord, 10000, when)
	newer := h.newCharge(t, s, ord, 20000, when.Add(time.Hour))
	cancelled := h.newCharge(t, s, ord, 30000, when)
	if err := cancelled.Cancel(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*charge.Charge{newer, older, cancelled} {
		h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	}
	expiry, _ := older.ExpiresAt()
	h.must(t, s.System(), func(ctx context.Context) error {
		for _, c := range []struct {
			now   time.Time
			limit int
			want  []shared.ChargeID
		}{
			{expiry.Add(-time.Second), 0, nil},
			{expiry, 0, []shared.ChargeID{older.ID()}},
			{expiry.Add(2 * time.Hour), 0, []shared.ChargeID{older.ID(), newer.ID()}},
			{expiry.Add(2 * time.Hour), 1, []shared.ChargeID{older.ID()}},
		} {
			got, err := h.Charges.Expiring(ctx, s.Tenant, c.now, c.limit)
			if err != nil {
				return err
			}
			ids := make([]shared.ChargeID, len(got))
			for i, g := range got {
				ids[i] = g.ID()
			}
			if !slices.Equal(ids, c.want) {
				t.Errorf("Expiring at %v, limit %d = %v, want %v", c.now, c.limit, ids, c.want)
			}
		}
		return nil
	})
}

func chargeHolding(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord := h.NewOrder(t, s.Tenant)
	held := func(cents int64, at time.Time, payment string) *charge.Charge {
		c := h.newCharge(t, s, ord, cents, at)
		a := h.addPix(t, c, payment, at)
		if err := c.MarkToRefund(a.ID()); err != nil {
			t.Fatal(err)
		}
		return c
	}
	old := held(10000, when.Add(-90*24*time.Hour), "pay_old")
	recent := held(20000, when.Add(-time.Hour), "pay_recent")
	newer := held(30000, when, "pay_newer")
	pending := h.newCharge(t, s, ord, 40000, when)
	h.addPix(t, pending, "pay_pending", when)
	for _, c := range []*charge.Charge{old, recent, newer, pending} {
		h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	}
	h.must(t, s.System(), func(ctx context.Context) error {
		since := when.Add(-60 * 24 * time.Hour)
		for _, c := range []struct {
			limit int
			want  []shared.ChargeID
		}{
			{0, []shared.ChargeID{newer.ID(), recent.ID()}},
			{1, []shared.ChargeID{newer.ID()}},
		} {
			got, err := h.Charges.Holding(ctx, s.Tenant, since, c.limit)
			if err != nil {
				return err
			}
			ids := make([]shared.ChargeID, len(got))
			for i, g := range got {
				ids[i] = g.ID()
			}
			if !slices.Equal(ids, c.want) {
				t.Errorf("Holding since %v, limit %d = %v, want %v", since, c.limit, ids, c.want)
			}
		}
		return nil
	})
}

func chargeScopes(t *testing.T, h ReposHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	c := h.newCharge(t, a, h.NewOrder(t, a.Tenant), 40000, when)
	h.must(t, a.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	calls := map[string]func(ctx context.Context) error{
		"ByID":              func(ctx context.Context) error { _, err := h.Charges.ByID(ctx, a.Tenant, c.ID()); return err },
		"ByOrder":           func(ctx context.Context) error { _, err := h.Charges.ByOrder(ctx, a.Tenant, c.Order()); return err },
		"OpenByOrder":       func(ctx context.Context) error { _, err := h.Charges.OpenByOrder(ctx, a.Tenant, c.Order()); return err },
		"ByProviderPayment": func(ctx context.Context) error { _, err := h.Charges.ByProviderPayment(ctx, a.Tenant, "x"); return err },
		"ByProviderInstallment": func(ctx context.Context) error {
			_, err := h.Charges.ByProviderInstallment(ctx, a.Tenant, "x")
			return err
		},
		"Attention": func(ctx context.Context) error { _, err := h.Charges.Attention(ctx, a.Tenant); return err },
		"Stale":     func(ctx context.Context) error { _, err := h.Charges.Stale(ctx, a.Tenant, when, 1); return err },
		"Expiring":  func(ctx context.Context) error { _, err := h.Charges.Expiring(ctx, a.Tenant, when, 1); return err },
		"Holding":   func(ctx context.Context) error { _, err := h.Charges.Holding(ctx, a.Tenant, when, 1); return err },
		"Create": func(ctx context.Context) error {
			return h.Charges.Create(ctx, h.newCharge(t, a, c.Order(), 40000, when))
		},
		"Save":  func(ctx context.Context) error { return h.Charges.Save(ctx, c) },
		"Notes": func(ctx context.Context) error { _, err := h.Charges.Notes(ctx, a.Tenant, c.Order()); return err },
		"Note": func(ctx context.Context) error {
			return h.Charges.Note(ctx, appcharge.Note{ID: h.NewID(), Charge: c.ID(), Kind: appcharge.NoteCancelled, At: when})
		},
	}
	for name, call := range calls {
		if err := h.in(t, b.Staff(), call); err == nil {
			t.Errorf("%s: another store's staff was served", name)
		}
		if err := h.in(t, a.Page(), call); err == nil {
			t.Errorf("%s: the store page was served", name)
		}
		if err := call(context.Background()); !errors.Is(err, appshared.ErrNoTransaction) {
			t.Errorf("%s outside a transaction: %v", name, err)
		}
	}
}

func chargeNotes(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord, other := h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant)
	c := h.newCharge(t, s, ord, 40000, when)
	elsewhere := h.newCharge(t, s, other, 10000, when)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		if err := h.Charges.Create(ctx, c); err != nil {
			return err
		}
		return h.Charges.Create(ctx, elsewhere)
	})
	user := shared.UserID(h.NewID())
	refund := appcharge.Note{ID: h.NewID(), Charge: c.ID(), Kind: appcharge.NoteRefundRequested, By: user, Amount: brl(t, 10000), At: when.Add(time.Hour)}
	cancel := appcharge.Note{ID: h.NewID(), Charge: c.ID(), Kind: appcharge.NoteCancelled, At: when.Add(2 * time.Hour)}
	noted := appcharge.Note{ID: h.NewID(), Charge: elsewhere.ID(), Kind: appcharge.NoteCancelled, By: user, At: when}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		// Written out of order: read back by time.
		for _, n := range []appcharge.Note{cancel, refund, noted} {
			if err := h.Charges.Note(ctx, n); err != nil {
				return err
			}
		}
		return nil
	})
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Charges.Notes(ctx, s.Tenant, ord)
		if err != nil {
			return err
		}
		checkNotes(t, got, refund, cancel)
		return nil
	})
	unknown := appcharge.Note{ID: h.NewID(), Charge: shared.ChargeID(h.NewID()), Kind: appcharge.NoteCancelled, At: when}
	if err := h.in(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Note(ctx, unknown) }); err == nil {
		t.Error("a note of an unknown charge was kept")
	}
	b := h.NewStore(t)
	h.must(t, b.Staff(), func(ctx context.Context) error {
		got, err := h.Charges.Notes(ctx, b.Tenant, ord)
		if err != nil || len(got) != 0 {
			t.Errorf("another store read %d notes of the order (%v)", len(got), err)
		}
		return nil
	})
}

// checkNotes fails t unless got is the refund then the cancellation.
func checkNotes(t *testing.T, got []appcharge.Note, refund, cancel appcharge.Note) {
	t.Helper()
	if len(got) != 2 || got[0].ID != refund.ID || got[1].ID != cancel.ID {
		t.Fatalf("Notes = %+v, want the refund then the cancellation of this order's charge only", got)
	}
	if r := got[0]; r.Kind != refund.Kind || r.By != refund.By || r.Amount != refund.Amount || r.Charge != refund.Charge || !r.At.Equal(refund.At) {
		t.Errorf("refund note = %+v, want %+v", r, refund)
	}
	if n := got[1]; n.Kind != cancel.Kind || !n.By.IsZero() || !n.Amount.IsZero() {
		t.Errorf("cancellation note = %+v, want the system's, with no amount", n)
	}
}

func chargeSystem(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	c := h.newCharge(t, s, h.NewOrder(t, s.Tenant), 40000, when)
	h.addPix(t, c, "pay_sys", when)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	h.must(t, s.System(), func(ctx context.Context) error {
		got, err := h.Charges.ByProviderPayment(ctx, s.Tenant, "pay_sys")
		if err != nil {
			return err
		}
		if err := got.Cancel(); err != nil {
			return err
		}
		return h.Charges.Save(ctx, got)
	})
}

func chargeSystemRefundNote(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	ord := h.NewOrder(t, s.Tenant)
	c := h.newCharge(t, s, ord, 40000, when)
	h.addPix(t, c, "pay_late", when)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, c) })
	attempt := c.Attempts()[0].ID()
	n := appcharge.Note{ID: h.NewID(), Charge: c.ID(), Kind: appcharge.NoteRefundRequested, Amount: brl(t, 40000), At: when, Attempt: attempt}
	h.must(t, s.System(), func(ctx context.Context) error { return h.Charges.Note(ctx, n) })
	h.must(t, s.System(), func(ctx context.Context) error {
		got, err := h.Charges.Notes(ctx, s.Tenant, ord)
		if err != nil {
			return err
		}
		if len(got) != 1 || got[0].Attempt != attempt || !got[0].By.IsZero() || got[0].Amount.Cents() != 40000 {
			t.Errorf("Notes = %+v, want the system's refund naming the attempt", got)
		}
		return nil
	})
}
