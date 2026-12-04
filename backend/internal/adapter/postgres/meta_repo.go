package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errMetaScope is what a call returns in any scope but a store's staff or
// system scope: RLS would show the store page nothing, which a read cannot
// tell from a store with no connection, so the repository refuses first. It
// matches no sentinel: it is a bug of the caller (ADR 0009).
var errMetaScope = errors.New("postgres: meta_connections needs a staff or system scope of a store")

// metaScope returns the transaction's connection and its store, for a
// staff scope or the worker's system scope.
func metaScope(ctx context.Context) (*gorm.DB, shared.TenantID, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, shared.TenantID{}, err
	}
	s := txScope(ctx)
	if s.Store || s.TenantID.IsZero() || !s.ClientAccountID.IsZero() || (s.UserID.IsZero() && !s.System) {
		return nil, shared.TenantID{}, errMetaScope
	}
	return db, s.TenantID, nil
}

// MetaConnections implements appads.Connections on meta_connections (0034).
type MetaConnections struct{}

var _ appads.Connections = (*MetaConnections)(nil)

// NewMetaConnections returns the repository.
func NewMetaConnections() *MetaConnections { return &MetaConnections{} }

// Get implements appads.Connections.
func (*MetaConnections) Get(ctx context.Context) (*ads.Connection, bool, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, false, err
	}
	var rows []models.MetaConnection
	if err := db.Where("tenant_id = ?", tenant.String()).Limit(1).Find(&rows).Error; err != nil {
		return nil, false, wrap("read the Meta connection", err)
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	rec, err := rows[0].ToRecord()
	if err != nil {
		return nil, false, fmt.Errorf("stored Meta connection is invalid: %s", err.Error())
	}
	c, err := ads.RestoreConnection(rec)
	if err != nil {
		return nil, false, fmt.Errorf("stored Meta connection is invalid: %s", err.Error())
	}
	return c, true, nil
}

// Save implements appads.Connections: a new connection (version 0) is
// inserted as version 1, and a stored one is updated at the version it was
// read at and raised by one. A new one over an existing row, or a stored one
// whose row changed or was deleted meanwhile, is shared.ErrVersionConflict,
// so a pick racing "Desconectar" never brings the token back. A Page another
// store holds (the unique index meta_connections_page) is appads.ErrPageTaken.
func (*MetaConnections) Save(ctx context.Context, c *ads.Connection) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if c.Tenant() != tenant {
		return fmt.Errorf("the Meta connection of another store: %w", shared.ErrForbidden)
	}
	row := models.MetaConnectionFromRecord(c.Record())
	if row.Version == 0 {
		row.Version = 1
		return metaWriteError("insert the Meta connection", db.Create(&row).Error)
	}
	res := db.Table("meta_connections").Where("tenant_id = ? AND version = ?", tenant.String(), row.Version).Updates(row.Update(row.Version + 1))
	if res.Error != nil {
		return metaWriteError("update the Meta connection", res.Error)
	}
	if res.RowsAffected == 0 {
		return shared.ErrVersionConflict
	}
	return nil
}

// metaPageIndex is the unique index that keeps a Page to one store (0034).
const metaPageIndex = "meta_connections_page"

// metaWriteError maps a write's failure: the Page index to ErrPageTaken, any
// other unique violation (the store's row, inserted by a concurrent login)
// to a version conflict.
func metaWriteError(doing string, err error) error {
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == metaPageIndex:
		return appads.ErrPageTaken
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return shared.ErrVersionConflict
	}
	return wrap(doing, err)
}

// Delete implements appads.Connections.
func (*MetaConnections) Delete(ctx context.Context) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	return wrap("delete the Meta connection", db.Exec(`DELETE FROM meta_connections WHERE tenant_id = ?`, tenant.String()).Error)
}
