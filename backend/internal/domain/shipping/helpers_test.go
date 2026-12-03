package shipping

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	testTenant = shared.TenantID(shared.NewV7(1, [10]byte{1}))
	testUser   = shared.UserID(shared.NewV7(2, [10]byte{2}))
	testOrder  = shared.OrderID(shared.NewV7(3, [10]byte{3}))
	testNow    = time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
)

func ptr[T any](v T) *T { return &v }

func money(cents int64) shared.Money { return brl(cents) }

// sequentialIDs returns an id generator that never repeats.
func sequentialIDs() func() shared.ShippingRuleID {
	n := int64(100)
	return func() shared.ShippingRuleID {
		n++
		return shared.ShippingRuleID(shared.NewV7(n, [10]byte{byte(n)}))
	}
}

// fieldMessages returns the pt-BR message of every field error of err, by field.
func fieldMessages(t *testing.T, err error) map[string]string {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a *shared.ValidationError", err)
	}
	out := map[string]string{}
	for _, f := range ve.Fields {
		out[f.Field] = f.Message
	}
	return out
}

// assertField fails unless err is a ValidationError that has message on field.
func assertField(t *testing.T, err error, field, message string) {
	t.Helper()
	got := fieldMessages(t, err)
	if got[field] != message {
		t.Errorf("field %q = %q, want %q (all: %v)", field, got[field], message, got)
	}
}

func goodPackage(t *testing.T) *Package {
	t.Helper()
	p, err := ParsePackage(PackageInput{ptr(500), ptr(10), ptr(20), ptr(30)}, "package")
	if err != nil || p == nil {
		t.Fatalf("ParsePackage = %v, %v", p, err)
	}
	return p
}
