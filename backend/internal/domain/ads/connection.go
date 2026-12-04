package ads

import (
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ConnectionState is the health of the store's Meta connection.
type ConnectionState string

// The states of a connection. A store with no connection has none: the row
// is deleted on "Desconectar".
const (
	// ConnectionChoosing: the token is kept, the Dono has not picked the
	// Page, the ad account and the dataset yet.
	ConnectionChoosing ConnectionState = "choosing"
	// ConnectionConnected: the picks are made and the Page is subscribed to
	// leadgen; Anúncios can run.
	ConnectionConnected ConnectionState = "connected"
	// ConnectionNeedsReconnect: Meta refused the token, or it expired. Only
	// "Conectar a Meta" again helps.
	ConnectionNeedsReconnect ConnectionState = "needs_reconnect"
)

// MaxAssetName is the longest name of a Page, ad account or dataset the
// connection keeps (docs/api/openapi.yaml, MetaAsset).
const MaxAssetName = 200

// Sealed is a token as stored: AES-256-GCM ciphertext and the id of the key
// that sealed it. The domain never sees a plain token.
type Sealed struct {
	Ciphertext []byte
	KeyID      string
}

// Valid reports whether s holds ciphertext and a key id.
func (s Sealed) Valid() bool { return len(s.Ciphertext) > 0 && s.KeyID != "" }

// Asset is a Page or a dataset at Meta: its id and its name.
type Asset struct{ ID, Name string }

// AdAccount is an ad account at Meta: its id with the act_ prefix, its name
// and the ISO currency it bills in.
type AdAccount struct{ ID, Name, Currency string }

// Choice is what the Dono picks after connecting.
type Choice struct {
	Page      Asset
	AdAccount AdAccount
	Dataset   Asset
}

// IsZero reports whether nothing is picked.
func (c Choice) IsZero() bool { return c == Choice{} }

var (
	numericID   = regexp.MustCompile(`^[0-9]{1,30}$`)
	adAccountID = regexp.MustCompile(`^act_[0-9]{1,30}$`)
)

// validName reports a name of 1 to MaxAssetName characters.
func validName(s string) bool {
	n := utf8.RuneCountInString(s)
	return n >= 1 && n <= MaxAssetName && utf8.ValidString(s)
}

// check validates the choice: Meta's id shapes, names of 1 to MaxAssetName
// characters, and an ad account in BRL. Each problem is a FieldError on the
// contract's field (pageId, adAccountId, datasetId).
func (c Choice) check() error {
	var fields []shared.FieldError
	if !numericID.MatchString(c.Page.ID) || !validName(c.Page.Name) {
		fields = append(fields, shared.FieldError{Field: "pageId", Message: "Escolha uma página da lista."})
	}
	switch {
	case !adAccountID.MatchString(c.AdAccount.ID) || !validName(c.AdAccount.Name):
		fields = append(fields, shared.FieldError{Field: "adAccountId", Message: "Escolha uma conta de anúncios da lista."})
	case c.AdAccount.Currency != Currency:
		// Product rule: budgets are centavos of BRL (ADR 0043).
		fields = append(fields, shared.FieldError{Field: "adAccountId", Message: MsgAdAccountNotBRL})
	}
	if !numericID.MatchString(c.Dataset.ID) || !validName(c.Dataset.Name) {
		fields = append(fields, shared.FieldError{Field: "datasetId", Message: "Escolha um conjunto de dados da lista."})
	}
	if len(fields) > 0 {
		return shared.NewValidationError(fields...)
	}
	return nil
}

// MsgAdAccountNotBRL is the refusal of an ad account that does not bill in
// reais (docs/api/openapi.yaml, chooseMetaAssets).
const MsgAdAccountNotBRL = "A conta de anúncios precisa estar em reais (BRL)."

// Connection is the store's Meta connection (ADR 0043): the sealed token of
// the store's Business Integration System User, the store's own Meta
// business, and what the Dono picked. Disconnecting deletes it.
type Connection struct {
	tenant       shared.TenantID
	state        ConnectionState
	token        Sealed
	tokenExpires time.Time
	businessID   string
	choice       Choice
	connectedBy  shared.UserID
	connectedAt  time.Time
	version      int
}

// ConnectSpec is what a finished Facebook Login for Business gives: the
// sealed token, when it expires (zero for a token that does not), the
// store's Meta business id (client_business_id) and who connected.
type ConnectSpec struct {
	Tenant       shared.TenantID
	Token        Sealed
	TokenExpires time.Time
	BusinessID   string
	By           shared.UserID
	Now          time.Time
}

func (s ConnectSpec) check() error {
	switch {
	case s.Tenant.IsZero() || s.By.IsZero() || s.Now.IsZero():
		return fmt.Errorf("tenant, user and time are required: %w", ErrInvalidConnection)
	case !s.Token.Valid():
		return fmt.Errorf("the token must be sealed: %w", ErrInvalidConnection)
	case !numericID.MatchString(s.BusinessID):
		return fmt.Errorf("the Meta business id must be numeric: %w", ErrInvalidConnection)
	case !s.TokenExpires.IsZero() && !s.TokenExpires.After(s.Now):
		return fmt.Errorf("the token must expire after now: %w", ErrInvalidConnection)
	}
	return nil
}

// Connect makes a new connection in the choosing state, at version 0: not
// stored yet, so a repository inserts it and never writes it over a row that
// is there (or was deleted meanwhile, by "Desconectar"). It returns
// ErrInvalidConnection for a missing tenant, user or time, a token that is
// not sealed, a business id that is not Meta's, or an expiry not after now.
func Connect(s ConnectSpec) (*Connection, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	return &Connection{
		tenant: s.Tenant, state: ConnectionChoosing, token: s.Token, tokenExpires: s.TokenExpires,
		businessID: s.BusinessID, connectedBy: s.By, connectedAt: s.Now,
	}, nil
}

// Reconnect replaces the token after a new login. The connection goes back
// to choosing and forgets the picks: the new login may reach another
// business, and every pick is checked against what it reaches. It returns
// ErrInvalidConnection for what Connect refuses, or a spec of another store.
func (c *Connection) Reconnect(s ConnectSpec) error {
	if err := s.check(); err != nil {
		return err
	}
	if s.Tenant != c.tenant {
		return fmt.Errorf("another store's connection: %w", ErrInvalidConnection)
	}
	c.state, c.token, c.tokenExpires, c.businessID = ConnectionChoosing, s.Token, s.TokenExpires, s.BusinessID
	c.choice, c.connectedBy, c.connectedAt = Choice{}, s.By, s.Now
	return nil
}

// Choose keeps the Dono's picks and makes the connection connected. The
// caller checked each id against what Meta lists for the token and
// subscribed the Page to leadgen. It returns ErrReconnectNeeded for a
// connection Meta refused or whose token expired at now, and a
// ValidationError on pageId, adAccountId or datasetId for a pick that is not
// Meta's shape or an ad account that is not in BRL.
func (c *Connection) Choose(choice Choice, now time.Time) error {
	if !c.Usable(now) {
		return ErrReconnectNeeded
	}
	if err := choice.check(); err != nil {
		return err
	}
	c.choice, c.state = choice, ConnectionConnected
	return nil
}

// Refused marks the connection needs_reconnect: Meta refused its token.
// The picks are kept, so the screen still names them.
func (c *Connection) Refused() { c.state = ConnectionNeedsReconnect }

// Usable reports a connection whose token Meta has not refused and has not
// expired at now.
func (c *Connection) Usable(now time.Time) bool {
	return c.state != ConnectionNeedsReconnect && (c.tokenExpires.IsZero() || now.Before(c.tokenExpires))
}

// StateAt returns the state as the store sees it at now: a token past its
// expiry is needs_reconnect even before anything called Meta with it.
func (c *Connection) StateAt(now time.Time) ConnectionState {
	if !c.Usable(now) {
		return ConnectionNeedsReconnect
	}
	return c.state
}

// Tenant returns the store.
func (c *Connection) Tenant() shared.TenantID { return c.tenant }

// State returns the stored state.
func (c *Connection) State() ConnectionState { return c.state }

// Token returns the sealed token.
func (c *Connection) Token() Sealed { return c.token }

// TokenExpires returns when the token stops working; zero when it does not.
func (c *Connection) TokenExpires() time.Time { return c.tokenExpires }

// BusinessID returns the store's Meta business (client_business_id).
func (c *Connection) BusinessID() string { return c.businessID }

// Choice returns the picks; zero while choosing.
func (c *Connection) Choice() Choice { return c.choice }

// ConnectedBy returns who connected.
func (c *Connection) ConnectedBy() shared.UserID { return c.connectedBy }

// ConnectedAt returns when the last login finished.
func (c *Connection) ConnectedAt() time.Time { return c.connectedAt }

// Version returns the version for optimistic locking: 0 for a connection
// Connect made and no repository stored yet, 1 or more once stored.
func (c *Connection) Version() int { return c.version }

// ConnectionRecord is the stored form of Connection, for the repository.
type ConnectionRecord struct {
	Tenant       shared.TenantID
	State        ConnectionState
	Token        Sealed
	TokenExpires time.Time
	BusinessID   string
	Choice       Choice
	ConnectedBy  shared.UserID
	ConnectedAt  time.Time
	Version      int
}

// Record returns the stored form.
func (c *Connection) Record() ConnectionRecord {
	return ConnectionRecord{
		Tenant: c.tenant, State: c.state, Token: c.token, TokenExpires: c.tokenExpires, BusinessID: c.businessID,
		Choice: c.choice, ConnectedBy: c.connectedBy, ConnectedAt: c.connectedAt, Version: c.version,
	}
}

// RestoreConnection rebuilds a stored connection. It returns
// ErrInvalidConnection for a missing tenant or author, an unknown state, an
// unsealed token, a business id that is not Meta's, a version below 1, a
// connected state without picks, a choosing state with picks, or picks that
// are not valid.
func RestoreConnection(r ConnectionRecord) (*Connection, error) {
	bad := r.Tenant.IsZero() || r.ConnectedBy.IsZero() || r.Version < 1 || !r.Token.Valid() || !numericID.MatchString(r.BusinessID)
	switch r.State {
	case ConnectionChoosing:
		bad = bad || !r.Choice.IsZero()
	case ConnectionConnected:
		bad = bad || r.Choice.IsZero()
	case ConnectionNeedsReconnect:
	default:
		bad = true
	}
	if !bad && !r.Choice.IsZero() && r.Choice.check() != nil {
		bad = true
	}
	if bad {
		return nil, fmt.Errorf("tenant %s: %w", r.Tenant, ErrInvalidConnection)
	}
	return &Connection{
		tenant: r.Tenant, state: r.State, token: r.Token, tokenExpires: r.TokenExpires, businessID: r.BusinessID,
		choice: r.Choice, connectedBy: r.ConnectedBy, connectedAt: r.ConnectedAt, version: r.Version,
	}, nil
}
