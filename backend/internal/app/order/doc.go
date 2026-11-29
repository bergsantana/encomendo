// Package order holds the order use cases: making, quoting and changing an
// order, its payments, moves and dates, and the views staff and clients get
// of it (docs/architecture.md section 4.3; ADR 0030), including the store
// page's orders and the client area's reads (ADR 0033).
//
// Rules it adds to the domain's:
//
//   - Authorization comes first in every use case. order:write runs an
//     order day to day; order:manage cancels, moves the promised date,
//     changes a paid order, sets terms other than the defaults (or than the
//     order's own, on a change) and unlinks a client account;
//     order:override, the owner's, releases without the deposit and voids
//     payments (ADR 0030). The store page's use cases (Storefront) call
//     authz.RequireStore, the client area's (MyOrders, MyOrder)
//     authz.RequireClient.
//   - Every staff view is built by toView, which leaves costs and margins
//     out for every role but the owner (identity.SeesCosts). The client's
//     view is its own type, ClientOrderView, built from the client read
//     model ClientOrderRecord, never from the aggregate; the store page's
//     quote and confirmation are StoreQuoteView and StorePlacedView.
//   - Creating calls take an Idempotency-Key, checked after the permission
//     and remembered in the write's own transaction. A store page key is
//     bound to the logged-in client account too.
//   - Messages are wa.me links the user sends; nothing leaves the server.
//     A stored message never holds a tracking link (ADR 0030, Amendments).
//   - Lines a change sends back unchanged keep their price and snapshot, so
//     later catalog edits never reprice a past order.
//   - A store page order is placed on the store's own terms, at the first
//     awaiting_deposit status, without its sourcing; every staff write fills
//     the sourcing from the catalog first (loadForWrite, ensureSourcing).
//     No client output uses the stored customer: the customer is matched by
//     phone only and answers only its id.
//
// Hand-offs: milestone 5 cancels purchases from order.cancelled, and must
// generate purchases idempotently per order item, since
// order.deposit_confirmed fires again after a voided deposit is paid again.
// Milestone 6 releases stock reservations.
package order
