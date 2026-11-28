package inventory_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewService_NamesTheMissingDependency(t *testing.T) {
	w := newWorld(t)
	for name, mutate := range map[string]func(*appinventory.Deps){
		"Repo": func(d *appinventory.Deps) { d.Repo = nil }, "Catalog": func(d *appinventory.Deps) { d.Catalog = nil },
		"Store": func(d *appinventory.Deps) { d.Store = nil }, "Idempotency": func(d *appinventory.Deps) { d.Idempotency = nil },
		"Tx": func(d *appinventory.Deps) { d.Tx = nil }, "Clock": func(d *appinventory.Deps) { d.Clock = nil },
		"IDs": func(d *appinventory.Deps) { d.IDs = nil },
	} {
		d := w.deps()
		mutate(&d)
		if _, err := appinventory.NewService(d); err == nil {
			t.Errorf("a service without %s was built", name)
		}
	}
}

// call is one use case or surface call as one principal, with the error it
// gave. The permission each needs is what the table checks.
type call struct {
	name string
	run  func(w *world, who shared.Principal, stock appinventory.StockItemView) error
	// allowed lists the roles that may make the call.
	allowed []shared.Role
}

var (
	reads        = []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer}
	adjusters    = []shared.Role{shared.RoleOwner, shared.RoleAdmin}
	orderWriters = []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff}
	buyers       = []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff} // purchase:write or receiving:write
)

func permissionCalls() []call {
	return []call{
		{"Stock", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := w.svc.Stock(w.ctx(who), appinventory.StockFilter{})
			return err
		}, reads},
		{"Movements", func(w *world, who shared.Principal, s appinventory.StockItemView) error {
			_, err := w.svc.Movements(w.ctx(who), s.ID, shared.PageRequest{})
			return err
		}, reads},
		{"Entry", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := w.svc.Entry(w.ctx(who), appinventory.EntryInput{Item: w.luva.ID, Quantity: 1, Idempotency: w.key()})
			return err
		}, adjusters},
		{"Adjust", func(w *world, who shared.Principal, s appinventory.StockItemView) error {
			_, err := w.svc.Adjust(w.ctx(who), appinventory.AdjustInput{ID: s.ID, NewOnHand: 1, Reason: inventory.ReasonLoss, Version: s.Version})
			return err
		}, adjusters},
		{"Count", func(w *world, who shared.Principal, s appinventory.StockItemView) error {
			_, err := w.svc.Count(w.ctx(who), appinventory.CountInput{
				Lines: []appinventory.CountLineInput{{StockItem: s.ID, Counted: 7, Version: s.Version}}, Idempotency: w.key(),
			})
			return err
		}, adjusters},
		{"SetMinimum", func(w *world, who shared.Principal, s appinventory.StockItemView) error {
			three := 3
			_, err := w.svc.SetMinimum(w.ctx(who), appinventory.MinimumInput{ID: s.ID, Minimum: &three, Version: s.Version})
			return err
		}, adjusters},
		{"Today", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := w.svc.Today(w.ctx(who))
			return err
		}, adjusters},
		{"Available", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := within(w, who, func(ctx context.Context) ([]bool, error) {
				return w.svc.Available(ctx, []appinventory.StockRequest{req(shared.OrderItemID(w.id()), w.luva, 1)})
			})
			return err
		}, orderWriters},
		{"Hold", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := within(w, who, func(ctx context.Context) ([]bool, error) { return w.svc.Hold(ctx, shared.OrderID(w.id()), nil) })
			return err
		}, orderWriters},
		{"Consume", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := within(w, who, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, w.svc.Consume(ctx, shared.OrderID(w.id()), nil, "P-0001")
			})
			return err
		}, orderWriters},
		{"WriteOff", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := within(w, who, func(ctx context.Context) (bool, error) {
				return w.svc.WriteOff(ctx, shared.OrderID(w.id()), shared.OrderItemID(w.id()), "", "P-0001")
			})
			return err
		}, orderWriters},
		{"Item", func(w *world, who shared.Principal, s appinventory.StockItemView) error {
			_, err := within(w, who, func(ctx context.Context) (appinventory.PurchasingItem, error) { return w.svc.Item(ctx, s.ID) })
			return err
		}, buyers},
		{"Suggest", func(w *world, who shared.Principal, s appinventory.StockItemView) error {
			_, err := within(w, who, func(ctx context.Context) (int, error) { return w.svc.Suggest(ctx, s.ID) })
			return err
		}, buyers},
		{"Accepts", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := within(w, who, func(ctx context.Context) (bool, error) { return w.svc.Accepts(ctx, w.luva.ID, nil) })
			return err
		}, buyers},
		{"Receive", func(w *world, who shared.Principal, _ appinventory.StockItemView) error {
			_, err := within(w, who, func(ctx context.Context) (shared.StockItemID, error) {
				return w.svc.Receive(ctx, appinventory.ReceiveInput{CatalogItem: w.luva.ID, Quantity: 1, Ref: "C-0001"})
			})
			return err
		}, buyers},
	}
}

