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

// ADR 0048, sections 4 to 6: the store's own fee rate on every attempt, the
// anticipation rates and who pays them, the owner's views and the unlink's
// store page balances.

// cardFees are the store's own card rates, with the anticipation rates
// Asaas reports for it (1x, installments).
func cardFees(one, installments int) *appcharge.Fees {
	return &appcharge.Fees{
		CardOneBP: 299, CardUpToSixBP: 349, CardUpToTwelveBP: 399, CardFixedCents: 49,
		AnticipationOneBP: one, AnticipationInstallmentBP: installments,
	}
}

// anticipating turns "Antecipação automática do cartão" on for the store's
// approved account, with payer paying it.
func (w *world) anticipating(payer charge.AnticipationPayer) {
	w.t.Helper()
	off := false
	w.provider.SetAnticipationState(&off)
	if _, err := w.svc.SetAnticipation(w.as(w.owner), true); err != nil {
		w.t.Fatalf("turn anticipation on: %v", err)
	}
	if _, err := w.svc.SetAnticipationPayer(w.as(w.owner), appcharge.AnticipationPayerInput{Payer: payer, Key: key("payer-" + string(payer))}); err != nil {
		w.t.Fatalf("choose the anticipation payer: %v", err)
	}
}

// newestAttempt returns the newest attempt of the order's newest Cobrança.
func (w *world) newestAttempt(o storeOrder) charge.Attempt {
	w.t.Helper()
	list := w.charges(o)
	if len(list) == 0 || len(list[0].Attempts()) == 0 {
		w.t.Fatal("the order has no attempt")
	}
	atts := list[0].Attempts()
	return atts[len(atts)-1]
}

func rates(t *testing.T, one, installments int, reported charge.ReportedAnticipation) charge.AnticipationRates {
	t.Helper()
	table, err := charge.NewAnticipationTable(one, installments)
	if err != nil {
		t.Fatal(err)
	}
	return charge.ResolveAnticipation(reported, table)
}

func TestFeeRate_EveryAttemptIsPricedAtTheStoresRate(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, appcharge.StoreFacts{Slug: "motopecas", Zone: storeZone, FeeRate: 250})
	w.ledger.SetFeeRate(w.tenant, 250)
	w.approvedAccount()
	o := w.newOrder(100000, 0)
	v, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	if err != nil {
		t.Fatal(err)
	}
	p := w.newestAttempt(o).Price()
	if p.FeeRate != 250 || p.Fee.Cents() != 2500 {
		t.Errorf("price = %+v, want the store's 2,5%%: R$ 25,00", p)
	}
	pay, _ := w.provider.Payment(w.firstPayment(o))
	if len(pay.Splits) != 1 || pay.Splits[0].AmountCents != 2500 {
		t.Errorf("split = %+v, want R$ 25,00 to Encomendo", pay.Splits)
	}
	if v.Amount.Cents() != 100000 {
		t.Errorf("pix = %+v", v)
	}

	// A staff Cobrança paid by card on the tracking page: the same rate.
	other := w.newOrder(50000, 0)
	c := w.staffCharge(other, order.PaymentBalance, "staff-1")
	card, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: appcharge.PixInput{Token: other.Token, Charge: c.ID, Payer: payer()}, Installments: 2})
	if err != nil {
		t.Fatal(err)
	}
	if p := w.newestAttempt(other).Price(); p.FeeRate != 250 || p.Fee != charge.Fee(card.Total, 250) {
		t.Errorf("staff Cobrança by card = %+v, want the fee at 2,5%% of %v", p, card.Total)
	}
}

// The store functions refuse an attempt at a rate that is not the store's
// own (0042): the platform changed it while the client paid. The payment
// made at Asaas is cancelled, as for a Cobrança that closed meanwhile.
func TestFeeRate_ARateTheStoreNoLongerHasIsRefusedAndCancelledAtAsaas(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, appcharge.StoreFacts{Slug: "motopecas", Zone: storeZone, FeeRate: 250})
	w.approvedAccount() // the ledger keeps the default 1%
	o := w.newOrder(100000, 0)
	_, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	errIs(t, err, appcharge.ErrOnlinePaymentOff)
	if w.provider.Count("CreatePayment") != 1 || w.provider.Count("CancelPayment") != 1 {
		t.Errorf("calls = %v, want the payment made and cancelled", w.provider.Calls())
	}
	if list := w.charges(o); len(list) != 1 || len(list[0].Attempts()) != 0 {
		t.Errorf("charges = %+v, want no attempt recorded", list)
	}
}

