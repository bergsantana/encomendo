import type { Permission, ProductionStagesRequest } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { encomendaMontagem, orderProblem, settingsUsing, workflows } from '../../testing/orders'
import { todayHandler } from '../../testing/today'
import { problem } from '../catalogo/testkit'
import { acabamento, corte, mesa } from '../producao/testkit'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const ownerPermissions: Permission[] = ['order:read', 'settings:read', 'settings:write']

/** Calls are the writes the screen made, in order, with what each sent. */
interface Calls {
  order: string[]
  settings: Record<string, unknown>[]
  stages: ProductionStagesRequest[]
}

/** serve answers Configurações with Produção on, two stages and a capacity of 40; `extra` handlers go first. */
function serve(overrides: Partial<ReturnType<typeof settingsUsing>> = {}, ...extra: Parameters<typeof server.use>) {
  const calls: Calls = { order: [], settings: [], stages: [] }
  const current = settingsUsing(encomendaMontagem, { productionEnabled: true, weeklyCapacity: 40, ...overrides })
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: ownerPermissions }))),
    todayHandler(),
    ...extra,
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(current)),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [corte, acabamento], version: 2 })),
    http.put('*/api/v1/admin/settings', async ({ request }) => {
      calls.order.push('settings')
      calls.settings.push((await request.json()) as Record<string, unknown>)
      return HttpResponse.json({ ...current, version: current.version + 1 })
    }),
    http.put('*/api/v1/admin/production/stages', async ({ request }) => {
      calls.order.push('stages')
      const body = (await request.json()) as ProductionStagesRequest
      calls.stages.push(body)
      return HttpResponse.json({ stages: body.stages.map((stage, index) => ({ id: stage.id ?? `0190f3c4-5e1a-7b2c-8d3e-00000000b00${index}`, name: stage.name })), version: 3 })
    }),
  )
  return calls
}

async function openSettings() {
  const app = await openApp('/configuracoes')
  await vi.waitFor(() => expect(app.wrapper.text()).toContain('Lista de status'))
  return app
}

const plain = (text: string) => text.replace(/\u00a0/g, ' ')
const group = (wrapper: VueWrapper, legend: string) => {
  const found = wrapper.findAll('fieldset').find((each) => each.get('legend').text() === legend)
  if (found === undefined) throw new Error(`no group ${legend}`)
  return found
}
const stageRows = (wrapper: VueWrapper) => group(wrapper, 'Etapas da produção').findAll('li')
const stageNames = (wrapper: VueWrapper) => stageRows(wrapper).map((row) => (row.get('input').element as HTMLInputElement).value)
const inStages = (wrapper: VueWrapper, label: string) => button(group(wrapper, 'Etapas da produção'), label)
const submit = async (wrapper: VueWrapper) => {
  await wrapper.get('form').trigger('submit')
  await flushPromises()
}

beforeEach(() => serve())

describe('Capacidade por semana', () => {
  it('sits under "Usar Produção própria", filled from the settings, with its hint', async () => {
    const { wrapper } = await openSettings()

    const groupText = plain(group(wrapper, 'Estoque e Produção').text())
    expect(groupText.indexOf('Usar Produção própria')).toBeLessThan(groupText.indexOf('Capacidade por semana'))
    expect((field(wrapper, 'Capacidade por semana').element as HTMLInputElement).value).toBe('40')
    expect(wrapper.text()).toContain('Quantas unidades a oficina começa por semana. Vazio: sem limite.')
  })

  it('is empty for a store with no limit, and shows only while Produção própria is on', async () => {
    serve({ weeklyCapacity: null })
    const { wrapper } = await openSettings()
    expect((field(wrapper, 'Capacidade por semana').element as HTMLInputElement).value).toBe('')

    await field(wrapper, 'Usar Produção própria').setValue(false)
    expect(wrapper.findAll('label').map((label) => label.text())).not.toContain('Capacidade por semana')
    await field(wrapper, 'Usar Produção própria').setValue(true)
    expect(wrapper.findAll('label').map((label) => label.text())).toContain('Capacidade por semana')
  })

  it('is sent as a number, and empty is sent as null', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await field(wrapper, 'Capacidade por semana').setValue(' 60 ')
    await submit(wrapper)
    await vi.waitFor(() => expect(wrapper.find('[role=status]').exists()).toBe(true))
    await field(wrapper, 'Capacidade por semana').setValue('')
    await submit(wrapper)

    await vi.waitFor(() => expect(calls.settings).toHaveLength(2))
    expect(calls.settings.map((body) => body.weeklyCapacity)).toEqual([60, null])
  })

  it.each(['0', '100001', '-3', '2,5', 'muitas'])('refuses "%s" before calling the API', async (typed) => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await field(wrapper, 'Capacidade por semana').setValue(typed)
    await submit(wrapper)

    expect(wrapper.text()).toContain('Use de 1 a 100000 unidades.')
    expect(calls.order).toEqual([])
  })

  it('accepts the two ends of the range', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await field(wrapper, 'Capacidade por semana').setValue('1')
    await submit(wrapper)
    await vi.waitFor(() => expect(calls.settings).toHaveLength(1))
    await field(wrapper, 'Capacidade por semana').setValue('100000')
    await submit(wrapper)

    await vi.waitFor(() => expect(calls.settings).toHaveLength(2))
    expect(calls.settings.map((body) => body.weeklyCapacity)).toEqual([1, 100000])
  })

  it('keeps a capacity the API refuses next to its field', async () => {
    serve({}, http.put('*/api/v1/admin/settings', () =>
      HttpResponse.json({ status: 400, code: 'invalid', title: 'Dados inválidos', errors: [{ field: 'weeklyCapacity', message: 'Use de 1 a 100000 unidades.' }] }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } }),
    ))
    const { wrapper } = await openSettings()

    await submit(wrapper)

    expect(wrapper.text()).toContain('Use de 1 a 100000 unidades.')
    expect(wrapper.get('form [role=alert]').text()).toContain('Confira os campos destacados.')
  })
})

