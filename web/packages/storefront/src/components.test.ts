import type { ClientOrder, Pix, StoreFilter, StoreInfo, StoreItem, StoreKit, StoreQuote, StoreWords } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import AboutStore from './components/AboutStore.vue'
import CartBar from './components/CartBar.vue'
import FitsStep from './components/FitsStep.vue'
import ItemCard from './components/ItemCard.vue'
import ItemDetail from './components/ItemDetail.vue'
import KitCard from './components/KitCard.vue'
import KitDetail from './components/KitDetail.vue'
import OptionsSheet from './components/OptionsSheet.vue'
import OrderSummary from './components/OrderSummary.vue'
import PaymentBlock from './components/PaymentBlock.vue'
import StoreHeader from './components/StoreHeader.vue'
import SwapSheet from './components/SwapSheet.vue'
import TrackingItems from './components/TrackingItems.vue'
import TrackingSteps from './components/TrackingSteps.vue'

/** fail stops a test whose fixture is wrong. */
function fail(): never {
  throw new Error('the fixture has no item')
}

const brl = (cents: number) => ({ cents, currency: 'BRL' })
/**
 * read is what a person sees: every text node of the element joined by one
 * space (block elements put no whitespace between them in `textContent`), with
 * the no-break space Intl puts after "R$" made a plain one.
 */
function read(wrapper: { element: Element }): string {
  const walker = document.createTreeWalker(wrapper.element, NodeFilter.SHOW_TEXT)
  const parts: string[] = []
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) parts.push(node.textContent ?? '')
  return parts.join(' ').replaceAll('\u00a0', ' ').replaceAll(/\s+/g, ' ').trim()
}

const motos: StoreWords = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const generic: StoreWords = { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null }

const color = { id: 'opt-1', name: 'Cor da costura', required: true, choices: [
  { id: 'ch-red', label: 'Vermelha', extraPrice: brl(5000), extraDays: 2 },
  { id: 'ch-black', label: 'Preta', extraPrice: brl(0), extraDays: 0 },
] }

function kit(overrides: Partial<StoreKit> = {}): StoreKit {
  return {
    id: 'kit-1',
    name: 'Kit Pro',
    description: 'Tudo para a sua moto.',
    price: brl(90000),
    priceOnRequest: false,
    singleItemsTotal: brl(100000),
    discount: brl(10000),
    swapDiscount: 'keep',
    totalDays: 10,
    fitsValueIds: [],
    photos: [{ url: '/api/v1/store/photos/p1' }],
    items: [
      {
        itemId: 'it-1',
        name: 'Escapamento',
        quantity: 1,
        unitPrice: brl(60000),
        readyDays: 5,
        swappable: true,
        alternatives: [
          { itemId: 'alt-1', name: 'Escapamento Plus', unitPrice: brl(72000), readyDays: 8, kitPrice: brl(102000), kitTotalDays: 12 },
          { itemId: 'alt-2', name: 'Escapamento Eco', unitPrice: brl(50000), readyDays: 5, kitPrice: brl(86000), kitTotalDays: 10 },
          { itemId: 'alt-3', name: 'Escapamento Igual', unitPrice: brl(60000), readyDays: 5, kitPrice: brl(90000), kitTotalDays: 10 },
        ],
        options: [color],
      },
      { itemId: 'it-2', name: 'Filtro', quantity: 2, unitPrice: brl(20000), readyDays: 3, swappable: false, alternatives: [], options: [] },
    ],
    ...overrides,
  }
}

function item(overrides: Partial<StoreItem> = {}): StoreItem {
  return {
    id: 'it-9',
    name: 'Capacete',
    price: brl(45000),
    priceOnRequest: false,
    readyDays: 4,
    fitsValueIds: [],
    options: [],
    photos: [{ url: '/api/v1/store/photos/p9' }],
    ...overrides,
  }
}

function quote(overrides: Partial<StoreQuote> = {}): StoreQuote {
  return {
    lines: [
      { kit: { id: 'kit-1', name: 'Kit Pro' }, price: brl(90000), items: [{ name: 'Escapamento', quantity: 1, unitPrice: brl(60000), options: ['Cor da costura: Vermelha'], readyNow: false }, { name: 'Filtro', quantity: 2, unitPrice: brl(20000), options: [], readyNow: false }] },
      { price: brl(90000), items: [{ name: 'Capacete', quantity: 2, unitPrice: brl(45000), options: [], readyNow: true }] },
    ],
    total: brl(180000),
    deposit: brl(90000),
    depositPercent: 50,
    noDepositDue: false,
    readyBy: '2026-12-12',
    freightToAgree: false,
    ...overrides,
  }
}

