package models

import (
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MetaConnection maps meta_connections (0034): the store's Meta connection
// with its token as ciphertext (ADR 0043). The picks are all null while
// choosing.
type MetaConnection struct {
	TenantID          string     `gorm:"column:tenant_id"`
	State             string     `gorm:"column:state"`
	BusinessID        string     `gorm:"column:business_id"`
	TokenCiphertext   []byte     `gorm:"column:token_ciphertext"`
	TokenKeyID        string     `gorm:"column:token_key_id"`
	TokenExpiresAt    *time.Time `gorm:"column:token_expires_at"`
	PageID            *string    `gorm:"column:page_id"`
	PageName          *string    `gorm:"column:page_name"`
	AdAccountID       *string    `gorm:"column:ad_account_id"`
	AdAccountName     *string    `gorm:"column:ad_account_name"`
	AdAccountCurrency *string    `gorm:"column:ad_account_currency"`
	DatasetID         *string    `gorm:"column:dataset_id"`
	DatasetName       *string    `gorm:"column:dataset_name"`
	ConnectedBy       string     `gorm:"column:connected_by"`
	ConnectedAt       time.Time  `gorm:"column:connected_at"`
	Version           int        `gorm:"column:version"`
}

// TableName returns meta_connections.
func (MetaConnection) TableName() string { return "meta_connections" }

// MetaConnectionFromRecord returns the row of the connection.
func MetaConnectionFromRecord(r ads.ConnectionRecord) MetaConnection {
	m := MetaConnection{
		TenantID: r.Tenant.String(), State: string(r.State), BusinessID: r.BusinessID,
		TokenCiphertext: r.Token.Ciphertext, TokenKeyID: r.Token.KeyID, TokenExpiresAt: timeOrNil(r.TokenExpires),
		ConnectedBy: r.ConnectedBy.String(), ConnectedAt: r.ConnectedAt.UTC(), Version: r.Version,
	}
	if !r.Choice.IsZero() {
		c := r.Choice
		m.PageID, m.PageName = &c.Page.ID, &c.Page.Name
		m.AdAccountID, m.AdAccountName, m.AdAccountCurrency = &c.AdAccount.ID, &c.AdAccount.Name, &c.AdAccount.Currency
		m.DatasetID, m.DatasetName = &c.Dataset.ID, &c.Dataset.Name
	}
	return m
}

// Update returns every column of meta_connections an update may change
// (all but the store), with the new version. A null pick is written as
// null, so a reconnect clears the picks.
func (m MetaConnection) Update(version int) map[string]any {
	return map[string]any{
		"state": m.State, "business_id": m.BusinessID, "token_ciphertext": m.TokenCiphertext, "token_key_id": m.TokenKeyID,
		"token_expires_at": nilable(m.TokenExpiresAt), "page_id": nilable(m.PageID), "page_name": nilable(m.PageName),
		"ad_account_id": nilable(m.AdAccountID), "ad_account_name": nilable(m.AdAccountName),
		"ad_account_currency": nilable(m.AdAccountCurrency), "dataset_id": nilable(m.DatasetID), "dataset_name": nilable(m.DatasetName),
		"connected_by": m.ConnectedBy, "connected_at": m.ConnectedAt, "version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ToRecord returns the stored connection.
func (m MetaConnection) ToRecord() (ads.ConnectionRecord, error) {
	tenant, err := parseID[shared.TenantID](m.TenantID)
	if err != nil {
		return ads.ConnectionRecord{}, err
	}
	by, err := parseID[shared.UserID](m.ConnectedBy)
	if err != nil {
		return ads.ConnectionRecord{}, err
	}
	r := ads.ConnectionRecord{
		Tenant: tenant, State: ads.ConnectionState(m.State), BusinessID: m.BusinessID,
		Token: ads.Sealed{Ciphertext: m.TokenCiphertext, KeyID: m.TokenKeyID}, TokenExpires: zeroTime(m.TokenExpiresAt),
		ConnectedBy: by, ConnectedAt: m.ConnectedAt.UTC(), Version: m.Version,
	}
	if m.PageID != nil {
		r.Choice = ads.Choice{
			Page:      ads.Asset{ID: *m.PageID, Name: deref(m.PageName)},
			AdAccount: ads.AdAccount{ID: deref(m.AdAccountID), Name: deref(m.AdAccountName), Currency: deref(m.AdAccountCurrency)},
			Dataset:   ads.Asset{ID: deref(m.DatasetID), Name: deref(m.DatasetName)},
		}
	}
	return r, nil
}
