package config

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// DevPaymentAccountKey is the fixed key of the local and CI stacks, which
// seals the stores' Asaas keys there. It is in the repository, so Load
// refuses it outside development and test.
const DevPaymentAccountKey = "dev:ZGV2LW9ubHktcGF5bWVudC1hY2NvdW50LWtleS0zMmI="

// Payments configures online payments through Asaas (ADR 0039). With
// Enabled false, which is the default, nothing else is read or required:
// the admin's Pagamento section and the charge routes answer 404 and the
// worker skips the Asaas jobs (ADR 0039 section 12).
type Payments struct {
	Enabled bool
	// BaseURL is Asaas's API root with its version: https://api.asaas.com/v3,
	// the sandbox https://api-sandbox.asaas.com/v3, or the dev fake.
	BaseURL string
	// APIKey is Encomendo's own (parent) Asaas key, which opens subaccounts.
	APIKey Secret
	// WalletID is Encomendo's wallet, the receiver of the Taxa do Encomendo.
	WalletID string
	// WebhookBaseURL is the public base the stores' webhook URLs are built
	// from: https://api.encomendo.com.br, with no trailing slash.
	WebhookBaseURL string
	// AccountKeys seal the stores' Asaas keys at rest (adapter/secretbox).
	AccountKeys KeyRing
	// CardRates is the fallback table of card rates, used when Asaas does not
	// give a store's own (ADR 0039, answer 21).
	CardRates CardRates
	// AnticipationRates is the fallback table of anticipation rates, used
	// when Asaas reports none for a store, or one above 4% ao mês (ADR 0048
	// choice F).
	AnticipationRates AnticipationRates
}

// KeyRing is a set of encryption keys by id and the id that seals. Printing
// or logging it shows the ids only.
type KeyRing struct {
	current string
	keys    map[string]Secret // standard base64 of 32 bytes, kept as text
}

// CurrentID is the id of the key that seals new secrets.
func (k KeyRing) CurrentID() string { return k.current }

