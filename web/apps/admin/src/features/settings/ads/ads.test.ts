import type { MetaAssets, MetaConnection, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../../pageLoad'
import { button, closeApps, field, openApp } from '../../../testing/app'
import { authSession, problem } from '../../../testing/fixtures'
import { encomendaMontagem, settingsUsing, workflows } from '../../../testing/orders'
import { todayHandler } from '../../../testing/today'
import { waitFor } from '../../../testing/waits'
import { inAndroidShell } from '../../../shell'
import { goToAuthorization } from '../shipping/authorize'
import { assets, connectedMeta } from './testkit'

// Configurações › Anúncios (ADR 0043): the Meta connection in its four states,
// the three pickers, "Desconectar", the way back from Meta, and what each role
// sees: the Dono acts, the Admin and the Funcionário only read.

vi.mock('../../../pageLoad', () => ({ loadPage: vi.fn() }))
vi.mock('../../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))
vi.mock('../shipping/authorize', () => ({ goToAuthorization: vi.fn(() => true) }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
  vi.mocked(goToAuthorization).mockClear()
  vi.mocked(inAndroidShell).mockReturnValue(false)
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const owner: Permission[] = ['order:read', 'settings:read', 'settings:write', 'ads:read', 'ads:connect', 'ads:manage']
const admin: Permission[] = ['order:read', 'settings:read', 'shipping:fee', 'ads:read', 'ads:manage']
const staff: Permission[] = ['order:read', 'ads:read']

const signedInAs = (role: 'owner' | 'admin' | 'staff', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

/** serve answers what Configurações reads, the Meta connection as given and the assets the Dono can pick. */
function serve(connection: MetaConnection | Response, offered: MetaAssets | Response = assets) {
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/shipping/settings', () => HttpResponse.json({ origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' } })),
    http.get('*/api/v1/admin/shipping/posting-fee', () => HttpResponse.json({ postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, version: 1 })),
    // A refusal is cloned: the menu and the section both read the connection, and a Response body is read once.
    http.get('*/api/v1/admin/ads/meta/connection', () => (connection instanceof Response ? connection.clone() : HttpResponse.json(connection))),
    // "Privacidade" sits under the connection; its own specs are in privacy.test.ts.
    http.get('*/api/v1/admin/ads/settings', () => HttpResponse.json({ privacyPageUrl: 'https://altarpm.encomendo.com.br/privacidade', formPrivacyUrl: 'https://altarpm.encomendo.com.br/privacidade', privacyPageNeedsWhatsapp: false, version: 0 })),
    http.get('*/api/v1/admin/ads/meta/assets', () => (offered instanceof Response ? offered.clone() : HttpResponse.json(offered))),
  )
}

async function openAds(connection: MetaConnection | Response, options: { role?: 'owner' | 'admin' | 'staff'; assets?: MetaAssets | Response; path?: string } = {}) {
  const role = options.role ?? 'owner'
  signedInAs(role, { owner, admin, staff }[role])
  serve(connection, options.assets)
  const app = await openApp(options.path ?? '/configuracoes')
  // The menu has an "Anúncios" entry too, so wait for the section itself.
  await waitFor(() => expect(app.wrapper.find('section[aria-label="Anúncios"]').exists()).toBe(true))
  await flushPromises()
  return app
}

const section = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Anúncios"]')
// The connection's own buttons: "Privacidade" sits in the same section with its own "Salvar", covered by privacy.test.ts.
/** hasPickers is true while the three pickers' form is drawn; the form of "Privacidade" is not it. */
const hasPickers = (wrapper: VueWrapper) => section(wrapper).findAll('form').some((form) => form.element.closest('section[aria-label="Privacidade"]') === null)
const buttons = (wrapper: VueWrapper) =>
  section(wrapper)
    .findAll('button')
    .filter((candidate) => candidate.element.closest('section[aria-label="Privacidade"]') === null)
    .map((candidate) => candidate.text())