describe('Etapas da produção', () => {
  it('lists the stages in order with their hint, while Produção própria is on', async () => {
    const { wrapper } = await openSettings()

    expect(stageNames(wrapper)).toEqual(['Corte', 'Acabamento'])
    expect(plain(group(wrapper, 'Etapas da produção').text())).toContain('As colunas do quadro de Produção, na ordem. Todo trabalho começa em Na fila e termina em Pronto.')
    expect(stageRows(wrapper).map((row) => row.findAll('button').map((b) => b.text()))).toEqual([
      ['Subir', 'Descer', 'Remover'],
      ['Subir', 'Descer', 'Remover'],
    ])
    expect(button(group(wrapper, 'Etapas da produção'), 'Nova etapa').exists()).toBe(true)
  })

  it('is hidden while Produção própria is off, and shows when it is turned on', async () => {
    serve({ productionEnabled: false })
    const { wrapper } = await openSettings()
    expect(wrapper.findAll('legend').map((legend) => legend.text())).not.toContain('Etapas da produção')

    await field(wrapper, 'Usar Produção própria').setValue(true)

    expect(wrapper.findAll('legend').map((legend) => legend.text())).toContain('Etapas da produção')
    expect(stageNames(wrapper)).toEqual(['Corte', 'Acabamento'])
  })

  it('shows the store\'s default list, "Em produção", before it ever saved one', async () => {
    serve({}, http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [{ id: '0190f3c4-5e1a-7b2c-8d3e-00000000c001', name: 'Em produção' }], version: 0 })))
    const { wrapper } = await openSettings()

    expect(stageNames(wrapper)).toEqual(['Em produção'])
  })

  it('moves a stage up or down, and the first cannot go up nor the last down', async () => {
    const { wrapper } = await openSettings()

    expect(stageRows(wrapper)[0]?.findAll('button')[0]?.attributes('disabled')).toBeDefined()
    expect(stageRows(wrapper)[1]?.findAll('button')[1]?.attributes('disabled')).toBeDefined()
    await stageRows(wrapper)[1]?.findAll('button')[0]?.trigger('click')
    expect(stageNames(wrapper)).toEqual(['Acabamento', 'Corte'])
    await stageRows(wrapper)[0]?.findAll('button')[1]?.trigger('click')
    expect(stageNames(wrapper)).toEqual(['Corte', 'Acabamento'])
  })

  it('keeps what was typed in a row when another row moves', async () => {
    const { wrapper } = await openSettings()

    await field(group(wrapper, 'Etapas da produção'), 'Etapa 1').setValue('Corte fino')
    await stageRows(wrapper)[1]?.findAll('button')[0]?.trigger('click')

    expect(stageNames(wrapper)).toEqual(['Acabamento', 'Corte fino'])
  })

  it('adds and removes stages', async () => {
    const { wrapper } = await openSettings()

    await inStages(wrapper, 'Nova etapa').trigger('click')
    expect(stageNames(wrapper)).toEqual(['Corte', 'Acabamento', ''])
    await stageRows(wrapper)[0]?.findAll('button')[2]?.trigger('click')
    expect(stageNames(wrapper)).toEqual(['Acabamento', ''])
  })

  it('names the buttons of each row for a screen reader', async () => {
    const { wrapper } = await openSettings()

    const labels = stageRows(wrapper)[1]?.findAll('button').map((b) => b.attributes('aria-label'))
    expect(labels).toEqual(['Subir etapa 2', 'Descer etapa 2', 'Remover etapa 2'])
  })

  it('saves the settings first and then the stages, a kept stage with its id and a new one without, with the list\'s version', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await field(group(wrapper, 'Etapas da produção'), 'Etapa 2').setValue('  Pintura ')
    await inStages(wrapper, 'Nova etapa').trigger('click')
    await field(group(wrapper, 'Etapas da produção'), 'Etapa 3').setValue('Embalagem')
    await submit(wrapper)
    await vi.waitFor(() => expect(wrapper.find('[role=status]').exists()).toBe(true))

    expect(calls.order).toEqual(['settings', 'stages'])
    expect(calls.settings[0]).toMatchObject({ productionEnabled: true, weeklyCapacity: 40, version: 7 })
    expect(calls.stages).toEqual([{ stages: [{ id: corte.id, name: 'Corte' }, { id: acabamento.id, name: 'Pintura' }, { name: 'Embalagem' }], version: 2 }])
    expect(wrapper.get('[role=status]').text()).toBe('Configurações salvas.')
  })

  it('keeps the order the person chose', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await stageRows(wrapper)[1]?.findAll('button')[0]?.trigger('click')
    await submit(wrapper)
    await vi.waitFor(() => expect(calls.stages).toHaveLength(1))

    expect(calls.stages[0]?.stages.map((stage) => stage.name)).toEqual(['Acabamento', 'Corte'])
  })

  it('does not call the stage list when it did not change, and sends the second save with the new version', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await submit(wrapper)
    await vi.waitFor(() => expect(wrapper.find('[role=status]').exists()).toBe(true))
    expect(calls.order).toEqual(['settings'])

    await stageRows(wrapper)[0]?.findAll('button')[2]?.trigger('click')
    await submit(wrapper)
    await vi.waitFor(() => expect(calls.stages).toHaveLength(1))
    expect(calls.stages[0]?.version).toBe(2)
    // After the save the form shows the list the API answered.
    await vi.waitFor(() => expect(stageNames(wrapper)).toEqual(['Acabamento']))
  })

  it('does not save the stages of a store that turned Produção própria off', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await stageRows(wrapper)[0]?.findAll('button')[2]?.trigger('click')
    await field(wrapper, 'Usar Produção própria').setValue(false)
    await submit(wrapper)
    await vi.waitFor(() => expect(calls.settings).toHaveLength(1))

    expect(calls.settings[0]?.productionEnabled).toBe(false)
    expect(calls.stages).toEqual([])
  })

  it('checks the names and the count before calling anything', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()
    const stages = () => group(wrapper, 'Etapas da produção')

    await field(stages(), 'Etapa 1').setValue('   ')
    await field(stages(), 'Etapa 2').setValue('A'.repeat(41))
    await inStages(wrapper, 'Nova etapa').trigger('click')
    await field(stages(), 'Etapa 3').setValue('Pintura')
    await inStages(wrapper, 'Nova etapa').trigger('click')
    await field(stages(), 'Etapa 4').setValue('pintura')
    await submit(wrapper)

    expect(calls.order).toEqual([])
    const messages = stageRows(wrapper).map((row) => (row.find('.enc-field__error').exists() ? row.get('.enc-field__error').text() : ''))
    expect(messages).toEqual(['Informe o nome da etapa.', 'Use um nome de até 40 caracteres.', '', 'Já existe uma etapa com este nome.'])
    expect(wrapper.get('form [role=alert]').text()).toContain('Confira os campos destacados.')
  })

  it('refuses two stages with the same name, without regard to case', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await field(group(wrapper, 'Etapas da produção'), 'Etapa 2').setValue(' corte ')
    await submit(wrapper)

    expect(calls.order).toEqual([])
    expect(stageRows(wrapper)[1]?.get('.enc-field__error').text()).toBe('Já existe uma etapa com este nome.')
    expect(stageRows(wrapper)[0]?.find('.enc-field__error').exists()).toBe(false)
  })

  it('refuses no stage at all, and more than ten', async () => {
    const calls = serve()
    const { wrapper } = await openSettings()

    await stageRows(wrapper)[0]?.findAll('button')[2]?.trigger('click')
    await stageRows(wrapper)[0]?.findAll('button')[2]?.trigger('click')
    await submit(wrapper)
    expect(group(wrapper, 'Etapas da produção').text()).toContain('Use de 1 a 10 etapas.')

    for (let index = 0; index < 11; index += 1) {
      await inStages(wrapper, 'Nova etapa').trigger('click')
      await field(group(wrapper, 'Etapas da produção'), `Etapa ${index + 1}`).setValue(`Etapa ${index}`)
    }
    await submit(wrapper)

    expect(stageRows(wrapper)).toHaveLength(11)
    expect(group(wrapper, 'Etapas da produção').text()).toContain('Use de 1 a 10 etapas.')
    expect(calls.order).toEqual([])
  })

  it('names the stage that has work in it when the API refuses its removal', async () => {
    const calls = serve({}, http.get('*/api/v1/admin/production/board', () => HttpResponse.json({
      stages: [corte, acabamento],
      queued: [],
      inStage: [{ ...mesa, state: 'in_stage', stage: acabamento }],
      done: [],
      truncated: false,
    })), http.put('*/api/v1/admin/production/stages', () => problem(409, 'stage_in_use', 'A etapa tem trabalhos.')))
    const { wrapper } = await openSettings()

    // Both stages are renamed away from the list's, so both count as removed; only Acabamento holds a job.
    await stageRows(wrapper)[0]?.findAll('button')[2]?.trigger('click')
    await stageRows(wrapper)[0]?.findAll('button')[2]?.trigger('click')
    await inStages(wrapper, 'Nova etapa').trigger('click')
    await field(group(wrapper, 'Etapas da produção'), 'Etapa 1').setValue('Pintura')
    await submit(wrapper)
    await vi.waitFor(() => expect(group(wrapper, 'Etapas da produção').find('[role=alert]').exists()).toBe(true))

    expect(group(wrapper, 'Etapas da produção').get('[role=alert]').text()).toBe('A etapa Acabamento tem trabalhos. Mova-os antes de remover a etapa.')
    // The settings were saved, and the edit stays so it can be undone.
    expect(calls.settings).toHaveLength(1)
    expect(wrapper.find('[role=status]').exists()).toBe(false)
    expect(stageNames(wrapper)).toEqual(['Pintura'])
  })

  it('names the removed stage even when the board cannot be read', async () => {
    serve({}, http.get('*/api/v1/admin/production/board', () => new HttpResponse(null, { status: 500 })), http.put('*/api/v1/admin/production/stages', () => problem(409, 'stage_in_use', 'A etapa tem trabalhos.')))
    const { wrapper } = await openSettings()

    await stageRows(wrapper)[1]?.findAll('button')[2]?.trigger('click')
    await submit(wrapper)
    await vi.waitFor(() => expect(group(wrapper, 'Etapas da produção').find('[role=alert]').exists()).toBe(true))

    expect(group(wrapper, 'Etapas da produção').get('[role=alert]').text()).toBe('A etapa Acabamento tem trabalhos. Mova-os antes de remover a etapa.')
  })

  it('says someone saved the stages first, and "Recarregar" brings their list', async () => {
    let reads = 0
    serve({}, http.put('*/api/v1/admin/production/stages', () => orderProblem('version_conflict')), http.get('*/api/v1/admin/production/stages', () => {
      reads += 1
      return HttpResponse.json({ stages: reads === 1 ? [corte, acabamento] : [corte], version: reads === 1 ? 2 : 4 })
    }))
    const { wrapper } = await openSettings()

    await stageRows(wrapper)[1]?.findAll('button')[2]?.trigger('click')
    await submit(wrapper)
    await vi.waitFor(() => expect(group(wrapper, 'Etapas da produção').find('[role=alert]').exists()).toBe(true))
    expect(group(wrapper, 'Etapas da produção').get('[role=alert]').text()).toContain('Outra pessoa alterou as configurações. Recarregue para ver a versão atual.')

    await button(group(wrapper, 'Etapas da produção'), 'Recarregar').trigger('click')
    await flushPromises()

    expect(stageNames(wrapper)).toEqual(['Corte'])
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })

  it('shows the API\'s own message beside the row it names', async () => {
    serve({}, http.put('*/api/v1/admin/production/stages', () =>
      HttpResponse.json({ status: 400, code: 'invalid', title: 'Dados inválidos', errors: [{ field: 'stages[1].name', message: 'Já existe uma etapa com este nome.' }] }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } }),
    ))
    const { wrapper } = await openSettings()

    await field(group(wrapper, 'Etapas da produção'), 'Etapa 2').setValue('Pintura')
    await submit(wrapper)
    await vi.waitFor(() => expect(stageRows(wrapper)[1]?.find('.enc-field__error').exists()).toBe(true))

    expect(stageRows(wrapper)[1]?.get('.enc-field__error').text()).toBe('Já existe uma etapa com este nome.')
    expect(stageRows(wrapper)[0]?.find('.enc-field__error').exists()).toBe(false)
  })

  it('does not call the stage list when the settings themselves are refused', async () => {
    const calls = serve({}, http.put('*/api/v1/admin/settings', () => orderProblem('version_conflict')))
    const { wrapper } = await openSettings()

    await stageRows(wrapper)[1]?.findAll('button')[2]?.trigger('click')
    await submit(wrapper)

    expect(calls.stages).toEqual([])
    expect(wrapper.get('form [role=alert]').text()).toContain('Outra pessoa alterou as configurações.')
  })
})
