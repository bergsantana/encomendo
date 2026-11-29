package notify

import (
	"bytes"
	"context"
	"log/slog"
	"mime"
	"strings"
	"testing"
	"time"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

func loginCode(t *testing.T, email string) appidentity.LoginCodeEmail {
	t.Helper()
	code, err := identity.ParseLoginCode("071942")
	if err != nil {
		t.Fatal(err)
	}
	return appidentity.LoginCodeEmail{To: mustEmail(t, email), Code: code}
}

// TestLoginCodeText_IsTheDesignDocumentWording: docs/product/design-document.md,
// "E-mails to clients", "Código".
func TestLoginCodeText_IsTheDesignDocumentWording(t *testing.T) {
	t.Parallel()
	code, _ := identity.ParseLoginCode("071942")
	subject, body := loginCodeText(code)
	if subject != "Seu código Encomendo: 071942" {
		t.Errorf("subject = %q", subject)
	}
	if want := "Use o código 071942 para entrar. Ele vale por 10 minutos. Se não foi você, ignore este e-mail.\n"; body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

func TestSendLoginCode_ReturnsAtOnceAndSendsTheCode(t *testing.T) {
	t.Parallel()
	srv := startServer(t, nil)
	m := newMailer(t, srv.addr, slog.New(slog.DiscardHandler))

	m.SendLoginCode(t.Context(), loginCode(t, "cliente@ex.com"))
	m.Wait()

	got := srv.received()
	if len(got) != 1 || got[0].to != "cliente@ex.com" {
		t.Fatalf("received %+v; want one mail to cliente@ex.com", got)
	}
	header, body := parse(t, got[0].data)
	subject, err := new(mime.WordDecoder).DecodeHeader(header.Get("Subject"))
	if err != nil || subject != "Seu código Encomendo: 071942" {
		t.Errorf("subject = %q, %v", subject, err)
	}
	if !strings.Contains(body, "Use o código 071942 para entrar. Ele vale por 10 minutos. Se não foi você, ignore este e-mail.") {
		t.Errorf("body = %q", body)
	}
}

func TestSendLoginCode_DoesNotWaitForTheServer(t *testing.T) {
	t.Parallel()
	srv := startServer(t, func(s *server) { s.hang = true })
	m := newMailer(t, srv.addr, slog.New(slog.DiscardHandler))

	start := time.Now()
	m.SendLoginCode(t.Context(), loginCode(t, "cliente@ex.com"))

	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Errorf("SendLoginCode took %v against a server that does not answer", elapsed)
	}
	m.Wait()
}

// TestSendLoginCode_NeverLogsTheCodeOrTheAddress: neither when the server
// refuses the recipient (its reply quotes the address) nor on success.
func TestSendLoginCode_NeverLogsTheCodeOrTheAddress(t *testing.T) {
	t.Parallel()
	for name, reject := range map[string]bool{"refused": true, "sent": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := startServer(t, func(s *server) { s.reject = reject })
			var logs bytes.Buffer
			m := newMailer(t, srv.addr, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))

			m.SendLoginCode(t.Context(), loginCode(t, "cliente@ex.com"))
			m.Wait()

			out := logs.String()
			if reject && !strings.Contains(out, "login code email not sent") {
				t.Fatalf("the failure was not logged: %q", out)
			}
			for _, secret := range []string{"cliente@ex.com", "071942"} {
				if strings.Contains(out, secret) {
					t.Errorf("the log carries %q: %s", secret, out)
				}
			}
		})
	}
}

func TestSendLoginCode_SurvivesTheEndOfTheRequest(t *testing.T) {
	t.Parallel()
	srv := startServer(t, nil)
	m := newMailer(t, srv.addr, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	m.SendLoginCode(ctx, loginCode(t, "cliente@ex.com"))
	m.Wait()

	if n := len(srv.received()); n != 1 {
		t.Errorf("%d mails sent after the request ended; want 1", n)
	}
}
