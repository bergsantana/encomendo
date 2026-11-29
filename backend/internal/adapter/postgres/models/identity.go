// Package models holds the GORM persistence models of the Postgres adapter.
// Domain structs never carry ORM tags (backend/CLAUDE.md, GORM): each model
// here maps one table, with FromDomain and ToDomain converting to and from
// the aggregate. Updates name their columns, because encomendo_app has
// UPDATE only on some of them (0002, 0007).
package models

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// User maps users.
type User struct {
	ID           string `gorm:"column:id;primaryKey"`
	Email        string `gorm:"column:email"`
	Name         string `gorm:"column:name"`
	PasswordHash string `gorm:"column:password_hash"`
	Version      int    `gorm:"column:version"`
}

// TableName returns users.
func (User) TableName() string { return "users" }

// UserFromDomain returns the row of u.
func UserFromDomain(u *identity.User) User {
	return User{
		ID: u.ID().String(), Email: u.Email().String(), Name: u.Name().String(),
		PasswordHash: string(u.PasswordHash()), Version: u.Version(),
	}
}

// ToDomain rebuilds the account.
func (m User) ToDomain() (*identity.User, error) {
	id, err := parseID[shared.UserID](m.ID)
	if err != nil {
		return nil, err
	}
	return identity.RestoreUser(identity.UserRecord{
		ID: id, Name: m.Name, Email: m.Email, PasswordHash: identity.PasswordHash(m.PasswordHash), Version: m.Version,
	})
}

// RefreshFamily maps refresh_families, of either audience. The table's
// checks keep user_id set exactly for backoffice and client_account_id
// exactly for client (0002_identity).
type RefreshFamily struct {
	ID              string     `gorm:"column:id;primaryKey"`
	Audience        string     `gorm:"column:audience"`
	UserID          *string    `gorm:"column:user_id"`
	ClientAccountID *string    `gorm:"column:client_account_id"`
	RevokedAt       *time.Time `gorm:"column:revoked_at"`
}

// TableName returns refresh_families.
func (RefreshFamily) TableName() string { return "refresh_families" }

// FamilyFromDomain returns the row of f under the audience f.Audience()
// says. A family of neither audience gets none, which the table refuses.
func FamilyFromDomain(f identity.RefreshFamily) RefreshFamily {
	m := RefreshFamily{ID: shared.ID(f.ID).String(), Audience: string(f.Audience()), RevokedAt: nullTime(f.RevokedAt)}
	if !f.User.IsZero() {
		s := f.User.String()
		m.UserID = &s
	}
	if !f.ClientAccount.IsZero() {
		s := f.ClientAccount.String()
		m.ClientAccountID = &s
	}
	return m
}

// ToDomain rebuilds the family. It returns an error for a row whose owner
// does not match its audience, which the table's checks never store.
func (m RefreshFamily) ToDomain() (identity.RefreshFamily, error) {
	id, err := parseID[identity.FamilyID](m.ID)
	if err != nil {
		return identity.RefreshFamily{}, err
	}
	f := identity.RefreshFamily{ID: id, RevokedAt: zeroTime(m.RevokedAt)}
	switch aud := shared.Audience(m.Audience); {
	case aud == shared.AudienceBackoffice && m.UserID != nil && m.ClientAccountID == nil:
		f.User, err = parseID[shared.UserID](*m.UserID)
	case aud == shared.AudienceClient && m.ClientAccountID != nil && m.UserID == nil:
		f.ClientAccount, err = parseID[shared.ClientAccountID](*m.ClientAccountID)
	default:
		return identity.RefreshFamily{}, fmt.Errorf("refresh family %s: its owner does not match audience %q", m.ID, m.Audience)
	}
	if err != nil {
		return identity.RefreshFamily{}, err
	}
	return f, nil
}

