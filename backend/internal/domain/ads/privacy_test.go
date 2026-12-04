package ads

import (
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestParsePrivacyURL(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"": "", "   ": "", " https://loja.com.br/privacidade ": "https://loja.com.br/privacidade",
		"HTTPS://Loja.com/p": "https://Loja.com/p",
	} {
		if got, err := ParsePrivacyURL(in); err != nil || got != want {
			t.Errorf("ParsePrivacyURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, msg := range map[string]string{
		"http://loja.com/p":        MsgPrivacyURLHTTPS,
		"loja.com/p":               MsgPrivacyURLHTTPS,
		"https://":                 MsgPrivacyURLHTTPS,
		"https://user:pw@loja.com": MsgPrivacyURLHTTPS,
		"https://loja.com/a b":     MsgPrivacyURLHTTPS,
		"https://loja.com/" + strings.Repeat("a", 190): MsgPrivacyURLTooLong,
	} {
		_, err := ParsePrivacyURL(in)
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Field != "privacyUrl" || ve.Fields[0].Message != msg {
			t.Errorf("ParsePrivacyURL(%q) = %v, want %q", in, err, msg)
		}
	}
}
