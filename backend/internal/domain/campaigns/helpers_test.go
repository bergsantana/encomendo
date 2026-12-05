package campaigns

import (
	"errors"
	"slices"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	testNow    = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	testTenant = shared.TenantID{1}
	testUser   = shared.UserID{9}
	testSealed = ads.Sealed{Ciphertext: []byte("sealed"), KeyID: "k1"}
)

const (
	testPhone = "5519999998888"
	testWABA  = "105000001"
	testNumID = "106000001"
)

// fieldsOf returns the fields of a ValidationError in err.
func fieldsOf(err error) []string {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	out := make([]string, 0, len(ve.Fields))
	for _, f := range ve.Fields {
		out = append(out, f.Field)
	}
	return out
}

func hasField(err error, field string) bool { return slices.Contains(fieldsOf(err), field) }

func boolPtr(b bool) *bool { return &b }
