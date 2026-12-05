package tenancy

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const maxStoreNameLength = 80

// StoreName is the store's name as clients see it: trimmed, 1 to 80
// visible characters. The zero StoreName is "no name".
type StoreName struct {
	s string
}

// ParseStoreName trims s and checks it. It returns a ValidationError on the
// field "name".
func ParseStoreName(s string) (StoreName, error) {
	s = strings.TrimSpace(s)
	if !visible(s, maxStoreNameLength) {
		return StoreName{}, shared.NewValidationError(shared.FieldError{
			Field:   "name",
			Message: "Informe um nome de 1 a 80 caracteres.",
		})
	}
	return StoreName{s: s}, nil
}

// visible reports whether s has 1 to max characters, none of them control or
// invisible.
func visible(s string, max int) bool {
	if s == "" || utf8.RuneCountInString(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// String returns the name.
func (n StoreName) String() string { return n.s }

// IsZero reports whether n is the zero StoreName.
func (n StoreName) IsZero() bool { return n.s == "" }

// Status says whether a store works. Only the platform suspends a store,
// and only the billing trigger marks it unpaid; the store itself cannot
// change it (0007_rls_policies grants no UPDATE on status).
type Status string

// The store statuses.
const (
	StatusActive    Status = "active"
	StatusSuspended Status = "suspended"
	// StatusUnpaid is a store suspended for not paying Encomendo ("Pagamento
	// pendente", ADR 0049 C4): its subscription is suspended or cancelled.
	// Only the billing_sync_tenant trigger writes it, never over the
	// platform's suspended, which wins. The Dono still reaches
	// Configurações › Plano; everyone else is refused with ErrTenantUnpaid.
	StatusUnpaid Status = "unpaid"
)

// Valid reports whether s is one of the store statuses.
func (s Status) Valid() bool {
	return s == StatusActive || s == StatusSuspended || s == StatusUnpaid
}

// DefaultFeeBasisPoints is the Taxa do Encomendo of a new store, 1%, as
// tenants.fee_basis_points defaults to (ADR 0048 choice E).
const DefaultFeeBasisPoints = 100

// Tenant is one store.
type Tenant struct {
	id             shared.TenantID
	name           StoreName
	slug           Slug
	status         Status
	feeBasisPoints int
	version        int
	createdAt      time.Time
}

// NewTenant returns an active store at version 1, with the default Taxa do
// Encomendo. It returns ErrInvalidTenant for a zero id, name or slug.
func NewTenant(id shared.TenantID, name StoreName, slug Slug, now time.Time) (*Tenant, error) {
	if id.IsZero() || name.IsZero() || slug.IsZero() {
		return nil, fmt.Errorf("new tenant %v: %w", id, ErrInvalidTenant)
	}
	return &Tenant{
		id: id, name: name, slug: slug, status: StatusActive, feeBasisPoints: DefaultFeeBasisPoints, version: 1, createdAt: now,
	}, nil
}

// TenantRecord is a store as a repository stores it.
type TenantRecord struct {
	ID     shared.TenantID
	Slug   string
	Name   string
	Status Status
	// FeeBasisPoints is the store's Taxa do Encomendo; only the platform
	// sets it, so a repository reads it and never writes it.
	FeeBasisPoints int
	Version        int
	CreatedAt      time.Time
}

// RestoreTenant rebuilds a stored store. It returns ErrInvalidTenant when the
// record breaks a rule a stored store always keeps, a fee rate below one
// basis point included. The rate's upper bound is the charge context's to
// check, where it prices a payment (charge.FeeRate).
func RestoreTenant(r TenantRecord) (*Tenant, error) {
	slug, slugErr := RestoreSlug(r.Slug)
	name, nameErr := ParseStoreName(r.Name)
	if slugErr != nil || nameErr != nil || !r.Status.Valid() || r.Version < 1 ||
		r.FeeBasisPoints < 1 {
		return nil, fmt.Errorf("restore tenant %v: %w", r.ID, ErrInvalidTenant)
	}
	t, err := NewTenant(r.ID, name, slug, r.CreatedAt)
	if err != nil {
		return nil, err
	}
	t.status, t.version, t.feeBasisPoints = r.Status, r.Version, r.FeeBasisPoints
	return t, nil
}

// ID returns the store's id.
func (t *Tenant) ID() shared.TenantID { return t.id }

// Name returns the store's name.
func (t *Tenant) Name() StoreName { return t.name }

// Slug returns the store's address label.
func (t *Tenant) Slug() Slug { return t.slug }

// Status returns whether the store works.
func (t *Tenant) Status() Status { return t.status }

// Suspended reports whether the platform suspended the store (ADR 0022). An
// unpaid store is not suspended in this sense: see Unpaid.
func (t *Tenant) Suspended() bool { return t.status == StatusSuspended }

// Unpaid reports whether the store is suspended for not paying Encomendo
// (ADR 0049): it stays selectable, and only its Dono reaches the billing
// routes.
func (t *Tenant) Unpaid() bool { return t.status == StatusUnpaid }

// Active reports whether the store works fully: neither suspended by the
// platform nor unpaid. Only an active store takes orders and payments, and
// only its OAuth callbacks connect anything (ADR 0049 C4).
func (t *Tenant) Active() bool { return t.status == StatusActive }

// Admit says whether a member with role may work in the store now: nil
// while it is active; ErrTenantSuspended while the platform suspended it
// (ADR 0022); and, while it is unpaid, ErrUnpaidOwner for its Dono, who
// may still pay, and ErrTenantUnpaid for everyone else (ADR 0049 section
// 8). ErrUnpaidOwner matches ErrTenantUnpaid, so a caller that tells no
// route apart refuses the Dono too.
func (t *Tenant) Admit(role shared.Role) error {
	switch {
	case t.Active():
		return nil
	case t.Unpaid() && role == shared.RoleOwner:
		return ErrUnpaidOwner
	case t.Unpaid():
		return ErrTenantUnpaid
	}
	return ErrTenantSuspended
}

// FeeBasisPoints returns the store's Taxa do Encomendo in basis points (100
// is 1%), which only the platform sets until plans arrive (ADR 0048
// answer 6, choice E).
func (t *Tenant) FeeBasisPoints() int { return t.feeBasisPoints }

// Version returns the version the store was read or created at.
func (t *Tenant) Version() int { return t.version }

// CreatedAt returns when the store was created.
func (t *Tenant) CreatedAt() time.Time { return t.createdAt }
