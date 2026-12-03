import type { Permission, ShippingSettings } from '@encomendo/api'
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
import { moveRule, newRule, rulesChecks, rulesFromSettings, toRulesRequest } from './rulesForm'
import { localDelivery, shippingSettings, sudeste } from './testkit'

// "Tabela de frete" (ADR 0038) in Configurações › Envio: the rules, their
// regions, "Grátis acima de", the order they are saved in and the server's
// refusals next to their fields.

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

const permissions: Permission[] = ['order:read', 'settings:read', 'settings:write', 'shipping:connect']

async function openTable(settings: ShippingSettings) {
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions }))),
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/shipping/settings', () => HttpResponse.json(settings)),
  )
  const app = await openApp('/configuracoes')
  await waitFor(() => expect(app.wrapper.text()).toContain('Tabela de frete'))
  await flushPromises()
  return app
}

const table = (wrapper: VueWrapper) => {
  const found = wrapper.findAll('form').find((form) => form.find('h3').exists() && form.get('h3').text() === 'Tabela de frete')
  if (found === undefined) throw new Error('no Tabela de frete')
  return found
}
const rules = (wrapper: VueWrapper) => table(wrapper).findAll('fieldset.rule')
const ruleAt = (wrapper: VueWrapper, index: number) => {
  const found = rules(wrapper)[index]
  if (found === undefined) throw new Error(`no rule ${index}`)
  return found
}
const checkbox = (rule: ReturnType<typeof ruleAt>, uf: string) => {
  const found = rule.findAll('input[type=checkbox]').find((box) => box.element.parentElement?.textContent?.trim() === uf)
  if (found === undefined) throw new Error(`no box ${uf}`)
  return found
}

/** saved collects the bodies a PUT of the rules got and answers the settings as given. */
function serveSave(answer: ShippingSettings) {
  const bodies: unknown[] = []
  server.use(
    http.put('*/api/v1/admin/shipping/rules', async ({ request }) => {
      bodies.push(await request.json())
      return HttpResponse.json(answer)
    }),
  )
  return bodies
}

