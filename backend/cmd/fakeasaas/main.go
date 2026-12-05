// Command fakeasaas serves the in-memory fake of Asaas's API
// (internal/adapter/asaas/asaasfake) for the dev compose stack and for
// Playwright. It is never built into a production image, and it has no
// authentication of its own beyond the fake's API keys: run it on a
// development machine only.
//
// Settings, from the environment:
//
//	FAKEASAAS_ADDR        listen address, default :8082
//	FAKEASAAS_PUBLIC_URL  the address a browser reaches it at, for invoice
//	                      links, such as http://localhost:8082; default: the
//	                      Host of each request
//	FAKEASAAS_PARENT_KEY  the key POST /v3/accounts expects, and the key of
//	                      Encomendo's own account, which also reaches the
//	                      customers, subscriptions, payments, webhooks and
//	                      fees APIs (ADR 0049 section 10); default any
//	FAKEASAAS_TLS_ADDR    when set, also serve everything over TLS on this
//	                      address, with a certificate made at start for
//	                      FAKEASAAS_TLS_HOSTS (comma separated, default
//	                      localhost,127.0.0.1). Asaas's invoice URLs are
//	                      always https, and charge_attempts refuses any
//	                      other, so FAKEASAAS_PUBLIC_URL names this address.
//	FAKEASAAS_ANTICIPATION_BP
//	                      the monthly anticipation rates GET /myAccount/fees
//	                      reports, in basis points: "249" for 1x and
//	                      installments alike, or "200,249" for 1x, then
//	                      installments. Empty reports none, so the API prices
//	                      with ASAAS_ANTICIPATION_RATES, its table (ADR 0048
//	                      choice F); a rate above 400 is the suspect case.
//
// The pages are at /dev (accounts, subscriptions and payments, with the dev
// actions "Gerar próxima fatura", overdue, pay by Pix, boleto or card,
// refund and charge back) and /i/{id} (an invoice, where a payment with no
// method chosen offers Pix, boleto and card).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas/asaasfake"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("fakeasaas", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	addr := env("FAKEASAAS_ADDR", ":8082")
	opts := asaasfake.Options{ParentKey: os.Getenv("FAKEASAAS_PARENT_KEY"), PublicURL: os.Getenv("FAKEASAAS_PUBLIC_URL")}
	if err := anticipationFees(&opts, os.Getenv("FAKEASAAS_ANTICIPATION_BP")); err != nil {
		return err
	}
	fake := asaasfake.New(opts)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := newServer(addr, fake.Handler())
	servers := []*http.Server{srv}
	errs := make(chan error, 2)
	if tlsAddr := os.Getenv("FAKEASAAS_TLS_ADDR"); tlsAddr != "" {
		secure, err := startTLS(ctx, tlsAddr, fake.Handler(), errs)
		if err != nil {
			return err
		}
		servers = append(servers, secure)
		log.Info("FAKE ASAAS over TLS, with a certificate made at start", "addr", tlsAddr)
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, s := range servers {
			if err := s.Shutdown(shutdown); err != nil {
				log.Error("shutdown", "error", err)
			}
		}
	}()
	log.Info("FAKE ASAAS — desenvolvimento: not Asaas, never for production", "addr", addr)
	go func() { errs <- srv.ListenAndServe() }()
	if err := <-errs; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: h,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second,
	}
}

// startTLS serves h over TLS on addr with a certificate made now for
// FAKEASAAS_TLS_HOSTS; a failure to serve is sent on errs.
func startTLS(ctx context.Context, addr string, h http.Handler, errs chan<- error) (*http.Server, error) {
	cert, err := selfSigned(tlsHosts(os.Getenv("FAKEASAAS_TLS_HOSTS")), time.Now())
	if err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	srv := newServer(addr, h)
	go func() { errs <- serveTLS(srv, listener, cert) }()
	return srv, nil
}

// anticipationFees sets the anticipation rates of opts from
// FAKEASAAS_ANTICIPATION_BP: none when empty, one rate for 1x and
// installments alike, or two, comma separated.
func anticipationFees(opts *asaasfake.Options, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		opts.NoAnticipationFees = true
		return nil
	}
	parts := strings.Split(value, ",")
	if len(parts) > 2 {
		return fmt.Errorf("FAKEASAAS_ANTICIPATION_BP %q: want one rate or two, comma separated", value)
	}
	var rates []int
	for _, p := range parts {
		bp, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || bp < 1 || bp > 10000 {
			return fmt.Errorf("FAKEASAAS_ANTICIPATION_BP %q: each rate is 1 to 10000 basis points", value)
		}
		rates = append(rates, bp)
	}
	opts.AnticipationFees = &asaasfake.AnticipationFees{OneBP: rates[0], InstallmentBP: rates[len(rates)-1]}
	return nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
