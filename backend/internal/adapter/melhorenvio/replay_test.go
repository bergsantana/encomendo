package melhorenvio_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
)

// replay is an httptest server that answers with the recorded shapes in
// testdata/, and keeps just enough state (a cart, a balance, a label's
// status) for the Provider contract to run over it. It is not a model of
// Melhor Envio: mefake is.
type replay struct {
	t   testing.TB
	srv *httptest.Server

	mu       sync.Mutex
	seq      int
	balance  int64
	broken   bool
	revoked  bool
	labels   map[string]*label
	accessOK map[string]bool
}

type label struct {
	id, status, tracking string
	tags                 []string
	price                int64
	times                map[string]time.Time
}

const (
	replayPrice  = int64(1550)
	replayAccess = "access-secret-aaaa"
)

func newReplay(t testing.TB, balance int64) *replay {
	t.Helper()
	r := &replay{t: t, balance: balance, labels: map[string]*label{}, accessOK: map[string]bool{replayAccess: true, "access-secret-cccc": true}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/token", r.token)
	for pattern, h := range map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/v2/me":                     r.account,
		"GET /api/v2/me/balance":             r.balanceOf,
		"POST /api/v2/me/shipment/calculate": r.calculate,
		"POST /api/v2/me/cart":               r.addToCart,
		"GET /api/v2/me/cart":                r.listCart,
		"DELETE /api/v2/me/cart/{id}":        r.removeFromCart,
		"GET /api/v2/me/orders/{id}":         r.order,
		"POST /api/v2/me/shipment/checkout":  r.checkout,
		"POST /api/v2/me/shipment/generate":  r.generate,
		"POST /api/v2/me/shipment/print":     r.print,
		"POST /api/v2/me/shipment/tracking":  r.tracking,
		"POST /api/v2/me/shipment/cancel":    r.cancel,
	} {
		mux.HandleFunc(pattern, r.guard(h))
	}
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	return r
}

// guard refuses a call while broken (503) or without a live token (401).
func (r *replay) guard(h func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		broken, revoked := r.broken, r.revoked
		ok := r.accessOK[strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")]
		r.mu.Unlock()
		switch {
		case broken:
			answer(w, http.StatusServiceUnavailable, []byte("<html>maintenance</html>"))
		case revoked || !ok:
			answer(w, http.StatusUnauthorized, r.fixture("error_unauthenticated.json"))
		default:
			h(w, req)
		}
	}
}

func (r *replay) fixture(name string) []byte { return fixture(r.t, name) }

func (r *replay) token(w http.ResponseWriter, req *http.Request) {
	var in map[string]string
	_ = json.NewDecoder(req.Body).Decode(&in) // a malformed body reads as an empty grant
	r.mu.Lock()
	revoked := r.revoked
	r.mu.Unlock()
	switch {
	case in["grant_type"] == "authorization_code" && in["code"] == "good-code":
		answer(w, http.StatusOK, r.fixture("token.json"))
	case in["grant_type"] == "refresh_token" && in["refresh_token"] == "refresh-secret-bbbb" && !revoked:
		answer(w, http.StatusOK, r.fixture("token_no_expiry.json"))
	default:
		answer(w, http.StatusBadRequest, r.fixture("error_invalid_grant.json"))
	}
}

func (r *replay) account(w http.ResponseWriter, _ *http.Request) {
	answer(w, 200, r.fixture("account.json"))
}

func (r *replay) balanceOf(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	answer(w, 200, fmt.Appendf(nil, `{"balance":%s,"reserve":0,"limit":0}`, melhorenvio.FormatReais(r.balance)))
}

// calculate answers calculate.json, filtered by the services asked for: a
// list, or the one option when one service is asked.
func (r *replay) calculate(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Services string `json:"services"`
	}
	_ = json.NewDecoder(req.Body).Decode(&in) // an empty filter means every service
	var all []json.RawMessage
	if err := json.Unmarshal(r.fixture("calculate.json"), &all); err != nil {
		r.t.Fatal(err)
	}
	var out []json.RawMessage
	for _, raw := range all {
		var id struct {
			ID int `json:"id"`
		}
		_ = json.Unmarshal(raw, &id) // the fixture is valid
		if in.Services == "" || in.Services == fmt.Sprint(id.ID) {
			out = append(out, raw)
		}
	}
	// One service asked is answered with that option alone, as Melhor Envio does.
	var b []byte
	if in.Services != "" && !strings.Contains(in.Services, ",") && len(out) == 1 {
		b = out[0]
	} else {
		b, _ = json.Marshal(out) // raw messages
	}
	answer(w, 200, b)
}

func (r *replay) addToCart(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Options struct {
			Tags []struct {
				Tag string `json:"tag"`
			} `json:"tags"`
		} `json:"options"`
	}
	_ = json.NewDecoder(req.Body).Decode(&in) // the contract suite sends a valid body
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	l := &label{id: fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", r.seq), status: "pending", price: replayPrice, times: map[string]time.Time{}}
	for _, tg := range in.Options.Tags {
		l.tags = append(l.tags, tg.Tag)
	}
	r.labels[l.id] = l
	answer(w, http.StatusCreated, r.cartJSON(l))
}

