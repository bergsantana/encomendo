import type { Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, openApp, typeDocument } from '../../../testing/app'
import { authSession, problem } from '../../../testing/fixtures'
import { encomendaMontagem, settingsUsing } from '../../../testing/orders'
import { useSessionStore } from '../../../stores/session'
import { waitFor } from '../../../testing/waits'
import { type Answers, billingOf, invoiceOf, previewOf, serveBilling, trialBilling, upgradeNow, yearlyInvoice } from './testkit'

// Configurações › Plano (ADR 0049): the status in each state, the plan cards,
// "Mudar de plano" for each kind of preview, the Dados de cobrança, the invoices
// and paying them (Pix, boleto or card in full, and 12x on a yearly invoice),
// and "Cancelar assinatura". The API is MSW; every price, date and rate is read
// from what a handler sent, never worked out by the screen.

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.restoreAllMocks()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const ownerPermissions: Permission[] = ['order:read', 'settings:read', 'settings:write', 'billing:manage']
const plain = (text: string) => text.replace(/\xa0/g, ' ').replace(/\s+/g, ' ').trim()
const text = (wrapper: VueWrapper) => plain(wrapper.text())

beforeEach(() => {
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: ownerPermissions }))),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
  )
})

async function openPlan(answers: Partial<Answers> = {}) {
  const served = serveBilling(server, answers)
  const app = await openApp('/configuracoes/plano')
  await waitFor(() => expect(app.wrapper.text()).toMatch(/Dados de cobrança|não estão disponíveis/))
  await flushPromises()
  return { ...app, served }
}

/** part is a titled block of the screen, found by its heading. */
const part = (wrapper: VueWrapper, title: string) => {
  const found = wrapper.findAll('section').find((candidate) => candidate.find('h2').exists() && candidate.get('h2').text() === title)
  if (found === undefined) throw new Error(`no block ${title}`)
  return found
}
const dialog = (wrapper: VueWrapper, title: string) => {
  const found = wrapper.findAll('[role="dialog"]').find((candidate) => candidate.get('h2').text() === title)
  if (found === undefined) throw new Error(`no dialog ${title}`)
  return found
}
const status = (wrapper: VueWrapper) => wrapper.get('.status')
const statusText = (wrapper: VueWrapper) => plain(status(wrapper).text())
const card = (wrapper: VueWrapper, plan: string) => wrapper.get(`article[aria-label="Plano ${plan}"]`)
const noDialog = (wrapper: VueWrapper) => expect(wrapper.findAll('[role="dialog"]')).toHaveLength(0)
const yearly = (wrapper: VueWrapper) => button(part(wrapper, 'Planos'), 'Anual').trigger('click')
/** suspendedBilling is a store suspended on 2026-12-03 for the invoice due 2026-11-25. */
const suspendedBilling = (openInvoices: Answers['invoices']) =>
  billingOf({ state: 'suspended', unpaid: true, graceEndsAt: '2026-12-03', suspendedOn: '2026-12-03', overdueOn: '2026-11-25', openInvoices, cancelOutcome: undefined })

describe('the status at the top', () => {
  it('says, in the trial with nothing chosen, what falls to Básico mensal and offers "Escolher plano"', async () => {
    const { wrapper } = await openPlan({ billing: trialBilling({ trialEndsAt: '2026-12-08', trialDaysLeft: 3 }) })

    expect(statusText(wrapper)).toContain('Teste grátis do Profissional: faltam 3 dias (até 08/12/2026).')
    expect(statusText(wrapper)).toContain('Depois do teste: Básico mensal, R$ 50,00 por mês e taxa de 1% por venda online.')
    expect(statusText(wrapper)).toContain('Anúncios, Interessados e Campanhas de WhatsApp são desligados, e os anúncios no ar são pausados. Escolha um plano para manter tudo.')
    expect(button(status(wrapper), 'Escolher plano').exists()).toBe(true)
  })

  it('says, with a plan chosen, which plan and when the first invoice is due, and "Manter o plano atual" withdraws it', async () => {
    const chosen = trialBilling({ details: billingOf().details, termsAccepted: 2, pendingChange: { plan: 'avancado', cycle: 'yearly', version: 1, effectiveOn: '2026-12-19' } })
    const { wrapper, served } = await openPlan({ billing: chosen, keepPlan: trialBilling() })

    expect(statusText(wrapper)).toContain('Teste grátis do Profissional: faltam 10 dias (até 19/12/2026). Depois do teste: Avançado anual, R$ 1.800,00; a primeira fatura vence em 19/12/2026.')
    expect(status(wrapper).text()).not.toContain('Escolher plano')

    await button(status(wrapper), 'Manter o plano atual').trigger('click')
    await flushPromises()

    expect(served.to('DELETE', '/billing/plan-change')[0]?.search).toBe('?version=3')
    expect(text(wrapper)).toContain('Mudança de plano desfeita.')
    expect(statusText(wrapper)).toContain('Depois do teste: Básico mensal')
  })

  it('says a change marked for later also while past due', async () => {
    const open = invoiceOf({ dueOn: '2026-12-01', overdue: true })
    const { wrapper } = await openPlan({
      billing: billingOf({ state: 'past_due', graceEndsAt: '2026-12-08', overdueOn: '2026-12-01', openInvoices: [open], pendingChange: { plan: 'basico', cycle: 'monthly', version: 1, effectiveOn: '2026-12-25' } }),
      invoices: [open],
    })

    expect(statusText(wrapper)).toContain('Fatura vencida em 01/12/2026. Pague até 08/12/2026 para a loja não ser suspensa.')
    expect(statusText(wrapper)).toContain('Muda para Básico mensal em 25/12/2026.')
  })

  it('reads the paid plan, its rate and the next invoice, and a change marked for later', async () => {
    const { wrapper } = await openPlan({ billing: billingOf({ pendingChange: { plan: 'basico', cycle: 'monthly', version: 1, effectiveOn: '2026-12-25' } }) })

    expect(statusText(wrapper)).toContain('Plano Profissional · mensal · taxa de 0,7% por venda online. Próxima fatura em 25/12/2026 (R$ 110,00).')
    expect(statusText(wrapper)).toContain('Muda para Básico mensal em 25/12/2026.')
    expect(button(status(wrapper), 'Manter o plano atual').exists()).toBe(true)
  })

  it('says a cancel is marked, and "Manter a assinatura" withdraws it with the next invoice date', async () => {
    const { wrapper, served } = await openPlan({ billing: billingOf({ cancelOn: '2026-12-25' }), keep: billingOf() })

    expect(statusText(wrapper)).toContain('Assinatura cancelada: a loja continua funcionando até 25/12/2026. Depois disso, a loja fica suspensa e os dados ficam guardados.')
    expect(status(wrapper).text()).toContain('Cancelamento marcado')
    await button(status(wrapper), 'Manter a assinatura').trigger('click')
    await flushPromises()

    expect(served.to('DELETE', '/billing/cancel')[0]?.search).toBe('?version=3')
    expect(text(wrapper)).toContain('Assinatura mantida. A próxima fatura vence em 25/12/2026.')
  })

  it('words a cancel marked during the trial, and keeping it answers with no invoice date', async () => {
    const { wrapper } = await openPlan({ billing: trialBilling({ cancelOn: '2026-12-19', cancelDaysLeft: 10 }), keep: trialBilling() })

    expect(statusText(wrapper)).toContain('Assinatura cancelada: o teste termina em 19/12/2026 e a loja fica suspensa. Nada é cobrado.')
    await button(status(wrapper), 'Manter a assinatura').trigger('click')
    await flushPromises()

    expect(text(wrapper)).toContain('Assinatura mantida.')
    expect(text(wrapper)).not.toContain('A próxima fatura vence')
  })

  it('says a past-due invoice and the day the store is suspended, and "Pagar" opens Asaas for that invoice', async () => {
    const open = invoiceOf({ dueOn: '2026-12-02', overdue: true })
    const opened = vi.spyOn(window, 'open').mockReturnValue(null)
    const { wrapper, served } = await openPlan({ billing: billingOf({ state: 'past_due', graceEndsAt: '2026-12-09', overdueOn: '2026-12-02', openInvoices: [open] }), invoices: [open] })

    expect(statusText(wrapper)).toContain('Fatura vencida em 02/12/2026. Pague até 09/12/2026 para a loja não ser suspensa.')
    expect(plain(part(wrapper, 'Faturas').text())).toContain('Vencida')
    await button(status(wrapper), 'Pagar').trigger('click')
    await flushPromises()

    expect(served.to('POST', `/billing/invoices/${open.id}/pay`)[0]?.body).toEqual({ mode: 'any' })
    expect(opened).toHaveBeenCalledWith('https://sandbox.asaas.com/i/abc123', '_blank', 'noopener')
  })

  it('says since when a suspended store is suspended, offers "Pagar", and lets the Dono choose a plan', async () => {
    const open = invoiceOf({ dueOn: '2026-11-25', overdue: true })
    const { wrapper } = await openPlan({ billing: suspendedBilling([open]), invoices: [open] })

    expect(statusText(wrapper)).toContain('Loja suspensa por falta de pagamento desde 03/12/2026. Pague a fatura para reativar na hora. Seus dados estão guardados.')
    expect(button(status(wrapper), 'Pagar').exists()).toBe(true)
    expect(button(card(wrapper, 'Básico'), 'Escolher este plano').attributes('disabled')).toBeUndefined()
  })

  it('says a cancelled subscription is suspended and offers "Escolher plano"', async () => {
    const { wrapper } = await openPlan({ billing: billingOf({ state: 'cancelled', unpaid: true, cancelOn: '2026-11-30', cancelOutcome: undefined }) })

    expect(statusText(wrapper)).toContain('Assinatura cancelada em 30/11/2026. A loja está suspensa e os dados estão guardados. Escolha um plano e pague a fatura para reativar.')
    expect(button(status(wrapper), 'Escolher plano').exists()).toBe(true)
  })

  it('says the plan is not offered while billing is off on the server', async () => {
    const { wrapper } = await openPlan({ billing: problem(404, 'not_found', 'Não encontrado') })

    expect(text(wrapper)).toContain('Os planos não estão disponíveis agora.')
  })
})

