import type { CatalogDisplay, StoreItem, StoreKit, StorePageFooter, StorePageHeader } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import ItemCard from './ItemCard.vue'
import KitCard from './KitCard.vue'
import KitDetail from './KitDetail.vue'
import StoreFooter from './StoreFooter.vue'
import StoreHeader from './StoreHeader.vue'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const display = (overrides: Partial<CatalogDisplay> = {}): CatalogDisplay => ({ priority: 'cash', showCash: true, showInstallments: true, showInstallmentTotal: true, ...overrides })
const inquiry = 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Quero%20consultar%20o%20pre%C3%A7o%20de%20Capa.'

function item(overrides: Partial<StoreItem> = {}): StoreItem {
  return { id: 'it-1', name: 'Capa de banco', price: brl(8000), priceOnRequest: false, readyDays: 4, fitsValueIds: [], options: [], photos: [], ...overrides }
}

function kit(overrides: Partial<StoreKit> = {}): StoreKit {
  return {
    id: 'kit-1',
    name: 'Kit Pro',
    price: brl(90000),
    priceOnRequest: false,
    singleItemsTotal: brl(100000),
    discount: brl(10000),
    swapDiscount: 'keep',
    totalDays: 10,
    fitsValueIds: [],
    photos: [],
    items: [{ itemId: 'it-1', name: 'Banco', quantity: 1, unitPrice: brl(100000), readyDays: 8, swappable: false, alternatives: [], options: [] }],
    ...overrides,
  }
}

const onRequestItem = (overrides: Partial<StoreItem> = {}) => item({ price: undefined, priceOnRequest: true, ...overrides })
const onRequestKit = (overrides: Partial<StoreKit> = {}) => kit({ price: undefined, priceOnRequest: true, discount: undefined, ...overrides })

