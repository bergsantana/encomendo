package chargeports

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// Harness is one fresh provider under test.
type Harness struct {
	Provider charge.Provider
	// WalletID is Encomendo's wallet, the receiver of the Taxa do Encomendo.
	WalletID string
	// Now is the day the provider believes it is, the due date of every
	// payment.
	Now time.Time
	// Approve makes the account that CreateAccount returned approved, on the
	// provider's side.
	Approve func(t *testing.T, account charge.CreatedAccount)
	// Pay makes the provider receive the money of a payment, and of its
	// installment when it has one.
	Pay func(t *testing.T, paymentID string)
	// FeesAvailable and AnticipationAvailable say whether the provider
	// answers those optional endpoints; when not, the suite expects
	// charge.ErrUnsupported.
	FeesAvailable, AnticipationAvailable bool
}

// The amounts the suite uses. The fixtures of adapter/asaas carry the same
// numbers, so a canned provider and the fake answer alike.
const (
	PixCents      = 18990 // R$ 189,90, with a fee of R$ 1,90
	PixFeeCents   = 190
	CardCents     = 20000 // R$ 200,00 in 12x, with a fee of R$ 2,00
	CardFeeCents  = 200
	TooLowCents   = 200 // below any provider's minimum
	Installments  = 12
	storeCPF      = "52998224725"
	payerCPF      = "24971563792"
	suiteTracking = "https://motopecas.encomendo.com.br/minhas-encomendas/P-0231"
)

// RunProviderContract runs every case of the Provider contract; fresh makes
// a new Harness for each.
func RunProviderContract(t *testing.T, fresh func(t *testing.T) Harness) {
	t.Helper()
	cases := map[string]func(*testing.T, Harness){
		"account opens, shows no secret, and is approved later":  accountLifecycle,
		"account fees are read or unsupported":                   accountFees,
		"anticipation is read and set or unsupported":            anticipation,
		"a customer needs a document":                            customerNeedsDocument,
		"a pix payment, its code, read back and paid":            pixPayment,
		"a card payment in full":                                 cardInFull,
		"a card in 12 installments, read, listed and paid":       cardInstallments,
		"cancel a payment and an installment":                    cancels,
		"refund a payment in full":                               refundFull,
		"refund a payment in part and give back part of the fee": refundPartial,
		"refund an installment":                                  refundInstallment,
		"a refusal keeps the provider's reason":                  refusal,
		"an unknown payment is not found":                        notFound,
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if r := recover(); r != nil {
					f, ok := r.(failed)
					if !ok {
						panic(r)
					}
					t.Fatalf("unexpected error: %v", f.err)
				}
			}()
			run(t, fresh(t))
		})
	}
}

// failed carries an unexpected error out of a case: must panics with it and
// the case's runner turns it into t.Fatalf, so a case reads straight down.
type failed struct{ err error }

func must[T any](v T, err error) T {
	if err != nil {
		panic(failed{err})
	}
	return v
}

func openAccount(t *testing.T, h Harness) (charge.CreatedAccount, charge.Secret) {
	t.Helper()
	acc := must(h.Provider.CreateAccount(t.Context(), charge.AccountInput{
		Name: "Moto Peças do Zé", Email: "ze@motopecas.com.br", CPFCNPJ: charge.NewSecret(storeCPF),
		MobilePhone: "11993367861", IncomeCents: 2500000, Street: "Av. Rolf Wiest", Number: "277", District: "Bom Retiro",
		PostalCode: "89223005", Site: "https://motopecas.encomendo.com.br",
		WebhookURL: "https://api.encomendo.com.br/api/v1/webhooks/asaas/ref", WebhookToken: charge.NewSecret("webhook-token-0123456789abcdef-0123456789"),
		WebhookEmail: "ops@encomendo.com.br",
	}))
	return acc, acc.APIKey
}

func customer(t *testing.T, h Harness, key charge.Secret) string {
	t.Helper()
	return must(h.Provider.CreateCustomer(t.Context(), key, charge.CustomerInput{
		Name: "Marcelo Almeida", CPFCNPJ: charge.NewSecret(payerCPF), Email: "marcelo@example.com",
	}))
}

func paymentInput(customerID string, m charge.Method, cents, fee int64, n int) charge.PaymentInput {
	return charge.PaymentInput{
		CustomerID: customerID, Method: m, AmountCents: cents, Installments: n,
		Description: "Pedido P-0231", ExternalReference: "order:3f2a",
		Split:      charge.Split{WalletID: "7f1e1a62-8c3a-4a56-9c10-0a1b2c3d4e5f", FeeCents: fee, Description: "Taxa do Encomendo"},
		SuccessURL: suiteTracking,
	}
}

