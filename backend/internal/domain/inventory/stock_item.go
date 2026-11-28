package inventory

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Bounds of a count, in whole units. They are the contract's and the
// table's (docs/plans/m6-code-design.md section 2.1).
const (
	maxOnHand  = 1_000_000
	maxMinimum = 1_000_000
)

// ChoiceKey is the comparable key of the choices that split an item's
// stock: the choice ids sorted and joined. Two orders of the same choices
// give one key; an item with no splitting option has the empty key.
type ChoiceKey string

// KeyOf returns the key of choices. The order of choices does not matter and
// a choice given twice counts once, so the key names a set. A nil or empty
// slice gives the empty key.
func KeyOf(choices []shared.ChoiceID) ChoiceKey {
	ids := normalized(choices)
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = id.String()
	}
	return ChoiceKey(strings.Join(parts, ","))
}

// normalized returns choices sorted, without repeats, in a new slice.
func normalized(choices []shared.ChoiceID) []shared.ChoiceID {
	out := slices.Clone(choices)
	slices.SortFunc(out, func(a, b shared.ChoiceID) int { return bytes.Compare(a[:], b[:]) })
	return slices.Compact(out)
}

// SplitOption is one customization option of a catalog item, as the
// inventory needs it to match choices: its name for the message, whether it
// is marked "Separa o estoque", and the ids of its choices.
type SplitOption struct {
	Name    string
	Splits  bool
	Choices []shared.ChoiceID
}

// SplitChoices returns the chosen choices that split the stock, one for
// each option marked "Separa o estoque". Choices of the other options are
// left out, as they never separate the count. It returns ErrChoicesMismatch,
// with "Escolha {opção}." on "choices", for a splitting option with no
// choice or with two, and for a choice that belongs to no option.
func SplitChoices(options []SplitOption, chosen []shared.ChoiceID) ([]shared.ChoiceID, error) {
	var out []shared.ChoiceID
	known := 0
	for _, opt := range options {
		pick := picked(opt.Choices, chosen)
		known += len(pick)
		if !opt.Splits {
			continue
		}
		if len(pick) != 1 {
			return nil, refuse(ErrChoicesMismatch, "choices", msgChoose(opt.Name))
		}
		out = append(out, pick...)
	}
	if known != len(normalized(chosen)) {
		return nil, refuse(ErrChoicesMismatch, "choices", msgUnknownChoice)
	}
	return normalized(out), nil
}

// picked returns the chosen ids that are among an option's choices.
func picked(of, chosen []shared.ChoiceID) []shared.ChoiceID {
	var out []shared.ChoiceID
	for _, c := range normalized(chosen) {
		if slices.Contains(of, c) {
			out = append(out, c)
		}
	}
	return out
}

// StockItem is one count: a catalog item plus one choice of each of its
// options marked "Separa o estoque" (ADR 0032). Its quantities are never
// stored: on hand is the sum of its movements and reserved the sum of its
// active reservations, which the repository reads under a row lock.
type StockItem struct {
	tenant  shared.TenantID
	id      shared.StockItemID
	item    shared.ItemID
	choices []shared.ChoiceID
	key     ChoiceKey
	minimum *int
	version int
}

// StockItemSpec is the input of NewStockItem.
type StockItemSpec struct {
	Tenant  shared.TenantID
	ID      shared.StockItemID
	Item    shared.ItemID
	Choices []shared.ChoiceID
	// Minimum is the "Estoque mínimo"; nil means no warning.
	Minimum *int
}

// NewStockItem returns a stock item at version 1. Choices are sorted and
// deduplicated; a zero choice id, tenant, id or item is a bug in the caller.
// A minimum out of 0..1_000_000 is a *shared.ValidationError on
// "minQuantity".
func NewStockItem(s StockItemSpec) (*StockItem, error) {
	if s.Tenant.IsZero() || s.ID.IsZero() || s.Item.IsZero() || slices.ContainsFunc(s.Choices, shared.ChoiceID.IsZero) {
		return nil, fmt.Errorf("stock item %v: %w", s.ID, errArgument)
	}
	if err := checkMinimum(s.Minimum); err != nil {
		return nil, err
	}
	choices := normalized(s.Choices)
	return &StockItem{
		tenant: s.Tenant, id: s.ID, item: s.Item, choices: choices, key: KeyOf(choices),
		minimum: copyInt(s.Minimum), version: 1,
	}, nil
}

