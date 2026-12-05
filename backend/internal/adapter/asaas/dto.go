package asaas

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// The shapes of Asaas's answers, reduced to the fields Encomendo reads.
// Unknown fields are ignored on purpose: Asaas adds fields over time.

// flexInt reads a number Asaas sometimes writes as a string ("1").
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	text := strings.Trim(string(b), `"`)
	if text == "" || text == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		return ErrBadNumber
	}
	*f = flexInt(n)
	return nil
}

type paymentDTO struct {
	ID                string      `json:"id"`
	Customer          string      `json:"customer"`
	Installment       string      `json:"installment"`
	Subscription      string      `json:"subscription"`
	InstallmentNumber flexInt     `json:"installmentNumber"`
	Value             money       `json:"value"`
	NetValue          money       `json:"netValue"`
	BillingType       string      `json:"billingType"`
	Status            string      `json:"status"`
	DueDate           string      `json:"dueDate"`
	PaymentDate       string      `json:"paymentDate"`
	ClientPaymentDate string      `json:"clientPaymentDate"`
	ConfirmedDate     string      `json:"confirmedDate"`
	ExternalReference string      `json:"externalReference"`
	InvoiceURL        string      `json:"invoiceUrl"`
	Deleted           bool        `json:"deleted"`
	Split             []splitDTO  `json:"split"`
	Refunds           []refundDTO `json:"refunds"`
	Chargeback        *struct {
		Status string `json:"status"`
	} `json:"chargeback"`
}

type splitDTO struct {
	ID              string `json:"id"`
	WalletID        string `json:"walletId"`
	FixedValue      money  `json:"fixedValue"`
	TotalFixedValue money  `json:"totalFixedValue"`
	TotalValue      money  `json:"totalValue"`
	Status          string `json:"status"`
}

type refundDTO struct {
	DateCreated    string `json:"dateCreated"`
	EffectiveDate  string `json:"effectiveDate"`
	Status         string `json:"status"`
	Value          money  `json:"value"`
	RefundedSplits []struct {
		ID    string `json:"id"`
		Value money  `json:"value"`
		Done  bool   `json:"done"`
	} `json:"refundedSplits"`
}

type listDTO struct {
	HasMore bool         `json:"hasMore"`
	Data    []paymentDTO `json:"data"`
}

// toPayment converts one Asaas payment, in the app layer's words.
func (d paymentDTO) toPayment() (charge.ProviderPayment, error) {
	p := charge.ProviderPayment{
		ID: d.ID, InstallmentID: d.Installment, InstallmentNumber: int(d.InstallmentNumber),
		CustomerID: d.Customer, RawStatus: d.Status, Status: statusFor(d.Status), Method: methodFor(d.BillingType),
		AmountCents: d.Value.cents, NetCents: d.NetValue.cents,
		ExternalReference: d.ExternalReference, InvoiceURL: d.InvoiceURL, Deleted: d.Deleted,
	}
	if d.Deleted {
		p.Status = charge.StatusDeleted
	}
	if d.Chargeback != nil {
		p.Chargeback = d.Chargeback.Status
	}
	var err error
	if p.DueDate, err = parseTime(d.DueDate); err != nil {
		return p, err
	}
	for _, text := range []string{d.PaymentDate, d.ClientPaymentDate, d.ConfirmedDate} {
		if text == "" {
			continue
		}
		if p.PaidAt, err = parseTime(text); err != nil {
			return p, err
		}
		break
	}
	for _, s := range d.Split {
		amount := s.TotalValue.cents
		if amount == 0 {
			amount = s.TotalFixedValue.cents
		}
		if amount == 0 {
			amount = s.FixedValue.cents
		}
		p.Splits = append(p.Splits, charge.ProviderSplit{ID: s.ID, WalletID: s.WalletID, AmountCents: amount, Status: s.Status})
	}
	for _, r := range d.Refunds {
		ref := charge.ProviderRefund{AmountCents: r.Value.cents, Done: r.Status == "DONE"}
		if ref.At, err = parseTime(firstOf(r.EffectiveDate, r.DateCreated)); err != nil {
			return p, err
		}
		for _, rs := range r.RefundedSplits {
			ref.Splits = append(ref.Splits, charge.SplitRefund{SplitID: rs.ID, AmountCents: rs.Value.cents})
		}
		p.Refunds = append(p.Refunds, ref)
	}
	return p, nil
}

