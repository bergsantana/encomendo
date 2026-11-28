package productionports

import (
	"context"
	"errors"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var isolationCases = []repoCase{
	{"another store reads and writes none of a store's production", otherStoreSeesNothing},
	{"a scope with no staff user is refused on every method", storePageScopeRefused},
	{"outside a transaction every method is refused", outsideTransaction},
}

// principal returns the store's user as an owner, for Take.
func (s Store) principal(t *testing.T) shared.Principal {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(s.User, s.Tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func otherStoreSeesNothing(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	running := h.startedInDefault(t, s, order)
	l := h.next(t, h.stages(t, s), true, "Corte", "Costura")
	h.save(t, s, l, l.Stages()[0].ID)
	other := h.NewStore(t)

	h.in(t, other, func(ctx context.Context) error {
		if _, found, err := h.Repo.JobByOrderItem(ctx, other.Tenant, running.OrderItem); err != nil || found {
			t.Errorf("JobByOrderItem of another store = found %t, %v, want none", found, err)
		}
		if got, err := h.Repo.JobsOfOrder(ctx, other.Tenant, order); err != nil || len(got) != 0 {
			t.Errorf("JobsOfOrder of another store = %d, %v, want none", len(got), err)
		}
		if got, err := h.Repo.JobsOfItems(ctx, other.Tenant, []shared.OrderItemID{running.OrderItem}); err != nil || len(got) != 0 {
			t.Errorf("JobsOfItems of another store = %d, %v, want none", len(got), err)
		}
		if got, err := h.Repo.JobsInStages(ctx, other.Tenant); err != nil || len(got) != 0 {
			t.Errorf("JobsInStages of another store = %d, %v, want none", len(got), err)
		}
		got, err := h.Repo.Stages(ctx, other.Tenant)
		if err != nil || got.Version() != 0 || got.First().ID != production.DefaultStageID() {
			t.Errorf("Stages of another store = version %d, %v, want the default list", got.Version(), err)
		}
		return nil
	})

	// A scope of another store cannot name this store's tenant.
	for name, call := range map[string]func(ctx context.Context) error{
		"JobByOrderItem": func(ctx context.Context) error {
			_, _, err := h.Repo.JobByOrderItem(ctx, s.Tenant, running.OrderItem)
			return err
		},
		"JobsOfOrder": func(ctx context.Context) error { _, err := h.Repo.JobsOfOrder(ctx, s.Tenant, order); return err },
		"JobsOfItems": func(ctx context.Context) error {
			_, err := h.Repo.JobsOfItems(ctx, s.Tenant, []shared.OrderItemID{running.OrderItem})
			return err
		},
		"JobsInStages": func(ctx context.Context) error { _, err := h.Repo.JobsInStages(ctx, s.Tenant); return err },
		"Stages":       func(ctx context.Context) error { _, err := h.Repo.Stages(ctx, s.Tenant); return err },
		"SaveStages": func(ctx context.Context) error {
			return h.Repo.SaveStages(ctx, s.Tenant, h.next(t, production.DefaultStages(), false, "X"), shared.StageID{})
		},
		"InsertJob": func(ctx context.Context) error { return h.Repo.InsertJob(ctx, h.newJob(t, s, order)) },
		"UpdateJob": func(ctx context.Context) error { return h.Repo.UpdateJob(ctx, restore(t, running)) },
	} {
		if err := h.try(other.Scope(), call); err == nil {
			t.Errorf("%s: a scope of another store named this store's tenant and was served", name)
		}
	}
	if got, _ := h.job(t, s, running.OrderItem); got.Stage != l.Stages()[0].ID || got.Version != running.Version {
		t.Errorf("the store's job = %+v, want it untouched", got)
	}
}

func storePageScopeRefused(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	running := h.startedInDefault(t, s, order)
	pageScope := appshared.Scope{TenantID: s.Tenant}

	for name, call := range map[string]func(ctx context.Context) error{
		"JobByOrderItem": func(ctx context.Context) error {
			_, _, err := h.Repo.JobByOrderItem(ctx, s.Tenant, running.OrderItem)
			return err
		},
		"JobsOfOrder": func(ctx context.Context) error { _, err := h.Repo.JobsOfOrder(ctx, s.Tenant, order); return err },
		"JobsOfItems": func(ctx context.Context) error {
			_, err := h.Repo.JobsOfItems(ctx, s.Tenant, []shared.OrderItemID{running.OrderItem})
			return err
		},
		"JobsInStages": func(ctx context.Context) error { _, err := h.Repo.JobsInStages(ctx, s.Tenant); return err },
		"Stages":       func(ctx context.Context) error { _, err := h.Repo.Stages(ctx, s.Tenant); return err },
		"SaveStages": func(ctx context.Context) error {
			return h.Repo.SaveStages(ctx, s.Tenant, h.next(t, production.DefaultStages(), false, "X"), shared.StageID{})
		},
		"InsertJob": func(ctx context.Context) error { return h.Repo.InsertJob(ctx, h.newJob(t, s, order)) },
		"UpdateJob": func(ctx context.Context) error { return h.Repo.UpdateJob(ctx, restore(t, running)) },
	} {
		if err := h.try(pageScope, call); err == nil {
			t.Errorf("%s: a scope with a tenant and no staff user was served", name)
		}
	}
}

func outsideTransaction(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	j := h.newJob(t, s, order)
	ctx := context.Background()

	if _, err := h.Repo.Stages(ctx, s.Tenant); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Stages outside a transaction = %v, want ErrNoTransaction", err)
	}
	if _, _, err := h.Repo.JobByOrderItem(ctx, s.Tenant, j.OrderItem()); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("JobByOrderItem outside a transaction = %v, want ErrNoTransaction", err)
	}
	if err := h.Repo.InsertJob(ctx, j); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("InsertJob outside a transaction = %v, want ErrNoTransaction", err)
	}
}
