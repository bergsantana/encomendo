package production

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const (
	maxStages        = 10
	maxStageName     = 40
	defaultStageName = "Em produção"
)

// Stage is one column of the store's production board.
type Stage struct {
	ID   shared.StageID
	Name string
}

// DefaultStageID returns the id of "Em produção", the one stage every store
// has until its owner saves a list. It is a fixed id and is never stored:
// the first save gives every stage, the kept default included, a new id, and
// the app rewrites the jobs' stage from DefaultStageID to it in the same
// transaction (docs/plans/m6-code-design.md 1.5). Stage rows are keyed by
// tenant and id, so the same value in every store cannot collide.
func DefaultStageID() shared.StageID {
	return shared.StageID{
		0x01, 0x93, 0xe0, 0x00, 0x00, 0x00, 0x70, 0x00,
		0x80, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01,
	}
}

// IDSource issues the ids of new stages. It has the shape of
// appshared.IDGenerator, so the app layer passes its generator as is.
type IDSource interface {
	// NewID returns a UUIDv7 that no earlier call returned.
	NewID() shared.ID
}

// StageInput is one stage of a list the owner saves. A zero ID is a new
// stage; any other ID must be a stage of the current list.
type StageInput struct {
	ID   shared.StageID
	Name string
}

// StageList is the store's ordered stages: 1 to 10, names 1 to 40
// characters, unique ignoring case and accents. The zero value is not a
// list; use DefaultStages or NewStageList. A StageList is a value: its
// methods never change it.
type StageList struct {
	stages  []Stage
	version int
}

// DefaultStages returns the list of a store that never saved one: the single
// stage "Em produção" under DefaultStageID, at version 0.
func DefaultStages() StageList {
	return StageList{stages: []Stage{{ID: DefaultStageID(), Name: defaultStageName}}}
}

// NewStageList validates the list the owner saves and returns it as the next
// version of current. inUse holds the stages of current that have jobs.
//
// An input id must be one of current's; anything else is a field error on
// stages[i].id. An id is never stored as the client sent it: kept stages
// keep current's id, except DefaultStageID, which gets a new one from ids,
// as does every new stage. The result keeps the input's order, so stage i of
// the result is input i: the app finds the default stage's new id there.
//
// It returns a *shared.ValidationError listing every invalid field:
// "stages" for a count outside 1 to 10, and stages[i].name or stages[i].id
// for a name or id that breaks a rule. It returns ErrStageInUse, on field
// "stages", when a stage that holds jobs is left out.
//
// Product rule: docs/product/design-document.md, Milestone 6 screens,
// Changes to Configurações.
func NewStageList(current StageList, in []StageInput, inUse map[shared.StageID]bool, ids IDSource) (StageList, error) {
	if ids == nil {
		return StageList{}, errMissing
	}
	if fields := checkInputs(current, in); len(fields) > 0 {
		return StageList{}, shared.NewValidationError(fields...)
	}
	if err := checkInUse(current, in, inUse); err != nil {
		return StageList{}, err
	}
	stages := make([]Stage, len(in))
	for i, s := range in {
		id := s.ID
		if id.IsZero() || id == DefaultStageID() {
			id = shared.StageID(ids.NewID())
		}
		stages[i] = Stage{ID: id, Name: strings.TrimSpace(s.Name)}
	}
	return StageList{stages: stages, version: current.version + 1}, nil
}

func checkInputs(current StageList, in []StageInput) []shared.FieldError {
	var fields []shared.FieldError
	if len(in) < 1 || len(in) > maxStages {
		fields = append(fields, shared.FieldError{Field: "stages", Message: msgStageCount})
	}
	seenIDs := make(map[shared.StageID]bool, len(in))
	seenNames := make(map[string]bool, len(in))
	for i, s := range in {
		if msg := idMessage(current, s.ID, seenIDs); msg != "" {
			fields = append(fields, shared.FieldError{Field: fmt.Sprintf("stages[%d].id", i), Message: msg})
		}
		if msg := nameMessage(s.Name, seenNames); msg != "" {
			fields = append(fields, shared.FieldError{Field: fmt.Sprintf("stages[%d].name", i), Message: msg})
		}
	}
	return fields
}

// idMessage returns the message for an input id that is not one of current's
// or that repeats, or "" for a good id. A zero id is a new stage.
func idMessage(current StageList, id shared.StageID, seen map[shared.StageID]bool) string {
	if id.IsZero() {
		return ""
	}
	if !slices.ContainsFunc(current.stages, func(s Stage) bool { return s.ID == id }) {
		return msgStageGone
	}
	if seen[id] {
		return msgStageTwice
	}
	seen[id] = true
	return ""
}

