import type { PortalPhotoSlot } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, describe, expect, it } from 'vitest'

import { type FooterDraft, footerDraft, type Issues } from '../form'
import { page, propOf } from '../testkit'
import FooterTab from './FooterTab.vue'

const plain = footerDraft(page())
const photo = { url: 'http://storage.test/photo/footer', expiresAt: '2026-12-02T12:00:00Z' }

interface Options {
  issues?: Issues
  withPhoto?: boolean
  whatsapp?: string | null
  address?: string
  canChangeWhatsapp?: boolean
}

// Focus tests need the form in the document.
enableAutoUnmount(afterEach)

function footer(model: FooterDraft = plain, options: Options = {}) {
  const emitted: { upload: unknown[]; remove: unknown[]; goto: unknown[]; save: unknown[] } = { upload: [], remove: [], goto: [], save: [] }
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { template: '<p />' } }, { path: '/configuracoes', name: 'settings', component: { template: '<p />' } }] })
  const wrapper: ReturnType<typeof mount> = mount(FooterTab, {
    attachTo: document.body,
    global: { plugins: [router] },
    props: {
      modelValue: model,
      storefront: page(options.withPhoto === true ? { footerImage: photo } : {}),
      uploading: null as PortalPhotoSlot | null,
      photoError: null,
      issues: options.issues ?? {},
      busy: false,
      whatsapp: options.whatsapp === undefined ? '(92) 99123-4567' : options.whatsapp,
      address: options.address ?? '',
      canChangeWhatsapp: options.canChangeWhatsapp ?? true,
      'onUpdate:modelValue': (value: FooterDraft) => void wrapper.setProps({ modelValue: value }),
      onUpload: (...args: unknown[]) => emitted.upload.push(args),
      onRemove: (...args: unknown[]) => emitted.remove.push(args),
      onGoto: (...args: unknown[]) => emitted.goto.push(args),
      onSave: () => emitted.save.push(true),
    },
  })
  return { wrapper, emitted }
}

type Wrapper = ReturnType<typeof footer>['wrapper']
const draft = (wrapper: Wrapper) => propOf<FooterDraft>(wrapper, 'modelValue')
const labelled = (wrapper: Wrapper, text: string) => {
  const found = wrapper.findAll('label').find((candidate) => candidate.text() === text)
  if (found === undefined) throw new Error(`no ${text}`)
  const id = found.attributes('for')
  return id === undefined ? found.get<HTMLInputElement>('input') : wrapper.get<HTMLInputElement>(`#${id}`)
}
const button = (wrapper: Wrapper, name: string) => {
  const found = wrapper.findAll('button').find((candidate) => candidate.attributes('aria-label') === name || candidate.text() === name)
  if (found === undefined) throw new Error(`no button ${name}`)
  return found
}

