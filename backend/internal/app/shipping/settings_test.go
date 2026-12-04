package shipping_test

import (
	"context"
	"errors"
	"testing"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

func TestSettings_OnlyTheOwnerReadsAndWrites(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, p := range map[string]shared.Principal{"admin": w.admin, "staff": w.staff, "viewer": w.viewer} {
		t.Run(name, func(t *testing.T) {
			ctx := w.as(p)
			_, err := w.svc.Settings(ctx)
			isErr(t, err, shared.ErrForbidden)
			_, err = w.svc.SaveSettings(ctx, appshipping.SaveSettingsInput{Origin: originInput(), DeclareValue: true, Version: 1})
			isErr(t, err, shared.ErrForbidden)
			_, err = w.svc.SaveRules(ctx, appshipping.SaveRulesInput{Version: 1})
			isErr(t, err, shared.ErrForbidden)
		})
	}
	if _, err := w.svc.Settings(context.Background()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("Settings without a caller = %v, want ErrUnauthenticated", err)
	}
}

func TestSettings_NewStoreHasNothingSetAndDeclaresValue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.Settings(w.as(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	if v.Origin != nil || !v.DeclareValue || len(v.Rules) != 0 || v.Version != 1 {
		t.Errorf("view = %+v, want no origin, declare on, no rules, version 1", v)
	}
	if v.Connection.State != appshipping.StateNone || !v.Connection.Enabled {
		t.Errorf("connection = %+v, want none and enabled", v.Connection)
	}
}

func TestSaveSettings_RoundTripVersionAndClear(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := w.as(w.owner)
	v, err := w.svc.SaveSettings(ctx, appshipping.SaveSettingsInput{Origin: originInput(), DeclareValue: false, Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if v.Origin == nil || v.Origin.PostalCode != "04538132" || v.DeclareValue || v.Version != 2 {
		t.Errorf("saved view = %+v", v)
	}
	got, err := w.svc.Settings(ctx)
	if err != nil || got.Origin == nil || got.Origin.Document != "52998224725" || got.Version != 2 {
		t.Errorf("Settings = %+v, %v", got, err)
	}
	_, err = w.svc.SaveSettings(ctx, appshipping.SaveSettingsInput{Origin: originInput(), DeclareValue: true, Version: 1})
	isErr(t, err, shared.ErrVersionConflict)
	v, err = w.svc.SaveSettings(ctx, appshipping.SaveSettingsInput{DeclareValue: true, Version: 2})
	if err != nil || v.Origin != nil || !v.DeclareValue || v.Version != 3 {
		t.Errorf("clearing the origin = %+v, %v", v, err)
	}
}

func TestSaveSettings_BadOriginIsAFieldError(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := originInput()
	in.PostalCode = "123"
	_, err := w.svc.SaveSettings(w.as(w.owner), appshipping.SaveSettingsInput{Origin: in, DeclareValue: true, Version: 1})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) == 0 || ve.Fields[0].Field != "origin.postalCode" {
		t.Fatalf("error = %v, want a field error on origin.postalCode", err)
	}
	if v, _ := w.svc.Settings(w.as(w.owner)); v.Version != 1 {
		t.Errorf("a refused save changed the version to %d", v.Version)
	}
}

func TestSaveRules_KeepsIDsAndRefusesTooMany(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := w.as(w.owner)
	v, err := w.svc.SaveRules(ctx, appshipping.SaveRulesInput{Version: 1, Rules: []shipping.RuleInput{
		{Label: "Local", Region: shipping.RegionStates, States: []string{"SP"}, PriceCents: 1500, Days: 2},
		{Label: "Brasil", Region: shipping.RegionAll, PriceCents: 4000, Days: 7, FreeAbove: ptr(int64(30000))},
	}})
	if err != nil || len(v.Rules) != 2 {
		t.Fatalf("SaveRules = %+v, %v", v, err)
	}
	first := v.Rules[0].ID()
	again := []shipping.RuleInput{v.Rules[0].Input(), v.Rules[1].Input()}
	again[0].PriceCents = 1800
	v, err = w.svc.SaveRules(ctx, appshipping.SaveRulesInput{Version: v.Version, Rules: again})
	if err != nil || v.Rules[0].ID() != first || v.Rules[0].Price().Cents() != 1800 {
		t.Errorf("a rule that kept its id: %+v, %v", v.Rules, err)
	}
	many := make([]shipping.RuleInput, 31)
	for i := range many {
		many[i] = shipping.RuleInput{Label: "R", Region: shipping.RegionAll, Days: 1}
	}
	_, err = w.svc.SaveRules(ctx, appshipping.SaveRulesInput{Version: v.Version, Rules: many})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Errorf("31 rules = %v, want a ValidationError", err)
	}
	_, err = w.svc.SaveRules(ctx, appshipping.SaveRulesInput{Version: 1, Rules: nil})
	isErr(t, err, shared.ErrVersionConflict)
}

func TestSaveSettings_DropsCachedQuotes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep}
	for range 2 {
		if _, err := w.svc.Quote(w.as(w.staff), req); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.provider.Calls("Calculate"); got != 1 {
		t.Fatalf("Calculate calls = %d, want 1 (the second quote is cached)", got)
	}
	v, _ := w.svc.Settings(w.as(w.owner))
	if _, err := w.svc.SaveSettings(w.as(w.owner), appshipping.SaveSettingsInput{Origin: originInput(), DeclareValue: false, Version: v.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Quote(w.as(w.staff), req); err != nil {
		t.Fatal(err)
	}
	if got := w.provider.Calls("Calculate"); got != 2 {
		t.Errorf("Calculate calls = %d, want 2 after the settings changed", got)
	}
}

func TestNewService_NamesTheMissingDependency(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.deps
	d.Vault = nil
	if _, err := appshipping.NewService(d); err == nil {
		t.Error("NewService without a Vault succeeded")
	}
	d = w.deps
	d.Provider, d.Cache = nil, nil
	if _, err := appshipping.NewService(d); err != nil {
		t.Errorf("NewService without Provider and Cache = %v, want both optional", err)
	}
}

// The ads context's default region reads the sender's city and UF alone, for
// every role that reads settings, the Admin who makes ads included (ADR 0043).
func TestOriginCity_ForEveryRole(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if city, uf, err := w.svc.OriginCity(w.as(w.admin)); city != "" || uf != "" || err != nil {
		t.Errorf("no sender = %q %q %v", city, uf, err)
	}
	if _, err := w.svc.SaveSettings(w.as(w.owner), appshipping.SaveSettingsInput{Origin: originInput(), DeclareValue: true, Version: 1}); err != nil {
		t.Fatal(err)
	}
	want, err := w.svc.Settings(w.as(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]shared.Principal{"admin": w.admin, "viewer": w.viewer} {
		city, uf, err := w.svc.OriginCity(w.as(p))
		if err != nil || city != want.Origin.City || uf != want.Origin.State {
			t.Errorf("%s reads %q %q (%v)", name, city, uf, err)
		}
	}
	if _, _, err := w.svc.OriginCity(context.Background()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("without a caller = %v", err)
	}
}
