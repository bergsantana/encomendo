package postgres

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// errShippingScope is what a call that needs a staff or system scope of a
// store returns in any other scope. RLS would show the store page nothing,
// which a read can't tell from an empty store, so the repositories refuse
// first. The error matches no sentinel: it is a bug of the caller (ADR 0009).
var errShippingScope = errors.New("postgres: the shipping tables need a staff or system scope of a store")

// errShippingStoreScope is the same for the calls of the store page.
var errShippingStoreScope = errors.New("postgres: this shipping read needs a store page scope")

// shippingScope returns the transaction's connection and its store, for a
// staff scope or the worker's system scope. The store page, a client scope
// and the empty scope are refused: shipping_settings, shipping_connections,
// shipments and shipment_events are fenced off from them (0030).
func shippingScope(ctx context.Context) (*gorm.DB, shared.TenantID, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, shared.TenantID{}, err
	}
	s := txScope(ctx)
	if s.Store || s.TenantID.IsZero() || (s.UserID.IsZero() && !s.System) {
		return nil, shared.TenantID{}, errShippingScope
	}
	return db, s.TenantID, nil
}

// storeOwned refuses an aggregate of another store than the scope's.
func storeOwned(have, want shared.TenantID, what string) error {
	if have != want {
		return fmt.Errorf("%s of another store: %w", what, shared.ErrForbidden)
	}
	return nil
}

// ShippingSettings implements appshipping.SettingsRepo on shipping_settings
// and shipping_rules (0030).
type ShippingSettings struct{}

var _ appshipping.SettingsRepo = (*ShippingSettings)(nil)

// NewShippingSettings returns the settings repository.
func NewShippingSettings() *ShippingSettings { return &ShippingSettings{} }

// Get implements appshipping.SettingsRepo: the store's settings with their
// rules in order, or shipping.NewSettings when it saved none.
func (*ShippingSettings) Get(ctx context.Context) (*shipping.Settings, error) {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.ShippingSettings
	if err := db.Where("tenant_id = ?", tenant.String()).Limit(1).Find(&rows).Error; err != nil {
		return nil, wrap("read the shipping settings", err)
	}
	if len(rows) == 0 {
		return shipping.NewSettings(tenant), nil
	}
	rec, err := rows[0].ToRecord()
	if err != nil {
		return nil, fmt.Errorf("stored shipping settings are invalid: %s", err.Error())
	}
	if rec.Rules, err = readRules(db, tenant); err != nil {
		return nil, err
	}
	return restoreSettings(rec)
}

func restoreSettings(rec shipping.SettingsRecord) (*shipping.Settings, error) {
	s, err := shipping.RestoreSettings(rec)
	if err != nil {
		return nil, fmt.Errorf("stored shipping settings are invalid: %s", err.Error())
	}
	return s, nil
}

// readRules reads the store's Tabela de frete in order.
func readRules(db *gorm.DB, tenant shared.TenantID) ([]shipping.RuleInput, error) {
	var rows []models.ShippingRule
	err := db.Table("shipping_rules").Select(models.ShippingRuleColumns).
		Where("tenant_id = ?", tenant.String()).Order("position").Scan(&rows).Error
	if err != nil {
		return nil, wrap("read the Tabela de frete", err)
	}
	out := make([]shipping.RuleInput, len(rows))
	for i, r := range rows {
		if out[i], err = r.ToInput(); err != nil {
			return nil, fmt.Errorf("stored rule is invalid: %s", err.Error())
		}
	}
	return out, nil
}

// Save implements appshipping.SettingsRepo. The settings must be of the
// scope's store. A save raises the stored version by one, the first save
// included (it stores version 2), so a screen that read before another's
// first save can never save over it: a version that is not the stored one is
// shared.ErrVersionConflict. The rules are deleted and inserted again in the
// same transaction.
func (*ShippingSettings) Save(ctx context.Context, s *shipping.Settings) error {
	db, tenant, rec, err := settingsWrite(ctx, s)
	if err != nil {
		return err
	}
	row := models.ShippingSettingsFromRecord(rec, rec.Version+1)
	if err := writeSettings(db, tenant, rec.Version, row.Columns()); err != nil {
		return err
	}
	return replaceRules(db, tenant, rec.Rules)
}

