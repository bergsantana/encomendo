package identity_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
)

// TestLoginWithGoogle_GoogleLinkKeepsNoAddress: the googleLink's stored
// value names the email only by an HMAC tag, so no address sits in Redis
// in clear (ADR 0021; security review of 7.10), and the link still works.
func TestLoginWithGoogle_GoogleLinkKeepsNoAddress(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	need, code := c.needsCode(t, "5005", "eva@outlook.com")
	for _, v := range c.oneTime.Values() {
		if strings.Contains(strings.ToLower(v), "eva@outlook.com") {
			t.Errorf("a stored one-time value carries the address: %q", v)
		}
	}
	s, err := c.verify("EVA@outlook.com", code, ipA, need.Link.Reveal())
	if err != nil || !s.Account.Google {
		t.Errorf("the link with its code, the email in another case: %+v, %v", s.Account, err)
	}
}

// TestRequestEmailCode_SendLimitPerEmail: past the email's send limit
// nothing is stored or sent, the limit counts the email in any case, and
// another email is not held up (ADR 0033, client-email-code by email).
func TestRequestEmailCode_SendLimitPerEmail(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	c.limit.RefuseAfter(2)
	c.requestCode(t, "ana@ex.com")
	c.requestCode(t, "ANA@ex.com")
	codes, mails := len(c.codes.Codes()), len(c.codeMail.Sent())

	err := c.client.RequestEmailCode(context.Background(), appidentity.EmailCodeInput{Email: "Ana@Ex.com"})

	var limited appidentity.CodeSendLimitedError
	if !errors.As(err, &limited) || limited.Wait <= 0 {
		t.Fatalf("a third code = %v; want a CodeSendLimitedError with a wait", err)
	}
	if len(c.codes.Codes()) != codes || len(c.codeMail.Sent()) != mails {
		t.Error("a limited request stored or sent a code")
	}
	c.requestCode(t, "bia@ex.com")
	if got := c.limit.Calls(); !slices.Equal(got, []string{"ana@ex.com", "ana@ex.com", "ana@ex.com", "bia@ex.com"}) {
		t.Errorf("limiter calls = %v; want one per request, by the email's key", got)
	}
}

// TestRequestEmailCode_BadEmailIsNotCounted: a malformed email is refused
// before the limiter, so it spends no one's limit.
func TestRequestEmailCode_BadEmailIsNotCounted(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	err := c.client.RequestEmailCode(context.Background(), appidentity.EmailCodeInput{Email: "não-é-email"})
	if err == nil || len(c.limit.Calls()) != 0 {
		t.Errorf("err = %v, limiter calls = %v; want a refusal and no count", err, c.limit.Calls())
	}
}

// TestLoginWithGoogle_NeedsCodeCountsAgainstTheSendLimit: the code a Google
// sign-in sends counts against the same per-email limit, so the Google path
// can't mail an address without bound (security review of 7.6).
func TestLoginWithGoogle_NeedsCodeCountsAgainstTheSendLimit(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	c.limit.RefuseAfter(1)
	c.requestCode(t, "caio@outlook.com")
	codes, mails, links := len(c.codes.Codes()), len(c.codeMail.Sent()), c.oneTime.Len()

	_, err := c.withGoogle(t, googleClaims(t, "3003", "caio@outlook.com"))

	var limited appidentity.CodeSendLimitedError
	if !errors.As(err, &limited) {
		t.Fatalf("Google past the limit = %v; want a CodeSendLimitedError", err)
	}
	if errors.As(err, new(appidentity.GoogleNeedsEmailCodeError)) {
		t.Error("a limited Google sign-in still answered with a googleLink")
	}
	if len(c.codes.Codes()) != codes || len(c.codeMail.Sent()) != mails {
		t.Error("a limited Google sign-in stored or sent a code")
	}
	// The nonce was taken, and no googleLink was stored.
	if c.oneTime.Len() != links {
		t.Errorf("one-time tokens = %d, want %d: a limited sign-in stored a googleLink", c.oneTime.Len(), links)
	}
	if got := c.limit.Calls(); len(got) != 2 || got[1] != "caio@outlook.com" {
		t.Errorf("limiter calls = %v; want the Google path counted", got)
	}
}

// TestLoginWithGoogle_TrustedEmailSendsNoCodeAndCountsNothing: a sign-in
// that needs no code never touches the send limit.
func TestLoginWithGoogle_TrustedEmailSendsNoCodeAndCountsNothing(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	c.limit.RefuseAfter(1)
	claims := googleClaims(t, "4004", "dani@gmail.com")
	if _, err := c.withGoogle(t, claims); err != nil {
		t.Fatal(err)
	}
	if got := c.limit.Calls(); len(got) != 0 {
		t.Errorf("limiter calls = %v; want none", got)
	}
}
