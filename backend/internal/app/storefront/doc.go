// Package storefront is the application layer of the store page: what a
// client sees at {slug}.encomendo.com.br, with no account or with a client
// account (ADR 0033). It composes the portal's settings, the catalog's
// published reads and the orders' store page side, and adds what only the
// page needs: the store's wa.me links and the confirmation email. The
// client pays only through the store's Asaas account (ADR 0048): no view
// carries a PIX key.
//
// Rules it enforces:
//   - An unpublished page ("Loja em preparação") answers its page, its
//     branding photos, its head tags and tracking, and nothing else: the
//     catalog, a kit, a quote and an order are ErrNotPublished. The check
//     comes before the order use case, so an unpublished store cannot take
//     an order even if its items are still published.
//   - A catalog photo shows only while the page is published; the logo and
//     the cover always do.
//   - The confirmation email goes to the address the client typed, once, and
//     never on a replay. At most three an hour go to one recipient. Its body
//     is built here by a pure function and holds only the number, the items,
//     the totals, the payment asked, the tracking link and the ready-by date:
//     never the typed name or note, and never anything the store knows of
//     the customer.
//   - The wa.me texts name the order and the sinal only. They carry no
//     person's name at all, so the stored customer's cannot leak.
//   - No view has a field for a supplier, a cost, a margin, an alert, an
//     expected date, a safety margin or assembly days
//     (docs/architecture.md section 2, rule 7).
//
// Every use case needs a tenant in the scope; the order ones also need a
// store page scope (authz.RequireStore).
package storefront
