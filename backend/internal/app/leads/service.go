package leads

import (
	"context"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Deps are the Service's ports. Forms and Events are the worker's and may be
// nil in the API; Privacy may be nil in the worker. Every other one is
// required.
type Deps struct {
	Leads     Repository
	Refs      Refs
	Customers Customers
	Names     Names
	WhatsApp  WhatsApp
	Store     Store
	Privacy   PrivacySource
	Forms     Forms
	Events    Events
	Publisher appshared.EventPublisher
	// Plan says whether the store's plan includes Interessados (ADR 0049
	// section 9): every staff use case asks it right after authorizing.
	Plan PlanFeatures
	// News opens and closes aceites de novidades (app/campaigns' ForLeads
	// through adapter/inproc, ADR 0043, phase 5); nil leaves them alone.
	News  News
	Cache appshared.Cache
	Tx    appshared.TxManager
	Clock appshared.Clock
	IDs   appshared.IDGenerator
}

// Service implements the leads context's use cases.
type Service struct{ d Deps }

var (
	_ UseCases  = (*Service)(nil)
	_ ForOrders = (*Service)(nil)
	_ ForSystem = (*Service)(nil)
)

// UseCases is what the leads handlers call; each checks its own permission.
type UseCases interface {
	List(ctx context.Context, q ListQuery, page shared.PageRequest) (shared.Page[Summary], error)
	Get(ctx context.Context, id shared.ID) (View, error)
	Create(ctx context.Context, in NewInput) (View, error)
	Correct(ctx context.Context, in CorrectInput) (View, error)
	Move(ctx context.Context, in MoveInput) (View, error)
	AddNote(ctx context.Context, in NoteInput) (View, error)
	Anonymize(ctx context.Context, in VersionInput) (View, error)
	Today(ctx context.Context) (TodayView, error)
	Privacy(ctx context.Context) (PrivacyView, error)
}

// ForOrders is what app/order calls for "Criar pedido", through a port in
// adapter/inproc, inside the order's transaction.
type ForOrders interface {
	ConvertForOrder(ctx context.Context, in ConvertInput) (shared.ID, error)
}

// ForSystem is what the worker runs in a store's system scope.
type ForSystem interface {
	ApplyEvents(ctx context.Context) (ApplyResult, error)
	AnonymizeDue(ctx context.Context) (int64, error)
}

// NewService returns the service, or an error naming a missing dependency.
func NewService(d Deps) (*Service, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Leads", d.Leads == nil}, {"Plan", d.Plan == nil}, {"Refs", d.Refs == nil}, {"Customers", d.Customers == nil}, {"Names", d.Names == nil},
		{"WhatsApp", d.WhatsApp == nil}, {"Store", d.Store == nil}, {"Publisher", d.Publisher == nil},
		{"Cache", d.Cache == nil}, {"Tx", d.Tx == nil}, {"Clock", d.Clock == nil}, {"IDs", d.IDs == nil},
		{"Forms and Events together", (d.Forms == nil) != (d.Events == nil)},
	} {
		if dep.missing {
			return nil, fmt.Errorf("leads service: %s is required", dep.name)
		}
	}
	return &Service{d: d}, nil
}

// leadAt reads the lead inside the caller's transaction and checks the
// version the screen read.
func (s *Service) leadAt(ctx context.Context, id shared.ID, version int) (*leads.Lead, error) {
	l, err := s.d.Leads.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if l.Version() != version {
		return nil, shared.ErrVersionConflict
	}
	return l, nil
}