describe('StoreHeader', () => {
  it('shows the name, the description, the menu and "Falar com a loja" from the API link', async () => {
    const wrapper = mount(StoreHeader, {
      props: { name: 'Alta RPM', colour: 'azul', description: 'Peças para motos', logoUrl: '/api/v1/store/photos/logo', whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1' },
    })

    expect(wrapper.get('h1').text()).toBe('Alta RPM')
    expect(wrapper.text()).toContain('Peças para motos')
    expect(wrapper.get('img').attributes('src')).toBe('/api/v1/store/photos/logo')
    expect(wrapper.get('a').attributes('href')).toBe('https://wa.me/5592991234567?text=Ol%C3%A1')
    expect(wrapper.get('a').text()).toBe('Falar com a loja')

    await wrapper.get('button[aria-label="Menu"]').trigger('click')
    expect(wrapper.emitted('menu')).toHaveLength(1)
  })

  it('shows the initials on the brand colour without a logo, and no WhatsApp button without a link', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'alta rpm', colour: 'vinho' } })

    expect(wrapper.text()).toContain('AR')
    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.find('a').exists()).toBe(false)
    expect(wrapper.html()).toContain('--enc-brand: #7A1F34')
  })

  it('takes the brand colour from an ancestor when no swatch is given', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta' } })

    expect(wrapper.html()).not.toContain('--enc-brand')
  })

  it('refuses a link that is not wa.me', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta', colour: 'azul', whatsappUrl: 'https://evil.example/5592991234567' } })

    expect(wrapper.find('a').exists()).toBe(false)
  })

  it('shows the cover photo under the band when there is one', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta', colour: 'grafite', coverUrl: '/api/v1/store/photos/cover' } })

    expect(wrapper.get('img').attributes('src')).toBe('/api/v1/store/photos/cover')
  })

  it('refuses an unsafe link and shows tenant text as text, never as HTML', () => {
    const wrapper = mount(StoreHeader, {
      props: { name: '<img src=x onerror=alert(1)>', colour: 'grafite', description: '<b>forte</b>', whatsappUrl: 'javascript:alert(1)', logoUrl: 'javascript:alert(1)' },
    })

    expect(wrapper.find('a').exists()).toBe(false)
    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.find('b').exists()).toBe(false)
    expect(wrapper.get('h1').text()).toBe('<img src=x onerror=alert(1)>')
  })

  it('keeps the owner\'s band and "Falar com a loja" under it by default', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta', colour: 'azul', whatsappUrl: 'https://wa.me/5592991234567' } })

    expect(wrapper.classes()).toContain('store-header--brand')
    expect(wrapper.find('.store-header__band a').exists()).toBe(false)
    expect(wrapper.get('a').text()).toBe('Falar com a loja')
  })

  it('draws a graphite band with "Falar com a loja" inside it, the words still its name', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta', colour: 'laranja', tone: 'graphite', whatsappUrl: 'https://wa.me/5592991234567' } })

    expect(wrapper.classes()).toContain('store-header--graphite')
    const talk = wrapper.get('.store-header__band a')
    expect(talk.text()).toBe('Falar com a loja')
    expect(talk.attributes('href')).toBe('https://wa.me/5592991234567')
    expect(wrapper.findAll('a')).toHaveLength(1)
    expect(wrapper.get('h1').text()).toBe('Alta')
  })

  it('draws the owner-colour band of a styled page the same way: lined up, with "Falar com a loja" inside it', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta', colour: 'vinho', tone: 'brand', whatsappUrl: 'https://wa.me/5592991234567' } })

    expect(wrapper.classes()).toEqual(expect.arrayContaining(['store-header--brand', 'store-header--styled']))
    expect(wrapper.get('.store-header__band a').text()).toBe('Falar com a loja')
    expect(wrapper.findAll('a')).toHaveLength(1)
  })

  it('leaves Padrão unstyled: no tone, no styled class', () => {
    const wrapper = mount(StoreHeader, { props: { name: 'Alta', colour: 'vinho' } })

    expect(wrapper.classes()).not.toContain('store-header--styled')
  })
})

describe('FitsStep', () => {
  const filter: StoreFilter = {
    attributeId: 'attr-1',
    name: 'Moto',
    question: 'Qual a sua moto?',
    values: [
      { id: 'v-1', label: 'CG 160' },
      { id: 'v-2', label: 'Fazer 250' },
    ],
  }

  it('asks the question, lists the values as chips and emits the chosen one', async () => {
    const wrapper = mount(FitsStep, { props: { filter, selected: null } })

    expect(wrapper.get('h2').text()).toBe('Qual a sua moto?')
    await wrapper.get('button[aria-pressed="false"]').trigger('click')
    expect(wrapper.emitted('select')).toEqual([['v-1']])
  })

  it('marks "Ver tudo" as pressed only while nothing is chosen', () => {
    const none = mount(FitsStep, { props: { filter, selected: null } })
    const some = mount(FitsStep, { props: { filter, selected: 'v-1' } })
    const viewAll = (wrapper: typeof none) => wrapper.findAll('button').find((button) => button.text() === 'Ver tudo')

    expect(viewAll(none)?.attributes('aria-pressed')).toBe('true')
    expect(viewAll(some)?.attributes('aria-pressed')).toBe('false')
  })

  it('clears the filter with "Ver tudo"', async () => {
    const wrapper = mount(FitsStep, { props: { filter, selected: 'v-2' } })

    expect(wrapper.get('button[aria-pressed="true"]').text()).toBe('Fazer 250')
    expect(wrapper.text()).toContain('Mostramos só o que serve para Fazer 250.')
    await wrapper.findAll('button').find((button) => button.text() === 'Ver tudo')?.trigger('click')
    expect(wrapper.emitted('select')).toEqual([[null]])
  })

  it('shows the chosen value as a removable chip when compact', async () => {
    const wrapper = mount(FitsStep, { props: { filter, selected: 'v-2', compact: true } })

    expect(wrapper.find('h2').exists()).toBe(false)
    await wrapper.get('button[aria-label="Remover filtro Fazer 250"]').trigger('click')
    expect(wrapper.emitted('select')).toEqual([[null]])
  })

  it('says when nothing serves the chosen value', () => {
    const wrapper = mount(FitsStep, { props: { filter, selected: 'v-1', nothingForSelected: true } })

    expect(wrapper.text()).toContain('Nada para CG 160 ainda. Veja tudo ou fale com a loja.')
  })
})

describe('KitCard', () => {
  it('shows the price, the item count, the days and the saving, in the store words', async () => {
    const wrapper = mount(KitCard, { props: { kit: kit(), words: motos } })
    const text = read(wrapper)

    expect(text).toContain('Kit Pro')
    expect(text).toContain('R$ 900,00')
    expect(text).toContain('3 peças')
    expect(text).toContain('Pronto em até 10 dias')
    expect(text).toContain('Economize R$ 100,00')

    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('open')).toEqual([['kit-1']])
  })

  it('uses another template\'s words and hides the saving when there is none', () => {
    const wrapper = mount(KitCard, { props: { kit: kit({ discount: brl(0), items: kit().items.slice(1), totalDays: 1 }), words: generic } })
    const text = read(wrapper)

    expect(text).toContain('2 itens')
    expect(text).toContain('Pronto em até 1 dia')
    expect(text).not.toContain('Economize')
  })
})

