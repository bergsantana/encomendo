package respond

import (
	"errors"
	"net/http"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

// googleRefused is the store app's sentence for every Google refusal.
const googleRefused = "Não conseguimos entrar com o Google. Tente de novo ou use o e-mail."

// clientSignInFor maps the refusals of client sign-in (ADR 0033; the
// ClientCodeRefused, GoogleRefused and GoogleNeedsEmailCode answers of
// docs/api/openapi.yaml). The titles are the store app's wording
// (docs/product/design-document.md, "Entrar (client) and Minhas
// encomendas"). The second result is false for any other error.
//
// None of these answers is logged: the googleLink in particular is a
// working secret, and logProblem logs only 5xx and scope mismatches.
func clientSignInFor(err error) (Problem, bool) {
	var limited appidentity.CodeSendLimitedError
	var wrong identity.WrongCodeError
	var needs appidentity.GoogleNeedsEmailCodeError
	switch {
	case errors.As(err, &limited):
		// The same answer with or without an account, and never the email
		// (ADR 0033, "No residue left").
		return Problem{
			Status: http.StatusTooManyRequests, Code: CodeRateLimited, Title: "Muitas tentativas.",
			retryAfter: limited.Wait,
		}, true
	case errors.As(err, &wrong):
		left := max(wrong.Left, 0)
		return Problem{
			Status: http.StatusBadRequest, Code: CodeInvalidCode, Title: "Código incorreto.", AttemptsLeft: &left,
		}, true
	case errors.Is(err, identity.ErrCodeExpired):
		return Problem{Status: http.StatusBadRequest, Code: CodeCodeExpired, Title: "Código vencido. Peça um novo."}, true
	case errors.Is(err, identity.ErrCodeAttempts):
		return Problem{Status: http.StatusBadRequest, Code: CodeCodeAttempts, Title: "Muitas tentativas com este código. Peça um novo."}, true
	case errors.Is(err, identity.ErrGoogleEmailUnverified):
		return Problem{Status: http.StatusBadRequest, Code: CodeGoogleEmailUnverified, Title: googleRefused}, true
	case errors.Is(err, identity.ErrGoogleTokenInvalid):
		return Problem{Status: http.StatusBadRequest, Code: CodeGoogleInvalid, Title: googleRefused}, true
	case errors.As(err, &needs):
		return Problem{
			Status: http.StatusConflict, Code: CodeGoogleNeedsEmailCode,
			Title: "Para entrar com o Google, confirme este e-mail com o código.",
			Email: needs.Email.String(), GoogleLink: needs.Link.Reveal(),
		}, true
	}
	return Problem{}, false
}
