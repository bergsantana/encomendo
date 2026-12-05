// Package onlineports is the contract of the "is the store's Asaas account
// approved" port (ADR 0046), which the order context (apporder.OnlineAccount)
// and the tenancy context (apptenancy.OnlineAccount) both declare with the
// same shape: one suite, run against each fake and the Postgres adapter.
package onlineports

import (
	"context"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Online is the port's shape.
type Online interface {
	TakesOnline(ctx context.Context) (bool, error)
}

// Harness is the port with what the suite needs around it.
type Harness struct {
	Online Online
	Tx     appshared.TxManager
	// NewStore returns a store whose account is approved or not, with a
	// staff user.
	NewStore func(t *testing.T, approved bool) (shared.TenantID, shared.UserID)
}

func (h Harness) ask(t *testing.T, s appshared.Scope) bool {
	t.Helper()
	var ok bool
	err := h.Tx.WithinTx(appshared.WithScope(context.Background(), s), func(ctx context.Context) error {
		var err error
		ok, err = h.Online.TakesOnline(ctx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

// Run runs the contract; fresh makes a new harness for each case.
func Run(t *testing.T, fresh func(t *testing.T) Harness) {
	t.Helper()
	t.Run("each scope reads its own store's approval", func(t *testing.T) {
		h := fresh(t)
		yes, user := h.NewStore(t, true)
		no, _ := h.NewStore(t, false)
		if !h.ask(t, appshared.Scope{TenantID: yes, UserID: user}) {
			t.Error("staff of an approved store: false")
		}
		if !h.ask(t, appshared.Scope{TenantID: yes, Store: true}) || !h.ask(t, appshared.Scope{TenantID: yes, System: true}) {
			t.Error("the store page or the system of an approved store: false")
		}
		if h.ask(t, appshared.Scope{TenantID: no, Store: true}) {
			t.Error("a store not approved: true")
		}
		if h.ask(t, appshared.Scope{}) {
			t.Error("a scope with no store: true")
		}
	})
	t.Run("it needs a transaction", func(t *testing.T) {
		h := fresh(t)
		yes, _ := h.NewStore(t, true)
		ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: yes, Store: true})
		if _, err := h.Online.TakesOnline(ctx); err == nil {
			t.Error("no transaction: no error")
		}
	})
}
