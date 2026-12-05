import type { Lead, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, link, openApp } from '../../testing/app'
import { waitFor } from '../../testing/waits'
import { admin, customerOfLead, erased, lead, leadId, orderOfLead, owner, problem, shell, staff, viewer, whatsappUrl } from './testkit'

// Interessados, the page of one (ADR 0043, phase 3): the data and the history,
// "Chamar no WhatsApp" and what follows it, "Mudar status", "Corrigir dados",
// "Adicionar observação", "Apagar dados", "Criar pedido", the erased state, and
// what each role sees.

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)
beforeEach(() => {
  vi.spyOn(window, 'open').mockReturnValue(null)
})

const by = { id: 'u1', name: 'Marta Dias' }

interface Seen {
  path: string
  body: unknown
}

/** serveLead answers the page's read, and every action with what `answer` makes of it; each call is recorded. */
function serveLead(read: Lead | Response, answer: (path: string, body: unknown) => Lead | Response = () => lead()): Seen[] {
  const seen: Seen[] = []
  const act = (path: string) => async ({ request }: { request: Request }) => {
    const body: unknown = await request.json()
    seen.push({ path, body })
    const made = answer(path, body)
    return made instanceof Response ? made : HttpResponse.json(made)
  }
  server.use(
    http.get(`*/api/v1/admin/leads/${leadId}`, () => (read instanceof Response ? read : HttpResponse.json(read))),
    http.put(`*/api/v1/admin/leads/${leadId}`, act('correct')),
    http.post(`*/api/v1/admin/leads/${leadId}/status`, act('status')),
    http.post(`*/api/v1/admin/leads/${leadId}/notes`, act('note')),
    http.post(`*/api/v1/admin/leads/${leadId}/anonymize`, act('anonymize')),
  )
  return seen
}

async function openLead(permissions: Permission[] = owner, role: 'owner' | 'admin' | 'staff' | 'viewer' = 'owner') {
  server.use(...shell(permissions, role))
  const app = await openApp(`/interessados/${leadId}`)
  await waitFor(() => expect(app.wrapper.find('h1').text()).not.toBe('Interessado'))
  await flushPromises()
  return app
}

/** at is the `index`th of a list, and fails the test when there is none. */
function at<T>(list: readonly T[], index: number): T {
  const found = list[index]
  if (found === undefined) throw new Error(`nothing at ${index}`)
  return found
}

const menuButtons = (wrapper: VueWrapper) => wrapper.findAll('.enc-action-menu__panel button').map((each) => each.text())

async function openMenu(wrapper: VueWrapper, label: string) {
  await button(wrapper, label).trigger('click')
  return wrapper
}

