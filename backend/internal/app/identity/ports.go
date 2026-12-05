package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// UseCases is the driving port: what the /auth handlers call. Every call
// that starts a session returns an AuthResult (ADR 0010).
type UseCases interface {
	SignUp(ctx context.Context, in SignUpInput) (AuthResult, error)
	Login(ctx context.Context, in LoginInput) (AuthResult, error)
	Refresh(ctx context.Context, in RefreshInput) (AuthResult, error)
	SwitchTenant(ctx context.Context, in SwitchTenantInput) (AuthResult, error)
	Logout(ctx context.Context, in LogoutInput) error
	RequestPasswordReset(ctx context.Context, in PasswordResetInput) error
	ConfirmPasswordReset(ctx context.Context, in ConfirmPasswordResetInput) error
	PreviewInvitation(ctx context.Context, token string) (InvitationPreview, error)
	AcceptInvitation(ctx context.Context, in AcceptInvitationInput) (AuthResult, error)
}

// The repository ports. The tables behind them are global, with no RLS
// (0002_identity), so they work in any scope; every method runs inside
// TxManager.WithinTx and returns appshared.ErrNoTransaction outside it. A
// missing row is shared.ErrNotFound; any other failure passes through
// unchanged, so an outage never reads as a bad token (ADR 0013).

// Users stores staff accounts.
type Users interface {
	// InsertUser stores a new account. It returns an error matching
	// shared.ErrConflict when the email already has one, in any case.
	InsertUser(ctx context.Context, u *identity.User) error
	// UserByID returns the account with this id.
	UserByID(ctx context.Context, id shared.UserID) (*identity.User, error)
	// UsersByID returns the accounts with these ids that exist, in any
	// order; unknown ids are left out.
	UsersByID(ctx context.Context, ids []shared.UserID) ([]*identity.User, error)
	// UserByEmail returns the account with this email, ignoring case.
	UserByEmail(ctx context.Context, email identity.Email) (*identity.User, error)
	// LockUserByEmail is UserByEmail with the row locked FOR UPDATE until
	// the transaction ends. Password reset takes it first, so resets of one
	// account run one at a time and logins wait for them (ADR 0013).
	LockUserByEmail(ctx context.Context, email identity.Email) (*identity.User, error)
	// PasswordHashForShare reads the account's current password hash FOR
	// SHARE. Login and invitation acceptance compare it with the hash they
	// verified, in the transaction that creates the session (ADR 0013).
	PasswordHashForShare(ctx context.Context, id shared.UserID) (identity.PasswordHash, error)
	// UpdatePassword stores u's password hash while the stored version is
	// still u.Version(), and stores the next version. It returns
	// shared.ErrVersionConflict otherwise.
	UpdatePassword(ctx context.Context, u *identity.User) error
}