// nameMessage returns the message for a name that is empty, too long or
// repeats an earlier one, or "" for a good name.
func nameMessage(name string, seen map[string]bool) string {
	name = strings.TrimSpace(name)
	switch n := utf8.RuneCountInString(name); {
	case n == 0:
		return msgStageName
	case n > maxStageName:
		return msgStageTooLong
	}
	key := foldName(name)
	if seen[key] {
		return msgStageRepeated
	}
	seen[key] = true
	return ""
}

func checkInUse(current StageList, in []StageInput, inUse map[shared.StageID]bool) error {
	kept := make(map[shared.StageID]bool, len(in))
	for _, s := range in {
		kept[s.ID] = true
	}
	for _, s := range current.stages {
		if !kept[s.ID] && inUse[s.ID] {
			return refuse(ErrStageInUse, "stages", fmt.Sprintf(msgStageInUse, s.Name))
		}
	}
	return nil
}

// foldName makes two names that differ only in case or accents equal: it
// lowercases, maps the Latin letters of Portuguese to their plain form and
// drops combining accents.
func foldName(s string) string {
	return strings.Map(foldRune, strings.ToLower(s))
}

func foldRune(r rune) rune {
	switch {
	case r >= 0x0300 && r <= 0x036f: // combining accents of decomposed text
		return -1
	case strings.ContainsRune("áàâãä", r):
		return 'a'
	case strings.ContainsRune("éèêë", r):
		return 'e'
	case strings.ContainsRune("íìîï", r):
		return 'i'
	case strings.ContainsRune("óòôõö", r):
		return 'o'
	case strings.ContainsRune("úùûü", r):
		return 'u'
	case r == 'ç':
		return 'c'
	case r == 'ñ':
		return 'n'
	}
	return r
}

// Stages returns a copy of the stages in board order.
func (l StageList) Stages() []Stage { return slices.Clone(l.stages) }

// Version returns the list's version: 0 for DefaultStages, and one more
// after each save.
func (l StageList) Version() int { return l.version }

// First returns the first stage, where a job lands when it starts. A list
// built by this package always has one.
func (l StageList) First() Stage {
	if len(l.stages) == 0 {
		return Stage{}
	}
	return l.stages[0]
}

// Next returns the stage after id, and false when id is the last stage or
// is not in the list.
func (l StageList) Next(id shared.StageID) (Stage, bool) {
	i := l.index(id)
	if i < 0 || i+1 >= len(l.stages) {
		return Stage{}, false
	}
	return l.stages[i+1], true
}

// Previous returns the stage before id, and false when id is the first stage
// or is not in the list.
func (l StageList) Previous(id shared.StageID) (Stage, bool) {
	i := l.index(id)
	if i < 1 {
		return Stage{}, false
	}
	return l.stages[i-1], true
}

// Find returns the stage with that id. An unknown id, a stage the owner
// removed or the default replaced, returns First() and false: the board
// shows a lost job in the first stage.
func (l StageList) Find(id shared.StageID) (Stage, bool) {
	i := l.index(id)
	if i < 0 {
		return l.First(), false
	}
	return l.stages[i], true
}

func (l StageList) index(id shared.StageID) int {
	return slices.IndexFunc(l.stages, func(s Stage) bool { return s.ID == id })
}

// StageListRecord is every field of a stage list, as repositories store it.
type StageListRecord struct {
	Stages  []Stage
	Version int
}

// Record returns every field of the list, for the repository to store.
func (l StageList) Record() StageListRecord {
	return StageListRecord{Stages: l.Stages(), Version: l.version}
}

// RestoreStageList rebuilds a stored list. It returns ErrInvalidRecord for a
// row no rule could have written: a version below 1, a count outside 1 to
// 10, a zero or repeated id, or a name that breaks the name rules.
func RestoreStageList(r StageListRecord) (StageList, error) {
	if r.Version < 1 || len(r.Stages) < 1 || len(r.Stages) > maxStages {
		return StageList{}, fmt.Errorf("stage list version %d with %d stages: %w", r.Version, len(r.Stages), ErrInvalidRecord)
	}
	seenIDs := make(map[shared.StageID]bool, len(r.Stages))
	seenNames := make(map[string]bool, len(r.Stages))
	for _, s := range r.Stages {
		// DefaultStageID is never stored (security review of 6.1, H1).
		if s.ID.IsZero() || s.ID == DefaultStageID() || seenIDs[s.ID] || nameMessage(s.Name, seenNames) != "" || s.Name != strings.TrimSpace(s.Name) {
			return StageList{}, fmt.Errorf("stage %v %q: %w", s.ID, s.Name, ErrInvalidRecord)
		}
		seenIDs[s.ID] = true
	}
	return StageList{stages: slices.Clone(r.Stages), version: r.Version}, nil
}