func TestInventory_Permissions(t *testing.T) {
	for _, c := range permissionCalls() {
		for _, role := range []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
			t.Run(c.name+"/"+string(role), func(t *testing.T) {
				w := newWorld(t)
				stock := w.entry(w.luva, 5)
				who := map[shared.Role]shared.Principal{
					shared.RoleOwner: w.owner, shared.RoleAdmin: w.admin, shared.RoleStaff: w.staff, shared.RoleViewer: w.viewer,
				}[role]
				err := c.run(w, who, stock)
				allowed := false
				for _, r := range c.allowed {
					allowed = allowed || r == role
				}
				switch {
				case allowed && errors.Is(err, shared.ErrForbidden):
					t.Errorf("%s was refused %s: %v", role, c.name, err)
				case !allowed && !errors.Is(err, shared.ErrForbidden):
					t.Errorf("%s did %s: err = %v, want a refusal", role, c.name, err)
				}
			})
		}
	}
}

func TestInventory_NoCallerIsUnauthenticated(t *testing.T) {
	w := newWorld(t)
	if _, err := w.svc.Stock(context.Background(), appinventory.StockFilter{}); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("Stock without a caller = %v, want unauthenticated", err)
	}
	if _, err := w.svc.Accepts(context.Background(), w.luva.ID, nil); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("Accepts without a caller = %v, want unauthenticated", err)
	}
}

func TestInventory_ClientAccountIsRefused(t *testing.T) {
	w := newWorld(t)
	acct, err := shared.NewClientPrincipal(shared.ClientAccountID(w.id()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Stock(authz.WithPrincipal(context.Background(), acct), appinventory.StockFilter{}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a client account read the stock: %v", err)
	}
}

func TestInventory_DisabledRefuses(t *testing.T) {
	w := newWorld(t)
	stock := w.entry(w.luva, 5)
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.luva, 2))
	w.store.SetStockEnabled(false)
	for _, c := range permissionCalls() {
		switch c.name {
		case "Today", "Available", "Hold", "Consume", "WriteOff", "Suggest", "Accepts":
			continue // not refused: see below
		}
		if err := c.run(w, w.owner, stock); !errors.Is(err, appinventory.ErrStockDisabled) || !errors.Is(err, shared.ErrConflict) {
			t.Errorf("%s with Estoque off = %v, want ErrStockDisabled (a conflict)", c.name, err)
		}
	}
	today, err := w.svc.Today(w.ctx(w.owner))
	if err != nil || len(today.LowStock) != 0 {
		t.Errorf("Today with Estoque off = %+v, %v, want no entries", today, err)
	}
	if ok, err := within(w, w.owner, func(ctx context.Context) (bool, error) { return w.svc.Accepts(ctx, w.luva.ID, nil) }); err != nil || ok {
		t.Errorf("Accepts with Estoque off = %v, %v, want false", ok, err)
	}
	// The reserver and the purchasing facts work: holds that exist must end normally.
	if got := w.available(req(items[0], w.luva, 3)); !got[0] {
		t.Errorf("Available with Estoque off = %v: the own hold of 2 and 3 free should cover 3", got)
	}
	if got := w.hold(order, req(items[0], w.luva, 2)); !got[0] {
		t.Error("Hold with Estoque off refused to keep its own hold")
	}
	if _, err := within(w, w.owner, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.svc.Consume(ctx, order, items, "P-0001")
	}); err != nil {
		t.Errorf("Consume with Estoque off: %v", err)
	}
	// "Repor estoque" reads Item, so it is refused: a restock line already in
	// Compras keeps its own facts.
	if _, err := within(w, w.owner, func(ctx context.Context) (appinventory.PurchasingItem, error) { return w.svc.Item(ctx, stock.ID) }); !errors.Is(err, appinventory.ErrStockDisabled) {
		t.Errorf("Item with Estoque off: %v, want ErrStockDisabled", err)
	}
	if _, err := within(w, w.owner, func(ctx context.Context) (int, error) { return w.svc.Suggest(ctx, stock.ID) }); err != nil {
		t.Errorf("Suggest with Estoque off: %v", err)
	}
}

