package asaas_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// parentKey is the key the tests give the adapter for opening accounts.
const parentKey = "$aact_hmlg_PARENT-KEY-0000"

// zone is Brasília time without needing zone files on the host.
var zone = time.FixedZone("America/Sao_Paulo", -3*60*60)

// testNow is the day the fixtures were written on (dueDate 2026-12-02).
var testNow = time.Date(2026, 12, 2, 12, 0, 0, 0, zone)

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// recorded is one request the fixture server saw.
type recorded struct {
	Method, Path, Query string
	Header              http.Header
	Body                []byte
}

func (r recorded) json(t testing.TB) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body, &m); err != nil {
		t.Fatalf("request body is not JSON: %v\n%s", err, r.Body)
	}
	return m
}

// kind is which payment of the fixtures a call is about.
type kind struct {
	paid, deleted bool
	refund        string // "", "partial" or "full"
}

// fixtureServer serves the canned answers of testdata, which copy the shapes
// of docs/plans/m10-asaas-api-notes.md, and keeps just enough state (paid,
// deleted, refunded) to answer in order.
type fixtureServer struct {
	t   testing.TB
	srv *httptest.Server

	mu       sync.Mutex
	requests []recorded
	state    map[string]*kind // "pix", "card1x", "card12x"
	approved bool
	antic    bool

	keyAtRoot      bool
	noFees         bool
	noAnticipation bool
}

func newFixtureServer(t testing.TB) *fixtureServer {
	f := &fixtureServer{t: t, state: map[string]*kind{"pix": {}, "card1x": {}, "card12x": {}}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fixtureServer) client(t testing.TB, mutate ...func(*asaas.Config)) *asaas.Client {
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
	return c
}

func (f *fixtureServer) last(method, path string) recorded {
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

func (f *fixtureServer) count(method, path string) int {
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

// pay is the harness's way to make the provider receive a payment.
func (f *fixtureServer) pay(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state[kindOf(id)].paid = true
}

func kindOf(id string) string {
	switch {
	case strings.HasPrefix(id, "pay_1_inst"):
		return "card12x"
	case strings.HasPrefix(id, "pay_1_card1x"):
		return "card1x"
	}
	return "pix"
}

func write(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (f *fixtureServer) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), body})
	f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/v3")
	route := r.Method + " " + path
	switch {
	case route == "POST /accounts":
		f.account(w)
	case route == "GET /myAccount/status":
		f.status(w)
	case route == "GET /myAccount/fees":
		f.fees(w)
	case strings.HasSuffix(path, "/anticipations/configurations"):
		f.anticipation(w, r, body)
	case route == "POST /customers":
		f.customer(w, body)
	case route == "POST /payments":
		f.createPayment(w, body)
	case strings.HasSuffix(path, "/pixQrCode"):
		write(w, 200, fixture(f.t, "pix_qrcode.json"))
	case strings.HasPrefix(path, "/installments/"):
		f.installment(w, r, path)
	case strings.HasPrefix(path, "/payments/"):
		f.payment(w, r, path, body)
	default:
		write(w, 404, []byte(`{"errors":[{"code":"not_found","description":"Recurso não encontrado."}]}`))
	}
}

func (f *fixtureServer) account(w http.ResponseWriter) {
	if f.keyAtRoot {
		write(w, 200, fixture(f.t, "account_created_root.json"))
		return
	}
	write(w, 200, fixture(f.t, "account_created_nested.json"))
}

func (f *fixtureServer) status(w http.ResponseWriter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.approved {
		write(w, 200, fixture(f.t, "account_status_approved.json"))
		return
	}
	write(w, 200, fixture(f.t, "account_status_pending_documents.json"))
}

func (f *fixtureServer) fees(w http.ResponseWriter) {
	if f.noFees {
		write(w, 404, []byte(`{"errors":[{"code":"not_found","description":"Recurso não encontrado."}]}`))
		return
	}
	write(w, 200, fixture(f.t, "fees.json"))
}