// IDs lists the key ids, sorted.
func (k KeyRing) IDs() []string {
	ids := make([]string, 0, len(k.keys))
	for id := range k.keys {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Keys decodes the keys for adapter/secretbox.New. Load already checked
// them, so it cannot fail on a KeyRing it returned. Call it once, at
// wiring; the bytes are the secret.
func (k KeyRing) Keys() map[string][]byte {
	out := make(map[string][]byte, len(k.keys))
	for id, s := range k.keys {
		out[id], _ = base64.StdEncoding.DecodeString(s.Value()) // checked when the ring was read
	}
	return out
}

// String shows the ids, never the keys.
func (k KeyRing) String() string { return fmt.Sprintf("keys %v, sealing with %q", k.IDs(), k.current) }

// GoString is String, for %#v.
func (k KeyRing) GoString() string { return k.String() }

// LogValue implements slog.LogValuer with the ids only.
func (k KeyRing) LogValue() slog.Value {
	return slog.GroupValue(slog.String("current", k.current), slog.Any("ids", k.IDs()))
}

// CardRates is the card rates table of ASAAS_CARD_RATES, in basis points
// (hundredths of a percent: 2,99% is 299) and cents.
type CardRates struct {
	// FixedCents is charged on every card payment.
	FixedCents int64
	// OneBP is the rate for 1x, UpToSixBP for 2 to 6x, UpToTwelveBP for 7 to 12x.
	OneBP, UpToSixBP, UpToTwelveBP int
}

// DefaultCardRates is Asaas's public table: 2,99% in full, 3,49% from 2 to
// 6x, 3,99% from 7 to 12x, plus R$ 0,49 a payment.
var DefaultCardRates = CardRates{FixedCents: 49, OneBP: 299, UpToSixBP: 349, UpToTwelveBP: 399}

// ParseCardRates reads the compact form of ASAAS_CARD_RATES:
//
//	1=2.99,2-6=3.49,7-12=3.99,fixed=0.49
//
// the percentage for 1x, for 2 to 6x and for 7 to 12x, and the amount in
// reais per payment. Every part is required, once, with at most two decimals
// and a dot.
func ParseCardRates(spec string) (CardRates, error) {
	var rates CardRates
	seen := map[string]bool{}
	for _, part := range strings.Split(spec, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || seen[name] {
			return CardRates{}, fmt.Errorf("each part is name=value, once: %q", part)
		}
		seen[name] = true
		n, err := hundredths(value)
		if err != nil {
			return CardRates{}, fmt.Errorf("%s: %w", name, err)
		}
		switch name {
		case "1":
			rates.OneBP = int(n)
		case "2-6":
			rates.UpToSixBP = int(n)
		case "7-12":
			rates.UpToTwelveBP = int(n)
		case "fixed":
			rates.FixedCents = n
		default:
			return CardRates{}, fmt.Errorf("unknown part %q: use 1, 2-6, 7-12 and fixed", name)
		}
	}
	if len(seen) != 4 {
		return CardRates{}, fmt.Errorf("want 1, 2-6, 7-12 and fixed, got %d parts", len(seen))
	}
	for name, bp := range map[string]int{"1": rates.OneBP, "2-6": rates.UpToSixBP, "7-12": rates.UpToTwelveBP} {
		if bp <= 0 || bp >= 10000 {
			return CardRates{}, fmt.Errorf("%s must be a percentage above 0 and below 100", name)
		}
	}
	if rates.UpToSixBP < rates.OneBP || rates.UpToTwelveBP < rates.UpToSixBP {
		return CardRates{}, fmt.Errorf("rates must not fall as the installments grow")
	}
	return rates, nil
}

// AnticipationRates is the table of ASAAS_ANTICIPATION_RATES: what
// anticipating a card costs a month, in basis points (2,00% is 200), for a
// card in 1x and for a card in installments.
type AnticipationRates struct {
	OneBP, InstallmentBP int
}

// DefaultAnticipationRates is ADR 0048's safety table: 2,00% ao mês in 1x
// and 2,49% ao mês in installments.
var DefaultAnticipationRates = AnticipationRates{OneBP: 200, InstallmentBP: 249}

// maxAnticipationBP is 4% ao mês, the bound above which a rate Asaas
// reports is suspect (charge.MaxAnticipationBasisPoints): the table that
// replaces it must stay within it.
const maxAnticipationBP = 400

// ParseAnticipationRates reads ASAAS_ANTICIPATION_RATES: two whole numbers
// of basis points a month, comma separated, the 1x rate first ("200,249"
// is 2,00% and 2,49% ao mês). Each is 1 to 400.
func ParseAnticipationRates(spec string) (AnticipationRates, error) {
	one, installments, ok := strings.Cut(spec, ",")
	if !ok {
		return AnticipationRates{}, fmt.Errorf("want two rates, comma separated, got %q", spec)
	}
	var rates AnticipationRates
	for _, part := range []struct {
		text string
		into *int
	}{{one, &rates.OneBP}, {installments, &rates.InstallmentBP}} {
		bp, err := strconv.Atoi(strings.TrimSpace(part.text))
		if err != nil || bp < 1 || bp > maxAnticipationBP {
			return AnticipationRates{}, fmt.Errorf("%q must be whole basis points from 1 to %d", part.text, maxAnticipationBP)
		}
		*part.into = bp
	}
	return rates, nil
}

var decimalText = regexp.MustCompile(`^(\d{1,6})(?:\.(\d{1,2}))?$`)

// hundredths reads "2.99" as 299 and "3" as 300, exactly.
func hundredths(text string) (int64, error) {
	m := decimalText.FindStringSubmatch(text)
	if m == nil {
		return 0, fmt.Errorf("%q is not a number with a dot and at most two decimals", text)
	}
	whole, _ := strconv.ParseInt(m[1], 10, 64) // the pattern allows digits only
	frac := int64(0)
	if m[2] != "" {
		frac, _ = strconv.ParseInt(m[2]+strings.Repeat("0", 2-len(m[2])), 10, 64)
	}
	return whole*100 + frac, nil
}

// payments reads the Asaas settings (ADR 0039). With ASAAS_ENABLED off
// nothing else is read, so a deployment that does not use payments needs no
// setting at all.
func (r *reader) payments(env Environment) Payments {
	p := Payments{Enabled: r.boolean("ASAAS_ENABLED", false)}
	if !p.Enabled {
		return Payments{}
	}
	p.BaseURL = strings.TrimRight(r.required("ASAAS_BASE_URL"), "/")
	p.APIKey = Secret{value: r.required("ASAAS_API_KEY")}
	p.WalletID = r.required("ASAAS_WALLET_ID")
	p.WebhookBaseURL = strings.TrimRight(r.required("ASAAS_WEBHOOK_BASE_URL"), "/")
	r.checkURL("ASAAS_BASE_URL", p.BaseURL, env)
	r.checkURL("ASAAS_WEBHOOK_BASE_URL", p.WebhookBaseURL, env)
	p.AccountKeys = r.keyRing(env, paymentKeyVars)
	p.CardRates = r.cardRates()
	p.AnticipationRates = DefaultAnticipationRates
	if spec := r.str("ASAAS_ANTICIPATION_RATES", ""); spec != "" {
		rates, err := ParseAnticipationRates(spec)
		r.check(err == nil, "ASAAS_ANTICIPATION_RATES must look like 200,249 (basis points a month, 1x then installments): %v", err)
		if err == nil {
			p.AnticipationRates = rates
		}
	}
	return p
}

// cardRates reads ASAAS_CARD_RATES, or Asaas's public table when unset.
// Online payments and billing share it (ADR 0049 C11).
func (r *reader) cardRates() CardRates {
	spec := r.str("ASAAS_CARD_RATES", "")
	if spec == "" {
		return DefaultCardRates
	}
	rates, err := ParseCardRates(spec)
	r.check(err == nil, "ASAAS_CARD_RATES must look like 1=2.99,2-6=3.49,7-12=3.99,fixed=0.49: %v", err)
	if err != nil {
		return DefaultCardRates
	}
	return rates
}

// checkURL wants an http(s) URL with a host and no query, and https outside
// a local stack, since the API key and the webhook token travel over it.
func (r *reader) checkURL(key, raw string, env Environment) {
	if raw == "" {
		return
	}
	u, err := url.Parse(raw)
	ok := err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.RawQuery == "" && u.Fragment == "" && u.User == nil
	r.check(ok, "%s must be an http(s) URL with a host, got %q", key, raw)
	r.check(!ok || env.IsLocal() || u.Scheme == "https", "%s must be https outside development, got %q", key, raw)
}

// keyVars names the variables of one key ring: the stores' Asaas keys and the
// stores' Melhor Envio tokens each have their own, so one leaked key opens
// one kind of secret.
type keyVars struct{ keys, currentID string }

var (
	paymentKeyVars  = keyVars{keys: "PAYMENT_ACCOUNT_KEYS", currentID: "PAYMENT_ACCOUNT_KEY_ID"}
	shippingKeyVars = keyVars{keys: "SHIPPING_TOKEN_KEYS", currentID: "SHIPPING_TOKEN_KEY_ID"}
)

// developmentKeys are the keys the repository publishes for local stacks.
// Every ring refuses all of them outside development and test, so a
// development key of one ring never seals another's secrets in production.
var developmentKeys = []string{DevPaymentAccountKey, DevShippingTokenKey, DevPersonalDataKey, DevMetaTokenKey}

// keyRing reads a key ring ("id:base64,id:base64", 32 bytes each) and the
// id that seals; the id may be left out when there is one key. The
// development key is refused outside development.
func (r *reader) keyRing(env Environment, v keyVars) KeyRing {
	ring := KeyRing{keys: map[string]Secret{}}
	spec := r.required(v.keys)
	for _, entry := range r.listOf(spec) {
		id, text, ok := strings.Cut(entry, ":")
		key, err := base64.StdEncoding.Strict().DecodeString(text)
		valid := ok && keyIDPattern.MatchString(id) && err == nil && len(key) == 32
		r.check(valid, "%s entry %q must be id:base64 of 32 bytes (openssl rand -base64 32), with an id of 1 to 32 letters, digits, '.', '_' or '-'", v.keys, idOf(entry))
		if !valid {
			continue
		}
		r.check(ring.keys[id].value == "", "%s lists the id %q twice", v.keys, id)
		r.check(env.IsLocal() || !isDevelopmentKey(key), "%s holds the development key %q; set one of your own", v.keys, id)
		ring.keys[id] = Secret{value: text}
	}
	ring.current = r.str(v.currentID, "")
	if ring.current == "" && len(ring.keys) == 1 {
		ring.current = ring.IDs()[0]
	}
	if spec != "" {
		r.check(ring.keys[ring.current].value != "", "%s %q must name one of %s (%v)", v.currentID, ring.current, v.keys, ring.IDs())
	}
	return ring
}

var keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

// idOf names an entry in an error without its key.
func idOf(entry string) string {
	id, _, _ := strings.Cut(entry, ":")
	if len(id) > 32 {
		id = id[:32]
	}
	return id
}

// isDevelopmentKey compares by the key's bytes, not its text: base64 has
// other spellings of the same bytes.
func isDevelopmentKey(key []byte) bool {
	for _, spec := range developmentKeys {
		_, text, _ := strings.Cut(spec, ":")
		dev, _ := base64.StdEncoding.DecodeString(text) // a constant of this package
		if bytes.Equal(key, dev) {
			return true
		}
	}
	return false
}

func (r *reader) listOf(spec string) []string {
	var out []string
	for _, part := range strings.Split(spec, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
