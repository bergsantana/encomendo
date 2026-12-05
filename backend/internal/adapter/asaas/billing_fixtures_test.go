package asaas_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

const (
	billingHookToken = "billing-webhook-token-0123456789-abcdef"
	noSuchBilling    = `{"errors":[{"code":"not_found","description":"Recurso não encontrado."}]}`
)

// bpay is one payment of the billing fixture server, with what happened to
// it.
type bpay struct {
	id, ref, instID, subID, desc string
	customer                     string
	cents                        int64
	due, billingType             string
	num                          int
	method                       billing.Method
	overdue, deleted, refunded   bool
	chargeback                   string // "", "open" or "lost"
}

// hookReg is a webhook the fixture server was asked to register.
type hookReg struct {
	URL, Token string
	Events     []string
}

// bsub is the one subscription of the fixture server.
type bsub struct {
	exists, deleted bool
	ref, customer   string
	cents           int64
	cycle, due, dsc string
}

// billingFixtures serves the canned answers of testdata/billing_*.json,
// which copy the shapes of Asaas's documentation, with the fields the
// requests set (ids, references, amounts, dates) and what has happened to
// each payment patched in. It is a record of requests and a small state
// machine, not a second fake: the fake is asaasfake.
type billingFixtures struct {
	t   testing.TB
	srv *httptest.Server

	mu        sync.Mutex
	requests  []recorded
	seq       int
	customers map[string]bool
	sub       bsub
	pays      []*bpay
	hooks     []hookReg
	noFees    bool
	// down answers every call with this status when set.
	down int
}

func newBillingFixtures(t testing.TB) *billingFixtures {
	f := &billingFixtures{t: t, customers: map[string]bool{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *billingFixtures) billing(t testing.TB, mutate ...func(*asaas.Config)) *asaas.Billing {
	t.Helper()
	cfg := asaas.Config{
		BaseURL: f.srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey), Now: func() time.Time { return testNow },
		RetryDelay: func(int) time.Duration { return 0 },
	}
	for _, m := range mutate {
		m(&cfg)
	}
	c, err := asaas.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := asaas.NewBilling(c, asaas.BillingConfig{WebhookToken: charge.NewSecret(billingHookToken)})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *billingFixtures) last(method, path string) recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.requests) - 1; i >= 0; i-- {
		if f.requests[i].Method == method && f.requests[i].Path == path {
			return f.requests[i]
		}
	}
	f.t.Fatalf("no %s %s request was made; saw %d requests", method, path, len(f.requests))
	return recorded{}
}

func (f *billingFixtures) count(method, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}

func (f *billingFixtures) next(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s%012d", prefix, f.seq)
}

func (f *billingFixtures) find(id string) *bpay {
	for _, p := range f.pays {
		if p.id == id {
			return p
		}
	}
	return nil
}

func (f *billingFixtures) group(p *bpay) []*bpay {
	if p.instID == "" {
		return []*bpay{p}
	}
	var out []*bpay
	for _, q := range f.pays {
		if q.instID == p.instID {
			out = append(out, q)
		}
	}
	return out
}

// The harness's levers: what the provider does without the adapter's help.

func (f *billingFixtures) generate(t testing.TB) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &bpay{id: f.next("pay_sub"), subID: "sub_vgcqnnmf2l4cfbft", cents: f.sub.cents, due: f.sub.due, billingType: "UNDEFINED", desc: f.sub.dsc, customer: f.sub.customer}
	f.pays = append(f.pays, p)
	return p.id
}

func (f *billingFixtures) pay(id string, m billing.Method) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.group(f.find(id)) {
		p.method, p.overdue = m, false
	}
}

func (f *billingFixtures) setOverdue(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.find(id).overdue = true
}

func (f *billingFixtures) chargeBack(id string, lost bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.find(id).chargeback = map[bool]string{false: "open", true: "lost"}[lost]
}

func (f *billingFixtures) registered() []hookReg {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]hookReg(nil), f.hooks...)
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (f *billingFixtures) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), body})
	if f.down != 0 {
		writeJSON(w, f.down, []byte(`{"errors":[{"code":"down","description":"fora do ar"}]}`))
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v3")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch parts[0] {
	case "customers":
		f.customerRoute(w, r, parts, body)
	case "subscriptions":
		f.subscriptionRoute(w, r, parts, body)
	case "payments":
		f.paymentRoute(w, r, parts, body)
	case "installments":
		f.installmentRoute(w, r, parts)
	case "webhooks":
		f.webhookRoute(w, r, body)
	case "myAccount":
		f.feesRoute(w)
	default:
		writeJSON(w, http.StatusNotFound, []byte(noSuchBilling))
	}
}