// SaveOrigin implements appshipping.SettingsRepo: the sender's columns and
// the switch only, with Save's version lock. The rules are not touched, so a
// sender's save writes no shipping_rules row and the audit log has none.
func (*ShippingSettings) SaveOrigin(ctx context.Context, s *shipping.Settings) error {
	db, tenant, rec, err := settingsWrite(ctx, s)
	if err != nil {
		return err
	}
	return writeSettings(db, tenant, rec.Version, models.ShippingSettingsFromRecord(rec, rec.Version+1).OriginColumns())
}

// SavePostingFee implements appshipping.SettingsRepo: the two fee columns
// only (0031, ADR 0040), with Save's version lock. Nothing an Admin cannot
// edit is written, so the audit log shows the fee change alone.
func (*ShippingSettings) SavePostingFee(ctx context.Context, s *shipping.Settings) error {
	db, tenant, rec, err := settingsWrite(ctx, s)
	if err != nil {
		return err
	}
	return writeSettings(db, tenant, rec.Version, models.ShippingSettingsFromRecord(rec, rec.Version+1).FeeColumns())
}

// settingsWrite checks the scope and that the settings are its store's.
func settingsWrite(ctx context.Context, s *shipping.Settings) (*gorm.DB, shared.TenantID, shipping.SettingsRecord, error) {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return nil, shared.TenantID{}, shipping.SettingsRecord{}, err
	}
	if err := storeOwned(s.Tenant(), tenant, "shipping settings"); err != nil {
		return nil, shared.TenantID{}, shipping.SettingsRecord{}, err
	}
	return db, tenant, s.Record(), nil
}

// writeSettings writes cols at version+1 when the row is at version, or
// inserts the row with cols (every other column at its default) when the
// store has none and the settings were read as new (version 1). Any other
// case is shared.ErrVersionConflict, and so is the loser of two first saves
// at once: the insert does nothing on the existing row, never a 500.
func writeSettings(db *gorm.DB, tenant shared.TenantID, version int, cols map[string]any) error {
	upd := maps.Clone(cols)
	upd["version"], upd["updated_at"] = version+1, gorm.Expr("now()")
	res := db.Table("shipping_settings").Where("tenant_id = ? AND version = ?", tenant.String(), version).Updates(upd)
	ok, err := affected(res, "update the shipping settings")
	if err != nil || ok {
		return err
	}
	if version != 1 {
		return shared.ErrVersionConflict
	}
	ins := maps.Clone(cols)
	ins["tenant_id"], ins["version"] = tenant.String(), version+1
	res = db.Table("shipping_settings").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}}, DoNothing: true}).Create(ins)
	if ok, err = affected(res, "insert the shipping settings"); err != nil || ok {
		return err
	}
	return shared.ErrVersionConflict
}

// replaceRules deletes the store's rules and inserts the given ones in order.
func replaceRules(db *gorm.DB, tenant shared.TenantID, rules []shipping.RuleInput) error {
	if err := db.Exec(`DELETE FROM shipping_rules WHERE tenant_id = ?`, tenant.String()).Error; err != nil {
		return wrap("clear the Tabela de frete", err)
	}
	for i, in := range rules {
		row, err := models.ShippingRuleFromInput(tenant, i, in)
		if err != nil {
			return err
		}
		err = db.Exec(`INSERT INTO shipping_rules (tenant_id, id, position, label, region, states, cep_ranges, price_cents, days, free_above_cents)
			VALUES (?, ?, ?, ?, ?, string_to_array(CAST(? AS text), ','), CAST(? AS jsonb), ?, ?, ?)`,
			row.TenantID, row.ID, row.Position, row.Label, row.Region, row.States, string(row.CEPRanges), row.PriceCents, row.Days, row.FreeAboveCents).Error
		if err != nil {
			return wrap("insert a rule of the Tabela de frete", err)
		}
	}
	return nil
}

