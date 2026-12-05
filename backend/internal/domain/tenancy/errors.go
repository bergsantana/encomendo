package tenancy

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors a person can cause. Each matches the sentinel that gives its HTTP
// status; respond/problem.go gives the conflicts their own contract codes.
var (
	// ErrSlugTaken means another store uses the address: 409 slug_taken.
	ErrSlugTaken = fmt.Errorf("tenancy: slug already taken: %w", shared.ErrConflict)
	// ErrAlreadyMember means the person already belongs to the store: 409
	// already_member.
	ErrAlreadyMember = fmt.Errorf("tenancy: already a member of the store: %w", shared.ErrConflict)
	// ErrOwnerFixed means a change would remove the owner or change their
	// role: 403 forbidden (ADR 0011).
	ErrOwnerFixed = fmt.Errorf("tenancy: the owner cannot be removed or change role: %w", shared.ErrForbidden)
	// ErrInvitationNotPending means an invitation or its link is unknown,
	// expired, revoked or used. The cases are never told apart: 404
	// not_found (ADR 0011).
	ErrInvitationNotPending = fmt.Errorf("tenancy: invitation unknown, expired, revoked or used: %w", shared.ErrNotFound)
	// ErrTenantSuspended means the store is suspended: nothing in it may be
	// used or joined until the platform lifts the suspension. 403
	// tenant_suspended (ADR 0022).
	ErrTenantSuspended = fmt.Errorf("tenancy: store suspended: %w", shared.ErrForbidden)
	// ErrTenantUnpaid means the store is suspended for not paying Encomendo
	// (ADR 0049): only its Dono may use the billing routes, the plan and
	// Minha conta; everything else, invitations included, is refused. 403
	// tenant_unpaid.
	ErrTenantUnpaid = fmt.Errorf("tenancy: store unpaid: %w", shared.ErrForbidden)
	// ErrUnpaidOwner is ErrTenantUnpaid for the store's Dono, who may still
	// pay (ADR 0049 section 8): it matches ErrTenantUnpaid, so it is 403
	// tenant_unpaid wherever it is not let through, and the router lets it
	// through only on the routes that work while unpaid.
	ErrUnpaidOwner = fmt.Errorf("tenancy: the owner of an unpaid store: %w", ErrTenantUnpaid)
	// ErrOwnsUnpaidStore means the person creating a store is the Dono of
	// a store suspended for not paying Encomendo: a new store would start a
	// new free trial (ADR 0049 C28). 409 owns_unpaid_store. It does not
	// match ErrTenantUnpaid: the store selected, if any, may be paid.
	ErrOwnsUnpaidStore = fmt.Errorf("tenancy: the owner of an unpaid store creates another: %w", shared.ErrConflict)
)

// Errors the apps map by sentinel, or that signal a bug.
var (
	// ErrWorkflowNotFound means no published status workflow has the id and
	// version the owner chose: 404 workflow_not_found.
	ErrWorkflowNotFound = fmt.Errorf("tenancy: status workflow not found: %w", shared.ErrNotFound)
	// ErrInvalidTimeZone means a time zone outside Zones. Input is checked
	// by Editable.Validate, so reaching this is a bug and no sentinel
	// matches.
	ErrInvalidTimeZone = errors.New("tenancy: invalid time zone")
)

// Errors for records built from missing or malformed parts. Input reaches
// the constructors already parsed and rows reach the Restore functions from
// the database, so these are bugs: they match no sentinel and the API
// answers 500.
var (
	ErrInvalidTenant     = errors.New("tenancy: invalid tenant")
	ErrInvalidMembership = errors.New("tenancy: invalid membership")
	ErrInvalidInvitation = errors.New("tenancy: invalid invitation")
	ErrInvalidSettings   = errors.New("tenancy: invalid settings")
)
