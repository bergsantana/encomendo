package portal

import (
	"strings"
	"testing"
)

func TestParseExternalURL(t *testing.T) {
	t.Parallel()
	const (
		required = "Informe o endereço."
		long     = "Use um endereço de até 200 caracteres."
		https    = "Use um endereço que comece com https://."
		check    = "Confira o endereço."
	)
	tests := []struct {
		name    string
		in      string
		network SocialNetwork
		want    string // the stored URL; "" when refused
		msg     string
	}{
		{name: "a plain https link", in: "https://loja.com.br/agenda", want: "https://loja.com.br/agenda"},
		{name: "trimmed", in: "  https://loja.com.br  ", want: "https://loja.com.br"},
		{name: "capital scheme", in: "HTTPS://loja.com.br", want: "HTTPS://loja.com.br"},
		{name: "empty", in: "  ", msg: required},
		{name: "http", in: "http://loja.com.br", msg: https},
		{name: "javascript", in: "javascript:alert(1)", msg: https},
		{name: "a space inside", in: "https://loja.com.br/a b", msg: https},
		{name: "a byte-order mark", in: "https://loja.com.br/\uFEFF", msg: https},
		{name: "too long", in: "https://loja.com.br/" + strings.Repeat("a", 181), msg: long},
		{name: "at 200", in: "https://loja.com.br/" + strings.Repeat("a", 180), want: "https://loja.com.br/" + strings.Repeat("a", 180)},
		{name: "no dot in the host", in: "https://localhost/x", msg: check},
		{name: "no host", in: "https:///path", msg: check},
		{name: "user and password", in: "https://eu:senha@loja.com.br", msg: check},
		{name: "a bad host character", in: "https://lo<ja.com.br", msg: check},
		{name: "instagram", in: "https://www.instagram.com/loja", network: SocialInstagram, want: "https://www.instagram.com/loja"},
		{name: "instagram look-alike", in: "https://instagram.com.evil.io/loja", network: SocialInstagram, msg: "Use um endereço do Instagram."},
		{name: "instagram suffix trick", in: "https://notinstagram.com/loja", network: SocialInstagram, msg: "Use um endereço do Instagram."},
		{name: "youtu.be", in: "https://youtu.be/abc", network: SocialYouTube, want: "https://youtu.be/abc"},
		{name: "x on twitter", in: "https://twitter.com/loja", network: SocialX, want: "https://twitter.com/loja"},
		{name: "x elsewhere", in: "https://loja.com.br", network: SocialX, msg: "Use um endereço do X (Twitter)."},
		{name: "site takes any host", in: "https://loja.com.br", network: SocialSite, want: "https://loja.com.br"},
		{name: "host case is ignored", in: "https://WWW.Facebook.com/loja", network: SocialFacebook, want: "https://WWW.Facebook.com/loja"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseExternalURL("strip.items[0].url", tt.in, tt.network)
			if tt.msg != "" {
				wantField(t, err, "strip.items[0].url", tt.msg)
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("ParseExternalURL = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestSocialNetwork_Valid(t *testing.T) {
	t.Parallel()
	for _, n := range []SocialNetwork{SocialInstagram, SocialFacebook, SocialTikTok, SocialYouTube, SocialX, SocialLinkedIn, SocialPinterest, SocialSite} {
		if !n.Valid() {
			t.Errorf("%s is not valid", n)
		}
	}
	if SocialNetwork("orkut").Valid() || SocialNetwork("").Valid() {
		t.Error("an unknown network is valid")
	}
}

func FuzzParseExternalURL(f *testing.F) {
	f.Add("https://loja.com.br", "")
	f.Add("https://instagram.com/x", "instagram")
	f.Add("javascript:alert(1)", "site")
	f.Add("https://a@b.com", "")
	f.Fuzz(func(t *testing.T, in, network string) {
		got, err := ParseExternalURL("url", in, SocialNetwork(network))
		if err != nil {
			return
		}
		// Whatever it accepts is an https link with no space, at most 200
		// long, and accepted again as it is.
		if !strings.HasPrefix(strings.ToLower(got), "https://") || strings.ContainsFunc(got, isURLSpace) {
			t.Fatalf("accepted %q", got)
		}
		if again, err := ParseExternalURL("url", got, SocialNetwork(network)); err != nil || again != got {
			t.Fatalf("not idempotent: %q -> %q, %v", got, again, err)
		}
	})
}
