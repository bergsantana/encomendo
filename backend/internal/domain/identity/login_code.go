package identity

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The client sign-in code limits (ADR 0033). A code lives as long as a
// reset code and survives as many wrong tries. The budget is counted twice
// so that one attacker can't lock the real owner out: per email and client
// IP, and per email from any IP with a higher ceiling.
const (
	// LoginCodeLifetime is how long a code works.
	LoginCodeLifetime = 10 * time.Minute
	// MaxLoginAttempts is how many wrong tries one code survives.
	MaxLoginAttempts = 5
	// LoginBudgetPerIP is how many wrong codes an email allows from one
	// client IP per LoginBudgetWindow, across all its codes.
	LoginBudgetPerIP = 10
	// LoginBudgetPerEmail is how many wrong codes an email allows from any
	// IP per LoginBudgetWindow.
	LoginBudgetPerEmail = 50
	// LoginBudgetWindow is the window both budgets count over.
	LoginBudgetWindow = 24 * time.Hour
)

// Errors of a client sign-in code a person can cause. Each matches
// shared.ErrInvalid (400); respond/problem.go gives each its own code, and
// the store app words them apart (docs/product/design-document.md,
// "Entrar (client) and Minhas encomendas").
var (
	// ErrCodeExpired means the code is older than LoginCodeLifetime, was
	// already used, or was never sent: "Código vencido. Peça um novo."
	// (400 code_expired).
	ErrCodeExpired = fmt.Errorf("identity: sign-in code expired, used or never sent: %w", shared.ErrInvalid)
	// ErrCodeAttempts means the code had MaxLoginAttempts wrong tries, or
	// the email's budget is spent: "Muitas tentativas com este código. Peça
	// um novo." (400 code_attempts).
	ErrCodeAttempts = fmt.Errorf("identity: too many wrong sign-in codes: %w", shared.ErrInvalid)
)

// ErrInvalidLoginCode means a sign-in code record was built from missing
// parts. It is a bug, so it matches no sentinel.
var ErrInvalidLoginCode = errors.New("identity: invalid client sign-in code record")

// ParseClientEmail parses the email a client signs in with: ParseEmail, and
// ASCII only. Email.Key lower-cases with Unicode rules, which fold some
// non-ASCII letters into ASCII ones (the Kelvin sign K, U+212A, into "k"),
// so a look-alike address on a domain an attacker owns would share a key,
// a code hash and an identity with the real one (security review of PR B).
// A non-ASCII address is the "contact.email"-style field error on "email".
func ParseClientEmail(s string) (Email, error) {
	e, err := ParseEmail(s)
	if err != nil {
		return Email{}, err
	}
	for i := range len(e.String()) {
		if e.String()[i] >= utf8.RuneSelf {
			return Email{}, shared.NewValidationError(shared.FieldError{Field: "email", Message: "Confira o e-mail."})
		}
	}
	return e, nil
}

// LoginCodeID identifies one emailed sign-in code.
type LoginCodeID shared.ID

// IsZero reports whether the id is unset.
func (id LoginCodeID) IsZero() bool { return shared.ID(id).IsZero() }

// LoginCode is the six-digit code emailed to a client to sign in.
type LoginCode string

// ParseLoginCode checks that s is exactly six ASCII digits. It returns a
// ValidationError on the field "code" otherwise; a well-formed wrong code is
// for the use case to count.
func ParseLoginCode(s string) (LoginCode, error) {
	if len(s) != 6 {
		return "", invalidLoginCodeField()
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return "", invalidLoginCodeField()
		}
	}
	return LoginCode(s), nil
}

func invalidLoginCodeField() error {
	return shared.NewValidationError(shared.FieldError{Field: "code", Message: "Informe o código de 6 dígitos."})
}

// LoginCodeFrom turns random bytes into a code, leading zeros kept, as
// ResetCodeFrom does.
func LoginCodeFrom(s shared.Secret) LoginCode { return LoginCode(ResetCodeFrom(s)) }

// Reveal returns the six digits, for the email. Only the mailer calls it.
func (c LoginCode) Reveal() string { return string(c) }

