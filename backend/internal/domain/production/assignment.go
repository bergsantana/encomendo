package production

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AssignFacts are what the app layer knows about the two people in an
// assignment. The domain decides from these, not from roles: the app asks
// identity.Allows for production:assign of the caller and production:write
// of the person to assign.
type AssignFacts struct {
	// CallerMayAssign is whether the caller holds production:assign (Dono
	// and Admin).
	CallerMayAssign bool
	// TargetMayProduce is whether the member to assign holds
	// production:write, so a viewer is never responsible.
	TargetMayProduce bool
}

// Assign makes to the person in charge, replacing any assignee. It returns
// ErrNotAllowed when the caller may not assign, a field error on "assignee"
// for a zero id, and ErrAssigneeCannotProduce when the member cannot
// produce.
//
// Product rule: Dono and Admin assign anyone; a viewer can't be the
// responsável (ADR 0032, Produção; docs/plans/m6-code-design.md 1.5).
func (j *Job) Assign(to shared.UserID, facts AssignFacts) error {
	if !facts.CallerMayAssign {
		return ErrNotAllowed
	}
	if to.IsZero() {
		return shared.NewValidationError(shared.FieldError{Field: "assignee", Message: msgAssigneeEmpty})
	}
	if !facts.TargetMayProduce {
		return refuse(ErrAssigneeCannotProduce, "assignee", msgAssignee)
	}
	j.assignee = to
	return nil
}

// Unassign clears the assignee. It returns ErrNotAllowed when the caller may
// not assign, and ErrNotAssigned when nobody is in charge.
func (j *Job) Unassign(callerMayAssign bool) error {
	if !callerMayAssign {
		return ErrNotAllowed
	}
	if j.assignee.IsZero() {
		return ErrNotAssigned
	}
	j.assignee = shared.UserID{}
	return nil
}

// Take makes the caller ("Pegar") the person in charge of a job nobody has.
// mayProduce is whether the caller holds production:write. It returns
// ErrNotAllowed when the caller may not produce or is not a staff member,
// and ErrAlreadyAssigned when the job has an assignee, even the caller.
func (j *Job) Take(by shared.Principal, mayProduce bool) error {
	if !mayProduce || by.UserID().IsZero() {
		return ErrNotAllowed
	}
	if !j.assignee.IsZero() {
		return ErrAlreadyAssigned
	}
	j.assignee = by.UserID()
	return nil
}

// Drop clears the caller's own assignment ("Largar"). It returns
// ErrNotAssigned when nobody is in charge and ErrNotAssignee when someone
// else is: taking another person off a job is Unassign, for those who may
// assign.
func (j *Job) Drop(by shared.Principal) error {
	if j.assignee.IsZero() {
		return ErrNotAssigned
	}
	if by.UserID().IsZero() || j.assignee != by.UserID() {
		return fmt.Errorf("drop a job of %v: %w", j.assignee, ErrNotAssignee)
	}
	j.assignee = shared.UserID{}
	return nil
}
