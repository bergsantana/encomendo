package tenancy_test

import (
	"errors"
	"testing"

	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/app/tenancy/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// checkoutHarness is a harness whose service reads the store's Asaas
// account through online (ADR 0046).
func checkoutHarness(t *testing.T) (*harness, *fake.Online) {
	t.Helper()
	h := newHarness(t)
	online := fake.NewOnline()
	h.svc = apptenancy.NewService(apptenancy.Deps{
		Tenants: h.store, Members: h.store, Notices: h.store, Invitations: h.store,
		Users: h.users, Workflows: h.workflows, Mailer: h.mailer,
		Tx: h.tx, Clock: h.clock, IDs: h.ids, Secrets: h.secrets, Events: h.events,
		Slugs: tenancy.NewSlugPolicy("painel"), Online: online,
	})
	return h, online
}

func editable() tenancy.Editable {
	return tenancy.Editable{DepositPercent: 50, AssemblyDays: 3, SafetyMarginDays: 2, TimeZone: tenancy.ZoneSaoPaulo}
}

func TestUpdateSettings_PaysAtCheckoutNeedsAnApprovedAccount(t *testing.T) {
	t.Parallel()
	h, online := checkoutHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	read, err := h.svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if read.CheckoutAvailable == nil || *read.CheckoutAvailable || read.Editable.PaysAtCheckout != nil || read.CheckoutSuggested {
		t.Fatalf("a new store: available %v, stored %v, suggested %v; want not available, never chosen", read.CheckoutAvailable, read.Editable.PaysAtCheckout, read.CheckoutSuggested)
	}
	_, err = h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), PaysAtCheckout: ptrBool(true), Version: 1})
	if !errors.Is(err, charge.ErrAccountNotApproved) {
		t.Fatalf("turned on without an approved account: %v, want ErrAccountNotApproved", err)
	}
	online.Set(store, true)
	saved, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), PaysAtCheckout: ptrBool(true), Version: 1})
	if err != nil || saved.Editable.PaysAtCheckout == nil || !*saved.Editable.PaysAtCheckout || !*saved.CheckoutAvailable {
		t.Fatalf("turned on: %+v, %v", saved, err)
	}
	// An account that stops being approved pauses the option: the stored
	// choice stays, and saving the rest with it still on is fine.
	online.Set(store, false)
	kept, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), PaysAtCheckout: ptrBool(true), Version: 2})
	if err != nil || !*kept.Editable.PaysAtCheckout || *kept.CheckoutAvailable {
		t.Errorf("paused: %+v, %v; want kept on, not available", kept, err)
	}
	off, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), PaysAtCheckout: ptrBool(false), Version: 3})
	if err != nil || *off.Editable.PaysAtCheckout {
		t.Errorf("turned off: %+v, %v", off, err)
	}
}

func TestUpdateSettings_TurningTheSinalOffTurnsCheckoutOn(t *testing.T) {
	t.Parallel()
	h, online := checkoutHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	// Answer 4: not available, the stored value stays null, so the
	// suggestion appears once the account is approved.
	off, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), AsksDeposit: ptrBool(false), Version: 1})
	if err != nil || off.Editable.PaysAtCheckout != nil || off.CheckoutSuggested {
		t.Fatalf("sinal off, no account: %+v, %v", off.Editable, err)
	}
	online.Set(store, true)
	read, err := h.svc.Settings(ctx)
	if err != nil || !read.CheckoutSuggested {
		t.Fatalf("approved, no sinal, never chosen: suggested %v, %v; want the suggestion", read.CheckoutSuggested, err)
	}
	// "Agora não" stores off, which ends the suggestion.
	no, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), PaysAtCheckout: ptrBool(false), Version: 2})
	if err != nil || no.CheckoutSuggested || *no.Editable.PaysAtCheckout {
		t.Fatalf(`"Agora não": %+v, %v`, no, err)
	}
	if _, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), AsksDeposit: ptrBool(true), Version: 3}); err != nil {
		t.Fatal(err)
	}
	// The sinal turned off again, the option left out and available: on.
	again, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), AsksDeposit: ptrBool(false), Version: 4})
	if err != nil || again.Editable.PaysAtCheckout == nil || !*again.Editable.PaysAtCheckout {
		t.Errorf("sinal turned off while available: %+v, %v; want stored on", again.Editable, err)
	}
	// Sent with the sinal off, the owner's choice wins.
	if _, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), AsksDeposit: ptrBool(true), Version: 5}); err != nil {
		t.Fatal(err)
	}
	chosen, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{
		Settings: editable(), AsksDeposit: ptrBool(false), PaysAtCheckout: ptrBool(false), Version: 6,
	})
	if err != nil || *chosen.Editable.PaysAtCheckout {
		t.Errorf("sinal off with the option sent off: %+v, %v", chosen.Editable, err)
	}
}

func TestSettings_NoOnlinePaymentsOnTheServer(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	read, err := h.svc.Settings(ctx)
	if err != nil || read.CheckoutAvailable != nil || read.CheckoutSuggested {
		t.Fatalf("ASAAS_ENABLED off: %+v, %v; want no availability", read, err)
	}
	if _, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), PaysAtCheckout: ptrBool(true), Version: 1}); !errors.Is(err, charge.ErrAccountNotApproved) {
		t.Errorf("turned on with online payments off: %v, want ErrAccountNotApproved", err)
	}
}

func TestSettings_AnOutageOfTheAccountReadFails(t *testing.T) {
	t.Parallel()
	h, online := checkoutHarness(t)
	store, owner := h.newStore(t, "altarpm")
	online.Fail(errBoom)
	if _, err := h.svc.Settings(as(t, owner, store, shared.RoleOwner)); !errors.Is(err, errBoom) {
		t.Errorf("Settings = %v, want the read's error", err)
	}
}

func TestStoreDefaults_CarryTheCheckoutChoice(t *testing.T) {
	t.Parallel()
	h, online := checkoutHarness(t)
	store, owner := h.newStore(t, "altarpm")
	online.Set(store, true)
	ctx := as(t, owner, store, shared.RoleOwner)
	if _, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: editable(), PaysAtCheckout: ptrBool(true), Version: 1}); err != nil {
		t.Fatal(err)
	}
	d, err := h.svc.StoreDefaults(ctx)
	if err != nil || d.PaysAtCheckout == nil || !*d.PaysAtCheckout {
		t.Errorf("StoreDefaults = %+v, %v; want the stored choice", d.PaysAtCheckout, err)
	}
}
