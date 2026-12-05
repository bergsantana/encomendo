import type { PaymentAccount, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../../pageLoad'
import { button, closeApps, field, link, openApp } from '../../../testing/app'
import { authSession, gate, problem } from '../../../testing/fixtures'
import { encomendaMontagem, settingsUsing, workflows } from '../../../testing/orders'
import { accountIn, noAccount } from '../../../testing/payments'
import { todayHandler } from '../../../testing/today'
import { waitFor } from '../../../testing/waits'
import { shippingHandler } from '../shipping/testkit'
import { openItemLines } from './unlinkRefusal'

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

const ownerPermissions: Permission[] = ['order:read', 'settings:read', 'settings:write', 'payment:account']
const orderId = '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d01'

const signedInAs = (role: 'owner' | 'admin' | 'staff' | 'viewer', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

/** serve answers what Configurações reads; the account is read from `current`, which a test may swap (an unlink changes what is read next). */
function serve(current: { account: PaymentAccount }) {
  server.use(
    todayHandler(),
    shippingHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/payments/account', () => HttpResponse.json(current.account)),
    http.get('*/api/v1/admin/payments/fees', () => HttpResponse.json({ items: [] })),
  )
}

async function openPayment(account: PaymentAccount, permissions: Permission[] = ownerPermissions) {
  const current = { account }
  signedInAs('owner', permissions)
  serve(current)
  const app = await openApp('/configuracoes')
  await waitFor(() => expect(app.wrapper.text()).toContain('Lista de status'))
  await flushPromises()
  return { ...app, current }
}

const section = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Pagamento"]')
const plain = (text: string) => text.replace(/\u00a0/g, ' ')

function inUse(openItems: { kind: string; count: number }[], references: { id: string; name: string }[] = []) {
  return HttpResponse.json(
    { type: 'about:blank', status: 409, code: 'account_in_use', title: 'Não dá para desvincular agora. Resolva antes as cobranças e os pagamentos em aberto.', openItems, references },
    { status: 409, headers: { 'Content-Type': 'application/problem+json' } },
  )
}

describe('"Desvincular conta do Asaas"', () => {
  it.each(['awaiting_documents', 'under_review', 'approved', 'rejected'] as const)('is a quiet button at the end of the section when the account is %s', async (state) => {
    const { wrapper } = await openPayment(accountIn(state))

    const unlink = button(section(wrapper), 'Desvincular conta do Asaas')
    expect(unlink.classes()).toContain('enc-button--quiet')
    expect(unlink.element.querySelector('svg')).not.toBeNull()
    // Last thing in the section, under every state's own content.
    const buttons = section(wrapper).findAll('button')
    expect(buttons[buttons.length - 1]?.text()).toBe('Desvincular conta do Asaas')
  })

  it('is not offered without an account', async () => {
    const { wrapper } = await openPayment(noAccount)

    expect(section(wrapper).text()).not.toContain('Desvincular conta do Asaas')
    expect(button(section(wrapper), 'Receber pelo Asaas').exists()).toBe(true)
  })

  it('is offered only to who holds `payment:account`', async () => {
    const { wrapper } = await openPayment(accountIn('approved'), ['order:read', 'settings:read', 'settings:write'])

    expect(section(wrapper).text()).toContain('Conta no Asaas')
    expect(section(wrapper).text()).not.toContain('Desvincular conta do Asaas')
  })

  it('asks first, in the design document\'s words, and "Voltar" leaves nothing done', async () => {
    let called = false
    server.use(
      http.delete('*/api/v1/admin/payments/account', () => {
        called = true
        return new HttpResponse(null, { status: 204 })
      }),
    )
    const { wrapper } = await openPayment(accountIn('approved'))

    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Desvincular a conta do Asaas?')
    const text = plain(dialog.text())
    expect(text).toContain('O Encomendo deixa de usar a conta do Asaas desta loja. A conta continua existindo no Asaas, com o saldo da loja: os saques e extratos seguem pelo app ou site do Asaas.')
    expect(text).toContain('A partir de agora:')
    expect(dialog.findAll('li').map((li) => li.text())).toEqual([
      'A página da loja continua no ar, mas deixa de receber pedidos.',
      'Não é possível criar cobranças nem devolver pagamentos pelo Encomendo. Devoluções e contestações feitas no Asaas depois disso não aparecem no Encomendo.',
      'As cobranças e os pagamentos já feitos continuam nos pedidos.',
      'O Asaas pode avisar por e-mail que deixou de enviar avisos ao Encomendo.',
    ])
    expect(text).toContain('Para voltar a receber pelo Encomendo, é preciso criar uma conta nova no Asaas.')
    expect(button(dialog, 'Desvincular').classes()).toContain('enc-button--primary')

    await button(dialog, 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(called).toBe(false)
    expect(section(wrapper).text()).toContain('Conta no Asaas')
  })

  it('says "Desvinculando…" while it sends, then "Conta do Asaas desvinculada." and the section offers "Receber pelo Asaas"', async () => {
    const release = gate()
    const { wrapper, current } = await openPayment(accountIn('approved'))
    server.use(
      http.delete('*/api/v1/admin/payments/account', async () => {
        await release.opened
        current.account = noAccount
        return new HttpResponse(null, { status: 204 })
      }),
    )
    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')

    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await flushPromises()

    const sending = button(wrapper.get('[role=dialog]'), 'Desvinculando…')
    expect(sending.attributes('disabled')).toBeDefined()
    release.open()
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    const payment = section(wrapper)
    expect(payment.get('[role=status]').text()).toBe('Conta do Asaas desvinculada.')
    expect(button(payment, 'Receber pelo Asaas').exists()).toBe(true)
    expect(payment.text()).not.toContain('Conta no Asaas')
    expect(payment.text()).not.toContain('Desvincular conta do Asaas')
  })

  it('treats a 404 as done: another session unlinked first, so the account is read again', async () => {
    const { wrapper, current } = await openPayment(accountIn('under_review'))
    server.use(
      http.delete('*/api/v1/admin/payments/account', () => {
        current.account = noAccount
        return problem(404, 'payment_account_not_found', 'A loja não tem conta no Asaas.')
      }),
    )
    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')

    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await waitFor(() => expect(section(wrapper).find('[role=status]').exists()).toBe(true))

    expect(section(wrapper).get('[role=status]').text()).toBe('Conta do Asaas desvinculada.')
    expect(button(section(wrapper), 'Receber pelo Asaas').exists()).toBe(true)
  })

  it('lets the owner open a new account afterwards: the form is the usual one, terms included', async () => {
    const { wrapper, current } = await openPayment(accountIn('approved'))
    server.use(
      http.delete('*/api/v1/admin/payments/account', () => {
        current.account = noAccount
        return new HttpResponse(null, { status: 204 })
      }),
    )
    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await waitFor(() => expect(section(wrapper).text()).toContain('Conta do Asaas desvinculada.'))

    await button(section(wrapper), 'Receber pelo Asaas').trigger('click')

    expect(field(section(wrapper), 'Li e aceito os termos').attributes('type')).toBe('checkbox')
    expect(button(section(wrapper), 'Criar conta no Asaas').exists()).toBe(true)
  })

  it('says so when Asaas-side trouble or the server fails, and keeps the account', async () => {
    server.use(http.delete('*/api/v1/admin/payments/account', () => problem(500, 'internal', 'Erro')))
    const { wrapper } = await openPayment(accountIn('approved'))
    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')

    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await waitFor(() => expect(section(wrapper).find('[role=alert]').exists()).toBe(true))

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(section(wrapper).get('[role=alert]').text()).toBe('O servidor não respondeu. Tente de novo em instantes.')
    expect(section(wrapper).text()).toContain('Conta no Asaas')
  })
})

describe('the refusal of "Desvincular conta do Asaas"', () => {
  it('lists every kind with its count, singular and plural, and the orders as links', async () => {
    server.use(
      http.delete('*/api/v1/admin/payments/account', () =>
        inUse(
          [
            { kind: 'open_charges', count: 1 },
            { kind: 'pending_payments', count: 2 },
            { kind: 'to_refund', count: 1 },
            { kind: 'contested', count: 3 },
            { kind: 'refunds_in_progress', count: 1 },
            { kind: 'awaiting_checkout', count: 4 },
            { kind: 'webhook_events', count: 2 },
          ],
          [
            { id: orderId, name: 'P-0231' },
            { id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d09', name: 'P-0230' },
          ],
        ),
      ),
    )
    const { wrapper, router } = await openPayment(accountIn('approved'))
    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')

    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Resolva antes:'))

    const dialog = wrapper.get('[role=dialog]')
    expect(plain(dialog.text())).toContain('Não dá para desvincular agora. Resolva antes:')
    expect(dialog.findAll('li').map((li) => li.text())).toEqual([
      '1 cobrança aberta',
      '2 pagamentos em andamento (Pix gerado ou cartão em análise)',
      '1 pagamento a devolver',
      '3 pagamentos contestados no cartão',
      '1 devolução em andamento no Asaas',
      '4 pedidos aguardando pagamento',
      'Avisos do Asaas ainda em processamento. Tente de novo em alguns minutos.',
      'P-0231',
      'P-0230',
    ])
    expect(plain(dialog.text())).toContain('Pedidos:')
    expect(dialog.text()).toContain('Cancele as cobranças abertas no pedido, ou espere o cliente pagar. Pedidos aguardando pagamento são cancelados sozinhos em até 24 horas. Pedidos da loja com saldo a receber: cobre o saldo pelo Asaas ou cancele o pedido.')
    expect(link(dialog, 'P-0231').attributes('href')).toBe(`/pedidos/${orderId}`)
    expect(router.currentRoute.value.name).toBe('settings')
    // The account stays, and nothing says it was unlinked.
    expect(section(wrapper).get('h3').text()).toBe('Conta no Asaas')
    expect(section(wrapper).find('[role=status]').exists()).toBe(false)
  })

  it('opens the order from its link', async () => {
    server.use(http.delete('*/api/v1/admin/payments/account', () => inUse([{ kind: 'open_charges', count: 1 }], [{ id: orderId, name: 'P-0231' }])))
    const { wrapper, router } = await openPayment(accountIn('approved'))
    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Resolva antes:'))

    await link(wrapper.get('[role=dialog]'), 'P-0231').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('order'))

    expect(router.currentRoute.value.params.orderId).toBe(orderId)
  })

  it('does not come back when the owner returns to Configurações from the order', async () => {
    server.use(
      http.delete('*/api/v1/admin/payments/account', () => inUse([{ kind: 'open_charges', count: 1 }], [{ id: orderId, name: 'P-0231' }])),
      http.get('*/api/v1/admin/orders/:id', () => problem(404, 'not_found', 'Não encontrado')),
    )
    const { wrapper, router } = await openPayment(accountIn('approved'))
    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Resolva antes:'))
    await link(wrapper.get('[role=dialog]'), 'P-0231').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('order'))

    await router.push('/configuracoes')
    await waitFor(() => expect(wrapper.find('section[aria-label="Pagamento"]').exists()).toBe(true))
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('leaves out "Pedidos:" and the advice about orders when none is named, and "Entendi" closes it', async () => {
    server.use(http.delete('*/api/v1/admin/payments/account', () => inUse([{ kind: 'webhook_events', count: 1 }])))
    const { wrapper } = await openPayment(accountIn('approved'))
    await button(section(wrapper), 'Desvincular conta do Asaas').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Resolva antes:'))

    const dialog = wrapper.get('[role=dialog]')
    expect(plain(dialog.text())).not.toContain('Pedidos:')
    expect(dialog.text()).not.toContain('Cancele as cobranças abertas')
    expect(dialog.findAll('li').map((li) => li.text())).toEqual(['Avisos do Asaas ainda em processamento. Tente de novo em alguns minutos.'])

    await button(dialog, 'Entendi').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(button(section(wrapper), 'Desvincular conta do Asaas').exists()).toBe(true)
  })
})

describe('openItemLines', () => {
  it('keeps the document\'s order whatever the server sent, and drops zero and unknown kinds', () => {
    const lines = openItemLines([
      { kind: 'awaiting_checkout', count: 1 },
      { kind: 'open_charges', count: 2 },
      { kind: 'to_refund', count: 0 },
      { kind: 'something_new' as 'open_charges', count: 9 },
    ])

    expect(lines.map((line) => line.text)).toEqual(['2 cobranças abertas', '1 pedido aguardando pagamento'])
  })

  it('words the store page orders with a saldo, singular and plural (ADR 0048)', () => {
    expect(openItemLines([{ kind: 'store_balances', count: 1 }]).map((line) => line.text)).toEqual(['1 pedido da loja com saldo a receber'])
    expect(openItemLines([{ kind: 'store_balances', count: 3 }]).map((line) => line.text)).toEqual(['3 pedidos da loja com saldo a receber'])
  })

  it('words every kind the contract names, once each', () => {
    const kinds = ['open_charges', 'pending_payments', 'to_refund', 'contested', 'refunds_in_progress', 'awaiting_checkout', 'store_balances', 'webhook_events'] as const

    const lines = openItemLines(kinds.map((kind) => ({ kind, count: 2 })))

    expect(lines.map((line) => line.kind)).toEqual([...kinds])
  })
})

describe('"Receber pelo Asaas" when the CPF or CNPJ already has an account', () => {
  it('explains it above the form, in the design document\'s words', async () => {
    server.use(http.post('*/api/v1/admin/payments/account', () => problem(422, 'document_has_account', 'O Asaas recusou estes dados: CPF já cadastrado.')))
    const { wrapper } = await openPayment(noAccount)
    const payment = section(wrapper)
    await button(payment, 'Receber pelo Asaas').trigger('click')
    await field(payment, 'Li e aceito os termos').setValue(true)
    await field(payment, 'Nome ou razão social').setValue('Ana Souza')
    await field(payment, 'E-mail').setValue('ana@loja.com.br')
    await field(payment, 'CPF').setValue('529.982.247-25')
    await field(payment, 'Data de nascimento').setValue('1985-03-04')
    await field(payment, 'Celular').setValue('(92) 99123-4567')
    await field(payment, 'CEP').setValue('69010-000')
    await field(payment, 'Rua').setValue('Rua das Flores')
    await field(payment, 'Número').setValue('12')
    await field(payment, 'Bairro').setValue('Centro')
    await field(payment, 'Renda ou faturamento mensal').setValue('5.000,00')

    await button(section(wrapper), 'Criar conta no Asaas').trigger('submit')
    await waitFor(() => expect(section(wrapper).find('[role=alert]').exists()).toBe(true))

    expect(section(wrapper).get('[role=alert]').text()).toBe('Este CPF ou CNPJ já tem uma conta no Asaas. O Asaas não abre outra conta para o mesmo documento. Fale com o suporte do Encomendo para receber por ela de novo.')
    expect(section(wrapper).find('form').exists()).toBe(true)
  })
})