// String hides the code, so no %v, %s or log line prints it.
func (LoginCode) String() string { return shared.Redacted }

// GoString hides the code from %#v too.
func (LoginCode) GoString() string { return "identity.LoginCode(" + shared.Redacted + ")" }

// MarshalText hides the code from encoding/json and slog's JSON handler
// (which marshals a named string type as JSON), which would otherwise
// print its value.
func (LoginCode) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// HashLoginCode returns HMAC-SHA256(key, email key || 0x00 || code). The
// email is lower-cased (Email.Key), so changing its case never makes a new
// code space, and the zero byte keeps an email from running into the code.
// Codes are hashed with a server key for the reason reset codes are (ADR
// 0011): six digits fall to a million guesses from a leaked table.
func HashLoginCode(key []byte, email Email, code LoginCode) CodeHash {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(email.Key()))
	mac.Write([]byte{0})
	mac.Write([]byte(code))
	return CodeHash(mac.Sum(nil))
}

// ClientLoginCode is one emailed sign-in code as stored. Only the newest
// code of an email counts. The store counts attempts with one atomic update,
// never by writing this value back.
type ClientLoginCode struct {
	ID        LoginCodeID
	Email     Email
	Hash      CodeHash
	CreatedAt time.Time
	ExpiresAt time.Time
	Attempts  int       // wrong tries so far
	UsedAt    time.Time // zero until the code signed someone in
}

// NewClientLoginCode returns an unused code that expires LoginCodeLifetime
// after now. It returns ErrInvalidLoginCode for a zero id, email or hash.
func NewClientLoginCode(id LoginCodeID, email Email, hash CodeHash, now time.Time) (ClientLoginCode, error) {
	if id.IsZero() || email.IsZero() || hash == (CodeHash{}) {
		return ClientLoginCode{}, fmt.Errorf("new sign-in code: %w", ErrInvalidLoginCode)
	}
	return ClientLoginCode{ID: id, Email: email, Hash: hash, CreatedAt: now, ExpiresAt: now.Add(LoginCodeLifetime)}, nil
}

// UsableAt returns nil when the code can still be tried at now. It returns
// ErrCodeAttempts once MaxLoginAttempts wrong tries were made, and
// ErrCodeExpired when it was used or is past ExpiresAt; tries come first,
// since asking for a new code is the answer to both.
func (c ClientLoginCode) UsableAt(now time.Time) error {
	if c.Attempts >= MaxLoginAttempts {
		return ErrCodeAttempts
	}
	if !c.UsedAt.IsZero() || !now.Before(c.ExpiresAt) {
		return ErrCodeExpired
	}
	return nil
}

// AttemptsLeft is how many wrong tries the code survives after one more
// wrong try, for "Código incorreto. Você tem mais {n} tentativas.". Read it
// on the record as it was before that wrong try was counted.
func (c ClientLoginCode) AttemptsLeft() int { return max(0, MaxLoginAttempts-c.Attempts-1) }

// Matches reports whether h is the code's hash, in constant time.
func (c ClientLoginCode) Matches(h CodeHash) bool {
	return subtle.ConstantTimeCompare(c.Hash[:], h[:]) == 1
}

// LoginBudgetSpent reports whether an email may try no more codes, given
// its wrong tries in the last LoginBudgetWindow from this client IP and from
// any IP.
func LoginBudgetSpent(wrongFromIP, wrongTotal int) bool {
	return wrongFromIP >= LoginBudgetPerIP || wrongTotal >= LoginBudgetPerEmail
}

// WrongCodeError is a well-formed client sign-in code that isn't the one
// sent. Left is how many tries the code has left. It matches
// shared.ErrInvalid: 400 invalid_code with attemptsLeft.
type WrongCodeError struct{ Left int }

func (e WrongCodeError) Error() string {
	return fmt.Sprintf("identity: wrong sign-in code, %d tries left", e.Left)
}

// Unwrap makes the error match shared.ErrInvalid.
func (WrongCodeError) Unwrap() error { return shared.ErrInvalid }
