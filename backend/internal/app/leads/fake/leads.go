package fake

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrWrongScope is a call outside a staff or system scope of a store: the
// store page, a client account or no scope.
var ErrWrongScope = errors.New("fake leads: a staff or system scope of a store is required")

type key struct {
	tenant shared.TenantID
	id     shared.ID
}

type stored struct {
	rec     leads.Record
	entries []leads.Entry // oldest first
}

// Leads is an appleads.Repository in memory.
type Leads struct {
	mu   sync.Mutex
	rows map[key]stored
}

var _ appleads.Repository = (*Leads)(nil)

// NewLeads returns an empty repository.
func NewLeads() *Leads { return &Leads{rows: map[key]stored{}} }

// tenant returns the scope's store for a staff or system scope in a
// transaction.
func tenant(ctx context.Context) (shared.TenantID, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if sc.Store || sc.TenantID.IsZero() || !sc.ClientAccountID.IsZero() || (sc.UserID.IsZero() && !sc.System) {
		return shared.TenantID{}, ErrWrongScope
	}
	return sc.TenantID, nil
}

// Entries implements appleads.Repository: newest first.
func (r *Leads) Entries(ctx context.Context, id shared.ID, limit int) ([]leads.Entry, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.rows[key{t, id}]
	out := slices.Clone(s.entries)
	slices.Reverse(out)
	return out[:min(len(out), limit)], nil
}

// Stored returns the stored record and its entries, oldest first, for
// assertions.
func (r *Leads) Stored(tenant shared.TenantID, id shared.ID) (leads.Record, []leads.Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.rows[key{tenant, id}]
	return s.rec, slices.Clone(s.entries), ok
}

// ByID implements appleads.Repository.
func (r *Leads) ByID(ctx context.Context, id shared.ID) (*leads.Lead, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.rows[key{t, id}]
	if !ok {
		return nil, appleads.ErrLeadNotFound
	}
	return leads.Restore(s.rec)
}

// ByPhone implements appleads.Repository.
func (r *Leads) ByPhone(ctx context.Context, phone string) (*leads.Lead, bool, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, s := range r.rows {
		if k.tenant == t && s.rec.AnonymizedAt.IsZero() && s.rec.Phone == phone {
			l, err := leads.Restore(s.rec)
			return l, err == nil, err
		}
	}
	return nil, false, nil
}

// conflicts returns the repository's refusal of rec with its new entries.
func (r *Leads) conflicts(t shared.TenantID, rec leads.Record, added []leads.Entry) error {
	for k, s := range r.rows {
		if k.tenant != t {
			continue
		}
		if k.id != rec.ID && rec.AnonymizedAt.IsZero() && s.rec.AnonymizedAt.IsZero() && s.rec.Phone == rec.Phone {
			return appleads.ErrPhoneTaken
		}
		for _, e := range s.entries {
			for _, a := range added {
				if a.LeadgenID != "" && a.LeadgenID == e.LeadgenID {
					return appleads.ErrLeadgenTaken
				}
			}
		}
	}
	return nil
}

// Insert implements appleads.Repository.
func (r *Leads) Insert(ctx context.Context, l *leads.Lead) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	if l.TenantID() != t || l.Version() != 0 {
		return ErrWrongScope
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := l.Record()
	if err := r.conflicts(t, rec, l.NewEntries()); err != nil {
		return err
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, key{t, rec.ID})
	rec.Version = 1
	r.rows[key{t, rec.ID}] = stored{rec: rec, entries: l.NewEntries()}
	return nil
}

// Update implements appleads.Repository.
func (r *Leads) Update(ctx context.Context, l *leads.Lead) error {
	return r.save(ctx, l, true)
}

// AppendEntries implements appleads.Repository.
func (r *Leads) AppendEntries(ctx context.Context, l *leads.Lead) error {
	return r.save(ctx, l, false)
}

