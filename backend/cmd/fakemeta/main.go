// Command fakemeta serves the in-memory fake of Meta
// (internal/adapter/meta/metafake) for the dev compose stack, Playwright and
// the API e2e: the Facebook Login for Business dialog, the code exchange, the
// Graph calls "Conectar a Meta" makes and those of Anúncios (ADR 0043). It
// is never built into a production image, and it has no authentication of
// its own beyond the tokens it issues: run it on a development machine
// only.
//
// Settings, from the environment:
//
//	FAKEMETA_ADDR             listen address, default :8085
//	FAKEMETA_APP_ID           the app's id; default: any is accepted
//	FAKEMETA_APP_SECRET       the app's secret: it must be the API's
//	                          META_APP_SECRET, since it checks every call's
//	                          appsecret_proof; default: no check
//	FAKEMETA_LOGIN_CONFIG_ID  the login configuration; default: any
//	FAKEMETA_TOKEN_LIFE       expires_in of the tokens, in seconds; default 0,
//	                          tokens that do not expire
//	FAKEMETA_WEBHOOK_URL      where a test form's signed leadgen webhook,
//	                          and the WhatsApp levers' webhooks, are posted:
//	                          the API's /api/v1/webhooks/meta; default:
//	                          none, the lead or event is only kept
//	FAKEMETA_WHATSAPP_CONFIG_ID  the Embedded Signup configuration
//	                          (META_WHATSAPP_CONFIG_ID); default: any
//
// The dialog is at /{version}/dialog/oauth, the levers at /dev: an outage,
// the rate limit, revoking the tokens, and for ads (ADR 0043, phase 2)
// approving or rejecting an ad, an ad account's payment issue and a day of
// results, and for Interessados (phase 3) "Enviar formulário de teste"
// (also POST /dev/leads, as JSON) and the lead forms' privacy links
// (GET /dev/leadforms). For Campanhas de WhatsApp (phase 5) it serves a fake
// JavaScript SDK at /sdk.js whose FB.login opens the fake Embedded Signup
// page (/dev/whatsapp/signup), and the levers under /dev/whatsapp:
// the state as JSON (GET /dev/whatsapp), a signup without the browser
// (POST /dev/whatsapp/signup, kind=cloud|coexistence|no_billing), a
// template's review (POST /dev/whatsapp/templates/review, id, event,
// reason), a message delivered, read or failed (POST
// /dev/whatsapp/messages/status, id, status, code), a person's reply
// such as "Parar" (POST /dev/whatsapp/messages/inbound, waba, from, text),
// a limit change (POST /dev/whatsapp/quality, waba, tier) and the payment
// method (POST /dev/whatsapp/billing, waba, ready=1|0|empty). Each answers
// JSON when asked with Accept: application/json.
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
	"strings"
	"syscall"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log, os.Getenv); err != nil {
		log.Error("fakemeta", "error", err)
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
	srv := newServer(addr, metafake.New(opts).Handler())
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Error("shutdown", "error", err)
		}
	}()
	log.Info("FAKE META — desenvolvimento: not Meta, never for production", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// settings reads the FAKEMETA_* variables.
func settings(getenv func(string) string) (metafake.Options, string, error) {
	opts := metafake.Options{
		AppID: getenv("FAKEMETA_APP_ID"), AppSecret: getenv("FAKEMETA_APP_SECRET"), LoginConfigID: getenv("FAKEMETA_LOGIN_CONFIG_ID"),
		WebhookURL: getenv("FAKEMETA_WEBHOOK_URL"), WhatsAppConfigID: getenv("FAKEMETA_WHATSAPP_CONFIG_ID"),
	}
	if u := opts.WebhookURL; u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return metafake.Options{}, "", fmt.Errorf("FAKEMETA_WEBHOOK_URL must be an http(s) address, got %q", u)
	}
	if v := getenv("FAKEMETA_TOKEN_LIFE"); v != "" {
		secs, err := strconv.ParseInt(v, 10, 64)
		if err != nil || secs < 0 {
			return metafake.Options{}, "", fmt.Errorf("FAKEMETA_TOKEN_LIFE must be a non-negative number of seconds, got %q", v)
		}
		opts.TokenLife = secs
	}
	addr := getenv("FAKEMETA_ADDR")
	if addr == "" {
		addr = ":8085"
	}
	return opts, addr, nil
}

func newServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: h,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second,
	}
}