describe('one primary button per screen', () => {
  it('keeps the repeated buttons of the lists secondary', () => {
    const card = mount(KitCard, { props: { kit: kit(), words: motos } })
    const added = mount(ItemCard, { props: { item: item(), quantity: 0 } })
    const swap = mount(SwapSheet, { props: { kit: kit(), item: kit().items.slice(0, 1)[0] ?? fail(), words: motos, current: null }, attachTo: document.body })

    expect(card.getComponent(BaseButton).props('variant')).toBe('secondary')
    expect(added.getComponent(BaseButton).props('variant')).toBe('secondary')
    for (const button of swap.findAllComponents(BaseButton)) expect(button.props('variant')).toBe('secondary')
    swap.unmount()
  })

  it('keeps the screen\'s one main action primary', () => {
    const bar = mount(CartBar, { props: { count: 1, total: brl(100), words: motos } })
    const summary = mount(OrderSummary, { props: { quote: quote(), handover: 'pickup' } })
    const detail = mount(KitDetail, { props: { kit: kit(), words: motos, swaps: [], picks: [] } })

    expect(bar.getComponent(BaseButton).props('variant')).toBe('primary')
    expect(summary.findAllComponents(BaseButton).filter((button) => button.props('variant') === 'primary')).toHaveLength(1)
    expect(detail.findAllComponents(BaseButton).filter((button) => button.props('variant') === 'primary')).toHaveLength(1)
  })
})

describe('KitDetail', () => {
  const base = { kit: kit(), words: motos, swaps: [], picks: [] }

  it('shows the kit\'s card installments, and drops them when a swap changes the price the server priced', () => {
    const offer = { count: 3, noInterest: true, installment: brl(30000) }
    const listed = mount(KitDetail, { props: { ...base, kit: kit({ cardInstallments: offer }) } })
    expect(read(listed)).toContain('Kit: R$ 900,00 ou 3x de R$ 300,00 sem juros')

    const swapped = mount(KitDetail, { props: { ...base, kit: kit({ cardInstallments: offer }), swaps: [{ itemId: 'it-1', withItemId: 'alt-1' }], price: brl(102000) } })
    expect(read(swapped)).toContain('Kit: R$ 1.020,00')
    expect(read(swapped)).not.toContain('sem juros')
  })

  it('lists the items, the swap button and the price block with the separate total', async () => {
    const wrapper = mount(KitDetail, { props: base })
    const text = read(wrapper)

    expect(text).toContain('1× Escapamento')
    expect(text).toContain('2× Filtro')
    expect(text).toContain('Kit: R$ 900,00')
    expect(text).toContain('Separados: R$ 1.000,00')
    expect(wrapper.findAll('button').filter((button) => button.text() === 'Trocar')).toHaveLength(1)

    await wrapper.get('button[aria-label="Trocar Escapamento"]').trigger('click')
    expect(wrapper.emitted('swap')).toEqual([['it-1']])
  })

  it('hides "Separados" when the kit costs what its items cost', () => {
    const wrapper = mount(KitDetail, { props: { ...base, kit: kit({ singleItemsTotal: brl(90000) }) } })

    expect(wrapper.text()).not.toContain('Separados')
  })

  it('shows the swapped name and the price the parent passes', () => {
    const wrapper = mount(KitDetail, { props: { ...base, swaps: [{ itemId: 'it-1', withItemId: 'alt-1' }], price: brl(102000) } })
    const text = read(wrapper)

    expect(text).toContain('1× Escapamento Plus')
    expect(text).toContain('Kit: R$ 1.020,00')
    expect(text).not.toContain('Separados')
  })

  it('does not add while a required option has no choice, and says what to choose', async () => {
    const wrapper = mount(KitDetail, { props: base })

    await wrapper.findAll('button').find((button) => button.text() === 'Adicionar ao pedido')?.trigger('click')

    expect(wrapper.emitted('add')).toBeUndefined()
    expect(wrapper.get('[role=alert]').text()).toBe('Escolha Cor da costura.')
  })

  it('shows the extras of a choice and emits the choice and the add', async () => {
    const wrapper = mount(KitDetail, { props: base })
    const text = read(wrapper)
    expect(text).toContain('Vermelha + R$ 50,00 + 2 dias')

    await wrapper.findAll('input[type=radio]')[0]?.trigger('change')
    expect(wrapper.emitted('choose')).toEqual([[{ itemId: 'it-1', optionId: 'opt-1', choiceId: 'ch-red' }]])

    const chosen = mount(KitDetail, { props: { ...base, picks: [{ itemId: 'it-1', optionId: 'opt-1', choiceId: 'ch-red' }] } })
    await chosen.findAll('button').find((button) => button.text() === 'Adicionar ao pedido')?.trigger('click')
    expect(chosen.emitted('add')).toHaveLength(1)
  })

  it('offers no swap and no option choices for a kit on request, which cannot be bought', () => {
    const wrapper = mount(KitDetail, { props: { ...base, kit: kit({ price: undefined, priceOnRequest: true }) } })

    expect(wrapper.text()).toContain('Preço sob consulta')
    expect(wrapper.findAll('button').filter((button) => button.text() === 'Trocar')).toHaveLength(0)
    expect(wrapper.findAll('input[type=radio]')).toHaveLength(0)
    expect(wrapper.text()).not.toContain('Cor da costura')
    expect(wrapper.text()).toContain('1× Escapamento')
  })

  it('confirms the add and offers "Ver pedido"', async () => {
    const wrapper = mount(KitDetail, { props: { ...base, added: true } })

    expect(wrapper.get('[role=status]').text()).toContain('Kit adicionado ao pedido.')
    await wrapper.findAll('button').find((button) => button.text() === 'Ver pedido')?.trigger('click')
    expect(wrapper.emitted('viewOrder')).toHaveLength(1)
  })
})

