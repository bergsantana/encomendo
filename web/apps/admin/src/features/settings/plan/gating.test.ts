import type { AuthSession, Permission, StorePlan } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../../pageLoad'
import { button, closeApps, link, openApp } from '../../../testing/app'
import { altaRpm, authSession, problem } from '../../../testing/fixtures'
import { encomendaMontagem, settingsUsing, workflows } from '../../../testing/orders'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { todayHandler } from '../../../testing/today'
import { waitFor } from '../../../testing/waits'
import { type Answers, billingOf, planFromBilling, planOf, serveBilling, trialBilling } from './testkit'

// What the plan does to the rest of the admin (ADR 0049): the menu entries only
// a plan with the feature shows, the upsell where a gated screen was, the
// banner every role sees, the Dono's way to Plano and everyone else's blocking
// screen while the store is unpaid, and the picker's "Pagamento pendente".

vi.mock('../../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const owner: Permission[] = ['order:read', 'settings:read', 'settings:write', 'billing:manage', 'ads:read', 'ads:connect', 'ads:manage']
const staff: Permission[] = ['order:read', 'settings:read', 'ads:read']
const plain = (text: string) => text.replace(/\xa0/g, ' ').replace(/\s+/g, ' ').trim()

const basic: StorePlan = planOf({ plan: 'basico', features: [] })
const unpaidStore = { ...altaRpm, unpaid: true }

function signedInAs(role: 'owner' | 'staff', overrides: Partial<AuthSession> = {}) {
  const permissions = role === 'owner' ? owner : staff
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions, ...overrides }))))
}

/** serve answers what the shell reads: the settings, the plan (and the billing view) as given, and Meta on. */
function serve(answers: Partial<Answers> = {}, meta: 'on' | 'plan_refused' = 'on') {
  const served = serveBilling(server, answers)
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/shipping/settings', () => HttpResponse.json({ origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' } })),
    http.get('*/api/v1/admin/ads/meta/connection', () => (meta === 'on' ? HttpResponse.json({ state: 'none' }) : problem(403, 'plan_feature_unavailable', 'Disponível nos planos Profissional e Avançado.'))),
    http.get('*/api/v1/admin/ads/settings', () => HttpResponse.json({ formPrivacyUrl: '', privacyPageNeedsWhatsapp: false, version: 0 })),
    http.get('*/api/v1/admin/ads', () => (meta === 'on' ? HttpResponse.json({ items: [] }) : problem(403, 'plan_feature_unavailable', 'Disponível nos planos Profissional e Avançado.'))),
    http.get('*/api/v1/admin/leads', () => (meta === 'on' ? HttpResponse.json({ items: [] }) : problem(403, 'plan_feature_unavailable', 'Disponível nos planos Profissional e Avançado.'))),
  )
  return served
}

const menu = (wrapper: VueWrapper) =>
  wrapper
    .get('nav[aria-label="Menu principal"]')
    .findAll('a')
    .map((anchor) => anchor.text())

async function openAt(path: string, role: 'owner' | 'staff' = 'owner', overrides: Partial<AuthSession> = {}) {
  signedInAs(role, overrides)
  const app = await openApp(path)
  await flushPromises()
  return app
}

describe('the menu follows the plan', () => {
  it('hides Anúncios and Interessados on Básico', async () => {
    serve({ plan: basic }, 'plan_refused')
    const onBasic = await openAt('/hoje')
    await waitFor(() => expect(menu(onBasic.wrapper)).toContain('Pedidos'))
    await flushPromises()
    expect(menu(onBasic.wrapper)).not.toContain('Anúncios')
    expect(menu(onBasic.wrapper)).not.toContain('Interessados')
  })

  it('shows both while the plan has the features and Meta is on', async () => {
    serve({ plan: planOf() })
    const { wrapper } = await openAt('/hoje')

    await waitFor(() => expect(menu(wrapper)).toContain('Anúncios'))
    expect(menu(wrapper)).toContain('Interessados')
  })

  it('shows them with billing off (the plan read answers 404): every feature is included', async () => {
    serve({ plan: problem(404, 'not_found', 'Não encontrado') })
    const { wrapper } = await openAt('/hoje')

    await waitFor(() => expect(menu(wrapper)).toContain('Anúncios'))
    expect(menu(wrapper)).toContain('Interessados')
  })

  it('needs the plan feature as well as the server switch: Meta off hides them on any plan', async () => {
    serve({ plan: planOf() })
    server.use(http.get('*/api/v1/admin/ads/meta/connection', () => problem(404, 'not_found', 'Não encontrado')))
    const { wrapper } = await openAt('/hoje')

    await waitFor(() => expect(menu(wrapper)).toContain('Pedidos'))
    await flushPromises()
    expect(menu(wrapper)).not.toContain('Anúncios')
  })

  it('counts a plan_feature_unavailable on the Meta read as off even when the plan read says otherwise', async () => {
    serve({ plan: planOf() }, 'plan_refused')
    const { wrapper } = await openAt('/hoje')

    await waitFor(() => expect(menu(wrapper)).toContain('Pedidos'))
    await flushPromises()
    expect(menu(wrapper)).not.toContain('Anúncios')
    expect(menu(wrapper)).not.toContain('Interessados')
  })
})

