// Package shipping holds the application layer of the shipping context (ADR
// 0038, milestone 11): the quotes a store offers (its own "Tabela de frete"
// merged with Melhor Envio), the connection to the store's Melhor Envio
// account, the labels it buys there and the tracking of every package.
//
// Three driving sides, one Service:
//   - UseCases, for staff: Configurações › Envio (settings:write), the
//     owner's connection (shipping:connect), and the order's shipments
//     (read, print and remove a typed code, order:read and order:write;
//     cancel a label, shipping:buy). The Melhor Envio account name and
//     balance and the label's cost are the owner's only.
//   - ForOrders, for app/order through adapter/inproc: quote, the chosen
//     option, a typed code, buying a label and reading shipments. The
//     store page and the client area reach it only through app/order and
//     app/storefront. app/shipping never calls them back: a label posted
//     reaches the order as the outbox event shipping.shipment_posted.
//   - ForSystem, for the worker in a store's system scope: apply the stored
//     webhook events, poll the open labels, refresh the tokens.
//
// Rules this package states for its adapters and callers:
//   - a token, the client secret and a recipient's CPF travel as Secret or
//     shipping.Document and print as "[redacted]"; tokens are opened with
//     the Vault, bound to the store and the slot, only right before the
//     Provider call that needs them, and never kept, returned or logged;
//   - no Provider call runs inside a database transaction: a use case reads
//     in one, calls Melhor Envio, and writes in another, and every step of
//     a label purchase is safe to repeat, so a retry never pays twice
//     (the cart item is found again by its tag, a checkout is skipped when
//     Melhor Envio already shows the label paid);
//   - a quote never fails because Melhor Envio does: the table options are
//     still offered, with the reason in QuoteResult.Provider (3 s timeout,
//     a per-store budget for the store page);
//   - a webhook event is a hint, never a fact: before it acts it is
//     confirmed with Provider.OrderStatus, and a store that cannot be
//     asked records the event without handing the order over (security
//     review of the design, M4);
//   - the OAuth callback trusts only its state, which is bound to the
//     store, the user and the browser that started it, serves once, and is
//     checked again against the store, the user and the membership as the
//     authn middleware does (M3);
//   - a shipment of another order than the one named is ErrNotFound (L1).
package shipping
