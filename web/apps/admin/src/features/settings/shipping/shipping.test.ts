import type { Permission, ShippingSettings } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../../pageLoad'
import { button, closeApps, field, openApp } from '../../../testing/app'
import { authSession, problem } from '../../../testing/fixtures'
import { brl, encomendaMontagem, settingsUsing, workflows } from '../../../testing/orders'
import { todayHandler } from '../../../testing/today'
import { waitFor } from '../../../testing/waits'
import { goToAuthorization } from './authorize'
import { connected, origin, shippingSettings } from './testkit'

// Configurações › Envio (ADR 0038): the Melhor Envio link in its states,
// "Endereço de envio" with "Declarar o valor dos produtos", and "Remuneração
// por postagem" (ADR 0040), its own form for the Dono and, alone, for the
// Admin. The rules have their own file, rules.test.ts.

vi.mock('../../../pageLoad', () => ({ loadPage: vi.fn() }))
vi.mock('./authorize', () => ({ goToAuthorization: vi.fn(() => true) }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
  vi.mocked(goToAuthorization).mockClear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const ownerPermissions: Permission[] = ['order:read', 'settings:read', 'settings:write', 'shipping:connect', 'shipping:buy']

const signedInAs = (role: 'owner' | 'admin', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

/** serve answers what Configurações reads, Envio's settings as given, and the account when one is given. */
function serve(settings: ShippingSettings, account?: ReturnType<typeof connected> | Response) {
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/shipping/settings', () => HttpResponse.json(settings)),
    http.get('*/api/v1/admin/shipping/connection', () => (account instanceof Response ? account : HttpResponse.json(account ?? connected()))),
  )
}

async function openEnvio(settings: ShippingSettings, account?: ReturnType<typeof connected> | Response, path = '/configuracoes') {
  signedInAs('owner', ownerPermissions)
  serve(settings, account)
  const app = await openApp(path)
  await waitFor(() => expect(app.wrapper.text()).toContain('Lista de status'))
  await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando o envio…'))
  await flushPromises()
  return app
}

const plain = (text: string) => text.replace(/\u00a0/g, ' ')
const section = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Envio"]')
const originForm = (wrapper: VueWrapper) => {
  // After the fee form in the DOM: the sheets read Melhor Envio, the fee, then the sender's address (admin v2).
  const found = section(wrapper).findAll('form')[1]
  if (found === undefined) throw new Error('no origin form')
  return found
}
const connection = (wrapper: VueWrapper) => section(wrapper).get('[aria-label="Melhor Envio"]')

beforeEach(() => serve(shippingSettings()))

describe('the Envio section', () => {
  it('comes after Pagamento with its own heading, and loads', async () => {
    server.use(http.get('*/api/v1/admin/payments/account', () => HttpResponse.json({ exists: false, approved: false, anticipation: false, anticipationAvailable: false, ownRates: false, termsAccepted: 0, termsCurrent: 1, termsLabel: '2026-12-02', needsTerms: false, minimum: { cents: 500, currency: 'BRL' }, anticipationCost: null, anticipationEstimate: null, feeBasisPoints: 100 })))
    const { wrapper } = await openEnvio(shippingSettings())

    const headings = wrapper.findAll('h2').map((heading) => heading.text())
    expect(headings.indexOf('Envio')).toBeGreaterThan(headings.indexOf('Pagamento'))
    expect(section(wrapper).get('h2').text()).toBe('Envio')
  })

  it('says it is loading, and offers "Tentar de novo" when the read fails', async () => {
    signedInAs('owner', ownerPermissions)
    serve(shippingSettings())
    let tries = 0
    server.use(
      http.get('*/api/v1/admin/shipping/settings', () => {
        tries += 1
        return tries === 1 ? problem(500, 'internal', 'Erro') : HttpResponse.json(shippingSettings())
      }),
    )
    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(section(wrapper).text()).toContain('O servidor não respondeu. Tente de novo em instantes.'))

    await button(section(wrapper), 'Tentar de novo').trigger('click')
    await flushPromises()

    expect(section(wrapper).text()).not.toContain('O servidor não respondeu')
    expect(section(wrapper).text()).toContain('Endereço de envio')
  })
})

describe('Melhor Envio', () => {
  it('with the server switch off says so and has no button', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: false }))

    expect(connection(wrapper).text()).toContain('O cálculo por transportadora ainda não está disponível. Use a Tabela de frete.')
    expect(connection(wrapper).findAll('button')).toHaveLength(0)
  })

  it('offers "Conectar Melhor Envio" with its sentence and hint when not connected', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true }))

    const card = connection(wrapper)
    expect(card.text()).toContain('Calcule o frete dos Correios e de outras transportadoras e compre etiquetas pela conta da loja no Melhor Envio. Você paga só as etiquetas que comprar, com o saldo da conta.')
    expect(card.text()).toContain('Você entra na sua conta do Melhor Envio e autoriza o Encomendo. Ainda não tem conta? Crie uma no site do Melhor Envio; é grátis.')
    expect(button(card, 'Conectar Melhor Envio').exists()).toBe(true)
  })

  it('starts the authorization and sends the browser to the address the API gave', async () => {
    let started = 0
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true }))
    server.use(
      http.post('*/api/v1/admin/shipping/melhor-envio/connect', () => {
        started += 1
        return HttpResponse.json({ authorizeUrl: 'https://melhorenvio.com.br/oauth/authorize?state=abc' })
      }),
    )

    await button(connection(wrapper), 'Conectar Melhor Envio').trigger('click')
    await flushPromises()

    expect(started).toBe(1)
    expect(goToAuthorization).toHaveBeenCalledWith('https://melhorenvio.com.br/oauth/authorize?state=abc')
    expect(connection(wrapper).text()).toContain('Abrindo o Melhor Envio…')
  })

  it('says it could not start when Melhor Envio does not answer', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true }))
    server.use(http.post('*/api/v1/admin/shipping/melhor-envio/connect', () => problem(503, 'provider_unavailable', 'Indisponível')))

    await button(connection(wrapper), 'Conectar Melhor Envio').trigger('click')
    await flushPromises()

    expect(goToAuthorization).not.toHaveBeenCalled()
    expect(connection(wrapper).get('[role=alert]').text()).toBe('Não foi possível falar com o Melhor Envio agora. Tente de novo em instantes.')
    expect(connection(wrapper).text()).not.toContain('Abrindo o Melhor Envio…')
  })

  it('says it could not go when the authorization address is refused, and lets the owner try again', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true }))
    server.use(http.post('*/api/v1/admin/shipping/melhor-envio/connect', () => HttpResponse.json({ authorizeUrl: 'javascript:alert(1)' })))
    vi.mocked(goToAuthorization).mockReturnValueOnce(false)

    await button(connection(wrapper), 'Conectar Melhor Envio').trigger('click')
    await flushPromises()

    expect(connection(wrapper).get('[role=alert]').text()).toBe('Não foi possível falar com o Melhor Envio agora. Tente de novo em instantes.')
    expect(connection(wrapper).text()).not.toContain('Abrindo o Melhor Envio…')
    expect(button(connection(wrapper), 'Conectar Melhor Envio').attributes('disabled')).toBeUndefined()
  })

  it('stops saying "Abrindo o Melhor Envio…" when Back restores the page from the cache', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true }))
    server.use(http.post('*/api/v1/admin/shipping/melhor-envio/connect', () => HttpResponse.json({ authorizeUrl: 'https://melhorenvio.com.br/oauth/authorize?state=abc' })))
    await button(connection(wrapper), 'Conectar Melhor Envio').trigger('click')
    await flushPromises()
    expect(connection(wrapper).text()).toContain('Abrindo o Melhor Envio…')

    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: false }))
    await flushPromises()
    expect(connection(wrapper).text()).toContain('Abrindo o Melhor Envio…')

    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }))
    await flushPromises()
    expect(connection(wrapper).text()).not.toContain('Abrindo o Melhor Envio…')
    expect(button(connection(wrapper), 'Conectar Melhor Envio').attributes('disabled')).toBeUndefined()
  })

  it('shows the connected account, who connected it and when, and the balance', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true, connection: { state: 'connected' } }))

    const text = plain(connection(wrapper).text())
    expect(text).toContain('Conectado à conta ana@altarpm.com.br')
    expect(text).toContain('Ana Souza')
    expect(text).toContain('Conectado por Ana Souza em 01/12/2026.')
    expect(text).toContain('Saldo no Melhor Envio: R$ 125,50')
    expect(connection(wrapper).get('a').attributes()).toMatchObject({ href: 'https://melhorenvio.com.br', target: '_blank', rel: 'noopener' })
    expect(connection(wrapper).get('a').text()).toBe('Abrir o Melhor Envio')
    expect(button(connection(wrapper), 'Reconectar').exists()).toBe(true)
    expect(button(connection(wrapper), 'Desconectar').exists()).toBe(true)
  })

  it('says the balance is unavailable when Melhor Envio did not give it', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true, connection: { state: 'connected' } }), connected({ balance: null }))

    expect(connection(wrapper).text()).toContain('Saldo indisponível no momento.')
    expect(connection(wrapper).text()).not.toContain('Saldo no Melhor Envio')
  })

  it('still shows the connected state when the account cannot be read', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true, connection: { state: 'connected' } }), problem(503, 'provider_unavailable', 'Indisponível') as unknown as Response)

    expect(connection(wrapper).text()).toContain('Conectado')
    expect(connection(wrapper).text()).toContain('Saldo indisponível no momento.')
    expect(button(connection(wrapper), 'Desconectar').exists()).toBe(true)
  })

  it('asks to reconnect, in icon and words, with the one button', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true, connection: { state: 'needs_reconnect' } }))

    const card = connection(wrapper)
    expect(card.text()).toContain('Reconecte o Melhor Envio para calcular fretes.')
    expect(card.text()).toContain('A autorização da conta venceu ou foi retirada. Até reconectar, o cálculo usa só a Tabela de frete e não dá para comprar etiquetas.')
    expect(card.find('svg').exists()).toBe(true)
    expect(button(card, 'Reconectar Melhor Envio').attributes('class')).toContain('secondary')
  })

  it('"Reconectar" starts the same authorization', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true, connection: { state: 'connected' } }))
    server.use(http.post('*/api/v1/admin/shipping/melhor-envio/connect', () => HttpResponse.json({ authorizeUrl: 'https://melhorenvio.com.br/oauth/authorize?state=def' })))

    await button(connection(wrapper), 'Reconectar').trigger('click')
    await flushPromises()

    expect(goToAuthorization).toHaveBeenCalledWith('https://melhorenvio.com.br/oauth/authorize?state=def')
  })

  it('asks before disconnecting, and says so afterwards', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true, connection: { state: 'connected' } }))
    let deleted = 0
    server.use(
      http.delete('*/api/v1/admin/shipping/melhor-envio/connection', () => {
        deleted += 1
        return new HttpResponse(null, { status: 204 })
      }),
      http.get('*/api/v1/admin/shipping/settings', () => HttpResponse.json(shippingSettings({ melhorEnvioEnabled: true, version: 2 }))),
    )

    await button(connection(wrapper), 'Desconectar').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Desconectar o Melhor Envio? O Encomendo deixa de calcular fretes e comprar etiquetas por esta conta. As etiquetas já compradas continuam valendo no Melhor Envio.')
    await button(dialog, 'Voltar').trigger('click')
    expect(deleted).toBe(0)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)

    await button(connection(wrapper), 'Desconectar').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desconectar').trigger('click')
    await flushPromises()

    await waitFor(() => expect(connection(wrapper).find('[role=status]').exists()).toBe(true))
    expect(deleted).toBe(1)
    expect(connection(wrapper).get('[role=status]').text()).toBe('Melhor Envio desconectado.')
    expect(button(connection(wrapper), 'Conectar Melhor Envio').exists()).toBe(true)
  })
})