describe('the plan cards', () => {
  it('draws one card per plan with the catalogue price and rate, monthly first, and the footnote', async () => {
    const { wrapper } = await openPlan()

    expect(plain(card(wrapper, 'Básico').text())).toContain('R$ 50,00/mês · Taxa de 1% por venda online')
    expect(plain(card(wrapper, 'Básico').text())).toContain('Pedidos, compras, estoque, produção, página da loja, pagamento online e envio.')
    expect(plain(card(wrapper, 'Profissional').text())).toContain('R$ 110,00/mês · Taxa de 0,7%')
    expect(plain(card(wrapper, 'Avançado').text())).toContain('R$ 220,00/mês · Taxa de 0,25%')
    expect(plain(card(wrapper, 'Avançado').text())).toContain('Tudo do Profissional, com a menor taxa por venda.')
    expect(text(wrapper)).toContain('A taxa vale para cada pagamento online pelo Asaas, no sinal e no saldo. Pagamentos registrados à mão não pagam taxa.')
    expect(text(wrapper)).not.toContain('Economize')
  })

  it('switches to Anual: the yearly prices and rates, what each saves, and the best saving', async () => {
    const { wrapper } = await openPlan()

    await yearly(wrapper)

    expect(plain(card(wrapper, 'Básico').text())).toContain('R$ 500,00/ano · Taxa de 0,85% · Economize R$ 100,00')
    expect(plain(card(wrapper, 'Profissional').text())).toContain('R$ 800,00/ano · Taxa de 0,6% · Economize R$ 520,00')
    expect(plain(card(wrapper, 'Avançado').text())).toContain('R$ 1.800,00/ano · Taxa de 0,21% · Economize R$ 840,00')
    expect(text(wrapper)).toContain('Economize até R$ 840,00 por ano.')
  })

  it('marks the current plan "Seu plano" and off, and Profissional "Em teste" during the trial', async () => {
    const paid = await openPlan()
    expect(card(paid.wrapper, 'Profissional').text()).toContain('Seu plano')
    expect(button(card(paid.wrapper, 'Profissional'), 'Seu plano').attributes('disabled')).toBeDefined()
    expect(button(card(paid.wrapper, 'Básico'), 'Escolher este plano').attributes('disabled')).toBeUndefined()
    expect(card(paid.wrapper, 'Profissional').text()).not.toContain('Em teste')
  })

  it('marks Profissional "Em teste" in the trial, and the chosen plan "Seu plano"', async () => {
    const { wrapper } = await openPlan({ billing: trialBilling({ pendingChange: { plan: 'basico', cycle: 'monthly', version: 1, effectiveOn: '2026-12-19' } }) })

    expect(card(wrapper, 'Profissional').text()).toContain('Em teste')
    expect(card(wrapper, 'Básico').text()).toContain('Seu plano')
  })

  it('turns every button off while a cancel is marked, and says how to change plan', async () => {
    const { wrapper } = await openPlan({ billing: billingOf({ cancelOn: '2026-12-25' }) })

    expect(text(wrapper)).toContain('Para mudar de plano, toque antes em Manter a assinatura.')
    for (const plan of ['Básico', 'Profissional', 'Avançado']) {
      expect(card(wrapper, plan).get('button').attributes('disabled')).toBeDefined()
    }
  })
})

