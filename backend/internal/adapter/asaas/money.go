package asaas

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"
)

// ErrBadNumber means a JSON number is not a decimal Asaas could have sent.
var ErrBadNumber = errors.New("asaas: not a decimal number")

// maxNumberLen bounds what the parser looks at; real amounts have a dozen
// characters, and the bound keeps an exponent from allocating.
const maxNumberLen = 40

// ParseCents converts a decimal as Asaas writes it ("189.9", "100", "0.29",
// "1.2e2") to cents, rounding half up beyond two decimals, with exact
// arithmetic: never through a float (backend/CLAUDE.md, money).
func ParseCents(n json.Number) (int64, error) { return parseScaled(string(n), 2) }

// ParseBasisPoints converts a percentage as Asaas writes it ("2.99") to
// hundredths of a percent (299), by the same rules.
func ParseBasisPoints(n json.Number) (int, error) {
	v, err := parseScaled(string(n), feesPercentScale)
	return int(v), err
}

// parseScaled returns text × 10^scale, rounded half away from zero. The
// empty text is zero, which is what a null field decodes to.
func parseScaled(text string, scale int) (int64, error) {
	if text == "" {
		return 0, nil
	}
	if len(text) > maxNumberLen || !validNumber(text) {
		return 0, ErrBadNumber
	}
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return 0, ErrBadNumber
	}
	r.Mul(r, new(big.Rat).SetInt(pow10(scale)))
	// Round half away from zero: add or subtract half, then truncate.
	half := big.NewRat(1, 2)
	if r.Sign() < 0 {
		r.Sub(r, half)
	} else {
		r.Add(r, half)
	}
	q := new(big.Int).Quo(r.Num(), r.Denom()) // truncates toward zero
	if !q.IsInt64() {
		return 0, ErrBadNumber
	}
	return q.Int64(), nil
}

func pow10(n int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil) }

// validNumber accepts the JSON number grammar and nothing else, with an
// exponent limited to ±20.
func validNumber(s string) bool {
	rest := strings.TrimPrefix(s, "-")
	mantissa, exponent, hasExp := strings.Cut(strings.ToLower(rest), "e")
	whole, frac, hasFrac := strings.Cut(mantissa, ".")
	if !allDigits(whole) || (hasFrac && !allDigits(frac)) {
		return false
	}
	if !hasExp {
		return true
	}
	exponent = strings.TrimLeft(exponent, "+-")
	if len(exponent) > 2 || !allDigits(exponent) {
		return false
	}
	exp, _ := strconv.Atoi(exponent) // two digits at most, checked above
	return exp <= 20 && strings.Count(strings.ToLower(rest), "e") == 1 && signsOK(strings.ToLower(rest))
}

// signsOK allows a sign only right after the exponent mark.
func signsOK(s string) bool {
	for i, c := range s {
		if (c == '+' || c == '-') && (i == 0 || s[i-1] != 'e') {
			return false
		}
	}
	return true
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

// FormatCents writes cents as Asaas takes a value: a decimal with exactly
// two places ("189.90"), as a json.Number so the encoder writes it verbatim.
func FormatCents(cents int64) json.Number {
	if cents == math.MinInt64 {
		return "-92233720368547758.08" // -cents would overflow
	}
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return json.Number(fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100))
}

// money is a json.Number field read as cents: it decodes a JSON number, a
// numeric string or null, and keeps a field that is absent at zero.
type money struct{ cents int64 }

func (m *money) UnmarshalJSON(b []byte) error {
	text := strings.Trim(string(b), `"`)
	if text == "null" {
		*m = money{}
		return nil
	}
	c, err := parseScaled(text, 2)
	if err != nil {
		return fmt.Errorf("money field: %w", err)
	}
	*m = money{cents: c}
	return nil
}

// percent is a money field read as basis points.
type percent struct{ bp int }

func (p *percent) UnmarshalJSON(b []byte) error {
	text := strings.Trim(string(b), `"`)
	if text == "null" {
		*p = percent{}
		return nil
	}
	v, err := parseScaled(text, feesPercentScale)
	if err != nil {
		return fmt.Errorf("percent field: %w", err)
	}
	*p = percent{bp: int(v)}
	return nil
}

// Dates. Asaas writes a date as 2006-01-02 and a date-time as
// "2006-01-02 15:04:05", with no zone: both are Brasília time.
const (
	dateLayout     = "2006-01-02"
	dateTimeLayout = "2006-01-02 15:04:05"
)

// zone is Asaas's time zone. Brazil has had no daylight saving since 2019,
// so the fixed -03 zone is exact if the host has no zone files.
var zone = loadZone()

func loadZone() *time.Location {
	if loc, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return loc
	}
	return time.FixedZone("America/Sao_Paulo", -3*60*60)
}

// dateOf returns the calendar day of t in Asaas's zone, at midnight.
func dateOf(t time.Time) time.Time {
	y, m, d := t.In(zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, zone)
}

// parseTime reads a date or a date-time of Asaas's. Empty is the zero time.
func parseTime(text string) (time.Time, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return time.Time{}, nil
	}
	layout := dateTimeLayout
	if len(text) == len(dateLayout) {
		layout = dateLayout
	}
	t, err := time.ParseInLocation(layout, text, zone)
	if err != nil {
		return time.Time{}, fmt.Errorf("asaas date %q: %w", text, err)
	}
	return t, nil
}
