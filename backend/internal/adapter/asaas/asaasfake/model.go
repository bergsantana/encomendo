package asaasfake

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"
)

type webhook struct {
	url, token string
	events     []string
	enabled    bool
}

type account struct {
	id, walletID, apiKey string
	name, email, site    string
	cpf                  string
	// general is Asaas's general status; the other three follow it.
	general      string
	webhook      webhook
	anticipation bool
	keyDisabled  bool
	customers    map[string]customer
	// hooks are the webhooks of the parent account, which registers them
	// through /webhooks; a subaccount has its one webhook set when it is
	// opened.
	hooks []hookEntry
}

// hookEntry is a webhook registered on the parent account.
type hookEntry struct {
	id, name, email string
	webhook
}

type customer struct {
	name, cpf, email, externalReference string
	notificationDisabled                bool
}

type split struct {
	id, walletID string
	amount       int64 // what this payment's split pays
	status       string
	refunded     int64
}

type refund struct {
	at     time.Time
	amount int64
	splits []splitRefund
}

type splitRefund struct {
	id     string
	amount int64
}

type payment struct {
	id, accountID, customerID string
	billingType               string
	value                     int64
	dueDate                   time.Time
	status                    string
	installmentID             string
	installmentNumber         int
	installmentCount          int
	subscriptionID            string
	externalReference         string
	description               string
	successURL                string
	splits                    []split
	refunds                   []refund
	chargeback                string
	paidAt                    time.Time
	deleted                   bool
	created                   time.Time
}

func (p *payment) refunded() int64 {
	var sum int64
	for _, r := range p.refunds {
		sum += r.amount
	}
	return sum
}

func (p *payment) paid() bool { return p.status == "CONFIRMED" || p.status == "RECEIVED" }

// decimal writes cents the way Asaas does, as a JSON number with no
// trailing zeros (189.9, 100): the adapter must read both.
func decimal(cents int64) json.RawMessage {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	s := fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return json.RawMessage(s)
}

// centsOf reads a JSON number as cents with big.Rat, rounding half up.
func centsOf(n json.Number) (int64, bool) {
	if n == "" {
		return 0, true
	}
	r, ok := new(big.Rat).SetString(string(n))
	if !ok || len(n) > 40 || r.Sign() < 0 {
		return 0, false
	}
	r.Mul(r, big.NewRat(100, 1))
	r.Add(r, big.NewRat(1, 2))
	q := new(big.Int).Div(r.Num(), r.Denom()) // floor of a non-negative value
	if !q.IsInt64() {
		return 0, false
	}
	return q.Int64(), true
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

func ptr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func dateOnly(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.In(zone).Format("2006-01-02")
}

// fee is the fake's Asaas fee on a payment, for netValue: Pix R$ 0,99, card
// 2,99% plus R$ 0,49 (the public rates).
func fee(p *payment) int64 {
	if p.billingType == "PIX" || p.billingType == "UNDEFINED" || p.billingType == "BOLETO" {
		return 99
	}
	return (p.value*299+5000)/10000 + 49
}

// paymentJSON renders a payment as GET /v3/payments/{id} does.
func (s *Server) paymentJSON(p *payment, base string) map[string]any {
	splits := make([]map[string]any, 0, len(p.splits))
	for _, sp := range p.splits {
		splits = append(splits, map[string]any{
			"id": sp.id, "walletId": sp.walletID, "fixedValue": decimal(sp.amount), "percentualValue": nil,
			"totalValue": decimal(sp.amount), "status": sp.status, "cancellationReason": nil, "externalReference": nil, "description": nil,
		})
	}
	refunds := make([]map[string]any, 0, len(p.refunds))
	for _, r := range p.refunds {
		rs := make([]map[string]any, 0, len(r.splits))
		for _, x := range r.splits {
			rs = append(rs, map[string]any{"id": x.id, "value": decimal(x.amount), "done": true})
		}
		at := r.at.In(zone).Format("2006-01-02 15:04:05")
		refunds = append(refunds, map[string]any{
			"dateCreated": at, "status": "DONE", "value": decimal(r.amount), "endToEndIdentifier": nil,
			"description": nil, "effectiveDate": at, "transactionReceiptUrl": nil, "refundedSplits": rs,
		})
	}
	var installmentNumber any
	if p.installmentID != "" {
		installmentNumber = p.installmentNumber
	}
	out := map[string]any{
		"object": "payment", "id": p.id, "dateCreated": dateOnly(p.created),
		"customer": p.customerID, "subscription": ptr(p.subscriptionID), "installment": ptr(p.installmentID), "paymentLink": nil,
		"value": decimal(p.value), "netValue": decimal(p.value - fee(p)), "originalValue": nil, "interestValue": nil,
		"description": ptr(p.description), "billingType": p.billingType, "canBePaidAfterDueDate": true,
		"status": p.status, "dueDate": dateOnly(p.dueDate), "originalDueDate": dateOnly(p.dueDate),
		"paymentDate": dateOnly(p.paidAt), "clientPaymentDate": dateOnly(p.paidAt), "confirmedDate": dateOnly(p.paidAt),
		"installmentNumber": installmentNumber, "invoiceUrl": base + "/i/" + p.id,
		"externalReference": ptr(p.externalReference), "deleted": p.deleted, "anticipated": false, "anticipable": false,
		"split": splits, "refunds": refunds, "chargeback": nil,
	}
	if len(refunds) == 0 {
		out["refunds"] = nil
	}
	if p.chargeback != "" {
		out["chargeback"] = map[string]any{"status": p.chargeback, "reason": "PROCESS_ERROR"}
	}
	return out
}

func httpDeliver(ctx context.Context, url, token string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("asaas-access-token", token)
	req.Header.Set("User-Agent", "Asaas_Sandbox/3.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }() // the answer is only a status
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("webhook answered HTTP %d", resp.StatusCode)
	}
	return nil
}
