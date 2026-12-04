// Package leads is the list of "Interessados": people who filled in a Meta
// lead form and whom the store may call on WhatsApp. It owns the Lead (name,
// WhatsApp phone, optional email, the form's answers in order, the ad it
// came from) and its Status (ADR 0043).
//
// The rules it enforces:
//
//   - A lead is not a customer. A customer needs a CPF or CNPJ (ADR 0042); a
//     lead has a name and a phone only, and becomes a customer when staff
//     make an order for it.
//   - The phone is stored as digits with the country code, in the shape
//     shared.ValidWhatsAppPhone accepts, so every lead works in a wa.me
//     link. NormalizePhone turns what Meta sends into that shape.
//   - The form's answers keep Meta's order and are bounded in number and
//     length: the store reads them as written.
//   - A lead moves new, talking, converted or lost. Converted is final.
//     Lost is final except that the person may start talking again.
//   - A lead is idempotent by its Meta leadgen id: Source carries it, and
//     the repository keeps one lead per id.
//
// The package imports only domain/shared. A lead is staff data and never
// reaches the store page.
package leads
