package asaasfake

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"
)

// banner is on every dev page: this server must never be taken for Asaas.
const banner = "FAKE ASAAS — desenvolvimento"

var funcs = template.FuncMap{"brl": func(cents int64) string {
	return fmt.Sprintf("R$ %d,%02d", cents/100, cents%100)
}}

var devPage = template.Must(template.New("dev").Funcs(funcs).Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><title>` + banner + `</title>
<style>body{font:15px system-ui;margin:2rem;max-width:70rem}h1{background:#ffe08a;padding:.5rem 1rem}
table{border-collapse:collapse;width:100%;margin:1rem 0}td,th{border:1px solid #ccc;padding:.35rem .6rem;text-align:left}
form{display:inline}button{margin:0 .15rem}code{font-size:12px}</style></head><body>
<h1>` + banner + `</h1>
<p>Esta página não é o Asaas. Sem autenticação: só para o ambiente de desenvolvimento.</p>
<h2>Contas</h2>
<table><tr><th>Conta</th><th>Loja</th><th>Situação</th><th>Webhook</th><th>Ações</th></tr>
{{range .Accounts}}<tr><td><code>{{.ID}}</code></td><td>{{.Name}}<br>{{.Site}}</td><td>{{.General}}</td><td>{{.WebhookURL}}</td><td>
{{$id := .ID}}{{range $.Statuses}}<form method="post" action="/dev/accounts/{{$id}}/status"><input type="hidden" name="status" value="{{.}}"><button>{{.}}</button></form>{{end}}
</td></tr>{{else}}<tr><td colspan="5">Nenhuma conta ainda.</td></tr>{{end}}</table>
<h2>Cobranças</h2>
<table><tr><th>Cobrança</th><th>Forma</th><th>Parcela</th><th>Valor</th><th>Devolvido</th><th>Situação</th><th>Ações</th></tr>
{{range .Payments}}<tr><td><code>{{.ID}}</code><br><a href="{{.InvoiceURL}}">fatura</a></td><td>{{.Method}}</td>
<td>{{if .InstallmentID}}{{.Number}}{{end}}</td><td>{{brl .AmountCents}}</td><td>{{brl .RefundedCents}}</td><td>{{.Status}}</td><td>
{{$id := .ID}}{{range $.Actions}}<form method="post" action="/dev/payments/{{$id}}/{{.Key}}"><button>{{.Label}}</button></form>{{end}}
</td></tr>{{else}}<tr><td colspan="7">Nenhuma cobrança ainda.</td></tr>{{end}}</table>
</body></html>`))

var invoicePage = template.Must(template.New("invoice").Funcs(funcs).Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><title>` + banner + `</title>
<style>body{font:16px system-ui;margin:2rem auto;max-width:34rem}h1{background:#ffe08a;padding:.5rem 1rem;font-size:1.1rem}
button{font-size:1rem;padding:.6rem 1.2rem}textarea{width:100%;height:5rem}</style></head><body>
<h1>` + banner + `</h1>
<p>Fatura <code>{{.ID}}</code>: <strong>{{brl .AmountCents}}</strong>{{if gt .Count 1}} em {{.Count}} parcelas{{end}}</p>
{{if .Paid}}<p>Pagamento recebido.</p>{{if .SuccessURL}}<p><a href="{{.SuccessURL}}">Voltar para a loja</a></p>{{end}}
{{else if eq .Method "PIX"}}<p>Copia e cola:</p><textarea readonly>{{.Payload}}</textarea>
<form method="post" action="/i/{{.ID}}/pay"><button>Pagar Pix (fake)</button></form>
{{else}}<form method="post" action="/i/{{.ID}}/pay"><button>Pagar com cartão (fake)</button></form>{{end}}
</body></html>`))

type action struct{ Key, Label string }

func (s *Server) pages(m *http.ServeMux) {
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/dev", http.StatusSeeOther) })
	m.HandleFunc("GET /dev", s.devIndex)
	m.HandleFunc("POST /dev/accounts/{id}/status", s.devStatus)
	m.HandleFunc("POST /dev/payments/{id}/{action}", s.devPayment)
	m.HandleFunc("GET /i/{id}", s.invoice)
	m.HandleFunc("POST /i/{id}/pay", s.invoicePay)
}

func (s *Server) devIndex(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.seenBase = s.base(r)
	s.mu.Unlock()
	data := map[string]any{
		"Accounts": s.Accounts(), "Payments": s.Payments(),
		"Statuses": []string{"APPROVED", "AWAITING_APPROVAL", "REJECTED", "PENDING"},
		"Actions":  []action{{"pay", "Pagar"}, {"settle", "Liquidar (RECEIVED)"}, {"refund", "Devolver tudo"}, {"refund-half", "Devolver metade"}, {"chargeback", "Contestar"}},
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := devPage.Execute(w, data); err != nil {
		http.Error(w, "fake: cannot render", http.StatusInternalServerError)
	}
}

func (s *Server) devStatus(w http.ResponseWriter, r *http.Request) {
	if err := s.SetStatus(r.PathValue("id"), r.FormValue("status")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/dev", http.StatusSeeOther)
}

func (s *Server) devPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var err error
	switch r.PathValue("action") {
	case "pay":
		err = s.Pay(id)
	case "settle":
		err = s.Settle(id)
	case "refund":
		err = s.Refund(id, 0, nil)
	case "refund-half":
		err = s.refundHalf(id)
	case "chargeback":
		err = s.Chargeback(id)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/dev", http.StatusSeeOther)
}

// refundHalf refunds half of what is left of a payment, with its fee in
// proportion, the way Encomendo asks for a partial refund.
func (s *Server) refundHalf(id string) error {
	s.mu.Lock()
	p := s.payments[id]
	if p == nil {
		s.mu.Unlock()
		return ErrNotFound
	}
	half := (p.value - p.refunded()) / 2
	named := map[string]int64{}
	for _, sp := range p.splits {
		named[sp.id] = sp.amount * half / p.value
	}
	s.mu.Unlock()
	return s.Refund(id, half, named)
}

func (s *Server) invoice(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p := s.payments[r.PathValue("id")]
	s.mu.Unlock()
	if p == nil {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	data := map[string]any{
		"ID": p.id, "AmountCents": s.totalOf(p), "Count": p.installmentCount, "Paid": p.paid() || p.status == "REFUNDED",
		"Method": p.billingType, "SuccessURL": p.successURL, "Payload": pixPayload(p),
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := invoicePage.Execute(w, data); err != nil {
		http.Error(w, "fake: cannot render", http.StatusInternalServerError)
	}
}

// totalOf is the whole amount of a payment's installment; mu is held.
func (s *Server) totalOf(p *payment) int64 {
	var sum int64
	for _, q := range s.siblings(p) {
		sum += q.value
	}
	return sum
}

func (s *Server) invoicePay(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	s.seenBase = s.base(r)
	p := s.payments[id]
	s.mu.Unlock()
	if p == nil {
		http.NotFound(w, r)
		return
	}
	if err := s.Pay(id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	to := "/i/" + id
	// Only a successUrl the fake accepted at creation is ever followed.
	if p.successURL != "" && strings.HasPrefix(p.successURL, "http") {
		to = p.successURL
	}
	http.Redirect(w, r, to, http.StatusSeeOther) //nolint:gosec // G710: a dev fake following the successUrl it checked at creation
}
