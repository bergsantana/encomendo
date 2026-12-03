// Command fakemelhorenvio serves the in-memory fake of Melhor Envio
// (internal/adapter/melhorenvio/mefake) for the dev compose stack, Playwright
// and the API e2e. It is never built into a production image, and it has no
// authentication of its own beyond the tokens it issues: run it on a
// development machine only.
//
// Settings, from the environment:
//
//	FAKEME_ADDR           listen address, default :8083
//	FAKEME_PUBLIC_URL     the address a browser reaches it at, for label
//	                      links, such as http://localhost:8084; default: the
//	                      Host of each request
//	FAKEME_CLIENT_ID      the app's client id; default: any is accepted
//	FAKEME_CLIENT_SECRET  the app's client secret. It also signs the webhooks
//	                      the fake posts, so it must be the API's
//	                      MELHOR_ENVIO_CLIENT_SECRET.
//	FAKEME_WEBHOOK_URL    where /dev events are posted, such as
//	                      http://api:8080/api/v1/webhooks/melhor-envio;
//	                      default: events are only recorded
//	FAKEME_BALANCE_CENTS  what each connected account starts with, default
//	                      50000 (R$ 500,00)
//
// The pages are at /dev (balance, revoke, and the webhook buttons); the OAuth
// pages at /oauth/authorize (which approves at once) and /oauth/token.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio/mefake"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log, os.Getenv); err != nil {
		log.Error("fakemelhorenvio", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, getenv func(string) string) error {
	opts, addr, err := settings(getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := newServer(addr, mefake.New(opts).Handler())
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Error("shutdown", "error", err)
		}
	}()
	log.Info("FAKE MELHOR ENVIO — desenvolvimento: not Melhor Envio, never for production", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// settings reads the FAKEME_* variables.
func settings(getenv func(string) string) (mefake.Options, string, error) {
	opts := mefake.Options{
		ClientID: getenv("FAKEME_CLIENT_ID"), ClientSecret: getenv("FAKEME_CLIENT_SECRET"),
		PublicURL: getenv("FAKEME_PUBLIC_URL"), WebhookURL: getenv("FAKEME_WEBHOOK_URL"),
	}
	if v := getenv("FAKEME_BALANCE_CENTS"); v != "" {
		cents, err := strconv.ParseInt(v, 10, 64)
		if err != nil || cents < 0 {
			return mefake.Options{}, "", fmt.Errorf("FAKEME_BALANCE_CENTS must be a non-negative integer, got %q", v)
		}
		opts.BalanceCents = cents
	}
	addr := getenv("FAKEME_ADDR")
	if addr == "" {
		addr = ":8083"
	}
	return opts, addr, nil
}

func newServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: h,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second,
	}
}