describe('the upsell where a gated screen was', () => {
  it('replaces Configurações › Anúncios on Básico with the sentence and "Ver planos" for the Dono', async () => {
    serve({ plan: basic }, 'plan_refused')
    const { wrapper, router } = await openAt('/configuracoes')
    await waitFor(() => expect(wrapper.find('section[aria-label="Anúncios"]').exists()).toBe(true))

    const section = wrapper.get('section[aria-label="Anúncios"]')
    expect(plain(section.text())).toContain('Anúncios, Interessados e Campanhas de WhatsApp estão nos planos Profissional e Avançado.')
    expect(section.text()).not.toContain('Conectar a Meta')
    await button(section, 'Ver planos').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('plan'))
  })

  it('tells everyone else to talk to the Dono, with no button', async () => {
    serve({ plan: basic }, 'plan_refused')
    const { wrapper } = await openAt('/configuracoes', 'staff')
    await waitFor(() => expect(wrapper.find('section[aria-label="Anúncios"]').exists()).toBe(true))

    const section = wrapper.get('section[aria-label="Anúncios"]')
    expect(plain(section.text())).toContain('Anúncios, Interessados e Campanhas de WhatsApp estão nos planos Profissional e Avançado.')
    expect(section.text()).toContain('Fale com o Dono da loja.')
    expect(section.findAll('button')).toHaveLength(0)
  })

  it('shows the upsell on the Interessados screen opened by its address', async () => {
    serve({ plan: basic }, 'plan_refused')
    const { wrapper } = await openAt('/interessados')

    await waitFor(() => expect(plain(wrapper.text())).toContain('estão nos planos Profissional e Avançado.'))
    expect(wrapper.text()).not.toContain('Os interessados não estão disponíveis agora.')
  })

  it('shows the upsell on the Anúncios screen opened by its address', async () => {
    serve({ plan: basic }, 'plan_refused')
    const { wrapper } = await openAt('/anuncios')

    await waitFor(() => expect(plain(wrapper.text())).toContain('estão nos planos Profissional e Avançado.'))
  })
})

describe('a screen whose feature the plan stops including while it is open', () => {
  it.each([
    ['/anuncios', 'ads'],
    ['/interessados', 'leads'],
    ['/anuncios/campanhas', 'campaigns'],
  ])('%s stays, for the upsell, and only Meta turned off in the server leaves for Hoje', async (path, name) => {
    serve({ plan: planOf() })
    server.use(
      http.get('*/api/v1/admin/campaigns', () => HttpResponse.json({ items: [] })),
      http.get('*/api/v1/admin/campaigns/whatsapp/account', () => HttpResponse.json({ state: 'none' })),
    )
    const { router } = await openAt(path)
    await waitFor(() => expect(router.currentRoute.value.name).toBe(name))
    const features = useStoreFeaturesStore()
    await waitFor(() => expect(features.adsEnabled).toBe(true))

    features.planFeatureUnavailable()
    await flushPromises()
    expect(router.currentRoute.value.name).toBe(name)

    features.adsTurnedOff()
    await waitFor(() => expect(router.currentRoute.value.name).toBe('hoje'))
  })
})