const options = (wrapper: VueWrapper, label: string) => field(section(wrapper), label).findAll('option').map((option) => option.text())

describe('the Anúncios section', () => {
  it('is the last block of Configurações, with its own heading', async () => {
    const { wrapper } = await openAds({ state: 'none' })

    const headings = wrapper.findAll('h2').map((heading) => heading.text())
    expect(headings.at(-1)).toBe('Anúncios')
    expect(section(wrapper).get('h2').text()).toBe('Anúncios')
  })

  it('is not drawn at all while the server has Meta off (404)', async () => {
    signedInAs('owner', owner)
    serve(problem(404, 'not_found', 'Não encontrado'))
    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.text()).toContain('Lista de status'))
    await flushPromises()

    expect(wrapper.text()).not.toContain('Anúncios')
    expect(wrapper.find('section[aria-label="Anúncios"]').exists()).toBe(false)
  })

  it('says it could not read, and offers "Tentar de novo"', async () => {
    signedInAs('owner', owner)
    serve(problem(503, 'provider_unavailable', 'Indisponível'))
    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.text()).toContain('Não foi possível falar com a Meta agora. Tente de novo em instantes.'))

    server.use(http.get('*/api/v1/admin/ads/meta/connection', () => HttpResponse.json({ state: 'none' })))
    await button(section(wrapper), 'Tentar de novo').trigger('click')
    await flushPromises()

    expect(section(wrapper).text()).not.toContain('Não foi possível falar com a Meta')
    expect(button(section(wrapper), 'Conectar a Meta').exists()).toBe(true)
  })
})

describe('not connected', () => {
  it('says what Anúncios needs and offers "Conectar a Meta"', async () => {
    const { wrapper } = await openAds({ state: 'none' })

    expect(section(wrapper).text()).toContain('Conecte a conta da Meta da loja para criar anúncios no Facebook e no Instagram.')
    expect(buttons(wrapper)).toEqual(['Conectar a Meta'])
  })

  it('starts the connection and sends the browser to the address the API gave', async () => {
    let started = 0
    const { wrapper } = await openAds({ state: 'none' })
    server.use(
      http.post('*/api/v1/admin/ads/meta/connect', () => {
        started += 1
        return HttpResponse.json({ url: 'https://www.facebook.com/dialog/oauth?state=abc' })
      }),
    )

    await button(section(wrapper), 'Conectar a Meta').trigger('click')
    await flushPromises()

    expect(started).toBe(1)
    expect(goToAuthorization).toHaveBeenCalledWith('https://www.facebook.com/dialog/oauth?state=abc')
    expect(section(wrapper).text()).toContain('Abrindo a Meta…')
  })

  it('says Meta did not answer when the connection cannot start, and lets the owner try again', async () => {
    const { wrapper } = await openAds({ state: 'none' })
    server.use(http.post('*/api/v1/admin/ads/meta/connect', () => problem(503, 'provider_unavailable', 'Indisponível')))

    await button(section(wrapper), 'Conectar a Meta').trigger('click')
    await flushPromises()

    expect(goToAuthorization).not.toHaveBeenCalled()
    expect(section(wrapper).get('[role=alert]').text()).toBe('Não foi possível falar com a Meta agora. Tente de novo em instantes.')
    expect(section(wrapper).text()).not.toContain('Abrindo a Meta…')
    expect(button(section(wrapper), 'Conectar a Meta').attributes('disabled')).toBeUndefined()
  })

  it('says it could not go when the address is refused', async () => {
    const { wrapper } = await openAds({ state: 'none' })
    server.use(http.post('*/api/v1/admin/ads/meta/connect', () => HttpResponse.json({ url: 'javascript:alert(1)' })))
    vi.mocked(goToAuthorization).mockReturnValueOnce(false)

    await button(section(wrapper), 'Conectar a Meta').trigger('click')
    await flushPromises()

    expect(section(wrapper).get('[role=alert]').text()).toBe('Não foi possível falar com a Meta agora. Tente de novo em instantes.')
    expect(section(wrapper).text()).not.toContain('Abrindo a Meta…')
  })

  it('stops saying "Abrindo a Meta…" when Back restores the page from the cache', async () => {
    const { wrapper } = await openAds({ state: 'none' })
    server.use(http.post('*/api/v1/admin/ads/meta/connect', () => HttpResponse.json({ url: 'https://www.facebook.com/dialog/oauth?state=abc' })))
    await button(section(wrapper), 'Conectar a Meta').trigger('click')
    await flushPromises()
    expect(section(wrapper).text()).toContain('Abrindo a Meta…')

    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }))
    await flushPromises()

    expect(section(wrapper).text()).not.toContain('Abrindo a Meta…')
  })
})

