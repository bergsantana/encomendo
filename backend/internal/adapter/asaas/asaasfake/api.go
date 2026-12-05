package asaasfake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (s *Server) routes() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("POST /v3/accounts", s.parentOnly(s.createAccount))
	m.HandleFunc("GET /v3/myAccount/status", s.withAccount(s.accountStatus))
	m.HandleFunc("GET /v3/anticipations/configurations", s.withAccount(s.getAnticipation))
	m.HandleFunc("PUT /v3/anticipations/configurations", s.withAccount(s.putAnticipation))
	m.HandleFunc("POST /v3/sandbox/myAccount/approve", s.withAccount(s.sandboxApprove))
	m.HandleFunc("POST /v3/sandbox/payment/{id}/confirm", s.withAccount(s.sandboxConfirm))
	// What a subaccount's key and the parent's both reach: the payments API
	// of Encomendo's own account is the same API (ADR 0049 section 10).
	m.HandleFunc("GET /v3/myAccount/fees", s.withAny(s.accountFees))
	m.HandleFunc("POST /v3/customers", s.withAny(s.createCustomer))
	m.HandleFunc("GET /v3/customers/{id}", s.withAny(s.getCustomer))
	m.HandleFunc("PUT /v3/customers/{id}", s.withAny(s.updateCustomer))
	m.HandleFunc("POST /v3/payments", s.withAny(s.createPayment))
	m.HandleFunc("GET /v3/payments", s.withAny(s.listPayments))
	m.HandleFunc("GET /v3/payments/{id}", s.withAny(s.getPayment))
	m.HandleFunc("DELETE /v3/payments/{id}", s.withAny(s.deletePayment))
	m.HandleFunc("GET /v3/payments/{id}/pixQrCode", s.withAny(s.pixQrCode))
	m.HandleFunc("POST /v3/payments/{id}/refund", s.withAny(s.refundPayment))
	m.HandleFunc("GET /v3/installments/{id}/payments", s.withAny(s.listInstallmentPayments))
	m.HandleFunc("DELETE /v3/installments/{id}/payments", s.withAny(s.deleteInstallmentPayments))
	m.HandleFunc("POST /v3/installments/{id}/refund", s.withAny(s.refundInstallment))
	s.parentRoutes(m)
	s.pages(m)
	return m
}

type handler func(w http.ResponseWriter, r *http.Request, acc *account)

func writeJSON(w http.ResponseWriter, status int, v any) {
	raw, err := marshal(v)
	if err != nil {
		http.Error(w, "fake: cannot encode answer", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw) // the client may have gone; nothing to do
}

// fail answers with Asaas's error body.
func fail(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]any{"errors": []map[string]string{{"code": code, "description": description}}})
}

// precheck applies what Asaas checks on every call: a User-Agent, and no
// body on a GET (403).
func precheck(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("User-Agent") == "" {
		fail(w, http.StatusForbidden, "invalid_user_agent", "O cabeçalho User-Agent é obrigatório.")
		return false
	}
	if r.Method == http.MethodGet && (r.ContentLength > 0 || len(r.TransferEncoding) > 0) {
		fail(w, http.StatusForbidden, "invalid_request", "Requisições GET não podem ter corpo.")
		return false
	}
	return true
}

func (s *Server) parentOnly(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !precheck(w, r) {
			return
		}
		key := r.Header.Get("access_token")
		if key == "" || (s.opts.ParentKey != "" && key != s.opts.ParentKey) {
			fail(w, http.StatusUnauthorized, "invalid_access_token", "A chave de API informada é inválida.")
			return
		}
		h(w, r, nil)
		s.flush()
	}
}

func (s *Server) withAccount(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !precheck(w, r) {
			return
		}
		s.mu.Lock()
		acc := s.byKey[r.Header.Get("access_token")]
		s.mu.Unlock()
		if acc == nil || acc.keyDisabled {
			fail(w, http.StatusUnauthorized, "invalid_access_token", "A chave de API informada é inválida.")
			return
		}
		h(w, r, acc)
		s.flush()
	}
}