describe('Configurações › Plano', () => {
  it('is a section for the Dono that links to the screen, and is not drawn while billing is off', async () => {
    serve({ billing: billingOf() })
    const on = await openAt('/configuracoes')
    await waitFor(() => expect(on.wrapper.find('section[aria-label="Plano"]').exists()).toBe(true))
    const section = on.wrapper.get('section[aria-label="Plano"]')
    expect(plain(section.text())).toContain('Plano Profissional mensal.')
    expect(link(section, 'Ver plano e faturas').attributes('href')).toBe('/configuracoes/plano')
    // It is first on the screen.
    expect(on.wrapper.findAll('main h2')[0]?.text()).toBe('Plano')
  })

  it('is not drawn while billing is off', async () => {
    serve({ plan: problem(404, 'not_found', 'Não encontrado') })
    const { wrapper } = await openAt('/configuracoes')

    await waitFor(() => expect(wrapper.text()).toContain('Prazos e sinal'))
    expect(wrapper.find('section[aria-label="Plano"]').exists()).toBe(false)
  })

  it('says the trial in the section while it lasts', async () => {
    serve({ billing: trialBilling({ trialDaysLeft: 9 }) })
    const { wrapper } = await openAt('/configuracoes')

    await waitFor(() => expect(wrapper.find('section[aria-label="Plano"]').exists()).toBe(true))
    expect(wrapper.get('section[aria-label="Plano"]').text()).toContain('Teste grátis do Profissional.')
  })

  it('keeps the screen away from a role without billing:manage', async () => {
    serve({ billing: billingOf() })
    const { router } = await openAt('/configuracoes/plano', 'staff')

    expect(router.currentRoute.value.name).toBe('hoje')
  })
})

