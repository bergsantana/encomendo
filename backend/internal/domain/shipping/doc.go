// Package shipping is what a store needs to send a package and follow it:
// the product's box (Package), the carriers and their public tracking pages,
// the store's sender (Origin), its Melhor Envio link (Connection, which holds
// ciphertext only), its own "Tabela de frete" (Rule), the options a quote
// returns, the option an order took (Choice), and the packages on their way
// (Shipment and their TrackingEvents). ADR 0038 holds the decisions.
//
// The rules it enforces:
//
//   - A package is weight in grams (1 to 100 kg) and three sides in whole
//     centimetres (1 to 200). It is all four fields or none.
//   - The carriers are a fixed list. A tracking code is checked by shape
//     (4 to 40 letters, digits and hyphens; the Correios shape for the
//     Correios) and is never trusted further.
//   - A table rule names a region by UF, by CEP ranges or all of Brazil.
//     When several rules match a destination, only the most specific level
//     is offered: a CEP range beats a UF, which beats all of Brazil. A
//     rule's "Grátis acima de" makes it cost zero for a big enough cart.
//   - A quote option never carries a price from the client: the backend
//     prices and the order keeps a snapshot (Choice) with when and where it
//     was quoted.
//   - A label moves draft, cart, paid, generated, posted and then delivered
//     or undelivered, one step at a time, so a retry repeats only the step
//     that did not land. Tracking events apply once per kind and time, and
//     the state only moves forward.
//   - The recipient's CPF is sent to Melhor Envio and never stored or
//     logged: Document prints as "[redacted]" in every format.
//   - Tokens are never seen here, only the ciphertext and the id of the key
//     that sealed it.
//
// The package imports only domain/shared. Catalog and order import its value
// types, the way catalog holds supplier.SupplierItem (ADR 0038).
package shipping
