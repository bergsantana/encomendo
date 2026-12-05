package tenancy

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	t0       = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	tenantID = shared.TenantID(shared.NewV7(t0.UnixMilli(), [10]byte{1}))
	ownerID  = shared.UserID(shared.NewV7(t0.UnixMilli(), [10]byte{2}))
	staffID  = shared.UserID(shared.NewV7(t0.UnixMilli(), [10]byte{3}))
)

func mustSlug(t *testing.T, s string) Slug {
	t.Helper()
	slug, err := NewSlugPolicy().Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return slug
}

func mustStoreName(t *testing.T, s string) StoreName {
	t.Helper()
	n, err := ParseStoreName(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestParseStoreName(t *testing.T) {
	t.Parallel()

	if n, err := ParseStoreName("  Alta RPM "); err != nil || n.String() != "Alta RPM" {
		t.Errorf("ParseStoreName = %q, %v", n, err)
	}
	if _, err := ParseStoreName(strings.Repeat("é", 80)); err != nil {
		t.Errorf("80 characters refused: %v", err)
	}
	for _, bad := range []string{"", "  ", strings.Repeat("a", 81), "Loja\tNova"} {
		_, err := ParseStoreName(bad)
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Field != "name" {
			t.Errorf("ParseStoreName(%q) = %v, want a ValidationError on name", bad, err)
		}
	}
}

func TestNewTenant(t *testing.T) {
	t.Parallel()

	tn, err := NewTenant(tenantID, mustStoreName(t, "Alta RPM"), mustSlug(t, "altarpm"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if tn.ID() != tenantID || tn.Name().String() != "Alta RPM" || tn.Slug().String() != "altarpm" {
		t.Errorf("tenant = %v %q %q", tn.ID(), tn.Name(), tn.Slug())
	}
	if tn.Status() != StatusActive || tn.Version() != 1 || !tn.CreatedAt().Equal(t0) || tn.FeeBasisPoints() != DefaultFeeBasisPoints {
		t.Errorf("new tenant: status %q, version %d, created %v, fee rate %d", tn.Status(), tn.Version(), tn.CreatedAt(), tn.FeeBasisPoints())
	}
	for name, build := range map[string]func() (*Tenant, error){
		"zero id": func() (*Tenant, error) {
			return NewTenant(shared.TenantID{}, mustStoreName(t, "A"), mustSlug(t, "abc"), t0)
		},
		"zero name": func() (*Tenant, error) { return NewTenant(tenantID, StoreName{}, mustSlug(t, "abc"), t0) },
		"zero slug": func() (*Tenant, error) { return NewTenant(tenantID, mustStoreName(t, "A"), Slug{}, t0) },
	} {
		if _, err := build(); !errors.Is(err, ErrInvalidTenant) {
			t.Errorf("%s: err = %v, want ErrInvalidTenant", name, err)
		}
	}
}

func TestRestoreTenant(t *testing.T) {
	t.Parallel()

	tn, err := RestoreTenant(TenantRecord{ID: tenantID, Slug: "altarpm", Name: "Alta RPM", Status: "suspended", FeeBasisPoints: 250, Version: 3, CreatedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	if tn.Status() != StatusSuspended || tn.Version() != 3 || tn.FeeBasisPoints() != 250 {
		t.Errorf("restored status %q, version %d, fee rate %d", tn.Status(), tn.Version(), tn.FeeBasisPoints())
	}
	if !tn.Suspended() || tn.Unpaid() {
		t.Errorf("suspended store: Suspended %v, Unpaid %v", tn.Suspended(), tn.Unpaid())
	}
	unpaid, err := RestoreTenant(TenantRecord{ID: tenantID, Slug: "altarpm", Name: "Alta RPM", Status: "unpaid", FeeBasisPoints: 70, Version: 4, CreatedAt: t0})
	if err != nil {
		t.Fatalf("an unpaid store (ADR 0049) is refused: %v", err)
	}
	if unpaid.Status() != StatusUnpaid || !unpaid.Unpaid() || unpaid.Suspended() {
		t.Errorf("unpaid store: status %q, Unpaid %v, Suspended %v", unpaid.Status(), unpaid.Unpaid(), unpaid.Suspended())
	}
	for name, rec := range map[string]TenantRecord{
		"bad slug":      {ID: tenantID, Slug: "A B", Name: "x", Status: "active", FeeBasisPoints: 100, Version: 1},
		"bad name":      {ID: tenantID, Slug: "abc", Name: "", Status: "active", FeeBasisPoints: 100, Version: 1},
		"bad status":    {ID: tenantID, Slug: "abc", Name: "x", Status: "closed", FeeBasisPoints: 100, Version: 1},
		"zero version":  {ID: tenantID, Slug: "abc", Name: "x", Status: "active", FeeBasisPoints: 100},
		"zero id":       {Slug: "abc", Name: "x", Status: "active", FeeBasisPoints: 100, Version: 1},
		"zero fee rate": {ID: tenantID, Slug: "abc", Name: "x", Status: "active", Version: 1},
	} {
		if _, err := RestoreTenant(rec); !errors.Is(err, ErrInvalidTenant) {
			t.Errorf("%s: err = %v, want ErrInvalidTenant", name, err)
		}
	}
}

func TestStatus_Valid(t *testing.T) {
	t.Parallel()

	for _, s := range []Status{StatusActive, StatusSuspended, StatusUnpaid} {
		if !s.Valid() {
			t.Errorf("%q is not valid", s)
		}
	}
	for _, s := range []Status{"", "closed", "Unpaid"} {
		if s.Valid() {
			t.Errorf("%q is valid", s)
		}
	}
}

func TestErrTenantUnpaid_IsForbiddenAndNotSuspended(t *testing.T) {
	t.Parallel()

	if !errors.Is(ErrTenantUnpaid, shared.ErrForbidden) {
		t.Error("ErrTenantUnpaid does not match shared.ErrForbidden")
	}
	if errors.Is(ErrTenantUnpaid, ErrTenantSuspended) || errors.Is(ErrTenantSuspended, ErrTenantUnpaid) {
		t.Error("ErrTenantUnpaid and ErrTenantSuspended must stay apart: 403 tenant_unpaid is not tenant_suspended")
	}
}

// Admit: an active store admits every role; a suspended one none (ADR
// 0022); an unpaid one answers its Dono ErrUnpaidOwner, which the routes
// that work while unpaid let through, and every other role ErrTenantUnpaid
// (ADR 0049 section 8). Both unpaid answers are 403 tenant_unpaid.
func TestTenant_Admit(t *testing.T) {
	t.Parallel()

	roles := []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer}
	for _, status := range []Status{StatusActive, StatusSuspended, StatusUnpaid} {
		tn, err := RestoreTenant(TenantRecord{ID: tenantID, Slug: "altarpm", Name: "Alta RPM", Status: status, FeeBasisPoints: 100, Version: 1, CreatedAt: t0})
		if err != nil {
			t.Fatal(err)
		}
		if tn.Active() != (status == StatusActive) {
			t.Errorf("%s: Active = %v", status, tn.Active())
		}
		for _, role := range roles {
			err := tn.Admit(role)
			var want error
			switch {
			case status == StatusSuspended:
				want = ErrTenantSuspended
			case status == StatusUnpaid && role == shared.RoleOwner:
				want = ErrUnpaidOwner
			case status == StatusUnpaid:
				want = ErrTenantUnpaid
			}
			if !errors.Is(err, want) || (want == nil) != (err == nil) {
				t.Errorf("%s store, %s: Admit = %v, want %v", status, role, err, want)
			}
			if status == StatusUnpaid && role != shared.RoleOwner && errors.Is(err, ErrUnpaidOwner) {
				t.Errorf("an unpaid store lets the %s through as its Dono", role)
			}
		}
	}
}

func TestErrUnpaidOwner_IsTenantUnpaid(t *testing.T) {
	t.Parallel()

	if !errors.Is(ErrUnpaidOwner, ErrTenantUnpaid) || !errors.Is(ErrUnpaidOwner, shared.ErrForbidden) {
		t.Error("ErrUnpaidOwner must match ErrTenantUnpaid, so a route that tells none apart refuses the Dono")
	}
	if errors.Is(ErrTenantUnpaid, ErrUnpaidOwner) || errors.Is(ErrUnpaidOwner, ErrTenantSuspended) {
		t.Error("ErrTenantUnpaid must not pass as the Dono's answer, nor ErrUnpaidOwner as a suspension")
	}
}
