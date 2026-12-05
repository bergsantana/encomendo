// Package order is the order aggregate: what a client bought from one store,
// how it is paid, where each item stands and when it will be ready.
//
// The rules it enforces (docs/architecture.md section 4.2; ADR 0030):
//
//   - An order keeps the status workflow version it was made with, and every
//     rule hangs on the order's workflow.Phase, never on a status key or
//     label (ADR 0004).
//   - Advance checks the guard of every phase a move enters: leaving
//     awaiting_deposit needs the deposit paid or the owner's release;
//     entering assembling (or ready, in a workflow without assembling)
//     needs every item arrived and checked; entering shipped needs a
//     tracking code; entering handed_over needs the balance paid, how the
//     order was handed over and, for a carrier order, the delivery.
//   - Each item keeps a snapshot of what was sold (name, price, sourcing
//     mode, chosen options, lead days), so later catalog edits never change
//     a past order. What the client may see (ItemSnapshot) and what only
//     staff may see (Sourcing: supplier and cost) are separate types, so no
//     code path can put a cost in a client view by accident.
//   - The delivery date is the promise to the client. Item expected dates
//     are the forecast. Alerts compare the forecast with the arrival limit
//     ("Precisa chegar até") and with today; they sit on top of the status
//     and are never statuses.
//   - Money is integer cents of one currency. The deposit due is the total
//     less the frete (the items less the discount) times the deposit
//     percent, rounded half up to the cent: the frete passes through the
//     store and never counts towards the sinal (ADR 0038).
//   - A frete may come from a quoted shipping option, snapshotted with where
//     and when it was quoted and for which lines; a store page order's frete
//     is always that option's price, and an address's UF is its CEP's.
//   - A carrier order (a delivery whose frete is a Melhor Envio option)
//     passes through phase shipped ("Enviado") and is handed over only once
//     the tracking says delivered or the owner or an admin confirms it; any
//     other order skips shipped (ADR 0041). The carrier's confirmed post
//     ships it, and its confirmed delivery hands it over, as the system,
//     only when a staff member could (ShipByCarrier, DeliverByCarrier).
//   - An order with no sinal due (a 0% deposit) is released by the system
//     once it reaches awaiting_deposit: inline in a staff write, or by the
//     worker for a store page order (ReleaseWithoutDeposit; ADR 0039
//     section 9). DepositPercentFor decides a new order's percent, all or
//     nothing over its lines.
//   - A payment made online is recorded by the system, never voided by
//     hand, and goes back only through a refund; its card cost never counts
//     towards the order, and a partial refund lowers what it counts (ADR
//     0039 sections 3 and 7).
//   - A store page order is paid only online (OnlineOnly, its origin; ADR
//     0048): a payment by hand is refused, even on one placed before, while
//     voiding an old one stays allowed.
//   - Events and history entries carry ids, statuses and amounts of the
//     order, never a customer's name or phone.
//
// Who may call what (order:write, order:manage, order:override) is checked
// in the app layer; the domain records who did it.
package order