func (r *Leads) save(ctx context.Context, l *leads.Lead, whole bool) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := key{t, l.ID()}
	s, ok := r.rows[k]
	if !ok || (whole && s.rec.Version != l.Version()) {
		return shared.ErrVersionConflict
	}
	rec := l.Record()
	if err := r.conflicts(t, rec, l.NewEntries()); err != nil {
		return err
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	entries := slices.Clone(s.entries)
	if l.ErasesEntries() {
		for i := range entries {
			entries[i].Answers, entries[i].OptIn, entries[i].Text = nil, nil, ""
		}
	}
	if whole {
		rec.Version = s.rec.Version + 1
	} else {
		rec, rec.LastActivity = s.rec, laterOf(s.rec.LastActivity, rec.LastActivity)
	}
	r.rows[k] = stored{rec: rec, entries: append(entries, l.NewEntries()...)}
	return nil
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// List implements appleads.Repository. The cursor is the offset.
func (r *Leads) List(ctx context.Context, f appleads.ListFilter, page shared.PageRequest) (shared.Page[*leads.Lead], error) {
	t, err := tenant(ctx)
	if err != nil {
		return shared.Page[*leads.Lead]{}, err
	}
	r.mu.Lock()
	var recs []leads.Record
	for k, s := range r.rows {
		if k.tenant == t && s.rec.AnonymizedAt.IsZero() && matches(s, f) {
			recs = append(recs, s.rec)
		}
	}
	r.mu.Unlock()
	slices.SortFunc(recs, func(a, b leads.Record) int {
		return cmp.Or(b.LastActivity.Compare(a.LastActivity), strings.Compare(b.ID.String(), a.ID.String()))
	})
	from, _ := strconv.Atoi(page.Cursor())
	var out shared.Page[*leads.Lead]
	for i := from; i < len(recs) && len(out.Items) < page.Limit(); i++ {
		l, err := leads.Restore(recs[i])
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, l)
		if i+1 < len(recs) && len(out.Items) == page.Limit() {
			out.NextCursor = strconv.Itoa(i + 1)
		}
	}
	return out, nil
}

func matches(s stored, f appleads.ListFilter) bool {
	if f.Status != "" && s.rec.Status != f.Status {
		return false
	}
	if !f.Ad.IsZero() && !slices.ContainsFunc(s.entries, func(e leads.Entry) bool { return e.AdID == f.Ad }) {
		return false
	}
	if f.Name == "" {
		return true
	}
	byName := slices.ContainsFunc(strings.Fields(fold(s.rec.Name)), func(w string) bool {
		return strings.HasPrefix(w, fold(f.Name))
	})
	return byName || (f.Digits != "" && strings.Contains(s.rec.Phone, f.Digits))
}

// CountNew implements appleads.Repository.
func (r *Leads) CountNew(ctx context.Context) (int, error) {
	t, err := tenant(ctx)
	if err != nil {
		return 0, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for k, s := range r.rows {
		if k.tenant == t && s.rec.AnonymizedAt.IsZero() && s.rec.Status == leads.StatusNew {
			n++
		}
	}
	return n, nil
}

// HasLeadgen implements appleads.Repository.
func (r *Leads) HasLeadgen(ctx context.Context, leadgenID string) (bool, error) {
	t, err := tenant(ctx)
	if err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, s := range r.rows {
		if k.tenant == t && slices.ContainsFunc(s.entries, func(e leads.Entry) bool { return e.LeadgenID == leadgenID }) {
			return true, nil
		}
	}
	return false, nil
}

// DueForErasure implements appleads.Repository.
func (r *Leads) DueForErasure(ctx context.Context, before time.Time, limit int) ([]*leads.Lead, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	var recs []leads.Record
	for k, s := range r.rows {
		if k.tenant == t && s.rec.AnonymizedAt.IsZero() && s.rec.Status != leads.StatusConverted && !s.rec.LastActivity.After(before) {
			recs = append(recs, s.rec)
		}
	}
	r.mu.Unlock()
	slices.SortFunc(recs, func(a, b leads.Record) int { return a.LastActivity.Compare(b.LastActivity) })
	var out []*leads.Lead
	for _, rec := range recs[:min(len(recs), limit)] {
		l, err := leads.Restore(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// accents are the letters the search reads without their accent, as the
// Postgres adapter's translate() does.
var accents = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ù", "u", "û", "u",
	"ü", "u", "ç", "c", "ñ", "n")

// fold lowers s and drops its accents.
func fold(s string) string { return accents.Replace(strings.ToLower(strings.TrimSpace(s))) }
