import type { Permission, TenantSettings } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession, problem } from '../../testing/fixtures'
import { encomendaMontagem, settingsUsing, workflows } from '../../testing/orders'
import { accountIn } from '../../testing/payments'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'
import { shippingHandler } from './shipping/testkit'

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const ownerPermissions: Permission[] = ['order:read', 'settings:read', 'settings:write', 'payment:account']

/** serve answers Configurações with the given settings, and the Asaas account as given (null: Asaas off on the server). */
function serve(settings: TenantSettings, account: ReturnType<typeof accountIn> | null = null) {
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: ownerPermissions }))),
    todayHandler(),
    shippingHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings)),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/payments/fees', () => HttpResponse.json({ items: [] })),
    ...(account === null ? [] : [http.get('*/api/v1/admin/payments/account', () => HttpResponse.json(account))]),
  )
}

async function openSettings() {
  const app = await openApp('/configuracoes')
  await waitFor(() => expect(app.wrapper.text()).toContain('Lista de status'))
  await flushPromises()
  return app
}

const switchOf = (wrapper: VueWrapper) => field(wrapper, 'Pagar ao fazer o pedido').element as HTMLInputElement
const plain = (text: string) => text.replace(/\u00a0/g, ' ')

/** suggestion is the n-th copy of the suggestion on the screen: 0 in Prazos e sinal, 1 in Pagamento. */
function suggestion(wrapper: VueWrapper, index: number) {
  const found = wrapper.findAll('[role=group]')[index]
  if (found === undefined) throw new Error(`no suggestion ${index}`)
  return found
}

/** captureSave answers the save with the settings it was sent, and keeps the body. */
function captureSave(answer: (body: Record<string, unknown>) => TenantSettings) {
  const bodies: Record<string, unknown>[] = []
  server.use(
    http.put('*/api/v1/admin/settings', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      bodies.push(body)
      return HttpResponse.json(answer(body))
    }),
  )
  return bodies
}

