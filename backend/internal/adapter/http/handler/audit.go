package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AuditUseCases is what the Atividade handler calls: app/audit's Service.
type AuditUseCases interface {
	List(ctx context.Context, f appaudit.Filter, page shared.PageRequest) (shared.Page[appaudit.EntryView], error)
}

// AuditDeps is what the Atividade handler needs.
type AuditDeps struct {
	UseCases AuditUseCases
	Log      *slog.Logger
}

// Audit serves GET /api/v1/admin/audit, "Atividade da loja". The router puts
// authn and the suspended-store check in front; the use case needs audit:read
// (Dono and Admin) and decides what an Admin may see, so no cost or
// price-paid field is ever filtered here (ADR 0034). Every answer is
// Cache-Control: no-store: a page is never kept by anything along the way.
type Audit struct {
	uc  AuditUseCases
	log *slog.Logger
}

// NewAudit returns the Atividade handler, or an error when a dependency is
// missing.
func NewAudit(d AuditDeps) (*Audit, error) {
	if d.UseCases == nil || d.Log == nil {
		return nil, errors.New("handler: the audit handler needs use cases and a logger")
	}
	return &Audit{uc: d.UseCases, log: d.Log}, nil
}

// List is GET /api/v1/admin/audit: one page of entries, newest first. A
// filter or cursor that does not parse is 400 invalid, naming the field.
func (a *Audit) List(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	page, err := pageRequest(r)
	if err != nil {
		respond.Error(w, r, a.log, err)
		return
	}
	f, err := auditFilter(r)
	if err != nil {
		respond.Error(w, r, a.log, err)
		return
	}
	p, err := a.uc.List(r.Context(), f, page)
	reply(w, r, a.log, http.StatusOK, err, func() any { return dto.NewPage(p, dto.NewAuditEntry) })
}

// auditFilter reads area, actorKind, memberId, from and to. The use case
// checks the values that need the catalogue or each other (an unknown area,
// a member with another actor kind, a range that ends before it starts).
func auditFilter(r *http.Request) (appaudit.Filter, error) {
	q := r.URL.Query()
	var f appaudit.Filter
	var issues []shared.FieldError
	if v := q.Get("area"); v != "" {
		a := audit.Area(v)
		f.Area = &a
	}
	if v := q.Get("actorKind"); v != "" {
		k := audit.ActorKind(v)
		f.ActorKind = &k
	}
	if v := q.Get("memberId"); v != "" {
		id, err := shared.ParseUserID(v)
		if err != nil {
			issues = append(issues, shared.FieldError{Field: "memberId", Message: "Identificador inválido."})
		}
		f.Member = &id
	}
	f.From = auditDate(q.Get("from"), "from", &issues)
	f.To = auditDate(q.Get("to"), "to", &issues)
	if len(issues) > 0 {
		return appaudit.Filter{}, shared.NewValidationError(issues...)
	}
	return f, nil
}

// auditDate reads an optional civil date, recording a problem when it is
// not AAAA-MM-DD.
func auditDate(raw, field string, issues *[]shared.FieldError) *shared.CivilDate {
	if raw == "" {
		return nil
	}
	d, err := shared.ParseCivilDate(raw)
	if err != nil {
		*issues = append(*issues, shared.FieldError{Field: field, Message: "Use uma data no formato AAAA-MM-DD."})
		return nil
	}
	return &d
}
