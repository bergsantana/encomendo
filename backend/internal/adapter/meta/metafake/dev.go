package metafake

import (
	"html/template"
	"net/http"
	"strings"
)

func (s *Server) devRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /dev", s.devPage)
	mux.HandleFunc("POST /dev/revoke", s.devRevoke)
	mux.HandleFunc("POST /dev/break", s.devBreak)
	mux.HandleFunc("POST /dev/busy", s.devBusy)
	mux.HandleFunc("GET /dev/events", s.devEvents)
	s.devAdRoutes(mux)
	s.devLeadRoutes(mux)
}

var devPage = template.Must(template.New("dev").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><title>Fake Meta</title>
<style>body{font-family:sans-serif;max-width:48rem;margin:2rem auto}table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:.3rem .6rem}form{display:inline}</style>
</head><body>
<h1>Fake Meta — desenvolvimento</h1>
<p>Não é a Meta. Cada login aprovado cria uma empresa com uma página, uma conta de anúncios em reais (com um conjunto de dados) e uma em dólares.</p>
<p>Meta fora do ar: <strong>{{if .Broken}}sim{{else}}não{{end}}</strong>
<form method="post" action="/dev/break"><input type="hidden" name="on" value="{{if .Broken}}0{{else}}1{{end}}"><button>{{if .Broken}}Voltar ao ar{{else}}Derrubar{{end}}</button></form>
· Limite de chamadas: <strong>{{if .Busy}}sim{{else}}não{{end}}</strong>
<form method="post" action="/dev/busy"><input type="hidden" name="on" value="{{if .Busy}}0{{else}}1{{end}}"><button>{{if .Busy}}Liberar{{else}}Atingir o limite{{end}}</button></form></p>
<form method="post" action="/dev/revoke"><button>Revogar todos os tokens</button></form>
<h2>Empresas</h2>
<table><tr><th>Empresa</th><th>Página</th><th>Inscrita em</th><th>Contas de anúncios</th></tr>
{{range .Businesses}}<tr><td>{{.ID}}</td><td>{{.Page}}</td><td>{{.Fields}}</td><td>{{.Accounts}}</td></tr>{{end}}
</table>
{{.Ads}}
{{.Leads}}
{{.WhatsApp}}
<h2>Eventos recebidos (Conversions API)</h2>
<p>Os mais novos primeiro; em JSON em <a href="/dev/events">/dev/events</a>.</p>
<table><tr><th>Conjunto</th><th>Evento</th><th>event_id</th><th>Origem</th><th>Quando</th><th>Valor</th><th>E-mail em hash</th><th>WhatsApp em hash</th><th>fbc</th><th>Teste</th></tr>
{{range .Events}}<tr><td>{{.Dataset}}</td><td>{{.Name}}</td><td>{{.ID}}</td><td>{{.Source}}</td><td>{{.Time}}</td><td>{{.Value}}</td><td>{{if .EmailHashed}}sim{{else}}não{{end}}</td><td>{{if .PhoneHashed}}sim{{else}}não{{end}}</td><td>{{if .FBC}}sim{{else}}não{{end}}</td><td>{{.Test}}</td></tr>{{end}}
</table>
</body></html>`))

type devBusiness struct{ ID, Page, Fields, Accounts string }

func (s *Server) devPage(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	data := struct {
		Broken, Busy bool
		Businesses   []devBusiness
		Ads, Leads   template.HTML
		WhatsApp     template.HTML
		Events       []devEventRow
	}{Broken: s.broken, Busy: s.busy}
	for _, b := range s.businesses {
		var accounts []string
		for _, a := range b.adAccounts {
			accounts = append(accounts, a.ID+" ("+a.Currency+")")
		}
		data.Businesses = append(data.Businesses, devBusiness{
			ID: b.id, Page: b.pages[0].ID + " " + b.pages[0].Name,
			Fields: strings.Join(s.subscribed[b.pages[0].ID], ", "), Accounts: strings.Join(accounts, ", "),
		})
	}
	s.mu.Unlock()
	data.Events = s.devEventRows()
	var ads strings.Builder
	if err := devAdsSection.Execute(&ads, s.Objects("ad")); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data.Ads = template.HTML(ads.String()) //nolint:gosec // G203: the output of html/template, already escaped
	var leads strings.Builder
	if err := devLeadsSection.Execute(&leads, s.opts.WebhookURL); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data.Leads = template.HTML(leads.String()) //nolint:gosec // G203: the output of html/template, already escaped
	wa, err := s.devWhatsAppHTML()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data.WhatsApp = wa
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = devPage.Execute(w, data) // the browser left; nothing to do
}

func (s *Server) devRevoke(w http.ResponseWriter, r *http.Request) {
	s.RevokeAll()
	http.Redirect(w, r, "/dev", http.StatusSeeOther)
}

func (s *Server) devBreak(w http.ResponseWriter, r *http.Request) {
	s.Break(r.FormValue("on") == "1")
	http.Redirect(w, r, "/dev", http.StatusSeeOther)
}

func (s *Server) devBusy(w http.ResponseWriter, r *http.Request) {
	s.Busy(r.FormValue("on") == "1")
	http.Redirect(w, r, "/dev", http.StatusSeeOther)
}