describe('the way back from Melhor Envio', () => {
  it.each([
    ['conectado', 'Melhor Envio conectado.', 'status'],
    ['recusado', 'Você não autorizou o Encomendo no Melhor Envio. Nada foi conectado.', 'alert'],
    ['expirado', 'A conexão demorou demais ou foi aberta em outro navegador. Tente de novo.', 'alert'],
    ['sem-permissao', 'Só o Dono da loja conecta o Melhor Envio.', 'alert'],
    ['falhou', 'Não foi possível conectar o Melhor Envio agora. Tente de novo em instantes.', 'alert'],
  ])('shows the message for %s once, and drops the query', async (outcome, text, role) => {
    const { wrapper, router } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true }), undefined, `/configuracoes?melhorEnvio=${outcome}#envio`)

    expect(section(wrapper).get(`[role=${role}]`).text()).toBe(text)
    expect(router.currentRoute.value.query).toEqual({})
    expect(router.currentRoute.value.hash).toBe('#envio')
  })

  it('shows nothing for an outcome it does not know', async () => {
    const { wrapper, router } = await openEnvio(shippingSettings({ melhorEnvioEnabled: true }), undefined, '/configuracoes?melhorEnvio=hackeado#envio')

    expect(section(wrapper).text()).not.toContain('hackeado')
    expect(section(wrapper).find('[role=alert]').exists()).toBe(false)
    expect(router.currentRoute.value.query).toEqual({})
  })
})

