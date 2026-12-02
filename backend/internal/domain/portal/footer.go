package portal

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// FooterImageMode is how the footer photo is used.
type FooterImageMode string

// The footer photo modes.
const (
	FooterBanner     FooterImageMode = "banner"     // a strip above the footer
	FooterBackground FooterImageMode = "background" // behind it, under a black shade
)

// Limits of the footer (ADR 0037, Footer).
const (
	maxFooterAbout    = 300
	maxBannerTitle    = 80
	maxBannerText     = 240
	maxHighlightTitle = 40
	maxHighlightText  = 160
	maxHighlightNote  = 200
	maxFooterEmail    = 120
	maxSocialLinks    = 6
	minFooterShade    = 30
	maxFooterShade    = 80
	minPhoneDigits    = 10
	maxPhoneDigits    = 11
	phonePunctation   = " ()-.+"
)

const (
	msgFooterAboutLong = "Use um texto de até 300 caracteres."
	msgBannerTitleLong = "Use um texto de até 80 caracteres."
	msgBannerTextLong  = "Use um texto de até 240 caracteres."
	msgHighlightTitle  = "Use um texto de até 40 caracteres."
	msgHighlightText   = "Use um texto de até 160 caracteres."
	msgHighlightNote   = "Use um texto de até 200 caracteres."
	msgFooterEmail     = "Confira o e-mail."
	msgFooterPhone     = "Informe o telefone com DDD, com 10 ou 11 dígitos."
	msgSocialLinks     = "Use até 6 redes."
	msgSocialNetwork   = "Escolha uma rede da lista."
	msgSocialRepeated  = "Cada rede aparece uma vez só."
	msgFooterImageMode = "Escolha como usar a imagem."
	msgFooterFocal     = "Escolha um ponto da imagem do rodapé."
	msgFooterShade     = "Escolha quanto escurecer a foto, de 30 a 80 %."
	fieldFooterSocial  = "footer.social"
)

// SocialLink is one link of the footer's "Redes sociais".
type SocialLink struct {
	Network SocialNetwork
	URL     string
}

// Footer is "Rodapé": a switch for the whole footer and one per part, the
// texts the owner typed, the social links and how the footer photo is used.
// WhatsApp and the pickup address are not here: they come from the store's
// settings and "Sobre a loja", so nothing is typed twice. The zero Footer is
// no footer; a stored footer always has an ImageMode.
//
// BannerTitle and BannerText are the words over the footer photo; they are
// shown only in FooterBanner mode. The highlight ("Destaque do rodapé") is a
// band under the photo with a title, a text and a small note; it does not
// need the photo. Every part is optional and an empty part is never drawn.
type Footer struct {
	Visible     bool
	ShowBrand   bool
	ShowAbout   bool
	ShowContact bool
	ShowSocial  bool
	ShowImage   bool
	About       string // line breaks kept as "\n"
	Email       string
	Phone       string // digits only, with the area code
	Social      []SocialLink
	ImageMode   FooterImageMode
	ImageFocal  *FocalPoint
	ImageShade  *int // 30 to 80 percent of black; nil is the page's 60

	BannerTitle    string // one line, at most 80 characters
	BannerText     string // at most 240 characters, line breaks kept as "\n"
	ShowHighlight  bool
	HighlightTitle string // one line, at most 40 characters
	HighlightText  string // one line, at most 160 characters
	HighlightNote  string // one line, at most 200 characters
}

// IsZero reports whether f is no footer.
func (f Footer) IsZero() bool {
	return !f.Visible && !f.ShowBrand && !f.ShowAbout && !f.ShowContact && !f.ShowSocial && !f.ShowImage &&
		f.About == "" && f.Email == "" && f.Phone == "" && len(f.Social) == 0 && f.ImageMode == "" &&
		f.ImageFocal == nil && f.ImageShade == nil && f.BannerTitle == "" && f.BannerText == "" &&
		!f.ShowHighlight && f.HighlightTitle == "" && f.HighlightText == "" && f.HighlightNote == ""
}

func (f Footer) copy() Footer {
	f.Social = cloneOrNil(f.Social)
	f.ImageFocal = copyFocal(f.ImageFocal)
	f.ImageShade = copyInt(f.ImageShade)
	return f
}

// NormalizeFooter returns f trimmed and checked, or a ValidationError that
// lists every field that breaks a rule: "footer.about" (at most 300
// characters, line breaks kept, no other control character),
// "footer.email" (at most 120, one "@", a dot in the domain, no space),
// "footer.phone" (10 or 11 digits once spaces, brackets, hyphens, dots and
// "+" are dropped), "footer.social" (at most 6),
// "footer.social[i].network" (a SocialNetwork, each once),
// "footer.social[i].url" (ParseExternalURL for the network),
// "footer.imageMode" (empty is FooterBanner), "footer.imageFocalPoint" and
// "footer.imageShade" (30 to 80), "footer.bannerTitle" (one line, at most 80),
// "footer.bannerText" (at most 240, line breaks kept), "footer.highlightTitle"
// (one line, at most 40), "footer.highlightText" (one line, at most 160) and
// "footer.highlightNote" (one line, at most 200). The result shares nothing
// with f.
func NormalizeFooter(f Footer) (Footer, error) {
	out := f.copy()
	out.About = strings.TrimSpace(strings.ReplaceAll(f.About, "\r\n", "\n"))
	out.BannerTitle = strings.TrimSpace(f.BannerTitle)
	out.BannerText = strings.TrimSpace(strings.ReplaceAll(f.BannerText, "\r\n", "\n"))
	out.HighlightTitle = strings.TrimSpace(f.HighlightTitle)
	out.HighlightText = strings.TrimSpace(f.HighlightText)
	out.HighlightNote = strings.TrimSpace(f.HighlightNote)
	out.Email = strings.TrimSpace(f.Email)
	out.Phone = strings.Map(dropPunctuation, strings.TrimSpace(f.Phone))
	if out.ImageMode == "" {
		out.ImageMode = FooterBanner
	}
	social, socialErr := normalizeSocial(f.Social)
	out.Social = social
	if err := shared.MergeValidation(
		checkAbout(out.About), checkEmail(out.Email), checkPhone(out.Phone), socialErr,
		checkImageMode(out.ImageMode),
		checkFocal("footer.imageFocalPoint", out.ImageFocal, msgFooterFocal),
		checkPercent("footer.imageShade", out.ImageShade, minFooterShade, maxFooterShade, msgFooterShade),
		checkLine("footer.bannerTitle", out.BannerTitle, maxBannerTitle, msgBannerTitleLong),
		checkBannerText(out.BannerText),
		checkLine("footer.highlightTitle", out.HighlightTitle, maxHighlightTitle, msgHighlightTitle),
		checkLine("footer.highlightText", out.HighlightText, maxHighlightText, msgHighlightText),
		checkLine("footer.highlightNote", out.HighlightNote, maxHighlightNote, msgHighlightNote),
	); err != nil {
		return Footer{}, err
	}
	return out, nil
}