describe('StoreHeader with a "Cabeçalho"', () => {
  const header = (overrides: Partial<StorePageHeader> = {}): StorePageHeader => ({ brand: 'logo_name', links: [], cartLabel: 'Carrinho', ...overrides })
  const links = [
    { label: 'Kits', target: 'kits' as const },
    { label: 'Sobre', target: 'about' as const },
    { label: 'Contato', target: 'footer' as const },
  ]

  it('is exactly today\'s header without one: no links, no cart', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta RPM', colour: 'azul', cartCount: 3 } })

    expect(wrapper.find('nav').exists()).toBe(false)
    expect(wrapper.find('.store-header__cart').exists()).toBe(false)
    expect(wrapper.classes()).not.toContain('store-header--nav')
    expect(wrapper.attributes('data-edit-group')).toBe('cabecalho')
  })

  it.each([0, 1, 2, 3])('shows %i links as real links to their section', (count) => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta RPM', header: header({ links: links.slice(0, count) }) } })

    const nav = wrapper.find('nav[aria-label="Seções da loja"]')
    expect(nav.exists()).toBe(count > 0)
    expect(wrapper.findAll('nav a').map((a) => a.text())).toEqual(links.slice(0, count).map((link) => link.label))
    if (count > 0) expect(wrapper.findAll('nav a')[0]?.attributes('href')).toBe('#kits')
  })

  it('uses the hrefs the app gives, and emits section on a plain click only', async () => {
    const wrapper = mount(StoreHeader, {
      props: { name: 'Alta RPM', header: header({ links }), sectionHrefs: { kits: '/?secao=kits' } },
    })
    const kits = wrapper.get('nav a')

    expect(kits.attributes('href')).toBe('/?secao=kits')
    await kits.trigger('click')
    expect(wrapper.emitted('section')).toEqual([['kits']])
    await kits.trigger('click', { ctrlKey: true })
    expect(wrapper.emitted('section')).toHaveLength(1)
  })

  it('draws the cart as an icon named by its words, with the count in words', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta', header: header({ cart: 'icon', cartLabel: 'Sacola' }), cartCount: 3, cartHref: '/pedido' } })

    const cart = wrapper.get('a.store-header__cart')
    expect(cart.attributes('href')).toBe('/pedido')
    expect(cart.text()).toContain('Sacola')
    expect(cart.text()).toContain('3 itens')
    expect(cart.get('.enc-visually-hidden').text()).toBe('Sacola')
    expect(cart.find('.store-header__cart-words').exists()).toBe(false)
  })

  it('draws the cart as icon and words, or as words only', () => {
    const both = mount(StoreHeader, { props: { name: 'Alta', header: header({ cart: 'icon_text' }), cartCount: 1, cartHref: '/pedido' } })
    const text = mount(StoreHeader, { props: { name: 'Alta', header: header({ cart: 'text', cartLabel: '' }), cartHref: '/pedido' } })

    expect(both.get('.store-header__cart-words').text()).toBe('Carrinho')
    expect(both.find('.store-header__cart svg').exists()).toBe(true)
    expect(both.get('.store-header__cart').text()).toContain('1 item')
    expect(both.get('.store-header__cart').text()).not.toContain('1 itens')
    expect(text.get('.store-header__cart').text()).toBe('Carrinho')
    // The icon of a text cart is drawn for the phone only (CSS); it is never read aloud.
    expect(text.get('.store-header__cart svg').attributes('aria-hidden')).toBe('true')
  })

  it('shows no count badge for an empty cart, and no cart when the owner chose none', () => {
    const empty = mount(StoreHeader, { props: { name: 'Alta', header: header({ cart: 'icon' }), cartCount: 0, cartHref: '/pedido' } })
    const none = mount(StoreHeader, { props: { name: 'Alta', header: header(), cartCount: 2 } })

    expect(empty.find('.store-header__count').exists()).toBe(false)
    expect(none.find('.store-header__cart').exists()).toBe(false)
  })

  it('is a button that emits cart when there is no href (the editor\'s preview), and a link that emits it on a plain click', async () => {
    const button = mount(StoreHeader, { props: { name: 'Alta', header: header({ cart: 'text' }) } })
    const anchor = mount(StoreHeader, { props: { name: 'Alta', header: header({ cart: 'text' }), cartHref: '/pedido' } })

    await button.get('button.store-header__cart').trigger('click')
    await anchor.get('a.store-header__cart').trigger('click')
    expect(button.emitted('cart')).toHaveLength(1)
    expect(anchor.emitted('cart')).toHaveLength(1)
  })

  it('keeps the cart, "Falar com a loja" and the menu in one group, and draws two identical links without a key clash', () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    const wrapper = mount(StoreHeader, {
      props: {
        name: 'Alta',
        tone: 'graphite',
        whatsappUrl: 'https://wa.me/5511987654321',
        header: header({ cart: 'text', links: [{ label: 'Kits', target: 'kits' }, { label: 'Kits', target: 'kits' }] }),
        cartHref: '/pedido',
      },
    })

    expect(wrapper.findAll('.store-header__links a')).toHaveLength(2)
    const group = wrapper.get('.store-header__actions')
    expect(group.find('.store-header__cart').exists()).toBe(true)
    expect(group.find('.store-header__talk').exists()).toBe(true)
    expect(group.find('.store-header__menu').exists()).toBe(true)
    expect(warn.mock.calls.flat().join(' ')).not.toContain('Duplicate keys')
    warn.mockRestore()
  })

  it('shows the logo only, keeping the name for screen readers', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta RPM', logoUrl: '/api/v1/store/photos/logo', header: header({ brand: 'logo' }), description: 'Peças' } })

    expect(wrapper.get('img').attributes('alt')).toBe('')
    expect(wrapper.get('h1').classes()).toContain('enc-visually-hidden')
    expect(wrapper.text()).not.toContain('Peças')
  })

  it('shows the name when "só logo" has no logo, and neither initials nor logo for "só nome"', () => {
    const noLogo = mount(StoreHeader, { props: { name: 'Alta RPM', header: header({ brand: 'logo' }) } })
    const nameOnly = mount(StoreHeader, { props: { name: 'Alta RPM', logoUrl: '/api/v1/store/photos/logo', header: header({ brand: 'name' }) } })

    expect(noLogo.get('h1').classes()).not.toContain('enc-visually-hidden')
    expect(noLogo.find('.store-header__initials').exists()).toBe(false)
    expect(nameOnly.find('img').exists()).toBe(false)
    expect(nameOnly.find('.store-header__initials').exists()).toBe(false)
    expect(nameOnly.get('h1').text()).toBe('Alta RPM')
  })

  it('shows the logo and the name (or the initials) for "logo e nome"', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'alta rpm', header: header() } })

    expect(wrapper.text()).toContain('AR')
    expect(wrapper.get('h1').text()).toBe('alta rpm')
  })

  it('shows tenant text as text', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta', header: header({ links: [{ label: '<b>x</b>', target: 'kits' }], cart: 'text', cartLabel: '<i>c</i>' }), cartHref: '/pedido' } })

    expect(wrapper.find('b').exists()).toBe(false)
    expect(wrapper.find('i').exists()).toBe(false)
    expect(wrapper.get('nav a').text()).toBe('<b>x</b>')
  })
})

