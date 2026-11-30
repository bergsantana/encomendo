package fake

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errStoreFence is what the client fakes return for a write in a store page
// scope, where 0021's fence refuses every row of the identity tables.
var errStoreFence = errors.New("fake: new row violates row-level security policy store_fence")

// fenced reports whether ctx is a store page scope, which sees no row of
// the client tables (ADR 0033).
func fenced(ctx context.Context) bool { return appshared.ScopeFrom(ctx).Store }

// faults holds the Fail and OnCall knobs the client fakes share.
type faults struct {
	faultMu sync.Mutex
	errs    map[string]error
	hooks   map[string]func()
}

// Fail makes every later call of method return err; nil heals it.
func (f *faults) Fail(method string, err error) {
	f.faultMu.Lock()
	defer f.faultMu.Unlock()
	if f.errs == nil {
		f.errs = map[string]error{}
	}
	f.errs[method] = err
}

// OnCall runs fn before every later call of method, outside every lock, so
// fn may act as a concurrent request would; nil removes it.
func (f *faults) OnCall(method string, fn func()) {
	f.faultMu.Lock()
	defer f.faultMu.Unlock()
	if f.hooks == nil {
		f.hooks = map[string]func(){}
	}
	f.hooks[method] = fn
}

// check runs the hook of method, then returns the transaction or fault
// error of the call.
func (f *faults) check(ctx context.Context, method string) error {
	f.faultMu.Lock()
	hook := f.hooks[method]
	f.faultMu.Unlock()
	if hook != nil {
		hook()
	}
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	f.faultMu.Lock()
	defer f.faultMu.Unlock()
	return f.errs[method]
}

// ClientAccounts is an in-memory ClientAccounts with the keys of
// 0002_identity: an email (in any case) or a Google sub belongs to one
// identity at most, and an identity to an existing account. It refuses
// calls outside a fake transaction, undoes a failed transaction's writes,
// and in a store page scope sees no row and writes none.
type ClientAccounts struct {
	faults
	codes      *LoginCodes // set by UseLoginCodes: Delete takes the account's codes too, as Postgres does
	mu         sync.Mutex
	accounts   map[shared.ClientAccountID]identity.ClientAccountRecord
	identities map[string]identity.ClientIdentity // by "email:"+key or "google:"+sub
}

// NewClientAccounts returns a store with no account.
func NewClientAccounts() *ClientAccounts {
	return &ClientAccounts{
		accounts:   map[shared.ClientAccountID]identity.ClientAccountRecord{},
		identities: map[string]identity.ClientIdentity{},
	}
}

func identityKey(i identity.ClientIdentity) string {
	if i.Kind() == identity.ByGoogle {
		return "google:" + i.GoogleSub()
	}
	return "email:" + i.Email().Key()
}

