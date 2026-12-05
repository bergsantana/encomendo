package charge

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var now = time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

func newID(n byte) shared.ID { return shared.NewV7(int64(n)+1_700_000_000_000, [10]byte{n}) }

var (
	tenantID = shared.TenantID(newID(1))
	ownerID  = shared.UserID(newID(2))
)

func openAccount(t *testing.T) *Account {
	t.Helper()
	a, err := OpenAccount(OpenAccountSpec{
		Tenant: tenantID, ID: shared.PaymentAccountID(newID(3)), ProviderAccount: " acc_123 ", Wallet: "wal_456",
		Terms: TermsAcceptance{Version: 1, By: ownerID, At: now}, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestOpenAccount(t *testing.T) {
	t.Parallel()

	a := openAccount(t)
	state, reason := a.State()
	if state != AccountAwaitingDocuments || reason != "" || a.Approved() || a.Anticipation() || a.InstallmentCost() != InstallmentCostStore {
		t.Errorf("new account: %s %q approved %v anticipation %v cost %s", state, reason, a.Approved(), a.Anticipation(), a.InstallmentCost())
	}
	if a.ProviderAccount() != "acc_123" || a.Wallet() != "wal_456" || a.Version() != 1 || a.TenantID() != tenantID || !a.CreatedAt().Equal(now) {
		t.Errorf("ids = %q %q v%d", a.ProviderAccount(), a.Wallet(), a.Version())
	}
	if a.NeedsTerms(1) || !a.NeedsTerms(2) {
		t.Error("NeedsTerms is wrong")
	}

	bad := map[string]func(s *OpenAccountSpec){
		"no tenant":   func(s *OpenAccountSpec) { s.Tenant = shared.TenantID{} },
		"no id":       func(s *OpenAccountSpec) { s.ID = shared.PaymentAccountID{} },
		"no account":  func(s *OpenAccountSpec) { s.ProviderAccount = "  " },
		"no wallet":   func(s *OpenAccountSpec) { s.Wallet = "" },
		"no time":     func(s *OpenAccountSpec) { s.Now = time.Time{} },
		"no terms":    func(s *OpenAccountSpec) { s.Terms = TermsAcceptance{} },
		"terms by no": func(s *OpenAccountSpec) { s.Terms.By = shared.UserID{} },
	}
	for name, edit := range bad {
		s := OpenAccountSpec{
			Tenant: tenantID, ID: shared.PaymentAccountID(newID(3)), ProviderAccount: "acc", Wallet: "wal",
			Terms: TermsAcceptance{Version: 1, By: ownerID, At: now}, Now: now,
		}
		edit(&s)
		if _, err := OpenAccount(s); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestAccount_UpdateState(t *testing.T) {
	t.Parallel()

	a := openAccount(t)
	// The provider owns the state: every move between known states is taken.
	for _, s := range []AccountState{AccountUnderReview, AccountApproved, AccountUnderReview, AccountRejected, AccountApproved} {
		changed, err := a.UpdateState(s, "Documento ilegível")
		if err != nil || !changed {
			t.Fatalf("to %s: changed %v err %v", s, changed, err)
		}
		state, reason := a.State()
		if state != s || (reason != "") != (s == AccountRejected) {
			t.Errorf("after %s: %s %q; the reason is kept for a rejection only", s, state, reason)
		}
	}
	if changed, _ := a.UpdateState(AccountApproved, ""); changed {
		t.Error("the same state reported a change")
	}
	if _, err := a.UpdateState("blocked", ""); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unknown state: %v", err)
	}
	if _, err := a.UpdateState(AccountRejected, strings.Repeat("a", 501)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("long reason: %v", err)
	}
}

func TestAccount_CardSettingsNeedApproval(t *testing.T) {
	t.Parallel()

	a := openAccount(t)
	if err := a.SetAnticipation(true); !errors.Is(err, ErrAccountNotApproved) {
		t.Errorf("anticipation before approval: %v", err)
	}
	if err := a.SetInstallmentCost(InstallmentCostClient); !errors.Is(err, ErrAccountNotApproved) {
		t.Errorf("installment cost before approval: %v", err)
	}
	if _, err := a.UpdateState(AccountApproved, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAnticipation(true); err != nil || !a.Anticipation() {
		t.Errorf("anticipation: %v", err)
	}
	if err := a.SetInstallmentCost(InstallmentCostClient); err != nil || a.InstallmentCost() != InstallmentCostClient {
		t.Errorf("installment cost: %v", err)
	}
	if err := a.SetInstallmentCost("bank"); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unknown setting: %v", err)
	}
}

func TestAccount_AcceptTerms(t *testing.T) {
	t.Parallel()

	a := openAccount(t)
	if err := a.AcceptTerms(TermsAcceptance{Version: 2, By: ownerID, At: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if a.Terms().Version != 2 || a.NeedsTerms(2) {
		t.Errorf("terms = %+v", a.Terms())
	}
	if err := a.AcceptTerms(TermsAcceptance{Version: 1, By: ownerID, At: now}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an older version: %v", err)
	}
	if err := a.AcceptTerms(TermsAcceptance{Version: 3, At: now}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no user: %v", err)
	}
}

func TestAccount_RecordRoundTrip(t *testing.T) {
	t.Parallel()

	a := openAccount(t)
	if _, err := a.UpdateState(AccountRejected, "CPF divergente"); err != nil {
		t.Fatal(err)
	}
	r := a.Record()
	back, err := RestoreAccount(r)
	if err != nil {
		t.Fatal(err)
	}
	if back.Record() != r {
		t.Errorf("round trip = %+v, want %+v", back.Record(), r)
	}
	bad := map[string]func(r *AccountRecord){
		"unknown state":         func(r *AccountRecord) { r.State = "blocked" },
		"unknown cost":          func(r *AccountRecord) { r.InstallmentCost = "" },
		"version 0":             func(r *AccountRecord) { r.Version = 0 },
		"reason when approved":  func(r *AccountRecord) { r.State = AccountApproved },
		"untrimmed provider id": func(r *AccountRecord) { r.ProviderAccount = " acc_123" },
		"no wallet":             func(r *AccountRecord) { r.Wallet = "" },
	}
	for name, edit := range bad {
		rr := a.Record()
		edit(&rr)
		if _, err := RestoreAccount(rr); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// ADR 0047: an account is unlinked only when nothing is open, whatever its
// state, and the refusal lists each open kind in a fixed order.
func TestAccount_Unlink(t *testing.T) {
	t.Parallel()
	a := openAccount(t)
	if err := a.Unlink(OpenItems{}); err != nil {
		t.Fatalf("unlink with nothing open = %v", err)
	}
	for name, open := range map[string]OpenItems{
		"open charge": {Charges: 1}, "pending payment": {Payments: 1}, "to refund": {ToRefund: 1},
		"contested": {Contested: 1}, "refund in progress": {Refunds: 1}, "awaiting checkout": {Checkouts: 1},
		"webhook event": {WebhookEvents: 1},
	} {
		if err := a.Unlink(open); !errors.Is(err, ErrAccountInUse) || !errors.Is(err, shared.ErrConflict) {
			t.Errorf("%s: unlink = %v, want ErrAccountInUse", name, err)
		}
	}
	got := OpenItems{WebhookEvents: 1, Charges: 2, Checkouts: 3, Contested: 0, Payments: 4, ToRefund: 5, Refunds: 6}.Counts()
	want := []OpenCount{{OpenCharges, 2}, {OpenPayments, 4}, {OpenToRefund, 5}, {OpenRefunds, 6}, {OpenCheckouts, 3}, {OpenWebhookEvents, 1}}
	if len(got) != len(want) {
		t.Fatalf("counts = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("counts[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	if (OpenItems{}).Any() || (OpenItems{}).Counts() != nil {
		t.Error("nothing open reports something")
	}
}

// ADR 0048 choice H: the store pays anticipation until the owner chooses
// otherwise, an approved account only, and the choice is kept while
// anticipation is off.
func TestAccount_AnticipationPayer(t *testing.T) {
	t.Parallel()

	a := openAccount(t)
	if a.AnticipationPayer() != AnticipationPayerStore {
		t.Errorf("new account: anticipation payer %q", a.AnticipationPayer())
	}
	if err := a.SetAnticipationPayer(AnticipationPayerClient); !errors.Is(err, ErrAccountNotApproved) {
		t.Errorf("before approval: %v", err)
	}
	var ve *shared.ValidationError
	if err := a.SetAnticipationPayer("bank"); !errors.As(err, &ve) || ve.Fields[0].Field != "anticipationPayer" {
		t.Errorf("unknown setting: %v", err)
	}
	if _, err := a.UpdateState(AccountApproved, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAnticipationPayer(AnticipationPayerClient); err != nil || a.AnticipationPayer() != AnticipationPayerClient || a.Anticipation() {
		t.Errorf("while anticipation is off: %v, payer %q", err, a.AnticipationPayer())
	}

	r := a.Record()
	back, err := RestoreAccount(r)
	if err != nil || back.Record() != r || back.AnticipationPayer() != AnticipationPayerClient {
		t.Errorf("round trip = %+v, %v", back, err)
	}
	r.AnticipationPayer = ""
	if _, err := RestoreAccount(r); !errors.Is(err, ErrInvalidRecord) {
		t.Errorf("no anticipation payer: %v", err)
	}
}

// ADR 0048 choice J: store page orders with a saldo keep the account in
// use, listed after the orders awaiting their checkout payment.
func TestAccount_Unlink_StoreBalances(t *testing.T) {
	t.Parallel()

	a := openAccount(t)
	if err := a.Unlink(OpenItems{StoreBalances: 1}); !errors.Is(err, ErrAccountInUse) {
		t.Errorf("unlink with a store balance = %v", err)
	}
	got := OpenItems{WebhookEvents: 1, StoreBalances: 2, Checkouts: 3}.Counts()
	want := []OpenCount{{OpenCheckouts, 3}, {OpenStoreBalances, 2}, {OpenWebhookEvents, 1}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("counts = %+v, want %+v", got, want)
	}
	if OpenStoreBalances != "store_balances" {
		t.Errorf("kind = %q", OpenStoreBalances)
	}
}
