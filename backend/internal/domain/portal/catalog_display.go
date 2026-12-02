package portal

// PricePriority is the price condition the product cards show first.
type PricePriority string

// The priorities. Encomendo has no installment rule yet (ADR 0023), so a
// page always falls back to the cash price; the choice is kept for when one
// exists (ADR 0037, Catalog price display).
const (
	PriorityCash         PricePriority = "cash"
	PriorityInstallments PricePriority = "installments"
)

const msgPricePriority = "Escolha um destaque da lista."

// CatalogDisplay is "Exibição de preços" of the product cards and the kit
// page. The zero value means "not set", which reads as
// DefaultCatalogDisplay. It only changes the cards: the cart bar, the order
// summary and checkout always show every value the client confirms.
type CatalogDisplay struct {
	Priority             PricePriority
	ShowCash             bool
	ShowInstallments     bool
	ShowInstallmentTotal bool
}

// DefaultCatalogDisplay is the display of a store that never set one: the
// cash price first, every condition shown.
func DefaultCatalogDisplay() CatalogDisplay {
	return CatalogDisplay{Priority: PriorityCash, ShowCash: true, ShowInstallments: true, ShowInstallmentTotal: true}
}

// IsZero reports whether d is "not set".
func (d CatalogDisplay) IsZero() bool { return d == CatalogDisplay{} }

// Validate returns a ValidationError on "catalogDisplay.priority" unless the
// priority is PriorityCash or PriorityInstallments. Every combination of the
// switches is allowed: hiding the price never makes a product "sob consulta".
func (d CatalogDisplay) Validate() error {
	switch d.Priority {
	case PriorityCash, PriorityInstallments:
		return nil
	}
	return fieldError("catalogDisplay.priority", msgPricePriority)
}