describe('Endereço de envio', () => {
  const labels = ['Nome de quem envia', 'CPF ou CNPJ', 'Telefone', 'E-mail', 'CEP', 'Rua', 'Número', 'Complemento', 'Bairro', 'Cidade', 'UF']

  it('has the sender fields and "Declarar o valor dos produtos" on by default', async () => {
    const { wrapper } = await openEnvio(shippingSettings())

    const form = originForm(wrapper)
    expect(form.get('h3').text()).toBe('Endereço de envio')
    expect(form.text()).toContain('Sai na etiqueta como remetente. O CEP é o ponto de partida do frete.')
    expect(form.text()).toContain('Só o Dono vê. O cliente nunca vê.')
    for (const label of labels) expect(field(form, label).element).toBeInstanceOf(HTMLElement)
    const declare = field(form, 'Declarar o valor dos produtos')
    expect((declare.element as HTMLInputElement).checked).toBe(true)
    expect(form.get(`#${declare.attributes('aria-describedby')}`).text()).toBe('Ligado: cada produto vai com o valor que o cliente pagou, e a transportadora cobre esse valor se o pacote se perder. O frete fica um pouco mais caro.')
  })

  it('opens with the saved sender', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ origin, declareValue: false }))

    const form = originForm(wrapper)
    expect((field(form, 'Nome de quem envia').element as HTMLInputElement).value).toBe('Alta RPM Acessórios')
    expect((field(form, 'CEP').element as HTMLInputElement).value).toBe('69050000')
    expect((field(form, 'UF').element as HTMLSelectElement).value).toBe('AM')
    expect((field(form, 'Declarar o valor dos produtos').element as HTMLInputElement).checked).toBe(false)
  })

  it('names every wrong field before calling the API', async () => {
    let called = false
    const { wrapper } = await openEnvio(shippingSettings())
    server.use(
      http.put('*/api/v1/admin/shipping/settings', () => {
        called = true
        return HttpResponse.json(shippingSettings())
      }),
    )
    const form = originForm(wrapper)

    await field(form, 'Nome de quem envia').setValue('Alta RPM')
    await form.trigger('submit')
    await flushPromises()

    for (const message of [
      'Confira o CPF ou CNPJ.',
      'Confira o telefone: use DDD e 8 ou 9 dígitos.',
      'Confira o e-mail.',
      'Confira o CEP: use 8 dígitos.',
      'Informe a rua.',
      'Informe o número (ou S/N).',
      'Informe o bairro.',
      'Informe a cidade.',
      'Escolha a UF.',
    ]) {
      expect(form.text()).toContain(message)
    }
    expect(form.get('[role=alert]').text()).toBe('Confira os campos destacados.')
    expect(called).toBe(false)
  })

  it('saves the sender as digits with the settings\' version, and says so', async () => {
    const bodies: unknown[] = []
    const { wrapper } = await openEnvio(shippingSettings({ version: 4 }))
    server.use(
      http.put('*/api/v1/admin/shipping/settings', async ({ request }) => {
        bodies.push(await request.json())
        return HttpResponse.json(shippingSettings({ origin, version: 5 }))
      }),
    )
    const form = originForm(wrapper)

    await field(form, 'Nome de quem envia').setValue('Alta RPM Acessórios')
    await field(form, 'CPF ou CNPJ').setValue('529.982.247-25')
    await field(form, 'Telefone').setValue('(92) 99123-4567')
    await field(form, 'E-mail').setValue('envio@altarpm.com.br')
    await field(form, 'CEP').setValue('69050-000')
    await field(form, 'Rua').setValue('Avenida Djalma Batista')
    await field(form, 'Número').setValue('1000')
    await field(form, 'Bairro').setValue('Chapada')
    await field(form, 'Cidade').setValue('Manaus')
    await field(form, 'UF').setValue('AM')
    await form.trigger('submit')
    await flushPromises()

    expect(bodies).toEqual([
      {
        origin: { name: 'Alta RPM Acessórios', document: '52998224725', phone: '92991234567', email: 'envio@altarpm.com.br', postalCode: '69050000', street: 'Avenida Djalma Batista', number: '1000', district: 'Chapada', city: 'Manaus', state: 'AM' },
        declareValue: true,
        version: 4,
      },
    ])
    expect(section(wrapper).get('[role=status]').text()).toBe('Endereço de envio salvo.')
  })

  it('saves only "Declarar o valor dos produtos" when the sender is left blank, which clears the origin', async () => {
    const bodies: unknown[] = []
    const { wrapper } = await openEnvio(shippingSettings({ version: 2 }))
    server.use(
      http.put('*/api/v1/admin/shipping/settings', async ({ request }) => {
        bodies.push(await request.json())
        return HttpResponse.json(shippingSettings({ declareValue: false, version: 3 }))
      }),
    )
    const form = originForm(wrapper)

    await field(form, 'Declarar o valor dos produtos').setValue(false)
    await form.trigger('submit')
    await flushPromises()

    expect(bodies).toEqual([{ origin: null, declareValue: false, version: 2 }])
  })

  it('shows the server\'s refusal next to the field it names (origin.postalCode)', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ origin }))
    server.use(
      http.put('*/api/v1/admin/shipping/settings', () =>
        HttpResponse.json(
          { status: 400, code: 'invalid', title: 'Dados inválidos', errors: [{ field: 'origin.postalCode', message: 'Confira o CEP: use 8 dígitos.' }] },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )
    const form = originForm(wrapper)

    await form.trigger('submit')
    await flushPromises()

    expect(field(form, 'CEP').attributes('aria-invalid')).toBe('true')
    expect(form.text()).toContain('Confira o CEP: use 8 dígitos.')
    expect(form.get('[role=alert]').text()).toContain('Confira os campos destacados.')
  })

  it('says someone else saved first, and "Recarregar" reads the settings again', async () => {
    let reads = 0
    const { wrapper } = await openEnvio(shippingSettings({ version: 1 }))
    server.use(
      http.get('*/api/v1/admin/shipping/settings', () => {
        reads += 1
        return HttpResponse.json(shippingSettings({ origin, version: 6 }))
      }),
      http.put('*/api/v1/admin/shipping/settings', () => problem(409, 'version_conflict', 'Conflito')),
    )
    const form = originForm(wrapper)

    await form.trigger('submit')
    await flushPromises()
    expect(form.get('[role=alert]').text()).toContain('Outra pessoa alterou o envio. Recarregue para ver a versão atual.')

    await button(form, 'Recarregar').trigger('click')
    await flushPromises()

    expect(reads).toBe(1)
    const fresh = originForm(wrapper)
    expect((field(fresh, 'Nome de quem envia').element as HTMLInputElement).value).toBe('Alta RPM Acessórios')
    expect(fresh.find('[role=alert]').exists()).toBe(false)
  })
})