// Insert implements ClientAccounts.
func (f *ClientAccounts) Insert(ctx context.Context, a *identity.ClientAccount) error {
	if err := f.check(ctx, "Insert"); err != nil {
		return err
	}
	if fenced(ctx) {
		return errStoreFence
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.accounts[a.ID()]; ok {
		return fmt.Errorf("client_accounts_pkey: %w", shared.ErrConflict)
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.accounts, a.ID())
	f.accounts[a.ID()] = identity.ClientAccountRecord{ID: a.ID(), Name: a.Name(), Version: a.Version()}
	return nil
}

// AddIdentity implements ClientAccounts.
func (f *ClientAccounts) AddIdentity(ctx context.Context, i identity.ClientIdentity) error {
	if err := f.check(ctx, "AddIdentity"); err != nil {
		return err
	}
	if fenced(ctx) {
		return errStoreFence
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.accounts[i.Account()]; !ok {
		return fmt.Errorf("client_identities_client_account_id_fkey: %w", shared.ErrInvalid)
	}
	key := identityKey(i)
	if _, ok := f.identities[key]; ok {
		return fmt.Errorf("client_identities unique key: %w", shared.ErrConflict)
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.identities, key)
	f.identities[key] = i
	return nil
}

// ByEmail implements ClientAccounts.
func (f *ClientAccounts) ByEmail(ctx context.Context, email identity.Email) (*identity.ClientAccount, error) {
	return f.byIdentity(ctx, "ByEmail", "email:"+email.Key())
}

// ByGoogleSub implements ClientAccounts.
func (f *ClientAccounts) ByGoogleSub(ctx context.Context, sub string) (*identity.ClientAccount, error) {
	return f.byIdentity(ctx, "ByGoogleSub", "google:"+sub)
}

func (f *ClientAccounts) byIdentity(ctx context.Context, method, key string) (*identity.ClientAccount, error) {
	if err := f.check(ctx, method); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	i, ok := f.identities[key]
	if !ok || fenced(ctx) {
		return nil, shared.ErrNotFound
	}
	return identity.RestoreClientAccount(f.accounts[i.Account()])
}

// ByID implements ClientAccounts.
func (f *ClientAccounts) ByID(ctx context.Context, id shared.ClientAccountID) (*identity.ClientAccount, error) {
	if err := f.check(ctx, "ByID"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.accounts[id]
	if !ok || fenced(ctx) {
		return nil, shared.ErrNotFound
	}
	return identity.RestoreClientAccount(r)
}

// Identities implements ClientAccounts.
func (f *ClientAccounts) Identities(ctx context.Context, id shared.ClientAccountID) ([]identity.ClientIdentity, error) {
	if err := f.check(ctx, "Identities"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []identity.ClientIdentity{}
	if fenced(ctx) {
		return out, nil
	}
	for _, i := range f.identities {
		if i.Account() == id {
			out = append(out, i)
		}
	}
	// Emails by key, then the Google identity: "email:" sorts before
	// "google:".
	slices.SortFunc(out, func(a, b identity.ClientIdentity) int { return strings.Compare(identityKey(a), identityKey(b)) })
	return out, nil
}

// Update implements ClientAccounts.
func (f *ClientAccounts) Update(ctx context.Context, a *identity.ClientAccount) error {
	if err := f.check(ctx, "Update"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.accounts[a.ID()]
	if !ok || fenced(ctx) || r.Version != a.Version() {
		return shared.ErrVersionConflict
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.accounts, a.ID())
	f.accounts[a.ID()] = identity.ClientAccountRecord{ID: a.ID(), Name: a.Name(), Version: r.Version + 1}
	return nil
}

// Delete implements ClientAccounts. Like client_unlink_own_orders (0025)
// it runs only in the account's own client scope, and refuses any other
// with an error matching shared.ErrForbidden. It removes the account and its
// identities; unlinking the stores' orders belongs to the order context,
// which this fake does not hold.
func (f *ClientAccounts) Delete(ctx context.Context, id shared.ClientAccountID) error {
	if err := f.check(ctx, "Delete"); err != nil {
		return err
	}
	s := appshared.ScopeFrom(ctx)
	if s.ClientAccountID != id || !s.UserID.IsZero() || !s.TenantID.IsZero() || s.Store || s.System {
		return fmt.Errorf("delete client account %v outside its own scope: %w", id, shared.ErrForbidden)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.accounts[id]; !ok {
		return shared.ErrNotFound
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.accounts, id)
	delete(f.accounts, id)
	var emails []identity.Email
	for key, i := range f.identities {
		if i.Account() == id {
			if i.Kind() != identity.ByGoogle {
				emails = append(emails, i.Email())
			}
			sharedfake.KeepOnRollback(ctx, &f.mu, f.identities, key)
			delete(f.identities, key)
		}
	}
	if f.codes != nil {
		f.codes.dropCodes(ctx, emails)
	}
	return nil
}

// UseLoginCodes links the login code store whose codes Delete removes for
// the deleted account's emails, as the Postgres adapter does.
func (f *ClientAccounts) UseLoginCodes(c *LoginCodes) { f.codes = c }

// dropCodes removes every code of emails, undone on rollback.
func (f *LoginCodes) dropCodes(ctx context.Context, emails []identity.Email) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, code := range f.codes {
		for _, e := range emails {
			if code.Email.Key() == e.Key() {
				sharedfake.KeepOnRollback(ctx, &f.mu, f.codes, id)
				delete(f.codes, id)
			}
		}
	}
}

// has reports whether the account is stored, for fake.Store's foreign key.
func (f *ClientAccounts) has(id shared.ClientAccountID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.accounts[id]
	return ok
}

// Accounts returns every stored account, for assertions.
func (f *ClientAccounts) Accounts() []identity.ClientAccountRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]identity.ClientAccountRecord, 0, len(f.accounts))
	for _, r := range f.accounts {
		out = append(out, r)
	}
	return out
}

// AllIdentities returns every stored identity, for assertions.
func (f *ClientAccounts) AllIdentities() []identity.ClientIdentity {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]identity.ClientIdentity, 0, len(f.identities))
	for _, i := range f.identities {
		out = append(out, i)
	}
	return out
}

// loginAttempt is one wrong try, as client_login_attempts stores it.
type loginAttempt struct {
	emailKey string
	ip       string
	at       time.Time
}

// LoginCodes is an in-memory LoginCodes. Like the table's CHECK it never
// counts a sixth wrong try on a code. It refuses calls outside a fake
// transaction, undoes a failed transaction's writes, and in a store page
// scope sees no row and writes none. It takes no lock: calls run one
// at a time anyway.
type LoginCodes struct {
	faults
	mu       sync.Mutex
	codes    map[identity.LoginCodeID]identity.ClientLoginCode
	attempts map[int]loginAttempt
}