describe('FooterTab', () => {
  it('has the page switch off to begin with and one block per part, each with its own switch', () => {
    const { wrapper } = footer()

    expect(labelled(wrapper, 'Mostrar o rodapé').element.checked).toBe(false)
    expect(wrapper.findAll('legend').map((legend) => legend.text())).toEqual(['Logo ou nome', 'Sobre nós', 'Contato', 'Redes sociais', 'Imagem do rodapé', 'Destaque do rodapé'])
    for (const label of ['Mostrar logo ou nome', 'Mostrar sobre nós', 'Mostrar contato', 'Mostrar redes sociais']) expect(labelled(wrapper, label).element.checked).toBe(true)
  })

  it('turns the footer and each part on and off', async () => {
    const { wrapper } = footer()

    await labelled(wrapper, 'Mostrar o rodapé').setValue(true)
    await labelled(wrapper, 'Mostrar contato').setValue(false)

    expect(draft(wrapper)).toMatchObject({ visible: true, showContact: false, showBrand: true })
  })

  it('writes the text, the e-mail and the phone, with their errors beside them', async () => {
    const { wrapper } = footer(plain, { issues: { 'footer.about': 'Use um texto de até 300 caracteres.', 'footer.email': 'Confira o e-mail.', 'footer.phone': 'Confira o telefone: use DDD e 8 ou 9 dígitos.' } })

    await labelled(wrapper, 'Texto do sobre nós').setValue('Oficina\nde motos')
    await labelled(wrapper, 'E-mail').setValue('a@b.com.br')
    await labelled(wrapper, 'Telefone').setValue('(11) 98765-4321')

    expect(draft(wrapper)).toMatchObject({ about: 'Oficina\nde motos', email: 'a@b.com.br', phone: '(11) 98765-4321' })
    expect(wrapper.text()).toContain('Use um texto de até 300 caracteres.')
    expect(wrapper.text()).toContain('Confira o e-mail.')
    expect(wrapper.text()).toContain('Confira o telefone: use DDD e 8 ou 9 dígitos.')
    expect(wrapper.findAll('[aria-invalid=true]')).toHaveLength(3)
  })

  it('reads the WhatsApp and the address instead of asking for them, with where to change each', async () => {
    const { wrapper, emitted } = footer(plain, { address: 'Rua A, 1' })

    expect(wrapper.text()).toContain('WhatsApp da loja')
    expect(wrapper.text()).toContain('(92) 99123-4567')
    expect(wrapper.text()).toContain('Rua A, 1')
    expect(wrapper.findAll('a').find((link) => link.text() === 'Alterar em Configurações')?.attributes('href')).toBe('/configuracoes')
    await button(wrapper, 'Alterar em Informações').trigger('click')
    expect(emitted.goto).toEqual([['informacoes']])
  })

  it('says Não informado with no number or address, and hides the way to Configurações from a role that cannot open it', () => {
    const { wrapper } = footer(plain, { whatsapp: null, canChangeWhatsapp: false })

    expect(wrapper.text().match(/Não informado/g)).toHaveLength(2)
    expect(wrapper.findAll('a')).toHaveLength(0)
  })

  it('adds networks one by one without repeating, up to six, and removes one', async () => {
    const { wrapper } = footer()

    await button(wrapper, 'Adicionar rede').trigger('click')
    await button(wrapper, 'Adicionar rede').trigger('click')
    expect(draft(wrapper).social.map((link) => link.network)).toEqual(['instagram', 'facebook'])

    const networks = wrapper.findAll('fieldset.network')
    await networks[1]?.get('input').setValue('https://facebook.com/loja')
    expect(draft(wrapper).social[1]?.url).toBe('https://facebook.com/loja')

    for (let count = 0; count < 4; count++) await button(wrapper, 'Adicionar rede').trigger('click')
    expect(draft(wrapper).social).toHaveLength(6)
    expect((button(wrapper, 'Adicionar rede').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.text()).toContain('Use até 6 redes.')

    await button(wrapper, 'Remover rede 1').trigger('click')
    expect(draft(wrapper).social).toHaveLength(5)
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Subir')).toBe(false)
  })

  it('moves the focus after adding and removing a network', async () => {
    const { wrapper } = footer({ ...plain, social: [{ network: 'instagram', url: '' }, { network: 'facebook', url: '' }] })

    await button(wrapper, 'Remover rede 1').trigger('click')
    await flushPromises()
    expect(draft(wrapper).social.map((link) => link.network)).toEqual(['facebook'])
    expect(document.activeElement).toBe(wrapper.get('fieldset.network select').element)

    await button(wrapper, 'Remover rede 1').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(button(wrapper, 'Adicionar rede').element)

    await button(wrapper, 'Adicionar rede').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(wrapper.get('fieldset.network select').element)
  })

  it('shows the errors of a network next to its fields', () => {
    const { wrapper } = footer({ ...plain, social: [{ network: 'instagram', url: 'https://facebook.com/x' }, { network: 'instagram', url: 'https://instagram.com/x' }] }, {
      issues: { 'footer.social[0].url': 'Use um endereço do Instagram.', 'footer.social[1].network': 'Esta rede já está na lista.' },
    })

    expect(wrapper.text()).toContain('Use um endereço do Instagram.')
    expect(wrapper.text()).toContain('Esta rede já está na lista.')
  })

  it('sends the photo up through its own slot and names it, without the image options until there is one', async () => {
    const { wrapper, emitted } = footer()
    expect(wrapper.text()).not.toContain('Faixa acima do rodapé')

    const input = wrapper.get('input[type=file]')
    const file = new File(['x'], 'rodape.png', { type: 'image/png' })
    Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
    await input.trigger('change')

    expect(emitted.upload).toEqual([['footer', file]])
    expect(wrapper.find('label[for]').exists()).toBe(true)
    expect(wrapper.findAll('label').some((label) => label.text() === 'Enviar imagem do rodapé')).toBe(true)
  })

  it('offers the photo\'s use, its point and, as a background, its shade, once it is there', async () => {
    const { wrapper } = footer(plain, { withPhoto: true })

    expect(wrapper.get('img[alt="Imagem do rodapé atual"]').attributes('src')).toBe(photo.url)
    expect(labelled(wrapper, 'Faixa acima do rodapé').element.checked).toBe(true)
    expect(wrapper.findAll('legend').map((legend) => legend.text())).toContain('Enquadramento da imagem do rodapé')
    expect(wrapper.find('input[type=range]').exists()).toBe(false)

    await labelled(wrapper, 'Fundo do rodapé').setValue(true)
    expect(draft(wrapper).imageMode).toBe('background')
    await wrapper.get('input[type=range]').setValue('70')

    expect(draft(wrapper).imageShade).toBe(70)
    expect(wrapper.text()).toContain('70%')
    expect(wrapper.get('input[type=range]').attributes('min')).toBe('30')
    expect(wrapper.get('input[type=range]').attributes('max')).toBe('80')
  })

  it('writes the words over the photo only for the banner, with their errors beside them', async () => {
    const { wrapper } = footer(plain, { withPhoto: true, issues: { 'footer.bannerTitle': 'Use um texto de até 80 caracteres.', 'footer.bannerText': 'Use um texto de até 240 caracteres.' } })

    await labelled(wrapper, 'Título sobre a foto').setValue('Você recebe orientação.')
    await labelled(wrapper, 'Texto sobre a foto').setValue('Videoaulas e suporte.')

    expect(draft(wrapper)).toMatchObject({ bannerTitle: 'Você recebe orientação.', bannerText: 'Videoaulas e suporte.' })
    expect(wrapper.text()).toContain('Use um texto de até 80 caracteres.')
    expect(wrapper.text()).toContain('Use um texto de até 240 caracteres.')
    expect(wrapper.find('textarea[aria-invalid=true]').exists()).toBe(true)

    await labelled(wrapper, 'Fundo do rodapé').setValue(true)

    expect(wrapper.text()).not.toContain('Título sobre a foto')
    expect(wrapper.text()).not.toContain('Texto sobre a foto')
  })

  it('has no words over the photo before there is a photo', () => {
    const { wrapper } = footer()

    expect(wrapper.text()).not.toContain('Título sobre a foto')
  })

  it('writes the highlight, which needs no photo, with its errors beside each field', async () => {
    const { wrapper } = footer(plain, { issues: { 'footer.highlightTitle': 'Use um texto de até 40 caracteres.', 'footer.highlightNote': 'Use um texto de até 200 caracteres.' } })
    expect(labelled(wrapper, 'Mostrar destaque').element.checked).toBe(false)

    await labelled(wrapper, 'Mostrar destaque').setValue(true)
    await labelled(wrapper, 'Título do destaque').setValue('Preparado sob encomenda')
    await labelled(wrapper, 'Texto do destaque').setValue('Até 14 dias úteis.')
    await labelled(wrapper, 'Observação').setValue('Sábados não contam.')

    expect(draft(wrapper)).toMatchObject({
      showHighlight: true,
      highlightTitle: 'Preparado sob encomenda',
      highlightText: 'Até 14 dias úteis.',
      highlightNote: 'Sábados não contam.',
    })
    expect(wrapper.text()).toContain('Use um texto de até 40 caracteres.')
    expect(wrapper.text()).toContain('Use um texto de até 200 caracteres.')
  })

  it('saves with the one button', async () => {
    const { wrapper, emitted } = footer()

    await wrapper.get('form').trigger('submit')

    expect(emitted.save).toEqual([true])
    expect(wrapper.findAll('button').filter((candidate) => candidate.text() === 'Salvar')).toHaveLength(1)
  })
})
