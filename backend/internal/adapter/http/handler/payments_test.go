package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const accountPath = "/api/v1/admin/payments/account"

var staffRoles = []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer}

// The owner's Pagamento section, from "Receber pelo Asaas" to the terms: each
// answer is the account as the screen reads it, and fits the contract.
func TestPayments_AccountFlow(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)

	rec := f.asOwner("GET", accountPath, "")
	if got := body(t, rec); rec.Code != 200 || got["exists"] != false || got["termsLabel"] != "2026-12-02" || got["needsTerms"] != false {
		t.Fatalf("no account: %d %v", rec.Code, got)
	}

	rec = f.asOwner("POST", accountPath, payOpenBody)
	got := body(t, rec)
	if rec.Code != 201 || got["exists"] != true || got["state"] != "under_review" && got["state"] != "awaiting_documents" {
		t.Fatalf("open: %d %v", rec.Code, got)
	}
	if got["approved"] != false {
		t.Errorf("a new account is approved: %v", got)
	}

	f.provider.SetStatus(appcharge.AccountStatus{State: appcharge.AccountApproved})
	rec = f.asOwner("POST", accountPath+"/refresh", `{}`)
	if got = body(t, rec); rec.Code != 200 || got["approved"] != true || got["state"] != "approved" {
		t.Fatalf("refresh: %d %v", rec.Code, got)
	}
	if bands, _ := got["cardRates"].(map[string]any); bands == nil || got["ownRates"] != false {
		t.Errorf("an approved account shows the rates in use and that they are the fallback: %v", got)
	}

	if got["anticipationCost"] != nil {
		t.Errorf("the configured table has no anticipation cost: %v", got["anticipationCost"])
	}
	f.provider.SetFees(&appcharge.Fees{
		CardFixedCents: 49, CardOneBP: 299, CardUpToSixBP: 349, CardUpToTwelveBP: 399, AnticipationOneBP: 249, AnticipationInstallmentBP: 200,
	})
	// The account's own fees came with the anticipation cost.
	rec = f.asOwner("GET", accountPath, "")
	if got = body(t, rec); rec.Code != 200 {
		t.Fatalf("get: %d %v", rec.Code, got)
	}
	if cost, _ := got["anticipationCost"].(map[string]any); cost["cardOneMonthlyBasisPoints"] != float64(249) || cost["cardInstallmentMonthlyBasisPoints"] != float64(200) {
		t.Errorf("anticipationCost = %v, want what Asaas reports", got["anticipationCost"])
	}

	rec = f.asOwner("PUT", accountPath+"/installment-cost", `{"installmentCost":"client"}`)
	if got = body(t, rec); rec.Code != 200 || got["installmentCost"] != "client" {
		t.Fatalf("installment cost: %d %v", rec.Code, got)
	}

	on := true
	f.provider.SetAnticipationState(&on)
	rec = f.asOwner("PUT", accountPath+"/anticipation", `{"enabled":true}`)
	if got = body(t, rec); rec.Code != 200 || got["anticipation"] != true {
		t.Fatalf("anticipation: %d %v", rec.Code, got)
	}

	rec = f.asOwner("POST", accountPath+"/terms", `{"version":1}`)
	if got = body(t, rec); rec.Code != 200 || got["termsAccepted"] != float64(1) {
		t.Fatalf("terms: %d %v", rec.Code, got)
	}

	rec = f.asOwner("GET", "/api/v1/admin/payments/fees?months=3", "")
	if got = body(t, rec); rec.Code != 200 || got["items"] == nil {
		t.Fatalf("fees: %d %v", rec.Code, got)
	}
	if rec = f.asOwner("GET", "/api/v1/admin/payments/fees", ""); rec.Code != 200 {
		t.Errorf("fees with no months: %d %s", rec.Code, rec.Body.String())
	}
}

// Only the owner opens the account, reads it, sets its switches and reads
// the fee report (payment:account): every other role gets the use case's
// 403, with no detail of the account.
func TestPayments_AccountRoutesAreTheOwnersAlone(t *testing.T) {
	t.Parallel()
	ops := []struct{ method, path, body string }{
		{"GET", accountPath, ""},
		{"POST", accountPath, payOpenBody},
		{"POST", accountPath + "/refresh", `{}`},
		{"PUT", accountPath + "/anticipation", `{"enabled":true}`},
		{"PUT", accountPath + "/installment-cost", `{"installmentCost":"store"}`},
		{"POST", accountPath + "/terms", `{"version":1}`},
		{"GET", "/api/v1/admin/payments/fees?months=2", ""},
		{"DELETE", accountPath, ""},
	}
	for _, op := range ops {
		for _, role := range []shared.Role{shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
			t.Run(op.method+" "+op.path+" as "+string(role), func(t *testing.T) {
				t.Parallel()
				f := newPayFixture(t)
				rec := f.as(role, op.method, op.path, op.body)
				if rec.Code != http.StatusForbidden || code(t, rec) != respond.CodeForbidden {
					t.Errorf("answered %d %s, want 403 forbidden", rec.Code, rec.Body.String())
				}
			})
		}
	}
	if f := newPayFixture(t); f.asOwner("GET", accountPath, "").Code != 200 {
		t.Error("the owner is refused")
	}
}

