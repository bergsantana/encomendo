package dto_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestAnticipationPayerRequest_NeedsThePayer(t *testing.T) {
	t.Parallel()
	k := appshared.IdempotencyKey{Key: "k-1"}
	payer := "client"
	in, err := dto.AnticipationPayerRequest{Payer: &payer}.Input(k)
	if err != nil || in.Payer != charge.AnticipationPayerClient || in.Key != k {
		t.Errorf("input = %+v, %v", in, err)
	}
	if _, err := (dto.AnticipationPayerRequest{}).Input(k); err == nil || !strings.Contains(err.Error(), "payer") {
		t.Errorf("no payer: %v", err)
	}
}

// The account carries the store's fee rate, who pays anticipation and the
// estimate (ADR 0048 section 7); with no estimate the key is null.
func TestPaymentAccount_FeeRateAndAnticipation(t *testing.T) {
	t.Parallel()
	table, err := charge.NewAnticipationTable(200, 249)
	if err != nil {
		t.Fatal(err)
	}
	v := appcharge.AccountView{
		Exists: true, State: charge.AccountApproved, Approved: true, FeeRate: 150, AnticipationPayer: charge.AnticipationPayerClient,
		AnticipationEstimate: &appcharge.AnticipationEstimate{Rates: table, Examples: []appcharge.AnticipationExample{
			{Installments: 1, Amount: brl(t, 100000), Cost: brl(t, 2000)}, {Installments: 3, Amount: brl(t, 100000), Cost: brl(t, 4980)},
		}},
	}
	raw, err := json.Marshal(dto.NewPaymentAccount(v))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"feeBasisPoints":150`, `"anticipationPayer":"client"`, `"cardOneMonthlyBasisPoints":200`, `"cardInstallmentMonthlyBasisPoints":249`,
		`"source":"table"`, `"suspect":false`, `"installments":3`, `"cents":4980`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("account %s lacks %s", raw, want)
		}
	}
	if strings.Contains(string(raw), "suspectBasisPoints") {
		t.Errorf("a rate that is not suspect: %s", raw)
	}
	none, err := json.Marshal(dto.NewPaymentAccount(appcharge.AccountView{FeeRate: 100}))
	if err != nil || !strings.Contains(string(none), `"anticipationEstimate":null`) || strings.Contains(string(none), "anticipationPayer") {
		t.Errorf("no account: %s, %v", none, err)
	}
}

// The anticipation of an attempt is written only when the use case set it,
// which it does for the owner alone.
func TestChargeAttempt_AnticipationOnlyWhenSet(t *testing.T) {
	t.Parallel()
	est := brl(t, 4980)
	v := appcharge.OrderCharge{Attempts: []appcharge.AttemptView{
		{ID: shared.ChargeAttemptID{1}, Method: charge.MethodCard, Anticipation: &est, AnticipationEstimated: true},
		{ID: shared.ChargeAttemptID{2}, Method: charge.MethodPix},
	}}
	raw, err := json.Marshal(dto.NewOrderCharge(v))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(raw), `"anticipationCents":4980,"anticipationEstimated":true`); got != 1 {
		t.Errorf("charge %s: want the one card's anticipation", raw)
	}
	if strings.Count(string(raw), "anticipationCents") != 1 {
		t.Errorf("the Pix carries an anticipation: %s", raw)
	}
}
