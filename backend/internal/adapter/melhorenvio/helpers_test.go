package melhorenvio_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
)

const (
	testSecret   = "app-client-secret-xyz"
	testRedirect = "https://admin.example.test/api/v1/shipping/melhor-envio/callback"
)

// testNow is a whole second in Brasília time (15:30:00 -03:00).
var testNow = time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC)

// fixture reads a recorded answer from testdata/.
func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// newClient builds a Client for the server with no wait before a retry.
func newClient(t testing.TB, baseURL string, mod ...func(*melhorenvio.Options)) *melhorenvio.Client {
	t.Helper()
	opts := melhorenvio.Options{
		BaseURL: baseURL, ClientID: "client-id-1", ClientSecret: melhorenvio.StaticSecret(testSecret),
		RedirectURL: testRedirect, Contact: "contato@encomendo.com.br",
		RetryDelay: func() time.Duration { return 0 },
	}
	for _, m := range mod {
		m(&opts)
	}
	c, err := melhorenvio.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// seen is one request a test server received.
type seen struct {
	Method, Path, EscapedPath, RawQuery string
	Header                              http.Header
	Body                                []byte
}

// recorder is an httptest server that records requests and answers with fn.
type recorder struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []seen
}

func newRecorder(t testing.TB, fn func(w http.ResponseWriter, r *http.Request, n int)) *recorder {
	t.Helper()
	rec := &recorder{}
	rec.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test server: a short read only fails the assertion that uses it
		rec.mu.Lock()
		rec.reqs = append(rec.reqs, seen{r.Method, r.URL.Path, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Clone(), body})
		n := len(rec.reqs)
		rec.mu.Unlock()
		fn(w, r, n)
	}))
	t.Cleanup(rec.Close)
	return rec
}

func (r *recorder) requests() []seen {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]seen(nil), r.reqs...)
}

func (r *recorder) count() int { return len(r.requests()) }

// answer writes a JSON answer.
func answer(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // a test server
}

var token = appshipping.NewSecret("tok-secret-123")
