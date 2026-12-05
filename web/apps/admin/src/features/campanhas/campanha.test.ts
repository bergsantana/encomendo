import type { AudiencePreview, Campaign, MessageTemplate, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, link, openApp } from '../../testing/app'
import { waitFor } from '../../testing/waits'
import { account, admin, campaign, campaignId, owner, pausedTemplateId, preview, problem, results, shell, staff, template, templateId } from './testkit'

// Anúncios › Campanhas de WhatsApp, "Nova campanha" and the campaign's page (ADR
// 0043, phase 5): the form with the server's live count and cost, "Salvar
// rascunho", "Enviar campanha" with its confirmation and `audience_changed`,
// the page of a campaign being sent, sent or cancelled, and its counts.

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))
vi.mock('../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

interface Seen {
  audiences: Record<string, unknown>[]
  creates: Record<string, unknown>[]
  updates: Record<string, unknown>[]
  sends: { key: string | null; body: Record<string, unknown> }[]
  cancels: Record<string, unknown>[]
  deletes: number
}

/** serve answers the templates, the live count (by `count`), the saves and the sends; the answers of a send come from `send`. */
function serve(
  options: { templates?: MessageTemplate[]; count?: (body: Record<string, unknown>) => AudiencePreview; send?: (count: number) => Response | undefined; current?: Campaign } = {},
): Seen {
  const seen: Seen = { audiences: [], creates: [], updates: [], sends: [], cancels: [], deletes: 0 }
  let current = options.current ?? campaign()
  server.use(
    http.get('*/api/v1/admin/message-templates', () => HttpResponse.json({ items: options.templates ?? [template(), template({ id: pausedTemplateId, name: 'Natal', status: 'paused', preview: 'Oi, Maria! Natal chegou.' })] })),
    http.get('*/api/v1/admin/campaigns', () => HttpResponse.json({ items: [] })),
    http.post('*/api/v1/admin/campaigns/audience', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      seen.audiences.push(body)
      return HttpResponse.json(options.count?.(body) ?? preview())
    }),
    http.post('*/api/v1/admin/campaigns', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      seen.creates.push(body)
      return HttpResponse.json(campaign({ name: String(body.name), audience: body.audience as Campaign['audience'] }), { status: 201 })
    }),
    http.get(`*/api/v1/admin/campaigns/${campaignId}`, () => HttpResponse.json(current)),
    http.put(`*/api/v1/admin/campaigns/${campaignId}`, async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      seen.updates.push(body)
      return HttpResponse.json(campaign({ name: String(body.name), audience: body.audience as Campaign['audience'], version: current.version + 1 }))
    }),
    http.delete(`*/api/v1/admin/campaigns/${campaignId}`, () => {
      seen.deletes += 1
      return new HttpResponse(null, { status: 204 })
    }),
    http.post(`*/api/v1/admin/campaigns/${campaignId}/send`, async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      seen.sends.push({ key: request.headers.get('Idempotency-Key'), body })
      const answer = options.send?.(seen.sends.length)
      if (answer !== undefined) return answer
      current = campaign({ status: 'sending', preview: undefined, results, version: current.version + 1 })
      return HttpResponse.json(current)
    }),
    http.post(`*/api/v1/admin/campaigns/${campaignId}/cancel`, async ({ request }) => {
      seen.cancels.push((await request.json()) as Record<string, unknown>)
      return HttpResponse.json(campaign({ status: 'cancelled', cancelReason: 'staff', cancelledBy: { id: '1', name: 'Ana Souza' }, preview: undefined, results, finishedAt: '2026-12-04T16:00:00Z' }))
    }),
  )
  return seen
}

async function open(path: string, permissions: Permission[] = owner, role: 'owner' | 'admin' | 'staff' = 'owner', whatsapp = account()) {
  server.use(...shell(permissions, { role, whatsapp }))
  const app = await openApp(path)
  await waitFor(() => expect(app.wrapper.find('h1').exists()).toBe(true))
  await flushPromises()
  return app
}

const radio = (wrapper: VueWrapper | ReturnType<VueWrapper['get']>, name: string) => {
  const found = wrapper.findAll('label').find((one) => one.text().startsWith(name))
  if (found === undefined) throw new Error(`no choice ${name}`)
  return found.get('input')
}

