package storefront_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The store page's frete (ADR 0038): the quote waits for a published page,
// the order side does the work, and the confirmation email says the frete.

func TestShippingQuote_UnpublishedRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unpublish()
	_, err := r.svc.ShippingQuote(r.page(), apporder.StoreShippingInput{PostalCode: "69057000"})
	if !errors.Is(err, storefront.ErrNotPublished) {
		t.Errorf("err = %v, want ErrNotPublished", err)
	}
	if r.orders.ShippingQuotes != 0 {
		t.Error("an unpublished page spent the order side's quote")
	}
}

func TestShippingQuote_PassesTheViewThrough(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.Shipping = apporder.StoreShippingView{
		Options: []apporder.StoreShippingOption{{ID: "me-3", Name: "Correios SEDEX", Price: testkit.BRL(t, 2500), Days: 2}},
	}
	got, err := r.svc.ShippingQuote(r.page(), apporder.StoreShippingInput{PostalCode: "69057000"})
	if err != nil || len(got.Options) != 1 || got.Options[0].Name != "Correios SEDEX" || r.orders.ShippingQuotes != 1 {
		t.Errorf("view = %+v, %v", got, err)
	}
	for name, ctx := range map[string]context.Context{"staff": staffCtx(t, r), "none": context.Background()} {
		if _, err := r.svc.ShippingQuote(ctx, apporder.StoreShippingInput{}); err == nil {
			t.Errorf("%s: a non store page caller was answered", name)
		}
	}
	if _, err := r.svc.ShippingQuote(staffCtx(t, r), apporder.StoreShippingInput{}); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("staff: err = %v, want ErrNotStore", err)
	}
	r.orders.Err = errors.New("boom")
	if _, err := r.svc.ShippingQuote(r.page(), apporder.StoreShippingInput{}); !errors.Is(err, r.orders.Err) {
		t.Errorf("the order side's error = %v, want it wrapped", err)
	}
}

func staffCtx(t *testing.T, r *rig) context.Context {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(shared.UserID(testkit.NextID()), r.tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func TestConfirmation_FreightLine(t *testing.T) {
	t.Parallel()
	facts := func(edit func(*storefront.ConfirmationFacts)) string {
		f := storefront.ConfirmationFacts{Store: "Alta RPM", Number: "P-0231", Total: testkit.BRL(t, 102_500),
			TrackingURL: "https://altarpm.encomendo.com.br/p/abc",
			Checkout:    &apporder.StoreCheckoutView{Kind: order.PaymentDeposit, Amount: testkit.BRL(t, 50_000)}}
		edit(&f)
		_, body := storefront.BuildConfirmation(f)
		return body
	}
	tests := map[string]struct {
		edit func(*storefront.ConfirmationFacts)
		want string
	}{
		"carrier": {func(f *storefront.ConfirmationFacts) {
			f.Handover, f.Freight = order.HandoverDelivery, testkit.BRL(t, 2500)
			f.Shipping = &apporder.StoreShippingChoice{Name: "Correios SEDEX", Days: 3}
		}, "Frete R$ 25,00 (Correios SEDEX, chega em até 3 dias úteis depois de enviado)"},
		"one day": {func(f *storefront.ConfirmationFacts) {
			f.Handover, f.Freight = order.HandoverDelivery, testkit.BRL(t, 2500)
			f.Shipping = &apporder.StoreShippingChoice{Name: "Correios SEDEX", Days: 1}
		}, "Frete R$ 25,00 (Correios SEDEX, chega em até 1 dia útil depois de enviado)"},
		"same day": {func(f *storefront.ConfirmationFacts) {
			f.Handover = order.HandoverDelivery
			f.Shipping = &apporder.StoreShippingChoice{Name: "Entrega local", Days: 0}
		}, "Frete grátis (Entrega local, chega no dia em que é enviado)"},
		"to agree": {func(f *storefront.ConfirmationFacts) { f.Handover = order.HandoverDelivery }, "Frete a combinar com a loja"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			body := facts(tt.edit)
			if !strings.Contains(body, tt.want) {
				t.Errorf("body = %q, want %q", body, tt.want)
			}
			// The frete is told before the total, and the sinal is the sinal.
			if i, j := strings.Index(body, "Frete"), strings.Index(body, "Total R$ 1.025,00"); i < 0 || j < i {
				t.Errorf("the frete line must come after the items and before the total: %q", body)
			}
			if !strings.Contains(body, "Pague o sinal de R$ 500,00 em até 24 horas") {
				t.Errorf("body = %q", body)
			}
		})
	}
	if body := facts(func(f *storefront.ConfirmationFacts) { f.Handover = order.HandoverPickup }); strings.Contains(body, "Frete") {
		t.Errorf("a pickup mentions the frete: %q", body)
	}
}

func TestPlace_ConfirmationCarriesTheFreight(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.PlacedView.Handover = order.HandoverDelivery
	r.orders.PlacedView.Freight = testkit.BRL(t, 2500)
	r.orders.PlacedView.Shipping = &apporder.StoreShippingChoice{Name: "Correios SEDEX", Days: 2}
	if _, err := r.svc.Place(r.page(), placeIn("maria@example.com")); err != nil {
		t.Fatal(err)
	}
	sent := r.mail.Sent()
	if len(sent) != 1 || !strings.Contains(sent[0].Body, "Frete R$ 25,00 (Correios SEDEX, chega em até 2 dias úteis depois de enviado)") {
		t.Errorf("sent = %+v", sent)
	}
}