describe('choosing', () => {
  it('shows the three pickers from what Meta offers, with an account that is not in reais disabled', async () => {
    const { wrapper } = await openAds({ state: 'choosing' })

    expect(options(wrapper, 'Página do Facebook')).toEqual(['Escolha…', 'Alta RPM Acessórios', 'Alta RPM Oficina'])
    expect(options(wrapper, 'Conta de anúncios')).toEqual(['Escolha…', 'Conta Alta RPM', 'Conta Internacional (não está em reais)'])
    expect(options(wrapper, 'Conjunto de dados')).toEqual(['Escolha…', 'Dataset Alta RPM'])
    const accounts = field(section(wrapper), 'Conta de anúncios').findAll('option')
    expect(accounts.map((option) => option.attributes('disabled') !== undefined)).toEqual([false, false, true])
    expect(buttons(wrapper)).toEqual(['Salvar'])
  })

  it('leaves a saved choice blank when Meta no longer offers it', async () => {
    const { wrapper } = await openAds(connectedMeta, { assets: { ...assets, pages: [assets.pages[1] as (typeof assets.pages)[number]] } })

    await button(section(wrapper), 'Trocar').trigger('click')
    await flushPromises()

    expect((field(section(wrapper), 'Página do Facebook').element as HTMLSelectElement).value).toBe('')
    expect((field(section(wrapper), 'Conta de anúncios').element as HTMLSelectElement).value).toBe('act_55')
  })

  it('says a list is empty when Meta offers none', async () => {
    const { wrapper } = await openAds({ state: 'choosing' }, { assets: { pages: [], adAccounts: [], datasets: [] } })

    expect(options(wrapper, 'Página do Facebook')).toEqual(['Nenhuma encontrada'])
  })

  it('asks for each choice before calling the API', async () => {
    let saved = 0
    const { wrapper } = await openAds({ state: 'choosing' })
    server.use(
      http.put('*/api/v1/admin/ads/meta/connection', () => {
        saved += 1
        return HttpResponse.json(connectedMeta)
      }),
    )

    await button(section(wrapper), 'Salvar').trigger('click')
    await flushPromises()

    expect(saved).toBe(0)
    expect(section(wrapper).text()).toContain('Escolha a Página do Facebook.')
    expect(section(wrapper).text()).toContain('Escolha a conta de anúncios.')
    expect(section(wrapper).text()).toContain('Escolha o conjunto de dados.')
    expect(section(wrapper).get('[role=alert]').text()).toBe('Confira os campos destacados.')
  })

  it('saves the choice and shows the connected state with the names', async () => {
    let sent: unknown = null
    const { wrapper } = await openAds({ state: 'choosing' })
    server.use(
      http.put('*/api/v1/admin/ads/meta/connection', async ({ request }) => {
        sent = await request.json()
        return HttpResponse.json(connectedMeta)
      }),
    )

    await field(section(wrapper), 'Página do Facebook').setValue('1001')
    await field(section(wrapper), 'Conta de anúncios').setValue('act_55')
    await field(section(wrapper), 'Conjunto de dados').setValue('9001')
    await button(section(wrapper), 'Salvar').trigger('click')
    await flushPromises()

    expect(sent).toEqual({ pageId: '1001', adAccountId: 'act_55', datasetId: '9001' })
    expect(section(wrapper).get('[role=status]').text()).toBe('Meta conectada.')
    expect(section(wrapper).text()).toContain('Alta RPM Acessórios')
    expect(section(wrapper).text()).toContain('Conta Alta RPM')
    expect(section(wrapper).text()).toContain('Dataset Alta RPM')
    expect(hasPickers(wrapper)).toBe(false)
  })

  it('shows the API\'s refusal of an account that is not in reais next to the field', async () => {
    const { wrapper } = await openAds({ state: 'choosing' })
    server.use(
      http.put('*/api/v1/admin/ads/meta/connection', () =>
        HttpResponse.json(
          { type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'adAccountId', message: 'A conta de anúncios precisa estar em reais (BRL).' }] },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )

    await field(section(wrapper), 'Página do Facebook').setValue('1001')
    await field(section(wrapper), 'Conta de anúncios').setValue('act_55')
    await field(section(wrapper), 'Conjunto de dados').setValue('9001')
    await button(section(wrapper), 'Salvar').trigger('click')
    await flushPromises()

    const account = field(section(wrapper), 'Conta de anúncios')
    expect(section(wrapper).get(`#${account.attributes('aria-describedby')}`).text()).toBe('A conta de anúncios precisa estar em reais (BRL).')
    expect(hasPickers(wrapper)).toBe(true)
  })

  it('shows the refusal of a Page another store already uses under "Página do Facebook"', async () => {
    const { wrapper } = await openAds({ state: 'choosing' })
    server.use(
      http.put('*/api/v1/admin/ads/meta/connection', () =>
        HttpResponse.json(
          { type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'pageId', message: 'Esta página já está conectada a outra loja do Encomendo.' }] },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )

    await field(section(wrapper), 'Página do Facebook').setValue('1001')
    await field(section(wrapper), 'Conta de anúncios').setValue('act_55')
    await field(section(wrapper), 'Conjunto de dados').setValue('9001')
    await button(section(wrapper), 'Salvar').trigger('click')
    await flushPromises()

    const picker = field(section(wrapper), 'Página do Facebook')
    expect(section(wrapper).get(`#${picker.attributes('aria-describedby')}`).text()).toBe('Esta página já está conectada a outra loja do Encomendo.')
    expect(field(section(wrapper), 'Conta de anúncios').attributes('aria-describedby')).toBeUndefined()
  })

  it.each([
    ['provider_unavailable', 503, 'Não foi possível falar com a Meta agora. Tente de novo em instantes.'],
    ['provider_refused', 422, 'A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo.'],
    ['meta_not_connected', 409, 'Conecte a Meta em Configurações › Anúncios.'],
  ])('says %s in words when saving fails', async (code, status, text) => {
    const { wrapper } = await openAds({ state: 'choosing' })
    server.use(http.put('*/api/v1/admin/ads/meta/connection', () => problem(status, code, 'Erro')))

    await field(section(wrapper), 'Página do Facebook').setValue('1001')
    await field(section(wrapper), 'Conta de anúncios').setValue('act_55')
    await field(section(wrapper), 'Conjunto de dados').setValue('9001')
    await button(section(wrapper), 'Salvar').trigger('click')
    await flushPromises()

    expect(section(wrapper).get('[role=alert]').text()).toBe(text)
  })

  it.each([
    ['provider_unavailable', 503, 'Não foi possível falar com a Meta agora. Tente de novo em instantes.'],
    ['provider_refused', 422, 'A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo.'],
    ['meta_not_connected', 409, 'Conecte a Meta em Configurações › Anúncios.'],
  ])('says %s when the lists cannot be read, and reads them again on "Tentar de novo"', async (code, status, text) => {
    const { wrapper } = await openAds({ state: 'choosing' }, { assets: problem(status, code, 'Erro') })

    expect(section(wrapper).get('[role=alert]').text()).toBe(text)
    expect(hasPickers(wrapper)).toBe(false)

    server.use(http.get('*/api/v1/admin/ads/meta/assets', () => HttpResponse.json(assets)))
    await button(section(wrapper), 'Tentar de novo').trigger('click')
    await flushPromises()

    expect(options(wrapper, 'Página do Facebook')).toContain('Alta RPM Acessórios')
  })
})

