package respond

import (
	"errors"
	"net/http"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
)

// CodeLeadAnonymized is a change to an Interessado whose data were erased
// (ADR 0043, phase 3).
const CodeLeadAnonymized = "lead_anonymized"

// leadsProblemFor maps the leads context's refusals (LeadConflict): a move
// the status refuses, with its own title; an erased Interessado; and a
// WhatsApp another Interessado has, which names it in references.
func leadsProblemFor(err error) (Problem, bool) {
	var (
		taken *appleads.PhoneTakenError
		moved *leads.TransitionError
	)
	switch {
	case errors.As(err, &taken):
		return Problem{
			Status: http.StatusConflict, Code: CodePhoneTaken, Title: appleads.MsgPhoneTaken,
			References: []Reference{{ID: taken.Lead.ID.String(), Name: taken.Lead.Name}},
		}, true
	case errors.As(err, &moved):
		return Problem{Status: http.StatusConflict, Code: CodeInvalidTransition, Title: moved.Title}, true
	case errors.Is(err, leads.ErrAnonymized):
		return Problem{Status: http.StatusConflict, Code: CodeLeadAnonymized, Title: appleads.MsgLeadErased}, true
	}
	return Problem{}, false
}
