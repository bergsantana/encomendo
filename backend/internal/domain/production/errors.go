package production

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the production context. The HTTP adapter maps each to its
// problem code.
var (
	// ErrStageInUse means a stage that holds jobs was left out of the new
	// list. It is also a *shared.ValidationError on "stages".
	ErrStageInUse = fmt.Errorf("production: stage holds jobs: %w", shared.ErrInvalid)
	// ErrAssigneeCannotProduce means the person to assign does not hold
	// production:write, such as a viewer. It is also a
	// *shared.ValidationError on "assignee".
	ErrAssigneeCannotProduce = fmt.Errorf("production: assignee cannot produce: %w", shared.ErrInvalid)
	// ErrInvalidMove means the job is not in the state the move needs, such
	// as starting a job that already started. It matches shared.ErrConflict.
	ErrInvalidMove = fmt.Errorf("production: job cannot make that move: %w", shared.ErrConflict)
	// ErrLastStage means the job is at the last stage and cannot go to a next
	// one; it finishes instead. It matches shared.ErrConflict.
	ErrLastStage = fmt.Errorf("production: job is at the last stage: %w", shared.ErrConflict)
	// ErrNotLastStage means a job was finished before the last stage. It
	// matches shared.ErrConflict.
	ErrNotLastStage = fmt.Errorf("production: job is not at the last stage: %w", shared.ErrConflict)
	// ErrAlreadyAssigned means a job that has an assignee was taken. It
	// matches shared.ErrConflict.
	ErrAlreadyAssigned = fmt.Errorf("production: job already has an assignee: %w", shared.ErrConflict)
	// ErrNotAssigned means there is nobody to unassign or drop. It matches
	// shared.ErrConflict.
	ErrNotAssigned = fmt.Errorf("production: job has no assignee: %w", shared.ErrConflict)
	// ErrNotAssignee means the caller dropped a job that is someone else's.
	// It matches shared.ErrForbidden.
	ErrNotAssignee = fmt.Errorf("production: caller is not the assignee: %w", shared.ErrForbidden)
	// ErrNotAllowed means the caller lacks the permission the action needs.
	// It matches shared.ErrForbidden.
	ErrNotAllowed = fmt.Errorf("production: not allowed: %w", shared.ErrForbidden)
	// ErrInvalidRecord means a stored production row cannot be restored: a
	// bug or a broken row, never bad input, so it does not match
	// shared.ErrInvalid and never becomes a 400.
	ErrInvalidRecord = errors.New("production: invalid stored record")
	// errMissing is a required argument left out: a bug in the caller, never
	// bad input from a person, so it matches no sentinel and becomes a
	// logged 500.
	errMissing = errors.New("production: a required argument is missing")
)

// StageInUseError is the error of a stage list that leaves out a stage that
// holds jobs: it names the first such stage, so the owner reads "A etapa
// Corte tem trabalhos". It matches ErrStageInUse, and so shared.ErrInvalid,
// and is a *shared.ValidationError on "stages".
type StageInUseError struct {
	Stage shared.StageID
	Name  string
}

// Error implements error.
func (e *StageInUseError) Error() string { return ErrStageInUse.Error() }

// Unwrap lets errors.Is find ErrStageInUse and errors.As the field error on
// "stages" with the owner's message.
func (e *StageInUseError) Unwrap() []error {
	return []error{ErrStageInUse, shared.NewValidationError(shared.FieldError{Field: "stages", Message: fmt.Sprintf(msgStageInUse, e.Name)})}
}

// fieldRefusal is a sentinel error that is also a ValidationError on one
// field, so callers match the rule with errors.Is and the HTTP adapter
// still answers invalid with the field's pt-BR message.
type fieldRefusal struct {
	rule  error
	field *shared.ValidationError
}

func (e *fieldRefusal) Error() string   { return e.rule.Error() }
func (e *fieldRefusal) Unwrap() []error { return []error{e.rule, e.field} }

func refuse(rule error, field, message string) error {
	return &fieldRefusal{rule: rule, field: shared.NewValidationError(shared.FieldError{Field: field, Message: message})}
}

// pt-BR field messages, from docs/product/design-document.md (Milestone 6
// screens, Changes to Configurações) and docs/plans/m6-code-design.md 1.5.
const (
	msgStageName     = "Informe o nome da etapa."
	msgStageTooLong  = "Use um nome de até 40 caracteres."
	msgStageRepeated = "Já existe uma etapa com este nome."
	msgStageCount    = "Use de 1 a 10 etapas."
	msgStageGone     = "Esta etapa não existe mais. Recarregue."
	msgStageTwice    = "Esta etapa já está na lista."
	msgStageInUse    = "A etapa %s tem trabalhos. Mova-os antes de remover a etapa."
	msgAssignee      = "Esta pessoa não pode produzir. Escolha outra."
	msgAssigneeEmpty = "Escolha quem fica responsável."
)