// RefreshTokens stores refresh families and tokens. Its callers follow the
// lock protocol of ADR 0013: find the token, lock its family, read the token
// again, decide, then change it only with the conditional methods.
//
// Every method that reads or changes a family's tokens names the audience
// it works on, backoffice for staff and client for client accounts (ADR
// 0033), and finds, changes and returns nothing of the other: a client
// token sent to a staff route, or the reverse, is an unknown token. The use
// cases also check the family's Audience() before any write, so an adapter
// that forgot the condition still changes nothing.
type RefreshTokens interface {
	// CreateFamily stores a new live staff family. It refuses any other.
	CreateFamily(ctx context.Context, f identity.RefreshFamily) error
	// CreateClientFamily stores a new live client family (ADR 0033). It
	// refuses any other.
	CreateClientFamily(ctx context.Context, f identity.RefreshFamily) error
	// InsertRefreshToken stores a new token of an existing family of
	// audience aud; a family of another audience is refused, as the
	// composite key of 0002_identity refuses it. A client token has no
	// store.
	InsertRefreshToken(ctx context.Context, aud shared.Audience, t identity.RefreshToken) error
	// RefreshTokenByHash finds a token of audience aud by the hash of its
	// secret, whatever its state, with its family. It is the first read of
	// the protocol and may be stale by the time the family is locked.
	RefreshTokenByHash(ctx context.Context, aud shared.Audience, hash shared.SecretHash) (identity.RefreshToken, identity.RefreshFamily, error)
	// RefreshTokenByID reads a token of audience aud again, after its
	// family is locked.
	RefreshTokenByID(ctx context.Context, aud shared.Audience, id identity.RefreshTokenID) (identity.RefreshToken, error)
	// LockFamily locks the family of audience aud FOR UPDATE until the
	// transaction ends and returns it as it is then.
	LockFamily(ctx context.Context, aud shared.Audience, id identity.FamilyID) (identity.RefreshFamily, error)
	// MarkRefreshTokenUsed sets the token's first use to at, only while it
	// is neither used nor superseded, and reports whether it did.
	MarkRefreshTokenUsed(ctx context.Context, aud shared.Audience, id identity.RefreshTokenID, at time.Time) (bool, error)
	// SupersedeRefreshToken marks a token superseded by a retry at at, only
	// while it is neither used nor superseded, and reports whether it did.
	SupersedeRefreshToken(ctx context.Context, aud shared.Audience, id identity.RefreshTokenID, at time.Time) (bool, error)
	// SetSuccessor points a used token at next, a token of its family.
	SetSuccessor(ctx context.Context, aud shared.Audience, id, next identity.RefreshTokenID) error
	// RevokeFamily revokes the family at at, if it is still live, and
	// returns the access jtis of its tokens created after issuedSince, for
	// the denylist. Revoking a revoked family keeps its first revoke time.
	// Callers lock the family first (LockFamily). The jtis are read in a
	// statement that starts after the revoke, never in the same one: a
	// single statement reads with the snapshot it took before waiting for
	// the lock, and would miss the token of a rotation that committed
	// meanwhile (ADR 0013).
	RevokeFamily(ctx context.Context, aud shared.Audience, id identity.FamilyID, at, issuedSince time.Time) ([]shared.ID, error)
	// RevokeUserFamilies does RevokeFamily for every staff family of the
	// user: it locks them all FOR UPDATE first, then revokes them and reads
	// the jtis in later statements, for the same reason.
	RevokeUserFamilies(ctx context.Context, user shared.UserID, at, issuedSince time.Time) ([]shared.ID, error)
	// RevokeClientFamilies does the same for every family of the client
	// account: locked first, then revoked, then the jtis read in a later
	// statement. It never touches a staff family.
	RevokeClientFamilies(ctx context.Context, account shared.ClientAccountID, at, issuedSince time.Time) ([]shared.ID, error)
}

// ResetCodes stores password reset codes (ADR 0011).
type ResetCodes interface {
	// InsertResetCode stores a new code. It replaces the user's earlier
	// codes simply by being the newest.
	InsertResetCode(ctx context.Context, c identity.PasswordResetCode) error
	// NewestResetCode returns the user's most recent code.
	NewestResetCode(ctx context.Context, user shared.UserID) (identity.PasswordResetCode, error)
	// WrongResetAttemptsSince sums the wrong attempts on the user's codes
	// created after since.
	WrongResetAttemptsSince(ctx context.Context, user shared.UserID, since time.Time) (int, error)
	// AddWrongResetAttempt counts one wrong try on the code in one atomic
	// statement, only while it has fewer than identity.MaxResetAttempts, and
	// reports whether it did.
	AddWrongResetAttempt(ctx context.Context, id identity.ResetCodeID) (bool, error)
	// MarkResetCodeUsed uses the code up at at, only while it is unused,
	// unexpired at at and under identity.MaxResetAttempts, and reports
	// whether it did.
	MarkResetCodeUsed(ctx context.Context, id identity.ResetCodeID, at time.Time) (bool, error)
}

