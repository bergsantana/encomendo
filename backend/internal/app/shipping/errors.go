package shipping

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the shipping use cases, and the ones every Provider returns.
// Each use case error matches one shared sentinel, so the API maps it
// without knowing the context (section 5.4 of docs/plans/m11-code-design.md
// has the problem codes).
var (
	// ErrMelhorEnvioOff means MELHOR_ENVIO_ENABLED is off, so there is no
	// Provider. It matches shared.ErrNotFound: the feature does not exist.
	ErrMelhorEnvioOff = fmt.Errorf("shipping: Melhor Envio is off: %w", shared.ErrNotFound)
	// ErrNotConnected means the store has not connected a Melhor Envio
	// account. It matches shared.ErrConflict (409 shipping_not_connected).
	ErrNotConnected = fmt.Errorf("shipping: the store has no Melhor Envio account: %w", shared.ErrConflict)
	// ErrReconnect means the connection needs the owner to authorize again:
	// its tokens expired or Melhor Envio refused them (409
	// shipping_reconnect). It matches shared.ErrConflict.
	ErrReconnect = fmt.Errorf("shipping: the Melhor Envio account must be reconnected: %w", shared.ErrConflict)
	// ErrNoOrigin means the store has not filled "Endereço de envio" (409
	// shipping_no_origin). It matches shared.ErrConflict.
	ErrNoOrigin = fmt.Errorf("shipping: the store has no sender address: %w", shared.ErrConflict)
	// ErrOptionGone means a fresh quote no longer has the option the caller
	// chose (409 shipping_option_gone). It matches shared.ErrConflict.
	ErrOptionGone = fmt.Errorf("shipping: the chosen shipping option is no longer offered: %w", shared.ErrConflict)
	// ErrLabelState means a label cannot be bought, printed or cancelled in
	// the order's or the label's present state (409 label_state). It matches
	// shared.ErrConflict.
	ErrLabelState = fmt.Errorf("shipping: the order cannot have a label now: %w", shared.ErrConflict)
	// ErrInsufficientBalance means the store's Melhor Envio balance does not
	// cover the checkout (409 shipping_balance): "Saldo insuficiente no
	// Melhor Envio. Adicione saldo e tente de novo." The shipments stay in
	// the cart and a retry resumes them. It matches shared.ErrConflict.
	ErrInsufficientBalance = fmt.Errorf("shipping: not enough balance at Melhor Envio: %w", shared.ErrConflict)

	// ErrProviderUnavailable means Melhor Envio could not be reached or
	// failed on its side: a timeout, a connection error, a 5xx or a 429. It
	// matches shared.ErrUnavailable (503 provider_unavailable). After a
	// timeout on a write the cart item may exist: look it up by its tag
	// before adding another.
	ErrProviderUnavailable = fmt.Errorf("shipping: Melhor Envio unavailable: %w", shared.ErrUnavailable)
	// ErrProviderUnauthorized means Melhor Envio refuses the token: it
	// expired or the owner revoked the app. The use cases turn it into
	// needs_reconnect and ErrReconnect; retrying will not help.
	ErrProviderUnauthorized = errors.New("shipping: Melhor Envio rejected the token")
	// ErrProviderRefused means Melhor Envio understood the request and said
	// no. The error is a *RefusedError holding its reasons.
	ErrProviderRefused = errors.New("shipping: Melhor Envio refused the request")
	// ErrProviderNotFound means Melhor Envio has no such label or cart item
	// for the account. It matches shared.ErrNotFound.
	ErrProviderNotFound = fmt.Errorf("shipping: Melhor Envio object not found: %w", shared.ErrNotFound)
)

// RefusedError is Melhor Envio's refusal, with its reasons as it wrote them.
// It matches ErrProviderRefused. Build it with NewRefusedError, which masks
// every CPF or CNPJ the provider echoes back, so none reaches an error
// string or a log (code design section 11, L3).
type RefusedError struct {
	Reasons []string
	// Codes are the provider's own error codes, for adapters and logs;
	// nothing shown to a user.
	Codes []string
}

