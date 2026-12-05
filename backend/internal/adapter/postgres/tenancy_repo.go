package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// Tenants implements apptenancy.Tenants on tenants and tenant_settings. RLS
// shows a store only to a scope of that store, or of a member's own user
// (0007), and every query filters on the tenant besides.
type Tenants struct{}

// NewTenants returns the stores repository.
func NewTenants() *Tenants { return &Tenants{} }

// InsertTenant stores a new store; a taken slug is an error matching
// shared.ErrConflict.
func (*Tenants) InsertTenant(ctx context.Context, t *tenancy.Tenant) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.TenantFromDomain(t)
	return wrap("insert tenant", db.Create(&m).Error)
}

// TenantByID returns the store.
func (*Tenants) TenantByID(ctx context.Context, id shared.TenantID) (*tenancy.Tenant, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var m models.Tenant
	if err := db.Where("id = ?", id.String()).Take(&m).Error; err != nil {
		return nil, wrap("read tenant", err)
	}
	return m.ToDomain()
}

// InsertSettings stores a new store's settings.
func (*Tenants) InsertSettings(ctx context.Context, s *tenancy.Settings) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.SettingsFromDomain(s)
	return wrap("insert settings", db.Create(&m).Error)
}

// SettingsOf returns the store's settings with its workflow's name.
func (*Tenants) SettingsOf(ctx context.Context, tenant shared.TenantID) (*tenancy.Settings, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var m models.Settings
	err = db.Table("tenant_settings AS s").
		Select("s.*, w.name AS workflow_name").
		Joins("JOIN status_workflows w ON w.id = s.status_workflow_id AND w.version = s.status_workflow_version").
		Where("s.tenant_id = ?", tenant.String()).Take(&m).Error
	if err != nil {
		return nil, wrap("read settings", err)
	}
	return m.ToDomain()
}

// UpdateSettings stores the editable settings and the status workflow while
// the stored version is still s.Version(), and the next one.
func (*Tenants) UpdateSettings(ctx context.Context, s *tenancy.Settings) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.SettingsFromDomain(s)
	res := db.Model(&models.Settings{}).
		Where("tenant_id = ? AND version = ?", m.TenantID, s.Version()).
		Updates(map[string]any{
			"stock_enabled": m.StockEnabled, "production_enabled": m.ProductionEnabled,
			"purchase_before_deposit": m.PurchaseBeforeDeposit, "asks_deposit": m.AsksDeposit, "deposit_percent": m.DepositPercent,
			"assembly_days": m.AssemblyDays, "safety_margin_days": m.SafetyMarginDays,
			"whatsapp_phone": m.WhatsAppPhone, "time_zone": m.TimeZone, "weekly_capacity": m.WeeklyCapacity,
			"status_workflow_id": m.StatusWorkflowID, "status_workflow_version": m.StatusWorkflowVersion,
			"version": s.Version() + 1, "updated_at": gorm.Expr("now()"),
		})
	ok, err := affected(res, "update settings")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return nil
}

// SetNiche stores key as the store's niche, in a staff scope (the store
// page's scope reads tenants and writes none). The foreign key of 0020 to
// templates refuses a key that names no template, as shared.ErrInvalid.
func (*Tenants) SetNiche(ctx context.Context, tenant shared.TenantID, key string) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	if !hasStaff(ctx) {
		return errStaffScope
	}
	res := db.Model(&models.Tenant{}).Where("id = ?", tenant.String()).
		Updates(map[string]any{"niche": key, "updated_at": gorm.Expr("now()")})
	ok, err := affected(res, "set the store's niche")
	if err != nil {
		return err
	}
	if !ok {
		return notFound("set the store's niche")
	}
	return nil
}

// StoreTenant is the store a store page host names, and its status: the
// caller refuses a suspended one (ADR 0022) and serves an unpaid one, which
// stays published but takes no orders (ADR 0049 C5; the store functions
// read the status live). Its ID is the tenant of the store page scope the
// request then runs in.
type StoreTenant struct {
	ID     shared.TenantID
	Status tenancy.Status
}

