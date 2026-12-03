package shared

import (
	"strings"
	"testing"
)

func TestValidEmailSyntax(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", 64) + "@" + strings.Repeat("b", 186) + ".com" // 255 characters
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"plain", "dono@altarpm.com.br", true},
		{"plus and dots", "a.b+loja@sub.dominio.co", true},
		{"shortest", "x@y.io", true},
		{"local part of 64", strings.Repeat("a", 64) + "@ex.com", true},
		{"empty", "", false},
		{"no at", "dono.altarpm.com.br", false},
		{"two ats", "dono@loja@altarpm.com.br", false},
		{"no local part", "@altarpm.com.br", false},
		{"no domain", "dono@", false},
		{"domain without dot", "dono@localhost", false},
		{"empty label", "dono@altarpm..com", false},
		{"leading dot", "dono@.altarpm.com", false},
		{"trailing dot", "dono@altarpm.com.", false},
		{"space inside", "dono silva@altarpm.com", false},
		{"display name", "Dono <dono@altarpm.com>", false},
		{"control character", "dono\x00@altarpm.com", false},
		{"local part too long", strings.Repeat("a", 65) + "@ex.com", false},
		{"too long", long, false},
		{"kelvin sign", "bob@Kit.com", false},
		{"accent", "joão@example.com", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ValidEmailSyntax(tt.in); got != tt.want {
				t.Errorf("ValidEmailSyntax(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestValidEmailForm_AcceptsNonASCII(t *testing.T) {
	t.Parallel()

	if !ValidEmailForm("joão@example.com") || ValidEmailSyntax("joão@example.com") {
		t.Error("a well-formed non-ASCII address must pass the form check and fail the syntax check")
	}
}