func TestAnticipation_TheClientPaysItInTheCardLines(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w.provider.SetFees(cardFees(180, 230))
	w.anticipating(charge.AnticipationPayerClient)
	o := w.newOrder(100000, 0)

	v, err := w.svc.Storefront().PaymentOptions(w.page(), o.Token)
	if err != nil || len(v.Installments) != 12 {
		t.Fatalf("options = %+v, %v", v, err)
	}
	if !v.ClientPaysInterest {
		t.Error("a card the client pays anticipation on is shown sem juros")
	}
	card, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	terms := charge.CardTerms{
		Rates: card, InstallmentCost: charge.InstallmentCostStore, Anticipation: true, AnticipationPayer: charge.AnticipationPayerClient,
		AnticipationRates: rates(t, 200, 249, charge.ReportedAnticipation{OneBP: 180, InstallmentBP: 230}),
	}
	for _, n := range []int{1, 3, 12} {
		want, err := charge.CardCost(brl(100000), n, terms)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.Installments[n-1].CardCost; got != want || got.Cents() <= 0 {
			t.Errorf("%dx card cost = %v, want %v (Asaas's anticipation rates, paid by the client)", n, got, want)
		}
	}

	pay, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3})
	if err != nil {
		t.Fatal(err)
	}
	if pay.CardCost != v.Installments[2].CardCost {
		t.Errorf("card cost charged %v, the line said %v", pay.CardCost, v.Installments[2].CardCost)
	}
	p := w.newestAttempt(o).Price()
	est, err := charge.AnticipationEstimate(p.Total, 3, terms.AnticipationRates)
	if err != nil {
		t.Fatal(err)
	}
	if p.Anticipation != est || p.AnticipationSource != charge.AnticipationFromAsaas || p.Fee != charge.Fee(p.Total, charge.DefaultFeeRate) {
		t.Errorf("price = %+v, want the estimate %v from Asaas's rates and the fee on the total", p, est)
	}
}

// With the store paying anticipation the client sees "sem juros", yet the
// attempt keeps the estimate: PriceOf estimates whenever anticipation is
// on, and a Pix never has one.
func TestAnticipation_TheStorePaysItAndTheAttemptKeepsTheEstimate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w.anticipating(charge.AnticipationPayerStore) // no fees from Asaas: the table prices
	o := w.newOrder(100000, 0)
	v, err := w.svc.Storefront().PaymentOptions(w.page(), o.Token)
	if err != nil || v.ClientPaysInterest || v.Installments[2].CardCost.Cents() != 0 {
		t.Fatalf("options = %+v, %v; want sem juros", v, err)
	}
	if _, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3}); err != nil {
		t.Fatal(err)
	}
	if p := w.newestAttempt(o).Price(); p.Anticipation.Cents() != 4980 || p.AnticipationSource != charge.AnticipationFromTable {
		t.Errorf("price = %+v, want R$ 49,80 from the table", p)
	}

	pixOrder := w.newOrder(100000, 0)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(pixOrder)); err != nil {
		t.Fatal(err)
	}
	if p := w.newestAttempt(pixOrder).Price(); !p.Anticipation.IsZero() || p.AnticipationSource != "" {
		t.Errorf("a Pix has an anticipation estimate: %+v", p)
	}
}

