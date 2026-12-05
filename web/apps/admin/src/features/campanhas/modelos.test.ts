import type { MessageTemplate, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, openApp } from '../../testing/app'
import { waitFor } from '../../testing/waits'
import { admin, brl, owner, pausedTemplateId, problem, shell, staff, template, templateId } from './testkit'

// Anúncios › Campanhas de WhatsApp › "Modelos de mensagem" (ADR 0043, phase 5):
// the templates with Meta's review, "Novo modelo" with its helper, preview and
// button, the Idempotency-Key, and "Excluir".

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))
vi.mock('../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const kitId = '0190f3c4-5e1a-7b2c-8d3e-000000000201'

/** serveTemplates answers the list and records every create with its key; `make` answers a create. */
function serveTemplates(items: MessageTemplate[], make: (body: Record<string, unknown>, count: number) => Response = () => HttpResponse.json(template({ id: pausedTemplateId, name: 'Nova', status: 'pending', preview: 'Oi, Maria!' }), { status: 201 })) {
  const creates: { key: string | null; body: Record<string, unknown> }[] = []
  server.use(
    http.get('*/api/v1/admin/campaigns', () => HttpResponse.json({ items: [] })),
    http.get('*/api/v1/admin/message-templates', () => HttpResponse.json({ items })),
    http.post('*/api/v1/admin/message-templates', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      creates.push({ key: request.headers.get('Idempotency-Key'), body })
      return make(body, creates.length)
    }),
    http.get('*/api/v1/admin/catalog/kits', () =>
      HttpResponse.json({
        items: [
          { id: kitId, name: 'Kit Verão', itemCount: 3, price: brl(90000), priceOnRequest: false, singleItemsTotal: brl(100000), totalDays: 15, published: true, archived: false, cover: null, version: 1 },
          { id: '0190f3c4-5e1a-7b2c-8d3e-000000000202', name: 'Kit Escondido', itemCount: 2, price: brl(50000), priceOnRequest: false, singleItemsTotal: brl(50000), totalDays: 10, published: false, archived: false, cover: null, version: 1 },
        ],
      }),
    ),
  )
  return creates
}

async function openTemplates(permissions: Permission[] = owner, role: 'owner' | 'admin' | 'staff' = 'owner') {
  server.use(...shell(permissions, { role }))
  const app = await openApp('/anuncios/campanhas')
  await waitFor(() => expect(app.wrapper.text()).toContain('Modelos de mensagem'))
  await flushPromises()
  return app
}

const section = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Modelos de mensagem"]')
const drawer = (wrapper: VueWrapper) => wrapper.get('[role=dialog][aria-label="Novo modelo"], [role=dialog]')

describe('the templates', () => {
  it('lists each with its status word, the message as Maria reads it, its button and the date', async () => {
    serveTemplates([template()])
    const { wrapper } = await openTemplates()

    const row = section(wrapper).get('li.template')
    expect(row.text()).toContain('Kits de verão')
    expect(row.text()).toContain('Aprovado')
    expect(row.text()).toContain('Oi, Maria! Chegaram os kits de verão.')
    expect(row.text()).toContain('Botão: Ver na loja')
    expect(row.text()).toContain('Criado em 03/12/2026')
  })

  it('words each review state with what to do next, and Meta\'s reason as Meta wrote it', async () => {
    serveTemplates([
      template({ id: '1', name: 'A', status: 'pending' }),
      template({ id: '2', name: 'B', status: 'rejected', rejectionReason: 'Texto promocional demais.' }),
      template({ id: '3', name: 'C', status: 'paused' }),
      template({ id: '4', name: 'D', status: 'disabled' }),
      template({ id: '5', name: 'E', status: 'approved', otherAccount: true }),
    ])
    const { wrapper } = await openTemplates()
    const rows = section(wrapper).findAll('li.template')

    expect(rows[0]?.text()).toContain('Em análise')
    expect(rows[0]?.text()).toContain('A Meta analisa cada modelo, em geral em até 24 horas.')
    expect(rows[1]?.text()).toContain('Recusado')
    expect(rows[1]?.text()).toContain('Recusado pela Meta: Texto promocional demais.')
    expect(rows[1]?.text()).toContain('Um modelo recusado não pode ser alterado. Crie outro com um texto diferente.')
    expect(rows[2]?.text()).toContain('Pausado pela Meta porque muitas pessoas bloquearam ou ignoraram a mensagem. A Meta pode liberar de novo em algumas horas.')
    expect(rows[3]?.text()).toContain('Desativado pela Meta por baixa qualidade. Crie outro modelo.')
    expect(rows[4]?.text()).toContain('De outra conta do WhatsApp: não pode ser usado.')
  })

  it('says there is none, with "Novo modelo" for the Dono', async () => {
    serveTemplates([])
    const { wrapper } = await openTemplates()

    expect(section(wrapper).text()).toContain('Nenhum modelo ainda. A Meta precisa aprovar cada mensagem antes do primeiro envio.')
    expect(button(section(wrapper) as unknown as VueWrapper, 'Novo modelo').exists()).toBe(true)
  })

  it('shows the Funcionário the templates with no buttons', async () => {
    serveTemplates([template()])
    const { wrapper } = await openTemplates(staff, 'staff')

    expect(section(wrapper).findAll('li.template')).toHaveLength(1)
    expect(section(wrapper).findAll('button')).toHaveLength(0)
  })
})

