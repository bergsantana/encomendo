package production

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// JobInput names the in-house order item to act on, with the version of its
// job the caller read: 0 when the item has no job yet. A job someone else
// changed since is shared.ErrVersionConflict (409 version_conflict).
type JobInput struct {
	OrderItem shared.OrderItemID
	Version   int
}

// FinishInput is a Finish: the check at the last stage. A defective check
// needs a Note, which the order context validates and keeps in the order's
// history.
type FinishInput struct {
	JobInput
	Check order.Check
	Note  string
}

// AssignInput makes Assignee in charge of the job, or nobody when Assignee
// is nil.
type AssignInput struct {
	JobInput
	Assignee *shared.UserID
}

// StageInput is one stage of the list the owner saves. A zero ID is a new
// stage; any other must be a stage of the list the owner read.
type StageInput struct {
	ID   shared.StageID
	Name string
}

// StagesInput is the new list, with the version of the list the owner read:
// 0 for the default list.
type StagesInput struct {
	Version int
	Stages  []StageInput
}
