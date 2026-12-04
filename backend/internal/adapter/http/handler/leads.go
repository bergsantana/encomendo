package handler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Leads serves "Interessados" under /api/v1/admin/leads (ADR 0043, phase
// 3). Each use case checks its own permission (order:read, order:write,
// order:manage). The router mounts these routes only with META_ENABLED on,
// but for getLeadsToday, which then answers no entry. Staff data: none of
// them is mounted on the store page (rule 7).
type Leads struct {
	uc  appleads.UseCases
	log *slog.Logger
}

// NewLeads returns the handlers, or an error when a dependency is missing.
func NewLeads(uc appleads.UseCases, log *slog.Logger) (*Leads, error) {
	if uc == nil || log == nil {
		return nil, errors.New("handler: the leads handlers need use cases and a logger")
	}
	return &Leads{uc: uc, log: log}, nil
}

// leadID reads the path's leadId; one that is not an id answers 404.
func (h *Leads) leadID(w http.ResponseWriter, r *http.Request) (shared.ID, bool) {
	return idParam[shared.ID](w, r, h.log, "leadId")
}

// List is GET /api/v1/admin/leads.
func (h *Leads) List(w http.ResponseWriter, r *http.Request) {
	q, err := readListQuery(r, false)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	in := appleads.ListQuery{Status: leads.Status(r.URL.Query().Get("status")), Search: q.text}
	if raw := r.URL.Query().Get("adId"); raw != "" {
		if in.Ad, err = shared.ParseID(raw); err != nil {
			respond.Error(w, r, h.log, shared.NewValidationError(shared.FieldError{Field: "adId", Message: "Escolha um anúncio da lista."}))
			return
		}
	}
	page, err := h.uc.List(r.Context(), in, q.page)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewPage(page, dto.NewLeadSummary) })
}

// Create is POST /api/v1/admin/leads: "Novo interessado".
func (h *Leads) Create(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.NewLeadRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.Create(r.Context(), in)
	reply(w, r, h.log, http.StatusCreated, err, func() any { return dto.NewLead(v) })
}

// Today is GET /api/v1/admin/leads/today.
func (h *Leads) Today(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Today(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.LeadsToday{NewCount: v.NewCount} })
}

// Get is GET /api/v1/admin/leads/{leadId}.
func (h *Leads) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := h.leadID(w, r)
	if !ok {
		return
	}
	v, err := h.uc.Get(r.Context(), id)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewLead(v) })
}

// Update is PUT /api/v1/admin/leads/{leadId}: "Corrigir dados".
func (h *Leads) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := h.leadID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.UpdateLeadRequest) (appleads.CorrectInput, error) { return req.Input(id) })
	if !ok {
		return
	}
	v, err := h.uc.Correct(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewLead(v) })
}

// Move is POST /api/v1/admin/leads/{leadId}/status.
func (h *Leads) Move(w http.ResponseWriter, r *http.Request) {
	id, ok := h.leadID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.LeadStatusRequest) (appleads.MoveInput, error) { return req.Input(id) })
	if !ok {
		return
	}
	v, err := h.uc.Move(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewLead(v) })
}

// AddNote is POST /api/v1/admin/leads/{leadId}/notes.
func (h *Leads) AddNote(w http.ResponseWriter, r *http.Request) {
	id, ok := h.leadID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.LeadNoteRequest) (appleads.NoteInput, error) {
		return appleads.NoteInput{ID: id, Text: req.Text}, nil
	})
	if !ok {
		return
	}
	v, err := h.uc.AddNote(r.Context(), in)
	reply(w, r, h.log, http.StatusCreated, err, func() any { return dto.NewLead(v) })
}

// Anonymize is POST /api/v1/admin/leads/{leadId}/anonymize: "Apagar dados".
func (h *Leads) Anonymize(w http.ResponseWriter, r *http.Request) {
	id, ok := h.leadID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.LeadVersionRequest) (appleads.VersionInput, error) {
		return appleads.VersionInput{ID: id, Version: req.Version}, nil
	})
	if !ok {
		return
	}
	v, err := h.uc.Anonymize(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewLead(v) })
}

// NoLeadsToday is GET /api/v1/admin/leads/today while META_ENABLED is off:
// no entry, so Hoje can always ask (getLeadsToday).
func NoLeadsToday(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `{"newCount":0}`) // the client may have gone; nothing to do then
}

// StorePrivacy serves GET /api/v1/store/privacy: the store page's privacy
// notice's data (getStorePrivacy), mounted only with META_ENABLED on.
type StorePrivacy struct {
	uc  appleads.UseCases
	log *slog.Logger
}

// NewStorePrivacy returns the handler, or an error when a dependency is
// missing.
func NewStorePrivacy(uc appleads.UseCases, log *slog.Logger) (*StorePrivacy, error) {
	if uc == nil || log == nil {
		return nil, errors.New("handler: the privacy notice needs use cases and a logger")
	}
	return &StorePrivacy{uc: uc, log: log}, nil
}

// Get is GET /api/v1/store/privacy.
func (h *StorePrivacy) Get(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Privacy(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewStorePrivacy(v) })
}
