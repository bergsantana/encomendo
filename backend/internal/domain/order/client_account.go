package order

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of linking an order to a client account.
var (
	// ErrNotLinked means the order is in no client account: 409 not_linked.
	ErrNotLinked = fmt.Errorf("order: not in a client account: %w", shared.ErrConflict)
	// ErrClaimedByOther means another client account claimed the order
	// first; the first claim wins (ADR 0033): 409 claimed_by_other.
	ErrClaimedByOther = fmt.Errorf("order: in another client account: %w", shared.ErrConflict)
)

// ClientAccount returns the client account the order is in ("Minhas
// encomendas"), or the zero id.
func (o *Order) ClientAccount() shared.ClientAccountID { return o.clientAccount }

// Claimed records that account added the order to its Minhas encomendas,
// at checkout or from the tracking link. The database sets the column, only
// through store_claim_order, which also decides who was first; this keeps
// the aggregate and its history in step with it. Claiming again by the same
// account changes nothing; another account's is ErrClaimedByOther.
func (o *Order) Claimed(account shared.ClientAccountID, now time.Time) error {
	if account.IsZero() {
		return fmt.Errorf("order: claim without an account: %w", shared.ErrInvalid)
	}
	switch o.clientAccount {
	case account:
		return nil
	case shared.ClientAccountID{}:
		o.clientAccount = account
		// The entry names no account, email or name: staff read the history.
		o.addHistory(HistoryEntry{Kind: HistoryClientLinked, At: now})
		return nil
	default:
		return ErrClaimedByOther
	}
}

// UnlinkClient takes the order out of its client account ("Desvincular da
// conta do cliente"), when a claim was a mistake. Its tracking link keeps
// working. It returns ErrNotLinked for an order in no account. The database
// clears the column only through staff_unlink_client (ADR 0033).
func (o *Order) UnlinkClient(by shared.Principal, now time.Time) error {
	if o.clientAccount.IsZero() {
		return ErrNotLinked
	}
	o.clientAccount = shared.ClientAccountID{}
	o.addHistory(HistoryEntry{Kind: HistoryClientUnlinked, By: by.UserID(), At: now})
	return nil
}
