package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	_ appidentity.ClientAccounts = (*ClientAccounts)(nil)
	_ appidentity.LoginCodes     = (*LoginCodes)(nil)
	_ appidentity.RefreshTokens  = (*RefreshTokens)(nil)
)

// ClientAccounts implements appidentity.ClientAccounts on client_accounts
// and client_identities (ADR 0033). The tables are global, like the staff
// ones: their only policy besides "everyone" is 0021's store fence, so they
// work in every scope but a store page's, which reads no row and writes
// none. Emails are citext, so a lookup ignores case.
type ClientAccounts struct {
	ids appshared.IDGenerator
}

// NewClientAccounts returns the client accounts repository; ids gives the
// row ids of identities, which the domain does not name.
func NewClientAccounts(ids appshared.IDGenerator) *ClientAccounts { return &ClientAccounts{ids: ids} }

// Insert stores a new account with no identity.
func (*ClientAccounts) Insert(ctx context.Context, a *identity.ClientAccount) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.ClientAccountFromDomain(a)
	return wrap("insert client account", db.Create(&m).Error)
}

// AddIdentity stores a new way into an existing account. A taken email (in
// any case) or Google sub is an error matching shared.ErrConflict (the
// unique columns); an account that does not exist, one matching
// shared.ErrInvalid (the foreign key).
func (c *ClientAccounts) AddIdentity(ctx context.Context, i identity.ClientIdentity) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.ClientIdentityFromDomain(c.ids.NewID(), i)
	return wrap("add client identity", db.Create(&m).Error)
}

// ByEmail returns the account whose email identity is email, in any case.
func (*ClientAccounts) ByEmail(ctx context.Context, email identity.Email) (*identity.ClientAccount, error) {
	return accountBy(ctx, "i.email = ?", email.String())
}

// ByGoogleSub returns the account whose Google identity has sub.
func (*ClientAccounts) ByGoogleSub(ctx context.Context, sub string) (*identity.ClientAccount, error) {
	return accountBy(ctx, "i.google_sub = ?", sub)
}

func accountBy(ctx context.Context, cond string, value string) (*identity.ClientAccount, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var m models.ClientAccount
	err = db.Table("client_accounts AS a").Select("a.id, a.name, a.version").
		Joins("JOIN client_identities AS i ON i.client_account_id = a.id").Where(cond, value).Take(&m).Error
	if err != nil {
		return nil, wrap("read client account", err)
	}
	return m.ToDomain()
}

// ByID returns the account with this id.
func (*ClientAccounts) ByID(ctx context.Context, id shared.ClientAccountID) (*identity.ClientAccount, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var m models.ClientAccount
	if err := db.Where("id = ?", id.String()).Take(&m).Error; err != nil {
		return nil, wrap("read client account", err)
	}
	return m.ToDomain()
}

// Identities returns the account's emails sorted by their key, byte by
// byte as Go sorts them, then its Google identity. None is an empty list.
func (*ClientAccounts) Identities(ctx context.Context, id shared.ClientAccountID) ([]identity.ClientIdentity, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.ClientIdentity
	// The key is lower case, and COLLATE "C" orders bytes whatever the
	// database's collation, as the port's "by their key" means.
	if err := db.Where("client_account_id = ?", id.String()).
		Order(`google_sub IS NOT NULL, lower(email::text) COLLATE "C", id`).Find(&rows).Error; err != nil {
		return nil, wrap("read client identities", err)
	}
	out := make([]identity.ClientIdentity, 0, len(rows))
	for _, r := range rows {
		i, err := r.ToDomain()
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

// Delete removes the account id in its own client scope (0025, ADR 0034):
// client_unlink_own_orders unlinks its orders store by store, as the one
// role the guard trigger lets change orders.client_account_id; then the
// account's login codes go, by its identities' emails, and the account,
// whose identities, refresh families and tokens follow by cascade. It
// returns shared.ErrNotFound when the account is gone, and an error
// matching shared.ErrForbidden unless the transaction's scope is exactly
// that account's own: the client tables have no RLS, so this check is what
// keeps one account from deleting another (security review of step 8.8).
func (*ClientAccounts) Delete(ctx context.Context, id shared.ClientAccountID) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	if id.IsZero() || txScope(ctx) != (appshared.Scope{ClientAccountID: id}) {
		return fmt.Errorf("delete client account %v outside its own scope: %w", id, shared.ErrForbidden)
	}
	var unlinked int
	if err := db.Raw(`SELECT client_unlink_own_orders()`).Scan(&unlinked).Error; err != nil {
		return wrap("unlink the client's orders", err)
	}
	emails := db.Model(&models.ClientIdentity{}).Select("email").Where("client_account_id = ? AND email IS NOT NULL", id.String())
	if err := db.Where("email IN (?)", emails).Delete(&models.LoginCode{}).Error; err != nil {
		return wrap("delete the client's login codes", err)
	}
	res := db.Where("id = ?", id.String()).Delete(&models.ClientAccount{})
	ok, err := affected(res, "delete client account")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrNotFound
	}
	return nil
}