func (f *billingFixtures) feesRoute(w http.ResponseWriter) {
	if f.noFees {
		writeJSON(w, http.StatusNotFound, []byte(noSuchBilling))
		return
	}
	writeJSON(w, http.StatusOK, fixture(f.t, "fees.json"))
}

func decimalOf(cents int64) json.Number {
	return json.Number(strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%02d", cents/100, cents%100), "0"), "."))
}

func (f *billingFixtures) patched(name string, patch func(map[string]any)) []byte {
	var m map[string]any
	if err := json.Unmarshal(fixture(f.t, name), &m); err != nil {
		f.t.Fatal(err)
	}
	patch(m)
	out, err := json.Marshal(m)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func list(items [][]byte) []byte {
	return []byte(`{"object":"list","hasMore":false,"totalCount":` + strconv.Itoa(len(items)) + `,"limit":100,"offset":0,"data":[` + string(joinJSON(items)) + `]}`)
}

func joinJSON(items [][]byte) []byte {
	return []byte(strings.Join(func() []string {
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = string(it)
		}
		return out
	}(), ","))
}

func (f *billingFixtures) customerRoute(w http.ResponseWriter, r *http.Request, parts []string, body []byte) {
	if len(parts) == 1 && r.Method == http.MethodPost {
		id := f.next("cus_")
		f.customers[id] = true
		writeJSON(w, http.StatusOK, f.patched("billing_customer.json", func(m map[string]any) { m["id"] = id }))
		return
	}
	if len(parts) == 2 && r.Method == http.MethodPut && f.customers[parts[1]] {
		var in struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(body, &in) // a bad body leaves the name as it was
		writeJSON(w, http.StatusOK, f.patched("billing_customer.json", func(m map[string]any) { m["id"], m["name"] = parts[1], in.Name }))
		return
	}
	writeJSON(w, http.StatusNotFound, []byte(noSuchBilling))
}

// Subscriptions.

func (f *billingFixtures) subJSON() []byte {
	name := "billing_subscription.json"
	if f.sub.deleted {
		name = "billing_subscription_deleted.json"
	}
	return f.patched(name, func(m map[string]any) {
		m["customer"], m["value"], m["cycle"], m["nextDueDate"] = f.sub.customer, decimalOf(f.sub.cents), f.sub.cycle, f.sub.due
		m["description"], m["externalReference"] = f.sub.dsc, f.sub.ref
	})
}

func (f *billingFixtures) subscriptionRoute(w http.ResponseWriter, r *http.Request, parts []string, body []byte) {
	var in struct {
		Customer, Cycle, NextDueDate, Description, ExternalReference string
		Value                                                        json.Number
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	_ = dec.Decode(&in) // a bad body is read as empty fields
	cents := int64(0)
	if in.Value != "" {
		cents, _ = asaas.ParseCents(in.Value)
	}
	switch {
	case len(parts) == 1 && r.Method == http.MethodPost:
		f.sub = bsub{exists: true, ref: in.ExternalReference, customer: in.Customer, cents: cents, cycle: in.Cycle, due: in.NextDueDate, dsc: in.Description}
		writeJSON(w, http.StatusOK, f.subJSON())
	case len(parts) == 1 && r.Method == http.MethodGet:
		if f.sub.exists && !f.sub.deleted && r.URL.Query().Get("externalReference") == f.sub.ref {
			writeJSON(w, http.StatusOK, list([][]byte{f.subJSON()}))
			return
		}
		writeJSON(w, http.StatusOK, fixture(f.t, "billing_subscriptions_empty.json"))
	case !f.sub.exists || parts[1] != "sub_vgcqnnmf2l4cfbft":
		writeJSON(w, http.StatusNotFound, []byte(noSuchBilling))
	case len(parts) == 3 && parts[2] == "payments":
		var items [][]byte
		for _, p := range f.pays {
			if p.subID != "" {
				items = append(items, f.payJSON(p))
			}
		}
		writeJSON(w, http.StatusOK, list(items))
	case r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, f.subJSON())
	case f.sub.deleted:
		writeJSON(w, http.StatusNotFound, []byte(noSuchBilling))
	case r.Method == http.MethodPut:
		f.sub.cents, f.sub.cycle, f.sub.due, f.sub.dsc = cents, in.Cycle, in.NextDueDate, in.Description
		writeJSON(w, http.StatusOK, f.subJSON())
	case r.Method == http.MethodDelete:
		f.sub.deleted = true
		writeJSON(w, http.StatusOK, fixture(f.t, "billing_subscription_delete.json"))
	}
}

// Payments.

func (f *billingFixtures) payJSON(p *bpay) []byte {
	name := "billing_payment_undefined_pending.json"
	if p.instID != "" {
		name = "billing_installment_pending.json"
	}
	return f.patched(name, func(m map[string]any) {
		m["id"], m["value"], m["dueDate"], m["originalDueDate"], m["billingType"] = p.id, decimalOf(p.cents), p.due, p.due, p.billingType
		m["description"], m["deleted"], m["customer"] = p.desc, p.deleted, p.customer
		m["invoiceUrl"] = "https://sandbox.asaas.com/i/" + strings.TrimPrefix(p.id, "pay_")
		if p.ref != "" {
			m["externalReference"] = p.ref
		} else {
			m["externalReference"] = nil
		}
		if p.subID != "" {
			m["subscription"] = p.subID
		}
		if p.instID != "" {
			m["installment"], m["installmentNumber"] = p.instID, p.num
		}
		f.patchState(m, p)
	})
}

// patchState sets the status, the method and the dates for what happened to
// p.
func (f *billingFixtures) patchState(m map[string]any, p *bpay) {
	paid := p.method != ""
	if paid {
		m["billingType"] = map[billing.Method]string{billing.MethodPix: "PIX", billing.MethodBoleto: "BOLETO", billing.MethodCard: "CREDIT_CARD"}[p.method]
		m["status"] = "RECEIVED"
		if p.method == billing.MethodCard {
			m["status"] = "CONFIRMED"
		}
		m["paymentDate"], m["clientPaymentDate"], m["confirmedDate"] = "2026-12-02", "2026-12-02", "2026-12-02"
	}
	switch {
	case p.chargeback == "lost":
		m["status"], m["chargeback"] = "REFUNDED", map[string]any{"status": "DISPUTE_LOST", "reason": "PROCESS_ERROR"}
	case p.chargeback == "open":
		m["status"], m["chargeback"] = "CHARGEBACK_REQUESTED", map[string]any{"status": "REQUESTED", "reason": "PROCESS_ERROR"}
	case p.refunded:
		m["status"] = "REFUNDED"
	case p.overdue && !paid:
		m["status"] = "OVERDUE"
	}
}

func (f *billingFixtures) paymentRoute(w http.ResponseWriter, r *http.Request, parts []string, body []byte) {
	switch {
	case len(parts) == 1 && r.Method == http.MethodPost:
		f.createPayment(w, body)
	case len(parts) == 1:
		ref := r.URL.Query().Get("externalReference")
		var items [][]byte
		for _, p := range f.pays {
			if p.ref == ref {
				items = append(items, f.payJSON(p))
			}
		}
		writeJSON(w, http.StatusOK, list(items))
	default:
		f.onePayment(w, r, parts)
	}
}

func (f *billingFixtures) createPayment(w http.ResponseWriter, body []byte) {
	var in struct {
		Customer, BillingType, DueDate, Description, ExternalReference string
		Value, TotalValue                                              json.Number
		InstallmentCount                                               int
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, fixture(f.t, "error_value.json"))
		return
	}
	total := cmpNumber(in.Value, in.TotalValue)
	cents, _ := asaas.ParseCents(total)
	if cents < 500 {
		writeJSON(w, http.StatusBadRequest, fixture(f.t, "error_value.json"))
		return
	}
	n := max(in.InstallmentCount, 1)
	inst := ""
	if n > 1 {
		inst = "2765d086-c7c5-5cca-898a-4262d212587d"
	}
	for i := 1; i <= n; i++ {
		each := cents / int64(n)
		if i == n {
			each = cents - cents/int64(n)*int64(n-1)
		}
		due := in.DueDate
		if i > 1 {
			due = fmt.Sprintf("2027-%02d-02", i-1)
		}
		id := f.next("pay_1_")
		if n > 1 {
			id = fmt.Sprintf("pay_1_inst%010d", i)
		}
		f.pays = append(f.pays, &bpay{id: id, ref: in.ExternalReference, instID: inst, num: i, cents: each, due: due, billingType: in.BillingType, desc: in.Description, customer: in.Customer})
	}
	writeJSON(w, http.StatusOK, f.payJSON(f.pays[len(f.pays)-n]))
}

