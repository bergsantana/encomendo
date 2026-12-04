package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The unique indexes of 0037 a write can meet.
const (
	leadsPhoneIndex   = "leads_phone"
	leadEntryLeadgen  = "lead_entries_leadgen"
	leadSearchAccents = "áàâãäéèêëíìîïóòôõöúùûüçñ"
	leadSearchPlain   = "aaaaaeeeeiiiiooooouuuucn"
)

// Leads implements appleads.Repository on leads and lead_entries (0037),
// in a staff or system scope of a store only (metaScope): RLS would show the
// store page nothing, which a read cannot tell from a store with no leads.
type Leads struct{ ids appshared.IDGenerator }

var _ appleads.Repository = (*Leads)(nil)

// NewLeads returns the repository; ids makes the entries' ids.
func NewLeads(ids appshared.IDGenerator) *Leads { return &Leads{ids: ids} }

// ByID implements appleads.Repository.
func (*Leads) ByID(ctx context.Context, id shared.ID) (*leads.Lead, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Lead
	if err := db.Where("tenant_id = ? AND id = ?", tenant.String(), id.String()).Limit(1).Find(&rows).Error; err != nil {
		return nil, wrap("read the lead", err)
	}
	if len(rows) == 0 {
		return nil, appleads.ErrLeadNotFound
	}
	return restoreLead(rows[0])
}

func restoreLead(m models.Lead) (*leads.Lead, error) {
	r, err := m.ToRecord()
	if err != nil {
		return nil, err
	}
	return leads.Restore(r)
}

// ByPhone implements appleads.Repository: among the leads not erased, which
// the partial unique index leads_phone keeps to one.
func (*Leads) ByPhone(ctx context.Context, phone string) (*leads.Lead, bool, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, false, err
	}
	var rows []models.Lead
	err = db.Where("tenant_id = ? AND phone = ? AND anonymized_at IS NULL", tenant.String(), phone).Limit(1).Find(&rows).Error
	if err != nil {
		return nil, false, wrap("find the lead by WhatsApp", err)
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	l, err := restoreLead(rows[0])
	return l, err == nil, err
}

// Insert implements appleads.Repository.
func (r *Leads) Insert(ctx context.Context, l *leads.Lead) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if l.TenantID() != tenant || l.Version() != 0 {
		return fmt.Errorf("insert a lead of another store or already stored: %w", shared.ErrForbidden)
	}
	row := models.LeadFromRecord(l.Record())
	row.Version = 1
	if err := db.Create(&row).Error; err != nil {
		return leadWriteError("insert the lead", err)
	}
	return r.appendEntries(db, tenant, l)
}

// Update implements appleads.Repository.
func (r *Leads) Update(ctx context.Context, l *leads.Lead) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	row := models.LeadFromRecord(l.Record())
	res := db.Table("leads").Where("tenant_id = ? AND id = ? AND version = ?", tenant.String(), row.ID, l.Version()).
		Updates(row.UpdateValues(l.Version() + 1))
	if res.Error != nil {
		return leadWriteError("update the lead", res.Error)
	}
	if res.RowsAffected == 0 {
		return shared.ErrVersionConflict
	}
	if l.ErasesEntries() {
		// The erasure (0037): only these three columns may change, to null.
		err := db.Table("lead_entries").Where("tenant_id = ? AND lead_id = ?", tenant.String(), row.ID).
			Updates(map[string]any{"answers": nil, "opt_in": nil, "text": nil}).Error
		if err != nil {
			return wrap("erase the lead's history", err)
		}
	}
	return r.appendEntries(db, tenant, l)
}

// AppendEntries implements appleads.Repository: the entries, and the last
// activity raised, never lowered, without touching the version.
func (r *Leads) AppendEntries(ctx context.Context, l *leads.Lead) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	res := db.Table("leads").Where("tenant_id = ? AND id = ? AND anonymized_at IS NULL", tenant.String(), l.ID().String()).
		Updates(map[string]any{
			"last_activity_at": gorm.Expr("greatest(last_activity_at, ?)", l.LastActivity().UTC()),
			"updated_at":       time.Now().UTC(),
		})
	if res.Error != nil {
		return wrap("note the lead's activity", res.Error)
	}
	if res.RowsAffected == 0 {
		// Erased or gone since it was read.
		return leads.ErrAnonymized
	}
	return r.appendEntries(db, tenant, l)
}

func (r *Leads) appendEntries(db *gorm.DB, tenant shared.TenantID, l *leads.Lead) error {
	added := l.NewEntries()
	if len(added) == 0 {
		return nil
	}
	rows := make([]models.LeadEntry, 0, len(added))
	for _, e := range added {
		row, err := models.LeadEntryFrom(tenant, l.ID(), r.ids.NewID(), e)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	if err := db.Create(&rows).Error; err != nil {
		return leadWriteError("add to the lead's history", err)
	}
	return nil
}

// leadWriteError maps a write's failure: the WhatsApp index to
// ErrPhoneTaken, the leadgen index to ErrLeadgenTaken.
// A row the table's checks refuse (23514, or a value Postgres cannot take)
// matches shared.ErrInvalid: the worker then gives the form up instead of
// trying it again forever.
func leadWriteError(doing string, err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return wrap(doing, err)
	}
	switch {
	case pgErr.Code == "23505" && pgErr.ConstraintName == leadsPhoneIndex:
		return appleads.ErrPhoneTaken
	case pgErr.Code == "23505" && pgErr.ConstraintName == leadEntryLeadgen:
		return appleads.ErrLeadgenTaken
	case pgErr.Code == "23514" || strings.HasPrefix(pgErr.Code, "22"):
		return fmt.Errorf("%s: the row breaks a check: %w", doing, shared.ErrInvalid)
	}
	return wrap(doing, err)
}