func (f *fixtureServer) anticipation(w http.ResponseWriter, r *http.Request, body []byte) {
	if f.noAnticipation {
		write(w, 404, []byte(`{"errors":[{"code":"not_found","description":"Recurso não encontrado."}]}`))
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodPut {
		var in struct {
			Enabled bool `json:"creditCardAutomaticEnabled"`
		}
		_ = json.Unmarshal(body, &in) // a bad body leaves the switch where it was
		f.antic = in.Enabled
	}
	if f.antic {
		write(w, 200, fixture(f.t, "anticipation_on.json"))
		return
	}
	write(w, 200, fixture(f.t, "anticipation_off.json"))
}

func (f *fixtureServer) customer(w http.ResponseWriter, body []byte) {
	var in struct {
		CPFCNPJ string `json:"cpfCnpj"`
	}
	_ = json.Unmarshal(body, &in) // an unreadable body has no document and is refused below
	if in.CPFCNPJ == "" {
		write(w, 400, []byte(`{"errors":[{"code":"invalid_cpfCnpj","description":"O CPF/CNPJ do cliente deve ser informado."}]}`))
		return
	}
	write(w, 200, fixture(f.t, "customer.json"))
}

func (f *fixtureServer) createPayment(w http.ResponseWriter, body []byte) {
	var in struct {
		BillingType      string      `json:"billingType"`
		Value            json.Number `json:"value"`
		TotalValue       json.Number `json:"totalValue"`
		InstallmentCount int         `json:"installmentCount"`
		Callback         *struct{}   `json:"callback"`
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		write(w, 400, fixture(f.t, "error_value.json"))
		return
	}
	amount := in.Value
	if amount == "" {
		amount = in.TotalValue
	}
	if v, _ := strconv.ParseFloat(string(amount), 64); v < 5 {
		write(w, 400, fixture(f.t, "error_value.json"))
		return
	}
	switch {
	case in.InstallmentCount >= 2:
		var list struct {
			Data []json.RawMessage `json:"data"`
		}
		_ = json.Unmarshal(fixture(f.t, "installment_card12x_pending.json"), &list) // a fixture, valid by construction
		write(w, 200, list.Data[0])
	case in.BillingType == "CREDIT_CARD":
		write(w, 200, fixture(f.t, "payment_card1x_pending.json"))
	default:
		write(w, 200, fixture(f.t, "payment_pix_pending.json"))
	}
}

// stateName picks the fixture suffix for what happened to a payment.
func (k *kind) stateName() string {
	switch {
	case k.refund == "full":
		return "refunded_full"
	case k.refund == "partial":
		return "refunded_partial"
	case k.deleted:
		return "deleted"
	case k.paid:
		return "paid"
	}
	return "pending"
}

func (f *fixtureServer) payment(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	rest := strings.TrimPrefix(path, "/payments/")
	id, tail, _ := strings.Cut(rest, "/")
	k := kindOf(id)
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.state[k]
	if id == "pay_does_not_exist" {
		write(w, 404, []byte(`{"errors":[{"code":"not_found","description":"Recurso não encontrado."}]}`))
		return
	}
	switch {
	case r.Method == http.MethodDelete:
		st.deleted = true
		write(w, 200, fixture(f.t, "delete_payment.json"))
	case r.Method == http.MethodPost && tail == "refund":
		var in struct {
			Value json.Number `json:"value"`
		}
		_ = json.Unmarshal(body, &in) // no value is a full refund
		partial := in.Value != "" && st.refund == ""
		st.refund = "full"
		if partial {
			st.refund = "partial"
		}
		write(w, 200, fixture(f.t, "payment_"+k+"_"+st.stateName()+".json"))
	default:
		write(w, 200, fixture(f.t, "payment_"+k+"_"+st.stateName()+".json"))
	}
}

func (f *fixtureServer) installment(w http.ResponseWriter, r *http.Request, path string) {
	rest := strings.TrimPrefix(path, "/installments/")
	_, tail, _ := strings.Cut(rest, "/")
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.state["card12x"]
	switch {
	case r.Method == http.MethodDelete:
		st.deleted = true
		write(w, 200, fixture(f.t, "delete_installment.json"))
	case r.Method == http.MethodPost && tail == "refund":
		st.refund = "full"
		write(w, 200, fixture(f.t, "installment_refund.json"))
	default:
		write(w, 200, fixture(f.t, "installment_card12x_"+strings.TrimSuffix(st.stateName(), "_full")+".json"))
	}
}

func readAll(r *http.Request) string {
	b, _ := io.ReadAll(r.Body) // a broken body reads as what arrived
	return string(b)
}
