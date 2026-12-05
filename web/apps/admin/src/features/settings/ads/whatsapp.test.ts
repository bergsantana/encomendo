import type { Permission, WhatsAppAccount } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../../pageLoad'
import { button, closeApps, openApp } from '../../../testing/app'
import { authSession, problem } from '../../../testing/fixtures'
import { encomendaMontagem, settingsUsing, workflows } from '../../../testing/orders'
import { todayHandler } from '../../../testing/today'
import { waitFor } from '../../../testing/waits'
import { inAndroidShell } from '../../../shell'
import { account } from '../../campanhas/testkit'
import { signupOrigin } from './embeddedSignup'
import { connectedMeta } from './testkit'

// Configurações › Anúncios › "WhatsApp para campanhas" (ADR 0043, phase 5): the
// account in its three states with its labelled lines, "Conectar o WhatsApp"
// through Meta's popup (the SDK and the message are faked here), "Desconectar",
// the shell's line, and what each role sees.

vi.mock('../../../pageLoad', () => ({ loadPage: vi.fn() }))
vi.mock('../../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
  vi.mocked(inAndroidShell).mockReturnValue(false)
  delete (window as unknown as { FB?: unknown }).FB
  document.head.querySelectorAll('script').forEach((script) => script.remove())
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const owner: Permission[] = ['order:read', 'settings:read', 'settings:write', 'ads:read', 'ads:connect', 'ads:manage']
const admin: Permission[] = ['order:read', 'settings:read', 'shipping:fee', 'ads:read', 'ads:manage']
const staff: Permission[] = ['order:read', 'ads:read']

const none: WhatsAppAccount = { state: 'none', costPerMessage: { cents: 32, currency: 'BRL' } }

interface Seen {
  starts: number
  completes: Record<string, unknown>[]
  disconnects: number
}

/** serve answers what Configurações reads and the WhatsApp routes; `complete` answers the finish of the popup. */
function serve(read: WhatsAppAccount | Response, complete: () => Response = () => HttpResponse.json(account())): Seen {
  const seen: Seen = { starts: 0, completes: [], disconnects: 0 }
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem, { timeZone: 'America/Manaus' }))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/shipping/settings', () => HttpResponse.json({ origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' } })),
    http.get('*/api/v1/admin/shipping/posting-fee', () => HttpResponse.json({ postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, version: 1 })),
    http.get('*/api/v1/admin/ads/meta/connection', () => HttpResponse.json(connectedMeta)),
    http.get('*/api/v1/admin/ads/settings', () => HttpResponse.json({ privacyPageUrl: 'https://altarpm.encomendo.com.br/privacidade', formPrivacyUrl: 'https://altarpm.encomendo.com.br/privacidade', privacyPageNeedsWhatsapp: false, version: 0 })),
    http.get('*/api/v1/admin/campaigns/whatsapp/account', () => (read instanceof Response ? read.clone() : HttpResponse.json(read))),
    http.post('*/api/v1/admin/campaigns/whatsapp/signup', () => {
      seen.starts += 1
      return HttpResponse.json({ appId: 'app-1', configId: 'cfg-1', apiVersion: 'v27.0', state: 'state-1', sessionInfoVersion: '3' })
    }),
    http.post('*/api/v1/admin/campaigns/whatsapp/account', async ({ request }) => {
      seen.completes.push((await request.json()) as Record<string, unknown>)
      return complete()
    }),
    http.delete('*/api/v1/admin/campaigns/whatsapp/account', () => {
      seen.disconnects += 1
      return new HttpResponse(null, { status: 204 })
    }),
  )
  return seen
}

async function open(read: WhatsAppAccount | Response, role: 'owner' | 'admin' | 'staff' = 'owner') {
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions: { owner, admin, staff }[role] }))))
  const seen = serve(read)
  const app = await openApp('/configuracoes')
  await waitFor(() => expect(app.wrapper.find('section[aria-label="WhatsApp para campanhas"]').exists()).toBe(true))
  await flushPromises()
  return { ...app, seen }
}

