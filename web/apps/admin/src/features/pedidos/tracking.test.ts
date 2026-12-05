import { describe, expect, it } from 'vitest'

import { correiosRef, encomendaEnviado, encomendaMontagem, orderAsAdmin, sedexChoice, shipmentOf, shipmentsOf } from '../../testing/orders'
import { shippedStatusLabel, waitsForTrackingCode } from './tracking'

const carrier = (workflow = encomendaEnviado, status = 'pronto', source: 'melhor_envio' | 'table' = 'melhor_envio') =>
  orderAsAdmin(workflow, status, { handover: 'delivery', shipping: sedexChoice({ source }) })

describe('waitsForTrackingCode', () => {
  it('holds for a carrier order in phase ready with no live code', () => {
    expect(waitsForTrackingCode(carrier(), shipmentsOf([]))).toBe(true)
    expect(waitsForTrackingCode(carrier(), shipmentsOf([shipmentOf({ state: 'cancelled' })]))).toBe(true)
  })

  it('does not hold while the shipments are unknown, nor once a live shipment has its code', () => {
    expect(waitsForTrackingCode(carrier(), null)).toBe(false)
    expect(waitsForTrackingCode(carrier(), shipmentsOf([shipmentOf({ kind: 'typed', state: 'posted', serviceName: undefined, tracking: correiosRef })]))).toBe(false)
  })

  it('does not hold for the store\'s table frete, another phase, or a workflow with no shipped status', () => {
    expect(waitsForTrackingCode(carrier(encomendaEnviado, 'pronto', 'table'), shipmentsOf([]))).toBe(false)
    expect(waitsForTrackingCode(carrier(encomendaEnviado, 'enviado'), shipmentsOf([]))).toBe(false)
    const montagemReady = encomendaMontagem.statuses.find((status) => status.phase === 'ready')?.key ?? ''
    expect(waitsForTrackingCode(carrier(encomendaMontagem, montagemReady), shipmentsOf([]))).toBe(false)
  })
})

describe('shippedStatusLabel', () => {
  it('reads the word from the order\'s own workflow', () => {
    expect(shippedStatusLabel(carrier())).toBe('Enviado')
    expect(shippedStatusLabel(carrier(encomendaMontagem, encomendaMontagem.statuses[0]?.key ?? ''))).toBeNull()
  })
})
