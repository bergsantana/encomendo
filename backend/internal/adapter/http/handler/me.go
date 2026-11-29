package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MeDeps is what the /api/v1/me handlers need.
type MeDeps struct {
	UseCases appidentity.ClientUseCases
	Log      *slog.Logger
}

// Me serves /api/v1/me, the client account (ADR 0033). The router puts the
// client authn in front, which refuses a staff token with 401, and the
// origin check in front of the write. Minhas encomendas (/api/v1/me/orders)
// joins it in step 7.13, over app/clientarea. Every answer is
// Cache-Control: no-store, since it is one person's account.
type Me struct {
	uc  appidentity.ClientUseCases
	log *slog.Logger
}

// NewMe returns the /api/v1/me handlers, or an error when a dependency is
// missing.
func NewMe(d MeDeps) (*Me, error) {
	if d.UseCases == nil || d.Log == nil {
		return nil, errors.New("handler: the /api/v1/me handlers need use cases and a logger")
	}
	return &Me{uc: d.UseCases, log: d.Log}, nil
}

// Profile is GET /api/v1/me.
func (m *Me) Profile(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	v, err := m.uc.ClientProfile(r.Context())
	m.profile(w, r, v, err)
}

// Rename is PUT /api/v1/me ("Seu nome"). A stale version is 409
// version_conflict.
func (m *Me) Rename(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in dto.RenameClientRequest
	if err := respond.Decode(w, r, &in, respond.DefaultMaxBodyBytes); err != nil {
		respond.StoreError(w, r, m.log, err)
		return
	}
	if in.Version == nil {
		respond.StoreError(w, r, m.log, shared.NewValidationError(shared.FieldError{Field: "version", Message: "Informe a versão."}))
		return
	}
	v, err := m.uc.RenameClient(r.Context(), in.Name, *in.Version)
	m.profile(w, r, v, err)
}

func (m *Me) profile(w http.ResponseWriter, r *http.Request, v appidentity.ClientProfileView, err error) {
	if err != nil {
		respond.StoreError(w, r, m.log, err)
		return
	}
	respond.JSON(w, r, m.log, http.StatusOK, dto.NewClientProfile(v))
}
