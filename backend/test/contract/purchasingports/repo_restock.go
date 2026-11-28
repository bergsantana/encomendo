package purchasingports

import (
	"context"
	"errors"
	"testing"

	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var restockCases = []repoCase{
	{"a pending restock line is stored whole with the supplier's cost, and read back", restockStored},
	{"a second pending line for a stock item is refused, until the first is removed", restockOnePending},
	{"a pending line's quantity changes, to at most 9999, and nothing else of it", restockQuantityWhilePending},
	{"a removed line is cancelled, never deleted, and closed to every change", restockRemoved},
	{"a sent restock line moves onto the supplier order, with its cost, among order lines", restockSent},
	{"a restock line already sent, removed or of another supplier cannot be sent", restockSendRefused},
	{"a sent restock line is received on its supplier order like any line", restockReceivedOnOrder},
	{"a pending restock line is received at the counter and then belongs to a receipt", restockReceivedAtCounter},
	{"an order's line is no restock line, and another store sees none", restockIsolation},
}

// restockWorld is a store with a supplier and a stock item bought from it
// at 3.500 cents.
type restockWorld struct {
	world
	stock StockSeed
}

func (h RepositoryHarness) restockWorld(t *testing.T) restockWorld {
	t.Helper()
	w := h.world(t)
	return restockWorld{world: w, stock: h.NewStockItem(t, w.s.Tenant, w.supplier, ptr(int64(3500)))}
}

// newRestock builds a pending line of the stock item.
func (h RepositoryHarness) newRestock(t *testing.T, w restockWorld, qty int) purchasing.Line {
	t.Helper()
	return h.newRestockOf(t, w.stock, w.supplier, qty)
}

func (h RepositoryHarness) newRestockOf(t *testing.T, stock StockSeed, supplier shared.SupplierID, qty int) purchasing.Line {
	t.Helper()
	l, err := purchasing.NewRestockLine(purchasing.RestockSpec{
		ID: shared.PurchaseLineID(h.NewID()), Supplier: supplier,
		Item: purchasing.Item{
			StockItem: stock.Item, CatalogItem: stock.Catalog, Name: "Dobradiça", Quantity: qty,
			Choices: []purchasing.Choice{{Option: shared.OptionID(h.NewID()), ChoiceID: shared.ChoiceID(h.NewID()), Name: "Tamanho", Label: "M"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func (h RepositoryHarness) addRestock(s Store, l purchasing.Line) error {
	return h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.InsertRestockLine(ctx, s.Tenant, l) })
}

func (h RepositoryHarness) mustAddRestock(t *testing.T, s Store, l purchasing.Line) {
	t.Helper()
	if err := h.addRestock(s, l); err != nil {
		t.Fatal(err)
	}
}

func (h RepositoryHarness) restockOf(t *testing.T, s Store, id shared.PurchaseLineID) apppurchasing.StoredLine {
	t.Helper()
	var out apppurchasing.StoredLine
	h.in(t, s, func(ctx context.Context) error {
		var err error
		out, err = h.Repo.RestockLine(ctx, s.Tenant, id)
		return err
	})
	return out
}

func (h RepositoryHarness) pending(t *testing.T, s Store) []apppurchasing.StoredLine {
	t.Helper()
	var out []apppurchasing.StoredLine
	h.in(t, s, func(ctx context.Context) error {
		var err error
		out, err = h.Repo.PendingRestockLines(ctx, s.Tenant)
		return err
	})
	return out
}

func (h RepositoryHarness) updateRestock(s Store, l purchasing.Line) error {
	return h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.UpdateRestockLine(ctx, s.Tenant, l) })
}

func restockStored(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	first := h.newRestock(t, w, 12)
	h.mustAddRestock(t, w.s, first)
	other := h.NewStockItem(t, w.s.Tenant, w.supplier, nil)
	second := h.newRestockOf(t, other, w.supplier, 9999)
	h.mustAddRestock(t, w.s, second)

	want := first.Record()
	want.Cost = ptr(brl(t, 3500))
	got := h.restockOf(t, w.s, first.ID())
	sameRecord(t, "stored restock line", got.LineRecord, want)
	if got.Number != 0 || got.SupplierName != "" || !got.SentAt.IsZero() {
		t.Errorf("a pending line has supplier order facts: %+v", got)
	}
	if noCost := h.restockOf(t, w.s, second.ID()); noCost.Cost != nil || noCost.Item.Quantity != 9999 {
		t.Errorf("line of a supplier item with no cost = %+v, want no cost and quantity 9999", noCost)
	}
	var ids []shared.PurchaseLineID
	for _, l := range h.pending(t, w.s) {
		ids = append(ids, l.ID)
	}
	if len(ids) != 2 || ids[0] != first.ID() || ids[1] != second.ID() {
		t.Errorf("pending lines = %v, want the two oldest first", ids)
	}
	if err := h.addRestock(w.s, first); !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a taken line id: err = %v, want a conflict", err)
	}
}

func restockOnePending(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	first := h.newRestock(t, w, 3)
	h.mustAddRestock(t, w.s, first)
	second := h.newRestock(t, w, 5)
	err := h.addRestock(w.s, second)
	if !errors.Is(err, apppurchasing.ErrRestockPending) || !errors.Is(err, shared.ErrConflict) {
		t.Fatalf("a second pending line: err = %v, want ErrRestockPending", err)
	}
	if got := h.pending(t, w.s); len(got) != 1 || got[0].ID != first.ID() {
		t.Errorf("pending after the refusal = %d lines, want only the first", len(got))
	}
	removed, err := purchasing.RemovePending(first)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.updateRestock(w.s, removed); err != nil {
		t.Fatal(err)
	}
	h.mustAddRestock(t, w.s, second)
	// Another store has pending lines of its own.
	other := h.restockWorld(t)
	h.mustAddRestock(t, other.s, h.newRestock(t, other, 1))
}

func restockQuantityWhilePending(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	l := h.newRestock(t, w, 4)
	h.mustAddRestock(t, w.s, l)
	more, err := purchasing.AddToPending(l, 6)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.updateRestock(w.s, more); err != nil {
		t.Fatal(err)
	}
	got := h.restockOf(t, w.s, l.ID())
	want := more.Record()
	want.Cost = ptr(brl(t, 3500))
	sameRecord(t, "line with more units", got.LineRecord, want)
	if got.Item.Quantity != 10 || got.Status != purchasing.LinePending {
		t.Errorf("after adding 6 to 4: quantity %d, status %s, want 10 pending", got.Item.Quantity, got.Status)
	}
	if err := h.updateRestock(w.s, restored(t, unknownRestock(h, w))); !errors.Is(err, purchasing.ErrLineNotFound) {
		t.Errorf("an unknown line: err = %v, want ErrLineNotFound", err)
	}
}

// unknownRestock is a pending line nothing stored.
func unknownRestock(h RepositoryHarness, w restockWorld) purchasing.LineRecord {
	return purchasing.LineRecord{
		ID: shared.PurchaseLineID(h.NewID()), Supplier: w.supplier, Status: purchasing.LinePending,
		Item: purchasing.Item{StockItem: w.stock.Item, CatalogItem: w.stock.Catalog, Name: "Dobradiça", Quantity: 1},
	}
}

// restored rebuilds a stored line, as the app layer does.
func restored(t *testing.T, r purchasing.LineRecord) purchasing.Line {
	t.Helper()
	l, err := purchasing.RestoreLine(r)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func restockRemoved(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	l := h.newRestock(t, w, 2)
	h.mustAddRestock(t, w.s, l)
	removed, err := purchasing.RemovePending(l)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.updateRestock(w.s, removed); err != nil {
		t.Fatal(err)
	}
	got := h.restockOf(t, w.s, l.ID())
	if got.Status != purchasing.LineCancelled || got.CancelReason != purchasing.CancelRemoved {
		t.Errorf("removed line = %s %s, want cancelled, removed", got.Status, got.CancelReason)
	}
	if n := len(h.pending(t, w.s)); n != 0 {
		t.Errorf("%d pending lines after the removal, want none", n)
	}
	more := restored(t, h.restockOf(t, w.s, l.ID()).LineRecord)
	if err := h.updateRestock(w.s, more); !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("a change to a removed line: err = %v, want ErrLineClosed", err)
	}
}

func restockSent(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	b := h.item(t, w.world)
	l := h.newRestock(t, w, 8)
	h.mustAddRestock(t, w.s, l)
	var so *purchasing.SupplierOrder
	h.in(t, w.s, func(ctx context.Context) error {
		n, err := h.Repo.NextNumber(ctx, w.s.Tenant)
		if err != nil {
			return err
		}
		so, err = purchasing.Send(purchasing.SendSpec{
			Tenant: w.s.Tenant, ID: shared.SupplierOrderID(h.NewID()), Number: n, Supplier: w.supplier,
			SupplierName: "Couros Paulista", SupplierPhone: "5511987654321", By: h.principal(t, w.s), Now: epoch,
			Lines: []purchasing.LineSpec{
				{ID: l.ID(), Item: l.Item(), Pending: true},
				{ID: shared.PurchaseLineID(h.NewID()), Item: b.item("Banco de couro", 2)},
			},
		})
		if err != nil {
			return err
		}
		return h.Repo.InsertSupplierOrder(ctx, so, sentText, sentURL)
	})
	got := h.stored(t, w.s, so.ID())
	if len(got.Lines) != 2 || got.Lines[0].ID != l.ID() || got.Lines[0].Status != purchasing.LineSent ||
		got.Lines[0].SupplierOrder != so.ID() || got.Lines[0].Item.StockItem != w.stock.Item || got.Lines[0].Item.Quantity != 8 {
		t.Fatalf("stored lines = %+v, want the restock line first, sent, on the supplier order", got.Lines)
	}
	if c := got.Lines[0].Cost; c == nil || *c != brl(t, 3500) {
		t.Errorf("restock line cost on the order = %v, want the cost copied when it was added", c)
	}
	if c := got.Lines[1].Cost; c == nil || *c != brl(t, 4000) {
		t.Errorf("order line cost = %v, want the order's", c)
	}
	if n := len(h.pending(t, w.s)); n != 0 {
		t.Errorf("%d pending lines after the send, want none", n)
	}
	read := h.restockOf(t, w.s, l.ID())
	if read.Number != so.Number() || read.Status != purchasing.LineSent || read.SupplierName != "Couros Paulista" {
		t.Errorf("RestockLine after the send = %+v, want sent on its supplier order's facts", read)
	}
	if open := h.openLines(t, w.s); len(open) != 2 {
		t.Errorf("open lines = %d, want both lines of the order", len(open))
	}
	if err := h.updateRestock(w.s, restored(t, read.LineRecord)); !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("an update of a sent restock line: err = %v, want ErrLineClosed (its quantity never changes)", err)
	}
}

func restockSendRefused(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	send := func(supplier shared.SupplierID, ls ...purchasing.Line) error {
		return h.try(w.s.Scope(), func(ctx context.Context) error {
			n, err := h.Repo.NextNumber(ctx, w.s.Tenant)
			if err != nil {
				return err
			}
			specs := make([]purchasing.LineSpec, len(ls))
			for i, l := range ls {
				specs[i] = purchasing.LineSpec{ID: l.ID(), Item: l.Item(), Pending: true}
			}
			so, err := purchasing.Send(purchasing.SendSpec{
				Tenant: w.s.Tenant, ID: shared.SupplierOrderID(h.NewID()), Number: n, Supplier: supplier,
				SupplierName: "Fornecedor", SupplierPhone: "5511987654321", By: h.principal(t, w.s), Now: epoch, Lines: specs,
			})
			if err != nil {
				return err
			}
			return h.Repo.InsertSupplierOrder(ctx, so, sentText, sentURL)
		})
	}
	l := h.newRestock(t, w, 1)
	h.mustAddRestock(t, w.s, l)
	if err := send(w.supplier, l); err != nil {
		t.Fatal(err)
	}
	if err := send(w.supplier, l); !errors.Is(err, apppurchasing.ErrOpenLine) {
		t.Errorf("sending a line already sent: err = %v, want ErrOpenLine", err)
	}

	removed := h.newRestockOf(t, h.NewStockItem(t, w.s.Tenant, w.supplier, nil), w.supplier, 1)
	h.mustAddRestock(t, w.s, removed)
	gone, err := purchasing.RemovePending(removed)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.updateRestock(w.s, gone); err != nil {
		t.Fatal(err)
	}
	if err := send(w.supplier, removed); !errors.Is(err, apppurchasing.ErrOpenLine) {
		t.Errorf("sending a removed line: err = %v, want ErrOpenLine", err)
	}

	theirs := h.newRestockOf(t, h.NewStockItem(t, w.s.Tenant, w.supplier, nil), w.supplier, 1)
	h.mustAddRestock(t, w.s, theirs)
	if err := send(h.NewSupplier(t, w.s.Tenant), theirs); err == nil {
		t.Error("sending a line to a supplier it is not bought from succeeded")
	}
	if got := h.pending(t, w.s); len(got) != 1 || got[0].ID != theirs.ID() {
		t.Errorf("pending after the refusals = %d lines, want the untouched one", len(got))
	}
}

func restockReceivedOnOrder(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	l := h.newRestock(t, w, 5)
	h.mustAddRestock(t, w.s, l)
	var so *purchasing.SupplierOrder
	h.in(t, w.s, func(ctx context.Context) error {
		n, err := h.Repo.NextNumber(ctx, w.s.Tenant)
		if err != nil {
			return err
		}
		if so, err = purchasing.Send(purchasing.SendSpec{
			Tenant: w.s.Tenant, ID: shared.SupplierOrderID(h.NewID()), Number: n, Supplier: w.supplier,
			SupplierName: "Couros Paulista", SupplierPhone: "5511987654321", By: h.principal(t, w.s), Now: epoch,
			Lines: []purchasing.LineSpec{{ID: l.ID(), Item: l.Item(), Pending: true}},
		}); err != nil {
			return err
		}
		return h.Repo.InsertSupplierOrder(ctx, so, sentText, sentURL)
	})
	loaded := h.restore(t, w.s, so.ID())
	got, err := loaded.Receive(l.ID(), purchasing.CheckOK, "", today())
	if err != nil || !got.Restock() || got.Status() != purchasing.LineReceived {
		t.Fatalf("Receive = %+v, %v, want the restock line received", got, err)
	}
	h.mustUpdate(t, w.s, loaded)
	read := h.stored(t, w.s, so.ID())
	if read.Lines[0].Status != purchasing.LineReceived || read.Lines[0].ReceivedOn != today() || read.Lines[0].Item.Quantity != 5 {
		t.Errorf("stored line = %+v, want received today with 5 units", read.Lines[0])
	}
	if sameOrder, err := h.orderOfLine(w.s, l.ID()); err != nil || sameOrder != so.ID() {
		t.Errorf("SupplierOrderOfLine = %v, %v, want the supplier order", sameOrder, err)
	}
}

func (h RepositoryHarness) orderOfLine(s Store, line shared.PurchaseLineID) (shared.SupplierOrderID, error) {
	var id shared.SupplierOrderID
	err := h.try(s.Scope(), func(ctx context.Context) error {
		rec, err := h.Repo.SupplierOrderOfLine(ctx, s.Tenant, line)
		id = rec.ID
		return err
	})
	return id, err
}

func restockReceivedAtCounter(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	l := h.newRestock(t, w, 7)
	h.mustAddRestock(t, w.s, l)
	if _, err := h.orderOfLine(w.s, l.ID()); !errors.Is(err, purchasing.ErrLineNotFound) {
		t.Errorf("SupplierOrderOfLine of a pending line: err = %v, want ErrLineNotFound", err)
	}
	got, err := purchasing.ReceiveAtCounter(l, purchasing.CheckDefective, "Quebrada", today())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.updateRestock(w.s, got); err != nil {
		t.Fatal(err)
	}
	read := h.restockOf(t, w.s, l.ID())
	if read.Status != purchasing.LineDefective || read.CheckNote != "Quebrada" || read.ReceivedOn != today() || !read.SupplierOrder.IsZero() {
		t.Errorf("counter-received restock line = %+v, want defective, noted, received today, on no order", read)
	}
	if n := len(h.pending(t, w.s)); n != 0 {
		t.Errorf("%d pending lines after the receipt, want none", n)
	}
	receipt, err := purchasing.NewReceipt(purchasing.ReceiptSpec{
		Tenant: w.s.Tenant, ID: shared.ReceiptID(h.NewID()), By: h.principal(t, w.s), Now: epoch,
		Entries: []purchasing.ReceiptEntry{{Line: l.ID(), Check: purchasing.CheckDefective, Note: "Quebrada"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.in(t, w.s, func(ctx context.Context) error { return h.Repo.InsertReceipt(ctx, receipt) })
	var stored apppurchasing.StoredReceipt
	h.in(t, w.s, func(ctx context.Context) error {
		var err error
		stored, err = h.Repo.Receipt(ctx, w.s.Tenant, receipt.ID())
		return err
	})
	if len(stored.Lines) != 1 || stored.Lines[0].ID != l.ID() || !stored.Lines[0].Item.Restock() {
		t.Errorf("stored receipt lines = %+v, want the restock line", stored.Lines)
	}
	// The defect is bought again on a new pending line of the same stock item.
	h.mustAddRestock(t, w.s, h.newRestock(t, w, 7))
}

func restockIsolation(t *testing.T, h RepositoryHarness) {
	w := h.restockWorld(t)
	l := h.newRestock(t, w, 2)
	h.mustAddRestock(t, w.s, l)
	b := h.item(t, w.world)
	other := h.NewStore(t)
	h.in(t, w.s, func(ctx context.Context) error {
		if _, err := h.Repo.RestockLine(ctx, w.s.Tenant, shared.PurchaseLineID(b.Item)); !errors.Is(err, purchasing.ErrLineNotFound) {
			t.Errorf("RestockLine of an unknown id: err = %v, want ErrLineNotFound", err)
		}
		return nil
	})
	h.in(t, other, func(ctx context.Context) error {
		if _, err := h.Repo.RestockLine(ctx, other.Tenant, l.ID()); !errors.Is(err, purchasing.ErrLineNotFound) {
			t.Errorf("another store read a restock line: err = %v", err)
		}
		if got, err := h.Repo.PendingRestockLines(ctx, other.Tenant); err != nil || len(got) != 0 {
			t.Errorf("PendingRestockLines of another store = %d, %v, want none", len(got), err)
		}
		if err := h.Repo.UpdateRestockLine(ctx, other.Tenant, l); !errors.Is(err, purchasing.ErrLineNotFound) {
			t.Errorf("another store updated a restock line: err = %v", err)
		}
		return nil
	})
	// A stock item of another store is refused: the composite key.
	theirSupplier := h.NewSupplier(t, other.Tenant)
	foreign := h.newRestockOf(t, h.NewStockItem(t, other.Tenant, theirSupplier, nil), theirSupplier, 1)
	if err := h.addRestock(w.s, foreign); err == nil {
		t.Error("a restock line of another store's stock item was stored")
	}
}