// List implements appleads.Repository: latest activity first, by
// (last_activity_at, id). The name matches the start of a word, ignoring
// case and the accents of Portuguese.
func (*Leads) List(ctx context.Context, f appleads.ListFilter, page shared.PageRequest) (shared.Page[*leads.Lead], error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return shared.Page[*leads.Lead]{}, err
	}
	after, paged, err := parseCursor(page.Cursor())
	if err != nil {
		return shared.Page[*leads.Lead]{}, err
	}
	q := leadFilter(db.Table("leads").Where("tenant_id = ? AND anonymized_at IS NULL", tenant.String()), f)
	if paged {
		q = q.Where("(last_activity_at, id) < (?, ?)", after.time(), after.id)
	}
	var rows []models.Lead
	if err := q.Order("last_activity_at DESC, id DESC").Limit(page.Limit() + 1).Find(&rows).Error; err != nil {
		return shared.Page[*leads.Lead]{}, wrap("list the leads", err)
	}
	var next string
	if len(rows) > page.Limit() {
		rows = rows[:page.Limit()]
		last := rows[len(rows)-1]
		next = positionOf(last.LastActivityAt, last.ID).cursor()
	}
	out := shared.Page[*leads.Lead]{Items: make([]*leads.Lead, 0, len(rows)), NextCursor: next}
	for _, row := range rows {
		l, err := restoreLead(row)
		if err != nil {
			return shared.Page[*leads.Lead]{}, err
		}
		out.Items = append(out.Items, l)
	}
	return out, nil
}

func leadFilter(q *gorm.DB, f appleads.ListFilter) *gorm.DB {
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	if !f.Ad.IsZero() {
		q = q.Where(`EXISTS (SELECT 1 FROM lead_entries e WHERE e.tenant_id = leads.tenant_id AND e.lead_id = leads.id
			AND e.ad_id = ?)`, f.Ad.String())
	}
	if f.Name == "" {
		return q
	}
	word := likeEscaper.Replace(foldAccents(f.Name)) + "%"
	byName := freshCond(q).Where(`(' ' || translate(lower(name), ?, ?)) LIKE ?`, leadSearchAccents, leadSearchPlain, "% "+word)
	if f.Digits != "" {
		byName = byName.Or("phone LIKE ?", "%"+likeEscaper.Replace(f.Digits)+"%")
	}
	return q.Where(byName)
}

// freshCond is a fresh condition builder on q's session, for a grouped OR.
func freshCond(q *gorm.DB) *gorm.DB { return q.Session(&gorm.Session{NewDB: true}) }

// foldAccents lowers s and drops the accents translate() drops in SQL.
func foldAccents(s string) string {
	from, to := []rune(leadSearchAccents), []rune(leadSearchPlain)
	m := make(map[rune]rune, len(from))
	for i, r := range from {
		m[r] = to[i]
	}
	return strings.Map(func(r rune) rune {
		if p, ok := m[r]; ok {
			return p
		}
		return r
	}, strings.ToLower(strings.TrimSpace(s)))
}

// Entries implements appleads.Repository: newest first.
func (*Leads) Entries(ctx context.Context, id shared.ID, limit int) ([]leads.Entry, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.LeadEntry
	err = db.Where("tenant_id = ? AND lead_id = ?", tenant.String(), id.String()).
		Order("at DESC, id DESC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, wrap("read the lead's history", err)
	}
	out := make([]leads.Entry, 0, len(rows))
	for _, row := range rows {
		e, err := row.ToEntry()
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// CountNew implements appleads.Repository.
func (*Leads) CountNew(ctx context.Context) (int, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.Table("leads").Where("tenant_id = ? AND status = 'new' AND anonymized_at IS NULL", tenant.String()).Count(&n).Error
	if err != nil {
		return 0, wrap("count the new leads", err)
	}
	return int(n), nil
}

// HasLeadgen implements appleads.Repository.
func (*Leads) HasLeadgen(ctx context.Context, leadgenID string) (bool, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return false, err
	}
	var n int64
	err = db.Table("lead_entries").Where("tenant_id = ? AND leadgen_id = ?", tenant.String(), leadgenID).Limit(1).Count(&n).Error
	if err != nil {
		return false, wrap("find the form", err)
	}
	return n > 0, nil
}

// DueForErasure implements appleads.Repository.
func (*Leads) DueForErasure(ctx context.Context, before time.Time, limit int) ([]*leads.Lead, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Lead
	err = db.Where("tenant_id = ? AND anonymized_at IS NULL AND status <> 'converted' AND last_activity_at <= ?",
		tenant.String(), before.UTC()).Order("last_activity_at, id").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, wrap("list the leads to erase", err)
	}
	out := make([]*leads.Lead, 0, len(rows))
	for _, row := range rows {
		l, err := restoreLead(row)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}