const feeForm = (wrapper: VueWrapper) => {
  const found = section(wrapper).findAll('form').find((form) => form.find('legend').exists() && form.get('legend').text() === 'Remuneração por postagem')
  if (found === undefined) throw new Error('no fee form')
  return found
}

const fee = (basisPoints: number, cents: number, version: number) => ({ postingFee: { basisPoints, fixed: brl(cents) }, version })

function invalidFee(): Response {
  return HttpResponse.json(
    {
      status: 400,
      code: 'invalid',
      title: 'Dados inválidos',
      errors: [
        { field: 'postingFee.basisPoints', message: 'Use de 0% a 100%.' },
        { field: 'postingFee.fixedCents', message: 'Use até R$ 100,00.' },
      ],
    },
    { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
  )
}

describe('Remuneração por postagem, for the Dono', () => {
  it('is its own form before the sender, as the sheets read, with its legend, its help and its own save', async () => {
    const { wrapper } = await openEnvio(shippingSettings())

    const form = feeForm(wrapper)
    const fieldset = form.get('fieldset')
    expect(fieldset.get('legend').text()).toBe('Remuneração por postagem')
    expect(form.get(`#${fieldset.attributes('aria-describedby')}`).text()).toBe('Somada a cada opção do Melhor Envio que o cliente vê. O cliente vê só o frete final. A Tabela de frete não muda.')
    expect((field(form, 'Porcentagem sobre o frete').element as HTMLInputElement).value).toBe('')
    expect((field(form, 'Valor fixo por envio').element as HTMLInputElement).value).toBe('')
    expect(button(form, 'Salvar remuneração').exists()).toBe(true)
    expect(section(wrapper).findAll('form').map((found) => found.element).indexOf(form.element)).toBe(0)
    expect(originForm(wrapper).text()).not.toContain('Porcentagem sobre o frete')
  })

  it('opens with the saved fee', async () => {
    const { wrapper } = await openEnvio(shippingSettings({ postingFee: { basisPoints: 1250, fixed: brl(200) } }))

    const form = feeForm(wrapper)
    expect((field(form, 'Porcentagem sobre o frete').element as HTMLInputElement).value).toBe('12,5')
    expect((field(form, 'Valor fixo por envio').element as HTMLInputElement).value).toBe('2,00')
  })

  it('saves "12,5" % and R$ 2,00 as integers on its own route, with the settings\' version', async () => {
    const bodies: unknown[] = []
    const { wrapper } = await openEnvio(shippingSettings({ version: 3 }))
    server.use(
      http.put('*/api/v1/admin/shipping/posting-fee', async ({ request }) => {
        bodies.push(await request.json())
        return HttpResponse.json(fee(1250, 200, 4))
      }),
    )
    const form = feeForm(wrapper)

    await field(form, 'Porcentagem sobre o frete').setValue('12,5')
    await field(form, 'Valor fixo por envio').setValue('2,00')
    await form.trigger('submit')
    await flushPromises()

    expect(bodies).toEqual([{ postingFee: { basisPoints: 1250, fixedCents: 200 }, version: 3 }])
    expect(feeForm(wrapper).get('[role=status]').text()).toBe('Remuneração por postagem salva.')
    const saved = feeForm(wrapper)
    expect((field(saved, 'Porcentagem sobre o frete').element as HTMLInputElement).value).toBe('12,5')
    expect((field(saved, 'Valor fixo por envio').element as HTMLInputElement).value).toBe('2,00')
  })

  it('shares the settings\' one version with the sender, each way, so neither meets a false conflict', async () => {
    const settingsBodies: { version: number }[] = []
    const feeBodies: { version: number }[] = []
    const { wrapper } = await openEnvio(shippingSettings({ version: 3 }))
    server.use(
      http.put('*/api/v1/admin/shipping/posting-fee', async ({ request }) => {
        const body = (await request.json()) as { version: number }
        feeBodies.push(body)
        return HttpResponse.json(fee(1000, 0, body.version + 1))
      }),
      http.put('*/api/v1/admin/shipping/settings', async ({ request }) => {
        const body = (await request.json()) as { version: number }
        settingsBodies.push(body)
        return HttpResponse.json(shippingSettings({ declareValue: false, postingFee: { basisPoints: 1000, fixed: brl(0) }, version: body.version + 1 }))
      }),
    )

    await field(feeForm(wrapper), 'Porcentagem sobre o frete').setValue('10')
    await feeForm(wrapper).trigger('submit')
    await flushPromises()
    // What is typed in the sender's form is kept while the fee saves.
    await field(originForm(wrapper), 'Declarar o valor dos produtos').setValue(false)
    await originForm(wrapper).trigger('submit')
    await flushPromises()
    await feeForm(wrapper).trigger('submit')
    await flushPromises()

    expect(feeBodies.map((body) => body.version)).toEqual([3, 5])
    expect(settingsBodies.map((body) => body.version)).toEqual([4])
    expect(settingsBodies[0]).not.toHaveProperty('postingFee')
  })

  it('names a percent with three decimals or above 100, and a fixed amount above R$ 100,00, before calling the API', async () => {
    let called = false
    const { wrapper } = await openEnvio(shippingSettings())
    server.use(
      http.put('*/api/v1/admin/shipping/posting-fee', () => {
        called = true
        return HttpResponse.json(fee(0, 0, 2))
      }),
    )
    const form = feeForm(wrapper)

    for (const [percent, fixed] of [['12,345', '100,01'], ['100,5', 'dois reais']]) {
      await field(form, 'Porcentagem sobre o frete').setValue(percent)
      await field(form, 'Valor fixo por envio').setValue(fixed)
      await form.trigger('submit')
      await flushPromises()

      expect(field(form, 'Porcentagem sobre o frete').attributes('aria-invalid')).toBe('true')
      expect(form.text()).toContain('Use uma porcentagem de 0 a 100, com até duas casas decimais.')
      expect(field(form, 'Valor fixo por envio').attributes('aria-invalid')).toBe('true')
      expect(form.text()).toContain('Use um valor de R$ 0,00 a R$ 100,00.')
    }
    expect(called).toBe(false)
  })

  it('shows the server\'s refusal next to the fee field it names', async () => {
    const { wrapper } = await openEnvio(shippingSettings())
    server.use(http.put('*/api/v1/admin/shipping/posting-fee', () => invalidFee()))
    const form = feeForm(wrapper)

    await form.trigger('submit')
    await flushPromises()

    expect(field(form, 'Porcentagem sobre o frete').attributes('aria-invalid')).toBe('true')
    expect(field(form, 'Valor fixo por envio').attributes('aria-invalid')).toBe('true')
    expect(form.text()).toContain('Use de 0% a 100%.')
    expect(form.text()).toContain('Use até R$ 100,00.')
    expect(form.get('[role=alert]').text()).toContain('Confira os campos destacados.')
  })

  it('says someone else saved first, and "Recarregar" reads the settings again', async () => {
    let reads = 0
    const { wrapper } = await openEnvio(shippingSettings({ version: 1 }))
    server.use(
      http.get('*/api/v1/admin/shipping/settings', () => {
        reads += 1
        return HttpResponse.json(shippingSettings({ postingFee: { basisPoints: 500, fixed: brl(0) }, version: 6 }))
      }),
      http.put('*/api/v1/admin/shipping/posting-fee', () => problem(409, 'version_conflict', 'Conflito')),
    )
    const form = feeForm(wrapper)

    await form.trigger('submit')
    await flushPromises()
    expect(form.get('[role=alert]').text()).toContain('Outra pessoa alterou o envio. Recarregue para ver a versão atual.')

    await button(form, 'Recarregar').trigger('click')
    await flushPromises()

    expect(reads).toBe(1)
    const fresh = feeForm(wrapper)
    expect((field(fresh, 'Porcentagem sobre o frete').element as HTMLInputElement).value).toBe('5')
    expect(fresh.find('[role=alert]').exists()).toBe(false)
  })
})

describe('Remuneração por postagem, for the Admin', () => {
  const adminPermissions: Permission[] = ['order:read', 'settings:read', 'shipping:buy', 'shipping:fee']

  /** openAsAdmin opens Configurações as the Admin, who reads only the fee; any other read of the screen fails the test. */
  async function openAsAdmin(answer: Response | ReturnType<typeof fee> = fee(1000, 200, 7)) {
    const forbidden: string[] = []
    signedInAs('admin', adminPermissions)
    server.use(
      http.get('*/api/v1/admin/shipping/posting-fee', () => (answer instanceof Response ? answer : HttpResponse.json(answer))),
      // GET /admin/settings stays: every role reads it (settings:read) for the menu's Produção and Estoque.
      ...['status-workflows', 'production/stages', 'shipping/settings', 'shipping/connection', 'payments/account'].map((path) =>
        http.get(`*/api/v1/admin/${path}`, () => {
          forbidden.push(path)
          return problem(403, 'forbidden', 'Sem permissão')
        }),
      ),
    )
    const app = await openApp('/configuracoes')
    await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando o envio…'))
    await flushPromises()
    return { ...app, forbidden }
  }

  it('finds Configurações in the menu and sees only "Envio" with the fee form', async () => {
    const { wrapper, router, forbidden } = await openAsAdmin()

    expect(router.currentRoute.value.name).toBe('settings')
    expect(wrapper.findAll('a').map((a) => a.text())).toContain('Configurações')
    expect(wrapper.get('h1').text()).toBe('Configurações')
    expect(wrapper.findAll('h2').map((heading) => heading.text())).toEqual(['Envio'])
    expect(wrapper.text()).not.toContain('Lista de status')
    expect(wrapper.text()).not.toContain('Endereço de envio')
    expect(wrapper.text()).not.toContain('CPF ou CNPJ')
    expect(wrapper.text()).not.toContain('Salvar tabela')
    expect(forbidden).toEqual([])
    const form = feeForm(wrapper)
    expect((field(form, 'Porcentagem sobre o frete').element as HTMLInputElement).value).toBe('10')
    expect((field(form, 'Valor fixo por envio').element as HTMLInputElement).value).toBe('2,00')
  })

  it('saves the fee with the version it read, and keeps the new one for the next save', async () => {
    const bodies: unknown[] = []
    const { wrapper } = await openAsAdmin()
    server.use(
      http.put('*/api/v1/admin/shipping/posting-fee', async ({ request }) => {
        const body = (await request.json()) as { version: number }
        bodies.push(body)
        return HttpResponse.json(fee(1250, 0, body.version + 1))
      }),
    )

    await field(feeForm(wrapper), 'Porcentagem sobre o frete').setValue('12,5')
    await field(feeForm(wrapper), 'Valor fixo por envio').setValue('')
    await feeForm(wrapper).trigger('submit')
    await flushPromises()
    await feeForm(wrapper).trigger('submit')
    await flushPromises()

    expect(bodies).toEqual([
      { postingFee: { basisPoints: 1250, fixedCents: 0 }, version: 7 },
      { postingFee: { basisPoints: 1250, fixedCents: 0 }, version: 8 },
    ])
    expect(feeForm(wrapper).get('[role=status]').text()).toBe('Remuneração por postagem salva.')
  })

  it('shows the server\'s field errors and a conflict, and "Recarregar" reads the fee again', async () => {
    let reads = 0
    const { wrapper } = await openAsAdmin()
    server.use(http.put('*/api/v1/admin/shipping/posting-fee', () => invalidFee()))
    await feeForm(wrapper).trigger('submit')
    await flushPromises()
    expect(feeForm(wrapper).text()).toContain('Use de 0% a 100%.')

    server.use(
      http.put('*/api/v1/admin/shipping/posting-fee', () => problem(409, 'version_conflict', 'Conflito')),
      http.get('*/api/v1/admin/shipping/posting-fee', () => {
        reads += 1
        return HttpResponse.json(fee(300, 0, 9))
      }),
    )
    await feeForm(wrapper).trigger('submit')
    await flushPromises()
    expect(feeForm(wrapper).get('[role=alert]').text()).toContain('Outra pessoa alterou o envio. Recarregue para ver a versão atual.')

    await button(feeForm(wrapper), 'Recarregar').trigger('click')
    await flushPromises()

    expect(reads).toBe(1)
    expect((field(feeForm(wrapper), 'Porcentagem sobre o frete').element as HTMLInputElement).value).toBe('3')
  })

  it('says when the fee cannot be read, and "Tentar de novo" reads it again', async () => {
    const { wrapper } = await openAsAdmin(problem(503, 'unavailable', 'Indisponível'))
    const envio = section(wrapper)
    expect(envio.get('[role=alert]').text()).not.toBe('')

    server.use(http.get('*/api/v1/admin/shipping/posting-fee', () => HttpResponse.json(fee(0, 0, 1))))
    await button(envio, 'Tentar de novo').trigger('click')
    await flushPromises()

    expect((field(feeForm(wrapper), 'Porcentagem sobre o frete').element as HTMLInputElement).value).toBe('')
  })
})