func dropPunctuation(r rune) rune {
	if strings.ContainsRune(phonePunctation, r) {
		return -1
	}
	return r
}

func checkAbout(s string) error {
	if s == "" {
		return nil
	}
	return shared.MergeValidation(checkTextRunes("footer.about", s), tooLongError("footer.about", s, maxFooterAbout, msgFooterAboutLong))
}

func checkBannerText(s string) error {
	if s == "" {
		return nil
	}
	return shared.MergeValidation(checkTextRunes("footer.bannerText", s), tooLongError("footer.bannerText", s, maxBannerText, msgBannerTextLong))
}

// checkTextRunes accepts line breaks but no other control character.
func checkTextRunes(field, s string) error {
	if hasControl(strings.ReplaceAll(s, "\n", "")) {
		return fieldError(field, msgTextControl)
	}
	return nil
}

func tooLongError(field, s string, limit int, msg string) error {
	if tooLong(s, limit) {
		return fieldError(field, msg)
	}
	return nil
}

// mailtoSpecial are the characters checkEmail refuses in an address.
const mailtoSpecial = "?&%/#,;<>\"\\"

// checkEmail is a shape check, not a mailbox check: the address is shown
// as a mailto link, never used to send anything. The characters that start
// or join mailto parameters, or escape one, are refused, so an address can
// never add a bcc, subject or body to a client's message (security review of
// ADR 0037); the store page checks the same set (StoreFooter.vue).
func checkEmail(s string) error {
	if s == "" {
		return nil
	}
	local, domain, ok := strings.Cut(s, "@")
	bad := !ok || local == "" || strings.Contains(domain, "@") || hasControl(s) ||
		strings.ContainsFunc(s, isURLSpace) || strings.ContainsAny(s, mailtoSpecial) ||
		!strings.Contains(strings.Trim(domain, "."), ".") || tooLong(s, maxFooterEmail)
	if bad {
		return fieldError("footer.email", msgFooterEmail)
	}
	return nil
}

func checkPhone(s string) error {
	if s == "" {
		return nil
	}
	n := len(s)
	if n < minPhoneDigits || n > maxPhoneDigits || strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' }) {
		return fieldError("footer.phone", msgFooterPhone)
	}
	return nil
}

func checkImageMode(m FooterImageMode) error {
	if m == FooterBanner || m == FooterBackground {
		return nil
	}
	return fieldError("footer.imageMode", msgFooterImageMode)
}

// normalizeSocial checks the social links: at most six, one per network,
// each address on its network's hosts.
func normalizeSocial(in []SocialLink) ([]SocialLink, error) {
	var out []SocialLink
	var errs []error
	if len(in) > maxSocialLinks {
		errs = append(errs, fieldError(fieldFooterSocial, msgSocialLinks))
	}
	seen := map[SocialNetwork]bool{}
	for i, l := range in {
		path := at(fieldFooterSocial, i)
		switch {
		case !l.Network.Valid():
			errs = append(errs, fieldError(path+".network", msgSocialNetwork))
		case seen[l.Network]:
			errs = append(errs, fieldError(path+".network", msgSocialRepeated))
		}
		seen[l.Network] = true
		url, err := ParseExternalURL(path+".url", l.URL, l.Network)
		errs = append(errs, err)
		out = append(out, SocialLink{Network: l.Network, URL: url})
	}
	return out, shared.MergeValidation(errs...)
}

// storedFooterIsNormal reports whether f is no footer or a footer that
// normalizing leaves as it is.
func storedFooterIsNormal(f Footer) bool {
	if f.IsZero() {
		return true
	}
	n, err := NormalizeFooter(f)
	if err != nil || len(n.Social) != len(f.Social) {
		return false
	}
	for i := range n.Social {
		if n.Social[i] != f.Social[i] {
			return false
		}
	}
	// NormalizeFooter copies the focal point and the shade and checks their
	// ranges, so only the texts and the mode can differ.
	return n.About == f.About && n.Email == f.Email && n.Phone == f.Phone && n.ImageMode == f.ImageMode &&
		n.BannerTitle == f.BannerTitle && n.BannerText == f.BannerText && n.HighlightTitle == f.HighlightTitle &&
		n.HighlightText == f.HighlightText && n.HighlightNote == f.HighlightNote
}
