package catalog

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrNotOnStore means a line of a store page order names an item or kit the
// store page does not offer: not published, archived, another store's or
// unknown, or a swap to an alternative that is not offered (ADR 0027). It
// matches shared.ErrNotFound (404 not_on_store). The error that carries the
// line is *NotOnStoreError.
var ErrNotOnStore = fmt.Errorf("catalog: not on the store page: %w", shared.ErrNotFound)

// NotOnStoreError is ErrNotOnStore with the index of the line it is about,
// so the API names lines[i] in the problem. Its message says nothing of why
// the line is refused, so a client learns no more about an unpublished or
// another store's item than that it is not offered.
type NotOnStoreError struct {
	// Line is the index in the lines the caller sent.
	Line int
}

// Error names the line.
func (e *NotOnStoreError) Error() string {
	return fmt.Sprintf("%v: line %d", ErrNotOnStore, e.Line)
}

// Unwrap makes errors.Is(err, ErrNotOnStore) true.
func (e *NotOnStoreError) Unwrap() error { return ErrNotOnStore }

// Field is the path of the refused line, such as "lines[2]".
func (e *NotOnStoreError) Field() string { return fmt.Sprintf("lines[%d]", e.Line) }

// storeSource is what one StoreLines call read: the store's published kits
// and the public facts of every item its lines can touch.
type storeSource struct {
	kits  map[shared.KitID]*catalog.Kit
	facts map[shared.ItemID]ItemFacts
}

