// Package inventory holds the use cases of Estoque (docs/architecture.md
// section 4.2; ADR 0032): entries, adjustments, the Contagem, the minimum,
// the movements log, "Revise o estoque", Hoje's low stock, and the two
// surfaces the other contexts call: the reserver that app/order holds
// stock through (ForOrders) and the receiving of restock lines and
// leftovers that purchasing uses (ForPurchasing).
//
// Rules this package enforces on top of domain/inventory:
//   - inventory:adjust is what changes the count; the stock list and the
//     movements are read with order:read; the reserver acts for an order
//     write (order:write) and the purchasing surface for purchase:write or
//     receiving:write, never inventory:adjust;
//   - with "Usar Estoque" off every use case answers ErrStockDisabled,
//     except Today (no entries) and the reserver, whose holds must end
//     normally (ADR 0032, "Estoque off");
//   - a Contagem is saved whole or not at all: a row that moved since it
//     was read refuses the lot (ErrStockMoved), and an Idempotency-Key
//     replay answers the stock items the first save adjusted;
//   - a reservation matches the exact choices that split the stock, never
//     a subset, and is whole or not at all.
//
// The catalog is read through the Catalog port (inproc over app/catalog),
// the store's settings through Store, and everything is written inside a
// transaction: the use cases open their own, the reserver and purchasing
// surfaces join the caller's.
package inventory