func accountLifecycle(t *testing.T, h Harness) {
	acc, key := openAccount(t, h)
	if acc.ProviderAccountID == "" || acc.WalletID == "" || key.IsZero() {
		t.Fatalf("CreateAccount = %+v, want an id, a wallet and a key", acc)
	}
	for _, shown := range []string{fmt.Sprint(acc), fmt.Sprintf("%+v %#v", acc, acc), fmt.Sprint(key)} {
		if strings.Contains(shown, key.Reveal()) {
			t.Fatalf("printing the account shows its key: %s", shown)
		}
	}
	before := must(h.Provider.AccountStatus(t.Context(), key))
	if before.State != charge.AccountAwaitingDocuments && before.State != charge.AccountUnderReview {
		t.Errorf("a new account is %q, want awaiting_documents or under_review", before.State)
	}
	h.Approve(t, acc)
	after := must(h.Provider.AccountStatus(t.Context(), key))
	if after.State != charge.AccountApproved || after.General != "APPROVED" {
		t.Errorf("after approval the account is %+v, want approved", after)
	}
}

func accountFees(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	fees, err := h.Provider.AccountFees(t.Context(), key)
	if !h.FeesAvailable {
		if !errors.Is(err, charge.ErrUnsupported) {
			t.Fatalf("AccountFees = %+v, %v; want ErrUnsupported", fees, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("AccountFees: %v", err)
	}
	if fees.CardFixedCents <= 0 || fees.CardOneBP <= 0 || fees.CardUpToSixBP < fees.CardOneBP || fees.CardUpToTwelveBP < fees.CardUpToSixBP {
		t.Errorf("AccountFees = %+v, want a fixed fee and rates that do not fall with the installments", fees)
	}
}

func anticipation(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	on, err := h.Provider.Anticipation(t.Context(), key)
	if !h.AnticipationAvailable {
		if !errors.Is(err, charge.ErrUnsupported) {
			t.Fatalf("Anticipation = %v, %v; want ErrUnsupported", on, err)
		}
		if _, err := h.Provider.SetAnticipation(t.Context(), key, true); !errors.Is(err, charge.ErrUnsupported) {
			t.Fatalf("SetAnticipation error = %v, want ErrUnsupported", err)
		}
		return
	}
	if err != nil || on {
		t.Fatalf("Anticipation = %v, %v; want off", on, err)
	}
	if got := must(h.Provider.SetAnticipation(t.Context(), key, true)); !got {
		t.Error("SetAnticipation(true) reports off")
	}
	if got := must(h.Provider.Anticipation(t.Context(), key)); !got {
		t.Error("Anticipation after setting it on reports off")
	}
}

func customerNeedsDocument(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	_, err := h.Provider.CreateCustomer(t.Context(), key, charge.CustomerInput{Name: "Sem CPF"})
	if !errors.Is(err, charge.ErrProviderRefused) {
		t.Fatalf("CreateCustomer without a CPF = %v, want ErrProviderRefused", err)
	}
	if id := customer(t, h, key); id == "" {
		t.Error("CreateCustomer returned no id")
	}
}

func pixPayment(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	cus := customer(t, h, key)
	p := must(h.Provider.CreatePayment(t.Context(), key, paymentInput(cus, charge.MethodPix, PixCents, PixFeeCents, 1)))
	if p.ID == "" || p.Status != charge.StatusPending || p.AmountCents != PixCents || p.InstallmentID != "" {
		t.Fatalf("CreatePayment = %+v, want a pending single payment of %d", p, PixCents)
	}
	if p.Method != charge.MethodPix || p.ExternalReference != "order:3f2a" || p.InvoiceURL == "" || p.ReturnDropped {
		t.Errorf("CreatePayment = %+v, want a pix payment with its reference and invoice, return kept", p)
	}
	if len(p.Splits) != 1 || p.Splits[0].AmountCents != PixFeeCents || p.Splits[0].ID == "" {
		t.Errorf("splits = %+v, want one of %d cents", p.Splits, PixFeeCents)
	}
	if !sameDay(p.DueDate, h.Now) {
		t.Errorf("DueDate = %v, want the day of %v", p.DueDate, h.Now)
	}

	code := must(h.Provider.PixCode(t.Context(), key, p.ID))
	png := must(base64.StdEncoding.DecodeString(code.ImagePNGBase64))
	if code.Payload == "" || len(png) < 8 || string(png[1:4]) != "PNG" || !code.ExpiresAt.After(h.Now) {
		t.Errorf("PixCode = payload %q, %d image bytes, expires %v; want a payload, a PNG and a future expiry", code.Payload, len(png), code.ExpiresAt)
	}

	if back := must(h.Provider.GetPayment(t.Context(), key, p.ID)); back.ID != p.ID || back.Status.IsPaid() {
		t.Errorf("GetPayment before paying = %+v", back)
	}
	h.Pay(t, p.ID)
	paid := must(h.Provider.GetPayment(t.Context(), key, p.ID))
	if paid.Status != charge.StatusReceived || !paid.Status.IsPaid() || paid.PaidAt.IsZero() {
		t.Errorf("GetPayment after paying = %+v, want received with a paid date", paid)
	}
}

func cardInFull(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	cus := customer(t, h, key)
	p := must(h.Provider.CreatePayment(t.Context(), key, paymentInput(cus, charge.MethodCard, PixCents, PixFeeCents, 1)))
	if p.InstallmentID != "" || p.AmountCents != PixCents || p.Method != charge.MethodCard || p.InvoiceURL == "" {
		t.Fatalf("CreatePayment card 1x = %+v", p)
	}
	h.Pay(t, p.ID)
	if got := must(h.Provider.GetPayment(t.Context(), key, p.ID)); got.Status != charge.StatusConfirmed || !got.Status.IsPaid() {
		t.Errorf("a paid card is %+v, want confirmed", got)
	}
}

func cardInstallments(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	cus := customer(t, h, key)
	first := must(h.Provider.CreatePayment(t.Context(), key, paymentInput(cus, charge.MethodCard, CardCents, CardFeeCents, Installments)))
	if first.InstallmentID == "" || first.InstallmentNumber != 1 {
		t.Fatalf("first payment = %+v, want installment 1 of an installment", first)
	}
	all := must(h.Provider.ListInstallmentPayments(t.Context(), key, first.InstallmentID))
	if len(all) != Installments {
		t.Fatalf("ListInstallmentPayments = %d payments, want %d", len(all), Installments)
	}
	var total, fee int64
	for i, p := range all {
		total += p.AmountCents
		for _, s := range p.Splits {
			fee += s.AmountCents
		}
		if p.InstallmentNumber != i+1 || p.InstallmentID != first.InstallmentID || p.Status != charge.StatusPending {
			t.Errorf("payment %d = %+v, want installment number %d, pending", i, p, i+1)
		}
	}
	if total != CardCents || fee != CardFeeCents {
		t.Errorf("the installments add up to %d with a fee of %d, want %d and %d", total, fee, CardCents, CardFeeCents)
	}
	h.Pay(t, first.ID)
	for _, p := range must(h.Provider.ListInstallmentPayments(t.Context(), key, first.InstallmentID)) {
		if !p.Status.IsPaid() {
			t.Errorf("installment %d is %q after paying the card, want paid", p.InstallmentNumber, p.Status)
		}
	}
}

func cancels(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	cus := customer(t, h, key)
	pix := must(h.Provider.CreatePayment(t.Context(), key, paymentInput(cus, charge.MethodPix, PixCents, PixFeeCents, 1)))
	if err := h.Provider.CancelPayment(t.Context(), key, pix.ID); err != nil {
		t.Fatalf("CancelPayment: %v", err)
	}
	if got := must(h.Provider.GetPayment(t.Context(), key, pix.ID)); !got.Deleted || got.Status != charge.StatusDeleted {
		t.Errorf("a cancelled payment reads %+v, want deleted", got)
	}
	first := must(h.Provider.CreatePayment(t.Context(), key, paymentInput(cus, charge.MethodCard, CardCents, CardFeeCents, Installments)))
	if err := h.Provider.CancelInstallment(t.Context(), key, first.InstallmentID); err != nil {
		t.Fatalf("CancelInstallment: %v", err)
	}
	for _, p := range must(h.Provider.ListInstallmentPayments(t.Context(), key, first.InstallmentID)) {
		if !p.Deleted {
			t.Errorf("installment %d is not deleted after CancelInstallment", p.InstallmentNumber)
		}
	}
}

func paidPix(t *testing.T, h Harness) (charge.Secret, charge.ProviderPayment) {
	t.Helper()
	_, key := openAccount(t, h)
	cus := customer(t, h, key)
	p := must(h.Provider.CreatePayment(t.Context(), key, paymentInput(cus, charge.MethodPix, PixCents, PixFeeCents, 1)))
	h.Pay(t, p.ID)
	return key, must(h.Provider.GetPayment(t.Context(), key, p.ID))
}

func refundFull(t *testing.T, h Harness) {
	key, p := paidPix(t, h)
	got := must(h.Provider.RefundPayment(t.Context(), key, p.ID, charge.RefundInput{Description: "Pedido cancelado"}))
	if got.Status != charge.StatusRefunded || got.RefundedCents() != PixCents {
		t.Errorf("full refund = status %q, refunded %d; want refunded, %d", got.Status, got.RefundedCents(), PixCents)
	}
	var feeBack int64
	for _, r := range got.Refunds {
		for _, s := range r.Splits {
			feeBack += s.AmountCents
		}
	}
	if feeBack != PixFeeCents {
		t.Errorf("a full refund gave back %d of the fee, want %d", feeBack, PixFeeCents)
	}
}

func refundPartial(t *testing.T, h Harness) {
	key, p := paidPix(t, h)
	half, feeHalf := int64(PixCents/2), int64(PixFeeCents/2)
	got := must(h.Provider.RefundPayment(t.Context(), key, p.ID, charge.RefundInput{
		AmountCents: half, SplitRefunds: []charge.SplitRefund{{SplitID: p.Splits[0].ID, AmountCents: feeHalf}},
	}))
	if !got.Status.IsPaid() || got.RefundedCents() != half {
		t.Errorf("partial refund = status %q, refunded %d; want still paid and %d refunded", got.Status, got.RefundedCents(), half)
	}
	if len(got.Refunds) != 1 || len(got.Refunds[0].Splits) != 1 || got.Refunds[0].Splits[0].AmountCents != feeHalf {
		t.Errorf("refunds = %+v, want one that gave back %d of the fee", got.Refunds, feeHalf)
	}
	more := must(h.Provider.RefundPayment(t.Context(), key, p.ID, charge.RefundInput{}))
	if more.RefundedCents() != PixCents || more.Status != charge.StatusRefunded {
		t.Errorf("refunding the rest = %d refunded, status %q; want %d and refunded", more.RefundedCents(), more.Status, PixCents)
	}
}

func refundInstallment(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	cus := customer(t, h, key)
	first := must(h.Provider.CreatePayment(t.Context(), key, paymentInput(cus, charge.MethodCard, CardCents, CardFeeCents, Installments)))
	h.Pay(t, first.ID)
	if err := h.Provider.RefundInstallment(t.Context(), key, first.InstallmentID, charge.RefundInput{}); err != nil {
		t.Fatalf("RefundInstallment: %v", err)
	}
	var refunded int64
	for _, p := range must(h.Provider.ListInstallmentPayments(t.Context(), key, first.InstallmentID)) {
		refunded += p.RefundedCents()
	}
	if refunded != CardCents {
		t.Errorf("the installment shows %d refunded, want %d", refunded, CardCents)
	}
}

func refusal(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	cus := customer(t, h, key)
	_, err := h.Provider.CreatePayment(t.Context(), key, paymentInput(cus, charge.MethodPix, TooLowCents, 0, 1))
	var refused *charge.RefusedError
	if !errors.Is(err, charge.ErrProviderRefused) || !errors.As(err, &refused) || len(refused.Reasons) == 0 {
		t.Fatalf("CreatePayment below the minimum = %v, want a refusal with its reasons", err)
	}
	if !strings.HasPrefix(refused.Message(), "O Asaas recusou estes dados: ") || !strings.Contains(strings.ToLower(refused.Message()), "valor") {
		t.Errorf("Message() = %q, want the provider's reason about the value", refused.Message())
	}
	for _, secret := range []string{key.Reveal(), payerCPF, storeCPF} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the error shows a secret: %v", err)
		}
	}
}

func notFound(t *testing.T, h Harness) {
	_, key := openAccount(t, h)
	if _, err := h.Provider.GetPayment(t.Context(), key, "pay_does_not_exist"); !errors.Is(err, charge.ErrNotFound) {
		t.Errorf("GetPayment of an unknown id = %v, want ErrNotFound", err)
	}
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