describe('the data and the history', () => {
  it('shows the name, status, WhatsApp, e-mail and origin, and when the data will be erased', async () => {
    serveLead(lead())
    const { wrapper } = await openLead()

    const header = wrapper.get('.enc-page-header')
    expect(header.get('h1').text()).toBe('Ana Souza')
    expect(header.get('[data-status]').text()).toBe('Novo')
    expect(header.text()).toContain('(92) 99123-4567')
    expect(header.text()).toContain('ana@example.com')
    expect(header.text()).toContain('Formulário do anúncio Banco Scrambler')
    expect(wrapper.text()).toContain('Sem pedido, os dados são apagados em 04/12/2027.')
  })

  it('keeps the actions in the header, and the facts, then the history on their own sheets below', async () => {
    serveLead(lead())
    const { wrapper } = await openLead()

    expect(wrapper.get('.enc-page-header').findAll('button').map((each) => each.text())).toContain('Chamar no WhatsApp')
    const sheets = wrapper.get('.sheets').element
    expect(sheets.querySelector('.facts.sheet')?.textContent).toContain('Sem pedido, os dados são apagados em 04/12/2027.')
    expect(sheets.querySelector('section.history h2')?.textContent?.trim()).toBe('Histórico')
    const facts = sheets.querySelector('.facts') as Node
    const history = sheets.querySelector('section.history') as Node
    expect(facts.compareDocumentPosition(history)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
  })

  it('lists the form with its answers and the opt-in answer, newest first', async () => {
    serveLead(
      lead({
        entries: [
          { kind: 'status', at: '2026-12-05T09:00:00Z', by, from: 'new', to: 'talking' },
          { kind: 'form', at: '2026-12-04T15:00:00Z', ad: { id: 'a1', name: 'Banco Scrambler' }, answers: [{ key: 'q', label: 'Qual a sua moto?', value: 'Scrambler 400' }], optIn: false },
        ],
      }),
    )
    const { wrapper } = await openLead()

    const items = wrapper.findAll('section.history > ol > li')
    expect(items.map((item) => item.get('.line').text())).toEqual(['Marta Dias mudou para Em conversa', 'Preencheu o formulário do anúncio Banco Scrambler'])
    expect(at(items, 1).text()).toContain('Qual a sua moto?: Scrambler 400')
    expect(at(items, 1).text()).toContain('Quer receber novidades pelo WhatsApp: Não')
    expect(at(items, 1).text()).toContain('04/12/2026')
  })

  it('words every kind of event', async () => {
    serveLead(
      lead({
        entries: [
          { kind: 'anonymized', at: '2026-12-09T09:00:00Z' },
          { kind: 'edited', at: '2026-12-08T09:00:00Z', by },
          { kind: 'note', at: '2026-12-07T09:00:00Z', by, text: 'Pediu orçamento do banco.' },
          { kind: 'status', at: '2026-12-06T09:00:00Z', by: undefined, from: 'lost', to: 'new' },
          { kind: 'status', at: '2026-12-05T09:00:00Z', by, from: 'talking', to: 'converted', order: { orderId: orderOfLead, orderNumber: 'P-0231' } },
          { kind: 'created', at: '2026-12-04T09:00:00Z', by },
          { kind: 'form', at: '2026-12-03T09:00:00Z' },
        ],
      }),
    )
    const { wrapper } = await openLead()

    expect(wrapper.findAll('section.history .line').map((each) => each.text())).toEqual([
      'Os dados foram apagados',
      'Marta Dias corrigiu os dados',
      'Marta Dias: Pediu orçamento do banco.',
      'Voltou para Novo: preencheu o formulário de novo',
      'Virou pedido P-0231',
      'Marta Dias cadastrou o interessado',
      'Preencheu um formulário da Meta',
    ])
    expect(link(wrapper, 'Virou pedido P-0231').attributes('href')).toBe(`/pedidos/${orderOfLead}`)
  })

  it('says the history is cut at the newest 100 events', async () => {
    serveLead(lead({ entriesTruncated: true }))
    const { wrapper } = await openLead()

    expect(wrapper.text()).toContain('Mostrando os 100 eventos mais recentes.')
  })

  it('says "Já é cliente: {nome}" and opens the customer, and links the order of "Virou pedido"', async () => {
    serveLead(lead({ status: 'converted', customer: { id: customerOfLead, name: 'Ana Souza Ltda' }, order: { orderId: orderOfLead, orderNumber: 'P-0231' }, anonymizesOn: undefined }))
    const { wrapper } = await openLead()

    expect(wrapper.text()).toContain('Já é cliente: Ana Souza Ltda')
    expect(link(wrapper, 'Ana Souza Ltda').attributes('href')).toBe(`/clientes/${customerOfLead}`)
    expect(wrapper.text()).not.toContain('Sem pedido, os dados são apagados')
    expect(link(wrapper, 'Virou pedido P-0231').attributes('href')).toBe(`/pedidos/${orderOfLead}`)
  })

  it('says a wrong address is not found, with a way back', async () => {
    serveLead(problem(404, 'not_found', 'Não encontrado'))
    server.use(...shell(owner))
    const { wrapper } = await openApp(`/interessados/${leadId}`)
    await waitFor(() => expect(wrapper.text()).toContain('Interessado não encontrado.'))

    expect(link(wrapper, 'Voltar para Interessados').attributes('href')).toBe('/interessados')
  })

  it('says it could not read and tries again', async () => {
    serveLead(problem(503, 'unavailable', 'Indisponível'))
    server.use(...shell(owner))
    const { wrapper } = await openApp(`/interessados/${leadId}`)
    await waitFor(() => expect(wrapper.text()).toContain('O servidor não respondeu. Tente de novo em instantes.'))

    serveLead(lead())
    await button(wrapper, 'Tentar de novo').trigger('click')
    await waitFor(() => expect(wrapper.get('h1').text()).toBe('Ana Souza'))
  })
})

describe('"Chamar no WhatsApp"', () => {
  it('opens the link the server made, changes nothing and asks "Já falou com a pessoa?" for a Novo', async () => {
    const seen = serveLead(lead())
    const { wrapper } = await openLead()

    await button(wrapper, 'Chamar no WhatsApp').trigger('click')

    expect(window.open).toHaveBeenCalledWith(whatsappUrl, '_blank', 'noopener')
    expect(seen).toEqual([])
    expect(wrapper.get('.enc-page-header [data-status]').text()).toBe('Novo')
    expect(wrapper.text()).toContain('Já falou com a pessoa?')
  })

  it('"Marcar como Em conversa" moves it with the version it read', async () => {
    const seen = serveLead(lead(), () => lead({ status: 'talking', version: 3 }))
    const { wrapper } = await openLead()
    await button(wrapper, 'Chamar no WhatsApp').trigger('click')

    await button(wrapper, 'Marcar como Em conversa').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ path: 'status', body: { status: 'talking', version: 2 } }])
    expect(wrapper.get('.enc-page-header [data-status]').text()).toBe('Em conversa')
    expect(wrapper.get('[role=status]').text()).toBe('Status alterado.')
    expect(wrapper.text()).not.toContain('Já falou com a pessoa?')
  })

  it('does not ask for one that is already in conversation', async () => {
    serveLead(lead({ status: 'talking' }))
    const { wrapper } = await openLead()

    await button(wrapper, 'Chamar no WhatsApp').trigger('click')

    expect(window.open).toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('Já falou com a pessoa?')
  })
})

