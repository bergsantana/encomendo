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

describe('the store plan (ADR 0049)', () => {
  const settingsAnswer = () => http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem)))
  const planAnswer = (answer: () => Response) => http.get('*/api/v1/admin/plan', answer)
  const connection = (answer: () => Response = () => HttpResponse.json({ state: 'none' })) => http.get('*/api/v1/admin/ads/meta/connection', answer)
  const refusal = (status: number, code = 'x') => () => HttpResponse.json({ status, code, title: 'Erro' }, { status, headers: { 'Content-Type': 'application/problem+json' } })
  const plan = (features: ('ads' | 'leads' | 'campaigns')[], state: 'active' | 'trialing' = 'active') => () => HttpResponse.json({ plan: 'profissional', cycle: 'monthly', version: 1, state, features })
  const signIn = (tenant: typeof altaRpm & { unpaid?: boolean } = altaRpm) => {
    const session = useSessionStore()
    session.start(authSession({ tenant, permissions: ['ads:read'], memberships: [{ tenant, role: 'staff', status: 'active' }] }))
    return session
  }

  it('says nothing is included before the plan is read, so a menu never draws an entry and takes it back', () => {
    const features = useStoreFeaturesStore()

    expect(features.planRead).toBe('unread')
    expect(features.planIncludes('ads')).toBe(false)
    expect(features.adsOn).toBe(false)
  })

  it('includes every feature while billing is off: the plan read answers 404', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection(), planAnswer(refusal(404, 'not_found')))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.planRead).toBe('off')
    expect(features.plan).toBeNull()
    expect(features.planIncludes('ads')).toBe(true)
    expect(features.planIncludes('campaigns')).toBe(true)
    expect(features.adsOn).toBe(true)
    expect(features.leadsOn).toBe(true)
    session.$dispose()
  })

  it('includes only what the plan lists', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection(), planAnswer(plan(['ads'])))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.planRead).toBe('on')
    expect(features.planIncludes('ads')).toBe(true)
    expect(features.planIncludes('leads')).toBe(false)
    expect(features.adsOn).toBe(true)
    expect(features.leadsOn).toBe(false)
    session.$dispose()
  })

  it('has nothing of the three on Básico', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection(), planAnswer(plan([])))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.adsOn).toBe(false)
    expect(features.leadsOn).toBe(false)
    expect(features.campaignsOn).toBe(false)
    session.$dispose()
  })

  it('leaves the features to the server when the plan read fails for another reason', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection(), planAnswer(refusal(503, 'provider_unavailable')))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.planRead).toBe('failed')
    expect(features.adsOn).toBe(true)
    session.$dispose()
  })

  it('needs the server switch too: Meta off is off whatever the plan says', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection(refusal(404, 'not_found')), planAnswer(plan(['ads', 'leads', 'campaigns'])))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.planIncludes('ads')).toBe(true)
    expect(features.adsOn).toBe(false)
    session.$dispose()
  })

  it('counts a plan_feature_unavailable on the Meta read as off, with the server switch still on', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection(refusal(403, 'plan_feature_unavailable')), planAnswer(plan(['ads', 'leads', 'campaigns'])))
    const features = useStoreFeaturesStore()

    await features.load()

    expect(features.adsEnabled).toBe(true)
    expect(features.adsOn).toBe(false)
    expect(features.leadsOn).toBe(false)
    session.$dispose()
  })

  it('forgets a refusal when the plan is read again after a change', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection(refusal(403, 'plan_feature_unavailable')), planAnswer(plan(['ads', 'leads', 'campaigns'])))
    const features = useStoreFeaturesStore()
    await features.load()

    await features.refreshPlan()

    expect(features.adsOn).toBe(true)
    session.$dispose()
  })

  it('reads only the plan while the store is unpaid, since every other route answers 403', async () => {
    const session = signIn({ ...altaRpm, unpaid: true })
    let settings = 0
    server.use(
      http.get('*/api/v1/admin/settings', () => {
        settings += 1
        return HttpResponse.json(settingsUsing(encomendaMontagem))
      }),
      connection(),
      planAnswer(plan([], 'active')),
    )
    const features = useStoreFeaturesStore()

    await features.load()

    expect(settings).toBe(0)
    expect(features.planRead).toBe('on')
    session.$dispose()
  })

  it('starts the next store from nothing read', async () => {
    const session = signIn()
    server.use(settingsAnswer(), connection(), planAnswer(plan(['ads'])))
    const features = useStoreFeaturesStore()
    await features.load()
    server.use(planAnswer(refusal(404, 'not_found')))

    await features.load()

    expect(features.planRead).toBe('off')
    expect(features.plan).toBeNull()
    session.$dispose()
  })
})
