package chargeports

import (
	"context"
	"errors"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var storeCases = []reposCase{
	{"the store page reads the settings of an approved account only", storeSettings},
	{"the key comes only for an order of the store that owes money", storeKey},
	{"the store page opens a charge bounded by what the order owes", storeOpen},
	{"the store page adds an attempt and reads it, never with the fee", storeAttempt},
	{"the store page's card attempt keeps its fee rate and anticipation, at the store's rate only", storeCardAttempt},
	{"a token of another store names no order and no charge", storeOtherToken},
	{"the store functions need a store page scope", storeNeedsStoreScope},
}

func storeSettings(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	read := func() appcharge.StoreSettings {
		var got appcharge.StoreSettings
		h.must(t, s.Page(), func(ctx context.Context) error {
			var err error
			got, err = h.StoreCharges.Settings(ctx)
			return err
		})
		return got
	}
	if got := read(); got.Approved {
		t.Errorf("no account: %+v", got)
	}
	h.newAccount(t, s, false)
	if got := read(); got.Approved {
		t.Errorf("an account not approved: %+v", got)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		if err != nil {
			return err
		}
		if _, err := a.UpdateState(charge.AccountApproved, ""); err != nil {
			return err
		}
		return h.Accounts.Save(ctx, a)
	})
	if got := read(); !got.Approved || got.InstallmentCost != charge.InstallmentCostStore || got.Anticipation ||
		got.AnticipationPayer != charge.AnticipationPayerStore {
		t.Errorf("an approved account: %+v", got)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		if err != nil {
			return err
		}
		if err := a.SetAnticipation(true); err != nil {
			return err
		}
		if err := a.SetAnticipationPayer(charge.AnticipationPayerClient); err != nil {
			return err
		}
		return h.Accounts.Save(ctx, a)
	})
	if got := read(); !got.Approved || !got.Anticipation || got.AnticipationPayer != charge.AnticipationPayerClient {
		t.Errorf("an account whose client pays anticipation: %+v", got)
	}
}

func storeKey(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	o := h.NewStoreOrder(t, s.Tenant)
	read := func(token shared.Secret) (appcharge.StoreKey, bool) {
		var key appcharge.StoreKey
		var ok bool
		h.must(t, s.Page(), func(ctx context.Context) error {
			var err error
			key, ok, err = h.StoreCharges.Key(ctx, token)
			return err
		})
		return key, ok
	}
	if _, ok := read(o.Token); ok {
		t.Error("a key without an account")
	}
	acc, sec := h.newAccount(t, s, true)
	key, ok := read(o.Token)
	if !ok || string(key.Ciphertext) != string(sec.KeyCiphertext) || key.KeyID != sec.KeyID || key.Account != acc.ID() || key.ProviderAccount != "acc_1" {
		t.Errorf("key = %+v, %v", key, ok)
	}
	if _, ok := read(shared.Secret{1, 2, 3}); ok {
		t.Error("a key for a token that names no order")
	}
}

func storeOpen(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	o := h.NewStoreOrder(t, s.Tenant)
	h.newAccount(t, s, true)
	id := shared.ChargeID(h.NewID())
	var opened bool
	h.must(t, s.Page(), func(ctx context.Context) error {
		var err error
		opened, err = h.StoreCharges.OpenCharge(ctx, o.Token, id, order.PaymentDeposit, brl(t, 10000))
		return err
	})
	if !opened {
		t.Fatal("OpenCharge answered false for what the order owes")
	}
	// Another of the same kind leaves the open one as it is.
	h.must(t, s.Page(), func(ctx context.Context) error {
		_, err := h.StoreCharges.OpenCharge(ctx, o.Token, shared.ChargeID(h.NewID()), order.PaymentDeposit, brl(t, 10000))
		return err
	})
	var list []appcharge.StoreCharge
	h.must(t, s.Page(), func(ctx context.Context) error {
		var err error
		list, err = h.StoreCharges.Charges(ctx, o.Token)
		return err
	})
	if len(list) != 1 || list[0].ID != id || list[0].State != charge.StateOpen || list[0].Origin != charge.OriginStorePage ||
		list[0].Amount.Cents() != 10000 || list[0].Kind != order.PaymentDeposit || len(list[0].Attempts) != 0 {
		t.Errorf("charges = %+v", list)
	}
	var above bool
	h.must(t, s.Page(), func(ctx context.Context) error {
		var err error
		above, err = h.StoreCharges.OpenCharge(ctx, o.Token, shared.ChargeID(h.NewID()), order.PaymentBalance, brl(t, o.Owed+1))
		return err
	})
	if above {
		t.Error("a charge above what the order owes was opened")
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Charges.ByOrder(ctx, s.Tenant, o.ID)
		if len(got) != 1 {
			t.Errorf("staff see %d charges of the order, want 1", len(got))
		}
		return err
	})
}