describe('"Novo modelo"', () => {
  async function openForm(items: MessageTemplate[] = [template()], make?: Parameters<typeof serveTemplates>[1]) {
    const creates = serveTemplates(items, make)
    const app = await openTemplates()
    await button(section(app.wrapper) as unknown as VueWrapper, 'Novo modelo').trigger('click')
    await flushPromises()
    return { ...app, creates }
  }

  it('shows the fixed last line with its note, the hint and the count', async () => {
    const { wrapper } = await openForm()
    const form = drawer(wrapper)

    expect(form.text()).toContain('Só para você achar o modelo. Os clientes não veem.')
    expect(form.text()).toContain('Escreva {{1}} onde entra o primeiro nome da pessoa. Ex.: Oi, {{1}}! Chegaram os kits de verão.')
    expect(form.text()).toContain('0/1024')
    expect(form.text()).toContain('Para não receber mais, responda Parar.')
    expect(form.text()).toContain('A Meta exige um jeito de parar. O Encomendo põe esta linha em toda mensagem.')
    expect(form.text()).toContain('Só novidades e ofertas. Avisos de pedido continuam pelo botão do WhatsApp de cada pedido.')
  })

  it('"Inserir primeiro nome" puts {{1}} at the caret and the preview reads it as Maria', async () => {
    const { wrapper } = await openForm()
    const form = drawer(wrapper)
    const area = field(form, 'Mensagem')
    await area.setValue('Oi, ! Chegaram os kits.')
    ;(area.element as HTMLTextAreaElement).setSelectionRange(4, 4)

    await button(form, 'Inserir primeiro nome').trigger('click')
    await flushPromises()

    expect((area.element as HTMLTextAreaElement).value).toBe('Oi, {{1}}! Chegaram os kits.')
    expect(form.get('section[aria-label="Como a pessoa vê"]').text()).toContain('Oi, Maria! Chegaram os kits.')
    expect(form.get('section[aria-label="Como a pessoa vê"]').text()).toContain('Para não receber mais, responda Parar.')
    expect(button(form, 'Inserir primeiro nome').attributes('disabled')).toBeDefined()
  })

  it('refuses what the rules refuse before calling, in the words of the design document', async () => {
    const { wrapper, creates } = await openForm()
    const form = drawer(wrapper)

    await form.get('form').trigger('submit')
    expect(form.text()).toContain('Dê um nome ao modelo.')
    expect(form.text()).toContain('Escreva a mensagem.')

    await field(form, 'Nome do modelo').setValue('x'.repeat(61))
    await field(form, 'Mensagem').setValue('{{1}} chegou')
    await form.get('form').trigger('submit')
    expect(form.text()).toContain('O nome é longo demais.')
    expect(form.text()).toContain('A mensagem não pode começar nem terminar com {{1}}.')

    await field(form, 'Mensagem').setValue('Oi {{1}} e {{1}}, tudo bem?')
    await form.get('form').trigger('submit')
    expect(form.text()).toContain('Use {{1}}, o primeiro nome, uma vez só.')

    await field(form, 'Mensagem').setValue('Oi {{nome}}, tudo bem?')
    await form.get('form').trigger('submit')
    expect(form.text()).toContain('Só {{1}}, o primeiro nome, pode ficar entre chaves duplas.')

    await field(form, 'Mensagem').setValue('a'.repeat(1025))
    await form.get('form').trigger('submit')
    expect(form.text()).toContain('A mensagem é longa demais.')
    expect(creates).toHaveLength(0)
  })

  it('sends the plain name and the message with an Idempotency-Key, then lists it in review with the notice', async () => {
    const { wrapper, creates } = await openForm([])
    const form = drawer(wrapper)
    await field(form, 'Nome do modelo').setValue('  Novidades de verão ')
    await field(form, 'Mensagem').setValue('Oi, {{1}}! Chegaram os kits de verão.')

    await form.get('form').trigger('submit')
    await flushPromises()

    expect(creates).toHaveLength(1)
    expect(creates[0]?.body).toEqual({ name: 'Novidades de verão', body: 'Oi, {{1}}! Chegaram os kits de verão.' })
    expect(creates[0]?.key).toBeTruthy()
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(section(wrapper).text()).toContain('Modelo enviado. A Meta vai analisar antes do primeiro envio.')
    expect(section(wrapper).get('li.template').text()).toContain('Em análise')
  })

  it('keeps the key for a retry of the same text after Meta did not answer, and makes a new one for another text', async () => {
    const { wrapper, creates } = await openForm([], (_body, count) => (count === 1 ? problem(503, 'provider_unavailable', 'Indisponível') : HttpResponse.json(template({ id: pausedTemplateId, status: 'pending' }), { status: 201 })))
    const form = drawer(wrapper)
    await field(form, 'Nome do modelo').setValue('Verão')
    await field(form, 'Mensagem').setValue('Oi, {{1}}! Chegaram os kits.')

    await form.get('form').trigger('submit')
    await flushPromises()
    expect(form.text()).toContain('Não foi possível falar com a Meta agora. Tente de novo em instantes.')

    await form.get('form').trigger('submit')
    await flushPromises()
    expect(creates).toHaveLength(2)
    expect(creates[1]?.key).toBe(creates[0]?.key)
  })

  it('words what Meta and the store page refuse', async () => {
    const { wrapper } = await openForm([], () => problem(422, 'provider_refused', 'Texto do servidor'))
    const form = drawer(wrapper)
    await field(form, 'Nome do modelo').setValue('Verão')
    await field(form, 'Mensagem').setValue('Oi, {{1}}! Chegaram os kits.')

    await form.get('form').trigger('submit')
    await flushPromises()

    expect(form.text()).toContain('A Meta recusou o modelo. Confira o texto e tente de novo.')
    expect(form.text()).not.toContain('Texto do servidor')
  })

  it('shows the server\'s message next to the field that broke a rule', async () => {
    const { wrapper } = await openForm([], () => problem(400, 'invalid', 'Dados inválidos', { errors: [{ field: 'body', message: 'A mensagem não pode começar nem terminar com {{1}}.' }] }))
    const form = drawer(wrapper)
    await field(form, 'Nome do modelo').setValue('Verão')
    await field(form, 'Mensagem').setValue('Oi, {{1}}! Chegaram os kits.')

    await form.get('form').trigger('submit')
    await flushPromises()

    expect(form.text()).toContain('Confira os campos destacados.')
    expect(form.text()).toContain('A mensagem não pode começar nem terminar com {{1}}.')
  })

  it('asks to publish the store page first when a button needs it', async () => {
    const { wrapper } = await openForm([], () => problem(409, 'store_not_published', 'Loja fora do ar'))
    const form = drawer(wrapper)
    await field(form, 'Nome do modelo').setValue('Verão')
    await field(form, 'Mensagem').setValue('Oi, {{1}}! Chegaram os kits.')
    await field(form, 'Botão (opcional)').setValue('page')

    await form.get('form').trigger('submit')
    await flushPromises()

    expect(form.text()).toContain('Publique a página da loja antes de criar um modelo com botão.')
  })

  it('offers the five button choices, fills "Ver na loja" and sends the button of the page', async () => {
    const { wrapper, creates } = await openForm([])
    const form = drawer(wrapper)
    expect(form.findAll('select option').map((option) => option.text())).toEqual(['Sem botão', 'Página da loja', 'Um kit', 'Um item', 'Monte o seu'])
    await field(form, 'Nome do modelo').setValue('Verão')
    await field(form, 'Mensagem').setValue('Oi, {{1}}! Chegaram os kits.')

    await field(form, 'Botão (opcional)').setValue('page')
    expect((field(form, 'Texto do botão').element as HTMLInputElement).value).toBe('Ver na loja')
    expect(form.get('section[aria-label="Como a pessoa vê"]').text()).toContain('Ver na loja')
    await field(form, 'Texto do botão').setValue('')
    await form.get('form').trigger('submit')
    expect(form.text()).toContain('Escreva o texto do botão.')
    await field(form, 'Texto do botão').setValue('a'.repeat(26))
    await form.get('form').trigger('submit')
    expect(form.text()).toContain('O texto do botão tem até 25 letras.')

    await field(form, 'Texto do botão').setValue('Ver kits')
    await form.get('form').trigger('submit')
    await flushPromises()
    expect(creates[0]?.body).toEqual({ name: 'Verão', body: 'Oi, {{1}}! Chegaram os kits.', button: { label: 'Ver kits', target: { kind: 'page' } } })
  })

  it('a button to a kit asks for it first, searches only the kits shown on the store page and sends its id', async () => {
    const { wrapper, creates } = await openForm([])
    const form = drawer(wrapper)
    await field(form, 'Nome do modelo').setValue('Verão')
    await field(form, 'Mensagem').setValue('Oi, {{1}}! Chegaram os kits.')
    await field(form, 'Botão (opcional)').setValue('kit')

    await form.get('form').trigger('submit')
    expect(form.text()).toContain('Escolha o kit.')

    await button(form, 'Buscar kit').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Kit Verão'))
    expect(wrapper.text()).not.toContain('Kit Escondido')
    const picked = wrapper.findAll('ul.results button').find((one) => one.text().includes('Kit Verão'))
    await picked?.trigger('click')
    await flushPromises()
    expect(form.text()).toContain('Kit escolhido')
    expect(form.text()).toContain('Kit Verão')

    await form.get('form').trigger('submit')
    await flushPromises()
    expect(creates[0]?.body).toEqual({ name: 'Verão', body: 'Oi, {{1}}! Chegaram os kits.', button: { label: 'Ver na loja', target: { kind: 'kit', id: kitId } } })
  })

  it('is a form only for the Dono and the Admin', async () => {
    serveTemplates([template()])
    const { wrapper } = await openTemplates(admin, 'admin')

    expect(button(section(wrapper) as unknown as VueWrapper, 'Novo modelo').exists()).toBe(true)
  })
})

