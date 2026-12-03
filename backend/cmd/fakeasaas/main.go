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
//	FAKEASAAS_PARENT_KEY  the key POST /v3/accounts expects; default any
//	FAKEASAAS_TLS_ADDR    when set, also serve everything over TLS on this
//	                      address, with a certificate made at start for
//	                      FAKEASAAS_TLS_HOSTS (comma separated, default
//	                      localhost,127.0.0.1). Asaas's invoice URLs are
//	                      always https, and charge_attempts refuses any
//	                      other, so FAKEASAAS_PUBLIC_URL names this address.
//
// The pages are at /dev (accounts and payments) and /i/{id} (an invoice).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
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
	fake := asaasfake.New(asaasfake.Options{
		ParentKey: os.Getenv("FAKEASAAS_PARENT_KEY"), PublicURL: os.Getenv("FAKEASAAS_PUBLIC_URL"),
	})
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

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
