package portal

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf16"
)

// maxURL is the longest external link, in UTF-16 units as the editor counts
// them (ADR 0037, Strip).
const maxURL = 200

// The messages of externalUrlProblem in
// web/packages/storefront/src/appearance/targets.ts, word for word.
const (
	msgURLRequired = "Informe o endereço."
	msgURLTooLong  = "Use um endereço de até 200 caracteres."
	msgURLHTTPS    = "Use um endereço que comece com https://."
	msgURLCheck    = "Confira o endereço."
)

// SocialNetwork is a network of the footer's "Redes sociais".
type SocialNetwork string

// The networks, in the editor's order. SocialSite takes any host.
const (
	SocialInstagram SocialNetwork = "instagram"
	SocialFacebook  SocialNetwork = "facebook"
	SocialTikTok    SocialNetwork = "tiktok"
	SocialYouTube   SocialNetwork = "youtube"
	SocialX         SocialNetwork = "x"
	SocialLinkedIn  SocialNetwork = "linkedin"
	SocialPinterest SocialNetwork = "pinterest"
	SocialSite      SocialNetwork = "site"
)

// socialNetwork is a network's pt-BR name and the hosts its links may have
// (a subdomain of one included); no hosts means any.
type socialNetwork struct {
	network SocialNetwork
	label   string
	hosts   []string
}

// socialNetworks equal socialNetworks in targets.ts.
func socialNetworks() []socialNetwork {
	return []socialNetwork{
		{SocialInstagram, "Instagram", []string{"instagram.com"}},
		{SocialFacebook, "Facebook", []string{"facebook.com", "fb.com"}},
		{SocialTikTok, "TikTok", []string{"tiktok.com"}},
		{SocialYouTube, "YouTube", []string{"youtube.com", "youtu.be"}},
		{SocialX, "X (Twitter)", []string{"x.com", "twitter.com"}},
		{SocialLinkedIn, "LinkedIn", []string{"linkedin.com"}},
		{SocialPinterest, "Pinterest", []string{"pinterest.com", "pin.it"}},
		{SocialSite, "Site", nil},
	}
}

func lookupNetwork(n SocialNetwork) (socialNetwork, bool) {
	for _, s := range socialNetworks() {
		if s.network == n {
			return s, true
		}
	}
	return socialNetwork{}, false
}

// Valid reports whether n is one of the networks.
func (n SocialNetwork) Valid() bool {
	_, ok := lookupNetwork(n)
	return ok
}

// ParseExternalURL returns input trimmed when a store page may carry it as
// an external link, or a ValidationError on field with the editor's pt-BR
// message: it must not be empty, have at most 200 characters, start with
// "https://", hold no space, parse with a host that has a dot and carry no
// user or password. A network other than "" and SocialSite also requires the
// host to be the network's own or a subdomain of it ("Use um endereço do
// Instagram."). The link is never HTML: the page renders it as an href from
// a parsed URL (ADR 0037, Strip).
func ParseExternalURL(field, input string, network SocialNetwork) (string, error) {
	text := strings.TrimSpace(input)
	if msg := externalURLProblem(text, network); msg != "" {
		return "", fieldError(field, msg)
	}
	return text, nil
}

func externalURLProblem(text string, network SocialNetwork) string {
	switch {
	case text == "":
		return msgURLRequired
	case len(utf16.Encode([]rune(text))) > maxURL:
		return msgURLTooLong
	case strings.ContainsFunc(text, isURLSpace) || !strings.HasPrefix(strings.ToLower(text), "https://"):
		return msgURLHTTPS
	}
	u, err := url.Parse(text)
	if err != nil || u.User != nil || u.Opaque != "" || !validHost(u.Hostname()) {
		return msgURLCheck
	}
	n, _ := lookupNetwork(network)
	if len(n.hosts) > 0 && !onHosts(strings.ToLower(u.Hostname()), n.hosts) {
		return "Use um endereço do " + n.label + "."
	}
	return ""
}

// isURLSpace is JavaScript's \s: Unicode white space and the byte-order mark.
func isURLSpace(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' || unicode.IsControl(r) }

// validHost accepts a host name with a dot, made of letters, digits, hyphens
// and dots. It is stricter than a browser, never looser: the server is the
// authority.
func validHost(host string) bool {
	if !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	return !strings.ContainsFunc(host, func(r rune) bool {
		return r != '.' && r != '-' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func onHosts(host string, hosts []string) bool {
	for _, h := range hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}