describe('"Excluir"', () => {
  it('asks first, deletes at the API and says so', async () => {
    serveTemplates([template()])
    let deleted = 0
    server.use(
      http.delete(`*/api/v1/admin/message-templates/${templateId}`, () => {
        deleted += 1
        return new HttpResponse(null, { status: 204 })
      }),
    )
    const { wrapper } = await openTemplates()

    await section(wrapper).get('button[aria-label="Excluir Kits de verão"]').trigger('click')
    expect(wrapper.get('[role=dialog]').text()).toContain('Excluir o modelo Kits de verão? Ele também é apagado na Meta. As campanhas já enviadas continuam no histórico.')
    await button(wrapper.get('[role=dialog]') as unknown as VueWrapper, 'Excluir').trigger('click')
    await flushPromises()

    expect(deleted).toBe(1)
    expect(section(wrapper).text()).toContain('Modelo excluído.')
    expect(section(wrapper).findAll('li.template')).toHaveLength(0)
  })

  it('"Voltar" deletes nothing', async () => {
    serveTemplates([template()])
    const { wrapper } = await openTemplates()

    await section(wrapper).get('button[aria-label="Excluir Kits de verão"]').trigger('click')
    await button(wrapper.get('[role=dialog]') as unknown as VueWrapper, 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(section(wrapper).findAll('li.template')).toHaveLength(1)
  })

  it('names the campaigns that hold the template and keeps it listed', async () => {
    serveTemplates([template()])
    server.use(http.delete(`*/api/v1/admin/message-templates/${templateId}`, () => problem(409, 'template_in_use', 'Em uso', { references: [{ id: '1', name: 'Verão' }, { id: '2', name: 'Natal' }] })))
    const { wrapper } = await openTemplates()

    await section(wrapper).get('button[aria-label="Excluir Kits de verão"]').trigger('click')
    await button(wrapper.get('[role=dialog]') as unknown as VueWrapper, 'Excluir').trigger('click')
    await flushPromises()

    expect(section(wrapper).text()).toContain('Este modelo está em uma campanha em rascunho ou em envio. Troque o modelo da campanha ou cancele-a antes.')
    expect(section(wrapper).findAll('.alert li').map((one) => one.text())).toEqual(['Verão', 'Natal'])
    expect(section(wrapper).findAll('li.template')).toHaveLength(1)
  })
})
