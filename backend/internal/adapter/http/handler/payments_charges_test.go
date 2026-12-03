package handler_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const keyHeader = "Idempotency-Key"

// A staff member creates a Cobrança for the sinal: 201, the amount from the
// order and not from the request, and the same key answers the same one.
func TestPayments_CreateChargeAndItsReplay(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)

	rec := f.as(shared.RoleStaff, "POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-1")
	got := body(t, rec)
	amount, _ := got["amount"].(map[string]any)
	if rec.Code != 201 || got["state"] != "open" || got["origin"] != "staff" || amount["cents"] != float64(40_000) || got["kind"] != "deposit" {
		t.Fatalf("created: %d %v", rec.Code, got)
	}
	if got["createdBy"] == nil || got["expiresAt"] == nil || got["orderId"] != o.ID.String() {
		t.Errorf("a staff Cobrança has an author, an expiry and its order: %v", got)
	}

	again := f.as(shared.RoleStaff, "POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-1")
	if again.Code != 201 || body(t, again)["id"] != got["id"] {
		t.Errorf("the replay = %d %s, want the same Cobrança", again.Code, again.Body.String())
	}
	other := f.as(shared.RoleStaff, "POST", o.chargesPath(), `{"kind":"balance"}`, keyHeader, "k-1")
	if other.Code != 422 || code(t, other) != respond.CodeIdempotencyKeyReused {
		t.Errorf("the same key with another body = %d %s, want 422 idempotency_key_reused", other.Code, other.Body.String())
	}
}

