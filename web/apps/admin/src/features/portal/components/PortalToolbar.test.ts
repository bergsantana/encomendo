import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import type { SaveState } from '../store'
import PortalToolbar, { type Device } from './PortalToolbar.vue'

function toolbar(props: { saveState?: SaveState; published?: boolean; conflict?: string | null; copied?: boolean | null; device?: Device; desktopAvailable?: boolean; address?: string | undefined } = {}) {
  const devices: Device[] = []
  const wrapper = mount(PortalToolbar, {
    props: {
      host: 'altarpm.encomendo.com.br',
      address: 'address' in props ? props.address : 'https://altarpm.encomendo.com.br',
      published: props.published ?? false,
      styleName: 'Custom',
      saveState: props.saveState ?? 'clean',
      conflict: props.conflict ?? null,
      copied: props.copied ?? null,
      busy: false,
      desktopAvailable: props.desktopAvailable ?? true,
      device: props.device ?? 'phone',
      'onUpdate:device': (device: Device) => devices.push(device),
    },
  })
  return { wrapper, devices }
}

const buttonNamed = (wrapper: ReturnType<typeof toolbar>['wrapper'], name: string) => {
  const found = wrapper.findAll('button').find((candidate) => candidate.text() === name)
  if (found === undefined) throw new Error(`no button ${name}`)
  return found
}
const status = (wrapper: ReturnType<typeof toolbar>['wrapper']) => wrapper.get('.save-state')

describe('PortalToolbar', () => {
  it('names the address, the live state and the style in use', () => {
    const { wrapper } = toolbar()

    expect(wrapper.text()).toContain('altarpm.encomendo.com.br')
    expect(wrapper.text()).toContain('Em preparação')
    expect(wrapper.text()).toContain('Estilo da página: Custom')
    expect(wrapper.get('a').attributes('href')).toBe('https://altarpm.encomendo.com.br')
    expect(wrapper.get('a').attributes('target')).toBe('_blank')
  })

  it('says "No ar" and offers "Tirar do ar" instead of "Publicar" once published', () => {
    const { wrapper } = toolbar({ published: true })

    expect(wrapper.text()).toContain('No ar')
    expect(wrapper.text()).not.toContain('Em preparação')
    expect(() => buttonNamed(wrapper, 'Publicar')).toThrow('no button')
    expect(buttonNamed(wrapper, 'Tirar do ar').classes()).toContain('enc-button--quiet')
  })

  it('keeps the live state on the buttons row, so a phone can lay a live page out apart', () => {
    expect(toolbar({ published: true }).wrapper.get('.buttons').classes()).toContain('buttons--live')
    expect(toolbar().wrapper.get('.buttons').classes()).not.toContain('buttons--live')
  })

  it('makes "Publicar" the one primary action', () => {
    const { wrapper } = toolbar()

    expect(wrapper.findAll('.enc-button--primary').map((primary) => primary.text())).toEqual(['Publicar'])
  })

  it('has no "Abrir" without a safe address', () => {
    expect(toolbar({ address: undefined }).wrapper.find('a').exists()).toBe(false)
  })

  it.each([
    ['clean', ''],
    ['dirty', 'Alterações não salvas'],
    ['saving', 'Salvando…'],
    ['saved', 'Página da loja salva.'],
  ] as const)('says %s as "%s" in a live region', (saveState, text) => {
    const { wrapper } = toolbar({ saveState })

    expect(status(wrapper).attributes('role')).toBe('status')
    expect(status(wrapper).text()).toBe(text)
  })

  it('keeps an unsaved form apart from the live state: a published page with unsaved changes still says No ar', () => {
    const { wrapper } = toolbar({ saveState: 'dirty', published: true })

    expect(wrapper.text()).toContain('No ar')
    expect(wrapper.text()).toContain('Alterações não salvas')
  })

  it('shows the conflict line as an alert with "Recarregar", which asks to reload', async () => {
    const { wrapper } = toolbar({ saveState: 'conflict', conflict: 'Outra pessoa alterou esta página. Recarregue para ver a versão atual.' })

    const alert = wrapper.get('[role=alert]')
    expect(alert.text()).toContain('Outra pessoa alterou esta página.')
    await buttonNamed(wrapper, 'Recarregar').trigger('click')
    expect(wrapper.emitted('reload')).toHaveLength(1)
    expect(status(wrapper).text()).toBe('')
  })

  it('has no conflict line without a conflict', () => {
    const { wrapper } = toolbar()

    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Recarregar')
  })

  it('has the group "Tamanho da prévia" with "Computador" and "Celular", the chosen one pressed', () => {
    const { wrapper } = toolbar({ device: 'phone' })

    const group = wrapper.get('[role=group][aria-label="Tamanho da prévia"]')
    const buttons = group.findAll('button')
    expect(buttons.map((b) => b.text())).toEqual(['Computador', 'Celular'])
    expect(buttons.map((b) => b.attributes('aria-pressed'))).toEqual(['false', 'true'])
  })

  it('draws no device group where a desktop page does not fit', () => {
    const { wrapper } = toolbar({ desktopAvailable: false })

    expect(wrapper.find('[role=group][aria-label="Tamanho da prévia"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Computador')
    expect(wrapper.text()).not.toContain('Celular')
  })

  it('asks for the other device, and shows it pressed', async () => {
    const { wrapper, devices } = toolbar({ device: 'phone' })

    await buttonNamed(wrapper, 'Computador').trigger('click')
    expect(devices).toEqual(['desktop'])

    await wrapper.setProps({ device: 'desktop' })
    expect(buttonNamed(wrapper, 'Computador').attributes('aria-pressed')).toBe('true')
    expect(buttonNamed(wrapper, 'Celular').attributes('aria-pressed')).toBe('false')
  })

  it('has "Importar estilo" and "Exportar estilo" as secondary buttons, before "Tirar do ar", and asks for each', async () => {
    const { wrapper } = toolbar({ published: true })

    const names = wrapper.findAll('.buttons > *').map((control) => control.text())
    expect(names).toEqual(['Abrir', 'Copiar', 'Importar estilo', 'Exportar estilo', 'Tirar do ar', 'Ver prévia'])
    expect(buttonNamed(wrapper, 'Importar estilo').classes()).toContain('enc-button--secondary')
    expect(buttonNamed(wrapper, 'Exportar estilo').classes()).toContain('enc-button--secondary')
    await buttonNamed(wrapper, 'Importar estilo').trigger('click')
    await buttonNamed(wrapper, 'Exportar estilo').trigger('click')
    expect(wrapper.emitted('importStyle')).toHaveLength(1)
    expect(wrapper.emitted('exportStyle')).toHaveLength(1)
  })

  it('asks to copy, publish, take down and preview', async () => {
    const live = toolbar({ published: true })
    await buttonNamed(live.wrapper, 'Copiar').trigger('click')
    await buttonNamed(live.wrapper, 'Tirar do ar').trigger('click')
    await buttonNamed(live.wrapper, 'Ver prévia').trigger('click')
    expect(Object.keys(live.wrapper.emitted())).toEqual(expect.arrayContaining(['copy', 'unpublish', 'preview']))

    const draft = toolbar()
    await buttonNamed(draft.wrapper, 'Publicar').trigger('click')
    expect(draft.wrapper.emitted('publish')).toHaveLength(1)
  })

  it.each([
    [true, 'Endereço copiado.'],
    [false, 'Não foi possível copiar. Selecione o endereço e copie.'],
  ])('says what Copiar did (%s)', (copied, text) => {
    expect(toolbar({ copied }).wrapper.text()).toContain(text)
  })
})
