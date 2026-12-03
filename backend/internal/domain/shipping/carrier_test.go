package shipping

import (
	"errors"
	"strings"
	"testing"
)

func TestCarrier_Site(t *testing.T) {
	t.Parallel()

	tests := []struct {
		carrier  Carrier
		code     string
		wantSite string // a prefix
		withCode bool
	}{
		{CarrierCorreios, "AA123456789BR", "https://rastreamento.correios.com.br/", false},
		{CarrierJadlog, "12345", "https://www.jadlog.com.br/", true},
		{CarrierLoggi, "ABC-12", "https://www.loggi.com/", true},
		{CarrierJT, "JT123", "https://www.jtexpress.com.br/", false},
		{CarrierTotal, "TX123", "https://totalexpress.com.br/", false},
		{CarrierOther, "XYZ123", "", false},
		{Carrier("nope"), "XYZ123", "", false},
	}
	for _, tt := range tests {
		t.Run(string(tt.carrier), func(t *testing.T) {
			t.Parallel()
			site, withCode := tt.carrier.Site(tt.code)
			if !strings.HasPrefix(site, tt.wantSite) || withCode != tt.withCode {
				t.Errorf("Site = %q, %v; want prefix %q, %v", site, withCode, tt.wantSite, tt.withCode)
			}
			if withCode && !strings.Contains(site, tt.code) {
				t.Errorf("Site = %q does not carry the code", site)
			}
			if strings.Contains(site, "{code}") {
				t.Errorf("Site = %q left the placeholder", site)
			}
		})
	}
}

func TestCarrier_SiteEscapesTheCode(t *testing.T) {
	t.Parallel()

	site, _ := CarrierJadlog.Site("a&b=c")
	if strings.Contains(site, "a&b=c") {
		t.Errorf("Site = %q put the code in unescaped", site)
	}
}

func TestCarrier_NamesAndTable(t *testing.T) {
	t.Parallel()

	names := map[Carrier]string{
		CarrierCorreios: "Correios", CarrierJadlog: "Jadlog", CarrierLoggi: "Loggi",
		CarrierJT: "J&T Express", CarrierTotal: "Total Express", CarrierOther: "Outra",
	}
	if len(Carriers()) != len(names) {
		t.Fatalf("Carriers() has %d entries, want %d", len(Carriers()), len(names))
	}
	for c, want := range names {
		if c.Name() != want || !c.Valid() {
			t.Errorf("%s: Name = %q, Valid = %v", c, c.Name(), c.Valid())
		}
	}
	if Carrier("x").Name() != "" || Carrier("x").Valid() {
		t.Error("an unknown carrier has a name or is valid")
	}
	oneVolume := map[Carrier]bool{CarrierCorreios: true, CarrierLoggi: true, CarrierJT: true}
	for _, c := range Carriers() {
		if c.OneVolumePerLabel() != oneVolume[c] {
			t.Errorf("%s OneVolumePerLabel = %v", c, c.OneVolumePerLabel())
		}
	}
	if CarrierCorreios.NeedsRecipientDocument() || !CarrierJadlog.NeedsRecipientDocument() {
		t.Error("NeedsRecipientDocument does not follow the assumptions table")
	}
}

func TestParseCarrier(t *testing.T) {
	t.Parallel()

	for _, c := range Carriers() {
		got, err := ParseCarrier(string(c))
		if err != nil || got != c {
			t.Errorf("ParseCarrier(%q) = %v, %v", c, got, err)
		}
	}
	for _, bad := range []string{"", "Correios", "sedex", " correios"} {
		if _, err := ParseCarrier(bad); !errors.Is(err, ErrUnknownCarrier) {
			t.Errorf("ParseCarrier(%q) = %v, want ErrUnknownCarrier", bad, err)
		}
	}
}

func TestCarrierOfCompany(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]Carrier{
		"Correios": CarrierCorreios, " correios ": CarrierCorreios, "JADLOG": CarrierJadlog, "Loggi": CarrierLoggi,
		"J&T": CarrierJT, "J&T Express": CarrierJT, "Total Express": CarrierTotal,
		"Azul Cargo": CarrierOther, "": CarrierOther,
	} {
		if got := CarrierOfCompany(in); got != want {
			t.Errorf("CarrierOfCompany(%q) = %q, want %q", in, got, want)
		}
	}
}