describe('SwapSheet', () => {
  const props = (overrides: Partial<StoreKit> = {}, current: string | null = null) => ({
    kit: kit(overrides),
    item: kit(overrides).items.slice(0, 1)[0] ?? fail(),
    words: motos,
    current,
  })

  it('shows the price difference of each alternative and the days only when they change', () => {
    const wrapper = mount(SwapSheet, { props: props(), attachTo: document.body })
    const text = read(wrapper)

    expect(wrapper.get('[role=dialog]').attributes('aria-labelledby')).toBeTruthy()
    expect(text).toContain('Trocar peça')
    expect(text).toContain('Escapamento Plus + R$ 120,00 Pronto em até 12 dias')
    expect(text).toContain('Escapamento Eco − R$ 40,00')
    expect(text).toContain('Escapamento Igual Mesmo preço')
    expect(text.match(/Pronto em até/g)).toHaveLength(1)
    wrapper.unmount()
  })

  it('warns before the client confirms when the swap loses the discount', () => {
    const wrapper = mount(SwapSheet, { props: props({ swapDiscount: 'lose' }), attachTo: document.body })

    expect(read(wrapper)).toContain('Com esta troca o kit perde o desconto e passa a custar R$ 1.020,00.')
    wrapper.unmount()
  })

  it('says it the same way in every template: the sentence holds no niche word', () => {
    const words = [
      { item: 'peça', items: 'Peças', assembly: 'Instalação', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' },
      { item: 'módulo', items: 'Módulos', assembly: 'Instalação', fits: 'Telhado', fitsQuestion: 'Qual o seu telhado?' },
      { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null },
    ]
    for (const template of words) {
      const wrapper = mount(SwapSheet, { props: { ...props({ swapDiscount: 'lose' }), words: template }, attachTo: document.body })

      expect(read(wrapper)).toContain('Com esta troca o kit perde o desconto e passa a custar R$ 1.020,00.')
      expect(read(wrapper)).not.toContain('soma')
      wrapper.unmount()
    }
  })

  it('does not warn when the discount is kept, or when there was none', () => {
    const keep = mount(SwapSheet, { props: props(), attachTo: document.body })
    const none = mount(SwapSheet, { props: props({ swapDiscount: 'lose', discount: brl(0) }), attachTo: document.body })

    expect(keep.text()).not.toContain('Com esta troca')
    expect(none.text()).not.toContain('Com esta troca')
    keep.unmount()
    none.unmount()
  })

  it('emits the chosen alternative, "Voltar ao original" and "Fechar"', async () => {
    const wrapper = mount(SwapSheet, { props: props({}, 'alt-1'), attachTo: document.body })

    await wrapper.get('button[aria-label="Usar esta (Escapamento Eco)"]').trigger('click')
    expect(wrapper.emitted('use')).toEqual([['alt-2']])
    expect(wrapper.get('button[aria-label="Usar esta (Escapamento Plus)"]').attributes('disabled')).toBeDefined()

    await wrapper.findAll('button').find((button) => button.text() === 'Voltar ao original')?.trigger('click')
    expect(wrapper.emitted('original')).toHaveLength(1)
    await wrapper.findAll('button').find((button) => button.text() === 'Fechar')?.trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('offers no "Voltar ao original" while the original is in use, and takes the item word from the template', () => {
    const wrapper = mount(SwapSheet, { props: { ...props(), words: generic }, attachTo: document.body })

    expect(wrapper.text()).not.toContain('Voltar ao original')
    expect(wrapper.text()).toContain('Trocar item')
    wrapper.unmount()
  })
})

describe('OptionsSheet', () => {
  const props = { item: item({ options: [color] }), picks: [] }

  it('asks for the required option before it adds', async () => {
    const wrapper = mount(OptionsSheet, { props, attachTo: document.body })

    await wrapper.findAll('button').find((button) => button.text() === 'Adicionar')?.trigger('click')

    expect(wrapper.emitted('add')).toBeUndefined()
    expect(wrapper.get('[role=alert]').text()).toBe('Escolha Cor da costura.')
    wrapper.unmount()
  })

  it('emits the choice, then the add once every required option has one', async () => {
    const wrapper = mount(OptionsSheet, { props, attachTo: document.body })
    await wrapper.findAll('input[type=radio]')[1]?.trigger('change')
    expect(wrapper.emitted('choose')).toEqual([[{ itemId: 'it-9', optionId: 'opt-1', choiceId: 'ch-black' }]])

    const ready = mount(OptionsSheet, { props: { ...props, picks: [{ itemId: 'it-9', optionId: 'opt-1', choiceId: 'ch-black' }] }, attachTo: document.body })
    await ready.findAll('button').find((button) => button.text() === 'Adicionar')?.trigger('click')
    expect(ready.emitted('add')).toHaveLength(1)

    await ready.findAll('button').find((button) => button.text() === 'Cancelar')?.trigger('click')
    expect(ready.emitted('close')).toHaveLength(1)
    wrapper.unmount()
    ready.unmount()
  })
})

describe('ItemCard', () => {
  it('shows the price and the days, and "Adicionar" first', async () => {
    const wrapper = mount(ItemCard, { props: { item: item(), quantity: 0 } })
    const text = read(wrapper)

    expect(text).toContain('Capacete')
    expect(text).toContain('R$ 450,00')
    expect(text).toContain('Pronto em até 4 dias')
    await wrapper.get('button[aria-label="Adicionar Capacete"]').trigger('click')
    expect(wrapper.emitted('add')).toHaveLength(1)
  })

  it('shows the stepper once added, and "Pronta entrega" when the quote says so', async () => {
    const wrapper = mount(ItemCard, { props: { item: item(), quantity: 2, readyNow: true } })

    expect(wrapper.text()).toContain('Pronta entrega')
    expect(wrapper.text()).not.toContain('Pronto em até')
    expect(wrapper.get('output').text()).toBe('2')

    await wrapper.get('button[aria-label="Aumentar Capacete"]').trigger('click')
    await wrapper.get('button[aria-label="Diminuir Capacete"]').trigger('click')
    expect(wrapper.emitted('change')).toEqual([[3], [1]])
  })

  it('removes at 1 and stops at 99', async () => {
    const one = mount(ItemCard, { props: { item: item(), quantity: 1 } })
    await one.get('button[aria-label="Diminuir Capacete"]').trigger('click')
    expect(one.emitted('change')).toEqual([[0]])

    const max = mount(ItemCard, { props: { item: item(), quantity: 99 } })
    expect(max.get('button[aria-label="Aumentar Capacete"]').attributes('disabled')).toBeDefined()
  })

  it('shows the days, not "Pronta entrega", when the item is not ready for that quantity', () => {
    const wrapper = mount(ItemCard, { props: { item: item({ photos: [] }), quantity: 1, readyNow: false } })

    expect(wrapper.text()).toContain('Pronto em até 4 dias')
    expect(wrapper.find('img').exists()).toBe(false)
  })

  it('is a list card by default and a tile when asked, with the same words and controls', async () => {
    expect(mount(ItemCard, { props: { item: item(), quantity: 0 } }).classes()).toContain('item-card--list')

    const tile = mount(ItemCard, { props: { item: item({ photos: [{ url: '/api/v1/store/photos/p1' }] }), quantity: 2, variant: 'tile' } })
    expect(tile.classes()).toContain('item-card--tile')
    expect(tile.get('img').attributes('src')).toBe('/api/v1/store/photos/p1')
    expect(read(tile)).toContain('R$ 450,00')
    expect(read(tile)).toContain('Pronto em até 4 dias')
    expect(tile.get('[role="group"]').attributes('aria-label')).toBe('Quantidade de Capacete')
    await tile.get('button[aria-label="Aumentar Capacete"]').trigger('click')
    expect(tile.emitted('change')).toEqual([[3]])
  })

  it('leaves the photo out of a tile with no photo, or with an unsafe one', () => {
    expect(mount(ItemCard, { props: { item: item({ photos: [] }), quantity: 0, variant: 'tile' } }).find('img').exists()).toBe(false)
    expect(mount(ItemCard, { props: { item: item({ photos: [{ url: 'javascript:alert(1)' }] }), quantity: 0, variant: 'tile' } }).find('img').exists()).toBe(false)
  })
})

describe('CartBar', () => {
  it('shows the count in the store words, the total and "Ver pedido"', async () => {
    const wrapper = mount(CartBar, { props: { count: 3, total: brl(180000), words: motos } })

    expect(read(wrapper)).toContain('3 peças · R$ 1.800,00')
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('open')).toHaveLength(1)
  })

  it('shows the ready date and the sinal hint when the quote has one', () => {
    const wrapper = mount(CartBar, { props: { count: 3, total: brl(180000), words: motos, readyBy: '2026-12-12' } })

    expect(read(wrapper)).toContain('Pronto até sáb., 12/12/2026')
    expect(read(wrapper)).toContain('Se o sinal for pago hoje.')
    expect(wrapper.find('[role="status"]').exists()).toBe(false)
  })

  it('counts the date from the order, not from the sinal, when no sinal is due', () => {
    const text = read(mount(CartBar, { props: { count: 3, total: brl(180000), words: motos, readyBy: '2026-12-12', noDepositDue: true } }))

    expect(text).toContain('Se o pedido for feito hoje.')
    expect(text).not.toContain('Se o sinal for pago hoje.')
  })

  it('shows no date and no hint without a ready date', () => {
    const text = read(mount(CartBar, { props: { count: 1, total: brl(100), words: motos } }))

    expect(text).not.toContain('Pronto até')
    expect(text).not.toContain('Se o sinal')
  })

  it('keeps the last total and date while the quote is recalculated, with the status', () => {
    const wrapper = mount(CartBar, { props: { count: 3, total: brl(180000), words: motos, readyBy: '2026-12-12', updating: true } })
    const text = read(wrapper)

    expect(text).toContain('3 peças · R$ 1.800,00')
    expect(text).toContain('Pronto até sáb., 12/12/2026')
    expect(wrapper.get('[role="status"]').text()).toBe('Atualizando o total…')
    expect(text).not.toContain('Se o sinal')
  })

  it('shows only the status while recalculating with no date yet', () => {
    const wrapper = mount(CartBar, { props: { count: 1, total: brl(100), words: motos, updating: true } })

    expect(read(wrapper)).not.toContain('Pronto até')
    expect(wrapper.get('[role="status"]').text()).toBe('Atualizando o total…')
  })

  it('uses the generic word and renders nothing for an empty cart', () => {
    expect(read(mount(CartBar, { props: { count: 1, total: brl(100), words: generic } }))).toContain('1 item · R$ 1,00')
    expect(mount(CartBar, { props: { count: 0, total: brl(0), words: generic } }).html()).toBe('<!--v-if-->')
  })
})

describe('OrderSummary', () => {
  it('shows the lines, the total, the sinal, the date and the hint from the quote', async () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote(), handover: 'pickup' } })
    const text = read(wrapper)

    expect(text).toContain('Kit Pro R$ 900,00')
    expect(text).toContain('1× Escapamento (Cor da costura: Vermelha)')
    expect(text).toContain('Total R$ 1.800,00')
    expect(text).toContain('Sinal para confirmar R$ 900,00 (50%)')
    expect(text).toContain('Pronto até sáb., 12/12/2026')
    expect(text).toContain('Se o sinal for pago hoje. A data é confirmada quando a loja recebe o sinal.')
    expect(text).not.toContain('Frete')
    expect(text).not.toContain('Atualizando')

    await wrapper.get('button[aria-label="Remover Capacete"]').trigger('click')
    expect(wrapper.emitted('remove')).toEqual([[1]])
    await wrapper.findAll('button').find((button) => button.text() === 'Continuar')?.trigger('click')
    expect(wrapper.emitted('continue')).toHaveLength(1)
  })

  it('says there is no sinal, and counts the date from the order, when the server says none is due', () => {
    const text = read(mount(OrderSummary, { props: { quote: quote({ deposit: brl(0), depositPercent: 0, noDepositDue: true }), handover: 'pickup' } }))

    expect(text).toContain('Sem sinal: o pedido é confirmado ao ser feito.')
    expect(text).toContain('Se o pedido for feito hoje.')
    expect(text).not.toContain('Sinal para confirmar')
    expect(text).not.toContain('a loja recebe o sinal')
  })

  it('says the freight is to be agreed, and outside the sinal, on a delivery', () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote({ freightToAgree: true }), handover: 'delivery' } })

    expect(wrapper.text()).toContain('Frete a combinar com a loja')
    expect(wrapper.text()).toContain('O frete não entra no sinal.')
  })

  it('says it is recalculating, and blocks "Continuar"', () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote(), handover: 'pickup', loading: true } })

    expect(wrapper.get('[role=status]').text()).toBe('Atualizando o total…')
    expect(wrapper.findAll('button').find((button) => button.text() === 'Continuar')?.attributes('disabled')).toBeDefined()
  })

  it('warns about a changed price or date and about an item no longer offered', () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote(), handover: 'pickup', changed: true, unavailable: ['Capacete'] } })
    const alerts = wrapper.findAll('[role=alert]').map((alert) => alert.text())

    expect(alerts).toEqual(['O preço ou o prazo mudou. Confira antes de continuar.', 'Capacete não está mais disponível. Remova para continuar.'])
    expect(wrapper.findAll('button').find((button) => button.text() === 'Continuar')?.attributes('disabled')).toBeDefined()
  })

  it('shows no "Remover" and no "Continuar" when it is not editable', () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote(), handover: 'pickup', editable: false } })

    expect(wrapper.findAll('button')).toHaveLength(0)
  })

  it('is empty without lines, offering only the sections that are on', async () => {
    const wrapper = mount(OrderSummary, { props: { quote: null, handover: 'pickup', sections: { kits: true, build: false, tracking: false } } })

    expect(wrapper.text()).toContain('Seu pedido está vazio.')
    expect(wrapper.findAll('button').map((button) => read(button))).toEqual(['Ver kits'])
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('showKits')).toHaveLength(1)

    const both = mount(OrderSummary, { props: { quote: quote({ lines: [] }), handover: 'pickup' } })
    await both.findAll('button').find((button) => button.text() === 'Monte o seu')?.trigger('click')
    expect(both.emitted('showBuild')).toHaveLength(1)
  })

  it('shows only the loading line while the first quote is on its way', () => {
    const wrapper = mount(OrderSummary, { props: { quote: null, handover: 'pickup', loading: true } })

    expect(wrapper.text()).toContain('Atualizando o total…')
    expect(wrapper.text()).not.toContain('vazio')
  })
})