// Update stores a's name while the stored version is still a.Version(),
// and the next version. It returns shared.ErrVersionConflict otherwise, and
// in a store page scope, which sees no row.
func (*ClientAccounts) Update(ctx context.Context, a *identity.ClientAccount) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	var name any // NULL for no name: the column refuses ""
	if a.Name() != "" {
		name = a.Name()
	}
	res := db.Model(&models.ClientAccount{}).Where("id = ? AND version = ?", a.ID().String(), a.Version()).
		Updates(map[string]any{"name": name, "version": a.Version() + 1, "updated_at": gorm.Expr("now()")})
	ok, err := affected(res, "update client account")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return nil
}

// LoginCodes implements appidentity.LoginCodes on client_login_codes and
// client_login_attempts (ADR 0033). Like ClientAccounts it works in every
// scope but a store page's.
type LoginCodes struct{}

// NewLoginCodes returns the sign-in codes repository.
func NewLoginCodes() *LoginCodes { return &LoginCodes{} }

// errNonASCIIEmail refuses to lock an email ParseEmail would refuse.
// It matches no sentinel: only a caller that skipped ParseEmail
// passes one.
var errNonASCIIEmail = errors.New("postgres: sign-in emails are ASCII only")

// loginLockPrefix names the advisory locks of sign-in emails apart from the
// other advisory locks (photo_repo.go).
const loginLockPrefix = "client_login:"

// Insert stores a new code; the newest one of an email is its code.
func (*LoginCodes) Insert(ctx context.Context, c identity.ClientLoginCode) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.LoginCodeFromDomain(c)
	return wrap("insert login code", db.Create(&m).Error)
}

// LockNewest takes a transaction-scoped advisory lock on the email's key,
// then reads its newest code. The lock is on the email, not on a code row,
// so verifications of one email run one at a time even across a new code
// (security review of 7.6); it is taken before the read, so the read sees
// what the transaction before it committed. It returns shared.ErrNotFound,
// still holding the lock, when the email has no code.
func (*LoginCodes) LockNewest(ctx context.Context, email identity.Email) (identity.ClientLoginCode, error) {
	db, err := conn(ctx)
	if err != nil {
		return identity.ClientLoginCode{}, err
	}
	// Client emails are ASCII (identity.ParseEmail), so Key is the
	// lower case citext compares with. A non-ASCII one could lock on a key
	// that citext's own folding disagrees with, and two verifications of
	// one address would run at once: only a bug passes one, so it is a 500.
	if _, err := identity.ParseEmail(email.String()); err != nil {
		return identity.ClientLoginCode{}, errNonASCIIEmail
	}
	if err := db.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", loginLockPrefix+email.Key()).Error; err != nil {
		return identity.ClientLoginCode{}, wrap("lock sign-in email", err)
	}
	var m models.LoginCode
	if err := db.Where("email = ?", email.String()).Order("created_at DESC, id DESC").Take(&m).Error; err != nil {
		return identity.ClientLoginCode{}, wrap("read login code", err)
	}
	return m.ToDomain()
}

// WrongAttemptsSince counts the email's wrong tries after since, from ip
// and from any IP, in one statement.
func (*LoginCodes) WrongAttemptsSince(ctx context.Context, email identity.Email, ip string, since time.Time) (int, int, error) {
	db, err := conn(ctx)
	if err != nil {
		return 0, 0, err
	}
	var n struct{ FromIP, Total int }
	err = db.Raw(`SELECT count(*) FILTER (WHERE ip_pseudonym = ?) AS from_ip, count(*) AS total
		FROM client_login_attempts WHERE email = ? AND at > ?`, ip, email.String(), since).Scan(&n).Error
	if err != nil {
		return 0, 0, wrap("count wrong login attempts", err)
	}
	return n.FromIP, n.Total, nil
}

// AddWrongAttempt counts one wrong try on the code and records it for the
// budgets, in one statement: the attempts row is written only when the
// code was still under identity.MaxLoginAttempts and was counted, so the
// two can never disagree.
func (*LoginCodes) AddWrongAttempt(ctx context.Context, id identity.LoginCodeID, ip string, at time.Time) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	res := db.Exec(`WITH counted AS (
			UPDATE client_login_codes SET attempts = attempts + 1
			WHERE id = ? AND attempts < ? RETURNING email)
		INSERT INTO client_login_attempts (email, ip_pseudonym, at) SELECT email, ?, ? FROM counted`,
		shared.ID(id).String(), identity.MaxLoginAttempts, ip, at)
	return affected(res, "add wrong login attempt")
}

// MarkUsed uses the code up while it is unused, unexpired at at and under
// identity.MaxLoginAttempts.
func (*LoginCodes) MarkUsed(ctx context.Context, id identity.LoginCodeID, at time.Time) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	res := db.Model(&models.LoginCode{}).
		Where("id = ? AND used_at IS NULL AND expires_at > ? AND attempts < ?", shared.ID(id).String(), at, identity.MaxLoginAttempts).
		Update("used_at", at)
	return affected(res, "mark login code used")
}
