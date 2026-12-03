package shipping

import (
	"net/url"
	"strings"
)

// Carrier is a transportadora. The values are part of the API contract and
// of the shipments.carrier and supplier_orders.carrier CHECKs.
type Carrier string

// The carriers, in the order the screens list them.
const (
	CarrierCorreios Carrier = "correios"
	CarrierJadlog   Carrier = "jadlog"
	CarrierLoggi    Carrier = "loggi"
	CarrierJT       Carrier = "jet"   // J&T Express
	CarrierTotal    Carrier = "total" // Total Express
	CarrierOther    Carrier = "other" // "Outra": the name is typed
)

// Carriers returns every carrier, in the order of the constants.
func Carriers() []Carrier {
	return []Carrier{CarrierCorreios, CarrierJadlog, CarrierLoggi, CarrierJT, CarrierTotal, CarrierOther}
}

// ParseCarrier returns the carrier whose value is s, or ErrUnknownCarrier.
func ParseCarrier(s string) (Carrier, error) {
	for _, c := range Carriers() {
		if string(c) == s {
			return c, nil
		}
	}
	return "", ErrUnknownCarrier
}

// Valid reports whether c is one of the carriers.
func (c Carrier) Valid() bool {
	_, err := ParseCarrier(string(c))
	return err == nil
}

// Name returns the carrier as people say it: "Correios", "Jadlog", "Loggi",
// "J&T Express", "Total Express" and "Outra". An unknown carrier has no name.
func (c Carrier) Name() string { return factsOf(c).name }

// Site returns the carrier's public tracking page for code, and whether the
// code is in the address. The Correios page takes no code in its address, so
// the screens offer "Copiar código" and "Abrir site da transportadora"
// (ADR 0038). "Outra" has no site, and nor does an unknown carrier.
func (c Carrier) Site(code string) (string, bool) {
	f := factsOf(c)
	if f.site == "" {
		return "", false
	}
	if !f.codeInURL {
		return f.site, false
	}
	return strings.Replace(f.site, codePlaceholder, url.QueryEscape(code), 1), true
}

// NeedsRecipientDocument reports whether a Melhor Envio label of this
// carrier needs the recipient's CPF (ADR 0038 answer 11). The table lives in
// carriers_assumptions.go with a note to confirm each row in the sandbox.
func (c Carrier) NeedsRecipientDocument() bool { return factsOf(c).needsDocument }

// OneVolumePerLabel reports whether the carrier takes one volume per cart
// item (Correios, J&T, Loggi), so a label purchase makes one shipment per
// packed volume; the others take every volume in one cart item.
func (c Carrier) OneVolumePerLabel() bool { return factsOf(c).oneVolume }

// CarrierOfCompany maps Melhor Envio's company name to a Carrier, with the
// comparison case-insensitive and trimmed ("correios", "jadlog", "loggi",
// "j&t", "total express"). Any other company is CarrierOther.
func CarrierOfCompany(name string) Carrier {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "correios":
		return CarrierCorreios
	case "jadlog":
		return CarrierJadlog
	case "loggi":
		return CarrierLoggi
	case "j&t", "j&t express", "jt express", "jet":
		return CarrierJT
	case "total express", "total":
		return CarrierTotal
	default:
		return CarrierOther
	}
}