// PasswordHasher hashes and checks passwords with argon2id
// (adapter/auth/argon2id.go). It is slow on purpose, so use cases call it
// outside every transaction.
type PasswordHasher interface {
	// Hash returns a salted hash of password.
	Hash(ctx context.Context, password string) (identity.PasswordHash, error)
	// Verify reports whether password matches hash. For the empty hash it
	// does the same work as for a real one and reports false, so an unknown
	// email takes as long as a wrong password (ADR 0010). An error means
	// the hash is unreadable or the hasher failed, never a wrong password.
	Verify(ctx context.Context, hash identity.PasswordHash, password string) (bool, error)
}

// AccessClaims is what an access token says (docs/architecture.md 5.1).
type AccessClaims struct {
	Principal shared.Principal
	JTI       shared.ID
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// ErrAccessTokenExpired means a genuine access token, one whose signature,
// typ, kid, issuer, audience and claims all verify, whose only fault is that
// its expiry has passed. A verifier returns it joined with its own
// invalid-token error, so it is still a 401 (it matches
// shared.ErrUnauthenticated), and the authn middleware reads it to keep an
// expired token out of the per-IP count: the web client refreshes only after
// a 401, so a 429 here would end a live session (ADR 0034). A forged,
// malformed or wrong-audience token never matches it.
var ErrAccessTokenExpired = fmt.Errorf("identity: access token expired: %w", shared.ErrUnauthenticated)

// ErrIncompleteAccessClaims means claims an issuer must refuse to sign: no
// principal, a principal of neither the backoffice nor the client audience
// (a system principal is never a token's, ADR 0032), no jti, or a lifetime that is not more than zero and at most
// identity.AccessTokenLifetime. It matches no sentinel: only a bug builds
// such claims, and the denylist's window holds only if no access token
// lives longer (identity.DenylistWindow).
var ErrIncompleteAccessClaims = errors.New("identity: access claims need a principal, a jti and a lifetime of at most identity.AccessTokenLifetime")

// CheckAccessClaims returns ErrIncompleteAccessClaims for claims an issuer
// must refuse, and nil otherwise. Every AccessTokenIssuer calls it, the fake
// included, so the use case tests see the real refusals.
func CheckAccessClaims(c AccessClaims) error {
	lifetime := c.ExpiresAt.Sub(c.IssuedAt)
	if c.Principal.IsZero() || c.JTI.IsZero() || lifetime <= 0 || lifetime > identity.AccessTokenLifetime {
		return ErrIncompleteAccessClaims
	}
	if aud := c.Principal.Audience(); aud != shared.AudienceBackoffice && aud != shared.AudienceClient {
		return ErrIncompleteAccessClaims
	}
	return nil
}

// AccessTokenIssuer signs access tokens (adapter/auth/jwt.go: EdDSA with a
// kid).
type AccessTokenIssuer interface {
	// Issue returns the signed token for claims, a different one for each
	// jti. It returns ErrIncompleteAccessClaims when CheckAccessClaims
	// refuses claims, and any other error only when signing fails.
	Issue(ctx context.Context, claims AccessClaims) (string, error)
}

// Denylist stops access tokens before they expire (Redis).
type Denylist interface {
	// Deny stops the access tokens with these jtis until until. It never
	// fails the caller: the revoke in Postgres has committed by then, and
	// the adapter logs a Redis failure (ADR 0013). The service calls it
	// with a context the request's end does not cancel; the adapter must
	// not add a cancellation of its own beyond a short timeout.
	Deny(ctx context.Context, jtis []shared.ID, until time.Time)
}

// ResetCodeEmail is the "Esqueci a senha" message.
type ResetCodeEmail struct {
	To   identity.Email
	Name identity.PersonName
	Code identity.ResetCode
}

// ResetCodeMailer sends password reset codes (adapter/notify/smtp.go).
type ResetCodeMailer interface {
	// SendResetCode returns at once: delivery happens off the request path,
	// so the answer's timing never tells whether the account exists, and the
	// adapter logs a failure instead of returning it (ADR 0011). It must not
	// stop when ctx, the request's context, ends.
	SendResetCode(ctx context.Context, email ResetCodeEmail)
}

// TenantSummary names a store in a session or an invitation.
type TenantSummary struct {
	ID   shared.TenantID
	Name string
	Slug string
	// Suspended is set when the platform suspended the store: it is shown
	// in the store picker but never selected (ADR 0022).
	Suspended bool
	// Unpaid is set when the store is suspended for not paying Encomendo
	// (ADR 0049 C4): unlike a suspended one it is still selected on login,
	// refresh and switch, so its Dono can pay, and the picker marks it
	// "Pagamento pendente". Invitations to it are refused.
	Unpaid bool
}

// Membership is one store a user belongs to, with their role there.
type Membership struct {
	Tenant TenantSummary
	Role   shared.Role
}

// Memberships reads which stores a user belongs to (tenancy, through
// adapter/inproc; ADR 0011). It runs in a transaction scoped to that user
// alone, the only scope in which RLS shows a user's memberships in every
// store (ADR 0010).
type Memberships interface {
	// MembershipsOf returns the user's memberships sorted by store name,
	// then id; none is an empty list, not an error.
	MembershipsOf(ctx context.Context, user shared.UserID) ([]Membership, error)
}

// PendingInvitation is an invitation that can still be accepted.
type PendingInvitation struct {
	ID        shared.InvitationID
	Tenant    TenantSummary
	Email     identity.Email
	Role      shared.Role
	ExpiresAt time.Time
}

// Join is a user using up an invitation to join its store.
type Join struct {
	Tenant shared.TenantID
	Hash   shared.SecretHash
	User   shared.UserID
	Email  identity.Email // the user's, which must be the invited one
	At     time.Time
}

// Invitations reads and uses up invitations (tenancy, through
// adapter/inproc; ADR 0011). Both methods run in a transaction scoped to the
// invitation's store, the tenant inside the token, so RLS finds nothing in
// any other store.
type Invitations interface {
	// PendingInvitation returns the invitation whose secret has hash, if it
	// is pending at now and its sender can still manage the team. It returns
	// tenancy.ErrInvitationNotPending otherwise, the same for every case.
	PendingInvitation(ctx context.Context, tenant shared.TenantID, hash shared.SecretHash, now time.Time) (PendingInvitation, error)
	// JoinByInvitation uses the invitation up and makes the user a member
	// with its role. It returns tenancy.ErrInvitationNotPending as
	// PendingInvitation does, also when j.Email is not the invited one, and
	// tenancy.ErrAlreadyMember when the user already belongs to the store,
	// leaving the invitation pending.
	JoinByInvitation(ctx context.Context, j Join) error
}

// ClientUseCases is the driving port of client sign-in and the client
// account: what the /auth/client and /api/v1/me handlers call (ADR 0033).
// Sign-in calls are public and set their own scope; ClientProfile and
// RenameClient need a client principal.
type ClientUseCases interface {
	RequestEmailCode(ctx context.Context, in EmailCodeInput) error
	VerifyEmailCode(ctx context.Context, in VerifyCodeInput) (ClientSession, error)
	GoogleNonce(ctx context.Context) (string, error)
	LoginWithGoogle(ctx context.Context, in GoogleInput) (ClientSession, error)
	RefreshClient(ctx context.Context, in RefreshInput) (ClientSession, error)
	LogoutClient(ctx context.Context, refresh string) error
	ClientProfile(ctx context.Context) (ClientProfileView, error)
	RenameClient(ctx context.Context, name string, version int) (ClientProfileView, error)
	DeleteClientAccount(ctx context.Context, accessJTI shared.ID) error
}

// ClientAccounts stores client accounts and their identities
// (client_accounts, client_identities). Like the staff tables they are
// global; a store page scope sees and writes none of their rows (0021's
// fence). Every method runs inside TxManager.WithinTx; a missing row is
// shared.ErrNotFound.
type ClientAccounts interface {
	// Insert stores a new account with no identity yet.
	Insert(ctx context.Context, a *identity.ClientAccount) error
	// AddIdentity stores a new way into an existing account. It returns an
	// error matching shared.ErrConflict when the email (in any case) or the
	// Google sub already belongs to an identity, of any account.
	AddIdentity(ctx context.Context, i identity.ClientIdentity) error
	// ByEmail returns the account whose email identity is email, ignoring
	// case.
	ByEmail(ctx context.Context, email identity.Email) (*identity.ClientAccount, error)
	// ByGoogleSub returns the account whose Google identity has sub.
	ByGoogleSub(ctx context.Context, sub string) (*identity.ClientAccount, error)
	// ByID returns the account with this id.
	ByID(ctx context.Context, id shared.ClientAccountID) (*identity.ClientAccount, error)
	// Identities returns the account's identities: emails sorted by their
	// key, then the Google one. None is an empty list.
	Identities(ctx context.Context, id shared.ClientAccountID) ([]identity.ClientIdentity, error)
	// Update stores a's name while the stored version is still
	// a.Version(), and stores the next version. It returns
	// shared.ErrVersionConflict otherwise.
	Update(ctx context.Context, a *identity.ClientAccount) error
	// Delete removes the account id, in that account's own client scope:
	// it unlinks the account's orders in every store (each gets "O cliente
	// excluiu a conta"; the stores keep their orders and customers), then
	// deletes the account's login codes and the account, whose identities,
	// refresh families and tokens go with it (0025, ADR 0034). It returns
	// shared.ErrNotFound for an account that is gone.
	Delete(ctx context.Context, id shared.ClientAccountID) error
}

// LoginCodes stores client sign-in codes (client_login_codes) and the wrong
// tries the two budgets count (client_login_attempts, ADR 0033). Every
// method runs inside TxManager.WithinTx.
type LoginCodes interface {
	// Insert stores a new code. It replaces the email's earlier codes
	// simply by being the newest.
	Insert(ctx context.Context, c identity.ClientLoginCode) error
	// LockNewest takes a lock on the email itself, its key in any case,
	// held until the transaction ends (a transaction-scoped advisory lock
	// on the key, not the code's row), then returns its newest code. So
	// verifications of one email run one at a time even when a new code
	// arrives between them, and none reads the budgets while another is
	// about to count a wrong try: a row lock on the newest code would let
	// two run at once across a new code (security review of 7.6). It
	// returns shared.ErrNotFound when the email was sent none, still
	// holding the lock.
	LockNewest(ctx context.Context, email identity.Email) (identity.ClientLoginCode, error)
	// WrongAttemptsSince counts the email's wrong tries after since, any
	// case of it: those from the client IP pseudonym ip, and those from any
	// IP.
	WrongAttemptsSince(ctx context.Context, email identity.Email, ip string, since time.Time) (fromIP, total int, err error)
	// AddWrongAttempt counts one wrong try on the code, in one atomic
	// statement and only while it has fewer than identity.MaxLoginAttempts,
	// records it at at for the budgets of the code's email and ip, and
	// reports whether it did.
	AddWrongAttempt(ctx context.Context, id identity.LoginCodeID, ip string, at time.Time) (bool, error)
	// MarkUsed uses the code up at at, only while it is unused, unexpired
	// at at and under identity.MaxLoginAttempts, and reports whether it
	// did.
	MarkUsed(ctx context.Context, id identity.LoginCodeID, at time.Time) (bool, error)
}

// GoogleVerifier checks Google ID tokens (adapter/auth/google.go, ADR 0033).
type GoogleVerifier interface {
	// Verify checks idToken's signature against Google's keys, its issuer,
	// audience (this app's client id), azp, times, and that its nonce claim
	// is nonce, and returns what it says about its person. It returns
	// identity.ErrGoogleTokenInvalid for a token that fails any check,
	// identity.ErrGoogleEmailUnverified for a valid token whose email
	// Google has not verified, and any other error only when the check
	// could not run (Google's keys unreachable), never for a bad token. The
	// use case checks EmailVerified again, so a verifier that let one
	// through still signs no one in.
	Verify(ctx context.Context, idToken, nonce string) (identity.GoogleClaims, error)
}

// CodeSendLimiter bounds how many sign-in codes go to one email, whichever
// path sends them: "Receber código" and a Google sign-in that needs a code
// (ADR 0033, rule client-email-code by email; adapter/redis). Without it the
// Google path would mail any address without limit.
type CodeSendLimiter interface {
	// Allow counts one code for email, by its key (any case), and returns
	// nil while the email is within the limit, or a CodeSendLimitedError
	// past it; a refused send is not counted. A count it cannot make is
	// allowed (ADR 0021: limits fail open), so it returns no other error.
	Allow(ctx context.Context, email identity.Email) error
}

// CodeSendLimitedError means the email was sent as many sign-in codes as it
// may for now; Wait is how long until the next would go. It matches no
// sentinel: the handler maps it with errors.As to 429 rate_limited and its
// Retry-After (step 7.12). The answer is the same with or without an
// account, so it tells no one whether the email has one.
type CodeSendLimitedError struct {
	Wait time.Duration
}

// Error implements error; it never carries the email.
func (e CodeSendLimitedError) Error() string {
	return fmt.Sprintf("identity: too many sign-in codes for this email, next in %v", e.Wait)
}

// LoginCodeEmail is the "Seu código para entrar" message. It names no
// account: a code goes to any email, with or without one.
type LoginCodeEmail struct {
	To   identity.Email
	Code identity.LoginCode
}

// LoginCodeMailer sends client sign-in codes (adapter/notify/smtp.go).
type LoginCodeMailer interface {
	// SendLoginCode returns at once: delivery happens off the request path,
	// after the code's transaction committed, so every answer to a valid
	// email takes the same time, and the adapter logs a failure instead of
	// returning it (ADR 0033). It must not stop when ctx, the request's
	// context, ends.
	SendLoginCode(ctx context.Context, email LoginCodeEmail)
}

// OneTimePurpose names what a one-time token is for, so a value stored for
// one purpose is never taken for another.
type OneTimePurpose string

// The purposes of client sign-in (ADR 0033).
const (
	// PurposeGoogleNonce is the nonce of one Google sign-in.
	PurposeGoogleNonce OneTimePurpose = "google_nonce"
	// PurposeGoogleLink is a googleLink: a Google account and the email a
	// code was sent to, waiting for that code.
	PurposeGoogleLink OneTimePurpose = "google_link"
)

// OneTimeTokens holds short-lived, single-use values under the hash of a
// secret the server drew (Redis in step 7.10). It is not transactional: a
// value taken stays taken even if the caller's transaction rolls back.
type OneTimeTokens interface {
	// Put stores value under (purpose, hash) for ttl, which must be more
	// than zero, replacing an earlier value. It returns an error when the
	// value could not be stored, and the caller then fails the request.
	Put(ctx context.Context, purpose OneTimePurpose, hash shared.SecretHash, value string, ttl time.Duration) error
	// Take returns the value under (purpose, hash) and removes it in one
	// atomic step: of concurrent Takes of one key, one at most gets the
	// value. It returns shared.ErrNotFound when there is none or it
	// expired, and any other error only when the store failed.
	Take(ctx context.Context, purpose OneTimePurpose, hash shared.SecretHash) (string, error)
}
