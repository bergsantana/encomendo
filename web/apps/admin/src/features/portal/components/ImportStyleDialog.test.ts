import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import { maxStyleFileBytes } from '../styleFile'
import ImportStyleDialog from './ImportStyleDialog.vue'

const styleKeys = ['motos_cruiser_1', 'motos_sport']
const base = { format: 'encomendo/store-style', version: 1 }

function dialog() {
  return mount(ImportStyleDialog, { props: { styleKeys }, attachTo: document.body })
}

type Dialog = ReturnType<typeof dialog>

/** pick chooses a file in the file input, as a person does, and waits for the file to be read. */
async function pick(wrapper: Dialog, file: File) {
  const input = wrapper.get('input[type=file]')
  Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
  await input.trigger('change')
  await flushPromises()
}

const json = (value: unknown, name = 'estilo.json') => new File([JSON.stringify(value)], name, { type: 'application/json' })
const buttonNamed = (wrapper: Dialog, name: string) => {
  const found = wrapper.findAll('button').find((candidate) => candidate.text() === name)
  if (found === undefined) throw new Error(`no button ${name}`)
  return found
}

describe('ImportStyleDialog', () => {
  it('has a labelled file input for .json, with the limit and the photo warning in the hint', () => {
    const wrapper = dialog()

    const input = wrapper.get('input[type=file]')
    expect(input.attributes('accept')).toBe('application/json,.json')
    expect(wrapper.get(`label[for="${input.attributes('id')}"]`).text()).toBe('Arquivo de estilo')
    expect(wrapper.get(`#${input.attributes('aria-describedby')}`).text()).toBe('Arquivo .json exportado do Encomendo, até 64 KB. Fotos não vêm no arquivo: envie-as no editor.')
    expect(wrapper.get('[role=dialog]').attributes('aria-labelledby')).toBeTruthy()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })

  it('names the groups the file replaces before applying, and applies only when confirmed', async () => {
    const wrapper = dialog()

    await pick(wrapper, json({ ...base, header: null, hero: { title: 'Olá' }, catalogDisplay: null }))

    expect(wrapper.get('[role=dialog]').text()).toContain('O arquivo substitui no formulário: Cabeçalho, Banner principal, Catálogo. Nada é salvo até você clicar em Salvar.')
    expect(wrapper.text()).toContain('Importar estilo?')
    expect(wrapper.emitted('apply')).toBeUndefined()

    await buttonNamed(wrapper, 'Importar estilo').trigger('click')
    expect(wrapper.emitted('apply')).toHaveLength(1)
    expect(wrapper.emitted('apply')?.[0]?.[0]).toMatchObject({ hero: { title: 'Olá' } })
  })

  it('goes back from the question to the file choice with Voltar, applying nothing', async () => {
    const wrapper = dialog()
    await pick(wrapper, json({ ...base, header: null }))

    await buttonNamed(wrapper, 'Voltar').trigger('click')

    expect(wrapper.find('input[type=file]').exists()).toBe(true)
    expect(wrapper.emitted('apply')).toBeUndefined()
  })

  it('asks to close with Cancelar', async () => {
    const wrapper = dialog()

    await buttonNamed(wrapper, 'Cancelar').trigger('click')

    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('says a file is not JSON, in an alert, and applies nothing', async () => {
    const wrapper = dialog()

    await pick(wrapper, new File(['{ nope'], 'x.json'))

    expect(wrapper.get('[role=alert]').text()).toBe('Este arquivo não é um JSON válido.')
    expect(wrapper.find('input[type=file]').exists()).toBe(true)
    expect(wrapper.emitted('apply')).toBeUndefined()
  })

  it('lists the wrong values under the name of their group, with their path', async () => {
    const wrapper = dialog()

    await pick(wrapper, json({ ...base, header: { brand: 'name', links: [{ label: ' ', target: 'kits' }] }, hero: { title: 'x'.repeat(61) } }))

    const alert = wrapper.get('[role=alert]')
    expect(alert.text()).toContain('Nada foi importado.')
    const groups = alert.findAll('.groups > li')
    expect(groups.map((group) => group.get('strong').text())).toEqual(['Cabeçalho', 'Banner principal'])
    expect(groups[0]?.text()).toContain('header.links[0].label')
    expect(groups[0]?.text()).toContain('Informe o texto.')
  })

  it('lets the same file be chosen again after a fix', async () => {
    const wrapper = dialog()
    await pick(wrapper, json({ ...base, presentationKey: 'outro' }))
    expect(wrapper.get('[role=alert]').text()).toContain('presentationKey')

    await pick(wrapper, json({ ...base, presentationKey: 'motos_sport' }))

    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(wrapper.text()).toContain('O arquivo substitui no formulário: Identidade e cores.')
  })

  it('refuses a file over 64 KB before reading it', async () => {
    const wrapper = dialog()
    const big = new File(['x'.repeat(maxStyleFileBytes + 1)], 'grande.json')
    const read = vi.spyOn(big, 'text')

    await pick(wrapper, big)

    expect(read).not.toHaveBeenCalled()
    expect(wrapper.get('[role=alert]').text()).toBe('Este arquivo é grande demais. O limite é 64 KB.')
  })

  it('says so when the file cannot be read', async () => {
    const wrapper = dialog()
    const broken = new File(['{}'], 'x.json')
    vi.spyOn(broken, 'text').mockRejectedValue(new Error('denied'))

    await pick(wrapper, broken)

    expect(wrapper.get('[role=alert]').text()).toBe('Não foi possível ler o arquivo.')
  })
})
