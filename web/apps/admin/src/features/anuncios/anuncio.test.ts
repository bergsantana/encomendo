import type { Ad, MetaConnection } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, link, openApp } from '../../testing/app'
import { waitFor } from '../../testing/waits'
import { ad, adId, admin, brl, owner, problem, shell, staff } from './testkit'

// The page of one ad (ADR 0043): what it shows, what its status says, the
// budget and its limit of four changes an hour, the results by day, the
// actions the status allows and every refusal they can get, and what each role
// sees. Money, totals and the plan are the API's, written out in the fixtures.

vi.mock('../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))
vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const path = `/api/v1/admin/ads/${adId}`

/** reads collects the query of every GET of the ad, and serves `current`, which a test may replace. */
function serveAd(initial: Ad) {
  const state = { current: initial, reads: [] as string[] }
  server.use(
    http.get(`*${path}`, ({ request }) => {
      state.reads.push(new URL(request.url).search)
      return HttpResponse.json(state.current)
    }),
    http.get('*/api/v1/admin/ads/meta/minimum-budget', () => HttpResponse.json({ minimum: brl(600) })),
  )
  return state
}

async function openAd(current: Ad, permissions = owner, options: { role?: 'owner' | 'admin' | 'staff'; connection?: MetaConnection } = {}) {
  const state = serveAd(current)
  server.use(...shell(permissions, options))
  const app = await openApp(`/anuncios/${adId}`)
  await waitFor(() => expect(app.wrapper.find('h1').text()).toBe(current.name))
  await flushPromises()
  return { ...app, state }
}

const plain = (value: string) => value.replaceAll('\u00a0', ' ')
const text = (wrapper: VueWrapper) => plain(wrapper.text())
/** total reads one figure of "Resultados" by its caption: the totals are a list of caption and value. */
const total = (wrapper: VueWrapper, caption: string) => {
  const term = wrapper.findAll('.totals dt').find((candidate) => candidate.text() === caption)
  return plain(term?.element.nextElementSibling?.textContent ?? '')
}
const buttonNames = (wrapper: VueWrapper) => wrapper.findAll('main button').map((candidate) => candidate.text())
const dialog = (wrapper: VueWrapper) => wrapper.get('[role="dialog"]')
const dialogText = (wrapper: VueWrapper) => plain(dialog(wrapper).text())

/** answerAction serves a POST/PUT of the ad with the ad it answers; `seen` collects the bodies. */
function answerAction(action: string, answer: Ad | Response, seen: unknown[] = []) {
  const handle = async ({ request }: { request: Request }) => {
    seen.push(await request.json())
    return answer instanceof Response ? answer : HttpResponse.json(answer)
  }
  server.use(action === 'budget' ? http.put(`*${path}/budget`, handle) : http.post(`*${path}/${action}`, handle))
  return seen
}

describe('"Ver interessados" on a Formulário ad', () => {
  const form = ad({ kind: 'lead_form', leadForm: { asksEmail: true, asksOptIn: false } })

  it('opens Interessados narrowed to this ad, for every role that reads it', async () => {
    const { wrapper } = await openAd(form, staff, { role: 'staff' })

    const opener = link(wrapper, 'Ver interessados')
    expect(opener.attributes('href')).toBe(`/interessados?adId=${adId}&adName=Banco+Scrambler`)
  })

  it('is not offered on a draft, which no one has answered yet, nor on another kind of ad', async () => {
    const draft = await openAd(ad({ ...form, status: 'draft' }))
    expect(draft.wrapper.findAll('a').some((anchor) => anchor.text() === 'Ver interessados')).toBe(false)
    draft.wrapper.unmount()

    const visit = await openAd(ad())
    expect(visit.wrapper.findAll('a').some((anchor) => anchor.text() === 'Ver interessados')).toBe(false)
  })
})

describe('the ad', () => {
  it('shows its name, status, kind, target and the photo and text as the store wrote them', async () => {
    const { wrapper } = await openAd(ad())

    expect(wrapper.get('h1').text()).toBe('Banco Scrambler')
    // The status sits beside the title (the header's status slot), the kind and target on the line under it.
    expect(wrapper.get('.enc-page-header__title-row').text()).toContain('Ativo')
    const context = wrapper.get('.enc-page-header__meta').text()
    expect(context).toContain('Visitar a página')
    expect(link(wrapper, 'Banco de couro Scrambler').attributes('href')).toBe('/catalogo')
    expect(wrapper.get('img').attributes('src')).toBe('https://files.test/foto-1.jpg')
    expect(text(wrapper)).toContain('Banco de couro feito sob medida.')
    expect(text(wrapper)).toContain('Título Banco Scrambler')
  })

  it('shows the budget, the region, the dates and the server\'s plan', async () => {
    const { wrapper } = await openAd(ad())

    const budget = text(wrapper)
    expect(budget).toContain('R$ 25,00 por dia')
    expect(budget).toContain('Manaus, Amazonas · 10 km')
    expect(budget).toContain('01/12/2026 a 20/12/2026')
    expect(budget).toContain('Até R$ 500,00 em 20 dias')
  })

  it('shows the totals since the start, and the days with the period\'s sums and no sum of reach', async () => {
    const { wrapper } = await openAd(ad())

    expect(total(wrapper, 'Gasto')).toBe('R$ 94,50')
    expect(total(wrapper, 'Alcance (pessoas)')).toBe('5.400')
    expect(total(wrapper, 'Impressões')).toBe('12.000')
    expect(total(wrapper, 'Cliques')).toBe('1.234')
    expect(wrapper.get('.totals').text()).not.toContain('Conversas')
    const header = wrapper.findAll('table thead th').map((cell) => cell.text())
    expect(header).toEqual(['Dia', 'Gasto', 'Alcance', 'Impressões', 'Cliques'])
    const body = wrapper.findAll('table tbody tr').map((row) => plain(row.text()))
    expect(body).toHaveLength(3)
    expect(body[0]).toContain('02/12/2026')
    expect(body[0]).toContain('R$ 25,00')
    expect(body[0]).toContain('900')
    expect(body[2]).toContain('Total do período')
    expect(body[2]).toContain('R$ 49,00')
    expect(body[2]).toContain('4.100')
    // 900 + 950 would be 1850, which would count a person twice: the sum row says no reach.
    expect(body[2]).not.toContain('1.850')
    expect(wrapper.text()).toContain('Últimos 30 dias')
    expect(wrapper.text()).toContain('Atualizado às 11:00.')
  })

  it('shows "Pedidos" and "Valor dos pedidos" since the start, and "No período" above the days, with no order column', async () => {
    const base = ad()
    const { wrapper } = await openAd(
      ad({
        totals: { ...base.totals, orders: 3, ordersValue: brl(125000) },
        results: { ...base.results, totals: { ...base.results.totals, orders: 1, ordersValue: brl(40000) } },
      }),
    )

    expect(total(wrapper, 'Pedidos')).toBe('3')
    expect(total(wrapper, 'Valor dos pedidos')).toBe('R$ 1.250,00')
    expect(text(wrapper)).toContain('Pedidos feitos na página da loja por quem chegou por este anúncio e aceitou a medição. Pedidos cancelados não contam.')
    expect(text(wrapper)).toContain('No período: 1 pedido · R$ 400,00')
    expect(wrapper.findAll('table thead th').map((cell) => cell.text())).toEqual(['Dia', 'Gasto', 'Alcance', 'Impressões', 'Cliques'])
  })

  it('words the orders of a Formulário ad as those created from its Interessados', async () => {
    const base = ad({ kind: 'lead_form', keyResult: { metric: 'leads', count: 1 } })
    const { wrapper } = await openAd({ ...base, totals: { ...base.totals, orders: 2, ordersValue: brl(30000) }, results: { ...base.results, totals: { ...base.results.totals, orders: 2, ordersValue: brl(30000) } } })

    expect(text(wrapper)).toContain('Pedidos criados dos interessados deste anúncio. Pedidos cancelados não contam.')
    expect(text(wrapper)).toContain('No período: 2 pedidos · R$ 300,00')
  })

  it('shows no orders as zero, with "No período" at zero too', async () => {
    const { wrapper } = await openAd(ad())

    expect(total(wrapper, 'Pedidos')).toBe('0')
    expect(total(wrapper, 'Valor dos pedidos')).toBe('R$ 0,00')
    expect(text(wrapper)).toContain('No período: 0 pedidos · R$ 0,00')
  })

  it.each([
    ['whatsapp', 'Conversas', 'conversations'],
    ['lead_form', 'Contatos', 'leads'],
  ] as const)('adds the %s ad\'s own column, "%s"', async (kind, label, metric) => {
    const days = [{ day: '2026-12-02', spend: brl(2500), reach: 900, impressions: 2100, clicks: 210, conversations: 7, leads: 5 }]
    const { wrapper } = await openAd(
      ad({
        kind,
        totals: { spend: brl(9450), reach: 5400, impressions: 12000, clicks: 1234, conversations: 31, leads: 22, orders: 0, ordersValue: brl(0) },
        keyResult: { metric, count: 1 },
        results: { from: '2026-11-05', to: '2026-12-04', days, totals: { spend: brl(2500), impressions: 2100, clicks: 210, conversations: 7, leads: 5, orders: 0, ordersValue: brl(0) } },
      }),
    )

    expect(wrapper.findAll('table thead th').map((cell) => cell.text())).toContain(label)
    expect(total(wrapper, label)).toBe(kind === 'whatsapp' ? '31' : '22')
    const row = wrapper.findAll('table tbody tr')[0]?.findAll('td').map((cell) => cell.text()) ?? []
    expect(row.at(-1)).toBe(kind === 'whatsapp' ? '7' : '5')
  })

  it('says there is no result in a period Meta reported nothing for', async () => {
    const { wrapper } = await openAd(ad({ results: { from: '2026-11-05', to: '2026-12-04', days: [], totals: { spend: brl(0), impressions: 0, clicks: 0, conversations: 0, leads: 0, orders: 0, ordersValue: brl(0) } } }))

    expect(wrapper.text()).toContain('Nenhum resultado neste período.')
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('says the ad does not exist', async () => {
    server.use(...shell(owner), http.get(`*${path}`, () => problem(404, 'not_found', 'Não encontrado')))
    const { wrapper } = await openApp(`/anuncios/${adId}`)

    await waitFor(() => expect(wrapper.text()).toContain('Este anúncio não existe.'))
  })
})

describe('what each status says, and what it allows', () => {
  it.each([
    ['draft', ['Este anúncio ainda não foi para a Meta.'], ['Enviar para a Meta', 'Excluir rascunho', 'Mudar orçamento']],
    ['in_review', ['Em análise pela Meta', 'A Meta analisa cada anúncio antes de mostrar, em geral em até 24 horas.'], ['Encerrar', 'Mudar orçamento']],
    ['active', ['No ar.'], ['Pausar', 'Encerrar', 'Mudar orçamento']],
    ['paused', ['Pausado. Não gasta enquanto estiver pausado.'], ['Retomar', 'Encerrar', 'Mudar orçamento']],
    ['rejected', ['Recusado pela Meta: A foto tem texto demais.', 'Um anúncio recusado não pode ser alterado. Crie um novo anúncio com outra foto ou outro texto.'], ['Novo anúncio']],
    ['ended', ['Encerrado em 04/12/2026.'], []],
  ] as const)('%s', async (status, sentences, buttons) => {
    const { wrapper } = await openAd(ad({ status, rejectionReason: status === 'rejected' ? 'A foto tem texto demais.' : undefined }))

    for (const sentence of sentences) expect(text(wrapper)).toContain(sentence)
    expect(buttonNames(wrapper).filter((name) => name !== 'Ver período')).toEqual(expect.arrayContaining([...buttons]))
    expect(buttonNames(wrapper).filter((name) => name !== 'Ver período')).toHaveLength(buttons.length)
    expect(wrapper.findAll('.enc-page-header .enc-button--primary').length).toBeLessThanOrEqual(1)
  })

  it('says when an ended ad ended, from the day the server gives, in the store\'s zone', async () => {
    // 02:30 UTC on the 3rd is still the 2nd in Manaus; updatedAt (the 4th) must not be what is shown.
    const { wrapper } = await openAd(ad({ status: 'ended', endedAt: '2026-12-03T02:30:00Z', updatedAt: '2026-12-04T15:00:00Z' }))

    expect(text(wrapper)).toContain('Encerrado em 02/12/2026.')
  })

  it('says an active ad has not started yet', async () => {
    const { wrapper } = await openAd(ad({ schedule: { start: '2099-01-10' } }))

    expect(text(wrapper)).toContain('Começa em 10/01/2099.')
    expect(text(wrapper)).not.toContain('No ar.')
  })

  it.each([
    ['billing', 'A Meta não está mostrando o anúncio: confira a forma de pagamento da conta de anúncios na Meta.'],
    ['account_disabled', 'A conta de anúncios está desativada na Meta.'],
  ] as const)('says why Meta does not deliver an approved ad (%s)', async (issue, sentence) => {
    const { wrapper } = await openAd(ad({ issue }))

    expect(wrapper.get('[role="alert"]').text()).toBe(sentence)
  })

  it('draws the status as icon and word', async () => {
    const { wrapper } = await openAd(ad({ status: 'rejected', rejectionReason: 'x' }))

    const badge = wrapper.get('.badge')
    expect(badge.text()).toBe('Recusado')
    expect(badge.find('svg').exists()).toBe(true)
  })
})

describe('the actions', () => {
  it('pauses, sending the version read, and shows the paused ad', async () => {
    const { wrapper } = await openAd(ad({ version: 3 }))
    const seen = answerAction('pause', ad({ status: 'paused', version: 4 }))

    await button(wrapper, 'Pausar').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ version: 3 }])
    expect(wrapper.get('[role="status"]').text()).toBe('Anúncio pausado.')
    expect(text(wrapper)).toContain('Pausado. Não gasta enquanto estiver pausado.')
    expect(buttonNames(wrapper)).toContain('Retomar')
  })

  it('resumes a paused ad', async () => {
    const { wrapper } = await openAd(ad({ status: 'paused', version: 4 }))
    const seen = answerAction('resume', ad({ status: 'active', version: 5 }))

    await button(wrapper, 'Retomar').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ version: 4 }])
    expect(text(wrapper)).toContain('No ar.')
  })

  it('asks before it ends the ad, and "Voltar" ends nothing', async () => {
    const { wrapper } = await openAd(ad())
    const seen = answerAction('end', ad({ status: 'ended' }))

    await button(wrapper, 'Encerrar').trigger('click')
    expect(dialogText(wrapper)).toContain('Encerrar o anúncio? Ele para de vez e não pode ser retomado. Os resultados continuam aqui.')
    await button(dialog(wrapper) as unknown as VueWrapper, 'Voltar').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(seen).toEqual([])

    await button(wrapper, 'Encerrar').trigger('click')
    await button(dialog(wrapper) as unknown as VueWrapper, 'Encerrar').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ version: 3 }])
    expect(text(wrapper)).toContain('Encerrado em')
    expect(buttonNames(wrapper)).not.toContain('Pausar')
  })

  it('sends a draft to Meta and shows it in review', async () => {
    const { wrapper } = await openAd(ad({ status: 'draft', version: 2 }))
    const seen = answerAction('submit', ad({ status: 'in_review', version: 3 }))

    await button(wrapper, 'Enviar para a Meta').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ version: 2 }])
    expect(wrapper.get('[role="status"]').text()).toBe('Anúncio enviado. A Meta vai analisar antes de mostrar.')
    expect(text(wrapper)).toContain('Em análise pela Meta')
  })

  it('says a draft Meta still refuses, and keeps the draft', async () => {
    const { wrapper } = await openAd(ad({ status: 'draft' }))
    answerAction('submit', problem(422, 'provider_refused', 'A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo.'))

    await button(wrapper, 'Enviar para a Meta').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe('A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo.')
    expect(text(wrapper)).toContain('Este anúncio ainda não foi para a Meta.')
  })

  it('asks before it deletes a draft, then goes back to the list with "Rascunho excluído."', async () => {
    const { wrapper, router } = await openAd(ad({ status: 'draft', version: 2 }))
    const seen = answerAction('discard', new HttpResponse(null, { status: 204 }))
    server.use(http.get('*/api/v1/admin/ads', () => HttpResponse.json({ items: [] })))

    await button(wrapper, 'Excluir rascunho').trigger('click')
    expect(dialogText(wrapper)).toContain('Excluir este rascunho?')
    await button(dialog(wrapper) as unknown as VueWrapper, 'Excluir').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('ads'))
    await flushPromises()

    expect(seen).toEqual([{ version: 2 }])
    expect(wrapper.text()).toContain('Rascunho excluído.')
  })

  it('says the ad changed and reads it again on a version conflict', async () => {
    const { wrapper, state } = await openAd(ad({ version: 3 }))
    answerAction('pause', problem(409, 'version_conflict', 'conflito'))
    state.current = ad({ status: 'paused', version: 4 })

    await button(wrapper, 'Pausar').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe('Este anúncio mudou. Recarregue e tente de novo.')
    await waitFor(() => expect(buttonNames(wrapper)).toContain('Retomar'))
    expect(state.reads).toHaveLength(2)
  })

  it('shows the server\'s sentence for an action the status does not allow, and reads the ad again', async () => {
    const { wrapper, state } = await openAd(ad())
    answerAction('pause', problem(409, 'invalid_transition', 'Este anúncio não pode ser pausado agora.'))
    state.current = ad({ status: 'ended' })

    await button(wrapper, 'Pausar').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe('Este anúncio não pode ser pausado agora.')
    await waitFor(() => expect(buttonNames(wrapper)).not.toContain('Pausar'))
  })

  it.each([
    [409, 'conflict', 'Este anúncio ainda está sendo enviado. Tente de novo em instantes.'],
    [503, 'provider_unavailable', 'Não foi possível falar com a Meta agora. Tente de novo em instantes.'],
  ] as const)('says %s %s in its own words', async (status, code, sentence) => {
    const { wrapper } = await openAd(ad())
    answerAction('pause', problem(status, code, 'qualquer'))

    await button(wrapper, 'Pausar').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe(sentence)
  })

  it('shows the connection\'s own sentence when Meta is not connected', async () => {
    const { wrapper } = await openAd(ad())
    answerAction('pause', problem(409, 'meta_not_connected', 'A Meta não aceita mais o acesso desta loja. Conecte a Meta de novo em Configurações › Anúncios.'))

    await button(wrapper, 'Pausar').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe('A Meta não aceita mais o acesso desta loja. Conecte a Meta de novo em Configurações › Anúncios.')
  })
})

