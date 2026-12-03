package shipping

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ConnectionState is the health of the store's Melhor Envio link.
type ConnectionState string

// The two states of a connection.
const (
	ConnectionConnected      ConnectionState = "connected"
	ConnectionNeedsReconnect ConnectionState = "needs_reconnect"
)

// Sealed is a token as stored: AES-256-GCM ciphertext and the id of the key
// that sealed it. The domain never sees a plain token.
type Sealed struct {
	Ciphertext []byte
	KeyID      string
}

// Valid reports whether s holds ciphertext and a key id.
func (s Sealed) Valid() bool { return len(s.Ciphertext) > 0 && s.KeyID != "" }

// RefreshWindow: the worker refreshes a connection whose access token expires
// within 7 days (ADR 0038). RefreshTokenLife is Melhor Envio's 45 days.
const (
	RefreshWindow    = 7 * 24 * time.Hour
	RefreshTokenLife = 45 * 24 * time.Hour
)

// Connection is the store's Melhor Envio account link. Disconnecting deletes
// it. Its tokens are ciphertext; the app opens them to call Melhor Envio.
type Connection struct {
	tenant         shared.TenantID
	state          ConnectionState
	access         Sealed
	refresh        Sealed
	accessExpires  time.Time
	refreshExpires time.Time
	accountName    string
	accountEmail   string
	connectedBy    shared.UserID
	connectedAt    time.Time
	refreshedAt    time.Time
	version        int
}

// ConnectSpec is what a finished OAuth gives: the sealed tokens and who
// connected.
type ConnectSpec struct {
	Tenant                        shared.TenantID
	Access, Refresh               Sealed
	AccessExpires, RefreshExpires time.Time
	AccountName, AccountEmail     string // from Melhor Envio's /me; shown to the owner only
	By                            shared.UserID
	Now                           time.Time
}

func (s ConnectSpec) check() error {
	switch {
	case s.Tenant.IsZero() || s.By.IsZero() || s.Now.IsZero():
		return fmt.Errorf("tenant, user and time are required: %w", ErrInvalidConnection)
	case !s.Access.Valid() || !s.Refresh.Valid():
		return fmt.Errorf("both tokens must be sealed: %w", ErrInvalidConnection)
	case !s.AccessExpires.After(s.Now) || !s.RefreshExpires.After(s.Now):
		return fmt.Errorf("tokens must expire after now: %w", ErrInvalidConnection)
	}
	return nil
}

// Connect makes a connected link. It returns ErrInvalidConnection for a
// missing tenant, user or time, a token that is not sealed, or an expiry that
// is not after now.
func Connect(s ConnectSpec) (*Connection, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	return &Connection{
		tenant: s.Tenant, state: ConnectionConnected, access: s.Access, refresh: s.Refresh,
		accessExpires: s.AccessExpires, refreshExpires: s.RefreshExpires,
		accountName: s.AccountName, accountEmail: s.AccountEmail,
		connectedBy: s.By, connectedAt: s.Now, refreshedAt: s.Now, version: 1,
	}, nil
}

// ConnectionRecord is the stored form of Connection, for the repository.
type ConnectionRecord struct {
	Tenant                        shared.TenantID
	State                         ConnectionState
	Access, Refresh               Sealed
	AccessExpires, RefreshExpires time.Time
	AccountName, AccountEmail     string
	ConnectedBy                   shared.UserID
	ConnectedAt, RefreshedAt      time.Time
	Version                       int
}

// RestoreConnection rebuilds a stored link. It returns ErrInvalidConnection
// for a missing tenant, an unknown state, an unsealed token, a missing expiry
// or a version below 1.
func RestoreConnection(r ConnectionRecord) (*Connection, error) {
	if r.Tenant.IsZero() || r.Version < 1 || !r.Access.Valid() || !r.Refresh.Valid() ||
		r.AccessExpires.IsZero() || r.RefreshExpires.IsZero() || r.ConnectedBy.IsZero() ||
		(r.State != ConnectionConnected && r.State != ConnectionNeedsReconnect) {
		return nil, fmt.Errorf("tenant %s: %w", r.Tenant, ErrInvalidConnection)
	}
	return &Connection{
		tenant: r.Tenant, state: r.State, access: r.Access, refresh: r.Refresh,
		accessExpires: r.AccessExpires, refreshExpires: r.RefreshExpires,
		accountName: r.AccountName, accountEmail: r.AccountEmail,
		connectedBy: r.ConnectedBy, connectedAt: r.ConnectedAt, refreshedAt: r.RefreshedAt, version: r.Version,
	}, nil
}

