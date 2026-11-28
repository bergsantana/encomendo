// Package inventory is the store's stock of ready-made items ("Estoque"):
// the stock items it counts, the movements that change those counts, the
// reservations that hold units for orders, and the Contagem that fixes the
// counts against the shelf.
//
// The rules it enforces (docs/adr/0032-m6-inventory-production-model.md,
// "Estoque"; docs/product/design-document.md, Milestone 6 screens):
//
//   - A stock item is one catalog item plus one choice of each option
//     marked "Separa o estoque". Its ChoiceKey is the same whatever the
//     order of the choices, so two orders of one set are one stock item.
//   - Quantities are never stored on the stock item. "Em estoque" is the
//     sum of its movements and "Reservado" the sum of its active
//     reservations; the repository reads both under a row lock and hands
//     them in as a Level. "Disponível" is the first less the second, never
//     below zero, and low stock is "Disponível" strictly below the minimum.
//   - Movements are append-only. An entry or a receipt adds 1 to 9999
//     units; an adjustment moves the count to a new quantity, with a reason,
//     and never below what is reserved; a consumption takes out the whole
//     reservation; a write-off takes out exactly one defective unit. Nothing
//     takes out more than is on hand (ErrNotEnoughStock).
//   - A reservation holds 1 to 99 units of one stock item for one order
//     item, whole or not at all. It is active until it is consumed (the
//     item was installed) or released (the order ended or changed), once:
//     a closed reservation cannot be closed again.
//   - A count writes one adjustment per row that differs from what is on
//     hand, and none for a row that does not.
//
// The package imports only shared. Who may call what (inventory:adjust) is
// checked in the app layer; the domain records who did it. Time and ids
// come in as arguments.
package inventory