// TenantBySlugForStore returns the store whose slug is exactly slug,
// through store_tenant, or an error matching shared.ErrNotFound. It is the
// storefront middleware's lookup, before any store is known: it needs a
// transaction with an empty scope (no tenant, user, client account, store
// page or system mark), and the function refuses any other with 42501. A
// suspended or unpaid store is returned with its status; the caller
// decides.
func (*Tenants) TenantBySlugForStore(ctx context.Context, slug string) (StoreTenant, error) {
	db, err := conn(ctx)
	if err != nil {
		return StoreTenant{}, err
	}
	if txScope(ctx) != (appshared.Scope{}) {
		return StoreTenant{}, errEmptyScope
	}
	var rows []struct {
		TenantID string `gorm:"column:tenant_id"`
		Status   string `gorm:"column:status"`
	}
	if err := db.Raw(`SELECT tenant_id::text AS tenant_id, status FROM store_tenant(?)`, slug).Scan(&rows).Error; err != nil {
		return StoreTenant{}, wrap("find the store of a store page host", err)
	}
	if len(rows) == 0 {
		return StoreTenant{}, notFound("find the store of a store page host")
	}
	id, err := shared.ParseTenantID(rows[0].TenantID)
	if err != nil {
		return StoreTenant{}, fmt.Errorf("store_tenant answered a bad id: %s", err.Error())
	}
	st := tenancy.Status(rows[0].Status)
	if !st.Valid() {
		return StoreTenant{}, fmt.Errorf("store_tenant answered status %q", rows[0].Status)
	}
	return StoreTenant{ID: id, Status: st}, nil
}

// errEmptyScope is what the store slug lookup answers in any scope but the
// empty one.
var errEmptyScope = errors.New("postgres: the store page's store lookup needs an empty scope")

// Members implements apptenancy.Members and apptenancy.MemberNotices on
// memberships.
type Members struct{}

var (
	_ apptenancy.Members       = (*Members)(nil)
	_ apptenancy.MemberNotices = (*Members)(nil)
)

// NewMembers returns the teams repository.
func NewMembers() *Members { return &Members{} }

// InsertMembership stores a new member; being a member already, or a second
// owner, is an error matching shared.ErrConflict.
func (*Members) InsertMembership(ctx context.Context, m *tenancy.Membership) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	row := models.MembershipFromDomain(m)
	return wrap("insert membership", db.Create(&row).Error)
}

// MembershipOf returns the user's membership in the store.
func (*Members) MembershipOf(ctx context.Context, tenant shared.TenantID, user shared.UserID) (*tenancy.Membership, error) {
	return takeMembership(ctx, false, tenant, user)
}

// LockMembershipOf is MembershipOf with the row locked FOR SHARE.
func (*Members) LockMembershipOf(ctx context.Context, tenant shared.TenantID, user shared.UserID) (*tenancy.Membership, error) {
	return takeMembership(ctx, true, tenant, user)
}

func takeMembership(ctx context.Context, lock bool, tenant shared.TenantID, user shared.UserID) (*tenancy.Membership, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	if lock {
		db = db.Clauses(forShare)
	}
	var m models.Membership
	if err := db.Where("tenant_id = ? AND user_id = ?", tenant.String(), user.String()).Take(&m).Error; err != nil {
		return nil, wrap("read membership", err)
	}
	return m.ToDomain()
}

// Memberships returns one page of the team, oldest member first.
func (*Members) Memberships(ctx context.Context, tenant shared.TenantID, page shared.PageRequest) (shared.Page[*tenancy.Membership], error) {
	db, err := conn(ctx)
	if err != nil {
		return shared.Page[*tenancy.Membership]{}, err
	}
	after, paged, err := parseCursor(page.Cursor())
	if err != nil {
		return shared.Page[*tenancy.Membership]{}, err
	}
	q := db.Where("tenant_id = ?", tenant.String()).Order("created_at, user_id").Limit(page.Limit() + 1)
	if paged {
		q = q.Where("(created_at, user_id) > (?, ?)", after.time(), after.id)
	}
	var rows []models.Membership
	if err := q.Find(&rows).Error; err != nil {
		return shared.Page[*tenancy.Membership]{}, wrap("list memberships", err)
	}
	return pageOf(rows, page, func(m models.Membership) position { return positionOf(m.CreatedAt, m.UserID) },
		models.Membership.ToDomain)
}

// MembershipsOfUser returns every membership of the user with its store,
// sorted by store name in pt-BR order (encomendo_ptbr, ADR 0034), then id.
func (*Members) MembershipsOfUser(ctx context.Context, user shared.UserID) ([]apptenancy.StoreMembership, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Membership
	if err := db.Where("user_id = ?", user.String()).Find(&rows).Error; err != nil {
		return nil, wrap("list memberships of user", err)
	}
	if len(rows) == 0 {
		return []apptenancy.StoreMembership{}, nil
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.TenantID
	}
	var stores []models.Tenant
	if err := db.Where("id IN ?", ids).Order("name COLLATE encomendo_ptbr, id").Find(&stores).Error; err != nil {
		return nil, wrap("read stores of user", err)
	}
	return joinStores(rows, stores)
}

