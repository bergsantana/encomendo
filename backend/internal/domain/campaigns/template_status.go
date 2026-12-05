package campaigns

// TemplateStatus is Meta's review of a template: "Em análise", "Aprovado",
// "Recusado", "Pausado" or "Desativado".
type TemplateStatus string

// The statuses Meta's template webhook reports (ADR 0043).
const (
	TemplatePending  TemplateStatus = "pending"
	TemplateApproved TemplateStatus = "approved"
	TemplateRejected TemplateStatus = "rejected"
	TemplatePaused   TemplateStatus = "paused"
	// TemplateDisabled is final: Meta disables a template that stayed
	// paused (ADR 0043, phase 5).
	TemplateDisabled TemplateStatus = "disabled"
)

// ParseTemplateStatus returns the status named s, or
// ErrInvalidTemplateStatus.
func ParseTemplateStatus(s string) (TemplateStatus, error) {
	switch st := TemplateStatus(s); st {
	case TemplatePending, TemplateApproved, TemplateRejected, TemplatePaused, TemplateDisabled:
		return st, nil
	}
	return "", ErrInvalidTemplateStatus
}

// String returns the status key.
func (s TemplateStatus) String() string { return string(s) }

// CanMoveTo reports whether Meta's review may move a template from s to to:
// pending to approved or rejected; approved to paused or disabled; paused
// back to approved, or to disabled. Rejected and disabled are final.
func (s TemplateStatus) CanMoveTo(to TemplateStatus) bool {
	switch s {
	case TemplatePending:
		return to == TemplateApproved || to == TemplateRejected
	case TemplateApproved:
		return to == TemplatePaused || to == TemplateDisabled
	case TemplatePaused:
		return to == TemplateApproved || to == TemplateDisabled
	}
	return false
}