func firstOf(texts ...string) string {
	for _, t := range texts {
		if t != "" {
			return t
		}
	}
	return ""
}

// statusFor maps Asaas's payment status (docs item 6).
func statusFor(raw string) charge.PaymentStatus {
	switch raw {
	case "PENDING", "AWAITING_RISK_ANALYSIS":
		return charge.StatusPending
	case "CONFIRMED":
		return charge.StatusConfirmed
	case "RECEIVED", "RECEIVED_IN_CASH":
		return charge.StatusReceived
	case "OVERDUE":
		return charge.StatusOverdue
	case "REFUND_REQUESTED", "REFUND_IN_PROGRESS":
		return charge.StatusRefundInProgress
	case "REFUNDED":
		return charge.StatusRefunded
	case "CHARGEBACK_REQUESTED":
		return charge.StatusChargebackRequested
	case "CHARGEBACK_DISPUTE":
		return charge.StatusChargebackDispute
	case "AWAITING_CHARGEBACK_REVERSAL":
		return charge.StatusAwaitingChargebackReversal
	}
	return charge.StatusOther
}

// methodFor maps billingType once the payer has chosen: UNDEFINED means not
// yet.
func methodFor(billing string) charge.Method {
	switch billing {
	case "PIX":
		return charge.MethodPix
	case "CREDIT_CARD", "DEBIT_CARD":
		return charge.MethodCard
	}
	return ""
}

// Requests.

type webhookRequest struct {
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Email       string   `json:"email"`
	Enabled     bool     `json:"enabled"`
	Interrupted bool     `json:"interrupted"`
	APIVersion  int      `json:"apiVersion"`
	AuthToken   string   `json:"authToken"`
	SendType    string   `json:"sendType"`
	Events      []string `json:"events"`
}

type accountRequest struct {
	Name        string           `json:"name"`
	Email       string           `json:"email"`
	CPFCNPJ     string           `json:"cpfCnpj"`
	BirthDate   string           `json:"birthDate,omitempty"`
	CompanyType string           `json:"companyType,omitempty"`
	Phone       string           `json:"phone,omitempty"`
	MobilePhone string           `json:"mobilePhone"`
	IncomeValue json.Number      `json:"incomeValue"`
	Address     string           `json:"address"`
	AddressNum  string           `json:"addressNumber"`
	Complement  string           `json:"complement,omitempty"`
	Province    string           `json:"province"`
	PostalCode  string           `json:"postalCode"`
	Site        string           `json:"site,omitempty"`
	Webhooks    []webhookRequest `json:"webhooks"`
}

type accountResponse struct {
	ID          string `json:"id"`
	WalletID    string `json:"walletId"`
	APIKey      string `json:"apiKey"`
	AccessToken *struct {
		APIKey string `json:"apiKey"`
	} `json:"accessToken"`
}

type customerRequest struct {
	Name    string `json:"name"`
	CPFCNPJ string `json:"cpfCnpj"`
	Email   string `json:"email,omitempty"`
}

type splitRequest struct {
	WalletID        string      `json:"walletId"`
	FixedValue      json.Number `json:"fixedValue,omitempty"`
	TotalFixedValue json.Number `json:"totalFixedValue,omitempty"`
	Description     string      `json:"description,omitempty"`
}

type callbackRequest struct {
	SuccessURL   string `json:"successUrl"`
	AutoRedirect bool   `json:"autoRedirect"`
}

type paymentRequest struct {
	Customer          string           `json:"customer"`
	BillingType       string           `json:"billingType"`
	Value             json.Number      `json:"value,omitempty"`
	InstallmentCount  int              `json:"installmentCount,omitempty"`
	TotalValue        json.Number      `json:"totalValue,omitempty"`
	DueDate           string           `json:"dueDate"`
	Description       string           `json:"description,omitempty"`
	ExternalReference string           `json:"externalReference,omitempty"`
	Callback          *callbackRequest `json:"callback,omitempty"`
	Split             []splitRequest   `json:"split"`
}

type refundRequest struct {
	Value        json.Number         `json:"value,omitempty"`
	Description  string              `json:"description,omitempty"`
	SplitRefunds []splitRefundEntity `json:"splitRefunds,omitempty"`
}

type splitRefundEntity struct {
	ID    string      `json:"id"`
	Value json.Number `json:"value"`
}