// joinStores pairs each membership with its store, in the order of stores,
// which the query sorted by name. A store the scope cannot read is no
// membership to show.
func joinStores(rows []models.Membership, stores []models.Tenant) ([]apptenancy.StoreMembership, error) {
	byStore := make(map[string]models.Membership, len(rows))
	for _, r := range rows {
		byStore[r.TenantID] = r
	}
	out := make([]apptenancy.StoreMembership, 0, len(stores))
	for _, s := range stores {
		r, ok := byStore[s.ID]
		if !ok {
			continue
		}
		t, err := s.ToDomain()
		if err != nil {
			return nil, err
		}
		m, err := r.ToDomain()
		if err != nil {
			return nil, err
		}
		out = append(out, apptenancy.StoreMembership{Tenant: t, Membership: m})
	}
	return out, nil
}

// UpdateRole stores m's role while the stored version is still m.Version().
func (*Members) UpdateRole(ctx context.Context, m *tenancy.Membership) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	res := db.Model(&models.Membership{}).
		Where("tenant_id = ? AND user_id = ? AND version = ?", m.TenantID().String(), m.UserID().String(), m.Version()).
		Updates(map[string]any{"role": string(m.Role()), "version": m.Version() + 1, "updated_at": gorm.Expr("now()")})
	ok, err := affected(res, "update role")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return nil
}

// UpdateStoreOrderNotices stores m's "Avisos por e-mail" switches (store
// page orders and new Interessados) while the stored version is still
// m.Version(). It writes the switches, the version and the time only, so a
// role changed since m was read stays as stored.
func (*Members) UpdateStoreOrderNotices(ctx context.Context, m *tenancy.Membership) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	res := db.Model(&models.Membership{}).
		Where("tenant_id = ? AND user_id = ? AND version = ?", m.TenantID().String(), m.UserID().String(), m.Version()).
		Updates(map[string]any{
			"notify_store_orders": m.NotifiesStoreOrders(), "notify_new_leads": m.NotifiesNewLeads(),
			"version": m.Version() + 1, "updated_at": gorm.Expr("now()"),
		})
	ok, err := affected(res, "update store order notices")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return nil
}

// NotifiedOfStoreOrders returns the store's members whose switch is on,
// oldest member first. It starts from memberships of the one store, so
// someone who left is never in it, and it works in a system scope, which
// the tenant_isolation policy lets read its own store's memberships.
func (r *Members) NotifiedOfStoreOrders(ctx context.Context, tenant shared.TenantID) ([]*tenancy.Membership, error) {
	return r.notified(ctx, tenant, "notify_store_orders")
}

// NotifiedOfNewLeads returns the store's members whose new Interessado
// switch is on, oldest member first, as NotifiedOfStoreOrders does.
func (r *Members) NotifiedOfNewLeads(ctx context.Context, tenant shared.TenantID) ([]*tenancy.Membership, error) {
	return r.notified(ctx, tenant, "notify_new_leads")
}

// notified lists the store's members whose switch column is on; column is
// one of the two constants above, never input.
func (*Members) notified(ctx context.Context, tenant shared.TenantID, column string) ([]*tenancy.Membership, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Membership
	err = db.Where("tenant_id = ?", tenant.String()).Where(map[string]any{column: true}).Order("created_at, user_id").Find(&rows).Error
	if err != nil {
		return nil, wrap("list members who get "+column, err)
	}
	out := make([]*tenancy.Membership, 0, len(rows))
	for _, r := range rows {
		m, err := r.ToDomain()
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// DeleteMembership removes the user from the store.
func (*Members) DeleteMembership(ctx context.Context, tenant shared.TenantID, user shared.UserID) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	res := db.Where("tenant_id = ? AND user_id = ?", tenant.String(), user.String()).Delete(&models.Membership{})
	ok, err := affected(res, "delete membership")
	if err != nil {
		return err
	}
	if !ok {
		return notFound("delete membership")
	}
	return nil
}

// Invitations implements apptenancy.Invitations on invitations.
type Invitations struct{}

// NewInvitations returns the invitations repository.
func NewInvitations() *Invitations { return &Invitations{} }

const openInvitation = "accepted_at IS NULL AND revoked_at IS NULL"

// InsertInvitation stores a new invitation; an open one for the same email
// is an error matching shared.ErrConflict.
func (*Invitations) InsertInvitation(ctx context.Context, inv *tenancy.Invitation) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.InvitationFromDomain(inv)
	return wrap("insert invitation", db.Create(&m).Error)
}

// OpenInvitationByEmail returns the email's open invitation, expired or not.
func (*Invitations) OpenInvitationByEmail(ctx context.Context, tenant shared.TenantID, email identity.Email) (*tenancy.Invitation, error) {
	return takeInvitation(ctx, "tenant_id = ? AND email = ? AND "+openInvitation, tenant.String(), email.String())
}