describe('TrackingSteps', () => {
  const steps: ClientOrder['steps'] = [
    { label: 'Pedido recebido', state: 'done' },
    { label: 'Comprando', state: 'current' },
    { label: 'Pronto', state: 'upcoming' },
  ]

  it('marks the current step "Agora" and keeps the order of the store list', () => {
    const wrapper = mount(TrackingSteps, { props: { steps, cancelled: false } })
    const items = wrapper.findAll('li')

    expect(items.map((li) => read(li))).toEqual(['Pedido recebido', 'Comprando Agora', 'Pronto'])
    expect(items[1]?.attributes('aria-current')).toBe('step')
    expect(wrapper.findAll('svg')).toHaveLength(3) // every step has an icon
  })

  it('uses the labels of another store\'s list', () => {
    const other: ClientOrder['steps'] = [
      { label: 'Orçamento aprovado', state: 'done' },
      { label: 'Na marcenaria', state: 'current' },
    ]
    const wrapper = mount(TrackingSteps, { props: { steps: other, cancelled: false } })

    expect(wrapper.findAll('li').map((li) => read(li))).toEqual(['Orçamento aprovado', 'Na marcenaria Agora'])
  })

  // ADR 0041: Enviado is one more step of the store's list; the component knows no phase, only the labels and states the API sends.
  it.each(['Enviado', 'A caminho de você'])('shows the shipped step "%s" as the current one between Pronto and Entregue', (label) => {
    const inTransit: ClientOrder['steps'] = [
      { label: 'Pronto', state: 'done' },
      { label, state: 'current' },
      { label: 'Entregue', state: 'upcoming' },
    ]
    const wrapper = mount(TrackingSteps, { props: { steps: inTransit, cancelled: false } })
    const items = wrapper.findAll('li')

    expect(items.map((li) => read(li))).toEqual(['Pronto', `${label} Agora`, 'Entregue'])
    expect(items[1]?.attributes('aria-current')).toBe('step')
    expect(wrapper.findAll('svg')).toHaveLength(3)
  })

  it('shows one step, "Cancelado", for a cancelled order', () => {
    const wrapper = mount(TrackingSteps, { props: { steps: [{ label: 'Cancelado', state: 'current' }], cancelled: true } })

    expect(wrapper.findAll('li').map((li) => read(li))).toEqual(['Cancelado'])
    expect(wrapper.text()).not.toContain('Agora')
  })

  it('shows only what the API sends: no steps, nothing rendered', () => {
    expect(mount(TrackingSteps, { props: { steps: [], cancelled: true } }).html()).toBe('<!--v-if-->')
  })
})