describe('"Pagar ao fazer o pedido" in Prazos e sinal', () => {
  it('is not drawn while the server answers nothing about it (Asaas off), and never sent', async () => {
    serve(settingsUsing(encomendaMontagem))
    const bodies = captureSave(() => settingsUsing(encomendaMontagem, { version: 8 }))
    const { wrapper } = await openSettings()

    expect(wrapper.findAll('label').map((label) => label.text())).not.toContain('Pagar ao fazer o pedido')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(bodies[0]).not.toHaveProperty('paysAtCheckout')
  })

  it('sits under "Sinal (%)", with the hint of a sinal and the note that it is for the store page', async () => {
    serve(settingsUsing(encomendaMontagem, { paysAtCheckoutAvailable: true, paysAtCheckout: false }), accountIn('approved'))
    const { wrapper } = await openSettings()

    const labels = wrapper.findAll('fieldset')[0]?.findAll('label').map((label) => label.text()) ?? []
    expect(labels.slice(0, 3)).toEqual(['Pedir sinal', 'Sinal (%)', 'Pagar ao fazer o pedido'])
    expect(switchOf(wrapper).checked).toBe(false)
    expect(switchOf(wrapper).disabled).toBe(false)
    expect(plain(wrapper.text())).toContain('O cliente paga o sinal pelo Asaas ao fazer o pedido na página da loja. Sem o pagamento em 24 horas, o pedido é cancelado sozinho.')
    expect(plain(wrapper.text())).toContain('Vale para pedidos da página da loja. Até ser pago, o pedido não aparece em Hoje, Compras nem Produção.')
  })

  it('says the whole order is paid when the store asks no sinal', async () => {
    serve(settingsUsing(encomendaMontagem, { asksDeposit: false, paysAtCheckoutAvailable: true, paysAtCheckout: true }), accountIn('approved'))
    const { wrapper } = await openSettings()

    expect(switchOf(wrapper).checked).toBe(true)
    expect(plain(wrapper.text())).toContain('O cliente paga o pedido todo pelo Asaas, com o frete, ao fazer o pedido na página da loja. Sem o pagamento em 24 horas, o pedido é cancelado sozinho.')
  })

  it('sends the switch as it stands when it is available', async () => {
    serve(settingsUsing(encomendaMontagem, { paysAtCheckoutAvailable: true, paysAtCheckout: false }), accountIn('approved'))
    const bodies = captureSave(() => settingsUsing(encomendaMontagem, { version: 8, paysAtCheckoutAvailable: true, paysAtCheckout: true }))
    const { wrapper } = await openSettings()

    await field(wrapper, 'Pagar ao fazer o pedido').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(bodies[0]).toMatchObject({ paysAtCheckout: true, asksDeposit: true, version: 7 })
    expect(wrapper.get('[role=status]').text()).toBe('Configurações salvas.')
  })

  describe('without an approved account', () => {
    const unavailable = (overrides: Partial<TenantSettings> = {}) => settingsUsing(encomendaMontagem, { paysAtCheckoutAvailable: false, paysAtCheckout: false, ...overrides })

    it('is off and disabled, says why and points to Pagamento', async () => {
      serve(unavailable(), accountIn('under_review'))
      const { wrapper } = await openSettings()

      expect(switchOf(wrapper).checked).toBe(false)
      expect(switchOf(wrapper).disabled).toBe(true)
      expect(wrapper.text()).toContain('Disponível com a conta do Asaas aprovada.')
      expect(wrapper.findAll('a').map((link) => link.text())).toContain('Ir para Pagamento')
    })

    it('leaves it out of the save, so the server never refuses the other settings', async () => {
      serve(unavailable(), accountIn('under_review'))
      const bodies = captureSave(() => unavailable({ version: 8 }))
      const { wrapper } = await openSettings()

      await wrapper.get('form').trigger('submit')
      await flushPromises()

      expect(bodies[0]).not.toHaveProperty('paysAtCheckout')
    })

    it('says it is paused when it is stored on, keeps it out of the save, and still lets the owner turn it off', async () => {
      serve(unavailable({ paysAtCheckout: true }), accountIn('rejected'))
      const bodies = captureSave((body) => unavailable({ version: 8, paysAtCheckout: body.paysAtCheckout !== false }))
      const { wrapper } = await openSettings()

      expect(switchOf(wrapper).checked).toBe(true)
      expect(switchOf(wrapper).disabled).toBe(false)
      expect(plain(wrapper.text())).toContain('Pagar ao fazer o pedido está pausado: a conta do Asaas não está aprovada. Pedidos novos seguem sem o pagamento antecipado.')

      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(bodies[0]).not.toHaveProperty('paysAtCheckout')

      await field(wrapper, 'Pagar ao fazer o pedido').setValue(false)
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(bodies[1]).toMatchObject({ paysAtCheckout: false })
      expect(switchOf(wrapper).disabled).toBe(true)
    })

    it('keeps the old question when "Pedir sinal" goes off, and leaves the option alone', async () => {
      serve(unavailable(), accountIn('under_review'))
      const bodies = captureSave(() => unavailable({ version: 8, asksDeposit: false }))
      const { wrapper } = await openSettings()

      await field(wrapper, 'Pedir sinal').setValue(false)
      const dialog = wrapper.get('[role=dialog]')
      expect(dialog.text()).toContain('Pedidos novos são confirmados ao serem feitos, e as compras e a produção começam na hora. Pedidos já feitos continuam pedindo o sinal.')
      await button(dialog, 'Desligar').trigger('click')

      expect(switchOf(wrapper).checked).toBe(false)
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(bodies[0]).not.toHaveProperty('paysAtCheckout')
    })
  })

  describe('turning "Pedir sinal" off', () => {
    const available = (overrides: Partial<TenantSettings> = {}) => settingsUsing(encomendaMontagem, { paysAtCheckoutAvailable: true, paysAtCheckout: false, ...overrides })

    it('turns the option on in the form, with the question that says the store waits for the whole payment', async () => {
      serve(available(), accountIn('approved'))
      const { wrapper } = await openSettings()

      await field(wrapper, 'Pedir sinal').setValue(false)

      const dialog = wrapper.get('[role=dialog]')
      expect(dialog.get('h2').text()).toBe('Desligar o sinal?')
      expect(dialog.text()).toContain('Pedidos novos da página da loja só entram na fila depois que o cliente paga o pedido todo. Pedidos já feitos continuam pedindo o sinal.')
      expect(switchOf(wrapper).checked).toBe(false)

      await button(dialog, 'Desligar').trigger('click')

      expect(switchOf(wrapper).checked).toBe(true)
    })

    it('does not touch the option on "Voltar"', async () => {
      serve(available(), accountIn('approved'))
      const { wrapper } = await openSettings()

      await field(wrapper, 'Pedir sinal').setValue(false)
      await button(wrapper.get('[role=dialog]'), 'Voltar').trigger('click')

      expect(switchOf(wrapper).checked).toBe(false)
      expect((field(wrapper, 'Pedir sinal').element as HTMLInputElement).checked).toBe(true)
    })

    it('saves both, and the owner may turn the option off before saving', async () => {
      serve(available(), accountIn('approved'))
      const bodies = captureSave((body) => available({ version: 8, asksDeposit: false, paysAtCheckout: body.paysAtCheckout === true }))
      const { wrapper } = await openSettings()

      await field(wrapper, 'Pedir sinal').setValue(false)
      await button(wrapper.get('[role=dialog]'), 'Desligar').trigger('click')
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(bodies[0]).toMatchObject({ asksDeposit: false, paysAtCheckout: true })

      await field(wrapper, 'Pagar ao fazer o pedido').setValue(false)
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(bodies[1]).toMatchObject({ asksDeposit: false, paysAtCheckout: false })
    })
  })

  it('says the account is not approved when the server refuses', async () => {
    serve(settingsUsing(encomendaMontagem, { paysAtCheckoutAvailable: true, paysAtCheckout: false }), accountIn('approved'))
    server.use(http.put('*/api/v1/admin/settings', () => problem(409, 'account_not_approved', 'A conta no Asaas ainda não foi aprovada.')))
    const { wrapper } = await openSettings()

    await field(wrapper, 'Pagar ao fazer o pedido').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[role=alert]').text()).toContain('A conta no Asaas ainda não foi aprovada.')
  })
})