describe('StoreFooter', () => {
  const full: StorePageFooter = {
    brand: true,
    about: 'Oficina de motos.\nDesde 2010.',
    contact: { email: 'oi@alta.com.br', phone: '11987654321', whatsappUrl: 'https://wa.me/5511987654321', address: 'Rua das Flores, 10' },
    social: [
      { network: 'instagram', url: 'https://www.instagram.com/alta' },
      { network: 'site', url: 'https://alta.com.br' },
    ],
  }

  it('shows every part: brand, about with its line breaks, contact and social links', () => {
    const wrapper = mount(StoreFooter, { props: { footer: full, name: 'Alta RPM', brand: 'name' } })

    expect(wrapper.element.tagName).toBe('FOOTER')
    expect(wrapper.attributes('id')).toBe('rodape')
    expect(wrapper.attributes('data-edit-group')).toBe('rodape')
    expect(wrapper.text()).toContain('Alta RPM')
    expect(wrapper.text()).toContain('Oficina de motos.\nDesde 2010.')
    expect(wrapper.get('a[href="mailto:oi@alta.com.br"]').text()).toBe('oi@alta.com.br')
    expect(wrapper.get('a[href="tel:+5511987654321"]').text()).toBe('(11) 98765-4321')
    expect(wrapper.get('a[href="https://wa.me/5511987654321"]').attributes('rel')).toBe('noopener noreferrer')
    expect(wrapper.text()).toContain('Rua das Flores, 10')
    const instagram = wrapper.get('a[aria-label="Instagram da loja (abre em nova aba)"]')
    expect(instagram.attributes('href')).toBe('https://www.instagram.com/alta')
    expect(instagram.attributes('target')).toBe('_blank')
    expect(wrapper.find('a[aria-label="Site da loja (abre em nova aba)"]').exists()).toBe(true)
  })

  it('formats a ten digit phone as a landline', () => {
    const wrapper = mount(StoreFooter, { props: { footer: { brand: false, social: [], contact: { phone: '1134567890' } }, name: 'Alta' } })

    expect(wrapper.get('a[href^="tel:"]').text()).toBe('(11) 3456-7890')
  })

  it('draws nothing for an absent part: only the about, no contact or social sections', () => {
    const wrapper = mount(StoreFooter, { props: { footer: { brand: false, about: 'Só o texto.', social: [] }, name: 'Alta' } })

    expect(wrapper.text()).toBe('Só o texto.')
    expect(wrapper.find('section[aria-labelledby]').exists()).toBe(false)
    expect(wrapper.find('ul').exists()).toBe(false)
    expect(wrapper.find('img').exists()).toBe(false)
  })

  it('draws nothing at all for a footer with nothing left', () => {
    const wrapper = mount(StoreFooter, { props: { footer: { brand: false, social: [] }, name: 'Alta' } })

    expect(wrapper.find('footer').exists()).toBe(false)
  })

  it('drops an address, a phone or an e-mail that does not parse, and a social link that is not https', () => {
    const wrapper = mount(StoreFooter, {
      props: {
        footer: {
          brand: false,
          contact: { email: 'not an email', phone: '123', whatsappUrl: 'https://evil.example/x' },
          social: [
            { network: 'instagram', url: 'javascript:alert(1)' },
            { network: 'facebook', url: 'http://facebook.com/x' },
            { network: 'x', url: 'https://user:pw@x.com/a' },
          ],
        },
        name: 'Alta',
      },
    })

    expect(wrapper.find('footer').exists()).toBe(false)
  })

  it('shows the logo with the name as its text, or the logo alone named by its alt', () => {
    const both = mount(StoreFooter, { props: { footer: { brand: true, social: [] }, name: 'Alta', logoUrl: '/api/v1/store/photos/logo', brand: 'logo_name' } })
    const logoOnly = mount(StoreFooter, { props: { footer: { brand: true, social: [] }, name: 'Alta', logoUrl: '/api/v1/store/photos/logo', brand: 'logo' } })

    expect(both.get('img').attributes('alt')).toBe('')
    expect(both.text()).toContain('Alta')
    expect(logoOnly.get('img').attributes('alt')).toBe('Logo de Alta')
    expect(logoOnly.text()).not.toContain('Alta')
  })

  it('puts the photo above the footer as a banner, framed on its focal point', () => {
    const wrapper = mount(StoreFooter, {
      props: { footer: { brand: true, social: [], image: { url: '/api/v1/store/photos/f1', mode: 'banner', focalPoint: { x: 20, y: 80 } } }, name: 'Alta' },
    })

    const banner = wrapper.get('.store-footer__banner')
    expect(banner.attributes('src')).toBe('/api/v1/store/photos/f1')
    expect(banner.attributes('style')).toContain('object-position: 20% 80%')
    expect(wrapper.find('.store-footer__shade').exists()).toBe(false)
  })

  describe('the words over the banner photo', () => {
    const banner = (image: Partial<NonNullable<StorePageFooter['image']>>, extra: Partial<StorePageFooter> = {}) =>
      mount(StoreFooter, { props: { footer: { brand: false, social: [], image: { url: '/api/v1/store/photos/f1', mode: 'banner', ...image }, ...extra }, name: 'Alta' } })

    it('draws the title and the text as real text over the decorative photo, line breaks kept', () => {
      const wrapper = banner({ title: ' Você recebe orientação. ', text: 'Videoaulas.\nSuporte.' })

      expect(wrapper.get('h2.store-footer__words-title').text()).toBe('Você recebe orientação.')
      expect(wrapper.get('.store-footer__words-text').text()).toBe('Videoaulas.\nSuporte.')
      const photo = wrapper.get('.store-footer__banner')
      expect(photo.attributes('alt')).toBe('')
      expect(photo.attributes('loading')).toBe('lazy')
      expect(photo.attributes('decoding')).toBe('async')
      expect(wrapper.get('footer').attributes('data-edit-group')).toBe('rodape')
      expect(wrapper.get('footer').attributes('id')).toBe('rodape')
    })

    it('draws only the part that was written, and no words block for none', () => {
      expect(banner({ title: 'Só o título' }).find('.store-footer__words-text').exists()).toBe(false)
      expect(banner({ text: 'Só o texto' }).find('.store-footer__words-title').exists()).toBe(false)
      const bare = banner({ title: '  ', text: '' })
      expect(bare.find('.store-footer__words').exists()).toBe(false)
      expect(bare.find('.store-footer__scrim').exists()).toBe(false)
    })

    it('keeps the scrim under the words at 60 % or more, whatever the shade', () => {
      const scrim = (shade?: number) => banner({ title: 'T', shade }).get('.store-footer__scrim').attributes('style')

      expect(scrim()).toContain('opacity: 0.6')
      expect(scrim(30)).toContain('opacity: 0.6')
      expect(scrim(75)).toContain('opacity: 0.75')
      expect(scrim(95)).toContain('opacity: 0.8')
      expect(banner({ title: 'T' }).get('.store-footer__scrim').attributes('aria-hidden')).toBe('true')
    })

    it('ignores words on a background photo', () => {
      const wrapper = mount(StoreFooter, {
        props: { footer: { brand: true, social: [], image: { url: '/api/v1/store/photos/f1', mode: 'background', title: 'Fora', text: 'Fora' } }, name: 'Alta' },
      })

      expect(wrapper.text()).not.toContain('Fora')
      expect(wrapper.find('.store-footer__words').exists()).toBe(false)
    })
  })

  describe('the highlight band', () => {
    const band = (highlight: NonNullable<StorePageFooter['highlight']>, extra: Partial<StorePageFooter> = {}) =>
      mount(StoreFooter, { props: { footer: { brand: false, social: [], highlight, ...extra }, name: 'Alta' } })

    it('draws the title, the text and the note, with no photo and no other part', () => {
      const wrapper = band({ title: 'Preparado sob encomenda', text: 'Até 14 dias úteis.', fineprint: 'Sábados não contam.' })

      expect(wrapper.find('footer#rodape').exists()).toBe(true)
      expect(wrapper.get('h2.store-footer__highlight-title').text()).toBe('Preparado sob encomenda')
      expect(wrapper.get('.store-footer__highlight-text').text()).toBe('Até 14 dias úteis.')
      expect(wrapper.get('.store-footer__highlight-note').text()).toBe('Sábados não contam.')
      expect(wrapper.get('section').attributes('aria-labelledby')).toBe(wrapper.get('h2').attributes('id'))
      expect(wrapper.find('.store-footer__ground').exists()).toBe(false)
    })

    it('sets the title and the text apart only when there are both, and never draws an empty part', () => {
      expect(band({ title: 'A', text: 'B' }).find('.store-footer__highlight-body--pair').exists()).toBe(true)
      const titleOnly = band({ title: 'A' })
      expect(titleOnly.find('.store-footer__highlight-body--pair').exists()).toBe(false)
      expect(titleOnly.find('.store-footer__highlight-text').exists()).toBe(false)
      expect(titleOnly.find('.store-footer__highlight-note').exists()).toBe(false)
      expect(band({ text: 'B' }).find('.store-footer__highlight-title').exists()).toBe(false)
    })

    it('draws nothing for a note alone', () => {
      expect(band({ fineprint: 'Só a nota' }).find('footer').exists()).toBe(false)
    })

    it('comes after the photo and before the columns', () => {
      const wrapper = band({ title: 'A' }, { brand: true, about: 'Oficina.', image: { url: '/api/v1/store/photos/f1', mode: 'banner' } })

      const order = ['.store-footer__photo', '.store-footer__highlight', '.store-footer__ground'].map((selector) => wrapper.get(selector).element)
      const children = [...wrapper.get('footer').element.children]
      expect(order.map((element) => children.indexOf(element))).toEqual([0, 1, 2])
    })

    it('takes the footer colours and keeps the note in the footer ink, not at a lower opacity', () => {
      const wrapper = band({ title: 'A', fineprint: 'Nota' })

      expect(wrapper.get('.store-footer__highlight-note').attributes('style')).toBeUndefined()
      expect(wrapper.get('.store-footer__highlight').attributes('style')).toBeUndefined()
    })
  })

  it('puts the photo behind the footer under a black shade, 60 % when none is set', () => {
    const plain = mount(StoreFooter, { props: { footer: { brand: true, social: [], image: { url: '/api/v1/store/photos/f1', mode: 'background' } }, name: 'Alta' } })
    const dark = mount(StoreFooter, { props: { footer: { brand: true, social: [], image: { url: '/api/v1/store/photos/f1', mode: 'background', shade: 80 } }, name: 'Alta' } })

    expect(plain.classes()).toContain('store-footer--photo')
    expect(plain.get('.store-footer__shade').attributes('style')).toContain('opacity: 0.6')
    expect(dark.get('.store-footer__shade').attributes('style')).toContain('opacity: 0.8')
  })

  it('clamps the photo shade to 30 to 80 %', () => {
    const photo = (shade: number) => mount(StoreFooter, { props: { footer: { brand: true, social: [], image: { url: '/api/v1/store/photos/f1', mode: 'background', shade } }, name: 'Alta' } })

    expect(photo(0).get('.store-footer__shade').attributes('style')).toContain('opacity: 0.3')
    expect(photo(95).get('.store-footer__shade').attributes('style')).toContain('opacity: 0.8')
  })

  it('draws no empty block for a banner photo with no words, and nothing for a background photo with no words', () => {
    const banner = mount(StoreFooter, { props: { footer: { brand: false, social: [], image: { url: '/api/v1/store/photos/f1', mode: 'banner' } }, name: 'Alta' } })
    const behind = mount(StoreFooter, { props: { footer: { brand: false, social: [], image: { url: '/api/v1/store/photos/f1', mode: 'background' } }, name: 'Alta' } })

    expect(banner.find('footer#rodape').exists()).toBe(true)
    expect(banner.find('.store-footer__banner').exists()).toBe(true)
    expect(banner.find('.store-footer__ground').exists()).toBe(false)
    expect(behind.find('footer').exists()).toBe(false)
  })

  it.each([
    'a@b.com?bcc=x@y.com',
    'a@b.com&subject=x',
    'a%40b@c.com',
    'a/b@c.com',
    'a@b.com#x',
    'a,x@y.com@b.com',
    'a;b@c.com',
    'a<b>@c.com',
    'a"b@c.com',
    'a\\b@c.com',
    'a b@c.com',
    'a\tb@c.com',
  ])('does not make a mailto link of %j', (email) => {
    const wrapper = mount(StoreFooter, { props: { footer: { brand: true, social: [], contact: { email } }, name: 'Alta' } })

    expect(wrapper.find('a[href^="mailto:"]').exists()).toBe(false)
    expect(wrapper.html()).not.toContain('mailto:')
  })

  it('refuses a photo from another host', () => {
    const wrapper = mount(StoreFooter, { props: { footer: { brand: true, social: [], image: { url: '//evil.example/x.png', mode: 'banner' } }, name: 'Alta' } })

    expect(wrapper.find('img').exists()).toBe(false)
  })
})