func cmpNumber(a, b json.Number) json.Number {
	if a != "" {
		return a
	}
	return b
}

func (f *billingFixtures) onePayment(w http.ResponseWriter, r *http.Request, parts []string) {
	p := f.find(parts[1])
	if p == nil || (p.deleted && r.Method != http.MethodGet) {
		writeJSON(w, http.StatusNotFound, []byte(noSuchBilling))
		return
	}
	switch {
	case r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, f.payJSON(p))
	case r.Method == http.MethodDelete:
		if p.method != "" {
			writeJSON(w, http.StatusBadRequest, []byte(`{"errors":[{"code":"invalid_action","description":"Somente cobranças aguardando pagamento ou vencidas podem ser removidas."}]}`))
			return
		}
		p.deleted = true
		writeJSON(w, http.StatusOK, fixture(f.t, "billing_delete_payment.json"))
	case len(parts) == 3 && parts[2] == "refund":
		if p.method == "" || p.refunded {
			writeJSON(w, http.StatusBadRequest, []byte(`{"errors":[{"code":"invalid_action","description":"Somente cobranças confirmadas ou recebidas podem ser estornadas."}]}`))
			return
		}
		p.refunded = true
		writeJSON(w, http.StatusOK, f.payJSON(p))
	}
}

func (f *billingFixtures) installmentRoute(w http.ResponseWriter, r *http.Request, parts []string) {
	var group []*bpay
	for _, p := range f.pays {
		if p.instID == parts[1] {
			group = append(group, p)
		}
	}
	live := 0
	for _, p := range group {
		if !p.deleted {
			live++
		}
	}
	if live == 0 {
		writeJSON(w, http.StatusNotFound, []byte(noSuchBilling))
		return
	}
	switch {
	case r.Method == http.MethodDelete:
		removed := 0
		for _, p := range group {
			if p.method == "" && !p.deleted {
				p.deleted, removed = true, removed+1
			}
		}
		if removed == 0 {
			writeJSON(w, http.StatusBadRequest, []byte(`{"errors":[{"code":"invalid_action","description":"O parcelamento não tem cobranças que possam ser removidas."}]}`))
			return
		}
		writeJSON(w, http.StatusOK, fixture(f.t, "billing_delete_installment.json"))
	case len(parts) == 3 && parts[2] == "refund" && r.Method == http.MethodPost:
		for _, p := range group {
			if p.method == "" {
				writeJSON(w, http.StatusBadRequest, []byte(`{"errors":[{"code":"invalid_action","description":"Somente parcelamentos de cartão pagos podem ser estornados."}]}`))
				return
			}
			p.refunded = true
		}
		writeJSON(w, http.StatusOK, fixture(f.t, "billing_refund_installment.json"))
	}
}

func (f *billingFixtures) webhookRoute(w http.ResponseWriter, r *http.Request, body []byte) {
	if r.Method == http.MethodGet {
		var items [][]byte
		for _, h := range f.hooks {
			h := h
			items = append(items, f.patched("billing_webhook_created.json", func(m map[string]any) { m["url"] = h.URL }))
		}
		writeJSON(w, http.StatusOK, list(items))
		return
	}
	var in struct {
		URL       string   `json:"url"`
		AuthToken string   `json:"authToken"`
		Events    []string `json:"events"`
	}
	_ = json.Unmarshal(body, &in) // a bad body registers nothing, and the suite notices
	if len(in.AuthToken) < 32 {
		writeJSON(w, http.StatusBadRequest, fixture(f.t, "billing_error_webhook_token.json"))
		return
	}
	f.hooks = append(f.hooks, hookReg{URL: in.URL, Token: in.AuthToken, Events: in.Events})
	writeJSON(w, http.StatusOK, f.patched("billing_webhook_created.json", func(m map[string]any) { m["url"] = in.URL }))
}