// Reconnect replaces the tokens after a new OAuth: the state goes back to
// connected. It returns ErrInvalidConnection for what Connect refuses, or a
// spec for another store.
func (c *Connection) Reconnect(s ConnectSpec) error {
	if err := s.check(); err != nil {
		return err
	}
	if s.Tenant != c.tenant {
		return fmt.Errorf("another store's connection: %w", ErrInvalidConnection)
	}
	c.state, c.access, c.refresh = ConnectionConnected, s.Access, s.Refresh
	c.accessExpires, c.refreshExpires = s.AccessExpires, s.RefreshExpires
	c.accountName, c.accountEmail = s.AccountName, s.AccountEmail
	c.connectedBy, c.connectedAt, c.refreshedAt = s.By, s.Now, s.Now
	return nil
}

// Refreshed stores renewed tokens and goes back to connected. Melhor Envio
// issues a new refresh token each time, good for RefreshTokenLife from now.
// It returns ErrInvalidConnection for a token that is not sealed or an access
// expiry that is not after now.
func (c *Connection) Refreshed(access, refresh Sealed, accessExpires, now time.Time) error {
	if !access.Valid() || !refresh.Valid() || !accessExpires.After(now) {
		return fmt.Errorf("refreshed tokens: %w", ErrInvalidConnection)
	}
	c.state, c.access, c.refresh = ConnectionConnected, access, refresh
	c.accessExpires, c.refreshExpires, c.refreshedAt = accessExpires, now.Add(RefreshTokenLife), now
	return nil
}

// RefreshRefused marks the link needs_reconnect: Hoje then tells the owner to
// reconnect (docs/product/design-document.md, Milestone 11 screens).
func (c *Connection) RefreshRefused(now time.Time) {
	c.state = ConnectionNeedsReconnect
	c.refreshedAt = now
}

// Usable reports a connected link and an access token still valid at now.
func (c *Connection) Usable(now time.Time) bool {
	return c.state == ConnectionConnected && now.Before(c.accessExpires)
}

// DueForRefresh reports a link whose refresh token is still valid at now and
// whose access token expires within RefreshWindow (or has expired): connected,
// or needs_reconnect after a refused refresh that may be worth another try.
// A link whose refresh token has expired is never due: only a new OAuth
// helps.
func (c *Connection) DueForRefresh(now time.Time) bool {
	return now.Before(c.refreshExpires) && !now.Add(RefreshWindow).Before(c.accessExpires)
}

// Tenant returns the store.
func (c *Connection) Tenant() shared.TenantID { return c.tenant }

// State returns the link's state.
func (c *Connection) State() ConnectionState { return c.state }

// Access returns the sealed access token.
func (c *Connection) Access() Sealed { return c.access }

// Refresh returns the sealed refresh token.
func (c *Connection) Refresh() Sealed { return c.refresh }

// AccessExpires returns when the access token stops working.
func (c *Connection) AccessExpires() time.Time { return c.accessExpires }

// RefreshExpires returns when the refresh token stops working.
func (c *Connection) RefreshExpires() time.Time { return c.refreshExpires }

// AccountName returns the Melhor Envio account's name (the owner's view only).
func (c *Connection) AccountName() string { return c.accountName }

// AccountEmail returns the Melhor Envio account's email (the owner's view only).
func (c *Connection) AccountEmail() string { return c.accountEmail }

// ConnectedBy returns who connected the account.
func (c *Connection) ConnectedBy() shared.UserID { return c.connectedBy }

// ConnectedAt returns when the account was connected.
func (c *Connection) ConnectedAt() time.Time { return c.connectedAt }

// RefreshedAt returns when the tokens were last renewed or refused.
func (c *Connection) RefreshedAt() time.Time { return c.refreshedAt }

// Version returns the version for optimistic locking; a new link is 1.
func (c *Connection) Version() int { return c.version }

// Record returns the stored form.
func (c *Connection) Record() ConnectionRecord {
	return ConnectionRecord{
		Tenant: c.tenant, State: c.state, Access: c.access, Refresh: c.refresh,
		AccessExpires: c.accessExpires, RefreshExpires: c.refreshExpires,
		AccountName: c.accountName, AccountEmail: c.accountEmail,
		ConnectedBy: c.connectedBy, ConnectedAt: c.connectedAt, RefreshedAt: c.refreshedAt, Version: c.version,
	}
}