func TestEntry_CreatesStockItemOnce(t *testing.T) {
	w := newWorld(t)
	a := w.entry(w.camiseta, 3, w.m, w.azul)
	b := w.entry(w.camiseta, 2, w.azul, w.m) // the same choices, in the other order
	if a.ID != b.ID {
		t.Fatalf("two entries of one item and choices made two stock items: %s and %s", a.ID, b.ID)
	}
	if b.OnHand != 5 || b.Available != 5 || b.Reserved != 0 {
		t.Errorf("after 3 + 2 on hand = %d, available = %d, reserved = %d, want 5, 5, 0", b.OnHand, b.Available, b.Reserved)
	}
	other := w.entry(w.camiseta, 1, w.g, w.azul)
	if other.ID == a.ID {
		t.Error("other choices share the stock item")
	}
	if !namedChoices(a.Choices, "Tamanho", "M", "Cor", "Azul") {
		t.Errorf("choices = %+v, want Tamanho M and Cor Azul in the options' order", a.Choices)
	}
	// A choice of an option that does not split the stock leaves it as it is.
	c1 := w.entry(w.capacete, 1, w.m)
	c2 := w.entry(w.capacete, 1, w.m, w.sim)
	if c1.ID != c2.ID {
		t.Error("an engraving choice split the stock")
	}
	moves := w.movements(a.ID)
	if len(moves) != 2 || moves[0].Kind != inventory.MoveEntry || moves[0].Quantity != 2 || moves[0].ByName != "Dona Rita" {
		t.Errorf("movements = %+v, want two entries, the newest of 2 by Dona Rita", moves)
	}
	if moves[0].Day.String() != "2026-12-01" {
		t.Errorf("movement day = %s, want 2026-12-01 in the store's zone", moves[0].Day)
	}
}