func checkMinimum(minimum *int) error {
	if minimum != nil && (*minimum < 0 || *minimum > maxMinimum) {
		return fieldError("minQuantity", msgMinimum)
	}
	return nil
}

func copyInt(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Tenant returns the store the stock item belongs to.
func (s *StockItem) Tenant() shared.TenantID { return s.tenant }

// ID returns the stock item's id.
func (s *StockItem) ID() shared.StockItemID { return s.id }

// Item returns the catalog item it counts.
func (s *StockItem) Item() shared.ItemID { return s.item }

// Choices returns the choices that split it, sorted, as a copy.
func (s *StockItem) Choices() []shared.ChoiceID { return slices.Clone(s.choices) }

// Key returns the key of its choices, unique with the catalog item in a store.
func (s *StockItem) Key() ChoiceKey { return s.key }

// Minimum returns the "Estoque mínimo", or nil when there is no warning.
func (s *StockItem) Minimum() *int { return copyInt(s.minimum) }

// Version returns the stock item's version, for optimistic locking. The
// repository raises it with every change to the stock item or its movements.
func (s *StockItem) Version() int { return s.version }

// CheckVersion returns shared.ErrVersionConflict unless expected is the
// stock item's version.
func (s *StockItem) CheckVersion(expected int) error {
	if expected != s.version {
		return shared.ErrVersionConflict
	}
	return nil
}

// SetMinimum sets the "Estoque mínimo": nil for no warning, or 0..1_000_000.
// Anything else is a *shared.ValidationError on "minQuantity".
func (s *StockItem) SetMinimum(minimum *int) error {
	if err := checkMinimum(minimum); err != nil {
		return err
	}
	s.minimum = copyInt(minimum)
	return nil
}

// StockItemRecord is every field of a stock item, as repositories store it.
type StockItemRecord struct {
	Tenant  shared.TenantID
	ID      shared.StockItemID
	Item    shared.ItemID
	Choices []shared.ChoiceID
	Key     ChoiceKey
	Minimum *int
	Version int
}

// Record returns every field of the stock item, for the repository to store.
func (s *StockItem) Record() StockItemRecord {
	return StockItemRecord{
		Tenant: s.tenant, ID: s.id, Item: s.item, Choices: s.Choices(), Key: s.key,
		Minimum: copyInt(s.minimum), Version: s.version,
	}
}

// Restore rebuilds a stored stock item. It returns ErrInvalidRecord for a
// row no rule could have written: a missing id, a version below 1, a
// minimum out of bounds, or a key that is not the key of its choices.
func Restore(r StockItemRecord) (*StockItem, error) {
	bad := func(why string) (*StockItem, error) {
		return nil, fmt.Errorf("stock item %v: %s: %w", r.ID, why, ErrInvalidRecord)
	}
	switch {
	case r.Tenant.IsZero() || r.ID.IsZero() || r.Item.IsZero():
		return bad("missing id")
	case slices.ContainsFunc(r.Choices, shared.ChoiceID.IsZero):
		return bad("zero choice id")
	case r.Version < 1:
		return bad("version below 1")
	case checkMinimum(r.Minimum) != nil:
		return bad("minimum out of bounds")
	case r.Key != KeyOf(r.Choices):
		return bad("key is not the key of the choices")
	}
	return &StockItem{
		tenant: r.Tenant, id: r.ID, item: r.Item, choices: normalized(r.Choices), key: r.Key,
		minimum: copyInt(r.Minimum), version: r.Version,
	}, nil
}

// Level is a stock item's quantities at one moment: what is on hand (the sum
// of its movements) and what is reserved (the sum of its active
// reservations).
type Level struct{ OnHand, Reserved int }

// Available is what a new order can take: OnHand less Reserved, never below
// zero.
func (l Level) Available() int { return max(0, l.OnHand-l.Reserved) }

// Low reports whether the stock is below its minimum ("Estoque baixo"):
// Available strictly less than *minimum. A nil minimum is never low, and
// stock exactly at the minimum is not low.
func (l Level) Low(minimum *int) bool { return minimum != nil && l.Available() < *minimum }
