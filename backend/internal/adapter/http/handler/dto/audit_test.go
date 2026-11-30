package dto_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func actorJSON(t *testing.T, a appaudit.ActorView) map[string]any {
	t.Helper()
	b, err := json.Marshal(dto.NewAuditEntry(appaudit.EntryView{ID: "e", At: time.Unix(0, 0), Actor: a}).Actor)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAuditActor_MemberCarriesItsNameAndItsIDWhenKnown(t *testing.T) {
	t.Parallel()

	id := shared.UserID(shared.NewV7(1, [10]byte{1}))
	got := actorJSON(t, appaudit.ActorView{Kind: audit.ActorMember, UserID: &id, Name: "Ana Souza"})
	if len(got) != 3 || got["kind"] != "member" || got["name"] != "Ana Souza" || got["userId"] != id.String() {
		t.Errorf("member = %v", got)
	}
}

// A member whose account is gone has a name and no id: AuditMemberActor
// requires the name and leaves the id optional.
func TestAuditActor_UserlessMemberKeepsTheName(t *testing.T) {
	t.Parallel()

	got := actorJSON(t, appaudit.ActorView{Kind: audit.ActorMember, Name: appaudit.FormerMemberName})
	if len(got) != 2 || got["kind"] != "member" || got["name"] != "Ex-membro" {
		t.Errorf("former member = %v, want kind and name only", got)
	}
}

func TestAuditActor_OtherKindsCarryTheirKindAlone(t *testing.T) {
	t.Parallel()

	id := shared.UserID(shared.NewV7(1, [10]byte{2}))
	for _, k := range []audit.ActorKind{audit.ActorClient, audit.ActorStore, audit.ActorSystem, audit.ActorAnonymous} {
		// Even a view that wrongly held an id and a name must not leak them.
		got := actorJSON(t, appaudit.ActorView{Kind: k, UserID: &id, Name: "Ana"})
		if len(got) != 1 || got["kind"] != string(k) {
			t.Errorf("%s actor = %v, want its kind alone", k, got)
		}
	}
}