const card = (wrapper: VueWrapper) => wrapper.get('section[aria-label="WhatsApp para campanhas"]')

/** fakeFacebook is Meta's SDK: `login` keeps the callback, and the test answers it. */
function fakeFacebook() {
  const sdk = {
    init: vi.fn(),
    callback: null as null | ((response: { authResponse?: { code?: string } | null }) => void),
    options: null as null | Record<string, unknown>,
    login: vi.fn((callback: (response: { authResponse?: { code?: string } | null }) => void, options: Record<string, unknown>) => {
      sdk.callback = callback
      sdk.options = options
    }),
  }
  ;(window as unknown as { FB?: unknown }).FB = sdk
  return sdk
}

function metaSays(data: unknown, origin = signupOrigin): void {
  window.dispatchEvent(new MessageEvent('message', { origin, data: JSON.stringify(data) }))
}

const finished = { type: 'WA_EMBEDDED_SIGNUP', event: 'FINISH', data: { waba_id: 'waba-1', phone_number_id: 'phone-1' } }

describe('the section', () => {
  it('is a group of Anúncios under the Meta connection, with its own heading', async () => {
    const { wrapper } = await open(none)

    expect(card(wrapper).get('h3').text()).toBe('WhatsApp para campanhas')
    const sections = wrapper.findAll('section[aria-label]').map((one) => one.attributes('aria-label'))
    expect(sections.indexOf('WhatsApp para campanhas')).toBeGreaterThan(sections.indexOf('Anúncios'))
  })

  it('is not drawn while the server has WhatsApp campaigns off (404)', async () => {
    server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: owner }))))
    serve(problem(404, 'not_found', 'Não encontrado'))
    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.find('section[aria-label="Anúncios"]').exists()).toBe(true))
    await flushPromises()

    expect(wrapper.find('section[aria-label="WhatsApp para campanhas"]').exists()).toBe(false)
  })

  it('says it could not read, and offers "Tentar de novo"', async () => {
    server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: owner }))))
    serve(problem(500, 'internal', 'Erro'))
    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.text()).toContain('O servidor não respondeu. Tente de novo em instantes.'))

    server.use(http.get('*/api/v1/admin/campaigns/whatsapp/account', () => HttpResponse.json(none)))
    await button(card(wrapper), 'Tentar de novo').trigger('click')
    await flushPromises()
    expect(card(wrapper).text()).toContain('Conecte o WhatsApp da loja')
  })
})

describe('not connected', () => {
  it('says what it is for, offers the button and says what Meta charges, with the Encomendo charging nothing', async () => {
    const { wrapper } = await open(none)
    const text = card(wrapper).text().replaceAll(' ', ' ')

    expect(text).toContain('Conecte o WhatsApp da loja para enviar campanhas de novidades a quem pediu para receber.')
    expect(button(card(wrapper), 'Conectar o WhatsApp').exists()).toBe(true)
    expect(text).toContain('A Meta cobra cada mensagem entregue na conta do WhatsApp da loja, cerca de R$ 0,32 por mensagem. O Encomendo não cobra nada pelas campanhas.')
  })

  it('shows the Admin and the Funcionário the state with no button', async () => {
    const first = await open(none, 'admin')
    expect(first.wrapper.get('section[aria-label="WhatsApp para campanhas"]').text()).toContain('Só o dono da loja pode conectar o WhatsApp.')
    expect(card(first.wrapper).findAll('button')).toHaveLength(0)
    first.wrapper.unmount()
    closeApps()

    const second = await open(none, 'staff')
    expect(card(second.wrapper).findAll('button')).toHaveLength(0)
  })

  it('in the Android app says to open the browser, in place of the button', async () => {
    vi.mocked(inAndroidShell).mockReturnValue(true)
    const { wrapper } = await open(none)

    expect(card(wrapper).text()).toContain('Para conectar o WhatsApp, abra o Encomendo no navegador.')
    expect(card(wrapper).findAll('button').map((one) => one.text())).not.toContain('Conectar o WhatsApp')
  })
})

