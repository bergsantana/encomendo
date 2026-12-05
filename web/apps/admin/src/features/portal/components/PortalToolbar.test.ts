import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import type { SaveState } from '../store'
import PortalToolbar from './PortalToolbar.vue'

function toolbar(props: { saveState?: SaveState; published?: boolean; conflict?: string | null; copied?: boolean | null; address?: string | undefined } = {}) {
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
    },
  })
  return { wrapper }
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

  it('makes "Publicar" the one primary action', () => {
    const { wrapper } = toolbar()

    expect(wrapper.findAll('.enc-button--primary').map((primary) => primary.text())).toEqual(['Publicar'])
  })

  it('heads the page with the title and the state badge beside it, the address and style under it', () => {
    const { wrapper } = toolbar({ published: true })

    expect(wrapper.get('h1').text()).toBe('Página da loja')
    expect(wrapper.get('.enc-page-header__title-row').text()).toContain('No ar')
    expect(wrapper.get('.enc-page-header__meta').text()).toContain('altarpm.encomendo.com.br')
    expect(wrapper.get('.enc-page-header__meta').text()).toContain('Estilo da página: Custom')
  })

  it('keeps the save state beside the address and style, apart from the badge in the title row', () => {
    const { wrapper } = toolbar({ saveState: 'dirty', published: true })

    expect(wrapper.get('.enc-page-header__meta').find('.save-state').text()).toBe('Alterações não salvas')
    expect(wrapper.get('.enc-page-header__title-row').text()).not.toContain('Alterações não salvas')
  })

  it('groups the address and publication actions in the header actions, in reading order', () => {
    const { wrapper } = toolbar({ published: true })

    const names = wrapper.findAll('.enc-page-header__actions > *').map((control) => control.text())
    expect(names).toEqual(['Abrir', 'Copiar', 'Ver prévia', 'Tirar do ar'])
  })

  it('leaves the device choice and the style file to the preview and the appearance group', () => {
    const { wrapper } = toolbar()

    expect(wrapper.text()).not.toContain('Computador')
    expect(wrapper.text()).not.toContain('Importar estilo')
    expect(wrapper.text()).not.toContain('Exportar estilo')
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