func TestPayments_CreateChargeRefusals(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	o := f.order(100_000, 40_000)

	if rec := f.asOwner("POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-1"); rec.Code != 409 || code(t, rec) != respond.CodeAccountNotApproved {
		t.Errorf("no approved account: %d %s", rec.Code, rec.Body.String())
	}
	f.approvedStore()

	if rec := f.asOwner("POST", o.chargesPath(), `{"kind":"deposit"}`); rec.Code != 400 || code(t, rec) != respond.CodeIdempotencyKeyMissing {
		t.Errorf("no key: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "has space"); rec.Code != 400 {
		t.Errorf("a bad key: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", o.chargesPath(), `{}`, keyHeader, "k-2"); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"kind"`) {
		t.Errorf("no kind: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", o.chargesPath(), `{"kind":"tip"}`, keyHeader, "k-3"); rec.Code != 400 {
		t.Errorf("a wrong kind: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", o.chargesPath(), `{"kind":"deposit","amountCents":1}`, keyHeader, "k-4"); rec.Code != 400 || code(t, rec) != respond.CodeInvalid {
		t.Errorf("an amount sent: %d %s, want it refused", rec.Code, rec.Body.String())
	}

	small := f.order(400, 400)
	rec := f.asOwner("POST", small.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-5")
	var p respond.Problem
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != 400 || p.Code != respond.CodeBelowMinimum || p.Title != "Pagamentos online a partir de R$ 5,00." {
		t.Errorf("below the minimum: %d %s", rec.Code, rec.Body.String())
	}

	paidDeposit := f.order(100_000, 0)
	if rec := f.asOwner("POST", paidDeposit.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-6"); rec.Code != 409 || code(t, rec) != respond.CodeNothingToCharge {
		t.Errorf("nothing owed of the sinal: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", "/api/v1/admin/orders/nope/charges", `{"kind":"deposit"}`, keyHeader, "k-7"); rec.Code != 404 {
		t.Errorf("a path that is no id: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-8"); rec.Code != 201 {
		t.Fatalf("a good one: %d %s", rec.Code, rec.Body.String())
	}
}

// Create and cancel need order:write; reading needs order:read, which the
// viewer has. The use case answers the 403.
func TestPayments_ChargePermissionsByRole(t *testing.T) {
	t.Parallel()
	for _, role := range staffRoles {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			f := newPayFixture(t)
			f.approvedStore()
			o := f.order(100_000, 40_000)
			mayWrite := role != shared.RoleViewer

			rec := f.as(role, "POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-1")
			if mayWrite != (rec.Code == 201) || (!mayWrite && (rec.Code != 403 || code(t, rec) != respond.CodeForbidden)) {
				t.Errorf("create as %s: %d %s", role, rec.Code, rec.Body.String())
			}
			if rec = f.as(role, "GET", o.chargesPath(), ""); rec.Code != 200 {
				t.Errorf("list as %s: %d %s", role, rec.Code, rec.Body.String())
			}
			made := f.asOwner("POST", o.chargesPath(), `{"kind":"balance"}`, keyHeader, "k-owner")
			id := body(t, made)["id"].(string)
			rec = f.as(role, "POST", o.chargesPath()+"/"+id+"/cancel", `{}`)
			if mayWrite != (rec.Code == 200) || (!mayWrite && rec.Code != 403) {
				t.Errorf("cancel as %s: %d %s", role, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestPayments_CancelCharge(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)
	other := f.order(50_000, 0)
	made := f.asOwner("POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-1")
	id := body(t, made)["id"].(string)

	if rec := f.asOwner("POST", other.chargesPath()+"/"+id+"/cancel", `{}`); rec.Code != 404 {
		t.Errorf("another order's path: %d %s, want 404", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", o.chargesPath()+"/"+ctID(999).String()+"/cancel", `{}`); rec.Code != 404 {
		t.Errorf("an unknown Cobrança: %d %s", rec.Code, rec.Body.String())
	}
	rec := f.asOwner("POST", o.chargesPath()+"/"+id+"/cancel", `{}`)
	if got := body(t, rec); rec.Code != 200 || got["state"] != "cancelled" {
		t.Fatalf("cancel: %d %v", rec.Code, got)
	}
	if rec = f.asOwner("POST", o.chargesPath()+"/"+id+"/cancel", `{}`); rec.Code != 409 || code(t, rec) != respond.CodeChargeNotOpen {
		t.Errorf("cancel again: %d %s", rec.Code, rec.Body.String())
	}
	if rec = f.asOwner("POST", o.chargesPath()+"/"+id+"/cancel", `{"x":1}`); rec.Code != 400 {
		t.Errorf("a body that is not empty: %d %s", rec.Code, rec.Body.String())
	}
}

// A client pays the sinal by Pix on the store page; the team reads the
// Cobrança afterwards. The fee is the owner's alone.
func TestPayments_TheFeeIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)
	if rec := f.onPage("POST", o.pagePath("/pix"), payerBody("")); rec.Code != 200 {
		t.Fatalf("pix: %d %s", rec.Code, rec.Body.String())
	}

	for _, role := range staffRoles {
		rec := f.as(role, "GET", o.chargesPath(), "")
		var list struct {
			Items []struct {
				Attempts []map[string]any `json:"attempts"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 1 || len(list.Items[0].Attempts) != 1 {
			t.Fatalf("%s: %d %s", role, rec.Code, rec.Body.String())
		}
		at := list.Items[0].Attempts[0]
		_, hasFee := at["fee"]
		_, hasBack := at["feeRefunded"]
		if (role == shared.RoleOwner) != (hasFee && hasBack) || (role != shared.RoleOwner && (hasFee || hasBack)) {
			t.Errorf("%s sees fee %v, feeRefunded %v: %v", role, hasFee, hasBack, at)
		}
		if role == shared.RoleOwner {
			if fee, _ := at["fee"].(map[string]any); fee["cents"] != float64(400) {
				t.Errorf("the fee of a R$ 400,00 sinal is 1%%: %v", at["fee"])
			}
		}
	}
}

// "Devolver pelo Asaas": the owner's, keyed, partial or whole, and every
// refusal in the design document's words.
func TestPayments_RefundCharge(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)
	rec := f.onPage("POST", o.pagePath("/pix"), payerBody(""))
	if rec.Code != 200 {
		t.Fatalf("pix: %d %s", rec.Code, rec.Body.String())
	}
	// Asaas confirms the Pix; the worker records it.
	pay := f.firstProviderPayment()
	f.provider.Pay(pay)
	if _, err := f.svc.ApplyPayment(f.systemCtx(), tenantID, pay); err != nil {
		t.Fatal(err)
	}
	list := f.asOwner("GET", o.chargesPath(), "")
	var charges struct {
		Items []struct {
			ID       string `json:"id"`
			State    string `json:"state"`
			Attempts []struct {
				ID string `json:"id"`
			} `json:"attempts"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &charges); err != nil || charges.Items[0].State != "paid" {
		t.Fatalf("the Cobrança is not paid: %s", list.Body.String())
	}
	path := o.chargesPath() + "/" + charges.Items[0].ID + "/refund"
	attempt := charges.Items[0].Attempts[0].ID
	req := `{"attemptId":"` + attempt + `","amountCents":10000}`

	for _, role := range []shared.Role{shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		if rec := f.as(role, "POST", path, req, keyHeader, "r-1"); rec.Code != 403 {
			t.Errorf("%s refunded: %d %s", role, rec.Code, rec.Body.String())
		}
	}
	if rec := f.asOwner("POST", path, req); rec.Code != 400 || code(t, rec) != respond.CodeIdempotencyKeyMissing {
		t.Errorf("no key: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", path, `{}`, keyHeader, "r-2"); rec.Code != 400 || !strings.Contains(rec.Body.String(), "attemptId") {
		t.Errorf("no attempt: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", path, `{"attemptId":"`+attempt+`","amountCents":0}`, keyHeader, "r-3"); rec.Code != 400 ||
		!strings.Contains(rec.Body.String(), "Informe um valor maior que zero.") {
		t.Errorf("zero: %d %s", rec.Code, rec.Body.String())
	}
	rec = f.asOwner("POST", path, `{"attemptId":"`+attempt+`","amountCents":40001}`, keyHeader, "r-4")
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "O valor passa do que pode ser devolvido (R$ 400,00).") {
		t.Errorf("above the payment: %d %s", rec.Code, rec.Body.String())
	}
	if rec = f.asOwner("POST", path, `{"attemptId":"`+ctID(998).String()+`"}`, keyHeader, "r-5"); rec.Code != 404 {
		t.Errorf("an unknown attempt: %d %s", rec.Code, rec.Body.String())
	}

	rec = f.asOwner("POST", path, req, keyHeader, "r-6")
	if rec.Code != 200 {
		t.Fatalf("refund: %d %s", rec.Code, rec.Body.String())
	}
	calls := f.provider.Count("RefundPayment")
	if again := f.asOwner("POST", path, req, keyHeader, "r-6"); again.Code != 200 || f.provider.Count("RefundPayment") != calls {
		t.Errorf("the replay asked Asaas again: %d, %d -> %d calls", again.Code, calls, f.provider.Count("RefundPayment"))
	}
	if rec = f.asOwner("POST", path, `{"attemptId":"`+attempt+`","amountCents":10001}`, keyHeader, "r-6"); rec.Code != 422 {
		t.Errorf("the key with another body: %d %s", rec.Code, rec.Body.String())
	}
	f.provider.FailWith("RefundPayment", appcharge.ErrProviderUnavailable)
	if rec = f.asOwner("POST", path, req, keyHeader, "r-7"); rec.Code != 503 || code(t, rec) != respond.CodeProviderUnavailable {
		t.Errorf("Asaas down: %d %s", rec.Code, rec.Body.String())
	}
}

// "A devolver" and "Contestada" on Hoje: owner, admin and staff read them;
// the viewer does not; and there is no fee in the list.
func TestPayments_Attention(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)
	if rec := f.onPage("POST", o.pagePath("/pix"), payerBody("")); rec.Code != 200 {
		t.Fatalf("pix: %d %s", rec.Code, rec.Body.String())
	}
	pay := f.firstProviderPayment()
	f.provider.Pay(pay)
	if _, err := f.svc.ApplyPayment(f.systemCtx(), tenantID, pay); err != nil {
		t.Fatal(err)
	}
	f.provider.SetPaymentStatus(pay, appcharge.StatusChargebackRequested)
	if _, err := f.svc.ApplyPayment(f.systemCtx(), tenantID, pay); err != nil {
		t.Fatal(err)
	}

	for _, role := range staffRoles {
		rec := f.as(role, "GET", "/api/v1/admin/payments/attention", "")
		if role == shared.RoleViewer {
			if rec.Code != 403 {
				t.Errorf("viewer: %d %s", rec.Code, rec.Body.String())
			}
			continue
		}
		got := body(t, rec)
		items, _ := got["items"].([]any)
		if rec.Code != 200 || len(items) != 1 {
			t.Fatalf("%s: %d %s", role, rec.Code, rec.Body.String())
		}
		row := items[0].(map[string]any)
		if row["kind"] != "contested" || row["number"] != "P-0231" || row["customerName"] != "Maria Souza" || row["orderId"] != o.ID.String() {
			t.Errorf("%s: %v", role, row)
		}
		if _, ok := row["fee"]; ok {
			t.Errorf("the list carries a fee: %v", row)
		}
	}
}

// The order's Cobranças carry what the screen needs to offer "Cobrar pelo
// Asaas" (approved, the minimum), the lines about each Cobrança, and the
// most a refund may ask for; no other role than the owner reads a fee.
func TestPayments_ListChargesCarriesTheStatusEventsAndTheRefundable(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	o := f.order(100_000, 40_000)

	rec := f.asOwner("GET", o.chargesPath(), "")
	got := body(t, rec)
	minimum, _ := got["minimum"].(map[string]any)
	if rec.Code != 200 || got["approved"] != false || minimum["cents"] != float64(500) {
		t.Fatalf("before approval: %d %v", rec.Code, got)
	}
	f.approvedStore()
	for _, role := range staffRoles {
		if got = body(t, f.as(role, "GET", o.chargesPath(), "")); got["approved"] != true {
			t.Errorf("%s: approved = %v", role, got["approved"])
		}
	}

	made := body(t, f.as(shared.RoleStaff, "POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-1"))
	events, _ := made["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["kind"] != "created" || events[0].(map[string]any)["by"] == nil {
		t.Fatalf("created: events = %v", made["events"])
	}
	if rec := f.as(shared.RoleStaff, "POST", o.chargesPath()+"/"+made["id"].(string)+"/cancel", `{}`); rec.Code != 200 {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body.String())
	}
	list := body(t, f.as(shared.RoleViewer, "GET", o.chargesPath(), ""))
	items, _ := list["items"].([]any)
	events, _ = items[0].(map[string]any)["events"].([]any)
	if len(events) != 2 || events[1].(map[string]any)["kind"] != "cancelled" {
		t.Errorf("after the cancellation: events = %v", events)
	}

	// A paid Pix: the most a refund may ask for is what is left.
	paid := f.order(100_000, 40_000)
	if rec := f.onPage("POST", paid.pagePath("/pix"), payerBody("")); rec.Code != 200 {
		t.Fatalf("pix: %d %s", rec.Code, rec.Body.String())
	}
	pay := f.firstProviderPayment()
	f.provider.Pay(pay)
	if _, err := f.svc.ApplyPayment(f.systemCtx(), tenantID, pay); err != nil {
		t.Fatal(err)
	}
	items, _ = body(t, f.asOwner("GET", paid.chargesPath(), ""))["items"].([]any)
	attempt := items[0].(map[string]any)["attempts"].([]any)[0].(map[string]any)
	refundable, _ := attempt["refundable"].(map[string]any)
	if refundable["cents"] != float64(40_000) || attempt["refundWholeOnly"] != false {
		t.Errorf("a paid Pix: refundable %v whole only %v", attempt["refundable"], attempt["refundWholeOnly"])
	}
}

// "Enviar pelo WhatsApp": the message is made from the Cobrança itself.
func TestPayments_SendChargeLink(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)
	made := body(t, f.as(shared.RoleStaff, "POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-1"))
	id := made["id"].(string)
	path := o.chargesPath() + "/" + id + "/tracking-link"

	if rec := f.as(shared.RoleViewer, "POST", path, `{}`); rec.Code != 403 {
		t.Errorf("viewer: %d %s", rec.Code, rec.Body.String())
	}
	rec := f.as(shared.RoleStaff, "POST", path, `{}`)
	got := body(t, rec)
	if rec.Code != 200 || got["trackingUrl"] == nil || got["whatsappUrl"] == nil {
		t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
	}
	if len(f.links.asks) != 1 || f.links.asks[0].Kind != "deposit" || f.links.asks[0].Amount.Cents() != 40_000 {
		t.Errorf("the message asked for %+v, want the sinal of R$ 400,00 from the Cobrança", f.links.asks)
	}
	if rec = f.as(shared.RoleStaff, "POST", path, `{"x":1}`); rec.Code != 400 {
		t.Errorf("a body that is not empty: %d", rec.Code)
	}
	other := f.order(50_000, 0)
	if rec = f.asOwner("POST", other.chargesPath()+"/"+id+"/tracking-link", `{}`); rec.Code != 404 {
		t.Errorf("another order's Cobrança: %d %s, want 404", rec.Code, rec.Body.String())
	}
	if rec = f.asOwner("POST", o.chargesPath()+"/"+ctID(999).String()+"/tracking-link", `{}`); rec.Code != 404 {
		t.Errorf("an unknown Cobrança: %d", rec.Code)
	}
	f.as(shared.RoleStaff, "POST", o.chargesPath()+"/"+id+"/cancel", `{}`)
	if rec = f.as(shared.RoleStaff, "POST", path, `{}`); rec.Code != 409 || code(t, rec) != respond.CodeChargeNotOpen {
		t.Errorf("a cancelled Cobrança: %d %s", rec.Code, rec.Body.String())
	}
	if len(f.links.asks) != 1 {
		t.Errorf("a refused Cobrança still made a message: %+v", f.links.asks)
	}
}

// statusDown is the charge use cases with a status that cannot be read.
type statusDown struct{ appcharge.UseCases }

func (statusDown) Status(context.Context) (appcharge.StatusView, error) {
	return appcharge.StatusView{}, shared.ErrUnavailable
}

// A status that cannot be read does not fail the list: the Cobranças are
// answered with approved false and the minimum, and the failure is logged.
func TestPayments_ListChargesSurvivesAnUnreadableStatus(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)
	f.asOwner("POST", o.chargesPath(), `{"kind":"deposit"}`, keyHeader, "k-1")

	var logs strings.Builder
	h, err := handler.NewPayments(handler.PaymentsDeps{
		UseCases: statusDown{f.svc}, Links: f.links, Log: slog.New(slog.NewJSONHandler(&logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", o.chargesPath(), nil)
	r.SetPathValue("orderId", o.ID.String())
	r = r.WithContext(authz.WithPrincipal(r.Context(), staffIn(t, shared.RoleOwner)))
	rec := httptest.NewRecorder()
	h.ListCharges(rec, r)
	checkContract(t, r, rec)

	got := body(t, rec)
	minimum, _ := got["minimum"].(map[string]any)
	items, _ := got["items"].([]any)
	if rec.Code != 200 || got["approved"] != false || minimum["cents"] != float64(500) || len(items) != 1 {
		t.Fatalf("answer = %d %s, want the list with approved false and the minimum", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), "online payment status unreadable") {
		t.Errorf("the failure was not logged: %q", logs.String())
	}
}