describe('the price of an item card', () => {
  it('shows the price and "Adicionar" as it always did', () => {
    const wrapper = mount(ItemCard, { props: { item: item(), quantity: 0 } })

    expect(wrapper.text()).toContain('R$')
    expect(wrapper.find('button[aria-label="Adicionar Capa de banco"]').exists()).toBe(true)
  })

  it('shows "Preço sob consulta" and "Consultar produto", never R$ 0,00, and cannot be added', () => {
    const wrapper = mount(ItemCard, { props: { item: onRequestItem({ inquiryUrl: inquiry }), quantity: 0 } })

    expect(wrapper.text()).toContain('Preço sob consulta')
    expect(wrapper.text()).not.toContain('R$')
    const link = wrapper.get('a')
    expect(link.attributes('href')).toBe(inquiry)
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('aria-label')).toBe('Consultar produto Capa de banco (abre em nova aba)')
    expect(wrapper.find('button[aria-label^="Adicionar"], [role="group"]').exists()).toBe(false)
  })

  it('says to ask the store when there is no number to ask, and still has no button', () => {
    const wrapper = mount(ItemCard, { props: { item: onRequestItem(), quantity: 0 } })

    expect(wrapper.text()).toContain('Consulte a loja pelos contatos desta página.')
    expect(wrapper.find('a').exists()).toBe(false)
    expect(wrapper.find('button[aria-label^="Adicionar"], [role="group"]').exists()).toBe(false)
  })

  it('hides the price in the card but keeps the product for sale when the owner turns the price off', () => {
    const wrapper = mount(ItemCard, { props: { item: item(), quantity: 0, display: display({ showCash: false }) } })

    expect(wrapper.text()).toContain('Preço na revisão do pedido')
    expect(wrapper.text()).not.toContain('R$')
    expect(wrapper.find('button[aria-label="Adicionar Capa de banco"]').exists()).toBe(true)
  })

  it('shows "Preço indisponível" and no buy button for a product with no price and no flag', () => {
    const wrapper = mount(ItemCard, { props: { item: item({ price: undefined }), quantity: 0 } })

    expect(wrapper.text()).toContain('Preço indisponível')
    expect(wrapper.text()).not.toContain('R$')
    expect(wrapper.find('button[aria-label^="Adicionar"], [role="group"]').exists()).toBe(false)
  })
})