const confirmation = (wrapper: VueWrapper) => wrapper.get('[role=dialog]')

describe('"Nova campanha"', () => {
  it('asks the name, the template and who receives, with the words of the design document', async () => {
    serve()
    const { wrapper } = await open('/anuncios/campanhas/nova')

    expect(wrapper.get('h1').text()).toBe('Nova campanha')
    expect(wrapper.text()).toContain('Só para você. Os clientes não veem.')
    expect(wrapper.text()).toContain('Todos que aceitaram receber novidades')
    expect(wrapper.text()).toContain('Clientes com pedido nos últimos')
    expect(wrapper.text()).toContain('Interessados')
    expect(wrapper.text()).toContain('Só recebe quem marcou que quer novidades da loja pelo WhatsApp e não pediu para parar.')
  })

  it('puts the count and the cost in "Revise antes de enviar", after the choices and with the buttons that send', async () => {
    serve()
    const { wrapper } = await open('/anuncios/campanhas/nova')

    const form = wrapper.get('form')
    expect(form.findAll('legend').map((each) => each.text())).toEqual(['Modelo', 'Quem recebe'])
    const review = form.get('section.review')
    expect(review.get('h2').text()).toBe('Revise antes de enviar')
    expect(review.findAll('button').map((each) => each.text())).toEqual(['Enviar campanha', 'Salvar rascunho'])
    const order = [form.get('fieldset:last-of-type').element, review.element, review.get('button').element]
    expect(order[0]?.compareDocumentPosition(order[1] as Node)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
  })

  it('lists the approved templates to pick and the others off, with their status', async () => {
    serve()
    const { wrapper } = await open('/anuncios/campanhas/nova')

    expect(radio(wrapper, 'Kits de verão').attributes('disabled')).toBeUndefined()
    const paused = radio(wrapper, 'Natal')
    expect(paused.attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('(Pausado)')
  })

  it('says there is no approved template, with the way to make one', async () => {
    serve({ templates: [template({ status: 'pending' })] })
    const { wrapper } = await open('/anuncios/campanhas/nova')

    expect(wrapper.text()).toContain('Nenhum modelo aprovado ainda.')
    expect(link(wrapper, 'Novo modelo').attributes('href')).toBe('/anuncios/campanhas')
  })

  it('shows the template as Maria reads it under the choice', async () => {
    serve()
    const { wrapper } = await open('/anuncios/campanhas/nova')

    await radio(wrapper, 'Kits de verão').setValue(true)

    expect(wrapper.get('section[aria-label="Como a pessoa vê"]').text()).toContain('Oi, Maria! Chegaram os kits de verão.')
  })

  it('asks the server for the count as the choice changes, and shows its numbers as they came', async () => {
    const seen = serve({ count: () => preview({ inAudience: 14, skippedRecent: 2, skippedNoName: 1, recipients: 11, estimatedCost: { cents: 352, currency: 'BRL' }, sendingDays: 3 }) })
    const { wrapper } = await open('/anuncios/campanhas/nova')

    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('11 pessoas vão receber.'))

    expect(seen.audiences.at(-1)).toEqual({ audience: { kind: 'all_consented' }, templateId })
    const text = wrapper.text().replaceAll(' ', ' ')
    expect(text).toContain('2 ficaram de fora porque receberam uma campanha nos últimos 7 dias.')
    expect(text).toContain('1 ficou de fora porque não sabemos o primeiro nome.')
    expect(text).toContain('Custo estimado: R$ 3,52')
    expect(text).toContain('R$ 0,32 por mensagem entregue, cobrado pela Meta na conta do WhatsApp da loja.')
    expect(text).toContain('Com o limite atual da Meta (250 pessoas por dia), o envio leva 3 dias.')
    expect(text).toContain('As mensagens saem entre 9h e 20h.')
  })

  it('counts the customers of the last N days and the Interessados of one status', async () => {
    const seen = serve()
    const { wrapper } = await open('/anuncios/campanhas/nova')

    await radio(wrapper, 'Clientes com pedido nos últimos').setValue(true)
    await waitFor(() => expect(seen.audiences.at(-1)).toEqual({ audience: { kind: 'recent_customers', days: 90 } }))
    await wrapper.get('input[aria-label="Dias"]').setValue('30')
    await waitFor(() => expect(seen.audiences.at(-1)).toEqual({ audience: { kind: 'recent_customers', days: 30 } }))

    await radio(wrapper, 'Interessados').setValue(true)
    await field(wrapper, 'Status dos interessados').setValue('talking')
    await waitFor(() => expect(seen.audiences.at(-1)).toEqual({ audience: { kind: 'leads', leadStatus: 'talking' } }))
    expect(wrapper.findAll('select option').map((option) => option.text())).toContain('Viraram pedido')
  })

  it('writes "1 pessoa vai receber." and "Ninguém com aceite neste público."', async () => {
    let count = preview({ recipients: 1, inAudience: 1, skippedRecent: 0, estimatedCost: { cents: 32, currency: 'BRL' } })
    serve({ count: () => count })
    const { wrapper } = await open('/anuncios/campanhas/nova')
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('1 pessoa vai receber.'))

    count = preview({ recipients: 0, inAudience: 0, skippedRecent: 0, estimatedCost: { cents: 0, currency: 'BRL' } })
    await radio(wrapper, 'Interessados').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('Ninguém com aceite neste público.'))
  })

  it('does not ask for a count while the days or the status are not complete', async () => {
    const seen = serve()
    const { wrapper } = await open('/anuncios/campanhas/nova')

    await radio(wrapper, 'Interessados').setValue(true)
    await radio(wrapper, 'Clientes com pedido nos últimos').setValue(true)
    await wrapper.get('input[aria-label="Dias"]').setValue('400')
    await new Promise((done) => setTimeout(done, 450))

    expect(seen.audiences.some((body) => JSON.stringify(body).includes('400'))).toBe(false)
  })

  it('checks the form before calling, with the messages of the design document', async () => {
    const seen = serve()
    const { wrapper } = await open('/anuncios/campanhas/nova')

    await button(wrapper, 'Salvar rascunho').trigger('click')
    expect(wrapper.text()).toContain('Dê um nome à campanha, com até 100 letras.')
    expect(wrapper.text()).toContain('Escolha um modelo.')
    expect(wrapper.text()).toContain('Escolha quem recebe.')

    await radio(wrapper, 'Clientes com pedido nos últimos').setValue(true)
    await wrapper.get('input[aria-label="Dias"]').setValue('0')
    await button(wrapper, 'Salvar rascunho').trigger('click')
    expect(wrapper.text()).toContain('Informe de 1 a 365 dias.')

    await radio(wrapper, 'Interessados').setValue(true)
    await button(wrapper, 'Salvar rascunho').trigger('click')
    expect(wrapper.text()).toContain('Escolha o status dos interessados.')
    expect(seen.creates).toHaveLength(0)
  })

  it('"Salvar rascunho" saves a draft and opens its page with "Rascunho salvo."', async () => {
    const seen = serve()
    const { wrapper, router } = await open('/anuncios/campanhas/nova')
    await field(wrapper, 'Nome da campanha').setValue('Verão')
    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Clientes com pedido nos últimos').setValue(true)

    await button(wrapper, 'Salvar rascunho').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('campaign'))
    await flushPromises()

    expect(seen.creates).toEqual([{ name: 'Verão', templateId, audience: { kind: 'recent_customers', days: 90 } }])
    expect(router.currentRoute.value.params.campaignId).toBe(campaignId)
    expect(wrapper.text()).toContain('Rascunho salvo.')
  })

  it('"Enviar campanha" asks to confirm with the count and cost, then sends the count that was confirmed, with a key', async () => {
    const seen = serve()
    const { wrapper, router } = await open('/anuncios/campanhas/nova')
    await field(wrapper, 'Nome da campanha').setValue('Verão')
    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('11 pessoas vão receber.'))

    await button(wrapper, 'Enviar campanha').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    expect(confirmation(wrapper).text().replaceAll(' ', ' ')).toContain('Enviar para 11 pessoas? Custo estimado: R$ 3,52, cobrado pela Meta na conta do WhatsApp da loja. Depois de começar, só dá para cancelar o que ainda não saiu.')
    expect(seen.sends).toHaveLength(0)

    await button(confirmation(wrapper) as unknown as VueWrapper, 'Enviar').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('campaign'))
    await flushPromises()

    expect(seen.creates).toHaveLength(1)
    expect(seen.sends).toHaveLength(1)
    expect(seen.sends[0]?.body).toEqual({ version: 1, expectedRecipients: 11 })
    expect(seen.sends[0]?.key).toBeTruthy()
    expect(wrapper.text()).toContain('Campanha em envio.')
    expect(wrapper.text()).toContain('Enviando: 9 de 11.')
  })

  it('"Voltar" on the confirmation sends nothing', async () => {
    const seen = serve()
    const { wrapper } = await open('/anuncios/campanhas/nova')
    await field(wrapper, 'Nome da campanha').setValue('Verão')
    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await button(wrapper, 'Enviar campanha').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))

    await button(confirmation(wrapper) as unknown as VueWrapper, 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(seen.creates).toHaveLength(0)
    expect(seen.sends).toHaveLength(0)
  })

  it('says nobody can be reached instead of asking to confirm an empty send', async () => {
    const seen = serve({ count: () => preview({ inAudience: 0, skippedRecent: 0, recipients: 0, estimatedCost: { cents: 0, currency: 'BRL' } }) })
    const { wrapper } = await open('/anuncios/campanhas/nova')
    await field(wrapper, 'Nome da campanha').setValue('Verão')
    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)

    await button(wrapper, 'Enviar campanha').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Não há ninguém com aceite para receber esta campanha.')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(seen.sends).toHaveLength(0)
  })

  it('shows the new count of an `audience_changed`, sends nothing, and the next confirmation carries the new count with a new key', async () => {
    const changed = preview({ inAudience: 13, recipients: 10, estimatedCost: { cents: 320, currency: 'BRL' } })
    let counted = preview()
    const seen = serve({
      count: () => counted,
      send: (count) => {
        if (count > 1) return undefined
        counted = changed
        return problem(409, 'audience_changed', 'O número de pessoas mudou.', { audiencePreview: changed })
      },
    })
    const { wrapper, router } = await open('/anuncios/campanhas/nova')
    await field(wrapper, 'Nome da campanha').setValue('Verão')
    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('11 pessoas vão receber.'))
    await button(wrapper, 'Enviar campanha').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    await button(confirmation(wrapper) as unknown as VueWrapper, 'Enviar').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))

    expect(wrapper.text()).toContain('O número de pessoas mudou. Confira e envie de novo.')
    expect(wrapper.text()).toContain('10 pessoas vão receber.')
    expect(router.currentRoute.value.name).toBe('new-campaign')

    // The draft was saved once; the retry updates it and sends the count now on screen.
    await button(wrapper, 'Enviar campanha').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    expect(confirmation(wrapper).text().replaceAll(' ', ' ')).toContain('Enviar para 10 pessoas? Custo estimado: R$ 3,20')
    await button(confirmation(wrapper) as unknown as VueWrapper, 'Enviar').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('campaign'))

    expect(seen.creates).toHaveLength(1)
    expect(seen.sends.map((one) => one.body.expectedRecipients)).toEqual([11, 10])
    expect(seen.sends[1]?.key).not.toBe(seen.sends[0]?.key)
  })

  it('keeps the key and does not save again when the same send is tried again after no answer', async () => {
    const seen = serve({ send: (count) => (count === 1 ? problem(409, 'conflict', 'Em andamento') : undefined) })
    const { wrapper, router } = await open('/anuncios/campanhas/nova')
    await field(wrapper, 'Nome da campanha').setValue('Verão')
    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('11 pessoas vão receber.'))
    await button(wrapper, 'Enviar campanha').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    await button(confirmation(wrapper) as unknown as VueWrapper, 'Enviar').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Esta campanha ainda está sendo enviada. Tente de novo em instantes.'))

    await button(wrapper, 'Enviar campanha').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    await button(confirmation(wrapper) as unknown as VueWrapper, 'Enviar').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('campaign'))

    expect(seen.sends[1]?.key).toBe(seen.sends[0]?.key)
    expect(seen.updates).toHaveLength(0)
  })

  it.each([
    ['template_not_approved', 409, 'Este modelo ainda não foi aprovado pela Meta.'],
    ['campaign_sending', 409, 'Outra campanha está sendo enviada. Espere terminar ou cancele-a.'],
    ['whatsapp_not_connected', 409, 'Conecte o WhatsApp em Configurações › Anúncios.'],
    ['version_conflict', 409, 'Esta campanha mudou. Recarregue e tente de novo.'],
    ['invalid_transition', 409, 'Esta campanha já foi enviada.'],
  ])('words the refusal %s of a send', async (code, status, text) => {
    serve({ send: () => problem(status, code, 'Texto do servidor') })
    const { wrapper } = await open('/anuncios/campanhas/nova')
    await field(wrapper, 'Nome da campanha').setValue('Verão')
    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('11 pessoas vão receber.'))
    await button(wrapper, 'Enviar campanha').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    await button(confirmation(wrapper) as unknown as VueWrapper, 'Enviar').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain(text))

    expect(wrapper.text()).not.toContain('Texto do servidor')
  })

  it('words a not-ready WhatsApp by what is missing', async () => {
    serve({ send: () => problem(409, 'whatsapp_not_ready', 'Texto do servidor') })
    const { wrapper } = await open('/anuncios/campanhas/nova', owner, 'owner', account({ billingReady: false }))
    await field(wrapper, 'Nome da campanha').setValue('Verão')
    await radio(wrapper, 'Kits de verão').setValue(true)
    await radio(wrapper, 'Todos que aceitaram').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('11 pessoas vão receber.'))
    await button(wrapper, 'Enviar campanha').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    await button(confirmation(wrapper) as unknown as VueWrapper, 'Enviar').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Falta cadastrar a forma de pagamento na conta do WhatsApp na Meta.'))
  })

  it('is the Dono\'s and the Admin\'s: the Funcionário is sent away from the address', async () => {
    serve()
    const { router } = await open('/anuncios/campanhas/nova', staff, 'staff')

    expect(router.currentRoute.value.name).not.toBe('new-campaign')
  })

  it('is open to the Admin', async () => {
    serve()
    const { wrapper } = await open('/anuncios/campanhas/nova', admin, 'admin')

    expect(wrapper.get('h1').text()).toBe('Nova campanha')
  })
})

