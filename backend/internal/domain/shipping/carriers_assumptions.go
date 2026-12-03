package shipping

// codePlaceholder marks where a tracking code goes in a carrier's site
// address.
const codePlaceholder = "{code}"

// carrierFacts is what the domain knows about a carrier without asking it.
type carrierFacts struct {
	name          string
	site          string // the public tracking page
	codeInURL     bool   // the address takes the code
	needsDocument bool   // a Melhor Envio label needs the recipient's CPF
	oneVolume     bool   // one cart item (and one shipment) per packed volume
}

// factsOf is the one table of carrier facts. Every row marked [confirm] is
// an assumption that step 11.14 checks against the Melhor Envio sandbox
// (docs/plans/m11-code-design.md, section 9); until then an address that
// does not take the code stays the carrier's base page, and the screens
// offer "Copiar código".
func factsOf(c Carrier) carrierFacts {
	switch c {
	case CarrierCorreios:
		// The Correios page takes no code in its address.
		return carrierFacts{name: "Correios", site: "https://rastreamento.correios.com.br/app/index.php", oneVolume: true}
	case CarrierJadlog:
		// [confirm] the tracking address and that the label needs the CPF.
		return carrierFacts{
			name: "Jadlog", site: "https://www.jadlog.com.br/jadlog/tracking?cte=" + codePlaceholder,
			codeInURL: true, needsDocument: true,
		}
	case CarrierLoggi:
		// [confirm] the tracking address and that the label needs the CPF.
		return carrierFacts{
			name: "Loggi", site: "https://www.loggi.com/rastreador/" + codePlaceholder,
			codeInURL: true, needsDocument: true, oneVolume: true,
		}
	case CarrierJT:
		// [confirm] an address that takes a code, and that the label needs the CPF.
		return carrierFacts{name: "J&T Express", site: "https://www.jtexpress.com.br/", needsDocument: true, oneVolume: true}
	case CarrierTotal:
		// [confirm] an address that takes a code, and that the label needs the CPF.
		return carrierFacts{name: "Total Express", site: "https://totalexpress.com.br/rastreamento/", needsDocument: true}
	case CarrierOther:
		return carrierFacts{name: "Outra"}
	default:
		return carrierFacts{}
	}
}
