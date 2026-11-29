// Package clientarea is the application layer of Minhas encomendas: the
// orders a client account has linked, from every store, as the client sees
// them (ADR 0033).
//
// Rules it enforces:
//   - Every use case needs a client account whose scope is its own alone
//     (authz.RequireClient). A staff or system caller, and a scope that
//     picked up a store's tenant, are refused before anything is read.
//   - It reads through the client views of migration 0021 only, by way of
//     apporder.ForClients: the store's name, slug and logo come with the
//     order itself, so no policy on tenants or storefronts is needed, and
//     none exists.
//   - An order that is not the account's is shared.ErrNotFound, the same as
//     one that does not exist.
//   - The views are the order's client views: no supplier, cost, margin,
//     alert, expected date, check, address, contact or customer, at any
//     depth (docs/architecture.md section 2, rule 7).
//
// The order's answer has no PIX key and no wa.me link of the store: the
// client views carry neither, and 0021 gives a client scope no read of the
// store's PIX key or WhatsApp number. Adding them needs a migration (see the
// hand-offs of step 7.9).
package clientarea