describe('the page of a draft', () => {
  it('fills the form with the draft and its count, and saves a change with the version it read', async () => {
    const seen = serve({ current: campaign({ version: 4 }) })
    const { wrapper } = await open(`/anuncios/campanhas/${campaignId}`)

    expect(wrapper.get('h1').text()).toBe('Verão')
    expect(wrapper.text()).toContain('Rascunho')
    expect((field(wrapper, 'Nome da campanha').element as HTMLInputElement).value).toBe('Verão')
    expect(wrapper.text()).toContain('11 pessoas vão receber.')

    await field(wrapper, 'Nome da campanha').setValue('Verão 2')
    await button(wrapper, 'Salvar rascunho').trigger('click')
    await flushPromises()

    expect(seen.updates).toEqual([{ name: 'Verão 2', templateId, audience: { kind: 'recent_customers', days: 90 }, version: 4 }])
    expect(wrapper.text()).toContain('Rascunho salvo.')
  })

  it('"Excluir rascunho" asks first, deletes and goes back to the list with its line', async () => {
    const seen = serve()
    const { wrapper, router } = await open(`/anuncios/campanhas/${campaignId}`)

    await button(wrapper, 'Excluir rascunho').trigger('click')
    expect(confirmation(wrapper).text()).toContain('Excluir este rascunho?')
    await button(confirmation(wrapper) as unknown as VueWrapper, 'Excluir').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('campaigns'))
    await flushPromises()

    expect(seen.deletes).toBe(1)
    expect(wrapper.text()).toContain('Rascunho excluído.')
  })

  it('shows the Funcionário the draft without the form or buttons', async () => {
    serve()
    const { wrapper } = await open(`/anuncios/campanhas/${campaignId}`, staff, 'staff')

    expect(wrapper.get('h1').text()).toBe('Verão')
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.findAll('button').map((one) => one.text())).not.toContain('Excluir rascunho')
    expect(wrapper.text()).toContain('11 pessoas vão receber.')
  })

  it('says a campaign that is not the store\'s does not exist', async () => {
    serve()
    server.use(http.get(`*/api/v1/admin/campaigns/${campaignId}`, () => problem(404, 'not_found', 'Não encontrado')))
    const { wrapper } = await open(`/anuncios/campanhas/${campaignId}`)

    expect(wrapper.text()).toContain('Esta campanha não existe.')
  })
})