func storeAttempt(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	o := h.NewStoreOrder(t, s.Tenant)
	h.newAccount(t, s, true)
	chargeID := shared.ChargeID(h.NewID())
	h.must(t, s.Page(), func(ctx context.Context) error {
		ok, err := h.StoreCharges.OpenCharge(ctx, o.Token, chargeID, order.PaymentDeposit, brl(t, 10000))
		if err == nil && !ok {
			t.Error("OpenCharge answered false")
		}
		return err
	})
	price, err := charge.PriceOf(charge.PriceSpec{Amount: brl(t, 10000), Method: charge.MethodPix, Installments: 1, FeeRate: charge.DefaultFeeRate})
	if err != nil {
		t.Fatal(err)
	}
	attempt := appcharge.NewAttempt{
		ID: shared.ChargeAttemptID(h.NewID()), Charge: chargeID, Method: charge.MethodPix, Installments: 1, Price: price,
		Refs: charge.ProviderRefs{Payment: "pay_pix", PixExpiry: time.Now().Add(time.Hour).UTC().Truncate(time.Second)}, PixPayload: "00020126pix", PixImage: "iVBORw0KGgo=",
	}
	h.must(t, s.Page(), func(ctx context.Context) error {
		ok, err := h.StoreCharges.AddAttempt(ctx, o.Token, attempt)
		if err == nil && !ok {
			t.Error("AddAttempt answered false for an open charge")
		}
		return err
	})
	var list []appcharge.StoreCharge
	h.must(t, s.Page(), func(ctx context.Context) error {
		var err error
		list, err = h.StoreCharges.Charges(ctx, o.Token)
		return err
	})
	if len(list) != 1 || len(list[0].Attempts) != 1 {
		t.Fatalf("charges = %+v", list)
	}
	got := list[0].Attempts[0]
	if got.ID != attempt.ID || got.ProviderPayment != "pay_pix" || got.Method != charge.MethodPix || got.Installments != 1 || got.PixPayload != "00020126pix" ||
		got.PixImage != "iVBORw0KGgo=" || got.State != charge.AttemptPending || !got.PixExpiresAt.Equal(attempt.Refs.PixExpiry) || got.CardCost.Cents() != 0 {
		t.Errorf("attempt = %+v", got)
	}
	h.staffSeesTheFee(t, s)
	var closed bool
	h.must(t, s.Page(), func(ctx context.Context) error {
		bad := attempt
		bad.ID, bad.Charge = shared.ChargeAttemptID(h.NewID()), shared.ChargeID(h.NewID())
		var err error
		closed, err = h.StoreCharges.AddAttempt(ctx, o.Token, bad)
		return err
	})
	if closed {
		t.Error("an attempt was added to a charge the order does not have")
	}
}

func storeCardAttempt(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	o := h.NewStoreOrder(t, s.Tenant)
	h.newAccount(t, s, true)
	chargeID := shared.ChargeID(h.NewID())
	h.must(t, s.Page(), func(ctx context.Context) error {
		ok, err := h.StoreCharges.OpenCharge(ctx, o.Token, chargeID, order.PaymentDeposit, brl(t, 10000))
		if err == nil && !ok {
			t.Error("OpenCharge answered false")
		}
		return err
	})
	card := func(rate charge.FeeRate, payment string) appcharge.NewAttempt {
		price, err := charge.PriceOf(charge.PriceSpec{
			Amount: brl(t, 10000), Method: charge.MethodCard, Installments: 3, Terms: anticipatedTerms(t), FeeRate: rate,
		})
		if err != nil {
			t.Fatal(err)
		}
		return appcharge.NewAttempt{
			ID: shared.ChargeAttemptID(h.NewID()), Charge: chargeID, Method: charge.MethodCard, Installments: 3, Price: price,
			Refs: charge.ProviderRefs{Payment: payment, Installment: "ins_" + payment, InvoiceURL: "https://asaas.test/i/" + payment},
		}
	}
	add := func(a appcharge.NewAttempt) bool {
		var ok bool
		h.must(t, s.Page(), func(ctx context.Context) error {
			var err error
			ok, err = h.StoreCharges.AddAttempt(ctx, o.Token, a)
			return err
		})
		return ok
	}
	other := card(250, "pay_other_rate")
	if add(other) {
		t.Error("an attempt priced at 2,5% was added for a store at 1%")
	}
	attempt := card(charge.DefaultFeeRate, "pay_card")
	if attempt.Price.Anticipation.IsZero() || attempt.Price.AnticipationSource != charge.AnticipationFromTable {
		t.Fatalf("the card's price has no anticipation estimate: %+v", attempt.Price)
	}
	if !add(attempt) {
		t.Fatal("AddAttempt answered false for an open charge at the store's rate")
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		c, err := h.Charges.ByID(ctx, s.Tenant, chargeID)
		if err != nil {
			return err
		}
		if n := len(c.Attempts()); n != 1 {
			t.Fatalf("staff see %d attempts, want the one at the store's rate", n)
		}
		if got := c.Attempts()[0].Price(); got != attempt.Price {
			t.Errorf("stored price = %+v, want %+v", got, attempt.Price)
		}
		return nil
	})
}

