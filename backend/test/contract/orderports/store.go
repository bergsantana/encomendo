package orderports

import (
	"context"
	"errors"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// The store page and client area half of the port (ADR 0033): what 0021's
// store functions and client views answer, which the fake emulates.
var storeCases = []contractCase{
	{"a store page order is stored with its created entry and sourcing pending", storeInsert},
	{"a store page order keeps a kit's own days", storeKitDays},
	{"only a store page scope of the order's store inserts one", storeInsertScopes},
	{"tracking finds the store's order by its token only", storeTracking},
	{"a store page order keeps its document and mark; tracking says only that it has one", storeDocument},
	{"claims: the first account wins, and the entry is written once", storeClaims},
	{"unlink takes the order out of that account only, in a staff scope", storeUnlink},
	{"Update never writes the client account", storeUpdateKeepsTheAccount},
	{"the client views: states, amounts and lines of a released order", storeClientView},
	{"Minhas encomendas: the account's own orders, newest first, in pages", storeClientOrders},
	{"one order: the account's own, or the store page's store's", storeClientOrder},
	{"the client reads carry the store's logo, pickup address, PIX key and WhatsApp", storeReach},
	{"started units for the store page: a week at most, its store only", storeStartedUnits},
}

func (s store) page() appshared.Scope { return appshared.Scope{TenantID: s.id, Store: true} }

func client(account shared.ClientAccountID) appshared.Scope {
	return appshared.Scope{ClientAccountID: account}
}

// newToken returns a tracking token no other order has.
func (h Harness) newToken() shared.Secret {
	var tok shared.Secret
	a, b := h.NewID(), h.NewID()
	copy(tok[:16], a[:])
	copy(tok[16:], b[:])
	return tok
}

// place stores a store page order of s as Place does, in a store page scope:
// the next number, then InsertFromStore.
func (h Harness) place(t *testing.T, s store, opts ...buildOpt) (*order.Order, shared.Secret) {
	t.Helper()
	tok := h.newToken()
	h.ApproveAccount(t, s.id)
	var o *order.Order
	err := h.try(s.page(), func(ctx context.Context) error {
		n, err := h.Orders.NextNumber(ctx, s.id)
		if err != nil {
			return err
		}
		o = h.newOrder(t, s, n, append([]buildOpt{fromStore(), atCheckout(), withToken(tok)}, opts...)...)
		return h.Orders.InsertFromStore(ctx, o)
	})
	if err != nil {
		t.Fatalf("place a store page order: %v", err)
	}
	return o, tok
}

func (h Harness) claim(t *testing.T, s store, tok shared.Secret, account shared.ClientAccountID) apporder.ClaimOutcome {
	t.Helper()
	var out apporder.ClaimOutcome
	err := h.try(s.page(), func(ctx context.Context) error {
		var err error
		out, err = h.Orders.Claim(ctx, tok, account, epoch.Add(time.Hour))
		return err
	})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	return out
}

// want is the client read model the views must answer for the stored
// order id of s: what fake.ClientRecordOf computes from the whole record,
// which TestClientOrderItems_MatchesClientStateOf keeps equal to the views.
func (h Harness) want(t *testing.T, s store, id shared.OrderID) apporder.ClientOrderRecord {
	t.Helper()
	rec := h.record(t, s, id)
	cr, err := fake.ClientRecordOf(rec, h.Workflow, h.ClientStore(t, s.id))
	if err != nil {
		t.Fatal(err)
	}
	return cr
}

func (h Harness) tracked(s appshared.Scope, tok shared.Secret) (apporder.ClientOrderRecord, error) {
	var out apporder.ClientOrderRecord
	err := h.try(s, func(ctx context.Context) error {
		var err error
		out, err = h.Orders.ClientByToken(ctx, tok)
		return err
	})
	return out, err
}

func storeInsert(t *testing.T, h Harness) {
	s := h.newStore(t)
	o, _ := h.place(t, s)
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	rows := h.history(t, s, o.ID(), 10)
	if len(rows) != 1 || rows[0].Entry.Kind != order.HistoryCreated || !rows[0].Entry.By.IsZero() ||
		rows[0].Entry.Origin != order.OriginStore {
		t.Errorf("history = %+v, want the created entry of a store page order, with no author", rows)
	}
}

// storeKitDays: the store page stores the days the lines take, a kit's own
// included, not the store's (0022), and they read back.
func storeKitDays(t *testing.T, h Harness) {
	s := h.newStore(t)
	o, _ := h.place(t, s, withDays(6, 0))
	got := h.record(t, s, o.ID())
	if got.Terms.AssemblyDays != 6 || got.Terms.SafetyMarginDays != 0 {
		t.Errorf("stored days %d and %d, want the kit's 6 and 0", got.Terms.AssemblyDays, got.Terms.SafetyMarginDays)
	}
	sameRecord(t, got, o.Record())
}

func storeInsertScopes(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	for name, scope := range map[string]appshared.Scope{
		"staff": s.scope(), "another store's page": other.page(), "a client": client(h.NewClientAccount(t)),
	} {
		err := h.try(scope, func(ctx context.Context) error {
			o := h.newOrder(t, s, 1, fromStore())
			return h.Orders.InsertFromStore(ctx, o)
		})
		if err == nil {
			t.Errorf("InsertFromStore in %s's scope succeeded", name)
		}
	}
}

func storeTracking(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	o, tok := h.place(t, s)
	got, err := h.tracked(s.page(), tok)
	if err != nil {
		t.Fatal(err)
	}
	sameRecord(t, got, h.want(t, s, o.ID()))
	if got.Linked || got.Origin != order.OriginStore || got.Lines[0].Items[0].State != "" {
		t.Errorf("tracked = %+v, want an unlinked store order with no word before the sinal", got)
	}
	for name, c := range map[string]struct {
		scope appshared.Scope
		tok   shared.Secret
	}{
		"another store's page": {other.page(), tok},
		"an unknown token":     {s.page(), h.newToken()},
	} {
		if _, err := h.tracked(c.scope, c.tok); !errors.Is(err, apporder.ErrTrackingNotFound) {
			t.Errorf("%s: %v, want ErrTrackingNotFound", name, err)
		}
	}
	if _, err := h.tracked(s.scope(), tok); err == nil {
		t.Error("tracking in a staff scope succeeded")
	}
}

func storeClaims(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	o, tok := h.place(t, s)
	ana, bia := h.NewClientAccount(t), h.NewClientAccount(t)
	for _, c := range []struct {
		name    string
		scope   store
		tok     shared.Secret
		account shared.ClientAccountID
		want    apporder.ClaimOutcome
	}{
		{"another store's page", other, tok, ana, apporder.ClaimNotFound},
		{"the first claim", s, tok, ana, apporder.ClaimClaimed},
		{"the same account again", s, tok, ana, apporder.ClaimAlreadyYours},
		{"another account", s, tok, bia, apporder.ClaimOtherAccount},
		{"an unknown token", s, h.newToken(), bia, apporder.ClaimNotFound},
	} {
		if got := h.claim(t, c.scope, c.tok, c.account); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	linked := 0
	for _, row := range h.history(t, s, o.ID(), 10) {
		if row.Entry.Kind == order.HistoryClientLinked {
			linked++
			if !row.Entry.By.IsZero() || !row.Entry.At.Equal(epoch.Add(time.Hour)) {
				t.Errorf("client_linked entry = %+v, want no author, at the claim", row.Entry)
			}
		}
	}
	if linked != 1 {
		t.Errorf("%d client_linked entries, want 1", linked)
	}
	if rec := h.record(t, s, o.ID()); rec.ClientAccount != ana {
		t.Errorf("account = %v, want ana's", rec.ClientAccount)
	}
	if got, err := h.tracked(s.page(), tok); err != nil || !got.Linked {
		t.Errorf("tracked linked = %v (%v), want true", got.Linked, err)
	}
	if err := h.try(s.scope(), func(ctx context.Context) error {
		_, err := h.Orders.Claim(ctx, tok, bia, epoch)
		return err
	}); err == nil {
		t.Error("a claim in a staff scope succeeded")
	}
}

func (h Harness) unlink(s appshared.Scope, id shared.OrderID, account shared.ClientAccountID) (bool, error) {
	var done bool
	err := h.try(s, func(ctx context.Context) error {
		var err error
		done, err = h.Orders.UnlinkClient(ctx, id, account)
		return err
	})
	return done, err
}

func storeUnlink(t *testing.T, h Harness) {
	s := h.newStore(t)
	o, tok := h.place(t, s)
	ana, bia := h.NewClientAccount(t), h.NewClientAccount(t)
	h.claim(t, s, tok, ana)
	if _, err := h.unlink(s.page(), o.ID(), ana); err == nil {
		t.Error("an unlink in a store page scope succeeded")
	}
	for _, c := range []struct {
		name    string
		account shared.ClientAccountID
		want    bool
	}{{"another account", bia, false}, {"the account", ana, true}, {"again", ana, false}} {
		if done, err := h.unlink(s.scope(), o.ID(), c.account); err != nil || done != c.want {
			t.Errorf("%s: %v (%v), want %v", c.name, done, err, c.want)
		}
	}
	if rec := h.record(t, s, o.ID()); !rec.ClientAccount.IsZero() {
		t.Errorf("account = %v after the unlink, want none", rec.ClientAccount)
	}
	if h.claim(t, s, tok, bia) != apporder.ClaimClaimed {
		t.Error("an unlinked order cannot be claimed again")
	}
}

// storeUpdateKeepsTheAccount: a staff save, even of an order read before a
// claim or changed in memory, leaves the stored account as it is: only
// Claim and UnlinkClient write it.
func storeUpdateKeepsTheAccount(t *testing.T, h Harness) {
	s := h.newStore(t)
	o, tok := h.place(t, s)
	stale := h.load(t, s, o.ID())
	ana := h.NewClientAccount(t)
	h.claim(t, s, tok, ana)
	if err := stale.Cancel("Desistiu", s.principal(t), epoch.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, s, stale)
	if rec := h.record(t, s, o.ID()); rec.ClientAccount != ana {
		t.Errorf("account = %v after a save read before the claim, want ana's", rec.ClientAccount)
	}
	loaded := h.load(t, s, o.ID())
	if err := loaded.UnlinkClient(s.principal(t), h.newToken().Hash(), epoch.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, s, loaded)
	if rec := h.record(t, s, o.ID()); rec.ClientAccount != ana {
		t.Errorf("account = %v after a save that unlinked in memory, want ana's still", rec.ClientAccount)
	}
}

// released is an order past the sinal with items in every client state, a
// deposit, a voided balance and a kit line.
func (h Harness) released(t *testing.T, s store, tok shared.Secret) *order.Order {
	t.Helper()
	deposit := int64(39000)
	return h.insertAs(t, s, func(r *order.Record) {
		r.ReleaseDate, r.ReleasedBy, r.DepositConfirmedCents = date(t, "2026-12-01"), s.user, &deposit
		r.StatusKey = h.status(t, workflow.PhaseSourcing).Key
		check := order.CheckOK
		kit := &r.Lines[0].Items[0]
		kit.Status, kit.Check, kit.ArrivedOn = order.ItemReceived, &check, date(t, "2026-12-03")
		r.Lines[2].Items[0].Status, r.Lines[2].Items[0].StartedOn = order.ItemInProduction, date(t, "2026-12-02")
		r.Payments = []order.PaymentRecord{
			{ID: shared.PaymentID(h.NewID()), Kind: order.PaymentDeposit, Amount: brl(t, 39000), Method: order.MethodPix, By: s.user, At: epoch.Add(time.Hour)},
			{
				ID: shared.PaymentID(h.NewID()), Kind: order.PaymentBalance, Amount: brl(t, 500), Method: order.MethodCash,
				At: epoch.Add(2 * time.Hour), VoidedBy: s.user, VoidedAt: epoch.Add(3 * time.Hour), VoidReason: "Lançado errado",
			},
			{ID: shared.PaymentID(h.NewID()), Kind: order.PaymentBalance, Amount: brl(t, 1000), Method: order.MethodCash, By: s.user, At: epoch.Add(4 * time.Hour)},
		}
	}, rich(), withToken(tok))
}

func storeClientView(t *testing.T, h Harness) {
	s := h.newStore(t)
	tok := h.newToken()
	o := h.released(t, s, tok)
	got, err := h.tracked(s.page(), tok)
	if err != nil {
		t.Fatal(err)
	}
	want := h.want(t, s, o.ID())
	sameRecord(t, got, want)
	states := []order.ClientState{}
	for _, l := range got.Lines {
		for _, it := range l.Items {
			states = append(states, it.State)
		}
	}
	if len(got.Lines) != 3 || got.Lines[0].KitName != "Kit Iniciante" || len(got.Lines[1].Items[0].Options) != 1 ||
		got.DepositPaid.Cents() != 39000 || got.BalancePaid.Cents() != 1000 || got.Origin != order.OriginAdmin {
		t.Errorf("client record = %+v", got)
	}
	if len(states) != 3 || states[0] != order.ClientReady || states[1] != order.ClientWaiting || states[2] != order.ClientInProduction {
		t.Errorf("client states = %v, want ready, waiting, in production", states)
	}
}

func (h Harness) clientPage(t *testing.T, account shared.ClientAccountID, cursor string, limit int) shared.Page[apporder.ClientOrderRecord] {
	t.Helper()
	var out shared.Page[apporder.ClientOrderRecord]
	err := h.try(client(account), func(ctx context.Context) error {
		var err error
		out, err = h.Orders.ClientOrders(ctx, page(t, cursor, limit))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func storeClientOrders(t *testing.T, h Harness) {
	a, b := h.newStore(t), h.newStore(t)
	ana, bia := h.NewClientAccount(t), h.NewClientAccount(t)
	var mine []shared.OrderID // oldest first
	for i, s := range []store{a, b, a} {
		o, tok := h.place(t, s, func(bd *build) { bd.now = epoch.Add(time.Duration(i) * time.Minute) })
		h.claim(t, s, tok, ana)
		mine = append(mine, o.ID())
	}
	_, bias := h.place(t, a)
	h.claim(t, a, bias, bia)
	h.place(t, b) // in no account
	var got []shared.OrderID
	cursor, pages := "", 0
	for pages < 5 {
		p := h.clientPage(t, ana, cursor, 2)
		for _, r := range p.Items {
			got = append(got, r.ID)
			if !r.Linked {
				t.Errorf("order %s: not linked", r.ID)
			}
		}
		pages++
		if cursor = p.NextCursor; cursor == "" {
			break
		}
	}
	want := []shared.OrderID{mine[2], mine[1], mine[0]}
	if pages != 2 || len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("ana's orders = %v in %d pages, want %v (newest first) in 2", got, pages, want)
	}
	if p := h.clientPage(t, h.NewClientAccount(t), "", 10); len(p.Items) != 0 || p.NextCursor != "" {
		t.Errorf("an account with no orders reads %d", len(p.Items))
	}
	err := h.try(client(ana), func(ctx context.Context) error {
		_, err := h.Orders.ClientOrders(ctx, page(t, "bm90LWEtY3Vyc29y", 10))
		return err
	})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Errorf("a cursor the repository did not issue: %v, want a ValidationError", err)
	}
	if err := h.try(a.scope(), func(ctx context.Context) error {
		_, err := h.Orders.ClientOrders(ctx, page(t, "", 10))
		return err
	}); err == nil {
		t.Error("ClientOrders in a staff scope succeeded")
	}
}

func (h Harness) clientOrder(s appshared.Scope, id shared.OrderID) (apporder.ClientOrderRecord, error) {
	var out apporder.ClientOrderRecord
	err := h.try(s, func(ctx context.Context) error {
		var err error
		out, err = h.Orders.ClientOrder(ctx, id)
		return err
	})
	return out, err
}

func storeClientOrder(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	o, tok := h.place(t, s)
	unclaimed, _ := h.place(t, s)
	ana, bia := h.NewClientAccount(t), h.NewClientAccount(t)
	h.claim(t, s, tok, ana)
	got, err := h.clientOrder(client(ana), o.ID())
	if err != nil {
		t.Fatal(err)
	}
	sameRecord(t, got, h.want(t, s, o.ID()))
	if got, err := h.clientOrder(s.page(), unclaimed.ID()); err != nil || got.ID != unclaimed.ID() {
		t.Errorf("the store page's own order: %v, want it", err)
	}
	for name, c := range map[string]struct {
		scope appshared.Scope
		id    shared.OrderID
	}{
		"another account":        {client(bia), o.ID()},
		"an order in no account": {client(ana), unclaimed.ID()},
		"another store's page":   {other.page(), o.ID()},
		"an unknown order":       {client(ana), shared.OrderID(h.NewID())},
	} {
		if _, err := h.clientOrder(c.scope, c.id); !errors.Is(err, apporder.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
	if _, err := h.clientOrder(s.scope(), o.ID()); err == nil {
		t.Error("ClientOrder in a staff scope succeeded")
	}
}

// storeReach: what the client views join of the store reaches every client
// read, the account's own stores only.
func storeReach(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	pix, err := portal.ParsePixKey("email", "loja@altarpm.com.br", "Alta RPM")
	if err != nil {
		t.Fatal(err)
	}
	h.SetClientStore(t, s.id, apporder.ClientStore{
		LogoKey:       portal.PortalPhotoKey(s.id, portal.SlotLogo, shared.PhotoID(h.NewID())),
		PickupAddress: "Av. Djalma Batista, 100", Pix: pix, WhatsApp: "5592988881111",
	})
	h.SetClientStore(t, other.id, apporder.ClientStore{WhatsApp: "5592988882222"})
	// The store page places orders only with an approved account (ADR
	// 0048), which the client views say (PaysOnline).
	h.ApproveAccount(t, s.id)
	want := h.ClientStore(t, s.id)
	if want.Pix != pix || want.WhatsApp != "5592988881111" || want.LogoKey == "" || want.PickupAddress == "" {
		t.Fatalf("the harness stored %+v", want)
	}
	o, tok := h.place(t, s)
	_, theirs := h.place(t, other)
	ana := h.NewClientAccount(t)
	h.claim(t, s, tok, ana)
	h.claim(t, other, theirs, h.NewClientAccount(t))
	tracked, err := h.tracked(s.page(), tok)
	if err != nil || tracked.Store != want {
		t.Errorf("tracking store = %+v (%v), want %+v", tracked.Store, err, want)
	}
	mine, err := h.clientOrder(client(ana), o.ID())
	if err != nil || mine.Store != want {
		t.Errorf("client order store = %+v (%v), want %+v", mine.Store, err, want)
	}
	list := h.clientPage(t, ana, "", 10)
	if len(list.Items) != 1 || list.Items[0].Store != want {
		t.Errorf("Minhas encomendas = %+v, want the one order with %+v", list.Items, want)
	}
}

// storeStartedUnits counts in-house units started in the window, in the
// store page's store only. The window is today's week: store_started_units
// refuses one that starts more than 8 days back.
func storeStartedUnits(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	// The database's clock, not the suite's epoch: store_started_units
	// refuses a window starting more than 8 days before its current_date,
	// and two days back leaves a margin either way.
	from := today(time.Now()).AddDays(-2)
	for _, st := range []store{s, other} {
		h.insertAs(t, st, func(r *order.Record) {
			r.ReleaseDate, r.ReleasedBy = date(t, "2026-12-01"), st.user
			r.StatusKey = h.status(t, workflow.PhaseSourcing).Key
			it := &r.Lines[0].Items[0]
			it.Status, it.StartedOn = order.ItemInProduction, from.AddDays(1)
		}, withLines(h.looseLine(t, quantity(h.itemSpec(t, catalog.ModeInHouse, "Banco", 3, false), 3))))
	}
	var n int
	err := h.try(s.page(), func(ctx context.Context) error {
		var err error
		n, err = h.Orders.StoreStartedUnits(ctx, from, from.AddDays(7))
		return err
	})
	if err != nil || n != 3 {
		t.Errorf("started units = %d (%v), want the store's 3", n, err)
	}
	for name, c := range map[string]struct {
		scope    appshared.Scope
		from, to shared.CivilDate
	}{
		"a window of 8 days": {s.page(), from, from.AddDays(8)},
		"a staff scope":      {s.scope(), from, from.AddDays(7)},
	} {
		if err := h.try(c.scope, func(ctx context.Context) error {
			_, err := h.Orders.StoreStartedUnits(ctx, c.from, c.to)
			return err
		}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func quantity(it order.ItemSpec, n int) order.ItemSpec {
	it.Snapshot.Quantity = n
	return it
}

// A store page order keeps the typed document and the "not the customer's"
// mark, read back whole in a staff scope; the tracking read says only whether
// it has one (ADR 0042).
func storeDocument(t *testing.T, h Harness) {
	s := h.newStore(t)
	doc := contractDocument(t, "cpf", "529.982.247-25")
	o, tok := h.place(t, s, withDocument(doc, true))
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	if !got.Document.Equal(doc) || !got.DocumentDiffers {
		t.Errorf("stored document = %s, differs %v; want the typed one, marked", got.Document.Masked(), got.DocumentDiffers)
	}
	if tracked, err := h.tracked(s.page(), tok); err != nil || !tracked.HasDocument {
		t.Errorf("tracking an order with a document: %v, %v", tracked.HasDocument, err)
	}
	_, bare := h.place(t, s)
	if tracked, err := h.tracked(s.page(), bare); err != nil || tracked.HasDocument {
		t.Errorf("tracking an order without one: %v, %v", tracked.HasDocument, err)
	}
}
