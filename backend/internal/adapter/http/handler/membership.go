package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MembershipDeps is what the Minha conta handlers need.
type MembershipDeps struct {
	UseCases apptenancy.MyMembership
	Log      *slog.Logger
	// Leads is META_ENABLED: on, the answers carry notifyNewLeads and a
	// request's newLeads is saved; off, newLeads is ignored (ADR 0043).
	Leads bool
}

// Membership serves /api/v1/admin/membership: the caller's own membership
// and its "Avisos por e-mail" switch, for any staff role. The router puts
// authn with the backoffice audience in front, so a client token is 401
// before it gets here. Every answer is Cache-Control: no-store, since it is
// one person's account.
type Membership struct {
	uc    apptenancy.MyMembership
	log   *slog.Logger
	leads bool
}

// NewMembership returns the Minha conta handlers, or an error when a
// dependency is missing.
func NewMembership(d MembershipDeps) (*Membership, error) {
	if d.UseCases == nil || d.Log == nil {
		return nil, errors.New("handler: the membership handlers need use cases and a logger")
	}
	return &Membership{uc: d.UseCases, log: d.Log, leads: d.Leads}, nil
}

// Get is GET /api/v1/admin/membership.
func (m *Membership) Get(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	v, err := m.uc.Mine(r.Context())
	err = gone(err)
	reply(w, r, m.log, http.StatusOK, err, func() any { return dto.NewMyMembership(v, m.leads) })
}

// SetNotifications is PUT /api/v1/admin/membership/notifications. A stale
// version is 409 version_conflict.
func (m *Membership) SetNotifications(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	in, ok := decode(w, r, m.log, dto.StoreOrderNoticesRequest.Input)
	if !ok {
		return
	}
	if !m.leads {
		in.NewLeads = nil
	}
	v, err := m.uc.SetNotifications(r.Context(), in)
	err = gone(err)
	reply(w, r, m.log, http.StatusOK, err, func() any { return dto.NewMyMembership(v, m.leads) })
}

// gone turns "no membership" into 403: a member removed while their token
// still lives has nothing of their own to read or save, and the contract
// lists no 404 here. Any other error passes unchanged.
func gone(err error) error {
	if errors.Is(err, shared.ErrNotFound) {
		return shared.ErrForbidden
	}
	return err
}
