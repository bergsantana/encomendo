package identity

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestParseLoginCode(t *testing.T) {
	t.Parallel()

	if c, err := ParseLoginCode("004213"); err != nil || c.Reveal() != "004213" {
		t.Errorf("ParseLoginCode(004213) = %q, %v", c, err)
	}
	for _, bad := range []string{"", "12345", "1234567", "12a456", " 123456", "١٢٣٤٥٦"} {
		_, err := ParseLoginCode(bad)
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Field != "code" || ve.Fields[0].Message != "Informe o código de 6 dígitos." {
			t.Errorf("ParseLoginCode(%q) = %v, want the code field error", bad, err)
		}
	}
}

func TestLoginCodeFrom_SixDigits(t *testing.T) {
	t.Parallel()

	var s shared.Secret
	s[7] = 42
	code := LoginCodeFrom(s)
	if code.Reveal() != "000042" {
		t.Errorf("LoginCodeFrom = %q, want 000042", code.Reveal())
	}
}

func TestLoginCode_StringIsRedacted(t *testing.T) {
	t.Parallel()

	code := LoginCode("482913")
	for _, out := range []string{fmt.Sprint(code), fmt.Sprintf("%v %s %#v", code, code, code)} {
		if strings.Contains(out, "482913") {
			t.Errorf("printed %q", out)
		}
	}
}

func TestHashLoginCode_DependsOnEmailAndKey(t *testing.T) {
	t.Parallel()

	key := []byte("a server key of at least 32 bytes!")
	ana, bia := mustEmail(t, "ana@example.com"), mustEmail(t, "bia@example.com")
	code := LoginCode("482913")

	base := HashLoginCode(key, ana, code)
	if base != HashLoginCode(key, mustEmail(t, "Ana@Example.COM"), code) {
		t.Error("the email's case changed the hash")
	}
	if base == HashLoginCode(key, bia, code) {
		t.Error("two emails hash one code alike")
	}
	if base == HashLoginCode([]byte("another server key of 32 bytes!!!"), ana, code) {
		t.Error("the key did not change the hash")
	}
	if base == HashLoginCode(key, ana, LoginCode("482914")) {
		t.Error("two codes hash alike")
	}
}

func TestNewClientLoginCode(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	id := LoginCodeID(shared.NewV7(1, [10]byte{1}))
	email := mustEmail(t, "ana@example.com")
	c, err := NewClientLoginCode(id, email, CodeHash{1}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !c.ExpiresAt.Equal(now.Add(10 * time.Minute)) {
		t.Errorf("ExpiresAt = %v", c.ExpiresAt)
	}
	for name, build := range map[string]func() error{
		"no id":    func() error { _, err := NewClientLoginCode(LoginCodeID{}, email, CodeHash{1}, now); return err },
		"no email": func() error { _, err := NewClientLoginCode(id, Email{}, CodeHash{1}, now); return err },
		"no hash":  func() error { _, err := NewClientLoginCode(id, email, CodeHash{}, now); return err },
	} {
		if err := build(); !errors.Is(err, ErrInvalidLoginCode) {
			t.Errorf("%s: %v, want ErrInvalidLoginCode", name, err)
		}
	}
}

func TestClientLoginCode_UsableAt(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	fresh := ClientLoginCode{CreatedAt: now, ExpiresAt: now.Add(LoginCodeLifetime)}
	tests := []struct {
		name string
		code ClientLoginCode
		at   time.Time
		want error
	}{
		{"fresh", fresh, now, nil},
		{"four wrong tries", withAttempts(fresh, 4), now, nil},
		{"five wrong tries", withAttempts(fresh, 5), now, ErrCodeAttempts},
		{"at expiry", fresh, now.Add(LoginCodeLifetime), ErrCodeExpired},
		{"used", ClientLoginCode{ExpiresAt: fresh.ExpiresAt, UsedAt: now}, now, ErrCodeExpired},
		{"tries before expiry", withAttempts(fresh, 5), now.Add(time.Hour), ErrCodeAttempts},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.code.UsableAt(tt.at); !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
				t.Errorf("UsableAt = %v, want %v", err, tt.want)
			}
		})
	}
	for _, err := range []error{ErrCodeExpired, ErrCodeAttempts, WrongCodeError{Left: 2}} {
		if !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%v does not match shared.ErrInvalid", err)
		}
	}
}

func withAttempts(c ClientLoginCode, n int) ClientLoginCode {
	c.Attempts = n
	return c
}

func TestClientLoginCode_AttemptsLeftAndMatches(t *testing.T) {
	t.Parallel()

	c := ClientLoginCode{Hash: CodeHash{7}}
	if got := c.AttemptsLeft(); got != 4 {
		t.Errorf("AttemptsLeft of a fresh code = %d, want 4", got)
	}
	if got := withAttempts(c, 4).AttemptsLeft(); got != 0 {
		t.Errorf("AttemptsLeft after four = %d, want 0", got)
	}
	if got := withAttempts(c, 9).AttemptsLeft(); got != 0 {
		t.Errorf("AttemptsLeft never goes below zero, got %d", got)
	}
	if !c.Matches(CodeHash{7}) || c.Matches(CodeHash{8}) {
		t.Error("Matches is wrong")
	}
	if !strings.Contains(WrongCodeError{Left: 3}.Error(), "3") {
		t.Error("WrongCodeError does not say how many tries are left")
	}
}