// NewLoginCodes returns a store with no code.
func NewLoginCodes() *LoginCodes {
	return &LoginCodes{codes: map[identity.LoginCodeID]identity.ClientLoginCode{}, attempts: map[int]loginAttempt{}}
}

// Insert implements LoginCodes.
func (f *LoginCodes) Insert(ctx context.Context, c identity.ClientLoginCode) error {
	if err := f.check(ctx, "Insert"); err != nil {
		return err
	}
	if fenced(ctx) {
		return errStoreFence
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.codes[c.ID]; ok {
		return fmt.Errorf("client_login_codes_pkey: %w", shared.ErrConflict)
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.codes, c.ID)
	f.codes[c.ID] = c
	return nil
}

// LockNewest implements LoginCodes.
func (f *LoginCodes) LockNewest(ctx context.Context, email identity.Email) (identity.ClientLoginCode, error) {
	if err := f.check(ctx, "LockNewest"); err != nil {
		return identity.ClientLoginCode{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var newest identity.ClientLoginCode
	found := false
	for _, c := range f.codes {
		if !c.Email.Equal(email) || fenced(ctx) {
			continue
		}
		if !found || c.CreatedAt.After(newest.CreatedAt) ||
			(c.CreatedAt.Equal(newest.CreatedAt) && shared.ID(c.ID).String() > shared.ID(newest.ID).String()) {
			newest, found = c, true
		}
	}
	if !found {
		return identity.ClientLoginCode{}, shared.ErrNotFound
	}
	return newest, nil
}

// WrongAttemptsSince implements LoginCodes.
func (f *LoginCodes) WrongAttemptsSince(ctx context.Context, email identity.Email, ip string, since time.Time) (int, int, error) {
	if err := f.check(ctx, "WrongAttemptsSince"); err != nil {
		return 0, 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fromIP, total := 0, 0
	for _, a := range f.attempts {
		if a.emailKey != email.Key() || !a.at.After(since) || fenced(ctx) {
			continue
		}
		total++
		if a.ip == ip {
			fromIP++
		}
	}
	return fromIP, total, nil
}

// AddWrongAttempt implements LoginCodes.
func (f *LoginCodes) AddWrongAttempt(ctx context.Context, id identity.LoginCodeID, ip string, at time.Time) (bool, error) {
	if err := f.check(ctx, "AddWrongAttempt"); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.codes[id]
	if !ok || fenced(ctx) || c.Attempts >= identity.MaxLoginAttempts {
		return false, nil
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.codes, id)
	c.Attempts++
	f.codes[id] = c
	n := len(f.attempts)
	sharedfake.KeepOnRollback(ctx, &f.mu, f.attempts, n)
	f.attempts[n] = loginAttempt{emailKey: c.Email.Key(), ip: ip, at: at}
	return true, nil
}

// MarkUsed implements LoginCodes.
func (f *LoginCodes) MarkUsed(ctx context.Context, id identity.LoginCodeID, at time.Time) (bool, error) {
	if err := f.check(ctx, "MarkUsed"); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.codes[id]
	if !ok || fenced(ctx) || c.UsableAt(at) != nil {
		return false, nil
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.codes, id)
	c.UsedAt = at
	f.codes[id] = c
	return true, nil
}

// Codes returns every stored code, for assertions.
func (f *LoginCodes) Codes() []identity.ClientLoginCode {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]identity.ClientLoginCode, 0, len(f.codes))
	for _, c := range f.codes {
		out = append(out, c)
	}
	return out
}

// googleToken is one ID token the fake verifier accepts.
type googleToken struct {
	nonce  string
	claims identity.GoogleClaims
}

// GoogleVerifier is a GoogleVerifier that accepts only the tokens a test
// added, each with the nonce it carries.
type GoogleVerifier struct {
	mu     sync.Mutex
	tokens map[string]googleToken
	calls  int
	fail   error
}

// NewGoogleVerifier returns a verifier that accepts no token.
func NewGoogleVerifier() *GoogleVerifier { return &GoogleVerifier{tokens: map[string]googleToken{}} }

// Add makes idToken valid with nonce, saying claims.
func (g *GoogleVerifier) Add(idToken, nonce string, claims identity.GoogleClaims) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.tokens[idToken] = googleToken{nonce: nonce, claims: claims}
}

// Fail makes every later Verify return err, as when Google's keys can't be
// fetched; nil heals it.
func (g *GoogleVerifier) Fail(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fail = err
}

// Calls returns how many times Verify was called.
func (g *GoogleVerifier) Calls() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

// Verify implements GoogleVerifier.
func (g *GoogleVerifier) Verify(_ context.Context, idToken, nonce string) (identity.GoogleClaims, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	if g.fail != nil {
		return identity.GoogleClaims{}, g.fail
	}
	t, ok := g.tokens[idToken]
	if !ok || t.nonce != nonce {
		return identity.GoogleClaims{}, identity.ErrGoogleTokenInvalid
	}
	return t.claims, nil
}

// LoginCodeMailer is a LoginCodeMailer that keeps what it was asked to send.
type LoginCodeMailer struct {
	mu   sync.Mutex
	sent []appidentity.LoginCodeEmail
}

// NewLoginCodeMailer returns a mailer with nothing sent.
func NewLoginCodeMailer() *LoginCodeMailer { return &LoginCodeMailer{} }

// SendLoginCode implements LoginCodeMailer.
func (m *LoginCodeMailer) SendLoginCode(_ context.Context, e appidentity.LoginCodeEmail) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, e)
}