describe('Mudar orçamento', () => {
  it('opens with Meta\'s minimum, sends the new budget in cents with the version, and says it was changed', async () => {
    const { wrapper } = await openAd(ad({ version: 3 }))
    const seen = answerAction('budget', ad({ dailyBudget: brl(3000), version: 4, budgetChangesLeft: 3 }))

    await button(wrapper, 'Mudar orçamento').trigger('click')
    await waitFor(() => expect(dialogText(wrapper)).toContain('Mínimo da Meta: R$ 6,00 por dia.'))
    const input = field(dialog(wrapper) as unknown as VueWrapper, 'Novo orçamento por dia (R$)')
    expect((input.element as HTMLInputElement).value).toBe('25,00')
    await input.setValue('30,00')
    await button(dialog(wrapper) as unknown as VueWrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ dailyBudget: { cents: 3000, currency: 'BRL' }, version: 3 }])
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.get('[role="status"]').text()).toBe('Orçamento alterado.')
    expect(text(wrapper)).toContain('R$ 30,00 por dia')
    expect(text(wrapper)).toContain('Restam 3.')
  })

  it('asks for an amount before calling the API', async () => {
    const { wrapper } = await openAd(ad())
    const seen = answerAction('budget', ad())

    await button(wrapper, 'Mudar orçamento').trigger('click')
    await field(dialog(wrapper) as unknown as VueWrapper, 'Novo orçamento por dia (R$)').setValue('')
    await button(dialog(wrapper) as unknown as VueWrapper, 'Salvar').trigger('click')

    expect(dialogText(wrapper)).toContain('Informe o orçamento por dia.')
    expect(seen).toEqual([])
  })

  it('keeps the dialog open with the server\'s message when the budget is under Meta\'s minimum', async () => {
    const { wrapper } = await openAd(ad())
    answerAction(
      'budget',
      HttpResponse.json(
        { type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'dailyBudget', message: 'O orçamento mínimo por dia é R$ 6,00.' }] },
        { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
      ),
    )

    await button(wrapper, 'Mudar orçamento').trigger('click')
    await field(dialog(wrapper) as unknown as VueWrapper, 'Novo orçamento por dia (R$)').setValue('2')
    await button(dialog(wrapper) as unknown as VueWrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(dialogText(wrapper)).toContain('O orçamento mínimo por dia é R$ 6,00.')
  })

  it('says at what hour of the store the fifth change in an hour may be tried, and reads the ad again', async () => {
    const { wrapper, state } = await openAd(ad({ version: 3 }))
    // 17:40 UTC is 13:40 in Manaus, the store's zone.
    answerAction('budget', problem(409, 'budget_change_limit', 'A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às 17:40.', { retryAt: '2026-12-04T17:40:00Z' }))
    state.current = ad({ version: 3, budgetChangesLeft: 0, nextBudgetChangeAt: '2026-12-04T17:40:00Z' })

    await button(wrapper, 'Mudar orçamento').trigger('click')
    await button(dialog(wrapper) as unknown as VueWrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(dialogText(wrapper)).toContain('A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às 13:40.')
    expect(dialogText(wrapper)).not.toContain('17:40')
    await waitFor(() => expect(state.reads).toHaveLength(2))
  })

  it('says how many changes are left, and with none turns the button off with the hour to try again', async () => {
    const { wrapper } = await openAd(ad({ budgetChangesLeft: 2 }))
    expect(text(wrapper)).toContain('A Meta permite mudar o orçamento 4 vezes por hora. Restam 2.')

    const none = await openAd(ad({ budgetChangesLeft: 0, nextBudgetChangeAt: '2026-12-04T17:40:00Z' }))
    expect(none.wrapper.get('.budget-action').text()).toContain('Tente de novo às 13:40.')
    expect(button(none.wrapper, 'Mudar orçamento').attributes('disabled')).toBeDefined()
  })

  it('has no budget change on an ended or rejected ad, and none of the changes\' count on a draft', async () => {
    const ended = await openAd(ad({ status: 'ended' }))
    expect(buttonNames(ended.wrapper)).not.toContain('Mudar orçamento')

    const draft = await openAd(ad({ status: 'draft' }))
    expect(buttonNames(draft.wrapper)).toContain('Mudar orçamento')
    expect(text(draft.wrapper)).not.toContain('Restam')
  })
})

