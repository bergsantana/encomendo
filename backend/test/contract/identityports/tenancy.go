package identityports

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// TenancyHarness is identity's two ports into tenancy, with ways to set up
// what they read. adapter/inproc builds them on tenancy's Lookup; the fakes
// on in-memory lists.
type TenancyHarness struct {
	Memberships appidentity.Memberships
	Invitations appidentity.Invitations
	Tx          appshared.TxManager
	// NewStore creates a store named name, owned by someone else, and
	// returns its summary.
	NewStore func(t *testing.T, name string) appidentity.TenantSummary
	// NewUser creates an account with email and returns its id.
	NewUser func(t *testing.T, email string) shared.UserID
	// AddMember makes user a member of store with role.
	AddMember func(t *testing.T, store shared.TenantID, user shared.UserID, role shared.Role)
	// Suspend suspends store, as the platform does by SQL (ADR 0022).
	Suspend func(t *testing.T, store shared.TenantID)
	// MarkUnpaid makes store unpaid, as the billing trigger does (ADR 0049
	// C4).
	MarkUnpaid func(t *testing.T, store shared.TenantID)
	// Invite creates a pending invitation of email to store, sent by its
	// owner and expiring at expires, and returns the hash of its link's
	// secret.
	Invite func(t *testing.T, store shared.TenantID, email string, role shared.Role, expires time.Time) shared.SecretHash
	// NewEmail returns an address no account or invitation uses yet, in
	// lower case, so the suites can run twice against one database.
	NewEmail func(t *testing.T) string
	// Now is the time the invitations are judged at, at the store's
	// precision (microseconds for Postgres).
	Now time.Time
}