describe('the banner', () => {
  const banner = (wrapper: VueWrapper) => wrapper.find('.billing-banner')
  const bannerText = (wrapper: VueWrapper) => plain(banner(wrapper).text())

  it('tells the Dono, 3 days before the trial ends with nothing chosen, that the store falls to Básico, with "Ver planos"', async () => {
    serve({ billing: trialBilling({ trialDaysLeft: 3 }) })
    const { wrapper, router } = await openAt('/hoje')
    await waitFor(() => expect(banner(wrapper).exists()).toBe(true))

    expect(bannerText(wrapper)).toContain('Seu teste grátis termina em 3 dias. Sem escolher um plano, a loja passa ao Básico e os anúncios são desligados.')
    await link(banner(wrapper), 'Ver planos').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('plan'))
  })

  it('says what comes after the trial when a plan was chosen, 1 day before it ends, with "Ver plano"', async () => {
    serve({ billing: trialBilling({ trialDaysLeft: 1, pendingChange: { plan: 'avancado', cycle: 'yearly', version: 1, effectiveOn: '2026-12-19' } }) })
    const { wrapper } = await openAt('/hoje')
    await waitFor(() => expect(banner(wrapper).exists()).toBe(true))

    expect(bannerText(wrapper)).toContain('Seu teste grátis termina em 1 dia. Depois dele: Avançado anual.')
    expect(link(banner(wrapper), 'Ver plano').exists()).toBe(true)
  })

  it('is silent earlier in the trial and with nothing marked', async () => {
    serve({ billing: trialBilling({ trialDaysLeft: 4 }) })
    const { wrapper } = await openAt('/hoje')

    await waitFor(() => expect(menu(wrapper)).toContain('Pedidos'))
    await flushPromises()
    expect(banner(wrapper).exists()).toBe(false)
  })

  it('is silent for everyone else during the trial', async () => {
    serve({ billing: trialBilling({ trialDaysLeft: 2 }) })
    const { wrapper } = await openAt('/hoje', 'staff')

    await waitFor(() => expect(menu(wrapper)).toContain('Hoje'))
    await flushPromises()
    expect(banner(wrapper).exists()).toBe(false)
  })

  it('tells the Dono a past-due invoice and when the store is suspended, with "Pagar"', async () => {
    serve({ billing: billingOf({ state: 'past_due', graceEndsAt: '2026-12-31' }) })
    const { wrapper } = await openAt('/hoje')
    await waitFor(() => expect(banner(wrapper).exists()).toBe(true))

    expect(bannerText(wrapper)).toContain('Fatura do Encomendo vencida. Pague até 31/12/2026 para não suspender a loja.')
    expect(link(banner(wrapper), 'Pagar').attributes('href')).toBe('/configuracoes/plano')
    expect(banner(wrapper).attributes('data-tone')).toBe('alert')
  })

  it('tells everyone else to warn the Dono, with no button', async () => {
    serve({ billing: billingOf({ state: 'past_due', graceEndsAt: '2026-12-31' }) })
    const { wrapper } = await openAt('/hoje', 'staff')
    await waitFor(() => expect(banner(wrapper).exists()).toBe(true))

    expect(bannerText(wrapper)).toBe('A fatura do Encomendo desta loja está vencida. Avise o Dono da loja.')
    expect(banner(wrapper).findAll('a, button')).toHaveLength(0)
  })

  it('tells the Dono a cancel is marked from 7 days before, with "Manter a assinatura"', async () => {
    serve({ billing: billingOf({ cancelOn: '2026-12-25', cancelDaysLeft: 7 }) })
    const { wrapper } = await openAt('/hoje')
    await waitFor(() => expect(banner(wrapper).exists()).toBe(true))

    expect(bannerText(wrapper)).toContain('Assinatura cancelada: a loja fica suspensa em 25/12/2026.')
    expect(link(banner(wrapper), 'Manter a assinatura').exists()).toBe(true)
    expect(banner(wrapper).attributes('data-tone')).toBe('waiting')
  })

  it('tells everyone else the subscription ends, and to talk to the Dono', async () => {
    serve({ billing: billingOf({ cancelOn: '2026-12-07', cancelDaysLeft: 2 }) })
    const { wrapper } = await openAt('/hoje', 'staff')
    await waitFor(() => expect(banner(wrapper).exists()).toBe(true))

    expect(bannerText(wrapper)).toBe('A assinatura do Encomendo desta loja termina em 07/12/2026. Fale com o Dono da loja.')
  })

  it('waits until 7 days before a cancel', async () => {
    serve({ billing: billingOf({ cancelOn: '2026-12-13', cancelDaysLeft: 8 }) })
    const { wrapper } = await openAt('/hoje')

    await waitFor(() => expect(menu(wrapper)).toContain('Pedidos'))
    await flushPromises()
    expect(banner(wrapper).exists()).toBe(false)
  })

  it('says the trial ends today on its last day', async () => {
    serve({ billing: trialBilling({ trialDaysLeft: 0 }) })
    const { wrapper } = await openAt('/hoje')
    await waitFor(() => expect(banner(wrapper).exists()).toBe(true))

    expect(bannerText(wrapper)).toContain('Seu teste grátis termina hoje.')
  })

  it('is not drawn once the cancel took effect: the store is cancelled and unpaid', async () => {
    serve({ billing: billingOf({ state: 'cancelled', unpaid: true, cancelOn: '2026-11-30', cancelOutcome: undefined }) })
    const { wrapper } = await openAt('/hoje', 'staff', { tenant: unpaidStore })

    await waitFor(() => expect(wrapper.text()).toContain('Esta loja está suspensa por falta de pagamento do Encomendo.'))
    expect(banner(wrapper).exists()).toBe(false)
  })

  it('is not drawn on the Plano screen itself', async () => {
    serve({ billing: billingOf({ state: 'past_due', graceEndsAt: '2026-12-31', openInvoices: [] }) })
    const { wrapper } = await openAt('/configuracoes/plano')

    await waitFor(() => expect(wrapper.text()).toContain('Dados de cobrança'))
    expect(banner(wrapper).exists()).toBe(false)
  })
})