describe('the table', () => {
  it('says it is empty, with the hint and the explanation of which rule wins', async () => {
    const { wrapper } = await openTable(shippingSettings())

    const text = table(wrapper).text()
    expect(text).toContain('Para a entrega da própria loja ou preços fixos por região. Aparece junto com as transportadoras, ou sozinha quando o Melhor Envio não está conectado.')
    expect(text).toContain('Nenhuma regra ainda. Sem regras e sem o Melhor Envio, o cliente vê Frete a combinar com a loja.')
    expect(text).toContain('Quando várias regras servem para um CEP, valem as mais específicas: faixa de CEP antes de estado, estado antes de Todo o Brasil. Regras do mesmo nível aparecem todas como opções.')
    expect(button(table(wrapper), 'Adicionar regra').exists()).toBe(true)
    expect(button(table(wrapper), 'Salvar tabela').attributes('type')).toBe('submit')
  })

  it('lists the saved rules in order with their fields', async () => {
    const { wrapper } = await openTable(shippingSettings({ rules: [localDelivery, sudeste] }))

    const first = ruleAt(wrapper, 0)
    const second = ruleAt(wrapper, 1)
    expect(first.get('legend').text()).toBe('Entrega local')
    expect((field(first, 'Nome da regra').element as HTMLInputElement).value).toBe('Entrega local')
    expect((field(first, 'Região').element as HTMLSelectElement).value).toBe('cep_ranges')
    expect((field(first, 'De').element as HTMLInputElement).value).toBe('69000000')
    expect((field(first, 'Até').element as HTMLInputElement).value).toBe('69099999')
    expect((field(first, 'Frete').element as HTMLInputElement).value).toBe('15,00')
    expect((field(first, 'Prazo (dias úteis)').element as HTMLInputElement).value).toBe('1')
    expect((field(first, 'Grátis acima de').element as HTMLInputElement).value).toBe('300,00')
    expect(first.text()).toContain('Como Entrega local ou Sudeste. O cliente vê este nome.')
    expect(first.text()).toContain('Deixe em branco para cobrar sempre.')
    expect(second.get('legend').text()).toBe('Sudeste')
    const marked = second.findAll('input[type=checkbox]').filter((box) => (box.element as HTMLInputElement).checked).map((box) => box.element.parentElement?.textContent?.trim())
    expect(marked).toEqual(['ES', 'MG', 'RJ', 'SP'])
  })

  it('offers the three regions, and only the fields of the chosen one', async () => {
    const { wrapper } = await openTable(shippingSettings({ rules: [sudeste] }))
    const rule = ruleAt(wrapper, 0)

    expect((field(rule, 'Região').element as HTMLSelectElement).options.length).toBe(4)
    expect(Array.from((field(rule, 'Região').element as HTMLSelectElement).options).map((option) => option.text)).toEqual(['Escolha a região', 'Todo o Brasil', 'Estados (UF)', 'Faixas de CEP'])
    expect(rule.findAll('input[type=checkbox]')).toHaveLength(27)

    await field(rule, 'Região').setValue('all')
    expect(rule.findAll('input[type=checkbox]')).toHaveLength(0)
    expect(rule.text()).not.toContain('Adicionar faixa')

    await field(rule, 'Região').setValue('cep_ranges')
    expect(button(rule, 'Adicionar faixa').exists()).toBe(true)
  })

  it('adds, edits and saves a rule for all of Brazil with the settings\' version', async () => {
    const { wrapper } = await openTable(shippingSettings({ version: 3 }))
    const bodies = serveSave(shippingSettings({ rules: [{ ...sudeste, region: 'all', states: [], label: 'Brasil todo' }], version: 4 }))

    await button(table(wrapper), 'Adicionar regra').trigger('click')
    const rule = ruleAt(wrapper, 0)
    await field(rule, 'Nome da regra').setValue('Brasil todo')
    await field(rule, 'Frete').setValue('35,00')
    await field(rule, 'Prazo (dias úteis)').setValue('7')
    await table(wrapper).trigger('submit')
    await flushPromises()

    expect(bodies).toEqual([{ rules: [{ label: 'Brasil todo', region: 'all', priceCents: 3500, days: 7 }], version: 3 }])
    expect(table(wrapper).get('[role=status]').text()).toBe('Tabela de frete salva.')
  })

  it('sends the UFs chosen, the ranges as digits, "Grátis acima de" and the ids it keeps', async () => {
    const { wrapper } = await openTable(shippingSettings({ rules: [localDelivery, sudeste] }))
    const bodies = serveSave(shippingSettings({ rules: [localDelivery, sudeste], version: 2 }))
    const first = ruleAt(wrapper, 0)
    const second = ruleAt(wrapper, 1)

    await field(first, 'De').setValue('69000-000')
    await field(first, 'Grátis acima de').setValue('')
    await button(first, 'Adicionar faixa').trigger('click')
    const added = first.get('[role=group][aria-label="Faixa de CEP 2"]')
    await field(added, 'De').setValue('69100-000')
    await field(added, 'Até').setValue('69199999')
    await checkbox(second, 'MG').setValue(false)
    await checkbox(second, 'AM').setValue(true)
    await table(wrapper).trigger('submit')
    await flushPromises()

    expect(bodies).toEqual([
      {
        rules: [
          { id: localDelivery.id, label: 'Entrega local', region: 'cep_ranges', cepRanges: [{ from: '69000000', to: '69099999' }, { from: '69100000', to: '69199999' }], priceCents: 1500, days: 1 },
          { id: sudeste.id, label: 'Sudeste', region: 'states', states: ['AM', 'ES', 'RJ', 'SP'], priceCents: 3500, days: 5 },
        ],
        version: 1,
      },
    ])
  })

  it('removes a range and a rule, and moves a rule up and down', async () => {
    const { wrapper } = await openTable(shippingSettings({ rules: [localDelivery, sudeste] }))
    const bodies = serveSave(shippingSettings({ rules: [sudeste], version: 2 }))

    expect(button(ruleAt(wrapper, 0), 'Subir').attributes('disabled')).toBeDefined()
    expect(button(ruleAt(wrapper, 1), 'Descer').attributes('disabled')).toBeDefined()
    await button(ruleAt(wrapper, 1), 'Subir').trigger('click')
    expect(rules(wrapper).map((rule) => rule.get('legend').text())).toEqual(['Sudeste', 'Entrega local'])
    await button(ruleAt(wrapper, 0), 'Descer').trigger('click')
    expect(rules(wrapper).map((rule) => rule.get('legend').text())).toEqual(['Entrega local', 'Sudeste'])

    await button(ruleAt(wrapper, 0), 'Remover regra').trigger('click')
    expect(rules(wrapper).map((rule) => rule.get('legend').text())).toEqual(['Sudeste'])
    await table(wrapper).trigger('submit')
    await flushPromises()

    expect((bodies[0] as { rules: { id: string }[] }).rules.map((rule) => rule.id)).toEqual([sudeste.id])
  })

  it('names the wrong fields before calling the API', async () => {
    const { wrapper } = await openTable(shippingSettings())
    const bodies = serveSave(shippingSettings())

    await button(table(wrapper), 'Adicionar regra').trigger('click')
    await button(table(wrapper), 'Adicionar regra').trigger('click')
    const one = ruleAt(wrapper, 0)
    const two = ruleAt(wrapper, 1)
    await field(one, 'Nome da regra').setValue('x'.repeat(41))
    await field(one, 'Frete').setValue('10.000,01')
    await field(one, 'Prazo (dias úteis)').setValue('61')
    await field(one, 'Grátis acima de').setValue('0')
    await field(two, 'Região').setValue('states')
    await field(two, 'Frete').setValue('10')
    await field(two, 'Prazo (dias úteis)').setValue('2')
    await table(wrapper).trigger('submit')
    await flushPromises()

    const text = table(wrapper).text()
    for (const message of [
      'Use um nome de até 40 caracteres.',
      'Use um frete de R$ 0,00 a R$ 10.000,00.',
      'Use de 0 a 60 dias úteis.',
      'Use um valor maior que zero.',
      'Informe o nome da regra.',
      'Escolha ao menos uma UF.',
    ]) {
      expect(text).toContain(message)
    }
    expect(table(wrapper).get('[role=alert]').text()).toBe('Confira os campos destacados.')
    expect(field(one, 'Frete').attributes('aria-invalid')).toBe('true')
    expect(bodies).toHaveLength(0)
  })

  it('checks the CEP ranges: at least one, eight digits, the start before the end', async () => {
    const { wrapper } = await openTable(shippingSettings())

    await button(table(wrapper), 'Adicionar regra').trigger('click')
    const rule = ruleAt(wrapper, 0)
    await field(rule, 'Nome da regra').setValue('Local')
    await field(rule, 'Região').setValue('cep_ranges')
    await field(rule, 'Frete').setValue('10')
    await field(rule, 'Prazo (dias úteis)').setValue('1')
    await table(wrapper).trigger('submit')
    await flushPromises()
    expect(rule.text()).toContain('Informe ao menos uma faixa de CEP.')

    await button(rule, 'Adicionar faixa').trigger('click')
    await field(rule, 'De').setValue('123')
    await field(rule, 'Até').setValue('69000000')
    await table(wrapper).trigger('submit')
    await flushPromises()
    expect(rule.text()).toContain('Confira o CEP: use 8 dígitos.')

    await field(rule, 'De').setValue('69100000')
    await table(wrapper).trigger('submit')
    await flushPromises()
    expect(rule.text()).toContain('O CEP inicial vem antes do final.')
  })

  it('shows the server\'s refusal next to the rule and the range it names', async () => {
    const { wrapper } = await openTable(shippingSettings({ rules: [localDelivery] }))
    server.use(
      http.put('*/api/v1/admin/shipping/rules', () =>
        HttpResponse.json(
          {
            status: 400,
            code: 'invalid',
            title: 'Dados inválidos',
            errors: [
              { field: 'rules[0].cepRanges[0].to', message: 'Confira o CEP: use 8 dígitos.' },
              { field: 'rules[0].days', message: 'Use de 0 a 60 dias úteis.' },
            ],
          },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )

    await table(wrapper).trigger('submit')
    await flushPromises()

    const rule = ruleAt(wrapper, 0)
    expect(field(rule, 'Até').attributes('aria-invalid')).toBe('true')
    expect(field(rule, 'Prazo (dias úteis)').attributes('aria-invalid')).toBe('true')
    expect(table(wrapper).get('[role=alert]').text()).toBe('Confira os campos destacados.')
  })

  it('says someone else saved first when the version moved', async () => {
    const { wrapper } = await openTable(shippingSettings({ rules: [localDelivery] }))
    server.use(http.put('*/api/v1/admin/shipping/rules', () => problem(409, 'version_conflict', 'Conflito')))

    await table(wrapper).trigger('submit')
    await flushPromises()

    expect(table(wrapper).get('[role=alert]').text()).toContain('Outra pessoa alterou o envio. Recarregue para ver a versão atual.')
    expect(button(table(wrapper), 'Recarregar').exists()).toBe(true)
  })

  it('stops at 30 rules', async () => {
    const many = Array.from({ length: 30 }, (_, index) => ({ ...sudeste, id: `0190f3c4-5e1a-7b2c-8d3e-${String(9100 + index).padStart(12, '0')}`, label: `Regra ${index + 1}` }))
    const { wrapper } = await openTable(shippingSettings({ rules: many }))

    expect(button(table(wrapper), 'Adicionar regra').attributes('disabled')).toBeDefined()
  })
})

describe('the rules form helpers', () => {
  it('keeps the order and the ids from the settings, and moves one row without losing the others', () => {
    const rows = rulesFromSettings([localDelivery, sudeste])

    expect(rows.map((row) => row.id)).toEqual([localDelivery.id, sudeste.id])
    expect(moveRule(rows, 1, -1).map((row) => row.label)).toEqual(['Sudeste', 'Entrega local'])
    expect(moveRule(rows, 0, -1).map((row) => row.label)).toEqual(['Entrega local', 'Sudeste'])
    expect(moveRule(rows, 1, 1).map((row) => row.label)).toEqual(['Entrega local', 'Sudeste'])
  })

  it('sends no field of another region kind, and no "Grátis acima de" when blank', () => {
    const rule = { ...newRule(), label: 'Brasil', region: 'all' as const, states: ['SP' as const], cepRanges: [{ from: '1', to: '2' }], price: '10', days: '2' }

    expect(toRulesRequest([rule], 5)).toEqual({ rules: [{ label: 'Brasil', region: 'all', priceCents: 1000, days: 2 }], version: 5 })
  })

  it('reports more than 30 rules, and a rule with no region', () => {
    const rule = { ...newRule(), label: 'x', price: '1', days: '1' }
    const checks = rulesChecks(Array.from({ length: 31 }, () => ({ ...rule, region: '' as const })))

    expect(checks.some(([field, value, message, valid]) => field === 'rules' && message === 'Use até 30 regras.' && valid?.(value) === false)).toBe(true)
    expect(checks.some(([, value, message, valid]) => message === 'Escolha a região.' && valid === undefined && value === '')).toBe(true)
  })

  it('reads money without floats', () => {
    const rule = { ...newRule(), label: 'x', price: '1.234,56', days: '0', freeAbove: '50' }

    expect(toRulesRequest([rule], 1).rules[0]).toMatchObject({ priceCents: 123456, days: 0, freeAboveCents: 5000 })
  })
})
