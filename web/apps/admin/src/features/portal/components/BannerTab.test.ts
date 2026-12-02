import type { SectionState } from '@encomendo/storefront'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import type { HeroDraft } from '../form'
import { genericWords, motoField, motoWords, page } from '../testkit'
import BannerTab from './BannerTab.vue'

const empty: HeroDraft = { title: '', text: '', cta: '', label: '', focal: null, shade: null, panel: false }
const cover = { url: 'http://storage.test/photo/cover', expiresAt: '2026-12-02T12:00:00Z' }

function banner(options: { hero?: HeroDraft; styled?: boolean; withCover?: boolean; filter?: string; words?: typeof motoWords; state?: Partial<SectionState>; photoError?: string | null } = {}) {
  const wrapper: ReturnType<typeof mount> = mount(BannerTab, {
    props: {
      hero: options.hero ?? empty,
      storefront: page(options.withCover === true ? { cover } : {}),
      uploading: null,
      photoError: options.photoError ?? null,
      busy: false,
      styled: options.styled ?? true,
      state: { sections: { kits: true, build: true, tracking: true }, about: false, footer: false, fit: false, ...options.state },
      filterAttributeId: options.filter ?? '',
      attributes: [motoField],
      words: options.words ?? motoWords,
      issues: {},
      storeName: 'Alta RPM',
      description: 'Peças para a sua moto',
      'onUpdate:hero': (value: HeroDraft) => void wrapper.setProps({ hero: value }),
    },
  })
  return wrapper
}

describe('BannerTab', () => {
  it('orders the cover photo, then the words and the button, then how the text reads, with one Salvar', () => {
    const wrapper = banner()

    expect(wrapper.findAll('legend, h2').map((heading) => heading.text())).toEqual(['Foto de capa', 'Texto e botão', 'Leitura do texto'])
    expect(wrapper.findAll('button').filter((button) => button.text() === 'Salvar')).toHaveLength(1)
  })

  it('says on Padrão that the photo has no title or button, and not on a style', () => {
    const note = 'No estilo Padrão, a foto aparece abaixo do cabeçalho, sem título nem botão. Escolha um estilo em Identidade e cores para usar o banner completo.'

    expect(banner({ styled: false }).text()).toContain(note)
    expect(banner({ styled: true }).text()).not.toContain(note)
  })

  it('shows the framing only with a cover photo, and on the photo as saved', () => {
    expect(banner().text()).not.toContain('Enquadramento da foto de capa')

    const wrapper = banner({ withCover: true })
    expect(wrapper.text()).toContain('Enquadramento da foto de capa')
    expect(wrapper.get('.framing img').attributes('src')).toBe(cover.url)
  })

  it('offers the drafted filter\'s question as a destination, in the Modelo\'s words, and "Qual {campo}?" for another field', () => {
    const own = banner({ hero: { ...empty, cta: 'kits' }, filter: motoField.id, state: { fit: true } })
    expect(own.findAll('option').map((option) => option.text())).toContain('Qual a sua moto?')

    const generic = banner({ hero: { ...empty, cta: 'kits' }, filter: motoField.id, words: genericWords, state: { fit: true } })
    expect(generic.findAll('option').map((option) => option.text())).toContain('Qual Moto?')
  })

  it('shows a photo refusal as an alert', () => {
    expect(banner({ photoError: 'Esta foto passa de 5 MB.' }).get('[role=alert]').text()).toBe('Esta foto passa de 5 MB.')
  })

  it('fills the placeholders with the store name and description', () => {
    const wrapper = banner()

    expect(wrapper.find('input[placeholder="Alta RPM"]').exists()).toBe(true)
    expect(wrapper.find('input[placeholder="Peças para a sua moto"]').exists()).toBe(true)
  })
})
