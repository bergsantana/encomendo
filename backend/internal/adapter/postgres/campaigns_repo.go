package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The constraints 0039 names, which the repositories turn into the
// campaigns context's own errors.
const (
	constraintWABA       = "whatsapp_accounts_waba_id_key"
	constraintNumber     = "whatsapp_accounts_phone_number_id_key"
	constraintOpenAceite = "consents_one_open"
	constraintOneSending = "campaigns_one_sending"
)

// pgCode returns the Postgres error code and constraint of err, or "".
func pgCode(err error) (code, constraint string) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code, pgErr.ConstraintName
	}
	return "", ""
}

// WhatsAppAccounts implements appcampaigns.Accounts on whatsapp_accounts
// (0039), in a staff or system scope of a store.
type WhatsAppAccounts struct{}

var _ appcampaigns.Accounts = (*WhatsAppAccounts)(nil)

// NewWhatsAppAccounts returns the repository.
func NewWhatsAppAccounts() *WhatsAppAccounts { return &WhatsAppAccounts{} }

// Get implements appcampaigns.Accounts.
func (*WhatsAppAccounts) Get(ctx context.Context) (*campaigns.Account, bool, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, false, err
	}
	var rows []models.WhatsAppAccount
	if err := db.Where("tenant_id = ?", tenant.String()).Limit(1).Find(&rows).Error; err != nil {
		return nil, false, wrap("read the WhatsApp account", err)
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	rec, err := rows[0].ToRecord()
	if err != nil {
		return nil, false, err
	}
	a, err := campaigns.RestoreAccount(rec)
	if err != nil {
		return nil, false, fmt.Errorf("stored WhatsApp account: %w", err)
	}
	return a, true, nil
}

// Save implements appcampaigns.Accounts.
func (*WhatsAppAccounts) Save(ctx context.Context, a *campaigns.Account) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if a.TenantID() != tenant {
		return fmt.Errorf("save another store's WhatsApp account: %w", shared.ErrForbidden)
	}
	m := models.WhatsAppAccountFromRecord(a.Record())
	if a.Version() == 0 {
		m.Version = 1
		return accountError("insert the WhatsApp account", db.Create(&m).Error)
	}
	res := db.Model(&models.WhatsAppAccount{}).Where("tenant_id = ? AND version = ?", tenant.String(), a.Version()).
		Updates(m.Update(a.Version() + 1))
	ok, err := affected(res, "update the WhatsApp account")
	if err != nil {
		return accountError("update the WhatsApp account", res.Error)
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return nil
}

// accountError maps the account's unique keys: another store's account or
// number is ErrNumberTaken; a second row of the store is a version
// conflict.
func accountError(doing string, err error) error {
	switch code, constraint := pgCode(err); {
	case err == nil:
		return nil
	case code == "23505" && (constraint == constraintWABA || constraint == constraintNumber):
		return appcampaigns.ErrNumberTaken
	case code == "23505":
		return shared.ErrVersionConflict
	}
	return wrap(doing, err)
}

// Delete implements appcampaigns.Accounts.
func (*WhatsAppAccounts) Delete(ctx context.Context) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	return wrap("delete the WhatsApp account", db.Exec(`DELETE FROM whatsapp_accounts WHERE tenant_id = ?`, tenant.String()).Error)
}

// Consents implements appcampaigns.Consents on consents (0039): staff and
// system scopes read and write; a store page scope only inserts, and its
// insert reads nothing first (RLS lets it read nothing).
type Consents struct{}

var _ appcampaigns.Consents = (*Consents)(nil)

// NewConsents returns the repository.
func NewConsents() *Consents { return &Consents{} }

// Open implements appcampaigns.Consents.
func (*Consents) Open(ctx context.Context, phones []string) (*campaigns.Consent, bool, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, false, err
	}
	if len(phones) == 0 {
		return nil, false, nil
	}
	var rows []models.Consent
	err = db.Table("consents").Select(models.ConsentColumns).
		Where("tenant_id = ? AND phone IN ? AND closed_at IS NULL", tenant.String(), phones).Limit(1).Find(&rows).Error
	if err != nil {
		return nil, false, wrap("read the open aceite", err)
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	c, _, err := restoreConsent(rows[0])
	return c, err == nil, err
}