func TestEntry_Refusals(t *testing.T) {
	w := newWorld(t)
	archived, notStock, missing := w.luva, w.luva, w.luva
	archived.ID, archived.Archived = shared.ItemID(w.id()), true
	notStock.ID, notStock.Mode = shared.ItemID(w.id()), "to_order"
	missing.ID = shared.ItemID(w.id())
	w.catalog.Put(archived)
	w.catalog.Put(notStock)
	tests := []struct {
		name  string
		in    appinventory.EntryInput
		check func(error) bool
	}{
		{"no key", appinventory.EntryInput{Item: w.luva.ID, Quantity: 1}, func(e error) bool {
			return errors.Is(e, appinventory.ErrIdempotencyKeyRequired) && errors.Is(e, shared.ErrInvalid)
		}},
		{"a choice is missing", appinventory.EntryInput{Item: w.capacete.ID, Quantity: 1}, func(e error) bool { return errors.Is(e, inventory.ErrChoicesMismatch) && isValidation(e, "choices") }},
		{"a choice of another item", appinventory.EntryInput{Item: w.capacete.ID, Choices: []shared.ChoiceID{w.azul}, Quantity: 1}, func(e error) bool { return errors.Is(e, inventory.ErrChoicesMismatch) }},
		{"archived", appinventory.EntryInput{Item: archived.ID, Quantity: 1}, func(e error) bool { return errors.Is(e, inventory.ErrNotStockItem) }},
		{"not of origin Estoque", appinventory.EntryInput{Item: notStock.ID, Quantity: 1}, func(e error) bool { return errors.Is(e, inventory.ErrNotStockItem) }},
		{"unknown item", appinventory.EntryInput{Item: missing.ID, Quantity: 1}, func(e error) bool { return errors.Is(e, shared.ErrNotFound) }},
		{"zero units", appinventory.EntryInput{Item: w.luva.ID, Quantity: 0}, func(e error) bool { return isValidation(e, "quantity") }},
		{"too many units", appinventory.EntryInput{Item: w.luva.ID, Quantity: 10_000}, func(e error) bool { return isValidation(e, "quantity") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name != "no key" {
				tt.in.Idempotency = w.key()
			}
			if _, err := w.svc.Entry(w.ctx(w.owner), tt.in); err == nil || !tt.check(err) {
				t.Errorf("Entry = %v", err)
			}
		})
	}
	// A refused entry leaves no stock item behind, not even the one it was creating.
	if v, err := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{}); err != nil || len(v.Items)+len(v.Revise) != 0 {
		t.Errorf("stock after refused entries = %+v, %v, want nothing", v, err)
	}
}

func TestEntry_Replay(t *testing.T) {
	w := newWorld(t)
	k := w.key()
	in := appinventory.EntryInput{Item: w.luva.ID, Quantity: 4, Idempotency: k}
	first, err := w.svc.Entry(w.ctx(w.owner), in)
	if err != nil {
		t.Fatal(err)
	}
	// Something changes the stock between the call and its retry.
	if _, err := w.svc.Adjust(w.ctx(w.owner), appinventory.AdjustInput{ID: first.ID, NewOnHand: 9, Reason: inventory.ReasonCorrection, Version: first.Version}); err != nil {
		t.Fatal(err)
	}
	again, err := w.svc.Entry(w.ctx(w.admin), in)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if again.ID != first.ID || again.OnHand != 9 {
		t.Errorf("replay = %+v, want the same stock item as it is now (9 on hand)", again)
	}
	if n := len(w.movements(first.ID)); n != 2 {
		t.Errorf("movements = %d, want the entry and the adjustment only: the replay adds nothing", n)
	}
	other := in
	other.Idempotency.RequestHash = [32]byte{99}
	if _, err := w.svc.Entry(w.ctx(w.owner), other); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("the same key with another request = %v, want ErrIdempotencyKeyReused", err)
	}
}

func TestEntry_ReplayAfterLosingPermission(t *testing.T) {
	w := newWorld(t)
	in := appinventory.EntryInput{Item: w.luva.ID, Quantity: 4, Idempotency: w.key()}
	if _, err := w.svc.Entry(w.ctx(w.admin), in); err != nil {
		t.Fatal(err)
	}
	// The same user, now a Funcionário, retries: the permission is checked before the key.
	demoted, err := shared.NewBackofficePrincipal(w.admin.UserID(), w.tenant, shared.RoleStaff)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Entry(w.ctx(demoted), in); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("replay after losing inventory:adjust = %v, want a refusal", err)
	}
}

func TestEntry_ReplayOfAnotherResource(t *testing.T) {
	w := newWorld(t)
	for _, resource := range []string{"not-an-id", shared.StockItemID(w.id()).String()} {
		k := w.key()
		if err := w.tx.WithinTx(w.ctx(w.owner), func(ctx context.Context) error {
			return w.idem.Remember(ctx, k, resource, time.Hour)
		}); err != nil {
			t.Fatal(err)
		}
		in := appinventory.EntryInput{Item: w.luva.ID, Quantity: 1, Idempotency: k}
		if _, err := w.svc.Entry(w.ctx(w.owner), in); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
			t.Errorf("a key that made %q = %v, want ErrIdempotencyKeyReused", resource, err)
		}
	}
}