describe('connected', () => {
  it('shows the labelled lines as the server sent them, with the time of the last read', async () => {
    const { wrapper } = await open(account())
    const text = card(wrapper).text().replaceAll(' ', ' ')

    expect(text).toContain('WhatsApp conectado')
    const lines = Object.fromEntries(card(wrapper).findAll('.lines > div').map((one) => [one.get('dt').text(), one.get('dd').text()]))
    expect(lines['Número']).toBe('(92) 99123-4567')
    expect(lines['Nome exibido']).toBe('Alta RPM')
    expect(lines['Qualidade']).toBe('Alta')
    expect(lines['Limite de envio']).toContain('250 pessoas por dia')
    expect(lines['Limite de envio']).toContain('A Meta aumenta o limite quando a loja verifica a empresa na Meta e as mensagens são bem recebidas.')
    expect(lines['Pagamento na Meta']).toBe('Cadastrado')
    expect(lines['App WhatsApp Business']).toBe('Este número continua no app WhatsApp Business. As respostas às campanhas chegam lá.')
    expect(text).toContain('Atualizado às 11:00.')
    expect(button(card(wrapper), 'Desconectar').exists()).toBe(true)
  })

  it('words the other states of the name, the quality, the limit, the payment and the app', async () => {
    const { wrapper } = await open(account({ nameStatus: 'pending', quality: 'low', messagingLimit: null, billingReady: false, coexistence: false }))
    const lines = Object.fromEntries(card(wrapper).findAll('.lines > div').map((one) => [one.get('dt').text(), one.get('dd').text()]))

    expect(lines['Nome exibido']).toContain('Em análise pela Meta')
    expect(lines['Qualidade']).toContain('Baixa')
    expect(lines['Qualidade']).toContain('Muitas pessoas bloquearam ou denunciaram as mensagens. Envie menos e só para quem pediu.')
    expect(lines['Limite de envio']).toContain('Sem limite')
    expect(lines['Pagamento na Meta']).toBe('Falta cadastrar a forma de pagamento na conta do WhatsApp na Meta. Sem ela, as campanhas não são enviadas.')
    expect(lines['App WhatsApp Business']).toBe('Este número não está no app WhatsApp Business. O Encomendo não mostra respostas: ele só lê quem responde Parar.')
  })

  it('says a refused name and an unknown quality, and leaves out what Meta did not say', async () => {
    const { wrapper } = await open(account({ nameStatus: 'rejected', quality: 'unknown', billingReady: undefined, coexistence: undefined }))
    const lines = Object.fromEntries(card(wrapper).findAll('.lines > div').map((one) => [one.get('dt').text(), one.get('dd').text()]))

    expect(lines['Nome exibido']).toContain('Recusado pela Meta. Corrija no WhatsApp Manager da Meta.')
    expect(lines['Qualidade']).toBe('Sem avaliação ainda')
    expect(Object.keys(lines)).not.toContain('Pagamento na Meta')
    expect(Object.keys(lines)).not.toContain('App WhatsApp Business')
  })

  it('shows the Funcionário the state and the lines with no buttons', async () => {
    const { wrapper } = await open(account(), 'staff')

    expect(card(wrapper).text()).toContain('(92) 99123-4567')
    expect(card(wrapper).findAll('button')).toHaveLength(0)
  })

  it('never shows a token', async () => {
    const { wrapper } = await open(account())

    expect(card(wrapper).text()).not.toMatch(/token|secret/i)
  })

  it('"Desconectar" asks what happens to the campaigns, then disconnects and says so', async () => {
    const { wrapper, seen } = await open(account())

    await button(card(wrapper), 'Desconectar').trigger('click')
    expect(wrapper.get('[role=dialog]').text()).toContain('Desconectar o WhatsApp? As campanhas em envio são canceladas. Os modelos, as campanhas e os aceites continuam guardados.')
    await button(wrapper.get('[role=dialog]') as unknown as VueWrapper, 'Desconectar').trigger('click')
    await flushPromises()

    expect(seen.disconnects).toBe(1)
    expect(card(wrapper).text()).toContain('WhatsApp desconectado.')
    expect(card(wrapper).text()).toContain('Conecte o WhatsApp da loja')
  })

  it('"Voltar" leaves it connected', async () => {
    const { wrapper, seen } = await open(account())

    await button(card(wrapper), 'Desconectar').trigger('click')
    await button(wrapper.get('[role=dialog]') as unknown as VueWrapper, 'Voltar').trigger('click')

    expect(seen.disconnects).toBe(0)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })
})

