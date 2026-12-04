package ads

import "github.com/bergsantana/encomendo/backend/internal/domain/shared"

// TargetKind is what an ad shows from the store.
type TargetKind string

// The things a store can advertise (ADR 0043).
const (
	// TargetItem is one catalog item; Target.ID is its item id.
	TargetItem TargetKind = "item"
	// TargetKit is one kit; Target.ID is its kit id.
	TargetKit TargetKind = "kit"
	// TargetBuild is "Monte o seu", the custom order.
	TargetBuild TargetKind = "build"
	// TargetPage is the store page as a whole.
	TargetPage TargetKind = "page"
)

// Target is the thing an ad advertises. ID is set for an item or a kit and
// zero for the other two.
type Target struct {
	Kind TargetKind
	ID   shared.ID
}

// Validate returns ErrInvalidTarget unless the kind is known, an item or kit
// has an id and the other kinds have none.
func (t Target) Validate() error {
	switch t.Kind {
	case TargetItem, TargetKit:
		if t.ID.IsZero() {
			return ErrInvalidTarget
		}
	case TargetBuild, TargetPage:
		if !t.ID.IsZero() {
			return ErrInvalidTarget
		}
	default:
		return ErrInvalidTarget
	}
	return nil
}