describe('the period', () => {
  it('reads the days asked for and goes back to the last 30 days', async () => {
    const { wrapper, state } = await openAd(ad())

    await field(wrapper, 'De').setValue('2026-11-10')
    await field(wrapper, 'Até').setValue('2026-11-20')
    state.current = ad({ results: { from: '2026-11-10', to: '2026-11-20', days: [], totals: { spend: brl(0), impressions: 0, clicks: 0, conversations: 0, leads: 0, orders: 0, ordersValue: brl(0) } } })
    await button(wrapper, 'Ver período').trigger('click')
    await flushPromises()

    expect(state.reads.at(-1)).toBe('?from=2026-11-10&to=2026-11-20')
    expect(text(wrapper)).toContain('10/11/2026 a 20/11/2026')

    state.current = ad()
    await button(wrapper, 'Últimos 30 dias').trigger('click')
    await flushPromises()

    expect(state.reads.at(-1)).toBe('')
    expect(text(wrapper)).not.toContain('10/11/2026 a 20/11/2026')
  })

  it('shows a refused period next to "Até" and keeps the days on screen', async () => {
    const { wrapper } = await openAd(ad())
    server.use(
      http.get(`*${path}`, () =>
        HttpResponse.json(
          { type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'to', message: 'Escolha um período de até 90 dias.' }] },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )

    await field(wrapper, 'De').setValue('2026-01-01')
    await field(wrapper, 'Até').setValue('2026-12-04')
    await button(wrapper, 'Ver período').trigger('click')
    await flushPromises()

    expect(text(wrapper)).toContain('Escolha um período de até 90 dias.')
    expect(wrapper.findAll('table tbody tr')).toHaveLength(3)
  })
})

