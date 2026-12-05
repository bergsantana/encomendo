package charge_test

import (
	"errors"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ADR 0047: only the owner unlinks, and an unlinked store's online payments
// stop at once while its Cobranças stay.

func TestUnlinkAccount_OwnerOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	for _, p := range []shared.Principal{w.admin, w.staff, w.viewer, w.system} {
		if err := w.svc.UnlinkAccount(w.as(p)); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: unlink = %v, want forbidden", p.Role(), err)
		}
	}
	if !w.ledger.HasAccount(w.tenant) {
		t.Fatal("a refused caller unlinked the account")
	}
}

func TestUnlinkAccount_ForgetsTheAccountAndItsCachedFees(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w.provider.SetFees(&appcharge.Fees{CardOneBP: 299, CardUpToSixBP: 349, CardUpToTwelveBP: 399, CardFixedCents: 49})
	if v, err := w.svc.Account(w.as(w.owner)); err != nil || !v.OwnRates {
		t.Fatalf("account read (caches the fees) = %+v, %v", v, err)
	}
	feesKey, err := appshared.TenantKey(w.tenant, "charge", "fees")
	if err != nil {
		t.Fatal(err)
	}
	var cached appcharge.Fees
	if ok, _ := w.cache.Get(t.Context(), feesKey, &cached); !ok {
		t.Fatal("the fees were not cached: the test proves nothing")
	}
	calls := len(w.provider.Calls())

	if err := w.svc.UnlinkAccount(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	if w.ledger.HasAccount(w.tenant) {
		t.Error("the account is still stored")
	}
	if ok, _ := w.cache.Get(t.Context(), feesKey, &cached); ok {
		t.Error("the old account's fees are still cached")
	}
	if len(w.provider.Calls()) != calls {
		t.Errorf("unlinking called Asaas: %v", w.provider.Calls()[calls:])
	}
	if v, err := w.svc.Account(w.as(w.owner)); err != nil || v.Exists || v.Approved {
		t.Errorf("account after = %+v, %v; want none", v, err)
	}
	if err := w.svc.UnlinkAccount(w.as(w.owner)); !errors.Is(err, appcharge.ErrAccountNotFound) {
		t.Errorf("a second unlink = %v, want not found", err)
	}
}

func TestUnlinkAccount_RefusedWhileSomethingIsOpen(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	checkout := shared.OrderID(w.ids.NewID())
	w.ledger.SetAwaitingCheckout(w.tenant, checkout, order.Number(232), true)

	err := w.svc.UnlinkAccount(w.as(w.owner))
	var inUse *appcharge.AccountInUseError
	if !errors.As(err, &inUse) || !errors.Is(err, charge.ErrAccountInUse) || !errors.Is(err, shared.ErrConflict) {
		t.Fatalf("unlink = %v, want an AccountInUseError", err)
	}
	if got := inUse.InUse.Items; got != (charge.OpenItems{Charges: 1, Payments: 1, Checkouts: 1}) {
		t.Errorf("open = %+v, want the Cobrança, its Pix code and the checkout order", got)
	}
	if len(inUse.InUse.Orders) != 2 || inUse.InUse.Orders[0].ID != checkout || inUse.InUse.Orders[0].Number != 232 {
		t.Errorf("orders = %+v, want the checkout order first (newest number), then the Pix order", inUse.InUse.Orders)
	}
	if !w.ledger.HasAccount(w.tenant) {
		t.Error("a refused unlink deleted the account")
	}
}

// A refund asked and not yet confirmed by Asaas keeps the account; once
// Asaas confirms it, nothing is open and the unlink goes through.
func TestUnlinkAccount_WaitsForARefundInProgress(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c, att, pay := w.paidPix(o)
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Amount: brl(10000), Key: key("r1")}); err != nil {
		t.Fatal(err)
	}
	var inUse *appcharge.AccountInUseError
	if err := w.svc.UnlinkAccount(w.as(w.owner)); !errors.As(err, &inUse) || inUse.InUse.Items != (charge.OpenItems{Refunds: 1}) {
		t.Fatalf("unlink during the refund = %v, want the refund in progress", err)
	}
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomePartlyRefunded {
		t.Fatalf("refund confirmed: %+v, %v", res, err)
	}
	if err := w.svc.UnlinkAccount(w.as(w.owner)); err != nil {
		t.Fatalf("unlink after the refund = %v", err)
	}
	// History stays: the Cobrança and its refunded attempt.
	if list := w.charges(o); len(list) != 1 || list[0].Attempts()[0].State() != charge.AttemptPartiallyRefunded {
		t.Errorf("charges after unlinking = %+v", list)
	}
}

// After the unlink nothing charges: the store page takes no online payment,
// staff can't create a Cobrança nor refund, and a new account can be opened.
func TestUnlinkAccount_StopsChargingAndAllowsANewAccount(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c, att, _ := w.paidPix(o)
	before, _ := w.account()
	if err := w.svc.UnlinkAccount(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	if v, err := w.svc.Status(w.as(w.staff)); err != nil || v.Approved {
		t.Errorf("status = %+v, %v; want not approved", v, err)
	}
	other := w.newOrder(50000, 20000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(other)); !errors.Is(err, appcharge.ErrOnlinePaymentOff) {
		t.Errorf("store page Pix after unlinking = %v, want online payment off", err)
	}
	if _, err := w.svc.CreateCharge(w.as(w.staff), appcharge.CreateChargeInput{Order: other.ID, Kind: order.PaymentDeposit, Key: key("c")}); !errors.Is(err, charge.ErrAccountNotApproved) {
		t.Errorf("staff Cobrança after unlinking = %v, want account not approved", err)
	}
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Key: key("r")}); !errors.Is(err, appcharge.ErrAccountNotFound) {
		t.Errorf("refund after unlinking = %v, want no account", err)
	}
	v, err := w.svc.OpenAccount(w.as(w.owner), openInput())
	if err != nil || !v.Exists {
		t.Fatalf("a new account = %+v, %v", v, err)
	}
	if after, _ := w.account(); after.ID() == before.ID() {
		t.Error("the new account reuses the old one's id")
	}
}

// Asaas refusing a CPF or CNPJ that already has an account is its own
// error, so the owner is pointed to support (ADR 0047, choice I).
func TestOpenAccount_DocumentThatAlreadyHasAnAccount(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.provider.FailWith("CreateAccount", &appcharge.RefusedError{Reasons: []string{"O CPF/CNPJ informado já possui uma conta"}, DocumentTaken: true})
	_, err := w.svc.OpenAccount(w.as(w.owner), openInput())
	if !errors.Is(err, appcharge.ErrDocumentHasAccount) || !errors.Is(err, appcharge.ErrProviderRefused) {
		t.Fatalf("open = %v, want the document already has an account", err)
	}
	w.provider.FailWith("CreateAccount", &appcharge.RefusedError{Reasons: []string{"O e-mail já está em uso"}})
	if _, err := w.svc.OpenAccount(w.as(w.owner), openInput()); errors.Is(err, appcharge.ErrDocumentHasAccount) || !errors.Is(err, appcharge.ErrProviderRefused) {
		t.Errorf("another refusal = %v, want a plain refusal", err)
	}
}
