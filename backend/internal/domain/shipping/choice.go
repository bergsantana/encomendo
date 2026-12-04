package shipping

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MaxChoiceDays is the longest delivery time a quoted option may carry.
const MaxChoiceDays = 90

// Choice is the option an order took, snapshotted with where to and when it
// was quoted (ADR 0038). LinesKey is order.LinesKey of the lines it was
// quoted for: when the order's lines differ, the screens offer "Os itens
// mudaram. Recalcular frete?".
type Choice struct {
	Option     Option // Packed and Free are not kept
	PostalCode string
	QuotedAt   time.Time
	LinesKey   string
}

// NewChoice checks the snapshot and drops the option's Packed volumes and its
// Free flag (how the quote was shown; no column keeps it). The posting fee is
// kept, always in BRL (zero when the option has none). It returns
// ErrInvalidChoice for an option whose id does not match its source, that
// has no service, a price below zero or not in BRL, a fee below zero, above
// the price, in another currency or on a table option (ADR 0040), days
// outside 0 to 90, a Melhor Envio option without a known carrier, a table
// option with one, a CEP that is not 8 digits, a zero quoted time or a
// LinesKey that is not 64 lower-case hex digits.
func NewChoice(o Option, cep string, at time.Time, linesKey string) (Choice, error) {
	bad := func(why string) (Choice, error) {
		return Choice{}, fmt.Errorf("%s: %w", why, ErrInvalidChoice)
	}
	switch {
	case o.Source != SourceMelhorEnvio && o.Source != SourceTable:
		return bad("unknown source")
	case o.ID.Source() != o.Source:
		return bad("option id does not match its source")
	case o.Service == "":
		return bad("no service")
	case o.Price.Currency() != Currency || o.Price.IsNegative():
		return bad("price is not a non-negative amount in BRL")
	case !validFee(o):
		return bad("the posting fee is not between zero and the price, or is on a table option")
	case o.Days < 0 || o.Days > MaxChoiceDays:
		return bad("days out of range")
	case o.Source == SourceMelhorEnvio && !o.Carrier.Valid():
		return bad("a Melhor Envio option needs a carrier")
	case o.Source == SourceTable && o.Carrier != "":
		return bad("a table option has no carrier")
	case at.IsZero():
		return bad("no quoted time")
	case !validLinesKey(linesKey):
		return bad("lines key is not a SHA-256 hex")
	}
	n, ok := shared.NormalizeCEP(cep)
	if !ok || n != cep {
		return bad("CEP is not 8 digits")
	}
	o.Packed, o.Free, o.Fee = nil, false, brl(o.Fee.Cents())
	return Choice{Option: o, PostalCode: cep, QuotedAt: at, LinesKey: linesKey}, nil
}

// validFee reports whether o's posting fee is a part of its price: in BRL
// (or the zero value, no fee), from zero to the price, and zero on a table
// option, whose price the store sets itself (ADR 0040).
func validFee(o Option) bool {
	f := o.Fee
	switch {
	case f.Currency() != "" && f.Currency() != Currency:
		return false
	case f.IsNegative() || f.Cents() > o.Price.Cents():
		return false
	}
	return o.Source == SourceMelhorEnvio || f.IsZero()
}

func validLinesKey(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		if (s[i] < '0' || s[i] > '9') && (s[i] < 'a' || s[i] > 'f') {
			return false
		}
	}
	return true
}