describe('TrackingItems', () => {
  it.each([
    ['waiting', 'A caminho'],
    ['reserved', 'Separado para você'],
    ['in_production', 'Em produção'],
    ['ready', 'Pronto'],
  ] as const)('says "%s" as "%s", with an icon', (state, word) => {
    const wrapper = mount(TrackingItems, { props: { items: [{ name: 'Capacete', quantity: 2, options: ['Cor: Preta'], state }] } })

    expect(read(wrapper)).toBe(`Itens 2× Capacete Cor: Preta ${word}`)
    expect(wrapper.get('li').find('svg').exists()).toBe(true)
  })

  it('shows no word before the sinal', () => {
    const wrapper = mount(TrackingItems, { props: { items: [{ name: 'Capacete', quantity: 1, options: [] }] } })

    expect(wrapper.get('li').find('svg').exists()).toBe(false)
    expect(read(wrapper)).toBe('Itens 1× Capacete')
  })
})

describe('PaymentBlock', () => {
  const pix: Pix = { kind: 'random', key: 'a1b2-c3d4', receiver: 'Alta RPM Ltda' }

  it('shows the PIX key, the receiver and the receipt link, and emits the copy', async () => {
    const wrapper = mount(PaymentBlock, { props: { deposit: brl(90000), pix, whatsappUrl: 'https://wa.me/5592991234567?text=x' } })
    const text = read(wrapper)

    expect(text).toContain('Pague o sinal para confirmar')
    expect(text).toContain('R$ 900,00')
    expect(text).toContain('Chave PIX (Chave aleatória): a1b2-c3d4')
    expect(text).toContain('Nome: Alta RPM Ltda')
    expect(wrapper.get('a').text()).toBe('Enviar o comprovante pelo WhatsApp')
    expect(wrapper.get('a').attributes('href')).toBe('https://wa.me/5592991234567?text=x')

    await wrapper.findAll('button').find((button) => button.text() === 'Copiar chave')?.trigger('click')
    expect(wrapper.emitted('copyKey')).toEqual([['a1b2-c3d4']])
    expect(wrapper.text()).not.toContain('Chave copiada.')
  })

  it('says to pay on the store\'s link, with no key and no "combine", when the client pays via the link (Minhas encomendas)', () => {
    const wrapper = mount(PaymentBlock, { props: { totals: { total: brl(90000), paid: brl(0), balanceDue: brl(90000) }, deposit: brl(45000), payViaLink: true } })
    const text = read(wrapper)

    expect(text).toContain('Pague pelo link do pedido que a loja enviou.')
    expect(text).toContain('R$ 450,00')
    expect(text).not.toContain('Chave PIX')
    expect(text).not.toContain('Combine o pagamento do sinal com a loja.')
  })

  it('says it too when only the balance is due', () => {
    const wrapper = mount(PaymentBlock, { props: { totals: { total: brl(90000), paid: brl(45000), balanceDue: brl(45000) }, deposit: null, payViaLink: true } })

    expect(read(wrapper)).toContain('Pague pelo link do pedido que a loja enviou.')
  })

  it('confirms the copy', () => {
    const wrapper = mount(PaymentBlock, { props: { deposit: brl(90000), pix, copied: true } })

    expect(wrapper.get('[role=status]').text()).toBe('Chave copiada.')
  })

  it.each([
    ['cpf', 'CPF'],
    ['cnpj', 'CNPJ'],
    ['email', 'E-mail'],
    ['phone', 'Telefone'],
  ] as const)('names a %s key "%s"', (kind, name) => {
    const wrapper = mount(PaymentBlock, { props: { deposit: brl(100), pix: { kind, key: 'k' } } })

    expect(wrapper.text()).toContain(`Chave PIX (${name})`)
    expect(wrapper.text()).not.toContain('Nome:')
  })

  it('asks to agree the payment with the store when there is no key', () => {
    const wrapper = mount(PaymentBlock, { props: { deposit: brl(90000), whatsappUrl: 'https://wa.me/5592991234567' } })

    expect(wrapper.text()).toContain('Combine o pagamento do sinal com a loja.')
    expect(wrapper.get('a').text()).toBe('Falar com a loja')
    expect(wrapper.text()).not.toContain('Chave PIX')
  })

  it('shows the totals of the tracking page, and no sinal block once the sinal is paid', () => {
    const wrapper = mount(PaymentBlock, { props: { totals: { total: brl(180000), paid: brl(90000), balanceDue: brl(90000) }, deposit: brl(0), pix } })
    const text = read(wrapper)

    expect(text).toContain('Pagamento')
    expect(text).toContain('Total R$ 1.800,00')
    expect(text).toContain('Pago R$ 900,00')
    expect(text).toContain('Falta R$ 900,00')
    expect(text).not.toContain('Pague o sinal')
  })

  it('shows the sinal block under the totals while it is due, and refuses an unsafe link', () => {
    const wrapper = mount(PaymentBlock, {
      props: { totals: { total: brl(180000), paid: brl(0), balanceDue: brl(180000) }, deposit: brl(90000), pix, whatsappUrl: 'javascript:alert(1)' },
    })

    expect(wrapper.get('h3').text()).toBe('Pague o sinal para confirmar')
    expect(wrapper.find('a').exists()).toBe(false)
  })
})

