package tenancy

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// Deps are the Service's and the Lookup's ports. Every one is required.
type Deps struct {
	Tenants Tenants
	Members Members
	// Notices stores the members' email switch. Only SetNotifications and
	// NewNotices use it; SetNotifications returns an error while it is nil,
	// and NewNotices refuses it.
	Notices     MemberNotices
	Invitations Invitations
	Users       UserDirectory
	Workflows   WorkflowPresets
	Mailer      InvitationMailer
	Tx          appshared.TxManager
	Clock       appshared.Clock
	IDs         appshared.IDGenerator
	Secrets     appshared.SecretGenerator
	Events      appshared.EventPublisher
	// Slugs refuses the reserved labels, the configured hosts' included.
	Slugs tenancy.SlugPolicy
}

// Service implements UseCases: creating a store, its settings, its team and
// invitations.
type Service struct {
	tenants     Tenants
	members     Members
	notices     MemberNotices
	invitations Invitations
	users       UserDirectory
	workflows   WorkflowPresets
	mailer      InvitationMailer
	tx          appshared.TxManager
	clock       appshared.Clock
	ids         appshared.IDGenerator
	secrets     appshared.SecretGenerator
	events      appshared.EventPublisher
	slugs       tenancy.SlugPolicy
}

// NewService returns a Service over d.
func NewService(d Deps) *Service {
	return &Service{
		tenants: d.Tenants, members: d.Members, notices: d.Notices, invitations: d.Invitations,
		users: d.Users, workflows: d.Workflows, mailer: d.Mailer,
		tx: d.Tx, clock: d.Clock, ids: d.IDs, secrets: d.Secrets, events: d.Events,
		slugs: d.Slugs,
	}
}

// CreateTenant creates a store with the caller as its owner, the default
// settings and the default status workflow (ADR 0006). It works with or
// without a store selected, and leaves the session as it is: the app
// switches to the new store next (ADR 0010). It returns a ValidationError
// for the name or slug, tenancy.ErrSlugTaken when another store has the
// slug, and tenancy.ErrOwnsUnpaidStore while the caller is the Dono of a
// store suspended for not paying Encomendo (ADR 0049 C28).
func (s *Service) CreateTenant(ctx context.Context, in CreateTenantInput) (TenantView, error) {
	by, err := authz.RequireUser(ctx)
	if err != nil {
		return TenantView{}, err
	}
	name, nameErr := tenancy.ParseStoreName(in.Name)
	slug, slugErr := s.slugs.Parse(in.Slug)
	if err := shared.MergeValidation(nameErr, slugErr); err != nil {
		return TenantView{}, err
	}
	if err := s.refuseUnpaidOwner(ctx, by.UserID()); err != nil {
		return TenantView{}, err
	}
	t, err := tenancy.NewTenant(shared.TenantID(s.ids.NewID()), name, slug, s.clock.Now())
	if err != nil {
		return TenantView{}, err
	}
	// The new store's own scope, which tenant creation alone may set (ADR
	// 0009); the user is there for the audit trail.
	ctx = appshared.WithScope(ctx, appshared.Scope{TenantID: t.ID(), UserID: by.UserID()})
	if err := s.tx.WithinTx(ctx, func(ctx context.Context) error { return s.createTenant(ctx, t, by.UserID()) }); err != nil {
		return TenantView{}, err
	}
	return tenantView(t), nil
}

// refuseUnpaidOwner returns tenancy.ErrOwnsUnpaidStore when user is the
// Dono of an unpaid store. Each store gets one free trial (ADR 0049 Q4), so
// a Dono who stopped paying could otherwise open a new store and trial
// instead of paying (C28). Only the Dono is refused: a member of an unpaid
// store who owns nothing there is not the one who pays. It reads in a scope
// of the user alone, which alone shows every store of theirs (ADR 0010).
func (s *Service) refuseUnpaidOwner(ctx context.Context, user shared.UserID) error {
	ctx = appshared.WithScope(ctx, appshared.Scope{UserID: user})
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		stores, err := s.members.MembershipsOfUser(ctx, user)
		if err != nil {
			return fmt.Errorf("read the caller's stores: %w", err)
		}
		for _, sm := range stores {
			if sm.Membership.Role() == shared.RoleOwner && sm.Tenant.Unpaid() {
				return tenancy.ErrOwnsUnpaidStore
			}
		}
		return nil
	})
}

func (s *Service) createTenant(ctx context.Context, t *tenancy.Tenant, owner shared.UserID) error {
	workflow, err := s.workflows.DefaultWorkflow(ctx)
	if err != nil {
		return fmt.Errorf("read default workflow: %w", err)
	}
	if err := s.tenants.InsertTenant(ctx, t); err != nil {
		if errors.Is(err, shared.ErrConflict) {
			return tenancy.ErrSlugTaken
		}
		return fmt.Errorf("insert tenant: %w", err)
	}
	settings, err := tenancy.DefaultSettings(t.ID(), workflow)
	if err != nil {
		return err
	}
	if err := s.tenants.InsertSettings(ctx, settings); err != nil {
		return fmt.Errorf("insert settings: %w", err)
	}
	m, err := tenancy.NewOwnerMembership(t.ID(), owner, t.CreatedAt())
	if err != nil {
		return err
	}
	if err := s.members.InsertMembership(ctx, m); err != nil {
		return fmt.Errorf("insert owner: %w", err)
	}
	return s.events.Publish(ctx, tenancy.TenantCreated{Owner: owner, Slug: t.Slug().String()})
}

// mustExist wraps err from reading a row that always exists for a store in
// the caller's scope, such as its settings. Its absence is a bug, so a
// missing row stays a 500 instead of becoming a 404; other errors pass
// through wrapped.
func mustExist(what string, err error) error {
	if errors.Is(err, shared.ErrNotFound) {
		return fmt.Errorf("tenancy: %s: the row is missing", what)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// CheckStore says whether the caller may work in their selected store now
// (Tenant.Admit): nil when it is active or none is selected;
// tenancy.ErrTenantSuspended when the platform suspended it (ADR 0022); and
// when it is unpaid (ADR 0049 section 8), tenancy.ErrUnpaidOwner for its
// Dono, which the router lets through only on the routes that work while
// unpaid, and tenancy.ErrTenantUnpaid for every other role. The router
// calls it before every tenant-scoped admin route; it is not on UseCases,
// which the handlers call. It reads the status uncached, under the caller's
// own scope, because only SQL suspends a store or marks it unpaid and no
// event could clear a cache. The role is the token's, as every use case's
// authorization reads it. A failed read is an ErrUnavailable, a 503 the
// client retries, so the request fails closed as it does when the denylist
// cannot be read (ADR 0013).
func (s *Service) CheckStore(ctx context.Context) error {
	by, err := authz.RequireUser(ctx)
	if err != nil {
		return err
	}
	if !by.HasTenant() {
		return nil // the use case answers tenant_required
	}
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		t, err := s.tenants.TenantByID(ctx, by.TenantID())
		if errors.Is(err, shared.ErrNotFound) {
			return mustExist("read store status", err) // a valid token names a store that exists: a bug
		}
		if err != nil {
			return fmt.Errorf("read store status: %w: %w", shared.ErrUnavailable, err)
		}
		return t.Admit(by.Role())
	})
}