describe('"Mudar de plano"', () => {
  const choose = async (wrapper: VueWrapper, plan: string) => {
    await button(card(wrapper, plan), 'Escolher este plano').trigger('click')
    await flushPromises()
  }

  it('asks the backend what an upgrade does and words it with today\'s charge, the days and the new rate', async () => {
    const { wrapper, served } = await openPlan({ billing: billingOf({ plan: 'basico' }), preview: upgradeNow })

    await choose(wrapper, 'Avançado')

    const change = dialog(wrapper, 'Mudar de plano')
    expect(served.to('POST', '/billing/plan-change/preview')[0]?.body).toEqual({ plan: 'avancado', cycle: 'monthly', version: 1 })
    expect(plain(change.text())).toContain('Mudar para Avançado agora. Você paga hoje R$ 30,00 pelos 20 dias que faltam até 25/12/2026.')
    expect(plain(change.text())).toContain('A taxa por venda passa a 0,25% agora.')
    expect(button(change, 'Mudar agora').exists()).toBe(true)
    expect(button(change, 'Voltar').exists()).toBe(true)
  })

  it('says an upgrade under R$ 5,00 costs nothing extra', async () => {
    const { wrapper } = await openPlan({ billing: billingOf({ plan: 'basico' }), preview: { ...upgradeNow, chargeCents: 0, waived: true } })

    await choose(wrapper, 'Avançado')

    expect(plain(dialog(wrapper, 'Mudar de plano').text())).toContain('Sem cobrança extra: a diferença é menor que R$ 5,00.')
    expect(dialog(wrapper, 'Mudar de plano').text()).not.toContain('Você paga hoje')
  })

  it('words a downgrade at the end of the period, with the Básico warning', async () => {
    const preview = previewOf({ plan: 'basico', cycle: 'monthly', version: 1, effective: 'period_end', effectiveOn: '2026-12-25', chargeCents: 0, waived: false, feeBasisPoints: 100, removesFeatures: ['ads', 'leads', 'campaigns'] })
    const { wrapper } = await openPlan({ preview })

    await choose(wrapper, 'Básico')

    const change = plain(dialog(wrapper, 'Mudar de plano').text())
    expect(change).toContain('Mudar para Básico mensal em 25/12/2026, no fim do período já pago. Até lá nada muda.')
    expect(change).toContain('No Básico, os anúncios no ar são pausados e as campanhas agendadas, canceladas. Interessados, campanhas e resultados ficam guardados.')
    expect(change).toContain('Marcar mudança')
  })

  it('words a change to yearly with the day the yearly cycle starts and its price', async () => {
    const preview = previewOf({ plan: 'profissional', cycle: 'yearly', version: 1, effective: 'period_end', effectiveOn: '2026-12-25', chargeCents: 0, waived: false, feeBasisPoints: 60, removesFeatures: [] })
    const { wrapper } = await openPlan({ preview })
    await yearly(wrapper)

    await choose(wrapper, 'Profissional')

    const change = plain(dialog(wrapper, 'Mudar de plano').text())
    expect(change).toContain('Mudar para Profissional anual em 25/12/2026')
    expect(change).toContain('O ciclo anual começa na próxima fatura, em 25/12/2026: R$ 800,00 por ano.')
    expect(change).not.toContain('No Básico')
  })

  it('words a choice during the trial: it starts when the trial ends, and the first invoice is due that day', async () => {
    const preview = previewOf({ plan: 'avancado', cycle: 'yearly', version: 1, effective: 'trial_end', effectiveOn: '2026-12-19', chargeCents: 0, waived: false, feeBasisPoints: 21, removesFeatures: [] })
    const { wrapper } = await openPlan({ billing: trialBilling({ details: billingOf().details, termsAccepted: 2 }), preview })
    await yearly(wrapper)

    await choose(wrapper, 'Avançado')

    const change = plain(dialog(wrapper, 'Mudar de plano').text())
    expect(change).toContain('Durante o teste, o plano escolhido começa quando o teste acabar, em 19/12/2026.')
    expect(change).toContain('A primeira fatura vence nesse dia: R$ 1.800,00.')
    expect(button(dialog(wrapper, 'Mudar de plano'), 'Escolher').exists()).toBe(true)
  })

  it('adds the Básico warning to a choice of Básico during the trial', async () => {
    const preview = previewOf({ plan: 'basico', cycle: 'monthly', version: 1, effective: 'trial_end', effectiveOn: '2026-12-19', chargeCents: 0, waived: false, feeBasisPoints: 100, removesFeatures: ['ads', 'leads', 'campaigns'] })
    const { wrapper } = await openPlan({ billing: trialBilling({ details: billingOf().details, termsAccepted: 2 }), preview })

    await choose(wrapper, 'Básico')

    expect(plain(dialog(wrapper, 'Mudar de plano').text())).toContain('No Básico, os anúncios no ar são pausados')
  })

  it('has no preview for a cancelled store: it words the reactivation with the catalogue price and "Gerar fatura"', async () => {
    const { wrapper, served } = await openPlan({ billing: billingOf({ state: 'cancelled', unpaid: true, cancelOn: '2026-11-30', cancelOutcome: undefined }), change: billingOf({ state: 'cancelled', unpaid: true, cancelOn: '2026-11-30', openInvoices: [invoiceOf({ kind: 'reactivation' })] }) })

    await choose(wrapper, 'Profissional')

    const change = dialog(wrapper, 'Mudar de plano')
    expect(served.to('POST', '/billing/plan-change/preview')).toHaveLength(0)
    expect(plain(change.text())).toContain('Reativar a loja no Profissional mensal: R$ 110,00. A loja volta a funcionar assim que o pagamento for confirmado.')

    await button(change, 'Gerar fatura').trigger('click')
    await flushPromises()

    expect(served.to('PUT', '/billing/plan')[0]?.body).toEqual({ plan: 'profissional', cycle: 'monthly', version: 1 })
    expect(text(wrapper)).toContain('Fatura gerada. Pague-a para reativar a loja.')
    noDialog(wrapper)
  })

  it('confirms with the preview\'s choice and a key, then says what happened and closes', async () => {
    const { wrapper, served } = await openPlan({ billing: billingOf({ plan: 'basico' }), preview: upgradeNow, change: billingOf({ plan: 'avancado' }) })
    await choose(wrapper, 'Avançado')

    await button(dialog(wrapper, 'Mudar de plano'), 'Mudar agora').trigger('click')
    await flushPromises()

    const sent = served.to('PUT', '/billing/plan')[0]
    expect(sent?.body).toEqual({ plan: 'avancado', cycle: 'monthly', version: 1 })
    expect(sent?.key).toBeTruthy()
    expect(text(wrapper)).toContain('Plano alterado para Avançado.')
    noDialog(wrapper)
  })

  it('says a change is marked for a day, and that a choice during the trial is for after it', async () => {
    const marked = await openPlan({ preview: { ...upgradeNow, effective: 'period_end', plan: 'basico' }, change: billingOf({ pendingChange: { plan: 'basico', cycle: 'monthly', version: 1, effectiveOn: '2026-12-25' } }) })
    await choose(marked.wrapper, 'Básico')
    await button(dialog(marked.wrapper, 'Mudar de plano'), 'Marcar mudança').trigger('click')
    await flushPromises()
    expect(text(marked.wrapper)).toContain('Mudança marcada para 25/12/2026.')
  })

  it('says a choice made during the trial is for after it', async () => {
    const preview = previewOf({ plan: 'basico', cycle: 'monthly', version: 1, effective: 'trial_end', effectiveOn: '2026-12-19', chargeCents: 0, waived: false, feeBasisPoints: 100, removesFeatures: [] })
    const trial = trialBilling({ details: billingOf().details, termsAccepted: 2 })
    const { wrapper } = await openPlan({ billing: trial, preview, change: trialBilling({ pendingChange: { plan: 'basico', cycle: 'monthly', version: 1, effectiveOn: '2026-12-19' } }) })
    await choose(wrapper, 'Básico')

    await button(dialog(wrapper, 'Mudar de plano'), 'Escolher').trigger('click')
    await flushPromises()

    expect(text(wrapper)).toContain('Plano escolhido para depois do teste.')
  })

  it('leaves everything as it was on "Voltar"', async () => {
    const { wrapper, served } = await openPlan({ billing: billingOf({ plan: 'basico' }) })
    await choose(wrapper, 'Avançado')

    await button(dialog(wrapper, 'Mudar de plano'), 'Voltar').trigger('click')

    noDialog(wrapper)
    expect(served.to('PUT', '/billing/plan')).toHaveLength(0)
  })

  it.each([
    ['plan_unchanged', 409, 'Este já é o seu plano.'],
    ['billing_invoice_open', 409, 'Há uma fatura da mudança de plano em aberto. Pague-a antes.'],
    ['billing_cancel_pending', 409, 'A assinatura está com o cancelamento marcado. Toque em Manter a assinatura para mudar de plano.'],
    ['plan_upgraded_today', 409, 'O plano já mudou hoje. Tente de novo amanhã.'],
  ])('shows %s on the preview and offers only "Voltar"', async (code, status, sentence) => {
    const { wrapper } = await openPlan({ preview: problem(status, code, 'Recusado') })

    await choose(wrapper, 'Avançado')

    const change = dialog(wrapper, 'Mudar de plano')
    expect(change.get('[role="alert"]').text()).toBe(sentence)
    expect(button(change, 'Voltar').exists()).toBe(true)
    expect(change.findAll('button').map((b) => b.text())).toEqual(['Voltar'])
  })

  it('says another session changed the plan first, and reads the subscription again', async () => {
    const { wrapper, served } = await openPlan({ billing: billingOf({ plan: 'basico' }), preview: upgradeNow, change: problem(409, 'version_conflict', 'Conflito') })
    await choose(wrapper, 'Avançado')
    const reads = served.to('GET', '/billing').length

    await button(dialog(wrapper, 'Mudar de plano'), 'Mudar agora').trigger('click')
    await flushPromises()

    expect(dialog(wrapper, 'Mudar de plano').get('[role="alert"]').text()).toBe('O plano mudou em outra sessão. Recarregue para ver a situação atual.')
    await waitFor(() => expect(served.to('GET', '/billing').length).toBe(reads + 1))
  })

  it('sends the same Idempotency-Key on a retry after a failure, and a new one for the next choice', async () => {
    const { wrapper, served } = await openPlan({ billing: billingOf({ plan: 'basico' }), preview: upgradeNow, change: problem(503, 'provider_unavailable', 'Fora do ar') })
    await choose(wrapper, 'Avançado')
    await button(dialog(wrapper, 'Mudar de plano'), 'Mudar agora').trigger('click')
    await flushPromises()
    expect(dialog(wrapper, 'Mudar de plano').get('[role="alert"]').text()).toBe('Não foi possível falar com o Asaas agora. Tente de novo em instantes.')

    served.answers.change = billingOf({ plan: 'avancado' })
    await button(dialog(wrapper, 'Mudar de plano'), 'Mudar agora').trigger('click')
    await waitFor(() => noDialog(wrapper))
    await choose(wrapper, 'Básico')
    await button(dialog(wrapper, 'Mudar de plano'), 'Mudar agora').trigger('click')
    await waitFor(() => noDialog(wrapper))

    const keys = served.to('PUT', '/billing/plan').map((call) => call.key)
    expect(keys).toHaveLength(3)
    expect(keys[0]).toBe(keys[1])
    expect(keys[2]).not.toBe(keys[0])
  })
})