func TestAccount_TheAnticipationEstimate(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		fees         *appcharge.Fees
		one, install int
		source       charge.AnticipationSource
		suspect      int
		x1, x3       int64
	}{
		"Asaas's own rates":     {cardFees(180, 230), 180, 230, charge.AnticipationFromAsaas, 0, 1800, 4600},
		"no fees: the table":    {nil, 200, 249, charge.AnticipationFromTable, 0, 2000, 4980},
		"no anticipation rates": {cardFees(0, 0), 200, 249, charge.AnticipationFromTable, 0, 2000, 4980},
		"a suspect 4,50%":       {cardFees(450, 230), 200, 230, charge.AnticipationFromTable, 450, 2000, 4600},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.approvedAccount()
			w.provider.SetFees(tt.fees)
			v, err := w.svc.Account(w.as(w.owner))
			if err != nil {
				t.Fatal(err)
			}
			e := v.AnticipationEstimate
			if e == nil {
				t.Fatal("an approved account has no anticipation estimate")
			}
			if e.Rates.OneBP() != tt.one || e.Rates.InstallmentBP() != tt.install || e.Rates.Source() != tt.source ||
				e.Rates.Suspect() != (tt.suspect > 0) || e.SuspectBP != tt.suspect {
				t.Errorf("estimate = %+v, want %d and %d bp from %s, suspect %d", e, tt.one, tt.install, tt.source, tt.suspect)
			}
			want := []appcharge.AnticipationExample{
				{Installments: 1, Amount: brl(100000), Cost: brl(tt.x1)}, {Installments: 3, Amount: brl(100000), Cost: brl(tt.x3)},
			}
			if len(e.Examples) != 2 || e.Examples[0] != want[0] || e.Examples[1] != want[1] {
				t.Errorf("examples = %+v, want %+v", e.Examples, want)
			}
		})
	}
}

// The fee rate is on the Pagamento screen before an account exists (the
// terms step names it), and the estimate only once the account is approved.
func TestAccount_FeeRateWithOrWithoutAnAccount(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, appcharge.StoreFacts{Slug: "motopecas", Zone: storeZone, FeeRate: 150})
	v, err := w.svc.Account(w.as(w.owner))
	if err != nil || v.Exists || v.FeeRate != 150 || v.AnticipationEstimate != nil {
		t.Errorf("no account = %+v, %v", v, err)
	}
	w.provider.SetStatus(appcharge.AccountStatus{State: appcharge.AccountUnderReview})
	opened, err := w.svc.OpenAccount(w.as(w.owner), openInput())
	if err != nil || opened.FeeRate != 150 || opened.AnticipationPayer != charge.AnticipationPayerStore || opened.AnticipationEstimate != nil {
		t.Errorf("opened = %+v, %v", opened, err)
	}
}

// Found while adding "Taxa de antecipação": the answer of a setting saved
// at once said anticipation was unavailable and the rates were the table's,
// and the screen, which takes the answer as the account, hid the switch.
func TestSetInstallmentCost_AnswersTheAccountAsAccountDoes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	off := false
	w.provider.SetAnticipationState(&off)
	w.provider.SetFees(cardFees(180, 230))
	v, err := w.svc.SetInstallmentCost(w.as(w.owner), charge.InstallmentCostClient)
	if err != nil {
		t.Fatal(err)
	}
	if !v.AnticipationAvailable || !v.OwnRates || len(v.Rates.Bands()) == 0 || v.AnticipationEstimate == nil || v.FeeRate != charge.DefaultFeeRate {
		t.Errorf("answer = %+v, want the enriched account", v)
	}
}