describe('the price of a kit', () => {
  it('shows the price and the saving, and hides the saving with the price', () => {
    const shown = mount(KitCard, { props: { kit: kit(), words } })
    const hidden = mount(KitCard, { props: { kit: kit(), words, display: display({ showCash: false }) } })

    expect(shown.text()).toContain('Economize')
    expect(hidden.text()).toContain('Preço na revisão do pedido')
    expect(hidden.text()).not.toContain('Economize')
    expect(hidden.text()).not.toContain('R$')
  })

  it('shows a kit on request without a price or a saving, with "Ver kit" still opening it', async () => {
    const wrapper = mount(KitCard, { props: { kit: onRequestKit({ inquiryUrl: inquiry }), words } })

    expect(wrapper.text()).toContain('Preço sob consulta')
    expect(wrapper.text()).not.toContain('R$')
    expect(wrapper.text()).not.toContain('Economize')
    expect(wrapper.get('a').attributes('href')).toBe(inquiry)
    await wrapper.get('button[aria-label="Ver kit Kit Pro"]').trigger('click')
    expect(wrapper.emitted('open')).toEqual([['kit-1']])
  })

  it('has no "Adicionar ao pedido" on the detail of a kit on request, and the inquiry link instead', () => {
    const wrapper = mount(KitDetail, { props: { kit: onRequestKit({ inquiryUrl: inquiry }), words, swaps: [], picks: [] } })

    expect(wrapper.text()).toContain('Preço sob consulta')
    expect(wrapper.text()).not.toContain('R$')
    expect(wrapper.text()).not.toContain('Separados')
    expect(wrapper.find('a[href^="https://wa.me/"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('Adicionar ao pedido')
  })

  it('shows "Kit: R$ …" and "Separados" on the detail, and neither when the owner hides prices', () => {
    const shown = mount(KitDetail, { props: { kit: kit(), words, swaps: [], picks: [] } })
    const hidden = mount(KitDetail, { props: { kit: kit(), words, swaps: [], picks: [], display: display({ showCash: false }) } })

    expect(shown.text()).toMatch(/Kit:\s*R\$/)
    expect(shown.text()).toContain('Separados')
    expect(hidden.text()).toContain('Preço na revisão do pedido')
    expect(hidden.text()).not.toContain('Separados')
    expect(hidden.text()).toContain('Adicionar ao pedido')
  })
})