func TestAdjust_BelowReserved(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 5)
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.luva, 3))
	s = w.view(s.ID)
	if s.Reserved != 3 || s.Available != 2 {
		t.Fatalf("after a hold of 3: reserved = %d, available = %d", s.Reserved, s.Available)
	}
	_, err := w.svc.Adjust(w.ctx(w.owner), appinventory.AdjustInput{ID: s.ID, NewOnHand: 2, Reason: inventory.ReasonLoss, Version: s.Version})
	if !isValidation(err, "onHand") {
		t.Fatalf("Adjust below the reserved = %v, want a validation error on onHand", err)
	}
	var v *shared.ValidationError
	if errors.As(err, &v) && v.Fields[0].Message != "A quantidade não pode ficar abaixo do reservado (3)." {
		t.Errorf("message = %q", v.Fields[0].Message)
	}
	got, err := w.svc.Adjust(w.ctx(w.admin), appinventory.AdjustInput{ID: s.ID, NewOnHand: 3, Reason: inventory.ReasonDamage, Note: "caiu", Version: s.Version})
	if err != nil {
		t.Fatalf("Adjust to exactly the reserved: %v", err)
	}
	if got.OnHand != 3 || got.Available != 0 || got.Version == s.Version {
		t.Errorf("after the adjustment = %+v", got)
	}
	moves := w.movements(s.ID)
	if m := moves[0]; m.Kind != inventory.MoveAdjustment || m.Quantity != -2 || m.Reason != inventory.ReasonDamage || m.Note != "caiu" || m.ByName != "Seu Jorge" {
		t.Errorf("movement = %+v, want an adjustment of -2, damage, by Seu Jorge", m)
	}
}

func TestAdjust_Refusals(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 5)
	ctx := w.ctx(w.owner)
	if _, err := w.svc.Adjust(ctx, appinventory.AdjustInput{ID: s.ID, NewOnHand: 4, Reason: inventory.ReasonLoss, Version: s.Version + 1}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale version = %v, want a version conflict", err)
	}
	if _, err := w.svc.Adjust(ctx, appinventory.AdjustInput{ID: s.ID, NewOnHand: 5, Reason: inventory.ReasonLoss, Version: s.Version}); !isValidation(err, "onHand") {
		t.Errorf("the same quantity = %v", err)
	}
	if _, err := w.svc.Adjust(ctx, appinventory.AdjustInput{ID: s.ID, NewOnHand: 4, Version: s.Version}); !isValidation(err, "reason") {
		t.Errorf("no reason = %v", err)
	}
	if _, err := w.svc.Adjust(ctx, appinventory.AdjustInput{ID: shared.StockItemID(w.id()), NewOnHand: 4, Reason: inventory.ReasonLoss}); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("an unknown stock item = %v", err)
	}
	// One adjustment, then the same call again: the retry is a conflict, never a second adjustment.
	in := appinventory.AdjustInput{ID: s.ID, NewOnHand: 4, Reason: inventory.ReasonLoss, Version: s.Version}
	if _, err := w.svc.Adjust(ctx, in); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Adjust(ctx, in); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a retry = %v, want a version conflict", err)
	}
}

func TestSetMinimum(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 5)
	ctx := w.ctx(w.admin)
	three := 3
	got, err := w.svc.SetMinimum(ctx, appinventory.MinimumInput{ID: s.ID, Minimum: &three, Version: s.Version})
	if err != nil || got.Minimum == nil || *got.Minimum != 3 || got.Low || got.Version == s.Version {
		t.Fatalf("SetMinimum = %+v, %v", got, err)
	}
	if _, err := w.svc.SetMinimum(ctx, appinventory.MinimumInput{ID: s.ID, Minimum: &three, Version: s.Version}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale version = %v", err)
	}
	huge := 2_000_000
	if _, err := w.svc.SetMinimum(ctx, appinventory.MinimumInput{ID: s.ID, Minimum: &huge, Version: got.Version}); !isValidation(err, "minQuantity") {
		t.Errorf("a huge minimum = %v", err)
	}
	cleared, err := w.svc.SetMinimum(ctx, appinventory.MinimumInput{ID: s.ID, Version: got.Version})
	if err != nil || cleared.Minimum != nil {
		t.Errorf("clearing the minimum = %+v, %v", cleared, err)
	}
	if _, err := w.svc.SetMinimum(ctx, appinventory.MinimumInput{ID: shared.StockItemID(w.id()), Minimum: &three}); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("an unknown stock item = %v", err)
	}
}

