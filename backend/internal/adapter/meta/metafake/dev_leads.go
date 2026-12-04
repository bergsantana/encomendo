package metafake

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strings"
)

// maxDevBody bounds a /dev request body.
const maxDevBody = 1 << 16

var devLeadsSection = template.Must(template.New("leads").Parse(`<h2>Enviar formulário de teste</h2>
<p>Guarda um contato de formulário para a página e envia o webhook assinado de leadgen para a API{{if .}} ({{.}}){{else}} (sem FAKEMETA_WEBHOOK_URL: o contato fica só guardado){{end}}.</p>
<form method="post" action="/dev/leads/form">
<input name="pageId" placeholder="página (vazio: a mais nova)" size="22">
<input name="formId" placeholder="formulário" size="10"><input name="adId" placeholder="anúncio (id da Meta)" size="14"><br>
<input name="name" placeholder="Nome" value="Maria Teste"><input name="phone" placeholder="WhatsApp" value="(92) 99123-4567">
<input name="email" placeholder="E-mail">
<select name="optIn"><option value="">sem pergunta de novidades</option><option value="1">quer novidades</option><option value="0">não quer novidades</option></select>
<button>Enviar formulário</button></form>
<p>Formulários criados e os links de privacidade: <a href="/dev/leadforms">/dev/leadforms</a></p>`))

func (s *Server) devLeadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /dev/leads", s.devSendLead)
	mux.HandleFunc("POST /dev/leads/form", s.devDo(s.devLeadForm))
	mux.HandleFunc("GET /dev/leadforms", s.devLeadForms)
}

// devSendLead is POST /dev/leads: a LeadInput as JSON, answered with the
// SentLead, for the e2e.
func (s *Server) devSendLead(w http.ResponseWriter, r *http.Request) {
	var in LeadInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDevBody)).Decode(&in); err != nil {
		http.Error(w, "metafake: the body is a lead as JSON", http.StatusBadRequest)
		return
	}
	out, err := s.SendLead(r.Context(), in)
	switch {
	case errors.Is(err, ErrUnknownPage):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil && out.LeadgenID == "":
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

// devLeadForm is the /dev page's "Enviar formulário".
func (s *Server) devLeadForm(r *http.Request) error {
	in := LeadInput{
		PageID: strings.TrimSpace(r.FormValue("pageId")), FormID: strings.TrimSpace(r.FormValue("formId")),
		AdID: strings.TrimSpace(r.FormValue("adId")), Name: r.FormValue("name"), Phone: r.FormValue("phone"),
		Email: strings.TrimSpace(r.FormValue("email")),
	}
	if v := r.FormValue("optIn"); v != "" {
		on := v == "1"
		in.OptIn = &on
	}
	_, err := s.SendLead(r.Context(), in)
	return err
}

// LeadFormInfo is one lead form the fake made, with its privacy link.
type LeadFormInfo struct {
	ID         string `json:"id"`
	PageID     string `json:"pageId"`
	PrivacyURL string `json:"privacyUrl"`
}

// LeadForms returns the lead forms made, in id order.
func (s *Server) LeadForms() []LeadFormInfo {
	var out []LeadFormInfo
	for _, o := range s.Objects("leadform") {
		out = append(out, LeadFormInfo{ID: o.ID, PageID: o.Account, PrivacyURL: o.PrivacyURL})
	}
	return out
}

// devLeadForms is GET /dev/leadforms: the forms as JSON, for the e2e.
func (s *Server) devLeadForms(w http.ResponseWriter, _ *http.Request) {
	forms := s.LeadForms()
	if forms == nil {
		forms = []LeadFormInfo{}
	}
	writeJSON(w, http.StatusOK, forms)
}