// InvitationByID returns the invitation in any state.
func (*Invitations) InvitationByID(ctx context.Context, tenant shared.TenantID, id shared.InvitationID) (*tenancy.Invitation, error) {
	return takeInvitation(ctx, "tenant_id = ? AND id = ?", tenant.String(), shared.ID(id).String())
}

// InvitationByHash returns the invitation whose link's secret has hash.
func (*Invitations) InvitationByHash(ctx context.Context, tenant shared.TenantID, hash shared.SecretHash) (*tenancy.Invitation, error) {
	return takeInvitation(ctx, "tenant_id = ? AND token_hash = ?", tenant.String(), hash[:])
}

func takeInvitation(ctx context.Context, where string, args ...any) (*tenancy.Invitation, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var m models.Invitation
	if err := db.Where(where, args...).Take(&m).Error; err != nil {
		return nil, wrap("read invitation", err)
	}
	return m.ToDomain()
}

// PendingInvitations returns one page of the invitations pending at now,
// newest first.
func (*Invitations) PendingInvitations(ctx context.Context, tenant shared.TenantID, now time.Time, page shared.PageRequest) (shared.Page[*tenancy.Invitation], error) {
	db, err := conn(ctx)
	if err != nil {
		return shared.Page[*tenancy.Invitation]{}, err
	}
	after, paged, err := parseCursor(page.Cursor())
	if err != nil {
		return shared.Page[*tenancy.Invitation]{}, err
	}
	q := db.Where("tenant_id = ? AND "+openInvitation+" AND expires_at > ?", tenant.String(), now).
		Order("created_at DESC, id DESC").Limit(page.Limit() + 1)
	if paged {
		q = q.Where("(created_at, id) < (?, ?)", after.time(), after.id)
	}
	var rows []models.Invitation
	if err := q.Find(&rows).Error; err != nil {
		return shared.Page[*tenancy.Invitation]{}, wrap("list invitations", err)
	}
	return pageOf(rows, page, func(m models.Invitation) position { return positionOf(m.CreatedAt, m.ID) },
		models.Invitation.ToDomain)
}

// MarkInvitationRevoked revokes the invitation while it is open.
func (*Invitations) MarkInvitationRevoked(ctx context.Context, tenant shared.TenantID, id shared.InvitationID, at time.Time) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	res := db.Model(&models.Invitation{}).Where("tenant_id = ? AND id = ? AND "+openInvitation, tenant.String(), shared.ID(id).String()).
		Updates(map[string]any{"revoked_at": at, "updated_at": gorm.Expr("now()")})
	return affected(res, "revoke invitation")
}

// MarkInvitationAccepted uses the invitation up while it is open and
// unexpired at at.
func (*Invitations) MarkInvitationAccepted(ctx context.Context, tenant shared.TenantID, id shared.InvitationID, at time.Time) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	res := db.Model(&models.Invitation{}).Where("tenant_id = ? AND id = ? AND "+openInvitation+" AND expires_at > ?", tenant.String(), shared.ID(id).String(), at).
		Updates(map[string]any{"accepted_at": at, "updated_at": gorm.Expr("now()")})
	return affected(res, "accept invitation")
}

// RevokeInvitationsBy revokes every open invitation the user sent and
// returns their ids.
func (*Invitations) RevokeInvitationsBy(ctx context.Context, tenant shared.TenantID, user shared.UserID, at time.Time) ([]shared.InvitationID, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	// Raw, because the builder has no UPDATE ... RETURNING that scans ids.
	var raw []string
	err = db.Raw(`UPDATE invitations SET revoked_at = ?, updated_at = now()
		WHERE tenant_id = ? AND invited_by = ? AND `+openInvitation+` RETURNING id`, at, tenant.String(), user.String()).Scan(&raw).Error
	if err != nil {
		return nil, wrap("revoke invitations by sender", err)
	}
	slices.Sort(raw)
	out := make([]shared.InvitationID, 0, len(raw))
	for _, s := range raw {
		id, err := shared.ParseInvitationID(s)
		if err != nil {
			return nil, wrap("revoke invitations by sender", err)
		}
		out = append(out, id)
	}
	return out, nil
}

// pageOf turns a keyset query's rows, fetched with limit+1, into a page:
// the cursor is the position of the last row kept.
func pageOf[R, T any](rows []R, page shared.PageRequest, pos func(R) position, restore func(R) (T, error)) (shared.Page[T], error) {
	more := len(rows) > page.Limit()
	if more {
		rows = rows[:page.Limit()]
	}
	out := shared.Page[T]{Items: make([]T, 0, len(rows))}
	for _, r := range rows {
		v, err := restore(r)
		if err != nil {
			return shared.Page[T]{}, err
		}
		out.Items = append(out.Items, v)
	}
	if more {
		out.NextCursor = pos(rows[len(rows)-1]).cursor()
	}
	return out, nil
}
