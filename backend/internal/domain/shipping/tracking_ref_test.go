package shipping

import (
	"strings"
	"testing"
)

func TestNewTrackingRef(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		carrier     string
		carrierName string
		code        string
		field       string // "" when valid
		message     string
		wantCode    string
		wantName    string
	}{
		{name: "correios", carrier: "correios", code: "aa123456789br", wantCode: "AA123456789BR", wantName: "Correios"},
		{name: "correios trimmed", carrier: "correios", code: "  AA123456789BR \n", wantCode: "AA123456789BR", wantName: "Correios"},
		{name: "jadlog with hyphen", carrier: "jadlog", code: "ab-1234", wantCode: "AB-1234", wantName: "Jadlog"},
		{name: "name dropped for a listed carrier", carrier: "loggi", carrierName: "Outro", code: "LOG1234", wantCode: "LOG1234", wantName: "Loggi"},
		{name: "other with its name", carrier: "other", carrierName: " Rapidão ", code: "RAP1234", wantCode: "RAP1234", wantName: "Rapidão"},
		{name: "four characters", carrier: "other", carrierName: "X", code: "AB12", wantCode: "AB12", wantName: "X"},
		{name: "forty characters", carrier: "jadlog", code: strings.Repeat("A", 40), wantCode: strings.Repeat("A", 40), wantName: "Jadlog"},

		{name: "unknown carrier", carrier: "sedex", code: "ABCD1234", field: "carrier", message: "Escolha a transportadora."},
		{name: "no carrier", carrier: "", code: "ABCD1234", field: "carrier", message: "Escolha a transportadora."},
		{name: "other without a name", carrier: "other", code: "ABCD1234", field: "carrierName", message: "Informe o nome da transportadora."},
		{name: "other blank name", carrier: "other", carrierName: "   ", code: "ABCD1234", field: "carrierName", message: "Informe o nome da transportadora."},
		{name: "other control in name", carrier: "other", carrierName: "A\x00B", code: "ABCD1234", field: "carrierName", message: "Informe o nome da transportadora."},
		{name: "other long name", carrier: "other", carrierName: strings.Repeat("a", 41), code: "ABCD1234", field: "carrierName", message: "Use um nome de até 40 caracteres."},
		{name: "empty code", carrier: "jadlog", code: "", field: "trackingCode", message: "Informe o código de rastreio."},
		{name: "blank code", carrier: "jadlog", code: "   ", field: "trackingCode", message: "Informe o código de rastreio."},
		{name: "short code", carrier: "jadlog", code: "ABC", field: "trackingCode", message: "Use só letras, números e hífen, até 40 caracteres."},
		{name: "long code", carrier: "jadlog", code: strings.Repeat("A", 41), field: "trackingCode", message: "Use só letras, números e hífen, até 40 caracteres."},
		{name: "space inside", carrier: "jadlog", code: "AB 1234", field: "trackingCode", message: "Use só letras, números e hífen, até 40 caracteres."},
		{name: "symbol", carrier: "jadlog", code: "AB_1234", field: "trackingCode", message: "Use só letras, números e hífen, até 40 caracteres."},
		{name: "unicode lookalike is not folded", carrier: "jadlog", code: "ABCıD123", field: "trackingCode", message: "Use só letras, números e hífen, até 40 caracteres."},
		{name: "correios wrong shape", carrier: "correios", code: "ABCD1234", field: "trackingCode", message: "Confira o código: os dos Correios são como AA123456789BR."},
		{name: "correios digits first", carrier: "correios", code: "12AA3456789BR", field: "trackingCode", message: "Confira o código: os dos Correios são como AA123456789BR."},
		{name: "correios too long", carrier: "correios", code: "AA123456789BRX", field: "trackingCode", message: "Confira o código: os dos Correios são como AA123456789BR."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := NewTrackingRef(tt.carrier, tt.carrierName, tt.code)
			if tt.field != "" {
				assertField(t, err, tt.field, tt.message)
				if !got.IsZero() {
					t.Errorf("ref = %+v with an error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			if got.Code() != tt.wantCode || got.CarrierName() != tt.wantName || got.IsZero() || got.Carrier() != Carrier(tt.carrier) {
				t.Errorf("ref = %q %q %q", got.Carrier(), got.CarrierName(), got.Code())
			}
		})
	}
}

func TestNewTrackingRef_ListsEveryBadField(t *testing.T) {
	t.Parallel()

	_, err := NewTrackingRef("nope", "", "")
	got := fieldMessages(t, err)
	if got["carrier"] == "" || got["trackingCode"] == "" {
		t.Errorf("fields = %v, want carrier and trackingCode", got)
	}
}

func TestTrackingRef_Restore(t *testing.T) {
	t.Parallel()

	r := RestoreTrackingRef(CarrierCorreios, "Correios", "")
	if r.IsZero() || r.Code() != "" || r.CarrierName() != "Correios" {
		t.Errorf("a label ref without a code = %+v", r)
	}
	if !(TrackingRef{}).IsZero() {
		t.Error("the zero ref is not zero")
	}
	if site, withCode := RestoreTrackingRef(CarrierLoggi, "Loggi", "ABC123").Site(); !withCode || !strings.HasSuffix(site, "ABC123") {
		t.Errorf("Site = %q, %v", site, withCode)
	}
}

// FuzzNewTrackingRef checks the invariant every accepted code keeps: only
// A-Z, 0-9 and hyphen, 4 to 40 long, and unchanged by a second parse.
func FuzzNewTrackingRef(f *testing.F) {
	f.Add("correios", "", "aa123456789br")
	f.Add("other", "Rápido", "ab-12")
	f.Add("jadlog", "", "ABCıD123")
	f.Fuzz(func(t *testing.T, carrier, name, code string) {
		ref, err := NewTrackingRef(carrier, name, code)
		if err != nil {
			return
		}
		c := ref.Code()
		if len(c) < 4 || len(c) > 40 || !codeChars(c) {
			t.Fatalf("accepted code %q", c)
		}
		again, err := NewTrackingRef(string(ref.Carrier()), ref.CarrierName(), c)
		if err != nil || again.Code() != c {
			t.Fatalf("second parse of %q = %+v, %v", c, again, err)
		}
	})
}