describe('a save that does not touch "Pagar ao fazer o pedido"', () => {
  it('leaves it out, so a store that never chose keeps its suggestion', async () => {
    const never = settingsUsing(encomendaMontagem, { asksDeposit: false, paysAtCheckoutAvailable: true, paysAtCheckout: false, paysAtCheckoutSuggested: true })
    serve(never, accountIn('approved'))
    const bodies = captureSave(() => ({ ...never, version: 8 }))
    const { wrapper } = await openSettings()

    await field(wrapper, 'Dias de Montagem').setValue('4')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(bodies[0]).toMatchObject({ assemblyDays: 4 })
    expect(bodies[0]).not.toHaveProperty('paysAtCheckout')
    expect(wrapper.text()).toContain('Sua loja não pede sinal.')
  })

  it('says it explicitly when "Pedir sinal" goes off, even if the owner turned the option off again', async () => {
    const current = settingsUsing(encomendaMontagem, { paysAtCheckoutAvailable: true, paysAtCheckout: false })
    serve(current, accountIn('approved'))
    const bodies = captureSave(() => ({ ...current, version: 8, asksDeposit: false }))
    const { wrapper } = await openSettings()

    await field(wrapper, 'Pedir sinal').setValue(false)
    await button(wrapper.get('[role=dialog]'), 'Desligar').trigger('click')
    await field(wrapper, 'Pagar ao fazer o pedido').setValue(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(bodies[0]).toMatchObject({ asksDeposit: false, paysAtCheckout: false })
  })
})

describe('the suggestion to pay at checkout', () => {
  const suggested = (overrides: Partial<TenantSettings> = {}) =>
    settingsUsing(encomendaMontagem, { asksDeposit: false, paysAtCheckoutAvailable: true, paysAtCheckout: false, paysAtCheckoutSuggested: true, ...overrides })
  const words = 'Sua loja não pede sinal. Quer que o cliente pague ao fazer o pedido? Assim o pedido só entra na fila depois de pago.'

  it('shows in Prazos e sinal and in Pagamento (under "Aprovada"), with "Ligar" and "Agora não"', async () => {
    serve(suggested(), accountIn('approved'))
    const { wrapper } = await openSettings()

    const groups = wrapper.findAll('[role=group][aria-label="Sugestão: pagar ao fazer o pedido"]')
    expect(groups).toHaveLength(2)
    for (const group of groups) {
      expect(group.text()).toContain(words)
      expect(button(group, 'Ligar').exists()).toBe(true)
      expect(button(group, 'Agora não').exists()).toBe(true)
    }
  })

  it('is not shown when the server does not suggest it', async () => {
    serve(suggested({ paysAtCheckoutSuggested: undefined }), accountIn('approved'))
    const { wrapper } = await openSettings()

    expect(wrapper.text()).not.toContain('Sua loja não pede sinal.')
  })

  it('"Agora não" saves the option off at once and the suggestion goes away for good', async () => {
    serve(suggested(), accountIn('approved'))
    const bodies = captureSave(() => suggested({ version: 8, paysAtCheckoutSuggested: undefined }))
    const { wrapper } = await openSettings()

    await button(suggestion(wrapper, 0), 'Agora não').trigger('click')
    await flushPromises()

    expect(bodies).toHaveLength(1)
    expect(bodies[0]).toMatchObject({ paysAtCheckout: false, asksDeposit: false, version: 7 })
    expect(wrapper.text()).not.toContain('Sua loja não pede sinal.')
    expect(switchOf(wrapper).checked).toBe(false)
  })

  it('"Ligar" saves the option on from Pagamento, and the switch follows', async () => {
    serve(suggested(), accountIn('approved'))
    const bodies = captureSave(() => suggested({ version: 8, paysAtCheckout: true, paysAtCheckoutSuggested: undefined }))
    const { wrapper } = await openSettings()

    await button(suggestion(wrapper, 1), 'Ligar').trigger('click')
    await flushPromises()

    expect(bodies[0]).toMatchObject({ paysAtCheckout: true })
    expect(wrapper.text()).not.toContain('Sua loja não pede sinal.')
    expect(switchOf(wrapper).checked).toBe(true)
  })

  it('says why when the server refuses', async () => {
    serve(suggested(), accountIn('approved'))
    server.use(http.put('*/api/v1/admin/settings', () => problem(409, 'account_not_approved', 'A conta no Asaas ainda não foi aprovada.')))
    const { wrapper } = await openSettings()

    await button(suggestion(wrapper, 0), 'Ligar').trigger('click')
    await flushPromises()

    expect(suggestion(wrapper, 0).text()).toContain('A conta no Asaas ainda não foi aprovada.')
  })
})
