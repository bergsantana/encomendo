import type { AdsSettings, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, openApp } from '../../../testing/app'
import { authSession, problem } from '../../../testing/fixtures'
import { encomendaMontagem, settingsUsing, workflows } from '../../../testing/orders'
import { todayHandler } from '../../../testing/today'
import { waitFor } from '../../../testing/waits'
import { connectedMeta } from './testkit'

// Configurações › Anúncios › "Privacidade" (ADR 0043, phase 3): the store's own
// privacy link for the lead forms, "Ver o aviso da loja", and who may change it.

vi.mock('../../../pageLoad', () => ({ loadPage: vi.fn() }))
vi.mock('../../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const owner: Permission[] = ['order:read', 'settings:read', 'settings:write', 'ads:read', 'ads:connect', 'ads:manage']
const admin: Permission[] = ['order:read', 'settings:read', 'shipping:fee', 'ads:read', 'ads:manage']
const staff: Permission[] = ['order:read', 'ads:read']

const noticeUrl = 'https://altarpm.encomendo.com.br/privacidade'
const unsaved: AdsSettings = { privacyPageUrl: noticeUrl, formPrivacyUrl: noticeUrl, privacyPageNeedsWhatsapp: false, version: 0 }
const own: AdsSettings = { privacyUrl: 'https://alta.example/privacidade', privacyPageUrl: noticeUrl, formPrivacyUrl: 'https://alta.example/privacidade', privacyPageNeedsWhatsapp: false, version: 3 }

interface Put {
  body: unknown
}

/** serve answers Configurações and the privacy settings as given; each save is recorded and answered by `save`. */
function serve(read: AdsSettings | Response, save: (body: Record<string, unknown>) => Response = () => HttpResponse.json(unsaved)) {
  const puts: Put[] = []
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/shipping/settings', () => HttpResponse.json({ origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' } })),
    http.get('*/api/v1/admin/shipping/posting-fee', () => HttpResponse.json({ postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, version: 1 })),
    http.get('*/api/v1/admin/ads/meta/connection', () => HttpResponse.json(connectedMeta)),
    http.get('*/api/v1/admin/ads/settings', () => (read instanceof Response ? read.clone() : HttpResponse.json(read))),
    http.put('*/api/v1/admin/ads/settings', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      puts.push({ body })
      return save(body)
    }),
  )
  return puts
}

async function open(permissions: Permission[], role: 'owner' | 'admin' | 'staff' = 'owner') {
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))
  const app = await openApp('/configuracoes')
  await waitFor(() => expect(app.wrapper.find('section[aria-label="Privacidade"]').exists()).toBe(true))
  await flushPromises()
  return app
}

const privacy = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Privacidade"]')

