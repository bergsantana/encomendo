package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas/asaasfake"
)

// Bug: the fake handed out http:// invoice URLs, which charge_attempts
// refuses (invoice_url LIKE 'https://%', as Asaas's always are), so a card
// payment against the fake failed on the dev stack and in Playwright. The
// fake now also serves its pages over TLS, with a certificate made at start.
func TestServeTLSServesTheInvoicePagesOverHTTPS(t *testing.T) {
	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cert, err := selfSigned([]string{"localhost", "fakeasaas"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	fake := asaasfake.New(asaasfake.Options{PublicURL: "https://localhost:8443"})
	srv := &http.Server{Handler: fake.Handler(), ReadHeaderTimeout: time.Second}
	go func() { _ = serveTLS(srv, listener, cert) }()
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12},
	}}
	res, err := client.Get("https://" + listener.Addr().String() + "/dev")
	if err != nil {
		t.Fatalf("GET /dev over TLS: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /dev over TLS: %d", res.StatusCode)
	}
}

func TestSelfSignedNamesEveryHostAndExpires(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	cert, err := selfSigned([]string{"localhost", "fakeasaas", "127.0.0.1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"localhost", "fakeasaas", "127.0.0.1"} {
		if err := leaf.VerifyHostname(host); err != nil {
			t.Errorf("the certificate does not name %s: %v", host, err)
		}
	}
	if !leaf.NotAfter.After(now) || leaf.NotAfter.Sub(now) > 400*24*time.Hour {
		t.Errorf("NotAfter %v: want within a year of %v", leaf.NotAfter, now)
	}
}

func TestTLSHostsSplitsTheList(t *testing.T) {
	got := tlsHosts(" localhost, fakeasaas ,,")
	if strings.Join(got, "|") != "localhost|fakeasaas" {
		t.Fatalf("tlsHosts = %q", got)
	}
	if got := tlsHosts(""); strings.Join(got, "|") != "localhost|127.0.0.1" {
		t.Fatalf("tlsHosts(\"\") = %q", got)
	}
}

// FAKEASAAS_ANTICIPATION_BP: empty reports no rates, so the API's table
// prices (ADR 0048 choice F); one rate serves 1x and installments, two are
// 1x then installments; anything else stops the fake at start.
func TestAnticipationFees(t *testing.T) {
	for value, want := range map[string]*asaasfake.AnticipationFees{
		"":          nil,
		"  ":        nil,
		"249":       {OneBP: 249, InstallmentBP: 249},
		"200,249":   {OneBP: 200, InstallmentBP: 249},
		" 180, 451": {OneBP: 180, InstallmentBP: 451},
	} {
		var opts asaasfake.Options
		if err := anticipationFees(&opts, value); err != nil {
			t.Errorf("%q: %v", value, err)
			continue
		}
		if want == nil {
			if !opts.NoAnticipationFees || opts.AnticipationFees != nil {
				t.Errorf("%q: options %+v, want no anticipation rates", value, opts)
			}
			continue
		}
		if opts.NoAnticipationFees || opts.AnticipationFees == nil || *opts.AnticipationFees != *want {
			t.Errorf("%q: options %+v, want %+v", value, opts, want)
		}
	}
	for _, bad := range []string{"abc", "0", "-1", "1,2,3", "249,", "10001"} {
		var opts asaasfake.Options
		if err := anticipationFees(&opts, bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// The dev page shows the parent account's subscriptions, which the billing
// worker and the dev stack drive with "Gerar próxima fatura".
func TestDevPageHasTheSubscriptionsSection(t *testing.T) {
	srv := httptest.NewServer(asaasfake.New(asaasfake.Options{}).Handler())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/dev")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(res.Body)
	for _, want := range []string{"Assinaturas", "Nenhuma assinatura ainda", "Webhooks da conta principal"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("/dev lacks %q", want)
		}
	}
}