describe('an action under a chosen period', () => {
  it('shows the period again after "Pausar", not the last 30 days its answer carries', async () => {
    const { wrapper, state } = await openAd(ad({ version: 3 }))
    const custom = { from: '2026-11-10', to: '2026-11-20', days: [], totals: { spend: brl(0), impressions: 0, clicks: 0, conversations: 0, leads: 0, orders: 0, ordersValue: brl(0) } }
    state.current = ad({ results: custom })
    await field(wrapper, 'De').setValue('2026-11-10')
    await field(wrapper, 'Até').setValue('2026-11-20')
    await button(wrapper, 'Ver período').trigger('click')
    await flushPromises()
    answerAction('pause', ad({ status: 'paused', version: 4 }))
    state.current = ad({ status: 'paused', version: 4, results: custom })

    await button(wrapper, 'Pausar').trigger('click')
    await waitFor(() => expect(state.reads.at(-1)).toBe('?from=2026-11-10&to=2026-11-20'))
    await waitFor(() => expect(text(wrapper)).toContain('Nenhum resultado neste período.'))

    expect(text(wrapper)).toContain('10/11/2026 a 20/11/2026')
  })
})

describe('the roles', () => {
  it('lets the Admin act as the Dono does', async () => {
    const { wrapper } = await openAd(ad(), admin, { role: 'admin' })

    expect(buttonNames(wrapper)).toEqual(expect.arrayContaining(['Pausar', 'Encerrar', 'Mudar orçamento']))
  })

  it('shows the Funcionário the page with no button but the period\'s', async () => {
    const { wrapper } = await openAd(ad({ status: 'active' }), staff, { role: 'staff' })

    expect(text(wrapper)).toContain('R$ 25,00 por dia')
    expect(total(wrapper, 'Gasto')).toBe('R$ 94,50')
    expect(buttonNames(wrapper)).toEqual(['Ver período'])
  })
})