// RefreshToken maps refresh_tokens, of either audience.
type RefreshToken struct {
	ID           string     `gorm:"column:id;primaryKey"`
	FamilyID     string     `gorm:"column:family_id"`
	Audience     string     `gorm:"column:audience"`
	TenantID     *string    `gorm:"column:tenant_id"`
	TokenHash    []byte     `gorm:"column:token_hash"`
	AccessJTI    string     `gorm:"column:access_jti"`
	ExpiresAt    time.Time  `gorm:"column:expires_at"`
	UsedAt       *time.Time `gorm:"column:used_at"`
	ReplacedBy   *string    `gorm:"column:replaced_by"`
	SupersededAt *time.Time `gorm:"column:superseded_at"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
}

// TableName returns refresh_tokens.
func (RefreshToken) TableName() string { return "refresh_tokens" }

// TokenFromDomain returns the row of a token of audience aud. The composite
// key (family_id, audience) refuses it unless its family has aud.
func TokenFromDomain(aud shared.Audience, t identity.RefreshToken) RefreshToken {
	m := RefreshToken{
		ID: shared.ID(t.ID).String(), FamilyID: shared.ID(t.Family).String(), Audience: string(aud),
		TokenHash: t.Hash[:], AccessJTI: t.AccessJTI.String(), ExpiresAt: t.ExpiresAt, UsedAt: nullTime(t.UsedAt),
		SupersededAt: nullTime(t.SupersededAt), CreatedAt: t.CreatedAt,
	}
	if !t.Tenant.IsZero() {
		s := t.Tenant.String()
		m.TenantID = &s
	}
	if !shared.ID(t.ReplacedBy).IsZero() {
		s := shared.ID(t.ReplacedBy).String()
		m.ReplacedBy = &s
	}
	return m
}

// ToDomain rebuilds the token.
func (m RefreshToken) ToDomain() (identity.RefreshToken, error) {
	id, err := parseID[identity.RefreshTokenID](m.ID)
	if err != nil {
		return identity.RefreshToken{}, err
	}
	family, err := parseID[identity.FamilyID](m.FamilyID)
	if err != nil {
		return identity.RefreshToken{}, err
	}
	jti, err := shared.ParseID(m.AccessJTI)
	if err != nil {
		return identity.RefreshToken{}, err
	}
	if len(m.TokenHash) != len(shared.SecretHash{}) {
		return identity.RefreshToken{}, fmt.Errorf("refresh token %s: stored hash is %d bytes", m.ID, len(m.TokenHash))
	}
	t := identity.RefreshToken{
		ID: id, Family: family, AccessJTI: jti, ExpiresAt: m.ExpiresAt.UTC(), CreatedAt: m.CreatedAt.UTC(),
		UsedAt: zeroTime(m.UsedAt), SupersededAt: zeroTime(m.SupersededAt),
	}
	copy(t.Hash[:], m.TokenHash)
	if m.TenantID != nil {
		if t.Tenant, err = parseID[shared.TenantID](*m.TenantID); err != nil {
			return identity.RefreshToken{}, err
		}
	}
	if m.ReplacedBy != nil {
		if t.ReplacedBy, err = parseID[identity.RefreshTokenID](*m.ReplacedBy); err != nil {
			return identity.RefreshToken{}, err
		}
	}
	return t, nil
}

// ResetCode maps password_reset_codes.
type ResetCode struct {
	ID        string     `gorm:"column:id;primaryKey"`
	UserID    string     `gorm:"column:user_id"`
	CodeHash  []byte     `gorm:"column:code_hash"`
	ExpiresAt time.Time  `gorm:"column:expires_at"`
	Attempts  int        `gorm:"column:attempts"`
	UsedAt    *time.Time `gorm:"column:used_at"`
	CreatedAt time.Time  `gorm:"column:created_at"`
}

// TableName returns password_reset_codes.
func (ResetCode) TableName() string { return "password_reset_codes" }

// ResetCodeFromDomain returns the row of c.
func ResetCodeFromDomain(c identity.PasswordResetCode) ResetCode {
	return ResetCode{
		ID: shared.ID(c.ID).String(), UserID: c.User.String(), CodeHash: c.Hash[:], ExpiresAt: c.ExpiresAt,
		Attempts: c.Attempts, UsedAt: nullTime(c.UsedAt), CreatedAt: c.CreatedAt,
	}
}

// ToDomain rebuilds the code.
func (m ResetCode) ToDomain() (identity.PasswordResetCode, error) {
	id, err := parseID[identity.ResetCodeID](m.ID)
	if err != nil {
		return identity.PasswordResetCode{}, err
	}
	user, err := parseID[shared.UserID](m.UserID)
	if err != nil {
		return identity.PasswordResetCode{}, err
	}
	if len(m.CodeHash) != len(identity.CodeHash{}) {
		return identity.PasswordResetCode{}, fmt.Errorf("reset code %s: stored hash is %d bytes", m.ID, len(m.CodeHash))
	}
	c := identity.PasswordResetCode{
		ID: id, User: user, CreatedAt: m.CreatedAt.UTC(), ExpiresAt: m.ExpiresAt.UTC(), Attempts: m.Attempts,
		UsedAt: zeroTime(m.UsedAt),
	}
	copy(c.Hash[:], m.CodeHash)
	return c, nil
}

// ClientAccount maps client_accounts. A client with no name has a NULL
// name: the column's check refuses an empty one.
type ClientAccount struct {
	ID      string  `gorm:"column:id;primaryKey"`
	Name    *string `gorm:"column:name"`
	Version int     `gorm:"column:version"`
}

// TableName returns client_accounts.
func (ClientAccount) TableName() string { return "client_accounts" }

// ClientAccountFromDomain returns the row of a.
func ClientAccountFromDomain(a *identity.ClientAccount) ClientAccount {
	m := ClientAccount{ID: a.ID().String(), Version: a.Version()}
	if a.Name() != "" {
		name := a.Name()
		m.Name = &name
	}
	return m
}

// ToDomain rebuilds the account.
func (m ClientAccount) ToDomain() (*identity.ClientAccount, error) {
	id, err := parseID[shared.ClientAccountID](m.ID)
	if err != nil {
		return nil, err
	}
	r := identity.ClientAccountRecord{ID: id, Version: m.Version}
	if m.Name != nil {
		r.Name = *m.Name
	}
	return identity.RestoreClientAccount(r)
}

// ClientIdentity maps client_identities: exactly one of Email and
// GoogleSub is set. The row's id is the repository's; the domain names an
// identity by its email or sub.
type ClientIdentity struct {
	ID              string  `gorm:"column:id;primaryKey"`
	ClientAccountID string  `gorm:"column:client_account_id"`
	Email           *string `gorm:"column:email"`
	GoogleSub       *string `gorm:"column:google_sub"`
}

// TableName returns client_identities.
func (ClientIdentity) TableName() string { return "client_identities" }

// ClientIdentityFromDomain returns the row of i under the row id id.
func ClientIdentityFromDomain(id shared.ID, i identity.ClientIdentity) ClientIdentity {
	m := ClientIdentity{ID: id.String(), ClientAccountID: i.Account().String()}
	switch i.Kind() {
	case identity.ByEmail:
		email := i.Email().String()
		m.Email = &email
	case identity.ByGoogle:
		sub := i.GoogleSub()
		m.GoogleSub = &sub
	}
	return m
}

// ToDomain rebuilds the identity.
func (m ClientIdentity) ToDomain() (identity.ClientIdentity, error) {
	account, err := parseID[shared.ClientAccountID](m.ClientAccountID)
	if err != nil {
		return identity.ClientIdentity{}, err
	}
	switch {
	case m.Email != nil && m.GoogleSub == nil:
		email, err := identity.ParseEmail(*m.Email)
		if err != nil {
			return identity.ClientIdentity{}, fmt.Errorf("client identity %s: stored email: %w", m.ID, err)
		}
		return identity.NewEmailIdentity(account, email)
	case m.GoogleSub != nil && m.Email == nil:
		return identity.NewGoogleIdentity(account, *m.GoogleSub)
	default:
		return identity.ClientIdentity{}, fmt.Errorf("client identity %s: neither an email nor a Google sub", m.ID)
	}
}

// LoginCode maps client_login_codes.
type LoginCode struct {
	ID        string     `gorm:"column:id;primaryKey"`
	Email     string     `gorm:"column:email"`
	CodeHash  []byte     `gorm:"column:code_hash"`
	ExpiresAt time.Time  `gorm:"column:expires_at"`
	Attempts  int        `gorm:"column:attempts"`
	UsedAt    *time.Time `gorm:"column:used_at"`
	CreatedAt time.Time  `gorm:"column:created_at"`
}

// TableName returns client_login_codes.
func (LoginCode) TableName() string { return "client_login_codes" }

// LoginCodeFromDomain returns the row of c.
func LoginCodeFromDomain(c identity.ClientLoginCode) LoginCode {
	return LoginCode{
		ID: shared.ID(c.ID).String(), Email: c.Email.String(), CodeHash: c.Hash[:], ExpiresAt: c.ExpiresAt,
		Attempts: c.Attempts, UsedAt: nullTime(c.UsedAt), CreatedAt: c.CreatedAt,
	}
}

// ToDomain rebuilds the code.
func (m LoginCode) ToDomain() (identity.ClientLoginCode, error) {
	id, err := parseID[identity.LoginCodeID](m.ID)
	if err != nil {
		return identity.ClientLoginCode{}, err
	}
	email, err := identity.ParseEmail(m.Email)
	if err != nil {
		return identity.ClientLoginCode{}, fmt.Errorf("login code %s: stored email: %w", m.ID, err)
	}
	if len(m.CodeHash) != len(identity.CodeHash{}) {
		return identity.ClientLoginCode{}, fmt.Errorf("login code %s: stored hash is %d bytes", m.ID, len(m.CodeHash))
	}
	c := identity.ClientLoginCode{
		ID: id, Email: email, CreatedAt: m.CreatedAt.UTC(), ExpiresAt: m.ExpiresAt.UTC(), Attempts: m.Attempts,
		UsedAt: zeroTime(m.UsedAt),
	}
	copy(c.Hash[:], m.CodeHash)
	return c, nil
}

// parseID reads a stored uuid as the typed id T.
func parseID[T ~[16]byte](s string) (T, error) {
	id, err := shared.ParseID(s)
	if err != nil {
		return T{}, fmt.Errorf("stored id: %w", err)
	}
	return T(id), nil
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func zeroTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}
