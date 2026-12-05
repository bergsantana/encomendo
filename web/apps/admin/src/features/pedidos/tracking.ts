import type { Order, OrderShipments } from '@encomendo/api'

/**
 * shippedStatusLabel is the label of the first status of phase shipped in
 * the order's own workflow (ADR 0041), or null when its workflow (an old
 * version) has none. Rule 9: the word comes from the workflow, never from
 * a key.
 */
export function shippedStatusLabel(order: Order): string | null {
  return order.workflow.statuses.find((status) => status.phase === 'shipped')?.label ?? null
}

/**
 * waitsForTrackingCode is true for a carrier order in phase ready whose
 * shipments are read and hold no live tracking code, in a workflow that has
 * a shipped status: a code (typed, or a label once posted) is what moves it
 * on (ADR 0041). False while the shipments load, so the screen never asks
 * for a code that is already on its way.
 */
export function waitsForTrackingCode(order: Order, shipments: OrderShipments | null): boolean {
  if (order.status.phase !== 'ready' || order.shipping?.source !== 'melhor_envio' || shipments === null) return false
  const hasCode = shipments.shipments.some((shipment) => shipment.state !== 'cancelled' && shipment.tracking !== undefined)
  return !hasCode && shippedStatusLabel(order) !== null
}
