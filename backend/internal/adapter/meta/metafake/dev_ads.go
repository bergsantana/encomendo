package metafake

import (
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// ErrUnknownAd means a lever named an ad the fake did not make.
var ErrUnknownAd = errors.New("metafake: unknown ad")

// ObjectInfo is what the fake holds of one object, for tests and /dev.
type ObjectInfo struct {
	ID, Kind, Account, Status string
	Budget                    int64
	Deleted                   bool
	// Review and Reason are an ad's: pending, approved or rejected.
	Review, Reason string
	// PrivacyURL is a lead form's privacy link as it was sent; Account is
	// then the form's Page.
	PrivacyURL string
}

func (o *object) info() ObjectInfo {
	return ObjectInfo{ID: o.ID, Kind: o.Kind, Account: o.Account, Status: o.Status, Budget: o.Budget, Deleted: o.Deleted,
		Review: o.Review, Reason: o.Reason, PrivacyURL: o.PrivacyURL}
}

// Object returns the object id and whether the fake made it.
func (s *Server) Object(id string) (ObjectInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.ads.objects[id]
	if !ok {
		return ObjectInfo{}, false
	}
	return o.info(), true
}

// Objects returns every object of kind, in id order.
func (s *Server) Objects(kind string) []ObjectInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []ObjectInfo
	for _, o := range s.ads.objects {
		if o.Kind == kind {
			out = append(out, o.info())
		}
	}
	slices.SortFunc(out, func(a, b ObjectInfo) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// review sets an ad's review; the reason only with a rejection.
func (s *Server) review(id, state, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.ads.objects[id]
	if !ok || o.Kind != "ad" {
		return ErrUnknownAd
	}
	o.Review, o.Reason = state, reason
	return nil
}

// ApproveAd plays Meta approving the ad.
func (s *Server) ApproveAd(id string) error { return s.review(id, reviewApproved, "") }

// RejectAd plays Meta rejecting the ad, with its reason in Portuguese.
func (s *Server) RejectAd(id, reason string) error { return s.review(id, reviewRejected, reason) }

// SetAccountStatus sets an ad account's account_status: 1 active, 2
// disabled, 3 unsettled (a payment issue), and Meta's others.
func (s *Server) SetAccountStatus(act string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ads.accounts[act] = status
}

// SetMinimum sets an ad account's minimum daily budget, in centavos.
func (s *Server) SetMinimum(act string, cents int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ads.minimum[act] = cents
}

// AddResults adds or replaces a day of the ad's results, keeping the days
// in order.
func (s *Server) AddResults(adID string, d DayResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o, ok := s.ads.objects[adID]; !ok || o.Kind != "ad" {
		return ErrUnknownAd
	}
	days := slices.DeleteFunc(s.ads.results[adID], func(x DayResult) bool { return x.Day == d.Day })
	days = append(days, d)
	slices.SortFunc(days, func(a, b DayResult) int { return strings.Compare(a.Day, b.Day) })
	s.ads.results[adID] = days
	return nil
}

var devAdsSection = template.Must(template.New("ads").Parse(`<h2>Anúncios</h2>
<table><tr><th>Anúncio</th><th>Conta</th><th>Status</th><th>Análise</th><th></th></tr>
{{range .}}<tr><td>{{.ID}}</td><td>{{.Account}}</td><td>{{.Status}}{{if .Deleted}} (excluído){{end}}</td><td>{{.Review}} {{.Reason}}</td>
<td><form method="post" action="/dev/ads/approve"><input type="hidden" name="id" value="{{.ID}}"><button>Aprovar</button></form>
<form method="post" action="/dev/ads/reject"><input type="hidden" name="id" value="{{.ID}}"><input name="reason" value="O anúncio não segue os Padrões de Publicidade."><button>Recusar</button></form>
<form method="post" action="/dev/ads/results"><input type="hidden" name="id" value="{{.ID}}"><input name="day" placeholder="2026-12-04" size="10"><input name="spend" placeholder="centavos" size="7"><input name="reach" placeholder="alcance" size="5"><input name="clicks" placeholder="cliques" size="5"><button>Somar dia</button></form></td></tr>{{end}}
</table>
<h3>Conta de anúncios</h3>
<form method="post" action="/dev/accounts/status"><input name="account" placeholder="act_..."><select name="status"><option value="1">Ativa</option><option value="3">Pagamento pendente</option><option value="2">Desativada</option></select><button>Mudar</button></form>`))

func (s *Server) devAdRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /dev/ads/approve", s.devDo(func(r *http.Request) error { return s.ApproveAd(r.FormValue("id")) }))
	mux.HandleFunc("POST /dev/ads/reject", s.devDo(func(r *http.Request) error {
		return s.RejectAd(r.FormValue("id"), strings.TrimSpace(r.FormValue("reason")))
	}))
	mux.HandleFunc("POST /dev/ads/results", s.devDo(s.devResults))
	mux.HandleFunc("POST /dev/accounts/status", s.devDo(func(r *http.Request) error {
		status, err := strconv.Atoi(r.FormValue("status"))
		if err != nil {
			return err
		}
		s.SetAccountStatus(r.FormValue("account"), status)
		return nil
	}))
}

// devDo runs a lever and goes back to /dev, or answers 400.
func (s *Server) devDo(fn func(r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/dev", http.StatusSeeOther)
	}
}

func (s *Server) devResults(r *http.Request) error {
	n := func(name string) int64 {
		v, _ := strconv.ParseInt(r.FormValue(name), 10, 64) // an empty or bad number is zero
		return max(v, 0)
	}
	day := strings.TrimSpace(r.FormValue("day"))
	if len(day) != len("2006-01-02") {
		return errors.New("metafake: the day is YYYY-MM-DD")
	}
	return s.AddResults(r.FormValue("id"), DayResult{Day: day, SpendCents: n("spend"), Reach: n("reach"),
		Impressions: n("reach") * 2, Clicks: n("clicks")})
}
