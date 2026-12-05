package dto_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// The terms the Dono accepts in Plano are the payment terms of Pagamento, at
// the same version (ADR 0049 C18): "Li e aceito os Termos de uso e os
// Termos do pagamento online (versão {v})". The two app packages may not
// import each other, so this adapter, which maps both, keeps them equal.
func TestTerms_PlanoAndPagamentoAskForTheSameVersion(t *testing.T) {
	t.Parallel()
	if appbilling.TermsVersion != appcharge.TermsVersion {
		t.Fatalf("billing asks for terms version %d, Pagamento for %d", appbilling.TermsVersion, appcharge.TermsVersion)
	}
	label, ok := appcharge.TermsLabel(appbilling.TermsVersion)
	if !ok || label != "2026-12-05" {
		t.Errorf("label of version %d = %q, %v; want the date of docs/legal/termos-pagamento-asaas.md", appbilling.TermsVersion, label, ok)
	}
}

// An owner who accepted version 1 is asked again and keeps receiving: the
// account view says so with the current version's label.
func TestPaymentAccount_AnOlderAcceptanceAsksAgain(t *testing.T) {
	t.Parallel()
	got := dto.NewPaymentAccount(appcharge.AccountView{
		Exists: true, Approved: true, TermsAccepted: 1, TermsCurrent: appcharge.TermsVersion, NeedsTerms: true,
	})
	if !got.NeedsTerms || got.TermsAccepted != 1 || got.TermsCurrent != 2 || got.TermsLabel != "2026-12-05" || !got.Approved {
		t.Errorf("account = %+v", got)
	}
}