describe('"Dados de cobrança"', () => {
  const emptyDetails = () => billingOf({ details: undefined, termsAccepted: 0 })
  const choose = async (wrapper: VueWrapper, plan: string) => {
    await button(card(wrapper, plan), 'Escolher este plano').trigger('click')
    await flushPromises()
  }

  it('shows the saved details with the document masked, and "Alterar dados de cobrança" opens the form with the document empty', async () => {
    const { wrapper } = await openPlan()

    expect(text(wrapper)).toContain('Alta RPM Ltda · **.222.333/0001-**')
    expect(text(wrapper)).toContain('financeiro@altarpm.com.br')
    await button(part(wrapper, 'Dados de cobrança'), 'Alterar dados de cobrança').trigger('click')

    const form = dialog(wrapper, 'Dados de cobrança')
    expect(plain(form.text())).toContain('Usamos estes dados só para as faturas do Encomendo, cobradas pelo Asaas.')
    expect(plain(form.text())).toContain('Documento salvo: **.222.333/0001-**. Para alterar os dados, digite o documento de novo.')
    expect((field(form, 'Nome ou razão social').element as HTMLInputElement).value).toBe('Alta RPM Ltda')
    expect((form.get('fieldset input[type="text"]').element as HTMLInputElement).value).toBe('')
  })

  it('opens before the first plan is confirmed, checks the fields, then saves and goes on to the preview', async () => {
    const { wrapper, served } = await openPlan({ billing: emptyDetails(), details: billingOf({ termsAccepted: 2 }), preview: upgradeNow })
    expect(text(wrapper)).toContain('Ainda não há dados de cobrança. Eles são pedidos antes do primeiro plano.')

    await choose(wrapper, 'Avançado')
    const form = dialog(wrapper, 'Dados de cobrança')
    expect(served.to('POST', '/billing/plan-change/preview')).toHaveLength(0)

    await form.get('form').trigger('submit')
    expect(plain(form.text())).toContain('Informe o nome ou a razão social.')
    expect(plain(form.text())).toContain('Informe o CPF ou o CNPJ.')
    expect(plain(form.text())).toContain('Informe um e-mail válido.')
    expect(plain(form.text())).toContain('Aceite os termos para continuar.')

    await field(form, 'Nome ou razão social').setValue('Alta RPM Ltda')
    await typeDocument(form, '11.222.333/0001-80', 'cnpj')
    await field(form, 'E-mail para as faturas').setValue('financeiro@altarpm.com.br')
    await form.get('form').trigger('submit')
    expect(plain(form.text())).toContain('Confira o CNPJ.')

    await typeDocument(form, '11222333000181', 'cnpj')
    await form.get('input[type="checkbox"]').setValue(true)
    await form.get('form').trigger('submit')
    await flushPromises()

    const sent = served.to('PUT', '/billing/details')[0]
    expect(sent?.body).toEqual({ name: 'Alta RPM Ltda', document: { kind: 'cnpj', value: '11222333000181' }, email: 'financeiro@altarpm.com.br', acceptedTerms: true })
    expect(sent?.key).toBeTruthy()
    expect(text(wrapper)).toContain('Dados de cobrança salvos.')
    await waitFor(() => expect(plain(dialog(wrapper, 'Mudar de plano').text())).toContain('Mudar para Avançado agora.'))
    expect(served.to('POST', '/billing/plan-change/preview')[0]?.body).toEqual({ plan: 'avancado', cycle: 'monthly', version: 1 })
  })

  it('names the terms version and opens both terms in the app, to read only', async () => {
    const { wrapper } = await openPlan({ billing: emptyDetails() })
    await choose(wrapper, 'Avançado')

    const terms = dialog(wrapper, 'Dados de cobrança').get('.terms')
    expect(plain(terms.text())).toBe('Li e aceito os Termos de uso e os Termos do pagamento online (versão 2).')
    expect(terms.findAll('a')).toHaveLength(0)

    await button(terms, 'Termos de uso').trigger('click')
    const store = dialog(wrapper, 'Termos de uso')
    expect(plain(store.text())).toContain('6. Planos, preço e Taxa do Encomendo')
    expect(store.findAll('button').map((b) => b.text())).toEqual(['Fechar'])
    await button(store, 'Fechar').trigger('click')

    await button(dialog(wrapper, 'Dados de cobrança').get('.terms'), 'Termos do pagamento online').trigger('click')
    const payment = dialog(wrapper, 'Termos do pagamento online')
    expect(plain(payment.text())).toContain('Versão 2026-12-05')
    expect(plain(payment.text())).toContain('Desvincular conta do Asaas')
    expect(payment.findAll('th').map((th) => th.text())).toEqual(['Plano', 'Mensal', 'Anual'])
    expect(payment.findAll('button').map((b) => b.text())).toEqual(['Fechar'])
    await button(payment, 'Fechar').trigger('click')

    expect(wrapper.findAll('[role="dialog"]')).toHaveLength(1)
    expect(dialog(wrapper, 'Dados de cobrança').exists()).toBe(true)
  })

  it('moves the keyboard to the first field to fix', async () => {
    const { wrapper } = await openPlan({ billing: emptyDetails() })
    await choose(wrapper, 'Avançado')
    const form = dialog(wrapper, 'Dados de cobrança')
    await field(form, 'Nome ou razão social').setValue('Alta RPM Ltda')

    await form.get('form').trigger('submit')
    await flushPromises()

    expect(document.activeElement).toBe(form.get('fieldset input[type="text"]').element)
  })

  it('ends Asaas\'s reason with one full stop, whether or not it had its own', async () => {
    const { wrapper } = await openPlan({ billing: emptyDetails(), details: problem(422, 'provider_refused', 'CPF ou CNPJ inválido.') })
    await choose(wrapper, 'Avançado')
    const form = dialog(wrapper, 'Dados de cobrança')
    await field(form, 'Nome ou razão social').setValue('Ana Souza')
    await typeDocument(form, '529.982.247-25')
    await field(form, 'E-mail para as faturas').setValue('ana@altarpm.com.br')
    await form.get('input[type="checkbox"]').setValue(true)

    await form.get('form').trigger('submit')
    await flushPromises()

    expect(form.get('[role="alert"]').text()).toBe('O Asaas recusou estes dados: CPF ou CNPJ inválido.')
  })

  it('says what Asaas refused, and keeps the form open', async () => {
    const { wrapper } = await openPlan({ billing: emptyDetails(), details: problem(422, 'provider_refused', 'CPF ou CNPJ inválido') })
    await choose(wrapper, 'Avançado')
    const form = dialog(wrapper, 'Dados de cobrança')
    await field(form, 'Nome ou razão social').setValue('Ana Souza')
    await typeDocument(form, '529.982.247-25')
    await field(form, 'E-mail para as faturas').setValue('ana@altarpm.com.br')
    await form.get('input[type="checkbox"]').setValue(true)

    await form.get('form').trigger('submit')
    await flushPromises()

    expect(form.get('[role="alert"]').text()).toBe('O Asaas recusou estes dados: CPF ou CNPJ inválido.')
    expect(dialog(wrapper, 'Dados de cobrança').exists()).toBe(true)
  })

  it('says Asaas did not answer', async () => {
    const { wrapper } = await openPlan({ billing: emptyDetails(), details: problem(503, 'provider_unavailable', 'Fora do ar') })
    await choose(wrapper, 'Avançado')
    const form = dialog(wrapper, 'Dados de cobrança')
    await field(form, 'Nome ou razão social').setValue('Ana Souza')
    await typeDocument(form, '529.982.247-25')
    await field(form, 'E-mail para as faturas').setValue('ana@altarpm.com.br')
    await form.get('input[type="checkbox"]').setValue(true)

    await form.get('form').trigger('submit')
    await flushPromises()

    expect(form.get('[role="alert"]').text()).toBe('Não foi possível falar com o Asaas agora. Tente de novo em instantes.')
  })

  it('opens the form when the change answers `billing_details_required`, and goes on to the choice once saved', async () => {
    const { wrapper, served } = await openPlan({ billing: billingOf({ plan: 'basico' }), preview: upgradeNow, change: problem(409, 'billing_details_required', 'Preencha') })
    await button(card(wrapper, 'Avançado'), 'Escolher este plano').trigger('click')
    await flushPromises()

    await button(dialog(wrapper, 'Mudar de plano'), 'Mudar agora').trigger('click')
    await flushPromises()

    const form = dialog(wrapper, 'Dados de cobrança')
    expect(wrapper.findAll('[role="dialog"]').map((d) => d.get('h2').text())).toEqual(['Dados de cobrança'])
    await field(form, 'Nome ou razão social').setValue('Alta RPM Ltda')
    await typeDocument(form, '11222333000181', 'cnpj')
    await form.get('input[type="checkbox"]').setValue(true)
    await form.get('form').trigger('submit')
    await flushPromises()

    expect(served.to('PUT', '/billing/details')).toHaveLength(1)
    await waitFor(() => expect(plain(dialog(wrapper, 'Mudar de plano').text())).toContain('Mudar para Avançado agora.'))
  })

  it('leaves the form on "Cancelar" and drops the choice that waited for it', async () => {
    const { wrapper, served } = await openPlan({ billing: emptyDetails() })
    await choose(wrapper, 'Avançado')

    await button(dialog(wrapper, 'Dados de cobrança'), 'Cancelar').trigger('click')

    noDialog(wrapper)
    expect(served.to('PUT', '/billing/details')).toHaveLength(0)
    expect(served.to('POST', '/billing/plan-change/preview')).toHaveLength(0)
  })
})

