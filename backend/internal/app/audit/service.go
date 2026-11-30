package audit

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RetentionMonths is how long audit rows are kept (ADR 0034).
const RetentionMonths = 12

// maxRounds bounds how many pages of transactions one List reads to fill a
// page of entries, so a filter that matches almost nothing cannot scan the
// whole log in one request.
const maxRounds = 10

// Service reads and purges the audit log.
type Service struct {
	rows   Rows
	names  Names
	labels Labels
	zone   StoreZone
	tx     appshared.TxManager
	clock  appshared.Clock
	ids    opaque
}

// NewService returns a Service over its ports. key is the audit key, from
// DeriveKey, of at least MinKeyLength bytes. It returns an error naming the
// first port that is missing or the key problem.
func NewService(rows Rows, names Names, labels Labels, zone StoreZone, tx appshared.TxManager, clock appshared.Clock, key []byte) (*Service, error) {
	switch {
	case rows == nil:
		return nil, errors.New("audit service: Rows is required")
	case names == nil:
		return nil, errors.New("audit service: Names is required")
	case labels == nil:
		return nil, errors.New("audit service: Labels is required")
	case zone == nil:
		return nil, errors.New("audit service: StoreZone is required")
	case tx == nil:
		return nil, errors.New("audit service: Tx is required")
	case clock == nil:
		return nil, errors.New("audit service: Clock is required")
	case len(key) < MinKeyLength:
		return nil, fmt.Errorf("audit service: the key needs at least %d bytes, got %d", MinKeyLength, len(key))
	}
	ids, err := newOpaque(key)
	if err != nil {
		return nil, err
	}
	return &Service{rows: rows, names: names, labels: labels, zone: zone, tx: tx, clock: clock, ids: ids}, nil
}

// List returns one page of the store's activity, newest first (audit:read:
// Dono and Admin). A page holds whole transactions: at least page.Limit()
// entries when more exist, and a transaction that touched several subjects
// shows them all, so a page may run over the limit. Cost fields reach only a
// reader who sees costs. It returns a validation error for a bad filter or
// a cursor that was altered or made for another store.
func (s *Service) List(ctx context.Context, f Filter, page shared.PageRequest) (shared.Page[EntryView], error) {
	by, err := authz.Require(ctx, identity.PermAuditRead)
	if err != nil {
		return shared.Page[EntryView]{}, err
	}
	if err := f.validate(); err != nil {
		return shared.Page[EntryView]{}, err
	}
	var after *Position
	if page.Cursor() != "" {
		p, err := s.ids.open(by.TenantID(), page.Cursor())
		if err != nil {
			return shared.Page[EntryView]{}, err
		}
		after = &p
	}
	viewer := audit.Viewer{Store: by.TenantID(), SeesCosts: identity.SeesCosts(by.Role())}
	var out shared.Page[EntryView]
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		rf, err := f.rowFilter(ctx, viewer.Store, viewer.SeesCosts, s.zone)
		if err != nil {
			return err
		}
		entries, next, err := s.collect(ctx, f, rf, viewer, after, page.Limit())
		if err != nil {
			return err
		}
		views, err := s.views(ctx, viewer.Store, entries)
		if err != nil {
			return err
		}
		out = shared.Page[EntryView]{Items: views}
		if next != nil {
			out.NextCursor = s.ids.seal(viewer.Store, *next)
		}
		return nil
	})
	if err != nil {
		return shared.Page[EntryView]{}, err
	}
	return out, nil
}

// collect reads pages of transactions until it has limit entries or the log
// is exhausted. It returns the position to continue from, nil on the last
// page.
func (s *Service) collect(ctx context.Context, f Filter, rf RowFilter, v audit.Viewer, after *Position, limit int) ([]audit.Entry, *Position, error) {
	var entries []audit.Entry
	for round := 0; round < maxRounds; round++ {
		got, err := s.rows.Page(ctx, rf, after, limit)
		if err != nil {
			return nil, nil, fmt.Errorf("read audit rows: %w", err)
		}
		if len(got.Rows) == 0 {
			return entries, nil, nil
		}
		for _, e := range audit.Explain(got.Rows, v) {
			if f.matches(e) {
				entries = append(entries, e)
			}
		}
		last := lastPosition(got.Rows)
		if !got.More {
			return entries, nil, nil
		}
		after = &last
		if len(entries) >= limit {
			break
		}
	}
	return entries, after, nil
}

// lastPosition is the position of the last transaction in rows, which Rows
// returns newest first with each transaction's rows together.
func lastPosition(rows []audit.Row) Position {
	end := rows[len(rows)-1]
	p := Position{At: end.At, Xact: end.Xact, FirstRow: end.ID}
	if end.Xact == 0 {
		return p // a row before 0023 is its own transaction
	}
	for _, r := range rows {
		if r.Xact != end.Xact {
			continue
		}
		if r.At.After(p.At) {
			p.At = r.At
		}
		if r.ID < p.FirstRow {
			p.FirstRow = r.ID
		}
	}
	return p
}