func TestLoginBudgetSpent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		fromIP, total int
		want          bool
	}{
		{0, 0, false},
		{9, 9, false},
		{10, 10, true},
		{0, 49, false},
		{3, 50, true},
	}
	for _, tt := range tests {
		if got := LoginBudgetSpent(tt.fromIP, tt.total); got != tt.want {
			t.Errorf("LoginBudgetSpent(%d, %d) = %v, want %v", tt.fromIP, tt.total, got, tt.want)
		}
	}
}

func TestGoogleClaims_EmailTrusted(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		claims GoogleClaims
		want   bool
	}{
		{"a verified Gmail address", GoogleClaims{Email: mustEmail(t, "ana@gmail.com"), EmailVerified: true}, true},
		{"an unverified Gmail address", GoogleClaims{Email: mustEmail(t, "ana@gmail.com")}, false},
		{"a Workspace domain the token names", GoogleClaims{Email: mustEmail(t, "ana@loja.com.br"), EmailVerified: true, HostedDomain: "Loja.com.br"}, true},
		{"another domain with no hd", GoogleClaims{Email: mustEmail(t, "ana@loja.com.br"), EmailVerified: true}, false},
		{"an hd that is not the email's domain", GoogleClaims{Email: mustEmail(t, "ana@outra.com"), EmailVerified: true, HostedDomain: "loja.com.br"}, false},
		{"gmail as a subdomain", GoogleClaims{Email: mustEmail(t, "ana@gmail.com.evil.io"), EmailVerified: true}, false},
		{"no email", GoogleClaims{EmailVerified: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.claims.EmailTrusted(); got != tt.want {
				t.Errorf("EmailTrusted = %v, want %v", got, tt.want)
			}
		})
	}
	if !errors.Is(ErrGoogleTokenInvalid, shared.ErrInvalid) || !errors.Is(ErrGoogleEmailUnverified, shared.ErrInvalid) {
		t.Error("the Google errors must match shared.ErrInvalid")
	}
}

func TestNewClientRefreshFamily(t *testing.T) {
	t.Parallel()

	id := FamilyID(shared.NewV7(1, [10]byte{1}))
	account := shared.ClientAccountID(shared.NewV7(2, [10]byte{2}))
	f, err := NewClientRefreshFamily(id, account)
	if err != nil {
		t.Fatal(err)
	}
	if f.Audience() != shared.AudienceClient || !f.User.IsZero() || f.ClientAccount != account {
		t.Errorf("family = %+v", f)
	}
	staff, err := NewRefreshFamily(id, shared.UserID(shared.NewV7(3, [10]byte{3})))
	if err != nil || staff.Audience() != shared.AudienceBackoffice {
		t.Errorf("a staff family = %+v, %v", staff, err)
	}
	for name, build := range map[string]func() error{
		"no id":      func() error { _, err := NewClientRefreshFamily(FamilyID{}, account); return err },
		"no account": func() error { _, err := NewClientRefreshFamily(id, shared.ClientAccountID{}); return err },
	} {
		if err := build(); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestParseClientEmail_ASCIIOnly(t *testing.T) {
	t.Parallel()

	if e, err := ParseClientEmail("Ana@Example.com"); err != nil || e.Key() != "ana@example.com" {
		t.Errorf("ParseClientEmail = %v, %v", e, err)
	}
	// The Kelvin sign lower-cases to "k": bob@\u212Ait.com would share a key
	// with bob@kit.com (security review of PR B).
	for _, bad := range []string{"bob@\u212Ait.com", "joão@example.com", "não é email"} {
		_, err := ParseClientEmail(bad)
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Field != "email" {
			t.Errorf("ParseClientEmail(%q) = %v, want the email field error", bad, err)
		}
	}
	kelvin := GoogleClaims{Email: mustEmail(t, "bob@\u212Ait.com"), EmailVerified: true, HostedDomain: "\u212Ait.com"}
	if kelvin.EmailTrusted() {
		t.Error("a non-ASCII Google email is trusted")
	}
}

// slog's JSON handler marshals a named string type with encoding/json,
// so MarshalText covers it too.
func TestCodes_NeverPrintThroughJSON(t *testing.T) {
	t.Parallel()

	for _, v := range []any{LoginCode("482913"), ResetCode("482913")} {
		out, err := json.Marshal(map[string]any{"code": v})
		if err != nil || strings.Contains(string(out), "482913") {
			t.Errorf("json = %s, %v", out, err)
		}
	}
}

func TestRefreshFamily_AudienceIsStrict(t *testing.T) {
	t.Parallel()

	user := shared.UserID(shared.NewV7(4, [10]byte{4}))
	account := shared.ClientAccountID(shared.NewV7(5, [10]byte{5}))
	if got := (RefreshFamily{User: user, ClientAccount: account}).Audience(); got != "" {
		t.Errorf("a family of both = %q, want none", got)
	}
	if got := (RefreshFamily{}).Audience(); got != "" {
		t.Errorf("a family of neither = %q, want none", got)
	}
}
