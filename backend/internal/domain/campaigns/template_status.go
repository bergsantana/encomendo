package campaigns

// TemplateStatus is Meta's review of a message template: "Em análise",
// "Aprovado", "Recusado", and "Pausado" when Meta pauses it for poor quality.
type TemplateStatus string

// The statuses. The strings are stored and sent in the API.
const (
	TemplatePending  TemplateStatus = "pending"
	TemplateApproved TemplateStatus = "approved"
	TemplateRejected TemplateStatus = "rejected"
	TemplatePaused   TemplateStatus = "paused"
)

// ParseTemplateStatus returns the status written as s, or
// ErrInvalidTemplateStatus. It accepts the exact stored strings only.
func ParseTemplateStatus(s string) (TemplateStatus, error) {
	switch st := TemplateStatus(s); st {
	case TemplatePending, TemplateApproved, TemplateRejected, TemplatePaused:
		return st, nil
	}
	return "", ErrInvalidTemplateStatus
}

// String returns the stored string.
func (s TemplateStatus) String() string { return string(s) }

// CanMoveTo reports whether a template may go from s to to in one step.
// Rejected is final: a rejected text is edited as a new template.
func (s TemplateStatus) CanMoveTo(to TemplateStatus) bool {
	switch s {
	case TemplatePending:
		return to == TemplateApproved || to == TemplateRejected
	case TemplateApproved:
		return to == TemplatePaused
	case TemplatePaused:
		return to == TemplateApproved
	}
	return false
}
