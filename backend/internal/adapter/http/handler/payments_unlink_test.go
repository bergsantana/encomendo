package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// "Desvincular conta do Asaas" (ADR 0047) through the contract: 204, then
// no account; 409 account_in_use naming what is open; 404 with no account.
func TestPayments_UnlinkAccount(t *testing.T) {
	t.Parallel()

	t.Run("unlinked: 204 with no body, then no account", func(t *testing.T) {
		t.Parallel()
		f := newPayFixture(t)
		f.approvedStore()
		rec := f.asOwner("DELETE", accountPath, "")
		if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
			t.Fatalf("unlink: %d %q", rec.Code, rec.Body.String())
		}
		if got := body(t, f.asOwner("GET", accountPath, "")); got["exists"] != false {
			t.Errorf("account after unlinking = %v", got)
		}
		if rec := f.asOwner("DELETE", accountPath, ""); rec.Code != 404 || code(t, rec) != respond.CodePaymentAccountNotFound {
			t.Errorf("a second unlink: %d %s", rec.Code, rec.Body.String())
		}
		if rec := f.asOwner("POST", accountPath, payOpenBody); rec.Code != http.StatusCreated {
			t.Errorf("a new account: %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("something open: 409 account_in_use with the kinds and the orders", func(t *testing.T) {
		t.Parallel()
		f := newPayFixture(t)
		f.approvedStore()
		o := f.order(100000, 40000)
		if rec := f.onPage("POST", o.pagePath("/pix"), payerBody("")); rec.Code != http.StatusOK {
			t.Fatalf("pix: %d %s", rec.Code, rec.Body.String())
		}
		rec := f.asOwner("DELETE", accountPath, "")
		var p respond.Problem
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		want := []respond.OpenItem{{Kind: "open_charges", Count: 1}, {Kind: "pending_payments", Count: 1}}
		if rec.Code != http.StatusConflict || p.Code != respond.CodeAccountInUse || len(p.OpenItems) != 2 || p.OpenItems[0] != want[0] || p.OpenItems[1] != want[1] {
			t.Fatalf("unlink: %d %s", rec.Code, rec.Body.String())
		}
		if len(p.References) != 1 || p.References[0].ID != o.ID.String() || p.References[0].Name != "P-0001" {
			t.Errorf("references = %+v, want the order", p.References)
		}
		if got := body(t, f.asOwner("GET", accountPath, "")); got["exists"] != true {
			t.Error("a refused unlink forgot the account")
		}
	})
	t.Run("no account: 404 payment_account_not_found", func(t *testing.T) {
		t.Parallel()
		f := newPayFixture(t)
		if rec := f.asOwner("DELETE", accountPath, ""); rec.Code != 404 || code(t, rec) != respond.CodePaymentAccountNotFound {
			t.Errorf("unlink: %d %s", rec.Code, rec.Body.String())
		}
	})
}

// A CPF or CNPJ that already has an Asaas account is its own 422, with the
// sentence that points to support (ADR 0047, choice I).
func TestPayments_OpenAccountDocumentHasAccount(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.provider.FailWith("CreateAccount", &appcharge.RefusedError{Reasons: []string{"O CPF/CNPJ informado já possui uma conta no Asaas"}, DocumentTaken: true})
	rec := f.asOwner("POST", accountPath, payOpenBody)
	var p respond.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 422 || p.Code != respond.CodeDocumentHasAccount ||
		p.Title != "Este CPF ou CNPJ já tem uma conta no Asaas. O Asaas não abre outra conta para o mesmo documento. Fale com o suporte do Encomendo para receber por ela de novo." {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
}