describe('"Faturas"', () => {
  it('lists each invoice with its period, plan, amount, state and kind', async () => {
    const invoices = [
      invoiceOf({ id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c9101', dueOn: '2026-12-25' }),
      invoiceOf({ id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c9102', kind: 'first', state: 'paid', paidAt: '2026-11-25T14:00:00Z', paidOn: '2026-11-25', installments: 12, surchargeCents: 834, periodStart: '2026-11-26', periodEnd: '2026-12-25', dueOn: '2026-11-25' }),
      invoiceOf({ id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c9103', kind: 'proration', state: 'void', voidReason: 'superseded' }),
      invoiceOf({ id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c9104', kind: 'reactivation', dueOn: '2026-12-01', overdue: true }),
    ]
    const { wrapper } = await openPlan({ invoices })

    const rows = part(wrapper, 'Faturas').findAll('tbody tr').map((row) => plain(row.text()))
    expect(rows).toHaveLength(4)
    expect(rows[0]).toContain('26/12/2026 a 25/01/2027')
    expect(rows[0]).toContain('Renovação')
    expect(rows[0]).toContain('Profissional mensal')
    expect(rows[0]).toContain('R$ 110,00')
    expect(rows[0]).toContain('Em aberto · vence 25/12/2026')
    expect(rows[1]).toContain('Paga em 25/11/2026')
    expect(rows[1]).toContain('Paga no cartão em 12x · Acréscimo do cartão: R$ 8,34.')
    expect(rows[0]).not.toContain('Paga no cartão')
    expect(rows[1]).toContain('Primeira fatura')
    expect(rows[2]).toContain('Cancelada')
    expect(rows[2]).toContain('Mudança de plano')
    expect(rows[3]).toContain('Vencida')
    expect(rows[3]).toContain('Reativação')
  })

  it('says there is no invoice yet', async () => {
    const { wrapper } = await openPlan({ invoices: [] })

    expect(text(wrapper)).toContain('Nenhuma fatura ainda.')
  })

  it('offers "Pagar" only on an open invoice, and the 12x only on a yearly one', async () => {
    const monthly = invoiceOf()
    const paid = invoiceOf({ id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c9201', state: 'paid', paidAt: '2026-11-25T14:00:00Z' })
    const { wrapper } = await openPlan({ invoices: [monthly, paid] })

    const faturas = part(wrapper, 'Faturas')
    expect(faturas.findAll('button').map((b) => b.text())).toEqual(['Pagar'])
    expect(plain(faturas.text())).toContain('Pix, boleto ou cartão à vista, na página do Asaas.')
    expect(text(wrapper)).not.toContain('Pagar no cartão em até 12x')
  })

  it('"Pagar" opens Asaas in a new tab, says what to expect and keeps a link in case the tab was blocked', async () => {
    const opened = vi.spyOn(window, 'open').mockReturnValue(null)
    const invoice = invoiceOf()
    const { wrapper, served } = await openPlan({ invoices: [invoice] })

    await button(part(wrapper, 'Faturas'), 'Pagar').trigger('click')
    await flushPromises()

    const sent = served.to('POST', `/billing/invoices/${invoice.id}/pay`)[0]
    expect(sent?.body).toEqual({ mode: 'any' })
    expect(sent?.key).toBeTruthy()
    expect(opened).toHaveBeenCalledWith('https://sandbox.asaas.com/i/abc123', '_blank', 'noopener')
    expect(text(wrapper)).toContain('Quando o Asaas confirmar o pagamento, a fatura aparece como paga. O Pix confirma em instantes; o boleto, em até 3 dias úteis.')
    expect(wrapper.get('a[href="https://sandbox.asaas.com/i/abc123"]').text()).toBe('abra a página do Asaas')
  })

  it('does not open an address that is not http or https', async () => {
    const opened = vi.spyOn(window, 'open').mockReturnValue(null)
    const { wrapper } = await openPlan({ invoices: [invoiceOf()], pay: { invoiceUrl: 'javascript:alert(1)', totalCents: 11000, surchargeCents: 0 } })

    await button(part(wrapper, 'Faturas'), 'Pagar').trigger('click')
    await flushPromises()

    expect(opened).not.toHaveBeenCalled()
  })

  it('says an invoice is no longer open, and reads the invoices again', async () => {
    const { wrapper, served } = await openPlan({ invoices: [invoiceOf()], pay: problem(409, 'invoice_not_open', 'Fechada') })
    const reads = served.to('GET', '/billing/invoices').length

    await button(part(wrapper, 'Faturas'), 'Pagar').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe('Esta fatura não está mais em aberto. Recarregue para ver as faturas.')
    await waitFor(() => expect(served.to('GET', '/billing/invoices').length).toBeGreaterThan(reads))
  })

  it('reuses the key of a "Pagar" that failed and makes a new one after it worked', async () => {
    vi.spyOn(window, 'open').mockReturnValue(null)
    const invoice = invoiceOf()
    const { wrapper, served } = await openPlan({ invoices: [invoice], pay: problem(503, 'provider_unavailable', 'Fora do ar') })
    await button(part(wrapper, 'Faturas'), 'Pagar').trigger('click')
    await flushPromises()

    served.answers.pay = { invoiceUrl: 'https://sandbox.asaas.com/i/abc123', totalCents: 11000, surchargeCents: 0 }
    await button(part(wrapper, 'Faturas'), 'Pagar').trigger('click')
    await flushPromises()
    await button(part(wrapper, 'Faturas'), 'Pagar').trigger('click')
    await flushPromises()

    const keys = served.to('POST', `/billing/invoices/${invoice.id}/pay`).map((call) => call.key)
    expect(keys[0]).toBe(keys[1])
    expect(keys[2]).not.toBe(keys[1])
  })

  it('reads older invoices with the cursor from "Ver faturas mais antigas"', async () => {
    const older = invoiceOf({ id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c9301', state: 'paid', paidAt: '2026-10-25T14:00:00Z', periodStart: '2026-09-26', periodEnd: '2026-10-25' })
    const { wrapper, served } = await openPlan({ invoices: [invoiceOf()], olderInvoices: [older] })
    expect(part(wrapper, 'Faturas').findAll('tbody tr')).toHaveLength(1)

    await button(part(wrapper, 'Faturas'), 'Ver faturas mais antigas').trigger('click')
    await waitFor(() => expect(part(wrapper, 'Faturas').findAll('tbody tr')).toHaveLength(2))

    expect(served.to('GET', '/billing/invoices').at(-1)?.search).toBe('?cursor=c2&limit=12')
    expect(wrapper.findAll('button').map((b) => b.text())).not.toContain('Ver faturas mais antigas')
  })
})

describe('"Pagar no cartão em até 12x"', () => {
  const yearlyBilling = () => billingOf({ cycle: 'yearly', openInvoices: [yearlyInvoice()] })

  it('opens the lines the backend sent: 1x without a surcharge and the others with the Acréscimo do cartão', async () => {
    const invoice = yearlyInvoice()
    const { wrapper, served } = await openPlan({ billing: yearlyBilling(), invoices: [invoice] })

    await button(part(wrapper, 'Faturas'), 'Pagar no cartão em até 12x').trigger('click')
    await flushPromises()

    const times = dialog(wrapper, 'Em quantas vezes?')
    expect(served.to('GET', `/billing/invoices/${invoice.id}/installments`)).toHaveLength(1)
    const lines = times.findAll('label').map((label) => plain(label.text()))
    expect(lines).toEqual([
      '1x de R$ 800,00 (sem acréscimo)',
      '2x de R$ 402,50 (total R$ 805,00) · Acréscimo do cartão: R$ 5,00',
      '12x de R$ 67,36 (total R$ 808,34) · Acréscimo do cartão: R$ 8,34',
    ])
    expect(plain(times.text())).toContain('O parcelamento tem acréscimo do cartão, cobrado pelo Asaas. Pix, boleto e cartão à vista não têm acréscimo.')
    expect(times.text()).not.toContain('sem juros')
  })

  it('pays in the chosen count, never sending an amount, and opens Asaas in a new tab', async () => {
    const opened = vi.spyOn(window, 'open').mockReturnValue(null)
    const invoice = yearlyInvoice()
    const { wrapper, served } = await openPlan({ billing: yearlyBilling(), invoices: [invoice], pay: { invoiceUrl: 'https://sandbox.asaas.com/i/card12', totalCents: 80834, surchargeCents: 834 } })
    await button(part(wrapper, 'Faturas'), 'Pagar no cartão em até 12x').trigger('click')
    await flushPromises()
    const times = dialog(wrapper, 'Em quantas vezes?')

    await times.findAll('input[type="radio"]')[2]?.setValue(true)
    expect(button(times, 'Pagar em 12x').exists()).toBe(true)
    await button(times, 'Pagar em 12x').trigger('click')
    await flushPromises()

    const sent = served.to('POST', `/billing/invoices/${invoice.id}/pay`)[0]
    expect(sent?.body).toEqual({ mode: 'card_installments', installments: 12 })
    expect(opened).toHaveBeenCalledWith('https://sandbox.asaas.com/i/card12', '_blank', 'noopener')
    noDialog(wrapper)
  })

  it('shows what went wrong inside the dialog and keeps it open', async () => {
    vi.spyOn(window, 'open').mockReturnValue(null)
    const { wrapper } = await openPlan({ billing: yearlyBilling(), invoices: [yearlyInvoice()], pay: problem(409, 'invoice_not_open', 'Fechada') })
    await button(part(wrapper, 'Faturas'), 'Pagar no cartão em até 12x').trigger('click')
    await flushPromises()
    const times = dialog(wrapper, 'Em quantas vezes?')

    await button(times, 'Pagar em 1x').trigger('click')
    await flushPromises()

    expect(times.get('[role="alert"]').text()).toBe('Esta fatura não está mais em aberto. Recarregue para ver as faturas.')
  })

  it('says why the lines could not be read, and offers only "Voltar"', async () => {
    const { wrapper } = await openPlan({ billing: yearlyBilling(), invoices: [yearlyInvoice()], lines: problem(409, 'invoice_not_open', 'Fechada') })

    await button(part(wrapper, 'Faturas'), 'Pagar no cartão em até 12x').trigger('click')
    await flushPromises()

    const times = dialog(wrapper, 'Em quantas vezes?')
    expect(times.get('[role="alert"]').text()).toBe('Esta fatura não está mais em aberto. Recarregue para ver as faturas.')
    expect(button(times, 'Pagar em 1x').attributes('disabled')).toBeDefined()
    await button(times, 'Voltar').trigger('click')
    noDialog(wrapper)
  })
})

describe('"Cancelar assinatura"', () => {
  it('is a quiet button at the end, and names the end of the paid period in the confirmation', async () => {
    const { wrapper } = await openPlan({ billing: billingOf({ cancelOutcome: { effectiveOn: '2026-12-25', atOnce: false } }) })

    await button(wrapper, 'Cancelar assinatura').trigger('click')

    const confirmation = dialog(wrapper, 'Cancelar a assinatura?')
    expect(plain(confirmation.text())).toContain('A loja continua funcionando até 25/12/2026, o fim do período já pago. Depois disso, a loja fica suspensa: a equipe não entra, e a página da loja fica no ar sem receber pedidos. Os dados ficam guardados. O período já pago não é devolvido.')
    expect(plain(confirmation.text())).toContain('Os anúncios no ar são pausados e as campanhas agendadas, canceladas. Para voltar, escolha um plano e pague a fatura.')
    expect(button(confirmation, 'Voltar').exists()).toBe(true)
  })

  it('names the end of the trial, with no charge', async () => {
    const { wrapper } = await openPlan({ billing: trialBilling({ trialEndsAt: '2026-12-19', cancelOutcome: { effectiveOn: '2026-12-19', atOnce: false } }) })

    await button(wrapper, 'Cancelar assinatura').trigger('click')

    expect(plain(dialog(wrapper, 'Cancelar a assinatura?').text())).toContain('O teste continua até 19/12/2026. Depois disso, a loja fica suspensa, sem nenhuma cobrança. Os dados ficam guardados.')
  })

  it('says it takes effect now when the current invoice is unpaid', async () => {
    const open = invoiceOf()
    const { wrapper } = await openPlan({ billing: billingOf({ state: 'past_due', graceEndsAt: '2026-12-08', overdueOn: '2026-12-01', openInvoices: [open], cancelOutcome: { effectiveOn: '2026-12-05', atOnce: true } }), invoices: [open] })

    await button(wrapper, 'Cancelar assinatura').trigger('click')

    expect(plain(dialog(wrapper, 'Cancelar a assinatura?').text())).toContain('Como a fatura deste período não foi paga, o cancelamento vale agora: a loja fica suspensa na hora, e a fatura é cancelada. Os dados ficam guardados.')
  })

  it('cancels with the version, says the day the store works until, and shows the status with "Manter a assinatura"', async () => {
    const { wrapper, served } = await openPlan({ cancel: billingOf({ cancelOn: '2026-12-25' }) })
    await button(wrapper, 'Cancelar assinatura').trigger('click')

    await button(dialog(wrapper, 'Cancelar a assinatura?'), 'Cancelar assinatura').trigger('click')
    await flushPromises()

    expect(served.to('POST', '/billing/cancel')[0]?.body).toEqual({ version: 3 })
    await waitFor(() => expect(text(wrapper)).toContain('Assinatura cancelada. A loja funciona até 25/12/2026.'))
    await waitFor(() => noDialog(wrapper))
    expect(wrapper.findAll('button').map((b) => b.text())).not.toContain('Cancelar assinatura')
  })

  it('says the store is suspended when the cancel took effect at once, and the Dono is left with only the way to pay', async () => {
    const { wrapper } = await openPlan({ cancel: billingOf({ state: 'cancelled', unpaid: true, cancelOn: '2026-12-05', cancelOutcome: undefined }) })
    await button(wrapper, 'Cancelar assinatura').trigger('click')

    await button(dialog(wrapper, 'Cancelar a assinatura?'), 'Cancelar assinatura').trigger('click')
    await flushPromises()

    await waitFor(() => expect(text(wrapper)).toContain('Assinatura cancelada. A loja está suspensa.'))
    await waitFor(() => noDialog(wrapper))
    expect(wrapper.findAll('button').map((b) => b.text())).not.toContain('Cancelar assinatura')
  })

  it.each([
    ['billing_invoice_open', 'Há uma fatura da mudança de plano em aberto. Pague-a antes.'],
    ['billing_not_cancellable', 'A assinatura já está cancelada ou suspensa.'],
  ])('says %s inside the confirmation', async (code, sentence) => {
    const { wrapper } = await openPlan({ cancel: problem(409, code, 'Recusado') })
    await button(wrapper, 'Cancelar assinatura').trigger('click')

    await button(dialog(wrapper, 'Cancelar a assinatura?'), 'Cancelar assinatura').trigger('click')
    await flushPromises()

    expect(dialog(wrapper, 'Cancelar a assinatura?').get('[role="alert"]').text()).toBe(sentence)
  })

  it('leaves everything as it was on "Voltar"', async () => {
    const { wrapper, served } = await openPlan()
    await button(wrapper, 'Cancelar assinatura').trigger('click')

    await button(dialog(wrapper, 'Cancelar a assinatura?'), 'Voltar').trigger('click')

    noDialog(wrapper)
    expect(served.to('POST', '/billing/cancel')).toHaveLength(0)
  })

  it('is not offered to a suspended store, a cancelled one or one with a cancel already marked', async () => {
    for (const billing of [billingOf({ state: 'suspended', unpaid: true, graceEndsAt: '2026-12-01', suspendedOn: '2026-12-01', cancelOutcome: undefined }), billingOf({ state: 'cancelled', unpaid: true, cancelOn: '2026-11-30', cancelOutcome: undefined }), billingOf({ cancelOn: '2026-12-25' })]) {
      const { wrapper } = await openPlan({ billing })
      expect(wrapper.findAll('button').map((b) => b.text())).not.toContain('Cancelar assinatura')
      wrapper.unmount()
      closeApps()
    }
  })
})

describe('a suspended store choosing a plan (ADR 0049 section 3, C31)', () => {
  it('words the reissued invoice, says paying reactivates the store, and says the new invoice is coming', async () => {
    const open = invoiceOf({ dueOn: '2026-11-25', overdue: true })
    const preview = previewOf({ plan: 'basico', cycle: 'monthly', version: 1, effective: 'now', effectiveOn: '2026-12-05', chargeCents: 5000, reissues: true, feeBasisPoints: 100, removesFeatures: ['ads', 'leads', 'campaigns'], daysLeft: undefined, until: undefined })
    const { wrapper, served } = await openPlan({ billing: suspendedBilling([open]), invoices: [open], preview, change: suspendedBilling([open]) })

    await button(card(wrapper, 'Básico'), 'Escolher este plano').trigger('click')
    await flushPromises()

    const change = plain(dialog(wrapper, 'Mudar de plano').text())
    expect(change).toContain('Mudar para Básico mensal agora. A fatura em aberto é cancelada e emitida de novo nesse plano: R$ 50,00, com o mesmo vencimento.')
    expect(change).toContain('Pague a nova fatura para reativar a loja na hora.')
    expect(change).toContain('No Básico, os anúncios no ar são pausados')
    expect(change).not.toContain('Você paga hoje')

    await button(dialog(wrapper, 'Mudar de plano'), 'Mudar agora').trigger('click')
    await flushPromises()

    expect(served.to('PUT', '/billing/plan')[0]?.body).toEqual({ plan: 'basico', cycle: 'monthly', version: 1 })
    expect(text(wrapper)).toContain('Plano alterado para Básico. A nova fatura aparece em instantes: pague-a para reativar a loja.')
  })
})

describe('coming back to the tab', () => {
  it('reads the subscription again while the store is unpaid, so a payment on Asaas reactivates it with no reload', async () => {
    const open = invoiceOf({ dueOn: '2026-11-25', overdue: true })
    const { wrapper, served } = await openPlan({ billing: suspendedBilling([open]), invoices: [open] })
    expect(useSessionStore().tenantUnpaid).toBe(true)
    const reads = served.to('GET', '/billing').length

    served.answers.billing = billingOf()
    served.answers.invoices = [invoiceOf({ state: 'paid', paidOn: '2026-12-05' })]
    window.dispatchEvent(new Event('focus'))
    await flushPromises()

    expect(served.to('GET', '/billing').length).toBe(reads + 1)
    await waitFor(() => expect(statusText(wrapper)).toContain('Plano Profissional · mensal'))
    expect(useSessionStore().tenantUnpaid).toBe(false)
    await waitFor(() => expect(plain(part(wrapper, 'Faturas').text())).toContain('Paga em 05/12/2026'))
  })

  it('does not read again when nothing is open and the store is paid up', async () => {
    const { served } = await openPlan()
    const reads = served.to('GET', '/billing').length

    window.dispatchEvent(new Event('focus'))
    await flushPromises()

    expect(served.to('GET', '/billing').length).toBe(reads)
  })
})

describe('the terms changed since they were accepted', () => {
  it('says so in Dados de cobrança, and "Ler e aceitar" opens the form to accept them', async () => {
    const { wrapper } = await openPlan({ billing: billingOf({ termsAccepted: 1, termsVersion: 2 }) })

    const details = part(wrapper, 'Dados de cobrança')
    expect(plain(details.text())).toContain('Os termos de uso e do pagamento online mudaram (versão 2). Leia e aceite para manter os dados de cobrança em dia.')
    await button(details, 'Ler e aceitar').trigger('click')

    const form = dialog(wrapper, 'Dados de cobrança')
    expect((form.get('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(false)
  })

  it('says nothing when the current terms were accepted, or none yet', async () => {
    for (const billing of [billingOf(), trialBilling()]) {
      const { wrapper } = await openPlan({ billing })
      expect(text(wrapper)).not.toContain('mudaram')
      wrapper.unmount()
      closeApps()
    }
  })
})