// The account form's refusals reach the owner in the design document's
// words, with every failing field at once, and a CPF never comes back.
func TestPayments_OpenAccountRefusals(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)

	rec := f.asOwner("POST", accountPath, strings.Replace(payOpenBody, payOwnerCPF, "111.111.111-11", 1))
	var p respond.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 400 || p.Code != respond.CodeInvalid || len(p.Errors) != 1 || p.Errors[0].Field != "cpfCnpj" || p.Errors[0].Message != "Confira o CPF." {
		t.Errorf("bad CPF: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "111") {
		t.Errorf("the CPF came back: %s", rec.Body.String())
	}

	rec = f.asOwner("POST", accountPath, strings.Replace(payOpenBody, `"1985-03-04"`, `"04/03/1985"`, 1))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"birthDate"`) {
		t.Errorf("bad birth date: %d %s", rec.Code, rec.Body.String())
	}
	rec = f.asOwner("POST", accountPath, `{"terms":1,"surprise":true}`)
	if rec.Code != 400 || code(t, rec) != respond.CodeInvalid {
		t.Errorf("unknown field: %d %s", rec.Code, rec.Body.String())
	}
	rec = f.asOwner("POST", accountPath, `{}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "Leia e aceite os termos") {
		t.Errorf("no terms: %d %s", rec.Code, rec.Body.String())
	}
	if f.provider.Count("CreateAccount") != 0 {
		t.Error("Asaas was called for an invalid form")
	}
}

func TestPayments_OpenAccountProblems(t *testing.T) {
	t.Parallel()

	t.Run("a second account is a conflict", func(t *testing.T) {
		t.Parallel()
		f := newPayFixture(t)
		f.approvedStore()
		rec := f.asOwner("POST", accountPath, payOpenBody)
		if rec.Code != 409 || code(t, rec) != respond.CodeAccountExists {
			t.Errorf("answered %d %s, want 409 account_exists", rec.Code, rec.Body.String())
		}
	})
	t.Run("Asaas down is a 503 with the pt-BR sentence and Retry-After", func(t *testing.T) {
		t.Parallel()
		f := newPayFixture(t)
		f.provider.FailWith("CreateAccount", appcharge.ErrProviderUnavailable)
		rec := f.asOwner("POST", accountPath, payOpenBody)
		var p respond.Problem
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if rec.Code != 503 || p.Code != respond.CodeProviderUnavailable || p.Title != "Não foi possível falar com o Asaas agora. Tente de novo em instantes." {
			t.Errorf("answered %d %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Retry-After") == "" {
			t.Error("a 503 without Retry-After")
		}
	})
	t.Run("Asaas refusing the data is a 422 with its reason", func(t *testing.T) {
		t.Parallel()
		f := newPayFixture(t)
		f.provider.FailWith("CreateAccount", &appcharge.RefusedError{Reasons: []string{"O e-mail já está em uso."}})
		rec := f.asOwner("POST", accountPath, payOpenBody)
		var p respond.Problem
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if rec.Code != 422 || p.Code != respond.CodeProviderRefused || p.Title != "O Asaas recusou estes dados: O e-mail já está em uso.." {
			t.Errorf("answered %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("settings need an account and an approved one", func(t *testing.T) {
		t.Parallel()
		f := newPayFixture(t)
		if rec := f.asOwner("PUT", accountPath+"/installment-cost", `{"installmentCost":"client"}`); rec.Code != 404 || code(t, rec) != respond.CodePaymentAccountNotFound {
			t.Errorf("no account: %d %s", rec.Code, rec.Body.String())
		}
		f.provider.SetStatus(appcharge.AccountStatus{State: appcharge.AccountUnderReview})
		if rec := f.asOwner("POST", accountPath, payOpenBody); rec.Code != 201 {
			t.Fatal(rec.Body.String())
		}
		f.asOwner("POST", accountPath+"/refresh", `{}`)
		if rec := f.asOwner("PUT", accountPath+"/anticipation", `{"enabled":true}`); rec.Code != 409 || code(t, rec) != respond.CodeAccountNotApproved {
			t.Errorf("not approved: %d %s", rec.Code, rec.Body.String())
		}
		if rec := f.asOwner("PUT", accountPath+"/installment-cost", `{"installmentCost":"nobody"}`); rec.Code != 400 {
			t.Errorf("a bad cost: %d %s", rec.Code, rec.Body.String())
		}
		if rec := f.asOwner("POST", accountPath+"/terms", `{"version":7}`); rec.Code != 400 {
			t.Errorf("a bad terms version: %d %s", rec.Code, rec.Body.String())
		}
		if rec := f.asOwner("GET", "/api/v1/admin/payments/fees?months=99", ""); rec.Code != 400 {
			t.Errorf("too many months: %d %s", rec.Code, rec.Body.String())
		}
		if rec := f.asOwner("GET", "/api/v1/admin/payments/fees?months=x", ""); rec.Code != 400 {
			t.Errorf("months that is no number: %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("an account that does not answer for anticipation", func(t *testing.T) {
		t.Parallel()
		f := newPayFixture(t)
		f.approvedStore()
		rec := f.asOwner("PUT", accountPath+"/anticipation", `{"enabled":true}`)
		var p respond.Problem
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if rec.Code != 409 || p.Code != respond.CodeAnticipationUnavailable || p.Title != appcharge.MsgAnticipationOff {
			t.Errorf("answered %d %s", rec.Code, rec.Body.String())
		}
	})
}
