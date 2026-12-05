package order

import (
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// Origin is where an order was made. The values are part of the API
// contract and of the orders.origin column.
type Origin string

// The origins.
const (
	OriginAdmin Origin = "admin" // "Novo pedido", made by the team (ADR 0030)
	OriginStore Origin = "store" // a Pedido da loja, placed on the store page (ADR 0033)
)

// Valid reports whether o is a known origin.
func (o Origin) Valid() bool { return o == OriginAdmin || o == OriginStore }

const maxContactNote = 500

// PlacedContact is what the client typed on the store page. The customer was
// found by WhatsApp phone only and keeps its own stored name: everything a
// client is shown uses this contact, never the customer, so typing a
// stranger's phone reveals nothing the store knows (ADR 0033).
type PlacedContact struct {
	Name  identity.PersonName
	Email identity.Email // zero when not given
	Note  string         // "Observação para a loja"; staff only, never in an email
}

// NewPlacedContact checks what the client typed. It returns a
// *shared.ValidationError on contact.name, contact.email or contact.note.
func NewPlacedContact(name, email, note string) (PlacedContact, error) {
	var errs []error
	c := PlacedContact{Note: strings.TrimSpace(note)}
	if strings.TrimSpace(name) == "" {
		errs = append(errs, fieldError("contact.name", "Informe seu nome."))
	} else if n, err := identity.ParsePersonName(name); err != nil {
		errs = append(errs, fieldError("contact.name", "Use um nome de até 100 caracteres."))
	} else {
		c.Name = n
	}
	if strings.TrimSpace(email) != "" {
		e, err := identity.ParseEmail(email)
		if err != nil {
			errs = append(errs, fieldError("contact.email", "Confira o e-mail."))
		}
		c.Email = e
	}
	if len([]rune(c.Note)) > maxContactNote {
		errs = append(errs, fieldError("contact.note", "Use uma observação de até 500 caracteres."))
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return PlacedContact{}, err
	}
	return c, nil
}

// checkOrigin returns shared.ErrInvalid for a store page order that
// breaks what the store page may ask (ADR 0033): a staff author, no contact,
// a discount, a frete that is not the price of a quoted option (the client
// sends no terms; with no quote the frete is "a combinar", zero, ADR 0038),
// a sourcing snapshot (a store page scope reads no supplier or cost), or no
// checkout term (every new store page order is paid when it is made, ADR
// 0048 section 2; an older one without it is only ever restored). An admin order is made by the team: it needs a staff author and
// no contact, so an order with no author is always a store page order
// (review of PR B; 0021's orders_store_creator holds the same rule).
func (s NewSpec) checkOrigin() error {
	switch s.origin() {
	case OriginStore:
		switch {
		case !s.By.IsZero():
			return fmt.Errorf("order: a store page order has no staff author: %w", shared.ErrInvalid)
		case s.Contact == nil || s.Contact.Name.IsZero():
			return fmt.Errorf("order: a store page order needs the client's contact: %w", shared.ErrInvalid)
		case !s.Terms.Discount.IsZero():
			return fmt.Errorf("order: a store page order has no discount: %w", shared.ErrInvalid)
		case !freightFromQuote(s.Terms):
			return fmt.Errorf("order: a store page order's frete comes from a quote: %w", shared.ErrInvalid)
		case !s.Checkout:
			return fmt.Errorf("order: a store page order is placed under the checkout term: %w", shared.ErrInvalid)
		}
		for _, l := range s.Lines {
			for _, i := range l.Items {
				if !sourcingEmpty(i.Sourcing) {
					return fmt.Errorf("order: a store page order is placed without a sourcing snapshot: %w", shared.ErrInvalid)
				}
			}
		}
	case OriginAdmin:
		switch {
		case s.By.Audience() != shared.AudienceBackoffice || s.By.UserID().IsZero():
			return fmt.Errorf("order: an order made by the team needs a staff author: %w", shared.ErrInvalid)
		case s.Contact != nil:
			return fmt.Errorf("order: only a store page order has a placed contact: %w", shared.ErrInvalid)
		}
	default:
		return fmt.Errorf("order: origin %q: %w", s.Origin, shared.ErrInvalid)
	}
	return nil
}

// freightFromQuote reports whether the frete of a store page order is what
// ADR 0038 allows: zero without a quoted option, and exactly the option's
// price with one. Nothing typed is accepted from the client.
func freightFromQuote(t Terms) bool {
	if t.Shipping == nil {
		return t.Freight.IsZero()
	}
	return t.Freight == t.Shipping.Option.Price
}

// origin is the spec's origin, admin when unset (every caller before M7).
func (s NewSpec) origin() Origin {
	if s.Origin == "" {
		return OriginAdmin
	}
	return s.Origin
}

// firstStatus is where a new order starts: its workflow's draft for an
// admin order, and the first status of phase awaiting_deposit for a store
// page order, which always waits for the sinal whatever "Liberar compras
// antes do sinal" says (ADR 0033, the user's answer Q2). Every preset has
// that phase.
func firstStatus(wf workflow.Workflow, origin Origin) (workflow.Status, error) {
	if origin != OriginStore {
		return wf.First(), nil
	}
	for _, st := range wf.Statuses() {
		if st.Phase == workflow.PhaseAwaitingDeposit {
			return st, nil
		}
	}
	return workflow.Status{}, fmt.Errorf("order: workflow %s has no awaiting_deposit status: %w", wf.Key(), shared.ErrInvalid)
}

func sourcingEmpty(s Sourcing) bool {
	return s.Supplier.IsZero() && s.SupplierName == "" && s.Cost == nil && s.Backup == nil && s.PaidCost == nil
}

// Origin returns where the order was made.
func (o *Order) Origin() Origin { return o.origin }

// OnlineOnly reports whether the order is paid only through Asaas: exactly
// the store page orders, the ones open before ADR 0048 included, with no
// column of its own (ADR 0048 choice A). RecordPayment refuses a payment by
// hand on it; RecordOnlinePayment and VoidPayment are unchanged.
func (o *Order) OnlineOnly() bool { return o.origin == OriginStore }

// Contact returns what the client typed on the store page, and false for an
// order made by the team.
func (o *Order) Contact() (PlacedContact, bool) {
	if o.contact == nil {
		return PlacedContact{}, false
	}
	return *o.contact, true
}

// Document returns the order's own copy of the client's CPF or CNPJ, the one
// its label and payments use (ADR 0042), or the zero Document for an order
// made before it, and for a quote.
func (o *Order) Document() customer.Document { return o.document }

// DocumentDiffers reports a store page order whose typed CPF or CNPJ is not
// the customer's (a customer without one included), which the admin's order
// screen notes. The customer's document stays as it was (ADR 0042).
func (o *Order) DocumentDiffers() bool { return o.documentDiffers }