describe('connected', () => {
  it('shows the Page, the ad account and the dataset, with "Trocar" and "Desconectar"', async () => {
    const { wrapper } = await openAds(connectedMeta)

    const text = section(wrapper).text()
    expect(text).toContain('Meta conectada')
    expect(text).toContain('Página do Facebook')
    expect(text).toContain('Alta RPM Acessórios')
    expect(text).toContain('Conta de anúncios')
    expect(text).toContain('Conta Alta RPM')
    expect(text).toContain('Conjunto de dados')
    expect(text).toContain('Dataset Alta RPM')
    expect(section(wrapper).find('svg').exists()).toBe(true)
    expect(buttons(wrapper)).toEqual(['Trocar', 'Desconectar'])
    expect(hasPickers(wrapper)).toBe(false)
  })

  it('says how orders are measured, with the dataset\'s name, and that the CPF, address and items never go', async () => {
    const { wrapper } = await openAds(connectedMeta)

    expect(section(wrapper).text()).toContain(
      'Medição de pedidos: a página da loja pede permissão aos clientes. Os pedidos de quem aceitar são enviados à Meta pelo conjunto de dados Dataset Alta RPM. Nunca o CPF ou CNPJ, o endereço ou os itens.',
    )
    expect(section(wrapper).text()).not.toContain('Os pedidos esperam até 7 dias')
  })

  it('"Trocar" opens the pickers with the choice selected, and "Cancelar" keeps it', async () => {
    const { wrapper } = await openAds(connectedMeta)

    await button(section(wrapper), 'Trocar').trigger('click')
    await flushPromises()

    expect((field(section(wrapper), 'Página do Facebook').element as HTMLSelectElement).value).toBe('1001')
    expect((field(section(wrapper), 'Conta de anúncios').element as HTMLSelectElement).value).toBe('act_55')
    expect(buttons(wrapper)).toEqual(['Salvar', 'Cancelar'])

    await button(section(wrapper), 'Cancelar').trigger('click')
    expect(hasPickers(wrapper)).toBe(false)
    expect(buttons(wrapper)).toEqual(['Trocar', 'Desconectar'])
  })

  it('saves another Page from "Trocar"', async () => {
    let sent: unknown = null
    const { wrapper } = await openAds(connectedMeta)
    server.use(
      http.put('*/api/v1/admin/ads/meta/connection', async ({ request }) => {
        sent = await request.json()
        return HttpResponse.json({ ...connectedMeta, page: assets.pages[1] })
      }),
    )

    await button(section(wrapper), 'Trocar').trigger('click')
    await flushPromises()
    await field(section(wrapper), 'Página do Facebook').setValue('1002')
    await button(section(wrapper), 'Salvar').trigger('click')
    await flushPromises()

    expect(sent).toEqual({ pageId: '1002', adAccountId: 'act_55', datasetId: '9001' })
    expect(section(wrapper).text()).toContain('Alta RPM Oficina')
  })

  it('asks before disconnecting, says the ads keep running at Meta, and goes back to "Conectar a Meta"', async () => {
    let deleted = 0
    const { wrapper } = await openAds(connectedMeta)
    server.use(
      http.delete('*/api/v1/admin/ads/meta/connection', () => {
        deleted += 1
        return new HttpResponse(null, { status: 204 })
      }),
    )

    await button(section(wrapper), 'Desconectar').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Desconectar a Meta? Os anúncios que já estão no ar continuam na Meta até você pausá-los lá.')
    await button(dialog, 'Voltar').trigger('click')
    expect(deleted).toBe(0)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)

    await button(section(wrapper), 'Desconectar').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desconectar').trigger('click')
    await flushPromises()

    expect(deleted).toBe(1)
    expect(section(wrapper).get('[role=status]').text()).toBe('Meta desconectada.')
    expect(buttons(wrapper)).toEqual(['Conectar a Meta'])
  })
})

