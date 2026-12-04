package leads

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// NormalizePhone turns a phone as Meta's forms deliver it ("+55 11
// 99999-8888", "(11) 99999-8888", "5511999998888") into the digits-only
// WhatsApp form with the country code, "5511999998888". A number with no
// country code (10 or 11 digits, and no "+") gets 55; a "+" means the country
// code is already there, so "+1 415 555 0100" is refused. It returns ErrInvalidPhone when
// the result is not a number shared.ValidWhatsAppPhone accepts.
func NormalizePhone(s string) (string, error) {
	d := shared.Digits(s)
	plus := strings.HasPrefix(strings.TrimSpace(s), "+")
	if n := len(d); !plus && (n == 10 || n == 11) && d[0] != '0' {
		d = "55" + d
	}
	if !shared.ValidWhatsAppPhone(d) {
		return "", ErrInvalidPhone
	}
	return d, nil
}