func restoreConsent(m models.Consent) (*campaigns.Consent, int, error) {
	rec, number, err := m.ToRecord()
	if err != nil {
		return nil, 0, err
	}
	c, err := campaigns.RestoreConsent(rec)
	if err != nil {
		return nil, 0, fmt.Errorf("stored aceite %s: %w", m.ID, err)
	}
	return c, number, nil
}

// History implements appcampaigns.Consents: newest first.
func (*Consents) History(ctx context.Context, phones []string, limit int) ([]appcampaigns.ConsentLine, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	if len(phones) == 0 {
		return nil, nil
	}
	var rows []models.Consent
	err = db.Table("consents").Select(models.ConsentColumns).Where("tenant_id = ? AND phone IN ?", tenant.String(), phones).
		Order("given_at DESC, id DESC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, wrap("read the aceites", err)
	}
	out := make([]appcampaigns.ConsentLine, 0, len(rows))
	for _, m := range rows {
		c, number, err := restoreConsent(m)
		if err != nil {
			return nil, err
		}
		out = append(out, appcampaigns.ConsentLine{Consent: c, OrderNumber: number})
	}
	return out, nil
}

// Insert implements appcampaigns.Consents. One already open for the number
// is ErrConsentOpen; the failed statement leaves the transaction aborted, so
// a caller that goes on runs it in its own savepoint.
func (*Consents) Insert(ctx context.Context, c *campaigns.Consent, orderNumber int) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	s := txScope(ctx)
	staff := !s.Store && !s.TenantID.IsZero() && s.ClientAccountID.IsZero() && (!s.UserID.IsZero() || s.System)
	if (!staff && !s.Store) || c.TenantID() != s.TenantID {
		return errMetaScope
	}
	m := models.ConsentFromRecord(c.Record(), orderNumber)
	// Create without RETURNING: the store page reads no aceite.
	err = db.Exec(`INSERT INTO consents (tenant_id, id, phone, source, given_at,
		given_by, order_id, order_number, lead_id, closed_at, close_source, closed_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, m.TenantID, m.ID, m.Phone, m.Source, m.GivenAt, m.GivenBy, m.OrderID,
		m.OrderNumber, m.LeadID, m.ClosedAt, m.CloseSource, m.ClosedBy).Error
	if code, constraint := pgCode(err); code == "23505" && constraint == constraintOpenAceite {
		return appcampaigns.ErrConsentOpen
	}
	return wrap("insert the aceite", err)
}

// Close implements appcampaigns.Consents.
func (*Consents) Close(ctx context.Context, c *campaigns.Consent) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if c.IsOpen() {
		return nil
	}
	res := db.Table("consents").Where("tenant_id = ? AND id = ? AND closed_at IS NULL", tenant.String(), c.ID().String()).
		Updates(map[string]any{
			"closed_at": c.ClosedAt().UTC(), "close_source": string(c.CloseSource()), "closed_by": optUser(c.ClosedBy()),
		})
	ok, err := affected(res, "close the aceite")
	if err != nil || ok {
		return err
	}
	var n int64
	if err := db.Table("consents").Where("tenant_id = ? AND id = ?", tenant.String(), c.ID().String()).Count(&n).Error; err != nil {
		return wrap("find the aceite", err)
	}
	if n == 0 {
		return notFound("close the aceite")
	}
	return campaigns.ErrConsentClosed
}

// optUser is the user's id, or nil for the zero id.
func optUser(id shared.UserID) any {
	if id.IsZero() {
		return nil
	}
	return id.String()
}

// NewsAsking implements appcampaigns.Asking over store_asks_whatsapp_news
// (0039), in a store page scope.
type NewsAsking struct{}

var _ appcampaigns.Asking = (*NewsAsking)(nil)

// NewNewsAsking returns the reader.
func NewNewsAsking() *NewsAsking { return &NewsAsking{} }

// StoreAsks implements appcampaigns.Asking.
func (*NewsAsking) StoreAsks(ctx context.Context) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	if !txScope(ctx).Store {
		return false, errMetaScope
	}
	var asks bool
	if err := db.Raw(`SELECT store_asks_whatsapp_news()`).Row().Scan(&asks); err != nil {
		return false, wrap("read whether the store asks for WhatsApp news", err)
	}
	return asks, nil
}