// views turns entries into views: opaque ids, member names and the labels
// the rows did not carry, all read in the reader's own transaction.
func (s *Service) views(ctx context.Context, tenant shared.TenantID, entries []audit.Entry) ([]EntryView, error) {
	names, err := s.memberNames(ctx, entries)
	if err != nil {
		return nil, err
	}
	labels, err := s.subjectLabels(ctx, entries)
	if err != nil {
		return nil, err
	}
	out := make([]EntryView, 0, len(entries))
	for _, e := range entries {
		out = append(out, EntryView{
			ID:      s.ids.entryID(tenant, e.Xact, e.FirstRow),
			At:      e.At.UTC(),
			Actor:   actorOf(e, names),
			Action:  e.Action,
			Area:    e.Area,
			Subject: subjectOf(e.Subject, labels),
			Changes: changesOf(e.Changes),
		})
	}
	return out, nil
}

func (s *Service) memberNames(ctx context.Context, entries []audit.Entry) (map[shared.UserID]string, error) {
	var ids []shared.UserID
	seen := map[shared.UserID]bool{}
	for _, e := range entries {
		if e.ActorKind == audit.ActorMember && !e.Actor.IsZero() && !seen[e.Actor] {
			seen[e.Actor] = true
			ids = append(ids, e.Actor)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	names, err := s.names.Members(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read member names: %w", err)
	}
	return names, nil
}

func (s *Service) subjectLabels(ctx context.Context, entries []audit.Entry) (map[audit.Subject]string, error) {
	var subjects []audit.Subject
	seen := map[audit.Subject]bool{}
	for _, e := range entries {
		sub := e.Subject
		if sub.Label != "" || sub.ID == "" || seen[sub] {
			continue
		}
		seen[sub] = true
		subjects = append(subjects, sub)
	}
	if len(subjects) == 0 {
		return nil, nil
	}
	labels, err := s.labels.Labels(ctx, subjects)
	if err != nil {
		return nil, fmt.Errorf("read subject labels: %w", err)
	}
	return labels, nil
}

// actorOf builds the actor view: a staff member carries an id and a name,
// every other kind its kind alone (AuditActor).
func actorOf(e audit.Entry, names map[shared.UserID]string) ActorView {
	if e.ActorKind != audit.ActorMember {
		return ActorView{Kind: e.ActorKind}
	}
	if e.Actor.IsZero() {
		// A member row with no user: never show an all-zero id.
		return ActorView{Kind: audit.ActorMember, Name: FormerMemberName}
	}
	id := e.Actor
	name := names[id]
	if name == "" {
		name = FormerMemberName
	}
	return ActorView{Kind: audit.ActorMember, UserID: &id, Name: name}
}

func subjectOf(s audit.Subject, labels map[audit.Subject]string) SubjectView {
	label := s.Label
	if label == "" {
		label = labels[s] // empty when the reader may not read it
	}
	return SubjectView{Kind: s.Kind, ID: s.ID, Label: label}
}

func changesOf(changes []audit.Change) []ChangeView {
	out := make([]ChangeView, 0, len(changes))
	for _, c := range changes {
		out = append(out, ChangeView{
			Row: c.Row, Part: c.Part, Field: c.Field, Label: c.Label, Kind: c.Kind,
			From: c.From, To: c.To, Currency: c.Currency,
		})
	}
	return out
}

// Purge deletes the audit rows of the store of the system scope that are
// older than the retention, and returns how many. Only the worker's system
// principal may call it (ADR 0034).
func (s *Service) Purge(ctx context.Context) (int64, error) {
	return (&Purger{rows: s.rows, tx: s.tx, clock: s.clock}).Purge(ctx)
}

// Purger is the retention half of the audit, for cmd/worker: it needs no
// key, names or labels, so the worker holds no secret it does not use.
type Purger struct {
	rows  Rows
	tx    appshared.TxManager
	clock appshared.Clock
}

// NewPurger returns the audit's purge over rows. Every dependency is
// required.
func NewPurger(rows Rows, tx appshared.TxManager, clock appshared.Clock) (*Purger, error) {
	if rows == nil || tx == nil || clock == nil {
		return nil, errors.New("audit purger: Rows, Tx and Clock are required")
	}
	return &Purger{rows: rows, tx: tx, clock: clock}, nil
}

// Purge deletes the audit rows of the store of the system scope that are
// older than RetentionMonths, and returns how many. Only a system principal
// may call it (authz.RequireSystem).
func (p *Purger) Purge(ctx context.Context) (int64, error) {
	by, err := authz.RequireSystem(ctx)
	if err != nil {
		return 0, err
	}
	before := p.clock.Now().AddDate(0, -RetentionMonths, 0)
	var n int64
	err = p.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if n, err = p.rows.Purge(ctx, by.TenantID(), before); err != nil {
			return fmt.Errorf("purge audit rows: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}
