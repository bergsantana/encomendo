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
//
// The pages are at /dev (accounts and payments) and /i/{id} (an invoice).
package main

import (
	"context"
	"errors"
	"log/slog"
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
	srv := &http.Server{
		Addr: addr, Handler: fake.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Error("shutdown", "error", err)
		}
	}()
	log.Info("FAKE ASAAS — desenvolvimento: not Asaas, never for production", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
