package portal

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var tenantID = shared.TenantID(shared.NewV7(1, [10]byte{1}))

// newID returns a distinct, valid id for each n.
func newID(n byte) shared.ID { return shared.NewV7(int64(n), [10]byte{n}) }

func photoID(n byte) shared.PhotoID         { return shared.PhotoID(newID(n)) }
func attributeID(n byte) shared.AttributeID { return shared.AttributeID(newID(n)) }

// fieldsOf returns the field names and messages of a ValidationError, or
// fails the test when err is not one.
func fieldsOf(t testing.TB, err error) map[string]string {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a *shared.ValidationError", err)
	}
	out := make(map[string]string, len(ve.Fields))
	for _, f := range ve.Fields {
		out[f.Field] = f.Message
	}
	return out
}

// wantField fails the test unless err is a ValidationError that has message
// on field.
func wantField(t testing.TB, err error, field, message string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %s: %q", field, message)
	}
	if got := fieldsOf(t, err)[field]; got != message {
		t.Errorf("%s = %q, want %q (all: %v)", field, got, message, fieldsOf(t, err))
	}
}
