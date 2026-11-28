package production

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// seqIDs issues ids 0xA0..01, 0xA0..02 and so on, so a test can tell a new id
// from a kept one.
type seqIDs struct{ n byte }

func (s *seqIDs) NewID() shared.ID {
	s.n++
	return shared.ID{0xa0, 15: s.n}
}

func id(b byte) shared.ID { return shared.ID{0x10, 15: b} }

func stageID(b byte) shared.StageID { return shared.StageID(id(b)) }

func userID(b byte) shared.UserID { return shared.UserID(id(b)) }

func tenantID() shared.TenantID { return shared.TenantID(id(1)) }

func principal(t testing.TB, user byte, role shared.Role) shared.Principal {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(userID(user), tenantID(), role)
	if err != nil {
		t.Fatalf("NewBackofficePrincipal: %v", err)
	}
	return p
}

// listOf returns a stored list of the named stages, with ids 1..n.
func listOf(t testing.TB, names ...string) StageList {
	t.Helper()
	stages := make([]Stage, len(names))
	for i, n := range names {
		stages[i] = Stage{ID: stageID(byte(i + 1)), Name: n}
	}
	l, err := RestoreStageList(StageListRecord{Stages: stages, Version: 1})
	if err != nil {
		t.Fatalf("RestoreStageList: %v", err)
	}
	return l
}

func newJob(t testing.TB) *Job {
	t.Helper()
	j, err := NewJob(JobSpec{
		Tenant:    tenantID(),
		ID:        shared.ProductionJobID(id(2)),
		Order:     shared.OrderID(id(3)),
		OrderItem: shared.OrderItemID(id(4)),
	})
	if err != nil {
		t.Fatalf("NewJob: %v", err)
	}
	return j
}

func fieldsOf(t testing.TB, err error) map[string]string {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error %v is not a ValidationError", err)
	}
	out := map[string]string{}
	for _, f := range ve.Fields {
		out[f.Field] = f.Message
	}
	return out
}