describe('the page of a campaign that started', () => {
  const sending = (over: Partial<Campaign> = {}) => campaign({ status: 'sending', preview: undefined, results, startedAt: '2026-12-04T13:00:00Z', version: 2, ...over })

  it('says how far it is, shows the counts as they came and never a person', async () => {
    serve({ current: sending() })
    const { wrapper } = await open(`/anuncios/campanhas/${campaignId}`)
    const text = wrapper.text().replaceAll(' ', ' ')

    expect(text).toContain('Enviando: 9 de 11.')
    const counts = Object.fromEntries(wrapper.findAll('.counts > div').map((one) => [one.get('dt').text(), one.get('dd').text()]))
    expect(counts).toEqual({ Pessoas: '11', Enviadas: '9', Entregues: '8', Lidas: '5', Falharam: '1', 'Não enviadas': '0', 'Pediram para parar': '1' })
    expect(text).toContain('Só conta quem deixa a confirmação de leitura ligada.')
    expect(text).toContain('Canceladas antes da vez, ou a pessoa pediu para parar antes.')
    expect(text).toContain('Responderam Parar até 7 dias depois de receber esta campanha.')
    expect(text).toContain('Ficaram de fora: 1 receberam outra campanha nos últimos 7 dias · 2 sem primeiro nome')
    expect(text).toContain('Custo estimado: R$ 2,56')
    expect(text).toContain('Mensagens entregues × R$ 0,32. O valor certo está na cobrança da Meta.')
    expect(text).toContain('Por que falharam')
    expect(text).toContain('Não têm WhatsApp: 1')
    expect(text).not.toContain('Desligaram as ofertas')
    expect(text).toContain('Atualizado às 11:30.')
    expect(text).not.toMatch(/\(\d{2}\) 9\d{4}|5592\d{8}/)
  })

  it('says it waits for the 9h window or for Meta\'s daily limit', async () => {
    serve({ current: sending({ nextSendAt: '2026-12-05T13:00:00Z', waitReason: 'window' }) })
    const first = await open(`/anuncios/campanhas/${campaignId}`)
    expect(first.wrapper.text()).toContain('As mensagens saem entre 9h e 20h. Continua às 9h.')
    first.wrapper.unmount()
    closeApps()

    serve({ current: sending({ nextSendAt: '2026-12-05T21:30:00Z', waitReason: 'daily_limit' }) })
    const second = await open(`/anuncios/campanhas/${campaignId}`)
    expect(second.wrapper.text()).toContain('Limite diário da Meta atingido. Continua 05/12/2026 às 17:30.')
  })

  it('trusts the reason: a daily limit that ends at 9h is still the daily limit, and no reason says only when', async () => {
    serve({ current: sending({ nextSendAt: '2026-12-05T13:00:00Z', waitReason: 'daily_limit' }) })
    const first = await open(`/anuncios/campanhas/${campaignId}`)
    expect(first.wrapper.text()).toContain('Limite diário da Meta atingido. Continua 05/12/2026 às 09:00.')
    first.wrapper.unmount()
    closeApps()

    serve({ current: sending({ nextSendAt: '2026-12-05T13:00:00Z' }) })
    const second = await open(`/anuncios/campanhas/${campaignId}`)
    expect(second.wrapper.text()).toContain('Continua 05/12/2026 às 09:00.')
    expect(second.wrapper.text()).not.toContain('Limite diário')
    expect(second.wrapper.text()).not.toContain('entre 9h e 20h. Continua')
  })

  it('shows the server\'s `sentSoFar` as the progress, and falls back to the people past their turn without it', async () => {
    serve({ current: sending({ sentSoFar: 5 }) })
    const first = await open(`/anuncios/campanhas/${campaignId}`)
    expect(first.wrapper.text()).toContain('Enviando: 5 de 11.')
    first.wrapper.unmount()
    closeApps()

    serve({ current: sending() })
    const second = await open(`/anuncios/campanhas/${campaignId}`)
    expect(second.wrapper.text()).toContain('Enviando: 9 de 11.')
  })

  it.each([
    ['whatsapp_reconnect', 'O envio parou: a Meta pediu para conectar o WhatsApp de novo.'],
    ['billing', 'O envio parou: falta a forma de pagamento na Meta.'],
    ['template_paused', 'O envio parou: o modelo foi pausado pela Meta.'],
  ] as const)('says why it stopped (%s) and that it goes on by itself', async (issue, text) => {
    serve({ current: sending({ issue }) })
    const { wrapper } = await open(`/anuncios/campanhas/${campaignId}`)

    expect(wrapper.text()).toContain(text)
    expect(wrapper.text()).toContain('Continua sozinho quando for resolvido.')
  })

  it('"Cancelar envio" asks first, cancels with the version and says so', async () => {
    const seen = serve({ current: sending() })
    const { wrapper } = await open(`/anuncios/campanhas/${campaignId}`)

    await button(wrapper, 'Cancelar envio').trigger('click')
    expect(confirmation(wrapper).text()).toContain('Cancelar o envio? Quem ainda não recebeu não recebe mais. O que já saiu não volta.')
    await button(confirmation(wrapper) as unknown as VueWrapper, 'Cancelar envio').trigger('click')
    await flushPromises()

    expect(seen.cancels).toEqual([{ version: 2 }])
    expect(wrapper.text()).toContain('Envio cancelado.')
    expect(wrapper.text()).toContain('Cancelada em 04/12/2026 por Ana Souza.')
    expect(wrapper.findAll('button').map((one) => one.text())).not.toContain('Cancelar envio')
  })

  it('shows the Funcionário the progress with no button', async () => {
    serve({ current: sending() })
    const { wrapper } = await open(`/anuncios/campanhas/${campaignId}`, staff, 'staff')

    expect(wrapper.text()).toContain('Enviando: 9 de 11.')
    expect(wrapper.findAll('button').map((one) => one.text())).not.toContain('Cancelar envio')
  })

  it('says when it was sent, and why a system cancel happened', async () => {
    serve({ current: campaign({ status: 'sent', preview: undefined, results: { ...results, waiting: 0 }, startedAt: '2026-12-02T13:00:00Z', finishedAt: '2026-12-02T18:00:00Z' }) })
    const first = await open(`/anuncios/campanhas/${campaignId}`)
    expect(first.wrapper.text()).toContain('Enviada em 02/12/2026.')
    first.wrapper.unmount()
    closeApps()

    serve({ current: campaign({ status: 'cancelled', preview: undefined, results, cancelReason: 'whatsapp_disconnected', finishedAt: '2026-12-02T18:00:00Z' }) })
    const second = await open(`/anuncios/campanhas/${campaignId}`)
    expect(second.wrapper.text()).toContain('Cancelada: o WhatsApp foi desconectado.')
    second.wrapper.unmount()
    closeApps()

    serve({ current: campaign({ status: 'cancelled', preview: undefined, results, cancelReason: 'template_disabled', finishedAt: '2026-12-02T18:00:00Z' }) })
    const third = await open(`/anuncios/campanhas/${campaignId}`)
    expect(third.wrapper.text()).toContain('Cancelada: a Meta desativou o modelo.')
    third.wrapper.unmount()
    closeApps()

    serve({ current: campaign({ status: 'cancelled', preview: undefined, results, cancelReason: 'stalled', finishedAt: '2026-12-02T18:00:00Z' }) })
    const fourth = await open(`/anuncios/campanhas/${campaignId}`)
    expect(fourth.wrapper.text()).toContain('Cancelada automaticamente: a campanha ficou parada por mais de 30 dias.')
  })

  it('shows the template as Maria reads it and who receives', async () => {
    serve({ current: sending() })
    const { wrapper } = await open(`/anuncios/campanhas/${campaignId}`)

    expect(wrapper.text()).toContain('Clientes com pedido nos últimos 90 dias')
    expect(wrapper.text()).toContain('Oi, Maria! Chegaram os kits de verão.')
  })
})