describe('"Mudar status"', () => {
  it.each([
    ['new', ['Em conversa', 'Virou pedido', 'Perdido']],
    ['talking', ['Virou pedido', 'Perdido']],
    ['lost', ['Em conversa']],
  ] as const)('from %s offers only %j', async (status, moves) => {
    serveLead(lead({ status }))
    const { wrapper } = await openLead()

    await openMenu(wrapper, 'Mudar status')

    expect(menuButtons(wrapper)).toEqual(moves)
  })

  it('has no moves for one that became an order', async () => {
    serveLead(lead({ status: 'converted' }))
    const { wrapper } = await openLead()

    expect(wrapper.findAll('button').map((each) => each.text())).not.toContain('Mudar status')
    expect(wrapper.findAll('button').map((each) => each.text())).not.toContain('Criar pedido')
  })

  it('moves to Perdido at once and says so', async () => {
    const seen = serveLead(lead(), () => lead({ status: 'lost', version: 3 }))
    const { wrapper } = await openLead()
    await openMenu(wrapper, 'Mudar status')

    await button(wrapper.get('.enc-action-menu__panel'), 'Perdido').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ path: 'status', body: { status: 'lost', version: 2 } }])
    expect(wrapper.get('.enc-page-header [data-status]').text()).toBe('Perdido')
    expect(wrapper.get('[role=status]').text()).toBe('Status alterado.')
  })

  it('asks before "Virou pedido" by hand, which cannot be undone, and "Voltar" leaves it', async () => {
    const seen = serveLead(lead(), () => lead({ status: 'converted', version: 3, anonymizesOn: undefined }))
    const { wrapper } = await openLead()
    await openMenu(wrapper, 'Mudar status')
    await button(wrapper.get('.enc-action-menu__panel'), 'Virou pedido').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Marcar como Virou pedido?')
    expect(dialog.text()).toContain('Isso não pode ser desfeito.')
    await button(dialog, 'Voltar').trigger('click')
    expect(seen).toEqual([])

    await openMenu(wrapper, 'Mudar status')
    await button(wrapper.get('.enc-action-menu__panel'), 'Virou pedido').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Marcar').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ path: 'status', body: { status: 'converted', version: 2 } }])
    expect(wrapper.get('.enc-page-header [data-status]').text()).toBe('Virou pedido')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('says what the server refused, and offers "Recarregar" after a conflict', async () => {
    serveLead(lead(), () => problem(409, 'version_conflict', 'Conflito'))
    const { wrapper } = await openLead()
    await openMenu(wrapper, 'Mudar status')
    await button(wrapper.get('.enc-action-menu__panel'), 'Perdido').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=alert]').text()).toBe('Este interessado mudou. Recarregue e tente de novo.')

    serveLead(lead({ status: 'talking', version: 3 }))
    await button(wrapper, 'Recarregar').trigger('click')
    await flushPromises()

    expect(wrapper.get('.enc-page-header [data-status]').text()).toBe('Em conversa')
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })

  it('shows the server\'s words for a move the status does not allow', async () => {
    serveLead(lead({ status: 'lost' }), () => problem(409, 'invalid_transition', 'Um interessado perdido volta primeiro para Em conversa.'))
    const { wrapper } = await openLead()
    await openMenu(wrapper, 'Mudar status')
    await button(wrapper.get('.enc-action-menu__panel'), 'Em conversa').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=alert]').text()).toBe('Um interessado perdido volta primeiro para Em conversa.')
  })
})

