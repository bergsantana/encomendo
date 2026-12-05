import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { createPinia, setActivePinia } from 'pinia'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { altaRpm, authSession } from '../testing/fixtures'
import { encomendaMontagem, settingsUsing } from '../testing/orders'
import { useSessionStore } from './session'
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

describe('the Anúncios switch', () => {
  const settingsAnswer = () => http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem)))
  const connection = (answer: () => Response) => http.get('*/api/v1/admin/ads/meta/connection', answer)
  const signIn = (permissions: ('order:read' | 'ads:read')[]) => {
    const session = useSessionStore()
    session.start(authSession({ permissions, memberships: [{ tenant: altaRpm, role: 'staff', status: 'active' }] }))
    return session
  }

  it('is off until read, and on once the server answers the connection', async () => {
    const session = signIn(['ads:read'])
    server.use(settingsAnswer(), connection(() => HttpResponse.json({ state: 'none' })))
    const features = useStoreFeaturesStore()
    expect(features.adsEnabled).toBe(false)

    await features.load()

    expect(features.adsEnabled).toBe(true)
    session.$dispose()
  })

  it('stays off when the server has Meta off (404)', async () => {
    const session = signIn(['ads:read'])
    server.use(settingsAnswer(), connection(() => HttpResponse.json({ status: 404, code: 'not_found', title: 'Não encontrado' }, { status: 404, headers: { 'Content-Type': 'application/problem+json' } })))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.adsEnabled).toBe(false)
    session.$dispose()
  })

  it('stays on when the read fails for another reason, so the screen can say what went wrong', async () => {
    const session = signIn(['ads:read'])
    server.use(settingsAnswer(), connection(() => HttpResponse.json({ status: 503, code: 'provider_unavailable', title: 'Indisponível' }, { status: 503, headers: { 'Content-Type': 'application/problem+json' } })))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.adsEnabled).toBe(true)
    session.$dispose()
  })

  it('does not ask a role that cannot read Anúncios', async () => {
    const session = signIn(['order:read'])
    let asked = 0
    server.use(
      settingsAnswer(),
      connection(() => {
        asked += 1
        return HttpResponse.json({ state: 'none' })
      }),
    )
    const features = useStoreFeaturesStore()

    await features.load()

    expect(asked).toBe(0)
    expect(features.adsEnabled).toBe(false)
    session.$dispose()
  })

  it('stops offering Anúncios once a call says it is off', async () => {
    const session = signIn(['ads:read'])
    server.use(settingsAnswer(), connection(() => HttpResponse.json({ state: 'none' })))
    const features = useStoreFeaturesStore()
    await features.load()

    features.adsTurnedOff()

    expect(features.adsEnabled).toBe(false)
    session.$dispose()
  })
})

describe('the WhatsApp campaigns switch', () => {
  const settingsAnswer = () => http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem)))
  const connection = http.get('*/api/v1/admin/ads/meta/connection', () => HttpResponse.json({ state: 'none' }))
  const account = (answer: () => Response) => http.get('*/api/v1/admin/campaigns/whatsapp/account', answer)
  const signIn = () => {
    const session = useSessionStore()
    session.start(authSession({ permissions: ['ads:read'], memberships: [{ tenant: altaRpm, role: 'staff', status: 'active' }] }))
    return session
  }
  const refusal = (status: number) => () => HttpResponse.json({ status, code: 'x', title: 'Erro' }, { status, headers: { 'Content-Type': 'application/problem+json' } })

  it('is off until read, and on once the server answers the WhatsApp account', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection, account(() => HttpResponse.json({ state: 'none', costPerMessage: { cents: 32, currency: 'BRL' } })))
    const features = useStoreFeaturesStore()
    expect(features.campaignsEnabled).toBe(false)

    await features.load()

    expect(features.campaignsEnabled).toBe(true)
    session.$dispose()
  })

  it('stays off when the server has them off (404) or the read fails', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection, account(refusal(404)))
    const features = useStoreFeaturesStore()

    await features.load()
    expect(features.campaignsEnabled).toBe(false)

    server.use(account(refusal(503)))
    await features.load()
    expect(features.campaignsEnabled).toBe(false)
    session.$dispose()
  })

  it('is not asked while Meta itself is off', async () => {
    const session = signIn()
    let asked = 0
    server.use(
      settingsAnswer(),
      http.get('*/api/v1/admin/ads/meta/connection', refusal(404)),
      account(() => {
        asked += 1
        return HttpResponse.json({ state: 'none' })
      }),
    )
    const features = useStoreFeaturesStore()

    await features.load()

    expect(asked).toBe(0)
    expect(features.campaignsEnabled).toBe(false)
    session.$dispose()
  })

  it('goes off once a call says so, and with Meta', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection, account(() => HttpResponse.json({ state: 'none', costPerMessage: { cents: 32, currency: 'BRL' } })))
    const features = useStoreFeaturesStore()
    await features.load()

    features.campaignsTurnedOff()
    expect(features.campaignsEnabled).toBe(false)

    await features.load()
    features.adsTurnedOff()
    expect(features.campaignsEnabled).toBe(false)
    session.$dispose()
  })
})