// anticipatedTerms are card terms with anticipation on, the client paying
// both it and the installments, at the server's table rates.
func anticipatedTerms(t *testing.T) charge.CardTerms {
	t.Helper()
	table, err := charge.NewAnticipationTable(200, 249)
	if err != nil {
		t.Fatal(err)
	}
	return charge.CardTerms{
		Rates: rates(t), InstallmentCost: charge.InstallmentCostClient, Anticipation: true,
		AnticipationPayer: charge.AnticipationPayerClient, AnticipationRates: table,
	}
}

func storeOtherToken(t *testing.T, h ReposHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	oa := h.NewStoreOrder(t, a.Tenant)
	h.newAccount(t, a, true)
	h.newAccount(t, b, true)
	h.must(t, a.Page(), func(ctx context.Context) error {
		_, err := h.StoreCharges.OpenCharge(ctx, oa.Token, shared.ChargeID(h.NewID()), order.PaymentDeposit, brl(t, 10000))
		return err
	})
	h.must(t, b.Page(), func(ctx context.Context) error {
		if _, ok, err := h.StoreCharges.OrderByToken(ctx, oa.Token); err != nil || ok {
			t.Errorf("OrderByToken of another store = %v, %v", ok, err)
		}
		list, err := h.StoreCharges.Charges(ctx, oa.Token)
		if err != nil || len(list) != 0 {
			t.Errorf("Charges of another store's token = %d, %v", len(list), err)
		}
		if _, ok, err := h.StoreCharges.Key(ctx, oa.Token); err != nil || ok {
			t.Errorf("Key of another store's token = %v, %v", ok, err)
		}
		opened, err := h.StoreCharges.OpenCharge(ctx, oa.Token, shared.ChargeID(h.NewID()), order.PaymentDeposit, brl(t, 100))
		if err != nil || opened {
			t.Errorf("OpenCharge on another store's order = %v, %v", opened, err)
		}
		return nil
	})
}

func storeNeedsStoreScope(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	o := h.NewStoreOrder(t, s.Tenant)
	calls := map[string]func(ctx context.Context) error{
		"Settings":     func(ctx context.Context) error { _, err := h.StoreCharges.Settings(ctx); return err },
		"Key":          func(ctx context.Context) error { _, _, err := h.StoreCharges.Key(ctx, o.Token); return err },
		"OrderByToken": func(ctx context.Context) error { _, _, err := h.StoreCharges.OrderByToken(ctx, o.Token); return err },
		"Charges":      func(ctx context.Context) error { _, err := h.StoreCharges.Charges(ctx, o.Token); return err },
		"OpenCharge": func(ctx context.Context) error {
			_, err := h.StoreCharges.OpenCharge(ctx, o.Token, shared.ChargeID(h.NewID()), order.PaymentDeposit, brl(t, 100))
			return err
		},
		"AddAttempt": func(ctx context.Context) error {
			_, err := h.StoreCharges.AddAttempt(ctx, o.Token, appcharge.NewAttempt{ID: shared.ChargeAttemptID(h.NewID())})
			return err
		},
	}
	for name, call := range calls {
		for scope, sc := range map[string]appshared.Scope{"staff": s.Staff(), "system": s.System()} {
			if err := h.in(t, sc, call); err == nil {
				t.Errorf("%s: a %s scope was served", name, scope)
			}
		}
		if err := call(context.Background()); !errors.Is(err, appshared.ErrNoTransaction) {
			t.Errorf("%s outside a transaction: %v", name, err)
		}
	}
}

// staffSeesTheFee checks that the attempt the store page added keeps its
// fee for staff, the one thing the store page's own answer never has.
func (h ReposHarness) staffSeesTheFee(t *testing.T, s Store) {
	t.Helper()
	h.must(t, s.Staff(), func(ctx context.Context) error {
		c, err := h.Charges.ByProviderPayment(ctx, s.Tenant, "pay_pix")
		if err != nil {
			return err
		}
		if fee := c.Attempts()[0].Price().Fee.Cents(); fee != 100 {
			t.Errorf("the stored fee = %d, want 100", fee)
		}
		return nil
	})
}