describe('"Corrigir dados"', () => {
  async function openDialog(wrapper: VueWrapper) {
    await openMenu(wrapper, 'Mais ações')
    await button(wrapper.get('.enc-action-menu__panel'), 'Corrigir dados').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    return wrapper.get('[role=dialog]')
  }

  it('starts from the name and the e-mail, says the WhatsApp does not change, and saves them', async () => {
    const seen = serveLead(lead(), () => lead({ name: 'Ana Maria Souza', email: undefined, version: 3 }))
    const { wrapper } = await openLead()
    const dialog = await openDialog(wrapper)

    expect((field(dialog, 'Nome').element as HTMLInputElement).value).toBe('Ana Souza')
    expect((field(dialog, 'E-mail').element as HTMLInputElement).value).toBe('ana@example.com')
    expect(dialog.text()).toContain('O WhatsApp não muda. Para outro número, cadastre um novo interessado.')

    await field(dialog, 'Nome').setValue('Ana Maria Souza')
    await field(dialog, 'E-mail').setValue('')
    await dialog.get('form').trigger('submit')
    await flushPromises()

    expect(seen).toEqual([{ path: 'correct', body: { name: 'Ana Maria Souza', email: null, version: 2 } }])
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('h1').text()).toBe('Ana Maria Souza')
    expect(wrapper.get('[role=status]').text()).toBe('Dados corrigidos.')
  })

  it('checks the name and the e-mail before calling', async () => {
    const seen = serveLead(lead())
    const { wrapper } = await openLead()
    const dialog = await openDialog(wrapper)

    await field(dialog, 'Nome').setValue('  ')
    await field(dialog, 'E-mail').setValue('sem-arroba')
    await dialog.get('form').trigger('submit')

    expect(dialog.text()).toContain('Informe o nome.')
    expect(dialog.text()).toContain('Confira o e-mail.')
    expect(seen).toEqual([])
  })

  it('keeps the sheet open with the message when someone saved first, and "Recarregar" reads again', async () => {
    serveLead(lead(), () => problem(409, 'version_conflict', 'Conflito'))
    const { wrapper } = await openLead()
    const dialog = await openDialog(wrapper)
    await dialog.get('form').trigger('submit')
    await flushPromises()

    expect(dialog.get('[role=alert]').text()).toContain('Este interessado mudou. Recarregue e tente de novo.')
    serveLead(lead({ name: 'Ana Souza Lima', version: 3 }))
    await button(dialog, 'Recarregar').trigger('click')
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('h1').text()).toBe('Ana Souza Lima')
  })
})

describe('"Adicionar observação"', () => {
  async function openDialog(wrapper: VueWrapper) {
    await openMenu(wrapper, 'Mais ações')
    await button(wrapper.get('.enc-action-menu__panel'), 'Adicionar observação').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    return wrapper.get('[role=dialog]')
  }

  it('asks for the text, adds the note and says so; it sends no version', async () => {
    const seen = serveLead(lead(), () => lead({ entries: [{ kind: 'note', at: '2026-12-05T09:00:00Z', by, text: 'Pediu orçamento.' }], version: 3 }))
    const { wrapper } = await openLead()
    const dialog = await openDialog(wrapper)

    await dialog.get('form').trigger('submit')
    expect(dialog.text()).toContain('Escreva a observação.')
    expect(seen).toEqual([])

    await field(dialog, 'Observação').setValue(' Pediu orçamento. ')
    await dialog.get('form').trigger('submit')
    await flushPromises()

    expect(seen).toEqual([{ path: 'note', body: { text: 'Pediu orçamento.' } }])
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('[role=status]').text()).toBe('Observação adicionada.')
    expect(wrapper.get('section.history .line').text()).toBe('Marta Dias: Pediu orçamento.')
  })

  it('refuses a note over 1000 characters before calling', async () => {
    const seen = serveLead(lead())
    const { wrapper } = await openLead()
    const dialog = await openDialog(wrapper)

    await field(dialog, 'Observação').setValue('x'.repeat(1001))
    await dialog.get('form').trigger('submit')

    expect(dialog.text()).toContain('Use uma observação de até 1000 caracteres.')
    expect(seen).toEqual([])
  })

  it('says the data were erased meanwhile', async () => {
    serveLead(lead(), () => problem(409, 'lead_anonymized', 'Apagado'))
    const { wrapper } = await openLead()
    const dialog = await openDialog(wrapper)
    await field(dialog, 'Observação').setValue('Oi')
    await dialog.get('form').trigger('submit')
    await flushPromises()

    expect(dialog.get('[role=alert]').text()).toContain('Os dados deste interessado foram apagados.')
  })
})

