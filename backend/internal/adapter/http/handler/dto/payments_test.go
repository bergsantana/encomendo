package dto_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

func brl(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

const settingsJSON = `{"stockEnabled":false,"productionEnabled":false,"purchaseBeforeDeposit":false,` +
	`"depositPercent":50,"assemblyDays":3,"safetyMarginDays":2,"whatsappPhone":null,"version":1`

// "Pedir sinal" on the settings: sent, it sets the switch; left out, it
// leaves the stored one as it is, so an older client never turns it off.
func TestUpdateSettingsRequest_AsksDepositIsOptional(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		extra string
		want  *bool
	}{
		"left out": {"}", nil},
		"off":      {`,"asksDeposit":false}`, ptr(false)},
		"on":       {`,"asksDeposit":true}`, ptr(true)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var r dto.UpdateSettingsRequest
			if err := json.Unmarshal([]byte(settingsJSON+tc.extra), &r); err != nil {
				t.Fatal(err)
			}
			in, err := r.Input()
			if err != nil {
				t.Fatal(err)
			}
			if (in.AsksDeposit == nil) != (tc.want == nil) || (tc.want != nil && *in.AsksDeposit != *tc.want) {
				t.Errorf("AsksDeposit = %v, want %v", in.AsksDeposit, tc.want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestTenantSettings_SaysIfTheStoreAsksForASinal(t *testing.T) {
	t.Parallel()
	for _, asks := range []bool{true, false} {
		v := apptenancy.SettingsView{Editable: tenancy.Editable{AsksDeposit: asks, DepositPercent: 50}, Currency: "BRL", Version: 1}
		raw, err := json.Marshal(dto.NewTenantSettings(v))
		if err != nil {
			t.Fatal(err)
		}
		if want := `"asksDeposit":` + map[bool]string{true: "true", false: "false"}[asks]; !strings.Contains(string(raw), want) {
			t.Errorf("settings %s, want %s", raw, want)
		}
	}
}

func TestItemRequest_AsksDepositIsOptional(t *testing.T) {
	t.Parallel()
	base := `{"name":"Banco","description":"","categoryId":null,"sourcingMode":"in_house","priceCents":10000,"productionDays":3,` +
		`"attributeValueIds":[],"options":[],"published":true`
	for name, tc := range map[string]struct {
		extra string
		want  *bool
	}{
		"left out": {"}", nil},
		"off":      {`,"asksDeposit":false}`, ptr(false)},
		"on":       {`,"asksDeposit":true}`, ptr(true)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var r dto.ItemRequest
			if err := json.Unmarshal([]byte(base+tc.extra), &r); err != nil {
				t.Fatal(err)
			}
			in, err := r.Input()
			if err != nil {
				t.Fatal(err)
			}
			if (in.AsksDeposit == nil) != (tc.want == nil) || (tc.want != nil && *in.AsksDeposit != *tc.want) {
				t.Errorf("AsksDeposit = %v, want %v", in.AsksDeposit, tc.want)
			}
		})
	}
}

func TestItemAndKitViews_CarryAsksDeposit(t *testing.T) {
	t.Parallel()
	item, err := json.Marshal(dto.NewItem(appcatalog.ItemView{AsksDeposit: false}))
	if err != nil || !strings.Contains(string(item), `"asksDeposit":false`) {
		t.Errorf("item %s, %v", item, err)
	}
	kit, err := json.Marshal(dto.NewKit(appcatalog.KitView{AsksDeposit: true}))
	if err != nil || !strings.Contains(string(kit), `"asksDeposit":true`) {
		t.Errorf("kit %s, %v", kit, err)
	}
}

func TestQuotes_SayWhenNoSinalIsDue(t *testing.T) {
	t.Parallel()
	staff, err := json.Marshal(dto.NewQuote(apporder.QuoteView{NoDepositDue: true}, false))
	if err != nil || !strings.Contains(string(staff), `"noDepositDue":true`) {
		t.Errorf("staff quote %s, %v", staff, err)
	}
	page, err := json.Marshal(dto.NewStoreQuote(apporder.StoreQuoteView{NoDepositDue: true}))
	if err != nil || !strings.Contains(string(page), `"noDepositDue":true`) {
		t.Errorf("store page quote %s, %v", page, err)
	}
}

// The open-account request holds the CPF as a secret: printed, marshalled
// or formatted with %+v, it never shows.
func TestOpenAccountRequest_TheCPFNeverPrints(t *testing.T) {
	t.Parallel()
	var r dto.OpenAccountRequest
	if err := json.Unmarshal([]byte(`{"terms":1,"cpfCnpj":"529.982.247-25","birthDate":"1985-03-04"}`), &r); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(r)
	for _, out := range []string{string(raw), fmtV(r)} {
		// "529" alone also matches a pointer address that %+v prints.
		if strings.Contains(out, "529.98") || strings.Contains(out, "52998") {
			t.Errorf("the CPF printed: %s", out)
		}
	}
	in, err := r.Input()
	if err != nil || in.CPFCNPJ.Reveal() != "529.982.247-25" || in.BirthDate.Year() != 1985 {
		t.Errorf("input = %+v, %v", in, err)
	}
	for _, bad := range []string{"04/03/1985", "1985-3-4", "1800-01-01", "not a date"} {
		var r dto.OpenAccountRequest
		_ = json.Unmarshal([]byte(`{"birthDate":"`+bad+`"}`), &r)
		if _, err := r.Input(); err == nil {
			t.Errorf("birth date %q was accepted", bad)
		}
	}
	var p dto.StorePayerRequest
	if err := json.Unmarshal([]byte(`{"name":"Maria","cpf":"249.715.637-92"}`), &p); err != nil {
		t.Fatal(err)
	}
	if out := fmtV(p); strings.Contains(out, "249") {
		t.Errorf("the payer's CPF printed: %s", out)
	}
	pix, err := p.PixInput(shared.Secret{})
	if err != nil || pix.Payer.CPFCNPJ.Reveal() != "249.715.637-92" {
		t.Errorf("pix input = %+v, %v", pix, err)
	}
}

func TestStorePayment_HasNoStaffOnlyField(t *testing.T) {
	t.Parallel()
	view := appcharge.OptionsView{Enabled: true, Number: "P-0231", Minimum: brl(t, 500), Due: &appcharge.DueView{Amount: brl(t, 4000)}}
	raw, err := json.Marshal(dto.NewStorePayment(view))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"fee", "createdBy", "account", "refunded"} {
		if strings.Contains(string(raw), `"`+bad) {
			t.Errorf("the store page's payment block has %q: %s", bad, raw)
		}
	}
	if !strings.Contains(string(raw), `"installments":[]`) {
		t.Errorf("a block with no lines has null installments: %s", raw)
	}
}

// An order's history line of an online payment says so, with the card's
// installments; one of a payment by hand writes neither key.
func TestHistoryEntry_OnlinePaymentsSayAsaasAndTheInstallments(t *testing.T) {
	t.Parallel()
	card := dto.NewHistoryEntry(apporder.HistoryView{
		Kind: order.HistoryPayment, PaymentMethod: order.MethodCreditCard, Online: true, Installments: 3,
	})
	raw, err := json.Marshal(card)
	if err != nil || !strings.Contains(string(raw), `"online":true`) || !strings.Contains(string(raw), `"installments":3`) {
		t.Errorf("online card = %s, %v", raw, err)
	}
	byHand, _ := json.Marshal(dto.NewHistoryEntry(apporder.HistoryView{Kind: order.HistoryPayment, PaymentMethod: order.MethodPix}))
	if strings.Contains(string(byHand), "online") || strings.Contains(string(byHand), "installments") {
		t.Errorf("a payment by hand = %s, want neither key", byHand)
	}
}

// ADR 0048: the staff order says it is paid only online; the store page
// quote says when its ask is the whole order, never with "raised"; the page
// says whether it takes orders, false included.
func TestAsaasOnly_Fields(t *testing.T) {
	t.Parallel()
	staff, err := json.Marshal(dto.NewOrder(apporder.View{OnlineOnly: true}, false))
	if err != nil || !strings.Contains(string(staff), `"onlineOnly":true`) {
		t.Errorf("staff order %s, %v", staff, err)
	}
	if b, _ := json.Marshal(dto.NewOrder(apporder.View{}, false)); !strings.Contains(string(b), `"onlineOnly":false`) {
		t.Errorf("a staff order made by the team = %s, want onlineOnly false", b)
	}
	whole, err := json.Marshal(dto.NewStoreQuote(apporder.StoreQuoteView{PayNow: &apporder.StoreCheckoutDue{Kind: order.PaymentDeposit, Whole: true}}))
	if err != nil || !strings.Contains(string(whole), `"wholeOrder":true`) || strings.Contains(string(whole), "raised") {
		t.Errorf("store page quote %s, %v", whole, err)
	}
	page, err := json.Marshal(dto.NewStorePage(storefront.PageView{}))
	if err != nil || !strings.Contains(string(page), `"takesOrders":false`) {
		t.Errorf("store page %s, %v", page, err)
	}
}
