package shipping

import (
	"cmp"
	"slices"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Source says where a quote option came from.
type Source string

// The two sources of a quote.
const (
	SourceMelhorEnvio Source = "melhor_envio"
	SourceTable       Source = "table"
)

const (
	meOptionPrefix   = "me-"
	ruleOptionPrefix = "rule-"
	maxServiceDigits = 6
)

// OptionID names an option within one quote: "me-{serviceId}" or
// "rule-{ruleId}". It is stable across quotes of the same cart, so a cached
// or a fresh quote finds the option the client chose, and it is valid as a
// cache key part.
type OptionID string

// MelhorEnvioOptionID returns the id of Melhor Envio's service serviceID.
func MelhorEnvioOptionID(serviceID string) OptionID { return OptionID(meOptionPrefix + serviceID) }

// RuleOptionID returns the id of the option a table rule makes.
func RuleOptionID(id shared.ShippingRuleID) OptionID { return OptionID(ruleOptionPrefix + id.String()) }

// ParseOptionID checks that s is "me-" and 1 to 6 digits, or "rule-" and a
// canonical lower-case UUID. It returns ErrUnknownOption otherwise.
func ParseOptionID(s string) (OptionID, error) {
	if rest, ok := strings.CutPrefix(s, meOptionPrefix); ok {
		if n := len(rest); n < 1 || n > maxServiceDigits || shared.Digits(rest) != rest {
			return "", ErrUnknownOption
		}
		return OptionID(s), nil
	}
	if rest, ok := strings.CutPrefix(s, ruleOptionPrefix); ok {
		id, err := shared.ParseShippingRuleID(rest)
		if err != nil || id.String() != rest {
			return "", ErrUnknownOption
		}
		return OptionID(s), nil
	}
	return "", ErrUnknownOption
}

// Source returns the source the id names, "" for an id that is neither.
func (o OptionID) Source() Source {
	switch {
	case strings.HasPrefix(string(o), meOptionPrefix):
		return SourceMelhorEnvio
	case strings.HasPrefix(string(o), ruleOptionPrefix):
		return SourceTable
	}
	return ""
}

// VolumeProduct is a product in a packed volume: the Parcel Ref and how many.
type VolumeProduct struct {
	Ref      string
	Quantity int
}

// Volume is one box Melhor Envio packed: its size, weight and which products.
type Volume struct {
	Package  Package
	Products []VolumeProduct
}

// Option is one quoted way to ship. Carrier is zero for a table option (the
// store's own delivery): CarrierName is then empty and ServiceName the rule's
// label.
type Option struct {
	ID          OptionID
	Source      Source
	Service     string // Melhor Envio's service id, or the rule id
	Carrier     Carrier
	CarrierName string // Melhor Envio's company name ("Correios")
	ServiceName string // "PAC", "SEDEX", or the rule label ("Entrega local")
	Price       shared.Money
	// Fee is the store's "Remuneração por postagem" inside Price (ADR 0040):
	// zero for a table option and for Melhor Envio's own answer, which the
	// quote then adds the fee to. Staff data, never sent to a client.
	Fee  shared.Money
	Days int  // business days after it is sent: the top of Melhor Envio's custom range, or the rule's
	Free bool // a table rule's "Grátis acima de" applied
	// Packed is Melhor Envio's packing of the cart for this service, for the
	// label; empty for a table option. Never sent to a client.
	Packed []Volume
}

// SortOptions orders options by price, then days, then source (table first),
// then names and id: the merged list the screens show (ADR 0038). The order
// is total, so equal quotes always list the same way.
func SortOptions(opts []Option) {
	slices.SortStableFunc(opts, func(a, b Option) int {
		return cmp.Or(
			cmp.Compare(a.Price.Cents(), b.Price.Cents()),
			cmp.Compare(a.Days, b.Days),
			cmp.Compare(sourceRank(a.Source), sourceRank(b.Source)),
			strings.Compare(a.CarrierName, b.CarrierName),
			strings.Compare(a.ServiceName, b.ServiceName),
			strings.Compare(string(a.ID), string(b.ID)),
		)
	})
}

func sourceRank(s Source) int {
	if s == SourceTable {
		return 0
	}
	return 1
}

// ProviderState says why Melhor Envio options are, or are not, in a quote.
type ProviderState string

// The states of the Melhor Envio source in one quote.
const (
	ProviderOK              ProviderState = "ok"
	ProviderOff             ProviderState = "off"              // MELHOR_ENVIO_ENABLED is off
	ProviderNotConnected    ProviderState = "not_connected"    // the store has not connected
	ProviderReconnect       ProviderState = "reconnect"        // needs_reconnect, or the token expired
	ProviderNoOrigin        ProviderState = "no_origin"        // no origin CEP
	ProviderMissingPackages ProviderState = "missing_packages" // a product has no package
	ProviderUnavailable     ProviderState = "unavailable"      // timeout (3 s), 5xx, 429, refused token
	ProviderBusy            ProviderState = "busy"             // the store page's budget for this store is spent
)

// QuoteResult is a merged quote. Missing names the products without a
// package (their Ref), only with ProviderMissingPackages.
type QuoteResult struct {
	Options  []Option
	Provider ProviderState
	Missing  []string
	HasTable bool // the store has rules at all (matching or not)
}