describe('inside the Android shell', () => {
  const sentence = 'Para conectar a Meta, abra o Encomendo no navegador.'

  it('replaces "Conectar a Meta" with the sentence when not connected', async () => {
    vi.mocked(inAndroidShell).mockReturnValue(true)
    const { wrapper } = await openAds({ state: 'none' })

    expect(section(wrapper).text()).toContain('Conecte a conta da Meta da loja para criar anúncios no Facebook e no Instagram.')
    expect(section(wrapper).text()).toContain(sentence)
    expect(buttons(wrapper)).toEqual([])
  })

  it('does the same when the Meta asked to connect again, and keeps "Desconectar"', async () => {
    vi.mocked(inAndroidShell).mockReturnValue(true)
    const { wrapper } = await openAds({ state: 'needs_reconnect' })

    expect(section(wrapper).text()).toContain(sentence)
    expect(buttons(wrapper)).toEqual(['Desconectar'])
  })

  it('still lets the Dono choose, change and disconnect', async () => {
    vi.mocked(inAndroidShell).mockReturnValue(true)
    const choosing = await openAds({ state: 'choosing' })
    expect(buttons(choosing.wrapper)).toEqual(['Salvar'])
    expect(section(choosing.wrapper).text()).not.toContain(sentence)
  })

  it('shows connected as usual, with "Trocar" and "Desconectar"', async () => {
    vi.mocked(inAndroidShell).mockReturnValue(true)
    const { wrapper } = await openAds(connectedMeta)

    expect(buttons(wrapper)).toEqual(['Trocar', 'Desconectar'])
    expect(section(wrapper).text()).not.toContain(sentence)
  })

  it('says nothing about the browser to a role that cannot connect anyway', async () => {
    vi.mocked(inAndroidShell).mockReturnValue(true)
    const { wrapper } = await openAds({ state: 'none' }, { role: 'admin' })

    expect(section(wrapper).text()).not.toContain(sentence)
    expect(section(wrapper).text()).toContain('Só o dono da loja pode conectar a Meta.')
  })
})