// Sent returns every email, oldest first.
func (m *LoginCodeMailer) Sent() []appidentity.LoginCodeEmail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.sent)
}

type oneTimeKey struct {
	purpose appidentity.OneTimePurpose
	hash    shared.SecretHash
}

type oneTimeEntry struct {
	value   string
	expires time.Time
}

// ErrBadTTL is what OneTimeTokens.Put returns for a ttl that is not more
// than zero, which Redis would refuse too.
var ErrBadTTL = errors.New("fake one-time tokens: ttl must be more than zero")

// OneTimeTokens is an in-memory OneTimeTokens on a clock: a value expires
// when the clock reaches its ttl, and Take removes it. Like Redis it needs
// no transaction and a rollback does not bring a taken value back.
type OneTimeTokens struct {
	mu      sync.Mutex
	clock   appshared.Clock
	entries map[oneTimeKey]oneTimeEntry
	fail    error
}

// NewOneTimeTokens returns an empty store that reads the time from clock.
func NewOneTimeTokens(clock appshared.Clock) *OneTimeTokens {
	return &OneTimeTokens{clock: clock, entries: map[oneTimeKey]oneTimeEntry{}}
}

// Fail makes every later call return err; nil heals it.
func (o *OneTimeTokens) Fail(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.fail = err
}

// Put implements OneTimeTokens.
func (o *OneTimeTokens) Put(_ context.Context, purpose appidentity.OneTimePurpose, hash shared.SecretHash, value string, ttl time.Duration) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return o.fail
	}
	if ttl <= 0 {
		return ErrBadTTL
	}
	o.entries[oneTimeKey{purpose, hash}] = oneTimeEntry{value: value, expires: o.clock.Now().Add(ttl)}
	return nil
}

// Take implements OneTimeTokens.
func (o *OneTimeTokens) Take(_ context.Context, purpose appidentity.OneTimePurpose, hash shared.SecretHash) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return "", o.fail
	}
	k := oneTimeKey{purpose, hash}
	e, ok := o.entries[k]
	delete(o.entries, k)
	if !ok || !o.clock.Now().Before(e.expires) {
		return "", shared.ErrNotFound
	}
	return e.value, nil
}

// Values returns every stored value, expired ones included, for checking
// what reached the store.
func (o *OneTimeTokens) Values() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]string, 0, len(o.entries))
	for _, e := range o.entries {
		out = append(out, e.value)
	}
	return out
}

// Len returns how many values are stored, expired ones included.
func (o *OneTimeTokens) Len() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.entries)
}

// CodeSendLimiter is a CodeSendLimiter that counts every email's sends. It
// allows every send until RefuseAfter sets a limit, past which, like the
// Redis limiter, it does not count a refused send.
type CodeSendLimiter struct {
	mu    sync.Mutex
	limit int // 0 for none
	sends map[string]int
	calls []string
}

// NewCodeSendLimiter returns a limiter that allows every send.
func NewCodeSendLimiter() *CodeSendLimiter { return &CodeSendLimiter{sends: map[string]int{}} }

// RefuseAfter makes Allow refuse an email once it was allowed n sends; 0
// allows every send again.
func (l *CodeSendLimiter) RefuseAfter(n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.limit = n
}

// Allow implements CodeSendLimiter.
func (l *CodeSendLimiter) Allow(_ context.Context, email identity.Email) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, email.Key())
	if l.limit > 0 && l.sends[email.Key()] >= l.limit {
		return appidentity.CodeSendLimitedError{Wait: time.Hour}
	}
	l.sends[email.Key()]++
	return nil
}

// Calls returns the key of the email of every Allow call, oldest first.
func (l *CodeSendLimiter) Calls() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.calls)
}