describe('"Apagar dados"', () => {
  it('asks first, with what is erased and what is not, and "Voltar" leaves it', async () => {
    const seen = serveLead(lead())
    const { wrapper } = await openLead()
    await openMenu(wrapper, 'Mais ações')
    await button(wrapper.get('.enc-action-menu__panel'), 'Apagar dados').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Apagar os dados de Ana Souza?')
    expect(dialog.text()).toContain('O nome, o WhatsApp, o e-mail, as respostas e as observações são apagados para sempre. Os pedidos e os clientes não mudam.')
    await button(dialog, 'Voltar').trigger('click')

    expect(seen).toEqual([])
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('erases at once on "Apagar dados" and turns the page into the erased state, with no actions', async () => {
    const seen = serveLead(lead(), () => erased())
    const { wrapper } = await openLead()
    await openMenu(wrapper, 'Mais ações')
    await button(wrapper.get('.enc-action-menu__panel'), 'Apagar dados').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Apagar dados').trigger('click')
    await flushPromises()

    expect(seen).toEqual([{ path: 'anonymize', body: { version: 2 } }])
    expect(wrapper.get('[role=status]').text()).toBe('Dados apagados.')
    expect(wrapper.get('h1').text()).toBe('Interessado apagado')
    expect(wrapper.get('section.lead').text()).not.toContain('Ana Souza')
    expect(wrapper.findAll('button').map((each) => each.text())).not.toContain('Chamar no WhatsApp')
  })
})

describe('an erased Interessado', () => {
  it('opens as "Interessado apagado" with the date, the status and the origin kept, no personal data and no actions', async () => {
    serveLead(erased())
    const { wrapper } = await openLead()

    expect(wrapper.get('h1').text()).toBe('Interessado apagado')
    expect(wrapper.text()).toContain('Os dados deste interessado foram apagados em 10/12/2026.')
    expect(wrapper.get('.enc-page-header [data-status]').text()).toBe('Em conversa')
    expect(wrapper.get('.enc-page-header').text()).toContain('Formulário do anúncio Banco Scrambler')
    expect(wrapper.findAll('section.history .line').map((each) => each.text())).toEqual(['Marta Dias apagou os dados', 'Marta Dias adicionou uma observação', 'Preencheu o formulário do anúncio Banco Scrambler'])
    expect(wrapper.find('section.history ul').exists()).toBe(false)
    expect(wrapper.find('.enc-page-header button').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Chamar no WhatsApp')
    expect(wrapper.text()).not.toContain('Sem pedido, os dados são apagados')
  })

  it('says the erasure was by the 12-month job when no one is named', async () => {
    serveLead(erased({ entries: [{ kind: 'anonymized', at: '2026-12-10T10:00:00Z' }] }))
    const { wrapper } = await openLead()

    expect(wrapper.get('section.history .line').text()).toBe('Os dados foram apagados')
  })
})

describe('"Criar pedido"', () => {
  it('opens Novo pedido for this Interessado', async () => {
    serveLead(lead())
    const { wrapper, router } = await openLead()

    await button(wrapper, 'Criar pedido').trigger('click')
    await flushPromises()

    await waitFor(() => expect(router.currentRoute.value.fullPath).toBe(`/pedidos/novo?interessado=${leadId}`))
  })
})

describe('what each role sees', () => {
  it.each([
    ['Dono', owner, 'owner', ['Chamar no WhatsApp', 'Criar pedido', 'Mudar status', 'Mais ações'], ['Corrigir dados', 'Adicionar observação', 'Apagar dados']],
    ['Admin', admin, 'admin', ['Chamar no WhatsApp', 'Criar pedido', 'Mudar status', 'Mais ações'], ['Corrigir dados', 'Adicionar observação', 'Apagar dados']],
    ['Funcionário', staff, 'staff', ['Chamar no WhatsApp', 'Criar pedido', 'Mudar status', 'Mais ações'], ['Corrigir dados', 'Adicionar observação']],
  ] as const)('the %s', async (_name, permissions, role, shown, more) => {
    serveLead(lead())
    const { wrapper } = await openLead(permissions, role)

    expect(wrapper.findAll('.enc-page-header button').map((each) => each.text())).toEqual(shown)
    await openMenu(wrapper, 'Mais ações')
    expect(menuButtons(wrapper)).toEqual(more)
  })

  it('the Visualizador reads the page with no action at all', async () => {
    serveLead(lead())
    const { wrapper } = await openLead(viewer, 'viewer')

    expect(wrapper.get('h1').text()).toBe('Ana Souza')
    expect(wrapper.find('.enc-page-header button').exists()).toBe(false)
    expect(wrapper.text()).toContain('Histórico')
  })
})