// StoreLines resolves the lines of a store page order against the catalog:
// the same prices, days, option snapshots and kit swap pricing as
// OrderLines, for a client. It needs a store page scope (authz.RequireStore;
// staff preview the page through the admin routes), so it refuses a staff
// or system caller with authz.ErrNotStore.
//
// Product rule: the store page never reads or sends an internal field
// (docs/product/design-document.md, System rules). The result leaves
// MainSupplier, BackupSupplier and Cost empty, takes each item's days from
// the stored ready days, and is built from Items.PublicFacts and
// Kits.Published, which never read a staff-only table. Sourcing gives the
// staff side to order:write callers afterwards.
//
// A line naming an item or kit that is not published, is archived or is
// unknown, or a swap to an alternative that is not published, is a
// *NotOnStoreError carrying the line index (it matches ErrNotOnStore). The
// other errors are those of OrderLines: *shared.ValidationError for the line
// shape, a quantity, the options and an item or kit on request (ADR 0037),
// and the kit swap errors.
func (s *Service) StoreLines(ctx context.Context, reqs []OrderLineRequest) ([]OrderLine, error) {
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return nil, err
	}
	var out []OrderLine
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		src, err := s.readStoreSource(ctx, caller.Tenant, reqs)
		if err != nil {
			return err
		}
		out = make([]OrderLine, 0, len(reqs))
		for i, r := range reqs {
			line, err := src.line(i, r)
			if err != nil {
				return err
			}
			out = append(out, line)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// readStoreSource reads the published kits when a line needs one, then the
// public facts of the loose items, the kits' items and their alternatives,
// each once.
func (s *Service) readStoreSource(ctx context.Context, tenant shared.TenantID, reqs []OrderLineRequest) (storeSource, error) {
	src := storeSource{kits: map[shared.KitID]*catalog.Kit{}}
	var ids []shared.ItemID
	wantsKit := slices.ContainsFunc(reqs, func(r OrderLineRequest) bool { return !r.Kit.IsZero() })
	if wantsKit {
		published, err := s.kits.Published(ctx, tenant)
		if err != nil {
			return storeSource{}, fmt.Errorf("list published kits: %w", err)
		}
		for _, k := range published {
			src.kits[k.ID()] = k
		}
	}
	for _, r := range reqs {
		ids = append(ids, r.Item)
		if k, ok := src.kits[r.Kit]; ok {
			ids = append(ids, kitItemIDs(k)...)
		}
	}
	ids = distinctItemIDs(ids)
	if len(ids) == 0 {
		return src, nil
	}
	list, err := s.items.PublicFacts(ctx, tenant, ids)
	if err != nil {
		return storeSource{}, fmt.Errorf("read public item facts: %w", err)
	}
	src.facts = make(map[shared.ItemID]ItemFacts, len(list))
	for _, f := range list {
		src.facts[f.ID] = f
	}
	return src, nil
}

// kitItemIDs lists a kit's members and their alternatives.
func kitItemIDs(k *catalog.Kit) []shared.ItemID {
	var ids []shared.ItemID
	for _, ki := range k.Items() {
		ids = append(ids, ki.Item)
		ids = append(ids, ki.Alternatives...)
	}
	return ids
}

// distinctItemIDs drops the zero id and repeats, keeping the first order.
func distinctItemIDs(ids []shared.ItemID) []shared.ItemID {
	seen := make(map[shared.ItemID]bool, len(ids))
	out := make([]shared.ItemID, 0, len(ids))
	for _, id := range ids {
		if !id.IsZero() && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// line resolves line i, which names either a kit or a loose item.
func (src storeSource) line(i int, r OrderLineRequest) (OrderLine, error) {
	path := fmt.Sprintf("lines[%d]", i)
	switch {
	case !r.Kit.IsZero() && r.Item.IsZero():
		return src.kitLine(i, path, r)
	case r.Kit.IsZero() && !r.Item.IsZero():
		return src.looseLine(i, path, r)
	}
	return OrderLine{}, fieldErr(path, msgLineKitOrItem)
}

// offered returns the facts of a loose item or an alternative when the store
// page offers it: published and not archived.
func (src storeSource) offered(id shared.ItemID) (ItemFacts, bool) {
	f, ok := src.facts[id]
	return f, ok && f.Published && !f.Facts.Archived
}

func (src storeSource) looseLine(i int, path string, r OrderLineRequest) (OrderLine, error) {
	if len(r.Swaps) > 0 {
		return OrderLine{}, fieldErr(path+".swaps", msgLineSwaps)
	}
	if r.Quantity < 1 || r.Quantity > maxLineQuantity {
		return OrderLine{}, fieldErr(path+".quantity", msgLineQuantity)
	}
	f, ok := src.offered(r.Item)
	if !ok {
		return OrderLine{}, &NotOnStoreError{Line: i}
	}
	item, err := storeOrderItem(path, f, r.Quantity, r.Options)
	if err != nil {
		return OrderLine{}, err
	}
	if err := unknownChoices(path, r.Options, []OrderItem{item}); err != nil {
		return OrderLine{}, err
	}
	price, err := catalog.PriceWithOptions(item.UnitPrice, extras(item.Options), r.Quantity)
	if err != nil {
		return OrderLine{}, err
	}
	return OrderLine{Price: price, Items: []OrderItem{item}, AsksDeposit: f.Facts.AsksDeposit}, nil
}

func (src storeSource) kitLine(i int, path string, r OrderLineRequest) (OrderLine, error) {
	k, ok := src.kits[r.Kit]
	if !ok {
		return OrderLine{}, &NotOnStoreError{Line: i}
	}
	for _, ki := range k.Items() {
		// A published kit holds only items that exist; one archived behind
		// its back means the kit is no longer offered.
		if f, ok := src.facts[ki.Item]; !ok || f.Facts.Archived {
			return OrderLine{}, &NotOnStoreError{Line: i}
		}
	}
	if k.PriceOnRequest() {
		return OrderLine{}, fieldErr(path, msgLineOnRequest)
	}
	lookup := lookupOf(src.facts)
	price, err := k.PriceWithSwaps(lookup, r.Swaps)
	if err != nil {
		return OrderLine{}, onRequestLine(path, notOnStoreIfArchived(i, err))
	}
	for _, sw := range r.Swaps {
		if _, ok := src.offered(sw.With); !ok {
			return OrderLine{}, &NotOnStoreError{Line: i}
		}
	}
	asks, err := k.AsksDepositWithSwaps(lookup, r.Swaps)
	if err != nil {
		return OrderLine{}, err
	}
	line := OrderLine{Kit: &OrderKit{ID: k.ID(), Name: k.Name()}, AsksDeposit: asks}
	if d, ok := k.AssemblyDays(); ok {
		line.AssemblyDays = &d
	}
	if d, ok := k.SafetyMarginDays(); ok {
		line.SafetyMarginDays = &d
	}
	if err := src.kitItems(path, k, r, &line, &price); err != nil {
		return OrderLine{}, err
	}
	line.Price = price
	return line, nil
}

// kitItems fills line with the kit's items after the swaps, and adds the
// extras of their options to price, as OrderLines does.
func (src storeSource) kitItems(path string, k *catalog.Kit, r OrderLineRequest, line *OrderLine, price *shared.Money) error {
	for j, ki := range k.Items() {
		id := swappedTo(ki.Item, r.Swaps)
		if id != ki.Item {
			line.Kit.Swaps = append(line.Kit.Swaps, OrderSwap{
				Removed: ki.Item, Added: id, RemovedName: src.facts[ki.Item].Name, AddedName: src.facts[id].Name,
			})
		}
		item, err := storeOrderItem(fmt.Sprintf("%s.items[%d]", path, j), src.facts[id], ki.Quantity, r.Options)
		if err != nil {
			return err
		}
		if *price, err = catalog.AddOptionExtras(*price, extras(item.Options), ki.Quantity); err != nil {
			return err
		}
		line.Items = append(line.Items, item)
	}
	return unknownChoices(path, r.Options, line.Items)
}

// storeOrderItem is one item of a store page line: its snapshot from the
// public facts, with the options chosen for it resolved, and no supplier or
// cost. An item on request is refused: it is never sold (ADR 0037).
func storeOrderItem(path string, f ItemFacts, qty int, choices []OptionChoice) (OrderItem, error) {
	if f.Facts.PriceOnRequest {
		return OrderItem{}, fieldErr(path, msgLineOnRequest)
	}
	options, err := chosenOptionsOf(path, f.ID, f.Options, stockSplitting(f.SourcingMode, f.Options), choices)
	if err != nil {
		return OrderItem{}, err
	}
	return OrderItem{
		Item: f.ID, Name: f.Name, SourcingMode: f.SourcingMode, UnitPrice: f.Facts.Price,
		Quantity: qty, ReadyDays: f.Facts.ReadyDays, Options: options,
	}, nil
}

// stockSplitting returns the ids of the options that split the stock of an
// item of origin Estoque, as catalog.Item.StockSplitting does for a whole
// item (ADR 0032).
func stockSplitting(mode catalog.SourcingMode, options []catalog.CustomizationOption) []shared.OptionID {
	if mode != catalog.ModeStock {
		return nil
	}
	var out []shared.OptionID
	for _, o := range options {
		if o.SplitsStock() {
			out = append(out, o.ID())
		}
	}
	return out
}

// notOnStoreIfArchived turns the archived alternative of a swap into the
// line's not-on-store refusal: the store page never offered it.
func notOnStoreIfArchived(line int, err error) error {
	var ae *catalog.ArchivedItemsError
	if errors.As(err, &ae) {
		return &NotOnStoreError{Line: line}
	}
	return err
}