// cartJSON is the recorded cart answer with this label's id and tags.
func (r *replay) cartJSON(l *label) []byte {
	var m map[string]any
	if err := json.Unmarshal(r.fixture("cart_added.json"), &m); err != nil {
		r.t.Fatal(err)
	}
	tags := []map[string]any{}
	for _, tg := range l.tags {
		tags = append(tags, map[string]any{"tag": tg, "url": nil})
	}
	m["id"], m["tags"], m["status"], m["price"] = l.id, tags, l.status, json.Number(melhorenvio.FormatReais(l.price))
	b, _ := json.Marshal(m) // plain values
	return b
}

func (r *replay) listCart(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	data := []json.RawMessage{}
	for _, l := range r.labels {
		if l.status == "pending" {
			data = append(data, r.cartJSON(l))
		}
	}
	b, _ := json.Marshal(map[string]any{"current_page": 1, "last_page": 1, "data": data}) // raw messages
	answer(w, 200, b)
}

func (r *replay) removeFromCart(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.labels[req.PathValue("id")]
	switch {
	case l == nil:
		answer(w, 404, []byte(`{"message":"Not found."}`))
	case l.status != "pending":
		answer(w, 422, []byte(`{"message":"A etiqueta já foi paga."}`))
	default:
		delete(r.labels, l.id)
		answer(w, 200, []byte(`{}`))
	}
}

func stamp(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.In(replayZone).Format("2006-01-02 15:04:05")
}

var replayZone = time.FixedZone("BRT", -3*3600)

func (r *replay) orderJSON(l *label) map[string]any {
	return map[string]any{
		"id": l.id, "status": l.status, "tracking": l.tracking, "paid_at": stamp(l.times["paid"]),
		"generated_at": stamp(l.times["generated"]), "posted_at": stamp(l.times["posted"]),
		"delivered_at": stamp(l.times["delivered"]), "canceled_at": stamp(l.times["canceled"]),
	}
}

func (r *replay) order(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.labels[req.PathValue("id")]
	if l == nil {
		answer(w, 404, []byte(`{"message":"Not found."}`))
		return
	}
	b, _ := json.Marshal(r.orderJSON(l)) // plain values
	answer(w, 200, b)
}

// ids reads {"orders": [...]} and returns the labels, or false after a 404.
func (r *replay) ids(w http.ResponseWriter, req *http.Request) ([]*label, bool) {
	var in struct {
		Orders []string `json:"orders"`
	}
	_ = json.NewDecoder(req.Body).Decode(&in) // the contract suite sends a valid body
	var out []*label
	for _, id := range in.Orders {
		l := r.labels[id]
		if l == nil {
			answer(w, 404, []byte(`{"message":"Not found."}`))
			return nil, false
		}
		out = append(out, l)
	}
	return out, true
}

func (r *replay) checkout(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list, ok := r.ids(w, req)
	if !ok {
		return
	}
	var total int64
	for _, l := range list {
		total += l.price
	}
	if total > r.balance {
		answer(w, 422, r.fixture("error_balance.json"))
		return
	}
	r.balance -= total
	for _, l := range list {
		l.status, l.times["paid"] = "released", testNow
	}
	answer(w, 200, r.fixture("checkout.json"))
}

func (r *replay) generate(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list, ok := r.ids(w, req)
	if !ok {
		return
	}
	out := map[string]any{}
	for _, l := range list {
		if l.status != "released" {
			answer(w, 422, []byte(`{"message":"A etiqueta não está paga."}`))
			return
		}
		l.status, l.times["generated"] = "generated", testNow
		out[l.id] = map[string]any{"status": true, "message": nil}
	}
	b, _ := json.Marshal(out) // plain values
	answer(w, 200, b)
}

func (r *replay) print(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list, ok := r.ids(w, req)
	if !ok {
		return
	}
	for _, l := range list {
		if l.times["generated"].IsZero() {
			answer(w, 422, []byte(`{"message":"A etiqueta ainda não foi gerada."}`))
			return
		}
	}
	answer(w, 200, r.fixture("print.json"))
}

func (r *replay) tracking(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Orders []string `json:"orders"`
	}
	_ = json.NewDecoder(req.Body).Decode(&in) // the contract suite sends a valid body
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]any{}
	for _, id := range in.Orders {
		if l := r.labels[id]; l != nil {
			out[id] = r.orderJSON(l)
		}
	}
	b, _ := json.Marshal(out) // plain values
	answer(w, 200, b)
}

func (r *replay) cancel(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Order struct {
			ID string `json:"id"`
		} `json:"order"`
	}
	_ = json.NewDecoder(req.Body).Decode(&in) // the contract suite sends a valid body
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.labels[in.Order.ID]
	switch {
	case l == nil:
		answer(w, 404, []byte(`{"message":"Not found."}`))
	case l.status != "released" && l.status != "generated":
		answer(w, 200, r.fixture("cancel_refused.json"))
	default:
		r.balance += l.price
		l.status, l.times["canceled"] = "canceled", testNow
		answer(w, 200, r.fixture("cancel_ok.json"))
	}
}

// post and deliver play what Melhor Envio does on its own.
func (r *replay) post(id, code string) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.labels[id]
	l.status, l.tracking, l.times["posted"] = "posted", code, testNow
	return testNow
}

func (r *replay) deliver(id string) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := testNow.Add(72 * time.Hour)
	r.labels[id].status, r.labels[id].times["delivered"] = "delivered", at
	return at
}

func (r *replay) setBalance(cents int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.balance = cents
}

func (r *replay) setBroken(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.broken = on
}

func (r *replay) revoke() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.revoked = true
}