describe('AboutStore', () => {
  const info: StoreInfo = {
    hours: 'Seg a sex, 9h às 18h',
    pickupAddress: 'Rua A, 10',
    extra: [
      { title: 'Garantia', text: '90 dias' },
      { title: 'Vazio', text: '' },
    ],
  }

  it('shows the hours, the pickup address and the store\'s own fields, and skips the empty ones', () => {
    const wrapper = mount(AboutStore, { props: { info } })

    expect(wrapper.findAll('dt').map((term) => term.text())).toEqual(['Horário', 'Retirada', 'Garantia'])
    expect(wrapper.findAll('dd').map((text) => text.text())).toEqual(['Seg a sex, 9h às 18h', 'Rua A, 10', '90 dias'])
  })

  it('renders nothing when there is nothing to show', () => {
    expect(mount(AboutStore, { props: { info: { extra: [] } } }).html()).toBe('<!--v-if-->')
  })

  it('shows the owner\'s text as text, never as HTML', () => {
    const wrapper = mount(AboutStore, { props: { info: { hours: '<script>alert(1)</script><b>x</b>', extra: [] } } })

    expect(wrapper.find('script').exists()).toBe(false)
    expect(wrapper.find('b').exists()).toBe(false)
    expect(wrapper.get('dd').text()).toBe('<script>alert(1)</script><b>x</b>')
  })
})

describe('ItemCard opening the detail', () => {
  it('has the name as a real button that emits open, and keeps "Adicionar" separate', async () => {
    const wrapper = mount(ItemCard, { props: { item: item(), quantity: 0 }, attachTo: document.body })
    const trigger = wrapper.get('h3 button')

    expect(trigger.text()).toBe('Capacete')
    expect(trigger.attributes('type')).toBe('button')
    expect(trigger.attributes('aria-haspopup')).toBe('dialog')
    await trigger.trigger('click')

    expect(wrapper.emitted('open')).toHaveLength(1)
    expect(wrapper.emitted('add')).toBeUndefined()
    expect(document.activeElement).toBe(trigger.element)
    wrapper.unmount()
  })

  it('does not open from the buy controls', async () => {
    const wrapper = mount(ItemCard, { props: { item: item(), quantity: 0 } })

    await wrapper.get('button[aria-label="Adicionar Capacete"]').trigger('click')

    expect(wrapper.emitted('open')).toBeUndefined()
  })

  it('draws the photo lazy and sized, without an alt text the name already gives', () => {
    const image = mount(ItemCard, { props: { item: item(), quantity: 0 } }).get('img')

    expect(image.attributes('loading')).toBe('lazy')
    expect(image.attributes('decoding')).toBe('async')
    expect(image.attributes('width')).toBeDefined()
    expect(image.attributes('height')).toBeDefined()
  })
})

