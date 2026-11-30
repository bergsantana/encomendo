package audit

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Filter narrows Atividade da loja. Every field is optional.
//
// Area keeps the entries of one part of the admin. ActorKind keeps one kind
// of actor; Member keeps one staff member and implies ActorKind member.
// Entries with no one signed in (anonymous) are listed only with neither.
// From and To are civil dates in the store's time zone, both included.
type Filter struct {
	Area      *audit.Area
	ActorKind *audit.ActorKind
	Member    *shared.UserID
	From, To  *shared.CivilDate
}

func invalid(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}

// validate returns a validation error for a filter that cannot match
// anything or that the contract does not allow.
func (f Filter) validate() error {
	if f.Area != nil && !f.Area.Valid() {
		return invalid("area", "Área inválida.")
	}
	if f.ActorKind != nil && (!f.ActorKind.Valid() || *f.ActorKind == audit.ActorAnonymous) {
		return invalid("actorKind", "Tipo de ator inválido.")
	}
	if f.Member != nil && f.ActorKind != nil && *f.ActorKind != audit.ActorMember {
		return invalid("memberId", "Um membro da equipe só combina com o ator do tipo membro.")
	}
	if f.From != nil && f.To != nil && f.To.Before(*f.From) {
		return invalid("to", "A data final vem antes da inicial.")
	}
	return nil
}

// kind returns the actor kind the filter asks for, with a member filter
// implying member.
func (f Filter) kind() *audit.ActorKind {
	if f.Member != nil {
		k := audit.ActorMember
		return &k
	}
	return f.ActorKind
}

// matches reports whether e passes the filter's area and actor. The query
// narrows the rows, but one transaction may hold several entries, so the
// entries are checked too.
func (f Filter) matches(e audit.Entry) bool {
	if f.Area != nil && e.Area != *f.Area {
		return false
	}
	if k := f.kind(); k != nil && e.ActorKind != *k {
		return false
	}
	return f.Member == nil || e.Actor == *f.Member
}

// rowFilter builds what the repository picks transactions by. A reader who
// does not see costs never has the cost-only tables read, so a transaction
// made only of cost edits neither fills their page nor shows that the owner
// edited a cost (ADR 0034).
func (f Filter) rowFilter(ctx context.Context, tenant shared.TenantID, seesCosts bool, zone StoreZone) (RowFilter, error) {
	rf := RowFilter{Tenant: tenant, ActorKind: f.kind(), Actor: f.Member}
	if f.Area != nil {
		rf.Tables = tablesOf(*f.Area)
	}
	if !seesCosts {
		rf.SkipTables = costOnlyTables()
	}
	if f.From == nil && f.To == nil {
		return rf, nil
	}
	loc, err := zone.Location(ctx)
	if err != nil {
		return RowFilter{}, fmt.Errorf("store time zone: %w", err)
	}
	if f.From != nil {
		from, err := startOf(*f.From, loc)
		if err != nil {
			return RowFilter{}, err
		}
		rf.From = &from
	}
	if f.To != nil {
		// To is included, so the bound is the start of the next day.
		to, err := startOf(f.To.AddDays(1), loc)
		if err != nil {
			return RowFilter{}, err
		}
		rf.To = &to
	}
	return rf, nil
}

// startOf returns the instant d begins in loc, in UTC.
func startOf(d shared.CivilDate, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation(time.DateOnly, d.String(), loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("start of %s: %w", d, err)
	}
	return t.UTC(), nil
}

// tablesOf returns the catalogue's tables of one area.
func tablesOf(area audit.Area) []string {
	var out []string
	for _, t := range audit.Catalogue() {
		if t.Area == area {
			out = append(out, t.Name)
		}
	}
	return out
}

// costOnlyTables returns the tables whose every field is a cost, such as
// item_costs: for a reader who does not see costs they hold nothing to show.
func costOnlyTables() []string {
	var out []string
	for _, t := range audit.Catalogue() {
		if allCosts(t) {
			out = append(out, t.Name)
		}
	}
	return out
}

func allCosts(t audit.Table) bool {
	if len(t.Fields) == 0 {
		return false
	}
	for _, f := range t.Fields {
		if !f.Cost {
			return false
		}
	}
	return true
}
