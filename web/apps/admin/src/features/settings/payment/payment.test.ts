import type { PaymentAccount, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../../pageLoad'
import { button, closeApps, field, link, openApp } from '../../../testing/app'
import { authSession, problem } from '../../../testing/fixtures'
import { encomendaMontagem, settingsUsing, workflows } from '../../../testing/orders'
import { accountIn, asaasEstimate, noAccount, tableEstimate } from '../../../testing/payments'
import { todayHandler } from '../../../testing/today'
import { waitFor } from '../../../testing/waits'
import { shippingHandler } from '../shipping/testkit'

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

const signedInAs = (role: 'owner' | 'admin' | 'staff' | 'viewer', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

/** serve answers what Configurações reads, and the payment account as given (null leaves the switch off: 404). */
function serve(account: PaymentAccount | null) {
  server.use(
    todayHandler(),
    shippingHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    ...(account === null ? [] : [http.get('*/api/v1/admin/payments/account', () => HttpResponse.json(account))]),
  )
}

async function openPayment(account: PaymentAccount | null) {
  signedInAs('owner', ownerPermissions)
  serve(account)
  const app = await openApp('/configuracoes')
  await waitFor(() => expect(app.wrapper.text()).toContain('Lista de status'))
  await flushPromises()
  return app
}

const plain = (text: string) => text.replace(/\u00a0/g, ' ')
const section = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Pagamento"]')

beforeEach(() => {
  serve(null)
  server.use(http.get('*/api/v1/admin/payments/fees', () => HttpResponse.json({ items: [] })))
})

describe('Pagamento when the server has Asaas off', () => {
  it('is not drawn at all, and the rest of Configurações works', async () => {
    const { wrapper } = await openPayment(null)

    expect(wrapper.find('section[aria-label="Pagamento"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Receber pelo Asaas')
    expect(wrapper.text()).toContain('Prazos e sinal')
  })

  it('is not asked for by a role that cannot open Configurações', async () => {
    signedInAs('admin', ['order:read', 'settings:read'])
    let asked = false
    server.use(
      http.get('*/api/v1/admin/payments/account', () => {
        asked = true
        return HttpResponse.json(noAccount)
      }),
    )

    const { router } = await openApp('/configuracoes')

    expect(router.currentRoute.value.name).toBe('hoje')
    expect(asked).toBe(false)
  })
})

describe('Pagamento without an account', () => {
  it('says what it is for and offers "Receber pelo Asaas" as the one way in', async () => {
    const { wrapper } = await openPayment(noAccount)

    const payment = section(wrapper)
    expect(payment.get('h2').text()).toBe('Pagamento')
    expect(payment.text()).toContain('Receba Pix e cartão pela página da loja e por link de pagamento. O dinheiro cai na conta da loja no Asaas.')
    expect(button(payment, 'Receber pelo Asaas').exists()).toBe(true)
    expect(payment.find('form').exists()).toBe(false)
  })

  it('shows the two steps: Termos with the fee and the box, then Dados da conta', async () => {
    const { wrapper } = await openPayment(noAccount)

    await button(section(wrapper), 'Receber pelo Asaas').trigger('click')

    const payment = section(wrapper)
    expect(payment.text()).toContain('O Encomendo cria uma conta no Asaas em nome da loja. Em cada pagamento online, 1% fica com o Encomendo (Taxa do Encomendo); o restante, menos as tarifas do Asaas, é da loja.')
    expect(field(payment, 'Li e aceito os termos').attributes('type')).toBe('checkbox')
    const legends = payment.findAll('legend').map((legend) => legend.text())
    expect(legends).toEqual(expect.arrayContaining(['Termos', 'Dados da conta']))
    for (const label of ['Nome ou razão social', 'E-mail', 'CPF', 'Data de nascimento', 'Celular', 'CEP', 'Rua', 'Número', 'Complemento', 'Bairro', 'Renda ou faturamento mensal']) {
      expect(field(payment, label).element).toBeInstanceOf(HTMLInputElement)
    }
    expect(payment.text()).toContain('O Asaas envia o acesso da conta para este e-mail.')
    // One primary button on the screen: Salvar of the defaults is the other form's, this one is "Criar conta no Asaas".
    expect(button(payment, 'Criar conta no Asaas').attributes('type')).toBe('submit')
  })

  it('writes the store\'s own Taxa do Encomendo in the terms step, and says what the page does until the account is approved', async () => {
    const { wrapper } = await openPayment({ ...noAccount, feeBasisPoints: 150 })
    expect(section(wrapper).text()).toContain('Sem a conta aprovada, a página da loja fica no ar, mas não recebe pedidos.')

    await button(section(wrapper), 'Receber pelo Asaas').trigger('click')

    expect(section(wrapper).text()).toContain('Em cada pagamento online, 1,5% fica com o Encomendo (Taxa do Encomendo)')
  })

  it('opens the terms text with its version label, and closes it with "Fechar"', async () => {
    const { wrapper } = await openPayment(noAccount)
    await button(section(wrapper), 'Receber pelo Asaas').trigger('click')

    await button(section(wrapper), 'Ler os termos').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Termos do pagamento online')
    expect(dialog.text()).toContain('Versão 2026-12-05')
    expect(dialog.text()).toContain('3.1. Em cada pagamento online, a taxa do plano da loja')
    expect(dialog.findAll('tbody tr').map((row) => row.findAll('td').map((cell) => cell.text()))).toEqual([
      ['Básico', '1%', '0,85%'],
      ['Profissional', '0,7%', '0,6%'],
      ['Avançado', '0,25%', '0,21%'],
    ])
    expect(dialog.text()).toContain('Desvincular conta do Asaas')
    expect(dialog.text()).not.toContain('Li e aceito os termos')
    await button(dialog, 'Fechar').trigger('click')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('swaps the birth date for the company type when the document is a CNPJ', async () => {
    const { wrapper } = await openPayment(noAccount)
    await button(section(wrapper), 'Receber pelo Asaas').trigger('click')
    const payment = section(wrapper)

    await field(payment, 'Empresa (CNPJ)').setValue(true)

    expect(field(payment, 'Tipo de empresa').element).toBeInstanceOf(HTMLSelectElement)
    expect(payment.findAll('option').map((option) => option.text())).toEqual(['Escolha', 'MEI', 'Limitada', 'Individual', 'Associação'])
    expect(payment.findAll('label').map((label) => label.text())).not.toContain('Data de nascimento')
    expect(payment.findAll('label').map((label) => label.text())).toContain('CNPJ')
  })

  it('checks the form before sending: every field says what to fix, with the design document\'s words', async () => {
    let sent = false
    server.use(
      http.post('*/api/v1/admin/payments/account', () => {
        sent = true
        return HttpResponse.json(accountIn('awaiting_documents'), { status: 201 })
      }),
    )
    const { wrapper } = await openPayment(noAccount)
    await button(section(wrapper), 'Receber pelo Asaas').trigger('click')
    await field(section(wrapper), 'CPF').setValue('123.456.789-00')

    await button(section(wrapper), 'Criar conta no Asaas').trigger('submit')
    await flushPromises()

    const text = plain(section(wrapper).text())
    expect(text).toContain('Leia e aceite os termos para continuar.')
    expect(text).toContain('Informe o nome ou a razão social.')
    expect(text).toContain('Confira o CPF.')
    expect(text).toContain('Informe a data de nascimento.')
    expect(text).toContain('Informe o celular com DDD.')
    expect(text).toContain('Informe a renda ou o faturamento mensal.')
    expect(sent).toBe(false)
  })

  it('asks for the CNPJ and the company type of a company', async () => {
    const { wrapper } = await openPayment(noAccount)
    await button(section(wrapper), 'Receber pelo Asaas').trigger('click')
    await field(section(wrapper), 'Empresa (CNPJ)').setValue(true)
    await field(section(wrapper), 'CNPJ').setValue('11.222.333/0001-80')

    await button(section(wrapper), 'Criar conta no Asaas').trigger('submit')
    await flushPromises()

    const text = section(wrapper).text()
    expect(text).toContain('Confira o CNPJ.')
    expect(text).toContain('Escolha o tipo de empresa.')
  })

  async function fillPerson(wrapper: VueWrapper) {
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
  }

  it('creates the account with the terms version and digits only, then shows "Envie os documentos"', async () => {
    let body: unknown
    server.use(
      http.post('*/api/v1/admin/payments/account', async ({ request }) => {
        body = await request.json()
        return HttpResponse.json(accountIn('awaiting_documents'), { status: 201 })
      }),
    )
    const { wrapper } = await openPayment(noAccount)
    await fillPerson(wrapper)

    await button(section(wrapper), 'Criar conta no Asaas').trigger('submit')
    await flushPromises()

    expect(body).toEqual({
      terms: 2,
      name: 'Ana Souza',
      email: 'ana@loja.com.br',
      cpfCnpj: '52998224725',
      birthDate: '1985-03-04',
      companyType: null,
      mobilePhone: '92991234567',
      incomeCents: 500000,
      street: 'Rua das Flores',
      number: '12',
      complement: '',
      district: 'Centro',
      postalCode: '69010000',
    })
    const payment = section(wrapper)
    expect(payment.text()).toContain('Envie os documentos')
    expect(payment.text()).toContain('Conta criada.')
    expect(payment.find('form').exists()).toBe(false)
  })

  it('says "Criando a conta…" while it sends', async () => {
    let release: () => void = () => undefined
    const gate = new Promise<void>((resolve) => {
      release = resolve
    })
    server.use(
      http.post('*/api/v1/admin/payments/account', async () => {
        await gate
        return HttpResponse.json(accountIn('awaiting_documents'), { status: 201 })
      }),
    )
    const { wrapper } = await openPayment(noAccount)
    await fillPerson(wrapper)

    await button(section(wrapper), 'Criar conta no Asaas').trigger('submit')
    await flushPromises()

    const sending = button(section(wrapper), 'Criando a conta…')
    expect(sending.attributes('disabled')).toBeDefined()
    release()
    await flushPromises()
  })

  it.each([
    ['Asaas refusing the data', 422, 'provider_refused', 'O Asaas recusou estes dados: CPF já cadastrado.', 'O Asaas recusou estes dados: CPF já cadastrado.'],
    ['Asaas down', 503, 'provider_unavailable', 'Servidor indisponível', 'Não foi possível falar com o Asaas agora. Tente de novo em instantes.'],
    ['an account made meanwhile', 409, 'account_exists', 'Já existe', 'A loja já tem uma conta no Asaas. Recarregue para ver a situação.'],
  ])('shows the sentence for %s above the form', async (_name, status, code, title, shown) => {
    server.use(http.post('*/api/v1/admin/payments/account', () => problem(status, code, title)))
    const { wrapper } = await openPayment(noAccount)
    await fillPerson(wrapper)

    await button(section(wrapper), 'Criar conta no Asaas').trigger('submit')
    await flushPromises()

    expect(section(wrapper).get('[role=alert]').text()).toBe(shown)
    expect(section(wrapper).find('form').exists()).toBe(true)
  })

  it('shows the server\'s field messages next to their fields, the address one on the CEP', async () => {
    server.use(
      http.post('*/api/v1/admin/payments/account', () =>
        HttpResponse.json(
          {
            status: 400,
            code: 'invalid',
            title: 'Dados inválidos',
            errors: [
              { field: 'cpfCnpj', message: 'Confira o CPF.' },
              { field: 'address', message: 'Informe o endereço completo.' },
            ],
          },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )
    const { wrapper } = await openPayment(noAccount)
    await fillPerson(wrapper)

    await button(section(wrapper), 'Criar conta no Asaas').trigger('submit')
    await flushPromises()

    const text = section(wrapper).text()
    expect(text).toContain('Confira os campos destacados.')
    expect(text).toContain('Confira o CPF.')
    expect(text).toContain('Informe o endereço completo.')
  })
})

describe('Pagamento with an account', () => {
  it.each([
    ['awaiting_documents', 'Envie os documentos', 'O Asaas enviou um e-mail para o endereço informado, com o acesso à conta. Crie a senha e envie os documentos da loja pelo app ou site do Asaas.'],
    ['under_review', 'Em análise', 'O Asaas está analisando a conta. Avisamos aqui quando terminar.'],
    ['approved', 'Aprovada', 'A loja recebe pagamentos online.'],
  ] as const)('shows %s in words with an icon, and its sentence', async (state, word, sentence) => {
    const { wrapper } = await openPayment(accountIn(state))

    const payment = section(wrapper)
    expect(payment.get('h3').text()).toBe('Conta no Asaas')
    const tag = payment.get('.payment-tag')
    expect(tag.text()).toBe(word)
    expect(tag.find('svg').exists()).toBe(true)
    expect(payment.text()).toContain(sentence)
  })

  it('shows the reason Asaas gave for refusing the account', async () => {
    const { wrapper } = await openPayment(accountIn('rejected', { reason: 'Documento ilegível' }))

    expect(section(wrapper).get('.payment-tag').text()).toBe('Recusada')
    expect(section(wrapper).text()).toContain('O Asaas recusou a conta: Documento ilegível. Fale com o suporte do Encomendo.')
  })

  it('offers "Abrir o Asaas" in a new tab only while the documents are awaited', async () => {
    const waiting = await openPayment(accountIn('awaiting_documents'))
    const open = link(section(waiting.wrapper), 'Abrir o Asaas')
    expect(open.attributes('href')).toBe('https://www.asaas.com/login')
    expect(open.attributes('target')).toBe('_blank')
    expect(open.attributes('rel')).toContain('noopener')
    waiting.wrapper.unmount()

    const review = await openPayment(accountIn('under_review'))
    expect(review.wrapper.findAll('a').map((a) => a.text())).not.toContain('Abrir o Asaas')
  })

  it.each(['awaiting_documents', 'under_review', 'rejected'] as const)('says the page stays up but takes no orders while the account is %s', async (state) => {
    const { wrapper } = await openPayment(accountIn(state))

    const text = section(wrapper).text()
    expect(text).toContain('Até a conta ser aprovada, a página da loja fica no ar, mas não recebe pedidos.')
    expect(text).toContain('Pix e cartão aparecem na página da loja quando a conta for aprovada. Só então a página recebe pedidos.')
    expect(text).not.toContain('chave PIX')
  })

  it('says nothing of the sort once the account is approved', async () => {
    const { wrapper } = await openPayment(accountIn('approved'))

    expect(section(wrapper).text()).not.toContain('Até a conta ser aprovada')
    expect(section(wrapper).text()).not.toContain('Pix e cartão aparecem na página da loja')
  })

  it('reads the state again with "Atualizar situação" and shows the new one', async () => {
    server.use(http.post('*/api/v1/admin/payments/account/refresh', () => HttpResponse.json(accountIn('approved'))))
    const { wrapper } = await openPayment(accountIn('under_review'))

    await button(section(wrapper), 'Atualizar situação').trigger('click')
    await flushPromises()

    expect(section(wrapper).get('.payment-tag').text()).toBe('Aprovada')
    expect(section(wrapper).get('[role=status]').text()).toBe('Situação atualizada.')
  })

  it.each([
    ['Asaas down', 503, 'provider_unavailable', 'Não foi possível falar com o Asaas agora. Tente de novo em instantes.'],
    ['a key Asaas no longer accepts', 409, 'provider_key_rejected', 'O Asaas deixou de aceitar a chave de acesso da conta. Fale com o suporte do Encomendo.'],
  ])('says so when "Atualizar situação" meets %s', async (_name, status, code, shown) => {
    server.use(http.post('*/api/v1/admin/payments/account/refresh', () => problem(status, code, 'Erro do servidor')))
    const { wrapper } = await openPayment(accountIn('under_review'))

    await button(section(wrapper), 'Atualizar situação').trigger('click')
    await flushPromises()

    expect(section(wrapper).get('[role=alert]').text()).toBe(shown)
  })

  it('says the terms changed, and "Ler e aceitar" accepts the version the account names', async () => {
    let body: unknown
    server.use(
      http.post('*/api/v1/admin/payments/account/terms', async ({ request }) => {
        body = await request.json()
        return HttpResponse.json(accountIn('approved', { needsTerms: false, termsAccepted: 2 }))
      }),
    )
    const { wrapper } = await openPayment(accountIn('approved', { needsTerms: true }))
    expect(section(wrapper).text()).toContain('Os termos do pagamento online mudaram. Leia e aceite para continuar recebendo.')

    await button(section(wrapper), 'Ler e aceitar').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Versão 2026-12-05')
    await button(dialog, 'Li e aceito os termos').trigger('click')
    await flushPromises()

    expect(body).toEqual({ version: 2 })
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(section(wrapper).text()).not.toContain('Os termos do pagamento online mudaram')
  })

  it('does not offer to accept a text it does not have: the account names a newer version', async () => {
    const { wrapper } = await openPayment(accountIn('approved', { needsTerms: true, termsCurrent: 3, termsLabel: '2027-01-10' }))

    await button(section(wrapper), 'Ler e aceitar').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('[role=alert]').text()).toBe('Há uma versão mais nova destes termos. Recarregue a página para lê-la.')
    expect(dialog.findAll('button').map((b) => b.text())).toEqual(['Fechar'])
  })
})

describe('Pagamento of an approved account', () => {
  it('shows "Juros do parcelamento" with the store paying, and saves the other choice at once', async () => {
    let body: unknown
    server.use(
      http.put('*/api/v1/admin/payments/account/installment-cost', async ({ request }) => {
        body = await request.json()
        return HttpResponse.json(accountIn('approved', { installmentCost: 'client' }))
      }),
    )
    const { wrapper } = await openPayment(accountIn('approved'))
    const payment = section(wrapper)
    expect((field(payment, 'A loja paga (parcelado sem juros)').element as HTMLInputElement).checked).toBe(true)
    expect(payment.text()).toContain('Vale para o cartão em até 12x. Pix não tem acréscimo. O cartão à vista só tem acréscimo quando o cliente paga a antecipação.')

    await field(payment, 'O cliente paga (o valor da parcela aumenta)').setValue(true)
    await flushPromises()

    expect(body).toEqual({ installmentCost: 'client' })
    expect((field(section(wrapper), 'O cliente paga (o valor da parcela aumenta)').element as HTMLInputElement).checked).toBe(true)
  })

  it('warns that the installments use the standard rates when the store\'s own can\'t be read', async () => {
    const own = await openPayment(accountIn('approved', { ownRates: true }))
    expect(section(own.wrapper).text()).not.toContain('As parcelas usam as tarifas padrão do Asaas.')
    own.wrapper.unmount()

    const fallback = await openPayment(accountIn('approved', { ownRates: false }))
    expect(section(fallback.wrapper).text()).toContain('As parcelas usam as tarifas padrão do Asaas. Se a loja negociou outra tarifa, ela não aparece aqui.')
  })

  it('words the cost of the anticipation from the API\'s rates and examples, "(estimado)" when the table priced it', async () => {
    const { wrapper } = await openPayment(accountIn('approved'))

    const text = plain(section(wrapper).text())
    expect(text).toContain('Receber antes tem custo. O Asaas cobra por mês antecipado: 2,00% ao mês no cartão à vista e 2,49% ao mês no parcelado (estimado).')
    expect(text).toContain('Exemplo: R$ 1.000,00 à vista: cerca de R$ 20,00. R$ 1.000,00 em 3x: cerca de R$ 49,80.')
    expect(text).toContain('O Asaas conta os dias até cada parcela cair, então o valor real pode ser um pouco diferente.')
    expect(text).not.toContain('com o custo informado pelo Asaas')
    expect(section(wrapper).find('.suspect').exists()).toBe(false)
  })

  it('drops "(estimado)" when both rates are the account\'s own', async () => {
    const { wrapper } = await openPayment(accountIn('approved', { anticipationEstimate: asaasEstimate }))

    const text = plain(section(wrapper).text())
    expect(text).toContain('1,89% ao mês no cartão à vista e 1,99% ao mês no parcelado.')
    expect(text).toContain('R$ 1.000,00 à vista: cerca de R$ 18,90. R$ 1.000,00 em 3x: cerca de R$ 39,80.')
    expect(text).not.toContain('(estimado)')
  })

  it('shows the cost note while the switch is off too, and leaves it out when the API has no estimate', async () => {
    const off = await openPayment(accountIn('approved', { anticipation: false }))
    expect(section(off.wrapper).text()).toContain('Receber antes tem custo.')
    off.wrapper.unmount()

    const none = await openPayment(accountIn('approved', { anticipationEstimate: null }))
    expect(section(none.wrapper).text()).not.toContain('Receber antes tem custo.')
  })

  it('warns about a suspect rate with the rate Asaas reported', async () => {
    const { wrapper } = await openPayment(accountIn('approved', { anticipationEstimate: { ...tableEstimate, suspect: true, suspectBasisPoints: 650 } }))

    expect(section(wrapper).find('.suspect svg').exists()).toBe(true)
    expect(plain(section(wrapper).get('.suspect[role=status]').text())).toBe('O Asaas informou 6,50% ao mês para a antecipação, acima do esperado. Até conferirmos, o Encomendo usa a tabela padrão (estimado). Confira a taxa no app do Asaas ou fale com o suporte do Encomendo.')
  })

  it('chooses who pays the anticipation at once, with an Idempotency-Key, and says so', async () => {
    const seen: { key: string | null; body: unknown }[] = []
    server.use(
      http.put('*/api/v1/admin/payments/account/anticipation-payer', async ({ request }) => {
        const body = (await request.json()) as { payer: 'store' | 'client' }
        seen.push({ key: request.headers.get('Idempotency-Key'), body })
        return HttpResponse.json(accountIn('approved', { anticipation: true, anticipationPayer: body.payer }))
      }),
    )
    const { wrapper } = await openPayment(accountIn('approved', { anticipation: true }))
    const payment = section(wrapper)
    expect(payment.text()).toContain('Taxa de antecipação')
    expect((field(payment, 'A loja paga').element as HTMLInputElement).checked).toBe(true)
    expect(payment.text()).toContain('Vale só para o cartão. Quando o cliente paga, a antecipação entra no Acréscimo do cartão, numa linha só, também no cartão à vista. Diferenças de arredondamento ou de taxa ficam com a loja.')

    await field(payment, 'O cliente paga (entra no Acréscimo do cartão)').setValue(true)
    await flushPromises()

    expect(seen).toHaveLength(1)
    expect(seen[0]?.body).toEqual({ payer: 'client' })
    expect(seen[0]?.key).toMatch(/^[0-9a-f-]{36}$/)
    expect(section(wrapper).get('[role=status]').text()).toBe('Taxa de antecipação: o cliente paga.')
    expect((field(section(wrapper), 'O cliente paga (entra no Acréscimo do cartão)').element as HTMLInputElement).checked).toBe(true)

    await field(section(wrapper), 'A loja paga').setValue(true)
    await flushPromises()
    expect(section(wrapper).get('[role=status]').text()).toBe('Taxa de antecipação: a loja paga.')
    expect(seen[1]?.key).not.toBe(seen[0]?.key)
  })

  it.each([
    ['409 account_not_approved', () => problem(409, 'account_not_approved', 'Sem conta'), 'A conta no Asaas ainda não foi aprovada.'],
    ['503 provider_unavailable', () => problem(503, 'provider_unavailable', 'Asaas fora'), 'Não foi possível falar com o Asaas agora. Tente de novo em instantes.'],
  ])('says the refusal (%s), puts the radio back, and the retry of the same choice reuses its key', async (_name, refuse, sentence) => {
    const keys: (string | null)[] = []
    let refused = true
    server.use(
      http.put('*/api/v1/admin/payments/account/anticipation-payer', ({ request }) => {
        keys.push(request.headers.get('Idempotency-Key'))
        if (refused) return refuse()
        return HttpResponse.json(accountIn('approved', { anticipation: true, anticipationPayer: 'client' }))
      }),
    )
    const { wrapper } = await openPayment(accountIn('approved', { anticipation: true }))
    const clientLabel = 'O cliente paga (entra no Acréscimo do cartão)'
    const radio = () => field(section(wrapper), clientLabel).element as HTMLInputElement

    await field(section(wrapper), clientLabel).setValue(true)
    await flushPromises()
    expect(section(wrapper).get('[role=alert]').text()).toBe(sentence)
    // The group stays on the saved choice, so clicking the same radio again still changes it.
    expect(radio().checked).toBe(false)
    expect((field(section(wrapper), 'A loja paga').element as HTMLInputElement).checked).toBe(true)

    refused = false
    await field(section(wrapper), clientLabel).setValue(true)
    await flushPromises()
    expect(keys).toHaveLength(2)
    expect(keys[1]).toBe(keys[0])
    expect(section(wrapper).get('[role=status]').text()).toBe('Taxa de antecipação: o cliente paga.')
    expect(radio().checked).toBe(true)
  })

  it('puts "Juros do parcelamento" back on the saved choice after a refused save', async () => {
    server.use(http.put('*/api/v1/admin/payments/account/installment-cost', () => problem(503, 'provider_unavailable', 'Asaas fora')))
    const { wrapper } = await openPayment(accountIn('approved'))

    await field(section(wrapper), 'O cliente paga (o valor da parcela aumenta)').setValue(true)
    await flushPromises()

    expect((field(section(wrapper), 'O cliente paga (o valor da parcela aumenta)').element as HTMLInputElement).checked).toBe(false)
    expect((field(section(wrapper), 'A loja paga (parcelado sem juros)').element as HTMLInputElement).checked).toBe(true)
  })

  it('keeps "Taxa de antecipação" off, with its reason, while the anticipation is off', async () => {
    const { wrapper } = await openPayment(accountIn('approved', { anticipation: false, anticipationPayer: 'client' }))
    const payment = section(wrapper)

    expect((field(payment, 'A loja paga').element as HTMLInputElement).disabled).toBe(true)
    expect((field(payment, 'O cliente paga (entra no Acréscimo do cartão)').element as HTMLInputElement).disabled).toBe(true)
    // The choice is kept while the switch is off.
    expect((field(payment, 'O cliente paga (entra no Acréscimo do cartão)').element as HTMLInputElement).checked).toBe(true)
    expect(payment.text()).toContain('Ligue a antecipação para escolher.')
  })

  it('hides "Taxa de antecipação" when Asaas does not answer for the anticipation', async () => {
    const { wrapper } = await openPayment(accountIn('approved', { anticipationAvailable: false }))

    expect(section(wrapper).text()).not.toContain('Taxa de antecipação')
  })

  it('turns the automatic anticipation on and off at once, saying so', async () => {
    const bodies: unknown[] = []
    server.use(
      http.put('*/api/v1/admin/payments/account/anticipation', async ({ request }) => {
        const body = (await request.json()) as { enabled: boolean }
        bodies.push(body)
        return HttpResponse.json(accountIn('approved', { anticipation: body.enabled }))
      }),
    )
    const { wrapper } = await openPayment(accountIn('approved'))
    const switchInput = () => field(section(wrapper), 'Antecipar o cartão automaticamente')
    expect(section(wrapper).text()).toContain('Desligada: o cartão à vista cai em 32 dias e o parcelado, uma parcela por mês.')

    await switchInput().setValue(true)
    await flushPromises()
    expect(section(wrapper).get('[role=status]').text()).toBe('Antecipação ligada.')
    expect((switchInput().element as HTMLInputElement).checked).toBe(true)

    await switchInput().setValue(false)
    await flushPromises()
    expect(section(wrapper).get('[role=status]').text()).toBe('Antecipação desligada.')
    expect(bodies).toEqual([{ enabled: true }, { enabled: false }])
  })

  it('shows "indisponível no momento" in place of the switch when Asaas does not answer for it', async () => {
    const { wrapper } = await openPayment(accountIn('approved', { anticipationAvailable: false }))

    expect(section(wrapper).text()).toContain('Antecipação automática: indisponível no momento.')
    expect(section(wrapper).findAll('label').map((label) => label.text())).not.toContain('Antecipar o cartão automaticamente')
  })

  it('says it is unavailable when turning it on is refused for that', async () => {
    server.use(http.put('*/api/v1/admin/payments/account/anticipation', () => problem(409, 'anticipation_unavailable', 'Indisponível')))
    const { wrapper } = await openPayment(accountIn('approved'))

    await field(section(wrapper), 'Antecipar o cartão automaticamente').setValue(true)
    await flushPromises()

    expect(section(wrapper).get('[role=alert]').text()).toBe('Antecipação automática: indisponível no momento.')
    expect((field(section(wrapper), 'Antecipar o cartão automaticamente').element as HTMLInputElement).checked).toBe(false)
  })

  it('shows this month\'s Taxa do Encomendo as the API counted it', async () => {
    const seenMonths: (string | null)[] = []
    server.use(
      http.get('*/api/v1/admin/payments/fees', ({ request }) => {
        seenMonths.push(new URL(request.url).searchParams.get('months'))
        return HttpResponse.json({ items: [{ month: '2026-12-01', payments: 3, received: { cents: 29700, currency: 'BRL' }, fee: { cents: 300, currency: 'BRL' }, feeReturned: { cents: 0, currency: 'BRL' } }] })
      }),
    )
    const { wrapper } = await openPayment(accountIn('approved'))

    await waitFor(() => expect(seenMonths).toEqual(['1']))
    await waitFor(() => expect(plain(section(wrapper).text())).toContain('Este mês: R$ 3,00'))
    const text = plain(section(wrapper).text())
    expect(text).toContain('Taxa do Encomendo')
    expect(text).toContain('Este mês: R$ 3,00 em 3 pagamentos.')
    expect(text).toContain('1% de cada pagamento online, já descontado no Asaas. Pagamentos registrados à mão, só em pedidos feitos pela equipe, não pagam a taxa.')
  })

  it('says R$ 0,00 in 0 payments before the first online payment', async () => {
    const { wrapper } = await openPayment(accountIn('approved'))

    expect(plain(section(wrapper).text())).toContain('Este mês: R$ 0,00 em 0 pagamentos.')
  })

  it('lists the months under "Ver por mês"', async () => {
    server.use(
      http.get('*/api/v1/admin/payments/fees', ({ request }) => {
        const months = new URL(request.url).searchParams.get('months')
        if (months === '1') return HttpResponse.json({ items: [] })
        return HttpResponse.json({
          items: [
            { month: '2026-12-01', payments: 3, received: { cents: 29700, currency: 'BRL' }, fee: { cents: 300, currency: 'BRL' }, feeReturned: { cents: 100, currency: 'BRL' } },
            { month: '2026-11-01', payments: 1, received: { cents: 9900, currency: 'BRL' }, fee: { cents: 100, currency: 'BRL' }, feeReturned: { cents: 0, currency: 'BRL' } },
          ],
        })
      }),
    )
    const { wrapper } = await openPayment(accountIn('approved'))

    await button(section(wrapper), 'Ver por mês').trigger('click')
    await flushPromises()

    const table = section(wrapper).get('table')
    expect(table.findAll('th').map((th) => th.text())).toEqual(['Mês', 'Pagamentos', 'Recebido pela loja', 'Taxa do Encomendo', 'Devolvida'])
    const rows = table.findAll('tbody tr').map((row) => row.findAll('td').map((td) => plain(td.text())))
    expect(rows).toEqual([
      ['dezembro de 2026', '3', 'R$ 297,00', 'R$ 3,00', 'R$ 1,00'],
      ['novembro de 2026', '1', 'R$ 99,00', 'R$ 1,00', 'R$ 0,00'],
    ])
    expect(table.findAll('td').every((td) => td.attributes('data-label') !== undefined)).toBe(true)
  })

  it('writes the store\'s own rate in the hint of the Taxa do Encomendo', async () => {
    const { wrapper } = await openPayment(accountIn('approved', { feeBasisPoints: 250 }))

    expect(section(wrapper).text()).toContain('2,5% de cada pagamento online, já descontado no Asaas.')
  })

  it('shows neither the settings nor the fee before the account is approved', async () => {
    const { wrapper } = await openPayment(accountIn('under_review'))

    const text = section(wrapper).text()
    expect(text).not.toContain('Juros do parcelamento')
    expect(text).not.toContain('Antecipação automática')
    expect(text).not.toContain('Taxa do Encomendo')
  })
})

describe('Pagamento when the account cannot be read', () => {
  it('says why and offers "Tentar de novo"', async () => {
    signedInAs('owner', ownerPermissions)
    serve(null)
    server.use(http.get('*/api/v1/admin/payments/account', () => problem(503, 'provider_unavailable', 'Erro')))
    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.text()).toContain('Lista de status'))
    await flushPromises()

    expect(section(wrapper).get('[role=alert]').text()).toBe('Não foi possível falar com o Asaas agora. Tente de novo em instantes.')
    expect(button(section(wrapper), 'Tentar de novo').exists()).toBe(true)
  })
})
