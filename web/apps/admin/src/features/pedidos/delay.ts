import type { Order } from '@encomendo/api'

/**
 * hasDelayAlert tells whether any item of the order has an alert (Pode atrasar
 * or Atrasada). The API decides which items do; the delay banner shows exactly
 * when this is true.
 */
export function hasDelayAlert(order: Order): boolean {
  return order.items.some((item) => item.alerts.length > 0)
}

/**
 * offersDateFix tells whether the delay banner shows its "Alterar a data de
 * entrega" button. When it does, the "Entrega" block leaves out its own
 * "Alterar data": one way in for the same concern.
 */
export function offersDateFix(order: Order, canFix: boolean): boolean {
  return canFix && hasDelayAlert(order)
}