describe('needs to reconnect', () => {
  it('says Meta asked for it, in icon and words, with "Conectar a Meta"', async () => {
    const { wrapper } = await openAds({ state: 'needs_reconnect' })

    expect(section(wrapper).text()).toContain('A Meta pediu para conectar de novo.')
    expect(section(wrapper).find('svg').exists()).toBe(true)
    expect(button(section(wrapper), 'Conectar a Meta').exists()).toBe(true)
    expect(button(section(wrapper), 'Desconectar').exists()).toBe(true)
  })

  it('says the orders wait up to 7 days for the new connection, when the dataset is known', async () => {
    const { wrapper } = await openAds({ ...connectedMeta, state: 'needs_reconnect' })

    expect(section(wrapper).text()).toContain('Os pedidos esperam até 7 dias pela nova conexão; depois disso, não são enviados.')
    expect(section(wrapper).text()).not.toContain('Medição de pedidos:')
  })

  it('says nothing about the orders while there is no dataset', async () => {
    const { wrapper } = await openAds({ state: 'needs_reconnect' })

    expect(section(wrapper).text()).not.toContain('Os pedidos esperam')
  })
})

describe('the way back from Meta', () => {
  it.each([
    ['conectado', 'Meta conectada. Agora escolha a página, a conta de anúncios e o conjunto de dados.', 'status'],
    ['recusado', 'A conexão com a Meta foi cancelada.', 'alert'],
    ['expirado', 'O tempo para conectar acabou. Tente de novo.', 'alert'],
    ['sem-permissao', 'Só o dono da loja pode conectar a Meta.', 'alert'],
    ['falhou', 'Não foi possível conectar a Meta. Tente de novo.', 'alert'],
  ])('shows the message for %s once, and drops the query', async (outcome, text, role) => {
    const { wrapper, router } = await openAds({ state: outcome === 'conectado' ? 'choosing' : 'none' }, { path: `/configuracoes?meta=${outcome}#anuncios` })

    expect(section(wrapper).get(`[role=${role}]`).text()).toBe(text)
    expect(router.currentRoute.value.query).toEqual({})
    expect(router.currentRoute.value.hash).toBe('#anuncios')
  })

  it('goes on to the pickers after "conectado"', async () => {
    const { wrapper } = await openAds({ state: 'choosing' }, { path: '/configuracoes?meta=conectado#anuncios' })

    expect(options(wrapper, 'Página do Facebook')).toContain('Alta RPM Acessórios')
  })

  it('shows nothing for an outcome it does not know', async () => {
    const { wrapper, router } = await openAds({ state: 'none' }, { path: '/configuracoes?meta=hackeado#anuncios' })

    expect(section(wrapper).text()).not.toContain('hackeado')
    expect(section(wrapper).find('[role=alert]').exists()).toBe(false)
    expect(router.currentRoute.value.query).toEqual({})
  })
})

