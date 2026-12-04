package leads

// Status is where a lead is in the store's follow-up: "Novo", "Em conversa",
// "Virou pedido", "Perdido".
type Status string

// The statuses. The strings are stored and sent in the API.
const (
	StatusNew       Status = "new"
	StatusTalking   Status = "talking"
	StatusConverted Status = "converted"
	StatusLost      Status = "lost"
)

// ParseStatus returns the Status written as s, or ErrInvalidStatus. It
// accepts the exact stored strings only.
func ParseStatus(s string) (Status, error) {
	switch st := Status(s); st {
	case StatusNew, StatusTalking, StatusConverted, StatusLost:
		return st, nil
	}
	return "", ErrInvalidStatus
}

// String returns the stored string.
func (s Status) String() string { return string(s) }

// CanMoveTo reports whether staff may move a lead from s to to in one step.
// A lead can be converted or lost straight from new, because staff may make
// the order or give up without logging a conversation first. A lost lead
// goes back to talking by hand; only a new form brings it back to new, and
// only "Criar pedido" converts it (Lead.JoinForm, Lead.Convert).
func (s Status) CanMoveTo(to Status) bool {
	switch s {
	case StatusNew:
		return to == StatusTalking || to == StatusConverted || to == StatusLost
	case StatusTalking:
		return to == StatusConverted || to == StatusLost
	case StatusLost:
		return to == StatusTalking
	}
	return false
}