describe('a store suspended for not paying Encomendo', () => {
  const suspended = billingOf({ state: 'suspended', unpaid: true, graceEndsAt: '2026-12-01', suspendedOn: '2026-12-01', cancelOutcome: undefined })

  it('takes the Dono to Plano from any other screen, with Plano as the only entry of the menu besides Minha conta', async () => {
    serve({ billing: suspended })
    const { wrapper, router } = await openAt('/hoje', 'owner', { tenant: unpaidStore })

    await waitFor(() => expect(router.currentRoute.value.name).toBe('plan'))
    await waitFor(() => expect(wrapper.text()).toContain('Loja suspensa por falta de pagamento desde'))
    expect(menu(wrapper)).toEqual(['Plano', 'Minha conta'])
    expect(wrapper.findAll('main section a').map((a) => a.text())).not.toContain('Trocar de loja')
  })

  it('keeps Minha conta open for the Dono, and sends every other address to Plano', async () => {
    serve({ billing: suspended })
    server.use(http.get('*/api/v1/admin/me/notifications', () => HttpResponse.json({})))
    const account = await openAt('/minha-conta', 'owner', { tenant: unpaidStore })
    expect(account.router.currentRoute.value.name).toBe('account')
    account.wrapper.unmount()
    closeApps()

    const orders = await openAt('/pedidos', 'owner', { tenant: unpaidStore })
    await waitFor(() => expect(orders.router.currentRoute.value.name).toBe('plan'))
  })

  it('shows everyone else the blocking screen, with "Trocar de loja" and no store data', async () => {
    serve({ plan: problem(403, 'tenant_unpaid', 'Suspensa') })
    const { wrapper, router } = await openAt('/hoje', 'staff', { tenant: unpaidStore })

    expect(router.currentRoute.value.name).toBe('unpaid')
    expect(plain(wrapper.text())).toContain('Esta loja está suspensa por falta de pagamento do Encomendo. Fale com o Dono da loja.')
    expect(link(wrapper, 'Trocar de loja').attributes('href')).toBe('/lojas')
    expect(button(wrapper, 'Sair').exists()).toBe(true)
    expect(wrapper.find('nav').exists()).toBe(false)
  })

  it('does not call the store\'s own routes while unpaid, only the plan', async () => {
    const served = serve({ billing: suspended })
    let settings = 0
    server.use(
      http.get('*/api/v1/admin/settings', () => {
        settings += 1
        return problem(403, 'tenant_unpaid', 'Suspensa')
      }),
    )
    const { wrapper } = await openAt('/hoje', 'owner', { tenant: unpaidStore })
    await waitFor(() => expect(wrapper.text()).toContain('Loja suspensa por falta de pagamento desde'))

    expect(settings).toBe(0)
    expect(served.to('GET', '/plan').length).toBeGreaterThan(0)
  })

  it('learns it from a call that answers tenant_unpaid: the Dono is taken to Plano, everyone else to the blocking screen', async () => {
    serve({ billing: suspended })
    server.use(http.get('*/api/v1/admin/today', () => problem(403, 'tenant_unpaid', 'Suspensa')))
    const dono = await openAt('/hoje')
    await waitFor(() => expect(dono.router.currentRoute.value.name).toBe('plan'))
    dono.wrapper.unmount()
    closeApps()

    serve({ plan: problem(403, 'tenant_unpaid', 'Suspensa') })
    server.use(http.get('*/api/v1/admin/today', () => problem(403, 'tenant_unpaid', 'Suspensa')))
    const other = await openAt('/hoje', 'staff')
    await waitFor(() => expect(other.router.currentRoute.value.name).toBe('unpaid'))
  })

  it('frees the screens again once Plano reads a subscription that is paid', async () => {
    serve({ billing: billingOf() })
    const { wrapper, router } = await openAt('/configuracoes/plano', 'owner', { tenant: unpaidStore })

    await waitFor(() => expect(menu(wrapper)).toContain('Pedidos'))
    expect(menu(wrapper)).not.toContain('Plano')
    await router.push('/pedidos')
    expect(router.currentRoute.value.name).toBe('orders')
  })

  it('sends a visitor of the blocking screen away when the store is paid', async () => {
    serve({ billing: billingOf() })
    const { router } = await openAt('/loja-suspensa', 'staff')

    expect(router.currentRoute.value.name).toBe('hoje')
  })
})

describe('the store picker', () => {
  it('marks an unpaid store "Pagamento pendente", and lets it be chosen', async () => {
    server.use(
      http.post('*/auth/refresh', () =>
        HttpResponse.json(
          authSession({
            tenant: undefined,
            role: undefined,
            permissions: [],
            memberships: [
              { tenant: altaRpm, role: 'owner', status: 'active' },
              { tenant: { id: '0190f3c4-5e1a-7b2c-8d3e-00000000cafe', name: 'Moto Peças Sul', slug: 'motopecas', unpaid: true }, role: 'owner', status: 'active' },
            ],
          }),
        ),
      ),
    )
    const { wrapper } = await openApp('/lojas')

    const items = wrapper.findAll('li')
    expect(items[0]?.text()).not.toContain('Pagamento pendente')
    expect(items[1]?.text()).toContain('Pagamento pendente')
    expect(items[1]?.text()).not.toContain('Suspensa')
    expect(items[1]?.get('button').attributes('disabled')).toBeUndefined()
  })
})

describe('planFromBilling', () => {
  it('keeps the dates the plan read carries', () => {
    expect(planFromBilling(billingOf({ cancelOn: '2026-12-25' })).cancelOn).toBe('2026-12-25')
  })
})