func mustEmail(t *testing.T, s string) identity.Email {
	t.Helper()
	e, err := identity.ParseEmail(s)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func scoped(t *testing.T, tx appshared.TxManager, s appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := tx.WithinTx(appshared.WithScope(context.Background(), s), fn); err != nil {
		t.Fatal(err)
	}
}

// RunMembershipsContract checks that a user's memberships are all visible
// in a scope of that user alone, sorted by store name, and that a store's
// scope or another user's shows no more than RLS allows (ADR 0010).
func RunMembershipsContract(t *testing.T, newHarness func(t *testing.T) TenancyHarness) {
	h := newHarness(t)
	user := h.NewUser(t, h.NewEmail(t))
	beta, alfa, gama := h.NewStore(t, "Beta"), h.NewStore(t, "Alfa"), h.NewStore(t, "Gama")
	h.AddMember(t, beta.ID, user, shared.RoleStaff)
	h.AddMember(t, alfa.ID, user, shared.RoleAdmin)

	scoped(t, h.Tx, appshared.Scope{UserID: user}, func(ctx context.Context) error {
		ms, err := h.Memberships.MembershipsOf(ctx, user)
		want := []appidentity.Membership{{Tenant: alfa, Role: shared.RoleAdmin}, {Tenant: beta, Role: shared.RoleStaff}}
		if err != nil || len(ms) != 2 || ms[0] != want[0] || ms[1] != want[1] {
			t.Errorf("in the user's scope: %+v, %v; want %+v", ms, err, want)
		}
		return nil
	})
	scoped(t, h.Tx, appshared.Scope{TenantID: beta.ID, UserID: user}, func(ctx context.Context) error {
		ms, err := h.Memberships.MembershipsOf(ctx, user)
		if err != nil || len(ms) != 1 || ms[0].Tenant.ID != beta.ID {
			t.Errorf("in Beta's scope: %+v, %v; want Beta only", ms, err)
		}
		return nil
	})
	stranger := h.NewUser(t, h.NewEmail(t))
	scoped(t, h.Tx, appshared.Scope{UserID: stranger}, func(ctx context.Context) error {
		ms, err := h.Memberships.MembershipsOf(ctx, user)
		if err != nil || ms == nil || len(ms) != 0 {
			t.Errorf("in another user's scope: %+v, %v; want an empty list", ms, err)
		}
		mine, err := h.Memberships.MembershipsOf(ctx, stranger)
		if err != nil || mine == nil || len(mine) != 0 {
			t.Errorf("a user with no store: %+v, %v; want an empty list", mine, err)
		}
		return nil
	})
	_ = gama // a store the user is not in

	// A suspended store stays in the list, marked (ADR 0022); so does an
	// unpaid one, marked unpaid and not suspended (ADR 0049 C17).
	h.Suspend(t, beta.ID)
	h.MarkUnpaid(t, alfa.ID)
	scoped(t, h.Tx, appshared.Scope{UserID: user}, func(ctx context.Context) error {
		ms, err := h.Memberships.MembershipsOf(ctx, user)
		if err != nil || len(ms) != 2 || ms[0].Tenant.Suspended || !ms[0].Tenant.Unpaid || ms[0].Tenant.ID != alfa.ID ||
			!ms[1].Tenant.Suspended || ms[1].Tenant.Unpaid || ms[1].Tenant.ID != beta.ID {
			t.Errorf("after suspending Beta and Alfa unpaid: %+v, %v; want Alfa marked unpaid and Beta marked suspended", ms, err)
		}
		return nil
	})
}

// RunInvitationsContract checks that a pending invitation is found and used
// up only in its own store's scope, once, by the invited email, and that a
// member is refused without using it up (ADR 0011).
func RunInvitationsContract(t *testing.T, newHarness func(t *testing.T) TenancyHarness) {
	t.Run("found and joined in its store's scope", func(t *testing.T) { invitationsJoin(t, newHarness(t)) })
	t.Run("invisible from another store's scope", func(t *testing.T) { invitationsOtherScope(t, newHarness(t)) })
	t.Run("expired is not pending", func(t *testing.T) { invitationsExpired(t, newHarness(t)) })
	t.Run("another email or a member is refused", func(t *testing.T) { invitationsRefused(t, newHarness(t)) })
	t.Run("a suspended store is marked", func(t *testing.T) { invitationsSuspended(t, newHarness(t)) })
	t.Run("an unpaid store is marked", func(t *testing.T) { invitationsUnpaid(t, newHarness(t)) })
}

func invitationsJoin(t *testing.T, h TenancyHarness) {
	store := h.NewStore(t, "Alta")
	invited := h.NewEmail(t)
	hash := h.Invite(t, store.ID, invited, shared.RoleViewer, h.Now.Add(time.Hour))
	user := h.NewUser(t, invited)
	email := mustEmail(t, strings.ToUpper(invited))
	scoped(t, h.Tx, appshared.Scope{TenantID: store.ID}, func(ctx context.Context) error {
		p, err := h.Invitations.PendingInvitation(ctx, store.ID, hash, h.Now)
		if err != nil || p.Tenant != store || p.Role != shared.RoleViewer || p.Email.Key() != invited || p.ID.IsZero() {
			t.Errorf("PendingInvitation = %+v, %v", p, err)
		}
		return h.Invitations.JoinByInvitation(ctx, appidentity.Join{Tenant: store.ID, Hash: hash, User: user, Email: email, At: h.Now})
	})
	scoped(t, h.Tx, appshared.Scope{TenantID: store.ID}, func(ctx context.Context) error {
		if _, err := h.Invitations.PendingInvitation(ctx, store.ID, hash, h.Now); !errors.Is(err, tenancy.ErrInvitationNotPending) {
			t.Errorf("after joining: %v, want ErrInvitationNotPending", err)
		}
		return nil
	})
	scoped(t, h.Tx, appshared.Scope{UserID: user}, func(ctx context.Context) error {
		ms, err := h.Memberships.MembershipsOf(ctx, user)
		if err != nil || len(ms) != 1 || ms[0].Tenant.ID != store.ID || ms[0].Role != shared.RoleViewer {
			t.Errorf("memberships after joining = %+v, %v", ms, err)
		}
		return nil
	})
}

func invitationsOtherScope(t *testing.T, h TenancyHarness) {
	store, other := h.NewStore(t, "Alta"), h.NewStore(t, "Beta")
	hash := h.Invite(t, store.ID, h.NewEmail(t), shared.RoleStaff, h.Now.Add(time.Hour))
	scoped(t, h.Tx, appshared.Scope{TenantID: other.ID}, func(ctx context.Context) error {
		if _, err := h.Invitations.PendingInvitation(ctx, store.ID, hash, h.Now); !errors.Is(err, tenancy.ErrInvitationNotPending) {
			t.Errorf("from another store's scope: %v, want ErrInvitationNotPending", err)
		}
		return nil
	})
}

func invitationsExpired(t *testing.T, h TenancyHarness) {
	store := h.NewStore(t, "Alta")
	hash := h.Invite(t, store.ID, h.NewEmail(t), shared.RoleStaff, h.Now.Add(time.Minute))
	scoped(t, h.Tx, appshared.Scope{TenantID: store.ID}, func(ctx context.Context) error {
		if _, err := h.Invitations.PendingInvitation(ctx, store.ID, hash, h.Now.Add(time.Minute)); !errors.Is(err, tenancy.ErrInvitationNotPending) {
			t.Errorf("at expiry: %v, want ErrInvitationNotPending", err)
		}
		return nil
	})
}

func invitationsRefused(t *testing.T, h TenancyHarness) {
	store := h.NewStore(t, "Alta")
	invitedAddr := h.NewEmail(t)
	hash := h.Invite(t, store.ID, invitedAddr, shared.RoleStaff, h.Now.Add(time.Hour))
	member := h.NewUser(t, h.NewEmail(t))
	h.AddMember(t, store.ID, member, shared.RoleViewer)
	wrongAddr := h.NewEmail(t)
	outsider := h.NewUser(t, wrongAddr)
	wrong, invited := mustEmail(t, wrongAddr), mustEmail(t, invitedAddr)
	scoped(t, h.Tx, appshared.Scope{TenantID: store.ID}, func(ctx context.Context) error {
		err := h.Invitations.JoinByInvitation(ctx, appidentity.Join{Tenant: store.ID, Hash: hash, User: outsider, Email: wrong, At: h.Now})
		if !errors.Is(err, tenancy.ErrInvitationNotPending) {
			t.Errorf("another email: %v, want ErrInvitationNotPending", err)
		}
		err = h.Invitations.JoinByInvitation(ctx, appidentity.Join{Tenant: store.ID, Hash: hash, User: member, Email: invited, At: h.Now})
		if !errors.Is(err, tenancy.ErrAlreadyMember) {
			t.Errorf("a member: %v, want ErrAlreadyMember", err)
		}
		if _, err := h.Invitations.PendingInvitation(ctx, store.ID, hash, h.Now); err != nil {
			t.Errorf("the refused joins used the invitation up: %v", err)
		}
		return nil
	})
}

// invitationsSuspended: an invitation to a suspended store still reads, with
// its store marked, so identity can refuse it (ADR 0022).
func invitationsSuspended(t *testing.T, h TenancyHarness) {
	store := h.NewStore(t, "Pausada")
	email := h.NewEmail(t)
	hash := h.Invite(t, store.ID, email, shared.RoleStaff, h.Now.Add(time.Hour))
	h.Suspend(t, store.ID)

	scoped(t, h.Tx, appshared.Scope{TenantID: store.ID}, func(ctx context.Context) error {
		inv, err := h.Invitations.PendingInvitation(ctx, store.ID, hash, h.Now)
		if err != nil || !inv.Tenant.Suspended {
			t.Errorf("PendingInvitation = %+v, %v; want the store marked suspended", inv, err)
		}
		return nil
	})
}

// invitationsUnpaid: an invitation to an unpaid store still reads, with its
// store marked, so identity can refuse it (ADR 0049 section 8).
func invitationsUnpaid(t *testing.T, h TenancyHarness) {
	store := h.NewStore(t, "Devendo")
	email := h.NewEmail(t)
	hash := h.Invite(t, store.ID, email, shared.RoleStaff, h.Now.Add(time.Hour))
	h.MarkUnpaid(t, store.ID)

	scoped(t, h.Tx, appshared.Scope{TenantID: store.ID}, func(ctx context.Context) error {
		inv, err := h.Invitations.PendingInvitation(ctx, store.ID, hash, h.Now)
		if err != nil || !inv.Tenant.Unpaid || inv.Tenant.Suspended {
			t.Errorf("PendingInvitation = %+v, %v; want the store marked unpaid", inv, err)
		}
		return nil
	})
}