func TestMovements_PagedNewestFirst(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 1)
	for range 4 {
		w.clock.Advance(1_000_000_000)
		w.entry(w.luva, 1)
	}
	p, err := shared.NewPageRequest("", 2)
	if err != nil {
		t.Fatal(err)
	}
	first, err := w.svc.Movements(w.ctx(w.viewer), s.ID, p)
	if err != nil || len(first.Items) != 2 || !first.HasMore() {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	if !first.Items[0].At.After(first.Items[1].At) {
		t.Error("the page is not newest first")
	}
	if all := w.movements(s.ID); len(all) != 5 {
		t.Errorf("all pages = %d movements, want 5", len(all))
	}
	bad, _ := shared.NewPageRequest("garbage", 2)
	if _, err := w.svc.Movements(w.ctx(w.owner), s.ID, bad); !isValidation(err, "cursor") {
		t.Errorf("a cursor nobody issued = %v", err)
	}
	if _, err := w.svc.Movements(w.ctx(w.owner), shared.StockItemID(w.id()), shared.PageRequest{}); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("an unknown stock item = %v", err)
	}
}

func TestInventory_OtherStoreSeesNothing(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 5)
	other := w.principalOfAnotherStore(shared.RoleOwner)
	if v, err := w.svc.Stock(w.ctx(other), appinventory.StockFilter{}); err != nil || len(v.Items) != 0 {
		t.Errorf("another store's Stock = %+v, %v", v, err)
	}
	if _, err := w.svc.Movements(w.ctx(other), s.ID, shared.PageRequest{}); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("another store's Movements = %v", err)
	}
	if _, err := w.svc.Adjust(w.ctx(other), appinventory.AdjustInput{ID: s.ID, NewOnHand: 1, Reason: inventory.ReasonLoss, Version: s.Version}); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("another store's Adjust = %v", err)
	}
	if got := w.view(s.ID); got.OnHand != 5 {
		t.Errorf("the stock changed to %d", got.OnHand)
	}
}

func TestInventory_StoreFailuresSurface(t *testing.T) {
	w := newWorld(t)
	boom := errors.New("boom")
	w.repo.Fail(boom)
	if _, err := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{}); !errors.Is(err, boom) {
		t.Errorf("Stock with a failing repository = %v", err)
	}
	w.repo.Fail(nil)
	w.catalog.Fail(boom)
	if _, err := w.svc.Entry(w.ctx(w.owner), appinventory.EntryInput{Item: w.luva.ID, Quantity: 1, Idempotency: w.key()}); !errors.Is(err, boom) {
		t.Errorf("Entry with a failing catalog = %v", err)
	}
	w.catalog.Fail(nil)
	if _, err := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{}); err != nil {
		t.Errorf("Stock after healing = %v", err)
	}
}

func TestInventory_OutsideATransactionIsRefused(t *testing.T) {
	w := newWorld(t)
	_, err := w.svc.Available(w.ctx(w.owner), []appinventory.StockRequest{req(shared.OrderItemID(w.id()), w.luva, 1)})
	if !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("the reserver outside a transaction = %v, want ErrNoTransaction", err)
	}
}

// namedChoices reports whether choices are exactly two, in order, with the
// given option names and labels and with their option and choice ids set.
func namedChoices(choices []appinventory.ChoiceView, name1, label1, name2, label2 string) bool {
	if len(choices) != 2 {
		return false
	}
	for i, want := range [][2]string{{name1, label1}, {name2, label2}} {
		c := choices[i]
		if c.Name != want[0] || c.Label != want[1] || c.Option.IsZero() || c.Choice.IsZero() {
			return false
		}
	}
	return true
}