describe('ItemDetail', () => {
  const described = item({
    description: 'Capacete integral.\nForro removível.',
    photos: [{ url: '/api/v1/store/photos/p1' }, { url: '/api/v1/store/photos/p2' }, { url: 'javascript:alert(1)' }],
  })

  it('is a dialog named by the item, with its photos, description, price and days', () => {
    const wrapper = mount(ItemDetail, { props: { item: described, quantity: 0 }, attachTo: document.body })
    const dialog = wrapper.get('[role="dialog"]')
    const title = wrapper.get('h2')

    expect(dialog.attributes('aria-labelledby')).toBe(title.attributes('id'))
    expect(title.text()).toBe('Capacete')
    expect(read(wrapper)).toContain('R$ 450,00')
    expect(read(wrapper)).toContain('Pronto em até 4 dias')
    // The unsafe photo is dropped; the main image and two thumbnails remain, the main one named by the item.
    expect(wrapper.get('figure > img').attributes()).toMatchObject({ src: '/api/v1/store/photos/p1', alt: 'Capacete' })
    expect(wrapper.findAll('button[aria-label^="Ver foto"]')).toHaveLength(2)
    wrapper.unmount()
  })

  it('keeps the description\'s line breaks as text and never as HTML', () => {
    const wrapper = mount(ItemDetail, { props: { item: item({ description: 'Linha um.\nLinha <b>dois</b>.' }), quantity: 0 }, attachTo: document.body })
    const description = wrapper.get('.item-detail__description')

    expect(description.element.textContent).toBe('Linha um.\nLinha <b>dois</b>.')
    expect(description.find('b').exists()).toBe(false)
    wrapper.unmount()
  })

  it('leaves the description out when the item has none', () => {
    const wrapper = mount(ItemDetail, { props: { item: item(), quantity: 0 }, attachTo: document.body })

    expect(wrapper.find('.item-detail__description').exists()).toBe(false)
    wrapper.unmount()
  })

  it('switches the main photo from a thumbnail', async () => {
    const wrapper = mount(ItemDetail, { props: { item: described, quantity: 0 }, attachTo: document.body })

    await wrapper.get('button[aria-label="Ver foto 2 de 2"]').trigger('click')

    expect(wrapper.get('figure > img').attributes('src')).toBe('/api/v1/store/photos/p2')
    expect(wrapper.get('button[aria-label="Ver foto 2 de 2"]').attributes('aria-current')).toBe('true')
    wrapper.unmount()
  })

  it('shows no thumbnails for one photo and no figure for none', () => {
    const one = mount(ItemDetail, { props: { item: item(), quantity: 0 }, attachTo: document.body })
    expect(one.find('figure img').exists()).toBe(true)
    expect(one.find('button[aria-label^="Ver foto"]').exists()).toBe(false)
    one.unmount()

    const none = mount(ItemDetail, { props: { item: item({ photos: [] }), quantity: 0 }, attachTo: document.body })
    expect(none.find('figure').exists()).toBe(false)
    none.unmount()
  })

  it('adds from the detail, then steps the quantity, as the card does', async () => {
    const wrapper = mount(ItemDetail, { props: { item: described, quantity: 0 }, attachTo: document.body })
    await wrapper.get('button[aria-label="Adicionar Capacete"]').trigger('click')
    expect(wrapper.emitted('add')).toHaveLength(1)
    // The one main button of the screen.
    expect(wrapper.get('button[aria-label="Adicionar Capacete"]').classes()).toContain('enc-button--primary')

    await wrapper.setProps({ quantity: 2, readyNow: true })
    expect(read(wrapper)).toContain('Pronta entrega')
    await wrapper.get('button[aria-label="Aumentar Capacete"]').trigger('click')
    await wrapper.get('button[aria-label="Diminuir Capacete"]').trigger('click')
    expect(wrapper.emitted('change')).toEqual([[3], [1]])
    wrapper.unmount()
  })

  it('names the options the client will choose, and adds through the same event', async () => {
    const wrapper = mount(ItemDetail, { props: { item: item({ options: [color] }), quantity: 0 }, attachTo: document.body })

    expect(read(wrapper)).toContain('Você escolhe: Cor da costura.')
    await wrapper.get('button[aria-label="Adicionar Capacete"]').trigger('click')
    expect(wrapper.emitted('add')).toHaveLength(1)
    wrapper.unmount()
  })

  it('shows "Preço sob consulta" and "Consultar produto" for an item on request, with no R$ 0,00 and nothing to add', () => {
    const inquiry = 'https://wa.me/5592991234567?text=Ol%C3%A1'
    const onRequest = item({ price: undefined, priceOnRequest: true, inquiryUrl: inquiry, description: 'Sob medida.' })
    const wrapper = mount(ItemDetail, { props: { item: onRequest, quantity: 0 }, attachTo: document.body })
    const text = read(wrapper)

    expect(text).toContain('Preço sob consulta')
    expect(text).not.toContain('R$')
    expect(wrapper.get('a').attributes('href')).toBe(inquiry)
    expect(wrapper.get('a').text()).toBe('Consultar produto')
    expect(wrapper.find('button[aria-label^="Adicionar"], [role="group"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows "ou 3x de R$ … sem juros" under the price when the store pays the interest', () => {
    const wrapper = mount(ItemDetail, { props: { item: item({ cardInstallments: { count: 3, noInterest: true, installment: brl(15000) } }), quantity: 0 }, attachTo: document.body })

    expect(read(wrapper)).toContain('R$ 450,00 ou 3x de R$ 150,00 sem juros')
    wrapper.unmount()
  })

  it('shows "ou até 12x no cartão", with no value, when the client pays the interest', () => {
    const wrapper = mount(ItemDetail, { props: { item: item({ cardInstallments: { count: 12, noInterest: false } }), quantity: 0 }, attachTo: document.body })

    expect(read(wrapper)).toContain('R$ 450,00 ou até 12x no cartão')
    wrapper.unmount()
  })

  it('follows the owner\'s price display: hidden prices read "Preço na revisão do pedido"', () => {
    const display = { priority: 'cash' as const, showCash: false, showInstallments: true, showInstallmentTotal: true }
    const wrapper = mount(ItemDetail, { props: { item: item(), quantity: 0, display }, attachTo: document.body })

    expect(read(wrapper)).toContain('Preço na revisão do pedido')
    expect(read(wrapper)).not.toContain('R$')
    wrapper.unmount()
  })

  it('closes with "Fechar", with Escape and on the backdrop, and gives focus back to what opened it', async () => {
    const opener = document.createElement('button')
    document.body.append(opener)
    opener.focus()
    const wrapper = mount(ItemDetail, { props: { item: described, quantity: 0 }, attachTo: document.body })

    await wrapper.findAll('button').find((button) => button.text() === 'Fechar')?.trigger('click')
    await wrapper.get('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    await wrapper.get('.enc-dialog__backdrop').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(3)

    wrapper.unmount()
    expect(document.activeElement).toBe(opener)
    opener.remove()
  })

  it('keeps Tab inside the dialog', async () => {
    const wrapper = mount(ItemDetail, { props: { item: described, quantity: 0 }, attachTo: document.body })
    const buttons = wrapper.findAll('button')
    const last = buttons[buttons.length - 1]
    if (last === undefined) throw new Error('the detail has no button')
    last.element.focus()

    await wrapper.get('[role="dialog"]').trigger('keydown', { key: 'Tab' })

    expect(wrapper.get('[role="dialog"]').element.contains(document.activeElement)).toBe(true)
    wrapper.unmount()
  })
})
