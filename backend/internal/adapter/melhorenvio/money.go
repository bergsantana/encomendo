package melhorenvio

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrBadNumber means a text is not a decimal Melhor Envio could have sent,
// or has more precision than the unit allows.
var ErrBadNumber = errors.New("melhorenvio: not a valid decimal number")

// maxNumberLen bounds what the parser looks at; real amounts have a dozen
// characters, and the bound keeps a hostile answer from allocating.
const maxNumberLen = 24

// ParseCents converts a price as Melhor Envio writes it ("23.50", "7", "0.5")
// to cents by string arithmetic, never through a float. At most two decimals
// are allowed: more digits are accepted only when they are zeros ("23.500"),
// and anything else is ErrBadNumber, so no amount is silently rounded.
func ParseCents(s string) (int64, error) { return parseDecimal(s, 2, false) }

// FormatReais writes cents as Melhor Envio takes a value: a decimal with
// exactly two places ("23.50"). A negative amount keeps its sign.
func FormatReais(cents int64) string {
	if cents == math.MinInt64 {
		return "-92233720368547758.08" // -cents would overflow
	}
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

// GramsToKg writes a weight in grams as decimal kilograms with three places
// (350 is "0.350"), which is how Melhor Envio takes a weight. No float is
// involved, so 1 g is exactly "0.001".
func GramsToKg(grams int) string {
	return fmt.Sprintf("%d.%03d", grams/1000, grams%1000)
}

// KgToGrams converts decimal kilograms ("0.35", "1", 0.3005) to whole grams,
// rounding a fraction of a gram up so a package is never recorded lighter
// than it is.
func KgToGrams(s string) (int, error) {
	v, err := parseDecimal(s, 3, true)
	return int(v), err
}

// CmCeil converts a length in centimetres as Melhor Envio writes it ("11",
// "11.5") to whole centimetres, rounding up.
func CmCeil(s string) (int, error) {
	v, err := parseDecimal(s, 0, true)
	return int(v), err
}

// parseDecimal returns text × 10^scale. A fraction beyond scale places is
// rounded up when roundUp is set; otherwise it must be all zeros. Only plain
// decimals are read: an optional sign, digits, and an optional fraction.
func parseDecimal(s string, scale int, roundUp bool) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxNumberLen {
		return 0, ErrBadNumber
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	if !allDigits(whole) || (strings.Contains(s, ".") && !allDigits(frac)) {
		return 0, ErrBadNumber
	}
	keep, extra := frac, ""
	if len(frac) > scale {
		keep, extra = frac[:scale], frac[scale:]
	}
	up := strings.Trim(extra, "0") != ""
	if up && !roundUp {
		return 0, ErrBadNumber
	}
	digits := strings.TrimLeft(whole+keep+strings.Repeat("0", scale-len(keep)), "0")
	if digits == "" {
		digits = "0"
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n > 1<<53 {
		return 0, ErrBadNumber
	}
	if up {
		n++
	}
	if neg {
		n = -n
	}
	return n, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// decimal is a JSON field that Melhor Envio writes as a number or as a
// string ("23.50" and 23.5 both occur), kept as text so no float is made.
// null and "" decode to the empty text, which Cents reads as zero.
type decimal string

// UnmarshalJSON implements json.Unmarshaler.
func (d *decimal) UnmarshalJSON(b []byte) error {
	t := strings.TrimSpace(string(b))
	switch {
	case t == "null":
		*d = ""
	case strings.HasPrefix(t, `"`):
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*d = decimal(strings.TrimSpace(s))
	default:
		if _, err := strconv.ParseFloat(t, 64); err != nil { // validates the literal only; the value is never used
			return ErrBadNumber
		}
		*d = decimal(t)
	}
	return nil
}

// Empty reports whether the field was absent, null or "".
func (d decimal) Empty() bool { return d == "" }

// Cents reads the field as a price; an empty field is zero.
func (d decimal) Cents() (int64, error) {
	if d == "" {
		return 0, nil
	}
	return ParseCents(string(d))
}

// Grams reads the field as kilograms; an empty field is zero.
func (d decimal) Grams() (int, error) {
	if d == "" {
		return 0, nil
	}
	return KgToGrams(string(d))
}

// Cm reads the field as centimetres, rounded up; an empty field is zero.
func (d decimal) Cm() (int, error) {
	if d == "" {
		return 0, nil
	}
	return CmCeil(string(d))
}