describe('needing a new login', () => {
  it('says Meta asked for it, with "Conectar o WhatsApp" and "Desconectar" for the Dono', async () => {
    const { wrapper } = await open(account({ state: 'needs_reconnect' }))

    expect(card(wrapper).text()).toContain('A Meta pediu para conectar o WhatsApp de novo.')
    expect(card(wrapper).findAll('button').map((one) => one.text())).toEqual(['Conectar o WhatsApp', 'Desconectar'])
  })

  it('in the Android app keeps "Desconectar" and says to open the browser', async () => {
    vi.mocked(inAndroidShell).mockReturnValue(true)
    const { wrapper } = await open(account({ state: 'needs_reconnect' }))

    expect(card(wrapper).text()).toContain('Para conectar o WhatsApp, abra o Encomendo no navegador.')
    expect(card(wrapper).findAll('button').map((one) => one.text())).toEqual(['Desconectar'])
  })
})

describe('"Conectar o WhatsApp"', () => {
  it('loads no Meta script before the click', async () => {
    await open(none)

    expect(document.querySelector('script[src*="facebook"]')).toBeNull()
    expect((window as unknown as { FB?: unknown }).FB).toBeUndefined()
  })

  it('asks the server for the signup, opens Meta\'s popup with it and says to finish in its window', async () => {
    const sdk = fakeFacebook()
    const { wrapper, seen } = await open(none)

    await button(card(wrapper), 'Conectar o WhatsApp').trigger('click')
    await waitFor(() => expect(sdk.login).toHaveBeenCalledTimes(1))

    expect(seen.starts).toBe(1)
    expect(sdk.init).toHaveBeenCalledWith({ appId: 'app-1', version: 'v27.0', autoLogAppEvents: true, xfbml: false })
    expect(sdk.options).toEqual({ config_id: 'cfg-1', response_type: 'code', override_default_response_type: true, extras: { setup: {}, sessionInfoVersion: '3' } })
    expect(card(wrapper).get('[role=status]').text()).toBe('Termine a conexão na janela da Meta.')
  })

  it('finishes with the code and the ids Meta posted, shows the account and says "WhatsApp conectado."', async () => {
    const sdk = fakeFacebook()
    const { wrapper, seen } = await open(none)
    await button(card(wrapper), 'Conectar o WhatsApp').trigger('click')
    await waitFor(() => expect(sdk.login).toHaveBeenCalled())

    metaSays(finished)
    sdk.callback?.({ authResponse: { code: 'code-1' } })
    await waitFor(() => expect(card(wrapper).text()).toContain('WhatsApp conectado.'))

    expect(seen.completes).toEqual([{ state: 'state-1', code: 'code-1', wabaId: 'waba-1', phoneNumberId: 'phone-1' }])
    expect(card(wrapper).text()).toContain('(92) 99123-4567')
    expect(card(wrapper).find('[role=status]').text()).toBe('WhatsApp conectado.')
  })

  it('does not finish on a message from another origin', async () => {
    const sdk = fakeFacebook()
    const { wrapper, seen } = await open(none)
    await button(card(wrapper), 'Conectar o WhatsApp').trigger('click')
    await waitFor(() => expect(sdk.login).toHaveBeenCalled())

    metaSays(finished, 'https://evil.example')
    sdk.callback?.({ authResponse: { code: 'code-1' } })
    await flushPromises()

    expect(seen.completes).toEqual([])
    expect(card(wrapper).get('[role=status]').text()).toBe('Termine a conexão na janela da Meta.')
  })

  it('says it was cancelled when Meta says CANCEL', async () => {
    const sdk = fakeFacebook()
    const { wrapper, seen } = await open(none)
    await button(card(wrapper), 'Conectar o WhatsApp').trigger('click')
    await waitFor(() => expect(sdk.login).toHaveBeenCalled())

    metaSays({ type: 'WA_EMBEDDED_SIGNUP', event: 'CANCEL', data: { current_step: 'Phone' } })
    await waitFor(() => expect(card(wrapper).text()).toContain('A conexão com o WhatsApp foi cancelada.'))

    expect(seen.completes).toEqual([])
    expect(button(card(wrapper), 'Conectar o WhatsApp').attributes('disabled')).toBeUndefined()
  })

  it('says the browser held the window back when the login answers at once with nothing', async () => {
    const sdk = fakeFacebook()
    const { wrapper } = await open(none)
    await button(card(wrapper), 'Conectar o WhatsApp').trigger('click')
    await waitFor(() => expect(sdk.login).toHaveBeenCalled())

    sdk.callback?.({ authResponse: null })
    await waitFor(() => expect(card(wrapper).text()).toContain('O navegador bloqueou a janela da Meta. Permita janelas deste site e tente de novo.'))
  })

  it('says the script did not load when Meta\'s SDK is blocked', async () => {
    const { wrapper } = await open(none)

    await button(card(wrapper), 'Conectar o WhatsApp').trigger('click')
    await waitFor(() => expect(document.querySelector('script[src*="facebook"]')).not.toBeNull())
    document.querySelector('script[src*="facebook"]')?.dispatchEvent(new Event('error'))
    await waitFor(() => expect(card(wrapper).text()).toContain('Não foi possível conectar o WhatsApp. Tente de novo.'))
  })

  it.each([
    [400, { errors: [{ field: 'phoneNumberId', message: 'Texto do servidor' }] }, 'invalid', 'Este número de WhatsApp já está conectado a outra loja do Encomendo.'],
    [400, { errors: [{ field: 'state', message: 'Texto do servidor' }] }, 'invalid', 'O tempo para conectar acabou. Tente de novo.'],
    [403, {}, 'forbidden', 'Só o dono da loja pode conectar o WhatsApp.'],
    [422, {}, 'provider_refused', 'Não foi possível conectar o WhatsApp. Tente de novo.'],
    [503, {}, 'provider_unavailable', 'Não foi possível falar com a Meta agora. Tente de novo em instantes.'],
  ])('words the refusal %i of the finish (%j)', async (status, extra, code, text) => {
    const sdk = fakeFacebook()
    const { wrapper } = await open(none)
    server.use(http.post('*/api/v1/admin/campaigns/whatsapp/account', () => HttpResponse.json({ type: 'about:blank', title: 'Texto do servidor', status, code, ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })))
    await button(card(wrapper), 'Conectar o WhatsApp').trigger('click')
    await waitFor(() => expect(sdk.login).toHaveBeenCalled())

    metaSays(finished)
    sdk.callback?.({ authResponse: { code: 'code-1' } })
    await waitFor(() => expect(card(wrapper).text()).toContain(text))

    expect(card(wrapper).text()).not.toContain('Texto do servidor')
    expect(card(wrapper).find('[role=alert]').exists()).toBe(true)
  })

  it('words a refusal to start', async () => {
    fakeFacebook()
    const { wrapper } = await open(none)
    server.use(http.post('*/api/v1/admin/campaigns/whatsapp/signup', () => problem(403, 'forbidden', 'Sem permissão')))

    await button(card(wrapper), 'Conectar o WhatsApp').trigger('click')
    await waitFor(() => expect(card(wrapper).text()).toContain('Só o dono da loja pode conectar o WhatsApp.'))
  })
})