// ShippingStoreRules implements appshipping.StoreRules: the Tabela de frete
// as the store page quotes from it. shipping_rules is the one new table on
// the store page's allow-list (read only, 0030).
type ShippingStoreRules struct{}

var _ appshipping.StoreRules = (*ShippingStoreRules)(nil)

// NewShippingStoreRules returns the store page's rules reader.
func NewShippingStoreRules() *ShippingStoreRules { return &ShippingStoreRules{} }

// All implements appshipping.StoreRules, in a store page scope or a staff or
// system scope of the store.
func (*ShippingStoreRules) All(ctx context.Context) ([]shipping.Rule, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	s := txScope(ctx)
	if s.TenantID.IsZero() || (!s.Store && s.UserID.IsZero() && !s.System) {
		return nil, errShippingStoreScope
	}
	inputs, err := readRules(db, s.TenantID)
	if err != nil || len(inputs) == 0 {
		return nil, err
	}
	st, err := restoreSettings(shipping.SettingsRecord{Tenant: s.TenantID, Rules: inputs, Version: 1})
	if err != nil {
		return nil, err
	}
	return st.Rules(), nil
}

// ShippingConnections implements appshipping.Connections on
// shipping_connections (0030). Only staff and system scopes reach it.
type ShippingConnections struct{}

var _ appshipping.Connections = (*ShippingConnections)(nil)

// NewShippingConnections returns the connection repository.
func NewShippingConnections() *ShippingConnections { return &ShippingConnections{} }

// Get implements appshipping.Connections.
func (*ShippingConnections) Get(ctx context.Context) (*shipping.Connection, bool, error) {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return nil, false, err
	}
	var rows []models.ShippingConnection
	if err := db.Where("tenant_id = ?", tenant.String()).Limit(1).Find(&rows).Error; err != nil {
		return nil, false, wrap("read the Melhor Envio connection", err)
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	rec, err := rows[0].ToRecord()
	if err != nil {
		return nil, false, fmt.Errorf("stored connection is invalid: %s", err.Error())
	}
	c, err := shipping.RestoreConnection(rec)
	if err != nil {
		return nil, false, fmt.Errorf("stored connection is invalid: %s", err.Error())
	}
	return c, true, nil
}

// Save implements appshipping.Connections: a store with no link gets this
// one as it is; an existing one is updated at the version the link was read
// at and raised by one, and any other version is shared.ErrVersionConflict.
func (*ShippingConnections) Save(ctx context.Context, c *shipping.Connection) error {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return err
	}
	if err := storeOwned(c.Tenant(), tenant, "connection"); err != nil {
		return err
	}
	row, err := models.ShippingConnectionFromRecord(c.Record())
	if err != nil {
		return fmt.Errorf("encode the connection: %w", err)
	}
	res := db.Table("shipping_connections").Where("tenant_id = ? AND version = ?", tenant.String(), row.Version).Updates(row.Update(row.Version + 1))
	ok, err := affected(res, "update the Melhor Envio connection")
	if err != nil || ok {
		return err
	}
	var n int64
	if err := db.Table("shipping_connections").Where("tenant_id = ?", tenant.String()).Count(&n).Error; err != nil {
		return wrap("check the Melhor Envio connection", err)
	}
	if n > 0 {
		return shared.ErrVersionConflict
	}
	return wrap("insert the Melhor Envio connection", db.Create(&row).Error)
}

// Delete implements appshipping.Connections.
func (*ShippingConnections) Delete(ctx context.Context) error {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return err
	}
	return wrap("delete the Melhor Envio connection", db.Exec(`DELETE FROM shipping_connections WHERE tenant_id = ?`, tenant.String()).Error)
}
