package inventory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// idempotencyTTL is how long a key is remembered (ADR 0030).
const idempotencyTTL = 24 * time.Hour

// Deps are the Service's ports. Every one is required. Inventory publishes
// no events in milestone 6, so there is no publisher.
type Deps struct {
	Repo        Repository
	Catalog     Catalog
	Store       Store
	Idempotency appshared.Idempotency
	Tx          appshared.TxManager
	Clock       appshared.Clock
	IDs         appshared.IDGenerator
}

// Service implements UseCases, ForOrders and ForPurchasing.
type Service struct{ d Deps }

var (
	_ UseCases      = (*Service)(nil)
	_ ForOrders     = (*Service)(nil)
	_ ForPurchasing = (*Service)(nil)
)

// NewService returns a Service over d, or an error naming the first
// dependency that is missing.
func NewService(d Deps) (*Service, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Repo", d.Repo == nil}, {"Catalog", d.Catalog == nil}, {"Store", d.Store == nil},
		{"Idempotency", d.Idempotency == nil}, {"Tx", d.Tx == nil}, {"Clock", d.Clock == nil}, {"IDs", d.IDs == nil},
	} {
		if dep.missing {
			return nil, fmt.Errorf("inventory service: %s is required", dep.name)
		}
	}
	return &Service{d: d}, nil
}

// stockOn returns ErrStockDisabled when the store turned Estoque off.
func (s *Service) stockOn(ctx context.Context) error {
	on, err := s.d.Store.StockEnabled(ctx)
	if err != nil {
		return fmt.Errorf("read the Estoque setting: %w", err)
	}
	if !on {
		return ErrStockDisabled
	}
	return nil
}

// requireAny returns the caller when they hold one of perms, and the
// refusal of the last one otherwise. A refusal about the caller rather
// than the permission (no principal, no store, a scope that changed) comes
// back at once, since no other permission can fix it.
func requireAny(ctx context.Context, perms ...identity.Permission) (shared.Principal, error) {
	var last error
	for _, perm := range perms {
		by, err := authz.Require(ctx, perm)
		if err == nil {
			return by, nil
		}
		if !errors.Is(err, shared.ErrForbidden) || errors.Is(err, authz.ErrScopeMismatch) || errors.Is(err, authz.ErrTenantRequired) {
			return shared.Principal{}, err
		}
		last = err
	}
	return shared.Principal{}, last
}

// catalogOf reads the catalog items the stock items count, by id.
func (s *Service) catalogOf(ctx context.Context, items []*inventory.StockItem) (map[shared.ItemID]CatalogItem, error) {
	ids := make([]shared.ItemID, 0, len(items))
	for _, si := range items {
		if !slices.Contains(ids, si.Item()) {
			ids = append(ids, si.Item())
		}
	}
	if len(ids) == 0 {
		return map[shared.ItemID]CatalogItem{}, nil
	}
	cats, err := s.d.Catalog.Items(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read catalog items: %w", err)
	}
	return cats, nil
}

// viewsOf builds the views of items from the levels as they are now and
// the catalog, in the order of items.
func (s *Service) viewsOf(ctx context.Context, tenant shared.TenantID, items []*inventory.StockItem) ([]StockItemView, error) {
	if len(items) == 0 {
		return nil, nil
	}
	ids := make([]shared.StockItemID, len(items))
	for i, si := range items {
		ids[i] = si.ID()
	}
	levels, err := s.d.Repo.Levels(ctx, tenant, ids)
	if err != nil {
		return nil, fmt.Errorf("read stock levels: %w", err)
	}
	cats, err := s.catalogOf(ctx, items)
	if err != nil {
		return nil, err
	}
	out := make([]StockItemView, len(items))
	for i, si := range items {
		out[i] = stockItemView(si, levels[si.ID()], cats[si.Item()])
	}
	return out, nil
}

// viewOf builds the view of one stock item, read back after a write.
func (s *Service) viewOf(ctx context.Context, tenant shared.TenantID, id shared.StockItemID) (StockItemView, error) {
	si, err := s.d.Repo.StockItem(ctx, tenant, id)
	if err != nil {
		return StockItemView{}, fmt.Errorf("read stock item %s: %w", id, err)
	}
	vs, err := s.viewsOf(ctx, tenant, []*inventory.StockItem{si})
	if err != nil {
		return StockItemView{}, err
	}
	return vs[0], nil
}

// stockItemView is the view of si at level, named by cat (the zero
// CatalogItem when the catalog no longer has it).
func stockItemView(si *inventory.StockItem, level inventory.Level, cat CatalogItem) StockItemView {
	return StockItemView{
		ID: si.ID(), Item: si.Item(), Name: cat.Name, Choices: choiceViews(cat, si.Choices()),
		OnHand: level.OnHand, Reserved: level.Reserved, Available: level.Available(),
		Minimum: si.Minimum(), Low: level.Low(si.Minimum()), Version: si.Version(),
	}
}

// choiceViews names choices after the options of cat, in the options'
// order; a choice the item no longer has is left out (the stock item then
// shows under "Revise o estoque").
func choiceViews(cat CatalogItem, choices []shared.ChoiceID) []ChoiceView {
	out := []ChoiceView{}
	for _, opt := range cat.Options {
		for _, c := range opt.Choices {
			if slices.Contains(choices, c.ID) {
				out = append(out, ChoiceView{Option: opt.ID, Choice: c.ID, Name: opt.Name, Label: c.Label})
			}
		}
	}
	return out
}

// sortViews orders views by item name, then by choices, in pt-BR order (the
// order encomendo_ptbr gives names, ADR 0034), so a list reads the same on
// every call. The names come from the catalog, another context, so the sort
// happens here and not in SQL.
func sortViews[T any](vs []T, view func(T) StockItemView) {
	c := collate.New(language.BrazilianPortuguese) // not safe to share: one per sort
	compare := func(a, b StockItemView) int {
		if r := c.CompareString(a.Name, b.Name); r != 0 {
			return r
		}
		for i := 0; i < min(len(a.Choices), len(b.Choices)); i++ {
			if r := c.CompareString(a.Choices[i].Label, b.Choices[i].Label); r != 0 {
				return r
			}
		}
		return cmp.Compare(len(a.Choices), len(b.Choices))
	}
	slices.SortStableFunc(vs, func(x, y T) int { return compare(view(x), view(y)) })
}

// sortedIDs returns ids once each, in byte order: the order every caller
// locks stock items in, so two never wait on each other in a circle.
func sortedIDs(ids []shared.StockItemID) []shared.StockItemID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b shared.StockItemID) int { return strings.Compare(a.String(), b.String()) })
	return slices.Compact(out)
}