// withAny serves a call made with a subaccount's key or with the parent
// key, the account being the one the key belongs to. With no Options.
// ParentKey any key no subaccount holds is the parent's.
func (s *Server) withAny(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !precheck(w, r) {
			return
		}
		key := r.Header.Get("access_token")
		s.mu.Lock()
		acc := s.byKey[key]
		if acc == nil && key != "" && (s.opts.ParentKey == "" || key == s.opts.ParentKey) {
			acc = s.parent
		}
		s.mu.Unlock()
		if acc == nil || acc.keyDisabled {
			fail(w, http.StatusUnauthorized, "invalid_access_token", "A chave de API informada é inválida.")
			return
		}
		h(w, r, acc)
		s.flush()
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err == nil {
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		err = dec.Decode(v)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid_object", "O corpo da requisição não é um JSON válido.")
		return false
	}
	return true
}

// Accounts.

type webhookIn struct {
	URL       string   `json:"url"`
	AuthToken string   `json:"authToken"`
	Events    []string `json:"events"`
	Enabled   bool     `json:"enabled"`
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request, _ *account) {
	var in struct {
		Name        string      `json:"name"`
		Email       string      `json:"email"`
		CPFCNPJ     string      `json:"cpfCnpj"`
		MobilePhone string      `json:"mobilePhone"`
		IncomeValue json.Number `json:"incomeValue"`
		PostalCode  string      `json:"postalCode"`
		Address     string      `json:"address"`
		Site        string      `json:"site"`
		Webhooks    []webhookIn `json:"webhooks"`
	}
	if !decode(w, r, &in) {
		return
	}
	for field, v := range map[string]string{"name": in.Name, "email": in.Email, "cpfCnpj": in.CPFCNPJ, "mobilePhone": in.MobilePhone, "postalCode": in.PostalCode, "address": in.Address} {
		if strings.TrimSpace(v) == "" {
			fail(w, http.StatusBadRequest, "invalid_"+field, "O campo "+field+" deve ser informado.")
			return
		}
	}
	if n := digits(in.CPFCNPJ); len(n) != 11 && len(n) != 14 {
		fail(w, http.StatusBadRequest, "invalid_cpfCnpj", "O CPF/CNPJ informado é inválido.")
		return
	}
	if digits(in.CPFCNPJ) == TakenDocument {
		fail(w, http.StatusBadRequest, "invalid_cpfCnpj", "O CPF/CNPJ informado já possui uma conta no Asaas.")
		return
	}
	s.mu.Lock()
	for _, a := range s.accounts {
		if a.email == in.Email {
			s.mu.Unlock()
			fail(w, http.StatusBadRequest, "invalid_email", "O e-mail informado já está em uso por outra conta.")
			return
		}
	}
	acc := &account{
		id: s.uuid(), walletID: s.uuid(), apiKey: randomKey(), name: in.Name, email: in.Email, site: in.Site,
		cpf: digits(in.CPFCNPJ), general: "PENDING", customers: map[string]customer{},
	}
	if len(in.Webhooks) > 0 {
		wh := in.Webhooks[0]
		acc.webhook = webhook{url: wh.URL, token: wh.AuthToken, events: wh.Events, enabled: wh.Enabled}
	}
	s.accounts[acc.id], s.byKey[acc.apiKey] = acc, acc
	out := map[string]any{
		"object": "account", "id": acc.id, "name": acc.name, "email": acc.email, "loginEmail": acc.email,
		"cpfCnpj": acc.cpf, "site": ptr(acc.site), "walletId": acc.walletID,
		"accountNumber": map[string]any{"agency": "0001", "account": "3514", "accountDigit": "3"},
	}
	if s.opts.KeyAtRoot {
		out["apiKey"] = acc.apiKey
	} else {
		out["accessToken"] = map[string]any{"id": s.uuid(), "name": "My API Access Token", "enabled": true, "apiKey": acc.apiKey}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func digits(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func statusParts(general string) (commercial, bank, documentation string) {
	return general, general, general
}

func (s *Server) accountStatus(w http.ResponseWriter, _ *http.Request, acc *account) {
	s.mu.Lock()
	g := acc.general
	s.mu.Unlock()
	c, b, d := statusParts(g)
	writeJSON(w, http.StatusOK, map[string]any{"id": acc.id, "commercialInfo": c, "bankAccountInfo": b, "documentation": d, "general": g})
}

func (s *Server) accountFees(w http.ResponseWriter, _ *http.Request, _ *account) {
	if s.opts.NoFees {
		fail(w, http.StatusNotFound, "not_found", "Recurso não encontrado.")
		return
	}
	answer := map[string]any{"payment": map[string]any{
		"bankSlip": map[string]any{"defaultValue": 3.49},
		"creditCard": map[string]any{
			"operationValue": 0.49, "oneInstallmentPercentage": 2.99, "upToSixInstallmentsPercentage": 3.49,
			"upToTwelveInstallmentsPercentage": 3.99, "upToTwentyOneInstallmentsPercentage": 4.29,
			"discountOneInstallmentPercentage": nil, "discountUpToSixInstallmentsPercentage": nil,
			"discountUpToTwelveInstallmentsPercentage": nil, "discountUpToTwentyOneInstallmentsPercentage": nil,
			"discountExpiration": nil, "daysToReceive": 32,
		},
		"pix": map[string]any{"fixedFeeValue": 0.99, "percentageFee": nil},
	}}
	if !s.opts.NoAnticipationFees {
		rates := AnticipationFees{OneBP: 249, InstallmentBP: 200}
		if s.opts.AnticipationFees != nil {
			rates = *s.opts.AnticipationFees
		}
		answer["anticipation"] = map[string]any{"creditCard": map[string]any{
			"detachedMonthlyFeeValue": float64(rates.OneBP) / 100, "installmentMonthlyFeeValue": float64(rates.InstallmentBP) / 100,
		}}
	}
	writeJSON(w, http.StatusOK, answer)
}

func (s *Server) getAnticipation(w http.ResponseWriter, _ *http.Request, acc *account) {
	if s.opts.NoAnticipation {
		fail(w, http.StatusNotFound, "not_found", "Recurso não encontrado.")
		return
	}
	s.mu.Lock()
	on := acc.anticipation
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"creditCardAutomaticEnabled": on})
}

func (s *Server) putAnticipation(w http.ResponseWriter, r *http.Request, acc *account) {
	if s.opts.NoAnticipation {
		fail(w, http.StatusNotFound, "not_found", "Recurso não encontrado.")
		return
	}
	var in struct {
		Enabled bool `json:"creditCardAutomaticEnabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	acc.anticipation = in.Enabled
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"creditCardAutomaticEnabled": in.Enabled})
}

type customerIn struct {
	Name                 string `json:"name"`
	CPFCNPJ              string `json:"cpfCnpj"`
	Email                string `json:"email"`
	ExternalReference    string `json:"externalReference"`
	NotificationDisabled bool   `json:"notificationDisabled"`
}

// checkCustomer applies what Asaas checks on a customer.
func checkCustomer(w http.ResponseWriter, in customerIn) bool {
	if strings.TrimSpace(in.Name) == "" {
		fail(w, http.StatusBadRequest, "invalid_name", "O campo name deve ser informado.")
		return false
	}
	if n := digits(in.CPFCNPJ); len(n) != 11 && len(n) != 14 {
		fail(w, http.StatusBadRequest, "invalid_cpfCnpj", "O CPF/CNPJ informado é inválido.")
		return false
	}
	return true
}

func (in customerIn) record() customer {
	return customer{
		name: in.Name, cpf: digits(in.CPFCNPJ), email: in.Email,
		externalReference: in.ExternalReference, notificationDisabled: in.NotificationDisabled,
	}
}

func customerJSON(id string, c customer) map[string]any {
	return map[string]any{
		"object": "customer", "id": id, "name": c.name, "email": ptr(c.email), "cpfCnpj": c.cpf, "deleted": false,
		"externalReference": ptr(c.externalReference), "notificationDisabled": c.notificationDisabled,
	}
}

func (s *Server) createCustomer(w http.ResponseWriter, r *http.Request, acc *account) {
	var in customerIn
	if !decode(w, r, &in) || !checkCustomer(w, in) {
		return
	}
	s.mu.Lock()
	id := s.newID("cus_")
	acc.customers[id] = in.record()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, customerJSON(id, in.record()))
}

func (s *Server) getCustomer(w http.ResponseWriter, r *http.Request, acc *account) {
	id := r.PathValue("id")
	s.mu.Lock()
	c, ok := acc.customers[id]
	s.mu.Unlock()
	if !ok {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, customerJSON(id, c))
}

func (s *Server) updateCustomer(w http.ResponseWriter, r *http.Request, acc *account) {
	var in customerIn
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	old, ok := acc.customers[id]
	s.mu.Unlock()
	if !ok {
		notFound(w)
		return
	}
	// A field the call leaves out keeps its value, as in Asaas's PUT.
	if in.Name == "" {
		in.Name = old.name
	}
	if in.CPFCNPJ == "" {
		in.CPFCNPJ = old.cpf
	}
	if in.Email == "" {
		in.Email = old.email
	}
	if in.ExternalReference == "" {
		in.ExternalReference = old.externalReference
	}
	if !checkCustomer(w, in) {
		return
	}
	s.mu.Lock()
	acc.customers[id] = in.record()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, customerJSON(id, in.record()))
}

// Payments.

type splitIn struct {
	WalletID        string      `json:"walletId"`
	FixedValue      json.Number `json:"fixedValue"`
	TotalFixedValue json.Number `json:"totalFixedValue"`
}

type paymentIn struct {
	Customer          string      `json:"customer"`
	BillingType       string      `json:"billingType"`
	Value             json.Number `json:"value"`
	InstallmentCount  int         `json:"installmentCount"`
	TotalValue        json.Number `json:"totalValue"`
	InstallmentValue  json.Number `json:"installmentValue"`
	DueDate           string      `json:"dueDate"`
	Description       string      `json:"description"`
	ExternalReference string      `json:"externalReference"`
	Callback          *struct {
		SuccessURL string `json:"successUrl"`
	} `json:"callback"`
	Split []splitIn `json:"split"`
}

func (s *Server) createPayment(w http.ResponseWriter, r *http.Request, acc *account) {
	var in paymentIn
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	ps, code, desc := s.buildPayments(acc, in)
	if code != "" {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, code, desc)
		return
	}
	for _, p := range ps {
		s.payments[p.id] = p
		s.order = append(s.order, p.id)
	}
	if ps[0].installmentID != "" {
		for _, p := range ps {
			s.installments[p.installmentID] = append(s.installments[p.installmentID], p.id)
		}
	}
	for _, p := range ps {
		s.enqueue(acc, "PAYMENT_CREATED", map[string]any{"payment": s.paymentJSON(p, s.base(r))})
	}
	out := s.paymentJSON(ps[0], s.base(r))
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// buildPayments validates in as Asaas does and returns the payments it
// creates; a non-empty code is the refusal. mu is held.
func (s *Server) buildPayments(acc *account, in paymentIn) ([]*payment, string, string) {
	if _, ok := acc.customers[in.Customer]; !ok {
		return nil, "invalid_customer", "Customer inválido ou não encontrado."
	}
	if in.BillingType != "PIX" && in.BillingType != "CREDIT_CARD" && in.BillingType != "UNDEFINED" {
		return nil, "invalid_billingType", "O tipo de cobrança informado não é suportado."
	}
	n, total, code, desc := totalOf(in)
	if code != "" {
		return nil, code, desc
	}
	if n > 21 {
		return nil, "invalid_installmentCount", "O número máximo de parcelas é 21."
	}
	if total < s.opts.MinPaymentCents {
		return nil, "invalid_value", fmt.Sprintf("O valor mínimo da cobrança é R$ %d,%02d.", s.opts.MinPaymentCents/100, s.opts.MinPaymentCents%100)
	}
	due, err := time.ParseInLocation("2006-01-02", in.DueDate, zone)
	if err != nil {
		return nil, "invalid_dueDate", "O campo dueDate deve ser informado"
	}
	if due.Before(s.today()) {
		return nil, "invalid_dueDate", "A data de vencimento não pode ser inferior à hoje"
	}
	if code, desc := s.checkCallback(acc, in); code != "" {
		return nil, code, desc
	}
	fees, code, desc := checkSplits(acc, in.Split, n, total)
	if code != "" {
		return nil, code, desc
	}
	return s.spread(acc, in, n, total, fees, due), "", ""
}

// totalOf reads how many payments in asks for and what they add up to.
func totalOf(in paymentIn) (int, int64, string, string) {
	n := in.InstallmentCount
	switch {
	case n >= 2 && in.Value != "":
		return 0, 0, "invalid_value", "Não utilize value em cobranças parceladas."
	case n >= 2:
		total, ok := centsOf(in.TotalValue)
		if ok && total > 0 {
			return n, total, "", ""
		}
		each, ok := centsOf(in.InstallmentValue)
		if !ok || each == 0 {
			return 0, 0, "invalid_value", "O campo totalValue deve ser informado."
		}
		return n, each * int64(n), "", ""
	case n == 1 || in.TotalValue != "":
		return 0, 0, "invalid_installmentCount", "O parcelamento deve ter ao menos 2 parcelas."
	}
	total, ok := centsOf(in.Value)
	if !ok || total == 0 {
		return 0, 0, "invalid_value", "O campo value deve ser informado"
	}
	return 1, total, "", ""
}

func (s *Server) checkCallback(acc *account, in paymentIn) (string, string) {
	if in.Callback == nil || s.opts.IgnoreSuccessURL {
		return "", ""
	}
	u, err := url.Parse(in.Callback.SuccessURL)
	site, serr := url.Parse(acc.site)
	if err != nil || u.Host == "" || serr != nil || site.Host == "" || u.Host != site.Host {
		return "invalid_callback", "O successUrl deve pertencer ao mesmo domínio cadastrado nos dados comerciais da conta."
	}
	return "", ""
}

// checkSplits returns the total of each split over all installments.
func checkSplits(acc *account, in []splitIn, n int, total int64) ([]int64, string, string) {
	fees := make([]int64, len(in))
	var sum int64
	for i, sp := range in {
		if sp.WalletID == "" || sp.WalletID == acc.walletID {
			return nil, "invalid_walletId", "A carteira do split é inválida."
		}
		fixed, ok1 := centsOf(sp.FixedValue)
		totalFixed, ok2 := centsOf(sp.TotalFixedValue)
		if !ok1 || !ok2 || (fixed > 0 && totalFixed > 0) || (totalFixed > 0 && n < 2) {
			return nil, "invalid_split", "Valor de split inválido."
		}
		fees[i] = totalFixed
		if fixed > 0 {
			fees[i] = fixed * int64(n)
		}
		sum += fees[i]
	}
	if sum > total {
		return nil, "invalid_split", "O total do split não pode ser superior ao valor da cobrança."
	}
	return fees, "", ""
}

// spread makes the payments: the total split evenly in floor cents with the
// remainder on the last, as Asaas does (docs: 100 over 3 is 33.33, 33.33,
// 33.34).
func (s *Server) spread(acc *account, in paymentIn, n int, total int64, fees []int64, due time.Time) []*payment {
	now := s.opts.Now()
	instID := ""
	if n > 1 {
		instID = s.uuid()
	}
	ps := make([]*payment, n)
	for i := range ps {
		p := &payment{
			id: s.newID("pay_1_"), accountID: acc.id, customerID: in.Customer, billingType: in.BillingType,
			value: part(total, n, i), dueDate: due, status: "PENDING", installmentID: instID, installmentNumber: i + 1,
			installmentCount: n, externalReference: in.ExternalReference, description: in.Description, created: now,
		}
		if in.Callback != nil {
			p.successURL = in.Callback.SuccessURL
		}
		for j, sp := range in.Split {
			p.splits = append(p.splits, split{id: s.uuid(), walletID: sp.WalletID, amount: part(fees[j], n, i), status: "PENDING"})
		}
		ps[i] = p
	}
	return ps
}

func part(total int64, n, i int) int64 {
	each := total / int64(n)
	if i == n-1 {
		return total - each*int64(n-1)
	}
	return each
}

// base is the address invoice URLs name. Without Options.PublicURL it is
// the address the request came in at, which the fake remembers for the
// webhooks it sends later.
func (s *Server) base(r *http.Request) string {
	if s.opts.PublicURL != "" {
		return strings.TrimRight(s.opts.PublicURL, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	b := scheme + "://" + r.Host
	s.seenBase = b
	return b
}

// publicBase is base outside a request; mu is held.
func (s *Server) publicBase() string {
	if s.opts.PublicURL != "" {
		return strings.TrimRight(s.opts.PublicURL, "/")
	}
	if s.seenBase != "" {
		return s.seenBase
	}
	return "http://fakeasaas.invalid"
}

// owned returns the payment id of acc, or nil: Asaas answers 404 for an id
// of another account.
func (s *Server) owned(acc *account, id string) *payment {
	if p := s.payments[id]; p != nil && p.accountID == acc.id {
		return p
	}
	return nil
}

func notFound(w http.ResponseWriter) {
	fail(w, http.StatusNotFound, "not_found", "Recurso não encontrado.")
}

func (s *Server) getPayment(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	p := s.owned(acc, r.PathValue("id"))
	var out map[string]any
	if p != nil {
		out = s.paymentJSON(p, s.base(r))
	}
	s.mu.Unlock()
	if out == nil {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listPayments(w http.ResponseWriter, r *http.Request, acc *account) {
	q := r.URL.Query()
	s.mu.Lock()
	var rows []map[string]any
	for _, id := range s.order {
		p := s.payments[id]
		if p.accountID != acc.id || (q.Get("installment") != "" && p.installmentID != q.Get("installment")) ||
			(q.Get("externalReference") != "" && p.externalReference != q.Get("externalReference")) ||
			(q.Get("subscription") != "" && p.subscriptionID != q.Get("subscription")) ||
			(q.Get("status") != "" && p.status != q.Get("status")) {
			continue
		}
		rows = append(rows, s.paymentJSON(p, s.base(r)))
	}
	s.mu.Unlock()
	writeList(w, q, rows)
}

func writeList(w http.ResponseWriter, q url.Values, rows []map[string]any) {
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 || limit > 100 {
		limit = 10
	}
	if offset > len(rows) {
		offset = len(rows)
	}
	end := min(offset+limit, len(rows))
	data := rows[offset:end]
	if data == nil {
		data = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list", "hasMore": end < len(rows), "totalCount": len(rows), "limit": limit, "offset": offset, "data": data,
	})
}

func (s *Server) listInstallmentPayments(w http.ResponseWriter, r *http.Request, acc *account) {
	id := r.PathValue("id")
	s.mu.Lock()
	var rows []map[string]any
	for _, pid := range s.installments[id] {
		if p := s.owned(acc, pid); p != nil {
			rows = append(rows, s.paymentJSON(p, s.base(r)))
		}
	}
	s.mu.Unlock()
	if rows == nil {
		notFound(w)
		return
	}
	writeList(w, r.URL.Query(), rows)
}

func (s *Server) deletePayment(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	p := s.owned(acc, r.PathValue("id"))
	if p == nil || p.deleted {
		// A deleted payment is gone: Asaas answers 404 for it.
		s.mu.Unlock()
		notFound(w)
		return
	}
	if code, desc := s.remove(acc, p, s.base(r)); code != "" {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, code, desc)
		return
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": p.id})
}

// remove deletes an unpaid payment and queues PAYMENT_DELETED; mu is held.
func (s *Server) remove(acc *account, p *payment, base string) (string, string) {
	if p.deleted || (p.status != "PENDING" && p.status != "OVERDUE") {
		return "invalid_action", "Somente cobranças aguardando pagamento ou vencidas podem ser removidas."
	}
	p.deleted = true
	s.enqueue(acc, "PAYMENT_DELETED", map[string]any{"payment": s.paymentJSON(p, base)})
	return "", ""
}

func (s *Server) deleteInstallmentPayments(w http.ResponseWriter, r *http.Request, acc *account) {
	id := r.PathValue("id")
	s.mu.Lock()
	var removed []map[string]any
	known := false
	for _, pid := range s.installments[id] {
		p := s.owned(acc, pid)
		if p == nil || p.deleted {
			continue
		}
		known = true
		if code, _ := s.remove(acc, p, s.base(r)); code == "" {
			removed = append(removed, map[string]any{"id": p.id, "installmentNumber": strconv.Itoa(p.installmentNumber), "deleted": true})
		}
	}
	s.mu.Unlock()
	switch {
	case !known:
		notFound(w)
	case len(removed) == 0:
		fail(w, http.StatusBadRequest, "invalid_action", "O parcelamento não tem cobranças que possam ser removidas.")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id, "deletedPayments": removed})
	}
}

func (s *Server) pixQrCode(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	p := s.owned(acc, r.PathValue("id"))
	s.mu.Unlock()
	switch {
	case p == nil:
		notFound(w)
	case p.billingType == "CREDIT_CARD" || p.deleted:
		fail(w, http.StatusBadRequest, "invalid_action", "Não foi possível gerar o QR Code desta cobrança.")
	default:
		// No Pix key on the account: the code lasts until 23:59:59 of the due date.
		expires := p.dueDate.Add(24*time.Hour - time.Second)
		writeJSON(w, http.StatusOK, map[string]any{
			"encodedImage": qrPNGBase64(pixPayload(p)), "payload": pixPayload(p),
			"expirationDate": expires.In(zone).Format("2006-01-02 15:04:05"), "description": ptr(p.description),
		})
	}
}

func pixPayload(p *payment) string {
	return fmt.Sprintf("00020101021226580014br.gov.bcb.pix2536fake.asaas.local/pixqrcode/cobv/%s5204000053039865802BR5909FAKEASAAS6009Joinville62070503***6304FA6E", p.id)
}

func (s *Server) sandboxApprove(w http.ResponseWriter, _ *http.Request, acc *account) {
	s.mu.Lock()
	s.setStatus(acc, "APPROVED")
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"id": acc.id, "commercialInfo": "APPROVED", "bankAccountInfo": "APPROVED", "documentation": "APPROVED", "general": "APPROVED"})
}

func (s *Server) sandboxConfirm(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	p := s.owned(acc, r.PathValue("id"))
	if p == nil {
		s.mu.Unlock()
		notFound(w)
		return
	}
	err := s.pay(p, s.base(r), "")
	var out map[string]any
	if err == nil {
		out = s.paymentJSON(p, s.base(r))
	}
	s.mu.Unlock()
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid_action", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}