describe('"Privacidade"', () => {
  it('is a group of Anúncios, with the field, its hint, the link to the notice and what applies to the next ads', async () => {
    serve(unsaved)
    const { wrapper } = await open(owner)

    expect(privacy(wrapper).get('h3').text()).toBe('Privacidade')
    expect((field(privacy(wrapper), 'Link da sua política de privacidade').element as HTMLInputElement).value).toBe('')
    expect(privacy(wrapper).text()).toContain('Os anúncios com formulário levam a este link. Sem ele, usam o aviso que o Encomendo publica para a loja.')
    expect(privacy(wrapper).text()).toContain('Vale para os próximos anúncios com formulário. Os que já estão na Meta continuam com o link de antes.')
    const notice = wrapper.findAll('a').find((anchor) => anchor.text() === 'Ver o aviso da loja')
    expect(notice?.attributes('href')).toBe(noticeUrl)
    expect(notice?.attributes('target')).toBe('_blank')
    expect(notice?.attributes('rel')).toContain('noopener')
  })

  it('shows the store\'s own link when it has one', async () => {
    serve(own)
    const { wrapper } = await open(owner)

    expect((field(privacy(wrapper), 'Link da sua política de privacidade').element as HTMLInputElement).value).toBe('https://alta.example/privacidade')
  })

  it('the Dono saves the link with the version it read, and says "Link salvo."', async () => {
    const puts = serve(unsaved, () => HttpResponse.json(own))
    const { wrapper } = await open(owner)

    await field(privacy(wrapper), 'Link da sua política de privacidade').setValue('  https://alta.example/privacidade ')
    await privacy(wrapper).get('form').trigger('submit')
    await flushPromises()

    expect(puts).toEqual([{ body: { privacyUrl: 'https://alta.example/privacidade', version: 0 } }])
    expect(privacy(wrapper).get('[role=status]').text()).toBe('Link salvo.')
    expect((field(privacy(wrapper), 'Link da sua política de privacidade').element as HTMLInputElement).value).toBe('https://alta.example/privacidade')
  })

  it('emptied and saved, it goes back to the notice of the Encomendo and says so', async () => {
    const puts = serve(own, () => HttpResponse.json({ ...unsaved, version: 4 }))
    const { wrapper } = await open(owner)

    await field(privacy(wrapper), 'Link da sua política de privacidade').setValue('')
    await privacy(wrapper).get('form').trigger('submit')
    await flushPromises()

    expect(puts).toEqual([{ body: { privacyUrl: null, version: 3 } }])
    expect(privacy(wrapper).get('[role=status]').text()).toBe('Agora os formulários usam o aviso do Encomendo.')
  })

  it('checks the link before calling: https only, and not too long', async () => {
    const puts = serve(unsaved)
    const { wrapper } = await open(owner)

    await field(privacy(wrapper), 'Link da sua política de privacidade').setValue('http://alta.example/privacidade')
    await privacy(wrapper).get('form').trigger('submit')
    expect(privacy(wrapper).text()).toContain('Use um link que comece com https://.')

    await field(privacy(wrapper), 'Link da sua política de privacidade').setValue(`https://alta.example/${'x'.repeat(190)}`)
    await privacy(wrapper).get('form').trigger('submit')
    expect(privacy(wrapper).text()).toContain('O link é longo demais.')
    expect(puts).toEqual([])
  })

  it('puts the server\'s refusal of the link next to the field', async () => {
    serve(unsaved, () =>
      HttpResponse.json({ type: 'about:blank', title: 'Confira', status: 400, code: 'invalid', errors: [{ field: 'privacyUrl', message: 'Use um link que comece com https://.' }] }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } }),
    )
    const { wrapper } = await open(owner)

    await field(privacy(wrapper), 'Link da sua política de privacidade').setValue('https://alta.example/p')
    await privacy(wrapper).get('form').trigger('submit')
    await flushPromises()

    expect(privacy(wrapper).text()).toContain('Use um link que comece com https://.')
  })

  it('says the settings changed when someone saved first, and "Recarregar" reads them again', async () => {
    serve(unsaved, () => problem(409, 'version_conflict', 'Conflito'))
    const { wrapper } = await open(owner)
    await field(privacy(wrapper), 'Link da sua política de privacidade').setValue('https://alta.example/p')
    await privacy(wrapper).get('form').trigger('submit')
    await flushPromises()

    expect(privacy(wrapper).get('[role=alert]').text()).toBe('As configurações de anúncios mudaram. Recarregue e tente de novo.')
    server.use(http.get('*/api/v1/admin/ads/settings', () => HttpResponse.json(own)))
    await button(privacy(wrapper), 'Recarregar').trigger('click')
    await flushPromises()

    expect((field(privacy(wrapper), 'Link da sua política de privacidade').element as HTMLInputElement).value).toBe('https://alta.example/privacidade')
    expect(privacy(wrapper).find('[role=alert]').exists()).toBe(false)
  })

  it('tells a store with neither a WhatsApp nor its own link what to fill in', async () => {
    serve({ ...unsaved, privacyPageNeedsWhatsapp: true })
    const { wrapper } = await open(owner)

    expect(privacy(wrapper).text()).toContain('O aviso do Encomendo mostra o WhatsApp da loja. Informe o WhatsApp em Configurações para criar anúncios com formulário, ou use o seu próprio link.')
  })

  it('does not say it when the store has its own link', async () => {
    serve({ ...own, privacyPageNeedsWhatsapp: true })
    const { wrapper } = await open(owner)

    expect(privacy(wrapper).text()).not.toContain('O aviso do Encomendo mostra o WhatsApp da loja.')
  })

  it.each([
    ['Admin', admin, 'admin'],
    ['Funcionário', staff, 'staff'],
  ] as const)('the %s reads it: the link is there, locked, with no "Salvar"', async (_name, permissions, role) => {
    serve(own)
    const { wrapper } = await open(permissions, role)

    const input = field(privacy(wrapper), 'Link da sua política de privacidade').element as HTMLInputElement
    expect(input.value).toBe('https://alta.example/privacidade')
    expect(input.disabled).toBe(true)
    expect(privacy(wrapper).findAll('button').map((each) => each.text())).not.toContain('Salvar')
    expect(wrapper.findAll('a').some((anchor) => anchor.text() === 'Ver o aviso da loja')).toBe(true)
  })

  it('says it could not read, and tries again', async () => {
    serve(problem(503, 'unavailable', 'Indisponível'))
    server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: owner }))))
    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.find('section[aria-label="Privacidade"]').exists()).toBe(true))

    expect(privacy(wrapper).get('[role=alert]').text()).toBe('O servidor não respondeu. Tente de novo em instantes.')
    server.use(http.get('*/api/v1/admin/ads/settings', () => HttpResponse.json(unsaved)))
    await button(privacy(wrapper), 'Tentar de novo').trigger('click')
    await flushPromises()

    expect(privacy(wrapper).find('[role=alert]').exists()).toBe(false)
  })
})
