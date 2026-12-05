package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ADR 0048: the store's fee rate and anticipation on the owner's Pagamento
// screen and on each card payment, and never on the store page (rule 7).

const payerPath = accountPath + "/anticipation-payer"

// anticipationOn turns anticipation on for the approved store, with Asaas
// reporting fees (anticipation 1x and installments, basis points a month).
func (f *payFixture) anticipationOn(one, installments int) {
	f.t.Helper()
	f.provider.SetFees(&appcharge.Fees{
		CardFixedCents: 49, CardOneBP: 299, CardUpToSixBP: 349, CardUpToTwelveBP: 399,
		AnticipationOneBP: one, AnticipationInstallmentBP: installments,
	})
	off := false
	f.provider.SetAnticipationState(&off)
	if rec := f.asOwner("PUT", accountPath+"/anticipation", `{"enabled":true}`); rec.Code != http.StatusOK {
		f.t.Fatalf("anticipation on: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPayments_AnticipationPayer(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)

	got := body(t, f.asOwner("GET", accountPath, ""))
	if got["feeBasisPoints"] != float64(100) || got["anticipationEstimate"] != nil {
		t.Errorf("no account: %v, want the 1%% rate and no estimate", got)
	}
	if rec := f.asOwner("PUT", payerPath, `{"payer":"client"}`, keyHeader, "k-0"); rec.Code != 404 || code(t, rec) != respond.CodePaymentAccountNotFound {
		t.Errorf("no account: %d %s", rec.Code, rec.Body.String())
	}

	f.approvedStore()
	f.anticipationOn(450, 230) // a suspect 4,50% in 1x
	rec := f.asOwner("PUT", payerPath, `{"payer":"client"}`, keyHeader, "k-1")
	got = body(t, rec)
	if rec.Code != 200 || got["anticipationPayer"] != "client" || got["anticipation"] != true || got["feeBasisPoints"] != float64(100) {
		t.Fatalf("set: %d %v", rec.Code, got)
	}
	est, _ := got["anticipationEstimate"].(map[string]any)
	if est["cardOneMonthlyBasisPoints"] != float64(200) || est["cardInstallmentMonthlyBasisPoints"] != float64(230) ||
		est["source"] != "table" || est["suspect"] != true || est["suspectBasisPoints"] != float64(450) {
		t.Errorf("estimate = %v, want the table's 1x rate in place of the suspect one", est)
	}
	examples, _ := est["examples"].([]any)
	if len(examples) != 2 {
		t.Fatalf("examples = %v", est["examples"])
	}
	for i, want := range []float64{2000, 4600} {
		x, _ := examples[i].(map[string]any)
		cost, _ := x["cost"].(map[string]any)
		if cost["cents"] != want {
			t.Errorf("example %d = %v, want %v cents", i, x, want)
		}
	}

	if rec := f.asOwner("PUT", payerPath, `{"payer":"client"}`, keyHeader, "k-1"); rec.Code != 200 || body(t, rec)["anticipationPayer"] != "client" {
		t.Errorf("a replay: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("PUT", payerPath, `{"payer":"store"}`, keyHeader, "k-1"); rec.Code != 422 || code(t, rec) != respond.CodeIdempotencyKeyReused {
		t.Errorf("the key with another body: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("PUT", payerPath, `{"payer":"client"}`); rec.Code != 400 || code(t, rec) != respond.CodeIdempotencyKeyMissing {
		t.Errorf("no key: %d %s", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{`{"payer":"bank"}`, `{}`, `{"payer":"client","x":1}`} {
		if rec := f.asOwner("PUT", payerPath, bad, keyHeader, "k-"+bad); rec.Code != 400 {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body.String())
		}
	}
	// A missing or unknown payer names the request's own key, as openapi.yaml says.
	for _, bad := range []string{`{"payer":"bank"}`, `{}`} {
		rec := f.asOwner("PUT", payerPath, bad, keyHeader, "kf-"+bad)
		var p respond.Problem
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Errors) == 0 || p.Errors[0].Field != "payer" {
			t.Errorf("%s: errors = %+v, want the field payer", bad, p.Errors)
		}
	}
	for _, role := range []shared.Role{shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		if rec := f.as(role, "PUT", payerPath, `{"payer":"store"}`, keyHeader, "k-2"); rec.Code != 403 || code(t, rec) != respond.CodeForbidden {
			t.Errorf("%s: %d %s", role, rec.Code, rec.Body.String())
		}
	}
}

func TestPayments_AnticipationPayerNeedsAnApprovedAccount(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.provider.SetStatus(appcharge.AccountStatus{State: appcharge.AccountUnderReview})
	if rec := f.asOwner("POST", accountPath, payOpenBody); rec.Code != 201 {
		t.Fatal(rec.Body.String())
	}
	if rec := f.asOwner("PUT", payerPath, `{"payer":"client"}`, keyHeader, "k-1"); rec.Code != 409 || code(t, rec) != respond.CodeAccountNotApproved {
		t.Errorf("under review: %d %s", rec.Code, rec.Body.String())
	}
}

// "Antecipação: cerca de R$ …" is in the owner's answer alone, and the store
// page never learns a rate, a fee or the anticipation (rule 7), even while
// the client pays it in the "Acréscimo do cartão".
func TestPayments_AnticipationOfACardIsTheOwnersAndNeverTheClients(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	f.anticipationOn(180, 230)
	if rec := f.asOwner("PUT", payerPath, `{"payer":"client"}`, keyHeader, "k-1"); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	o := f.order(100_000, 0)
	rec := f.onPage("GET", o.pagePath(""), "")
	got := body(t, rec)
	lines, _ := got["installments"].([]any)
	first, _ := lines[0].(map[string]any)
	if surcharge, _ := first["cardSurcharge"].(map[string]any); got["clientPaysInterest"] != true || surcharge["cents"] == float64(0) {
		t.Errorf("block = %v, want a surcharge on 1x and no sem juros", got)
	}
	assertClientSafe(t, "block, client pays anticipation", rec.Body.String())
	rec = f.onPage("POST", o.pagePath("/card"), payerBody(`,"installments":3`))
	if rec.Code != 200 {
		t.Fatalf("card: %d %s", rec.Code, rec.Body.String())
	}
	assertClientSafe(t, "card, client pays anticipation", rec.Body.String())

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
		cents, has := at["anticipationCents"].(float64)
		_, hasEstimated := at["anticipationEstimated"]
		if role != shared.RoleOwner {
			if has || hasEstimated {
				t.Errorf("%s sees the anticipation: %v", role, at)
			}
			continue
		}
		if !has || cents <= 0 || at["anticipationEstimated"] != false {
			t.Errorf("owner's attempt = %v, want Asaas's estimate", at)
		}
	}
}