var (
	formattedCPF = regexp.MustCompile(`\d{3}\.\d{3}\.\d{3}-\d{2}`)
	// The CNPJ may carry letters in its first twelve characters
	// (alphanumeric CNPJ, 2026); the two check digits stay numeric. The
	// letters are matched in either case: the provider may echo a document
	// as the user typed it, and a lowercase one is the same CNPJ.
	formattedCNPJ = regexp.MustCompile(`[0-9A-Za-z]{2}\.[0-9A-Za-z]{3}\.[0-9A-Za-z]{3}/[0-9A-Za-z]{4}-\d{2}`)
	rawCNPJ       = regexp.MustCompile(`\b[0-9A-Za-z]{12}\d{2}\b`)
	longDigits    = regexp.MustCompile(`\d{11,}`)
)

// MaskDocuments replaces a CPF or CNPJ in text, formatted or as a run of 11
// or more digits (or, for an alphanumeric CNPJ, a whole word of twelve
// letters, in either case, or digits and two digits), with "[redacted]".
func MaskDocuments(text string) string {
	for _, re := range []*regexp.Regexp{formattedCNPJ, formattedCPF, rawCNPJ, longDigits} {
		text = re.ReplaceAllString(text, shared.Redacted)
	}
	return text
}

// NewRefusedError returns the refusal for the provider's reasons and codes,
// with the documents in the reasons masked.
func NewRefusedError(reasons, codes []string) *RefusedError {
	masked := make([]string, len(reasons))
	for i, r := range reasons {
		masked[i] = MaskDocuments(r)
	}
	return &RefusedError{Reasons: masked, Codes: append([]string(nil), codes...)}
}

// Error describes the refusal in English, for logs: the reasons are provider
// text and not translated.
func (e *RefusedError) Error() string {
	return "shipping: Melhor Envio refused the request: " + strings.Join(e.Reasons, "; ")
}

// Is makes errors.Is(err, ErrProviderRefused) true.
func (e *RefusedError) Is(target error) bool { return target == ErrProviderRefused }

// Message is what the user reads: "O Melhor Envio recusou: {motivo}."
func (e *RefusedError) Message() string {
	return "O Melhor Envio recusou: " + strings.Join(e.Reasons, " ") + "."
}

// The pt-BR messages the use cases and their callers share
// (docs/product/design-document.md, Milestone 11 screens).
const (
	// MsgProviderUnavailable is the answer when Melhor Envio does not answer.
	MsgProviderUnavailable = "Não foi possível falar com o Melhor Envio agora. Tente de novo em instantes."
	// MsgBalance is the answer to a checkout the balance cannot pay.
	MsgBalance = "Saldo insuficiente no Melhor Envio. Adicione saldo e tente de novo."
	// MsgReconnect is the owner's reminder on Hoje and in the quote.
	MsgReconnect = "Reconecte o Melhor Envio para calcular fretes." //nolint:misspell // pt-BR: "calcular" is Portuguese, not a misspelling of "calculator"
	// MsgQuoteUnavailable is the line beside the table options when Melhor
	// Envio failed or was busy.
	MsgQuoteUnavailable = "Não foi possível calcular o frete por transportadora agora." //nolint:misspell // pt-BR: "calcular" is Portuguese, not a misspelling of "calculator"
	// MsgRecipientDocument asks for the CPF a carrier needs.
	MsgRecipientDocument = "Informe o CPF de quem recebe. Esta transportadora pede."
	// MsgCEP is the field message for a CEP that is not 8 digits.
	MsgCEP = "Confira o CEP: use 8 dígitos."
	// MsgEmptyCart is the field message for a quote of no product.
	MsgEmptyCart = "Escolha ao menos um produto para calcular o frete." //nolint:misspell // pt-BR: "calcular" is Portuguese, not a misspelling of "calculator"
)

func invalid(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