describe('who sees what', () => {
  it('lets the Admin read the state, with no buttons, next to the fee form it already had', async () => {
    const { wrapper } = await openAds(connectedMeta, { role: 'admin' })

    expect(section(wrapper).text()).toContain('Alta RPM Acessórios')
    expect(buttons(wrapper)).toEqual([])
    expect(wrapper.text()).toContain('Remuneração por postagem')
  })

  it('tells the Admin only the Dono connects when it is not connected', async () => {
    const { wrapper } = await openAds({ state: 'none' }, { role: 'admin' })

    expect(section(wrapper).text()).toContain('Conecte a conta da Meta da loja para criar anúncios no Facebook e no Instagram.')
    expect(section(wrapper).text()).toContain('Só o dono da loja pode conectar a Meta.')
    expect(buttons(wrapper)).toEqual([])
  })

  it('lets the Funcionário open Configurações for Anúncios alone, with no buttons and no pickers', async () => {
    server.use(http.get('*/api/v1/admin/ads/meta/assets', () => problem(403, 'forbidden', 'Sem permissão')))
    const { wrapper } = await openAds({ state: 'choosing' }, { role: 'staff' })

    expect(wrapper.text()).not.toContain('Lista de status')
    expect(wrapper.text()).not.toContain('Remuneração por postagem')
    expect(section(wrapper).text()).toContain('A conexão com a Meta ainda não foi concluída.')
    expect(buttons(wrapper)).toEqual([])
    expect(hasPickers(wrapper)).toBe(false)
  })

  it('says the Meta must be reconnected by the Dono, without a button', async () => {
    const { wrapper } = await openAds({ state: 'needs_reconnect' }, { role: 'staff' })

    expect(section(wrapper).text()).toContain('A Meta pediu para conectar de novo.')
    expect(section(wrapper).text()).toContain('Só o dono da loja pode conectar a Meta.')
    expect(buttons(wrapper)).toEqual([])
  })

  it('does not draw Anúncios for a role without ads:read', async () => {
    signedInAs('owner', ['order:read', 'settings:read', 'settings:write'])
    serve({ state: 'none' })
    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.text()).toContain('Lista de status'))
    await flushPromises()

    expect(wrapper.find('section[aria-label="Anúncios"]').exists()).toBe(false)
  })
})
