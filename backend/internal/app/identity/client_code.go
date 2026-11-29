package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errNoClientIP means a handler called VerifyEmailCode without the client
// IP's pseudonym: every caller would then share one per-IP budget, and one
// attacker could lock everyone out. It is a wiring bug: a 500.
var errNoClientIP = errors.New("identity: a sign-in code check needs the client IP's pseudonym")

// isIPPseudonym reports whether s has the form of ratelimit.Pseudonyms.IP,
// 64 lower-case hex digits, which client_login_attempts checks. Anything
// else is refused before any attempt: the check would fail every wrong
// try's insert and roll the count back, while a right code, which records
// no attempt, still signed in, so guesses would cost nothing (security
// review of 7.10).
func isIPPseudonym(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// RequestEmailCode ("Receber código") stores a new six-digit code for the
// email and has it emailed after the commit, off the request path. It reads
// no account, so the answer and its timing are the same for every valid
// email, with or without an account; accounts are created only by
// VerifyEmailCode (ADR 0033). It returns a ValidationError on "email" for a
// malformed or non-ASCII email (identity.ParseClientEmail), a
// CodeSendLimitedError once the email was sent its codes for the hour, and
// store or randomness failures. A failure to send is the mailer's to log.
// The per-IP limit is the handler's (docs/api/openapi.yaml); the per-email
// one is here, so the Google path counts too.
func (c *ClientService) RequestEmailCode(ctx context.Context, in EmailCodeInput) error {
	email, err := identity.ParseClientEmail(in.Email)
	if err != nil {
		return err
	}
	if err := c.allowSend(ctx, email); err != nil {
		return err
	}
	return c.sendCode(ctx, email)
}

// allowSend counts one code for email against its send limit, before
// anything is stored or sent (ADR 0033, "No residue left"). Both send paths
// call it.
func (c *ClientService) allowSend(ctx context.Context, email identity.Email) error {
	if err := c.sendLimit.Allow(ctx, email); err != nil {
		return fmt.Errorf("send a sign-in code: %w", err)
	}
	return nil
}

// sendCode stores a new code for email and emails it after the commit. Its
// callers have counted it with allowSend.
func (c *ClientService) sendCode(ctx context.Context, email identity.Email) error {
	secret, err := c.base.secrets.NewSecret(ctx)
	if err != nil {
		return fmt.Errorf("draw sign-in code: %w", err)
	}
	code := identity.LoginCodeFrom(secret)
	now := c.base.clock.Now()
	rec, err := identity.NewClientLoginCode(identity.LoginCodeID(c.base.ids.NewID()), email, identity.HashLoginCode(c.codeKey, email, code), now)
	if err != nil {
		return err
	}
	err = c.base.tx.WithinTx(publicScope(ctx), func(ctx context.Context) error {
		if err := c.codes.Insert(ctx, rec); err != nil {
			return fmt.Errorf("store sign-in code: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	c.mailer.SendLoginCode(ctx, LoginCodeEmail{To: email, Code: code})
	return nil
}

// codeAttempt is one presented code: the email, the code, the caller's IP
// pseudonym, the googleLink to finish, if any, and the time.
type codeAttempt struct {
	email identity.Email
	code  identity.LoginCode
	ip    string
	link  *pendingLink
	at    time.Time // when it was presented
}

// signIn is what a sign-in transaction decided: a refusal to return after
// the commit (so a wrong try stays counted), or the account signed in to.
type signIn struct {
	refused error
	read    clientRead
}

// VerifyEmailCode ("Entrar") checks the email's newest code and starts a
// client session, creating the account with its email identity on the
// first sign-in, once however many verifications race
// (LoginCodes.LockNewest locks the email). With in.GoogleLink it also links that Google account.
//
// It returns, before any attempt is spent, a ValidationError for a malformed
// email or code and identity.ErrGoogleTokenInvalid for a malformed link.
// Then identity.ErrCodeExpired for a code that is expired, used or never
// sent; identity.ErrCodeAttempts when the code had its five wrong tries or
// the email's budget from this IP or from any IP is spent; and
// identity.WrongCodeError, counted per (email, IP), with the tries left
// before code_attempts. A right code with a link that is unknown, expired,
// used or bound to another email is identity.ErrGoogleTokenInvalid, links
// nothing and leaves the code unused.
func (c *ClientService) VerifyEmailCode(ctx context.Context, in VerifyCodeInput) (ClientSession, error) {
	a, err := c.parseAttempt(in)
	if err != nil {
		return ClientSession{}, err
	}
	fresh, err := c.base.drawToken(ctx)
	if err != nil {
		return ClientSession{}, err
	}
	a.at = c.base.clock.Now()
	var out signIn
	err = retryOnConflict(func() error {
		return c.base.tx.WithinTx(publicScope(ctx), func(ctx context.Context) error {
			var err error
			out, err = c.verifyLocked(ctx, a, fresh)
			return err
		})
	})
	if err != nil {
		return ClientSession{}, err
	}
	if out.refused != nil {
		return ClientSession{}, out.refused
	}
	return c.issueClient(ctx, out.read, fresh, a.at)
}

func (c *ClientService) parseAttempt(in VerifyCodeInput) (codeAttempt, error) {
	email, emailErr := identity.ParseClientEmail(in.Email)
	code, codeErr := identity.ParseLoginCode(in.Code)
	if err := shared.MergeValidation(emailErr, codeErr); err != nil {
		return codeAttempt{}, err
	}
	if !isIPPseudonym(in.ClientIP) {
		return codeAttempt{}, errNoClientIP
	}
	a := codeAttempt{email: email, code: code, ip: in.ClientIP}
	if in.GoogleLink != "" {
		secret, err := shared.ParseSecret(in.GoogleLink)
		if err != nil {
			return codeAttempt{}, fmt.Errorf("malformed googleLink: %w", identity.ErrGoogleTokenInvalid)
		}
		a.link = &pendingLink{secret: secret}
	}
	return a, nil
}

// verifyLocked checks the code under its row lock and, when it is right,
// signs in. Refusals return nil errors, so the transaction commits; a bad
// link is an error, so it rolls back and the code stays unused.
func (c *ClientService) verifyLocked(ctx context.Context, a codeAttempt, fresh freshToken) (signIn, error) {
	if out, err := c.checkCode(ctx, a); err != nil || out.refused != nil {
		return out, err
	}
	acct, err := c.accountForEmail(ctx, a.email)
	if err != nil {
		return signIn{}, err
	}
	if a.link != nil {
		if err := c.finishLink(ctx, acct, a.email, a.link); err != nil {
			return signIn{}, err
		}
	}
	if err := c.startClientLogin(ctx, acct.ID(), fresh, a.at); err != nil {
		return signIn{}, err
	}
	r, err := c.read(ctx, acct)
	return signIn{read: r}, err
}

// checkCode returns the refusal for a code that may not sign in, nil after
// using up a right one, and an error for a store failure. A wrong code is
// counted before it is refused.
func (c *ClientService) checkCode(ctx context.Context, a codeAttempt) (signIn, error) {
	rec, err := c.codes.LockNewest(ctx, a.email)
	if errors.Is(err, shared.ErrNotFound) {
		return signIn{refused: identity.ErrCodeExpired}, nil
	}
	if err != nil {
		return signIn{}, fmt.Errorf("lock sign-in code: %w", err)
	}
	fromIP, total, err := c.codes.WrongAttemptsSince(ctx, a.email, a.ip, a.at.Add(-identity.LoginBudgetWindow))
	if err != nil {
		return signIn{}, fmt.Errorf("count wrong sign-in codes: %w", err)
	}
	if identity.LoginBudgetSpent(fromIP, total) {
		return signIn{refused: identity.ErrCodeAttempts}, nil
	}
	if err := rec.UsableAt(a.at); err != nil {
		return signIn{refused: err}, nil
	}
	if !rec.Matches(identity.HashLoginCode(c.codeKey, a.email, a.code)) {
		left := min(rec.AttemptsLeft(), identity.LoginBudgetPerIP-fromIP-1, identity.LoginBudgetPerEmail-total-1)
		return c.countWrong(ctx, rec, a, max(0, left))
	}
	used, err := c.codes.MarkUsed(ctx, rec.ID, a.at)
	if err != nil {
		return signIn{}, fmt.Errorf("use sign-in code: %w", err)
	}
	if !used {
		return signIn{refused: identity.ErrCodeExpired}, nil
	}
	return signIn{}, nil
}

// countWrong counts a wrong try and returns its WrongCodeError with left:
// the smallest of what the code, the email from this IP and the email from
// any IP have left after it (docs/api/openapi.yaml, attemptsLeft).
func (c *ClientService) countWrong(ctx context.Context, rec identity.ClientLoginCode, a codeAttempt, left int) (signIn, error) {
	counted, err := c.codes.AddWrongAttempt(ctx, rec.ID, a.ip, a.at)
	if err != nil {
		return signIn{}, fmt.Errorf("count wrong sign-in code: %w", err)
	}
	if !counted {
		return signIn{refused: identity.ErrCodeAttempts}, nil
	}
	return signIn{refused: identity.WrongCodeError{Left: left}}, nil
}

// accountForEmail returns the account of the email identity, creating it,
// with that identity, when there is none.
func (c *ClientService) accountForEmail(ctx context.Context, email identity.Email) (*identity.ClientAccount, error) {
	a, err := c.accounts.ByEmail(ctx, email)
	if errors.Is(err, shared.ErrNotFound) {
		return c.createAccount(ctx, email, "")
	}
	if err != nil {
		return nil, fmt.Errorf("find client account: %w", err)
	}
	return a, nil
}

// createAccount stores a new account, without a name, with the email
// identity and, when googleSub is set, the Google one. A concurrent sign-in
// that stored either first makes it fail with shared.ErrConflict, and
// retryOnConflict runs the sign-in again.
func (c *ClientService) createAccount(ctx context.Context, email identity.Email, googleSub string) (*identity.ClientAccount, error) {
	a, err := identity.NewClientAccount(shared.ClientAccountID(c.base.ids.NewID()), "")
	if err != nil {
		return nil, err
	}
	if err := c.accounts.Insert(ctx, a); err != nil {
		return nil, fmt.Errorf("insert client account: %w", err)
	}
	byEmail, err := identity.NewEmailIdentity(a.ID(), email)
	if err != nil {
		return nil, err
	}
	if err := c.accounts.AddIdentity(ctx, byEmail); err != nil {
		return nil, fmt.Errorf("add email identity: %w", err)
	}
	if googleSub == "" {
		return a, nil
	}
	return a, c.addGoogle(ctx, a.ID(), googleSub)
}

func (c *ClientService) addGoogle(ctx context.Context, account shared.ClientAccountID, sub string) error {
	byGoogle, err := identity.NewGoogleIdentity(account, sub)
	if err != nil {
		return err
	}
	if err := c.accounts.AddIdentity(ctx, byGoogle); err != nil {
		return fmt.Errorf("add Google identity: %w", err)
	}
	return nil
}