func TestSetAnticipationPayer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	in := appcharge.AnticipationPayerInput{Payer: charge.AnticipationPayerClient, Key: key("p1")}
	for _, p := range []shared.Principal{w.admin, w.staff, w.viewer, w.system} {
		if _, err := w.svc.SetAnticipationPayer(w.as(p), in); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: %v, want forbidden", p.Role(), err)
		}
	}
	if _, err := w.svc.SetAnticipationPayer(w.as(w.owner), appcharge.AnticipationPayerInput{Payer: charge.AnticipationPayerClient}); !errors.Is(err, appcharge.ErrIdempotencyKeyRequired) {
		t.Errorf("no key: %v", err)
	}
	if _, err := w.svc.SetAnticipationPayer(w.as(w.owner), appcharge.AnticipationPayerInput{Payer: "bank", Key: key("p0")}); fieldMessage(err) == "" {
		t.Errorf("an unknown payer: %v, want a field error", err)
	}
	v, err := w.svc.SetAnticipationPayer(w.as(w.owner), in)
	if err != nil || v.AnticipationPayer != charge.AnticipationPayerClient || v.AnticipationEstimate == nil {
		t.Fatalf("set = %+v, %v", v, err)
	}
	// The choice is kept while anticipation is off.
	if acc, _ := w.account(); acc.AnticipationPayer() != charge.AnticipationPayerClient || acc.Anticipation() {
		t.Errorf("stored = %v, anticipation %v", acc.AnticipationPayer(), acc.Anticipation())
	}
	before, _ := w.account()
	again, err := w.svc.SetAnticipationPayer(w.as(w.owner), in)
	if after, _ := w.account(); err != nil || again.AnticipationPayer != charge.AnticipationPayerClient || after.Version() != before.Version() {
		t.Errorf("a replay = %+v, %v; saved again: version %d to %d", again, err, before.Version(), after.Version())
	}
	reused := appcharge.AnticipationPayerInput{Payer: charge.AnticipationPayerStore, Key: appKey("p1", 2)}
	if _, err := w.svc.SetAnticipationPayer(w.as(w.owner), reused); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("the key with another body: %v", err)
	}
}

func TestSetAnticipationPayer_NeedsAnApprovedAccount(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := appcharge.AnticipationPayerInput{Payer: charge.AnticipationPayerClient, Key: key("p1")}
	if _, err := w.svc.SetAnticipationPayer(w.as(w.owner), in); !errors.Is(err, appcharge.ErrAccountNotFound) {
		t.Errorf("no account: %v", err)
	}
	w.provider.SetStatus(appcharge.AccountStatus{State: appcharge.AccountUnderReview})
	if _, err := w.svc.OpenAccount(w.as(w.owner), openInput()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SetAnticipationPayer(w.as(w.owner), in); !errors.Is(err, charge.ErrAccountNotApproved) {
		t.Errorf("under review: %v, want account not approved", err)
	}
}

// "Antecipação: cerca de R$ …" is the owner's alone (ADR 0048 section 5).
func TestCharges_TheAnticipationOfACardIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w.anticipating(charge.AnticipationPayerClient)
	o := w.newOrder(100000, 0)
	if _, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3}); err != nil {
		t.Fatal(err)
	}
	owner, err := w.svc.Charges(w.as(w.owner), o.ID)
	if err != nil {
		t.Fatal(err)
	}
	at := owner[0].Attempts[0]
	if at.Anticipation == nil || at.Anticipation.Cents() <= 0 || !at.AnticipationEstimated {
		t.Errorf("owner's attempt = %+v, want the estimate, marked estimated (the table priced it)", at)
	}
	for _, p := range []shared.Principal{w.admin, w.staff, w.viewer} {
		list, err := w.svc.Charges(w.as(p), o.ID)
		if err != nil {
			t.Fatal(err)
		}
		if a := list[0].Attempts[0]; a.Anticipation != nil || a.AnticipationEstimated || a.Fee != nil {
			t.Errorf("%s sees %+v", p.Role(), a)
		}
	}
}

// A store page order with a saldo only the account can collect keeps it in
// use (ADR 0048 choice J).
func TestUnlinkAccount_RefusedWithStorePageBalances(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	owing := shared.OrderID(w.ids.NewID())
	w.ledger.SetStoreBalance(w.tenant, owing, order.Number(231), true)
	err := w.svc.UnlinkAccount(w.as(w.owner))
	var inUse *appcharge.AccountInUseError
	if !errors.As(err, &inUse) || inUse.InUse.Items != (charge.OpenItems{StoreBalances: 1}) {
		t.Fatalf("unlink = %v, want the store page balance", err)
	}
	if len(inUse.InUse.Orders) != 1 || inUse.InUse.Orders[0].ID != owing || inUse.InUse.Orders[0].Number != 231 {
		t.Errorf("orders = %+v", inUse.InUse.Orders)
	}
	w.ledger.SetStoreBalance(w.tenant, owing, order.Number(231), false)
	if err := w.svc.UnlinkAccount(w.as(w.owner)); err != nil {
		t.Errorf("unlink once paid = %v", err)
	}
}
