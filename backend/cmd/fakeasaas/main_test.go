package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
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
