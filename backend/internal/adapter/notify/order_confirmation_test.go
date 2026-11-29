package notify

import (
	"bytes"
	"context"
	"log/slog"
	"mime"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
)

func confirmation(to string) storefront.OrderConfirmation {
	return storefront.OrderConfirmation{
		To:      to,
		Subject: "Pedido P-0231 recebido",
		Body:    "Acompanhe em https://alta.encomendo.com.br/acompanhar#token=SEGREDO-DO-LINK\n",
	}
}

func TestSendOrderConfirmation_SendsSubjectAndBodyAsGiven(t *testing.T) {
	t.Parallel()
	srv := startServer(t, nil)
	m := newMailer(t, srv.addr, slog.New(slog.DiscardHandler))

	m.SendOrderConfirmation(t.Context(), confirmation("cliente@ex.com"))
	m.Wait()

	got := srv.received()
	if len(got) != 1 || got[0].to != "cliente@ex.com" {
		t.Fatalf("received %+v; want one mail to cliente@ex.com", got)
	}
	header, body := parse(t, got[0].data)
	subject, err := new(mime.WordDecoder).DecodeHeader(header.Get("Subject"))
	if err != nil || subject != "Pedido P-0231 recebido" {
		t.Errorf("subject = %q, %v", subject, err)
	}
	if !strings.Contains(body, "https://alta.encomendo.com.br/acompanhar#token=SEGREDO-DO-LINK") {
		t.Errorf("body = %q", body)
	}
}

func TestSendOrderConfirmation_DoesNotWaitForTheServerNorTheRequest(t *testing.T) {
	t.Parallel()
	hung := startServer(t, func(s *server) { s.hang = true })
	slow := newMailer(t, hung.addr, slog.New(slog.DiscardHandler))

	start := time.Now()
	slow.SendOrderConfirmation(t.Context(), confirmation("cliente@ex.com"))
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Errorf("SendOrderConfirmation took %v against a server that does not answer", elapsed)
	}
	slow.Wait()

	srv := startServer(t, nil)
	m := newMailer(t, srv.addr, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m.SendOrderConfirmation(ctx, confirmation("cliente@ex.com"))
	m.Wait()
	if n := len(srv.received()); n != 1 {
		t.Errorf("%d mails sent after the request ended; want 1", n)
	}
}

// TestSendOrderConfirmation_NeverLogsTheBodyOrTheAddress: neither when the
// server refuses the recipient (its reply quotes the address) nor on
// success; the body carries the tracking link.
func TestSendOrderConfirmation_NeverLogsTheBodyOrTheAddress(t *testing.T) {
	t.Parallel()
	for name, reject := range map[string]bool{"refused": true, "sent": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := startServer(t, func(s *server) { s.reject = reject })
			var logs bytes.Buffer
			m := newMailer(t, srv.addr, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))

			m.SendOrderConfirmation(t.Context(), confirmation("cliente@ex.com"))
			m.Wait()

			out := logs.String()
			if reject && !strings.Contains(out, "order confirmation email not sent") {
				t.Fatalf("the failure was not logged: %q", out)
			}
			for _, secret := range []string{"cliente@ex.com", "SEGREDO-DO-LINK", "P-0231"} {
				if strings.Contains(out, secret) {
					t.Errorf("the log carries %q: %s", secret, out)
				}
			}
		})
	}
}

// TestSendOrderConfirmation_RefusesWhatIsNotAPlainAddress: a recipient
// with CR, LF or a bracket could add an SMTP command or a header; nothing is sent, and
// the log does not name it.
func TestSendOrderConfirmation_RefusesWhatIsNotAPlainAddress(t *testing.T) {
	t.Parallel()
	for _, to := range []string{"a@ex.com\r\nBcc: b@ex.com", "a@ex.com\nRCPT TO:<b@ex.com>", "a@ex.com\r", "a@ex.com> SIZE=1", "<a@ex.com>", ""} {
		srv := startServer(t, nil)
		var logs bytes.Buffer
		m := newMailer(t, srv.addr, slog.New(slog.NewTextHandler(&logs, nil)))

		m.SendOrderConfirmation(t.Context(), confirmation(to))
		m.Wait()

		if n := len(srv.received()); n != 0 {
			t.Errorf("%q: %d mails sent; want none", to, n)
		}
		if !strings.Contains(logs.String(), "order confirmation email refused") || strings.Contains(logs.String(), "b@ex.com") {
			t.Errorf("%q: log = %q", to, logs.String())
		}
	}
}
