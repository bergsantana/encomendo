import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { createPinia, setActivePinia } from 'pinia'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { encomendaMontagem, settingsUsing } from '../testing/orders'
import { useStoreFeaturesStore } from './storeFeatures'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
beforeEach(() => setActivePinia(createPinia()))

describe('the store features', () => {
  it('starts with everything off, so a menu never offers what then refuses', () => {
    const features = useStoreFeaturesStore()
    expect(features.stockEnabled).toBe(false)
    expect(features.productionEnabled).toBe(false)
    expect(features.timeZone).toBeUndefined()
  })

  it('reads what the store turned on, and its time zone', async () => {
    server.use(http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem, { stockEnabled: true, timeZone: 'America/Manaus' }))))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.stockEnabled).toBe(true)
    expect(features.productionEnabled).toBe(false)
    expect(features.timeZone).toBe('America/Manaus')
  })

  it('leaves everything off when the settings cannot be read', async () => {
    server.use(
      http.get('*/api/v1/admin/settings', () => HttpResponse.json({ status: 500, code: 'internal', title: 'Erro' }, { status: 500, headers: { 'Content-Type': 'application/problem+json' } })),
    )
    const features = useStoreFeaturesStore()

    await expect(features.load()).resolves.toBeUndefined()

    expect(features.stockEnabled).toBe(false)
  })

  it('forgets the previous store\'s flags when the next read fails', async () => {
    const features = useStoreFeaturesStore()
    features.apply({ stockEnabled: true, productionEnabled: true, timeZone: 'America/Manaus' })
    server.use(
      http.get('*/api/v1/admin/settings', () => HttpResponse.json({ status: 500, code: 'internal', title: 'Erro' }, { status: 500, headers: { 'Content-Type': 'application/problem+json' } })),
    )

    await features.load()

    expect(features.stockEnabled).toBe(false)
    expect(features.productionEnabled).toBe(false)
    expect(features.timeZone).toBeUndefined()
  })

  it('stops offering Estoque once a call says it is off', () => {
    const features = useStoreFeaturesStore()
    features.apply({ stockEnabled: true, productionEnabled: true, timeZone: 'America/Sao_Paulo' })

    features.stockTurnedOff()

    expect(features.stockEnabled).toBe(false)
    expect(features.productionEnabled).toBe(true)
  })

  it('stops offering Produção once a call says it is off', () => {
    const features = useStoreFeaturesStore()
    features.apply({ stockEnabled: true, productionEnabled: true, timeZone: 'America/Sao_Paulo' })

    features.productionTurnedOff()

    expect(features.productionEnabled).toBe(false)
    expect(features.stockEnabled).toBe(true)
  })
})
