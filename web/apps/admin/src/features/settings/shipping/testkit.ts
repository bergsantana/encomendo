import type { ShippingConnection, ShippingOrigin, ShippingRule, ShippingSettings } from '@encomendo/api'
import { http, HttpResponse } from 'msw'

import { brl } from '../../../testing/orders'

// Fixtures and handlers the Envio specs share: what GET /shipping/settings and
// GET /shipping/connection answer, written out as the API would send them.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`

/** origin is a saved "Endereço de envio". */
export const origin: ShippingOrigin = {
  name: 'Alta RPM Acessórios',
  document: '52998224725',
  phone: '92991234567',
  email: 'envio@altarpm.com.br',
  postalCode: '69050000',
  street: 'Avenida Djalma Batista',
  number: '1000',
  complement: 'Loja 2',
  district: 'Chapada',
  city: 'Manaus',
  state: 'AM',
}

/** localDelivery is a rule for the store's own delivery: a CEP range, free above R$ 300,00. */
export const localDelivery: ShippingRule = {
  id: id(9001),
  label: 'Entrega local',
  region: 'cep_ranges',
  states: [],
  cepRanges: [{ from: '69000000', to: '69099999' }],
  price: brl(1500),
  days: 1,
  freeAbove: brl(30000),
}

/** sudeste is a rule by UF. */
export const sudeste: ShippingRule = {
  id: id(9002),
  label: 'Sudeste',
  region: 'states',
  states: ['SP', 'RJ', 'MG', 'ES'],
  cepRanges: [],
  price: brl(3500),
  days: 5,
}

/** shippingSettings is what a store that never saved reads, with the server's switch off; override what a test is about. */
export function shippingSettings(overrides: Partial<ShippingSettings> = {}): ShippingSettings {
  return { origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: brl(0) }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' }, ...overrides }
}

/** connected is the account of a connected store, with its balance. */
export function connected(overrides: Partial<ShippingConnection> = {}): ShippingConnection {
  return {
    state: 'connected',
    accountName: 'Ana Souza',
    accountEmail: 'ana@altarpm.com.br',
    connectedBy: { id: id(2001), name: 'Ana Souza' },
    connectedAt: '2026-12-01T15:00:00Z',
    accessExpiresAt: '2027-01-01T15:00:00Z',
    balance: brl(12550),
    ...overrides,
  }
}

/** shippingHandler answers GET /shipping/settings; with none, the store that never saved and the switch off, as the other Configurações specs need. */
export function shippingHandler(settings: ShippingSettings = shippingSettings()) {
  return http.get('*/api/v1/admin/shipping/settings', () => HttpResponse.json(settings))
}
