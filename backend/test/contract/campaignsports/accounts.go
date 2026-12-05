package campaignsports

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AccountCases are the contract of appcampaigns.Accounts and
// appcampaigns.Asking.
var AccountCases = []suiteCase{
	{"an account round-trips and versions", accountRoundTrip},
	{"an account or number is one store's", accountUnique},
	{"the store page asks while an account is connected, and reads nothing else", accountAsking},
	{"another store, the store page and no transaction see no account", accountIsolation},
}

func (h Harness) getAccount(t *testing.T, s Store) (*campaigns.Account, bool) {
	t.Helper()
	var (
		a     *campaigns.Account
		found bool
	)
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		a, found, err = h.Accounts.Get(ctx)
		return err
	})
	return a, found
}

func accountRoundTrip(t *testing.T, h Harness) {
	s := h.NewStore(t)
	if _, found := h.getAccount(t, s); found {
		t.Fatal("a new store has an account")
	}
	want := h.account(t, s, newPhone())
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Accounts.Save(ctx, want) })
	got, found := h.getAccount(t, s)
	if !found || got.Version() != 1 || got.WABAID() != want.WABAID() || got.PhoneNumberID() != want.PhoneNumberID() {
		t.Fatalf("Get = %+v, %v", got, found)
	}
	gi, wi := got.Info(), want.Info()
	if gi.Phone != wi.Phone || gi.MessagingLimit != 250 || gi.BillingReady == nil || !*gi.BillingReady ||
		gi.Quality != campaigns.QualityHigh || !got.Coexistence() || got.Token().KeyID != "k1" || !got.ConnectedAt().Equal(want.ConnectedAt()) {
		t.Errorf("stored info = %+v", gi)
	}
	if err := h.in(s.staff(), func(ctx context.Context) error { return h.Accounts.Save(ctx, h.account(t, s, newPhone())) }); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a second new account: %v", err)
	}
	if err := got.Refresh(campaigns.NumberInfo{Phone: gi.Phone, Quality: campaigns.QualityLow}, h.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.system(), func(ctx context.Context) error { return h.Accounts.Save(ctx, got) })
	again, _ := h.getAccount(t, s)
	if again.Version() != 2 || again.Info().Quality != campaigns.QualityLow || again.Info().MessagingLimit != 0 ||
		again.Info().BillingReady != nil {
		t.Errorf("after the refresh: version %d, info %+v", again.Version(), again.Info())
	}
	if err := h.in(s.staff(), func(ctx context.Context) error { return h.Accounts.Save(ctx, got) }); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale save: %v", err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Accounts.Delete(ctx) })
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Accounts.Delete(ctx) })
	if _, found := h.getAccount(t, s); found {
		t.Error("Delete kept the account")
	}
}

func accountUnique(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	mine := h.connect(t, s)
	for name, a := range map[string]*campaigns.Account{
		"the same WhatsApp account": sameIDs(t, h, other, mine.WABAID(), h.NewMetaID()),
		"the same number":           sameIDs(t, h, other, h.NewMetaID(), mine.PhoneNumberID()),
	} {
		err := h.in(other.staff(), func(ctx context.Context) error { return h.Accounts.Save(ctx, a) })
		if !errors.Is(err, appcampaigns.ErrNumberTaken) {
			t.Errorf("%s in another store: %v", name, err)
		}
	}
	if _, found := h.getAccount(t, other); found {
		t.Error("the refused account was kept")
	}
}

func sameIDs(t *testing.T, h Harness, s Store, waba, number string) *campaigns.Account {
	t.Helper()
	a, err := campaigns.Connect(campaigns.AccountSpec{
		TenantID: s.Tenant, WABAID: waba, PhoneNumberID: number, Token: h.account(t, s, newPhone()).Token(),
		Info: campaigns.NumberInfo{Phone: newPhone()}, By: s.User, Now: h.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func accountAsking(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	h.connect(t, s)
	asks := func(st Store) bool {
		t.Helper()
		var got bool
		h.must(t, st.page(), func(ctx context.Context) error {
			var err error
			got, err = h.Asking.StoreAsks(ctx)
			return err
		})
		return got
	}
	if !asks(s) || asks(other) {
		t.Errorf("asks = %v, other store %v", asks(s), asks(other))
	}
	got, _ := h.getAccount(t, s)
	got.Refused(got.Token())
	h.must(t, s.system(), func(ctx context.Context) error { return h.Accounts.Save(ctx, got) })
	if !asks(s) {
		t.Error("a store that must reconnect stopped asking")
	}
	if err := h.in(s.staff(), func(ctx context.Context) error { _, err := h.Asking.StoreAsks(ctx); return err }); err == nil {
		t.Error("a staff scope read the store page's answer")
	}
	if err := h.in(s.page(), func(ctx context.Context) error { _, _, err := h.Accounts.Get(ctx); return err }); err == nil {
		t.Error("the store page read the account")
	}
}

func accountIsolation(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	h.connect(t, s)
	if _, found := h.getAccount(t, other); found {
		t.Error("another store reads the account")
	}
	h.must(t, other.staff(), func(ctx context.Context) error { return h.Accounts.Delete(ctx) })
	if _, found := h.getAccount(t, s); !found {
		t.Error("another store's Delete removed the account")
	}
	if _, _, err := h.Accounts.Get(context.Background()); err == nil {
		t.Error("Get ran outside a transaction")
	}
}
