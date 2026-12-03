import type { ClientShipment, StoreItem, StoreKit, StoreQuote, StoreShippingOption } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import { presentationKeys } from '../presentations/keys'
import StoreFrame from '../presentations/StoreFrame.vue'
import type { ShippingView } from '../shipping'
import ItemDetail from './ItemDetail.vue'
import KitDetail from './KitDetail.vue'
import OrderSummary from './OrderSummary.vue'
import PaymentBlock from './PaymentBlock.vue'
import ShippingCalculator from './ShippingCalculator.vue'
import ShippingOptions from './ShippingOptions.vue'
import TrackingShipments from './TrackingShipments.vue'

const brl = (cents: number) => ({ cents, currency: 'BRL' })

/** read is what a person sees: the text nodes joined by one space, with the no-break space of "R$ 80,00" made a plain one. */
function read(wrapper: { element: Element }): string {
  const walker = document.createTreeWalker(wrapper.element, NodeFilter.SHOW_TEXT)
  const parts: string[] = []
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) parts.push(node.textContent ?? '')
  return parts.join(' ').replaceAll(' ', ' ').replaceAll(/\s+/g, ' ').trim()
}

const local: StoreShippingOption = { id: 'rule-1', name: 'Entrega local', price: brl(1500), days: 1, free: false }
const sedex: StoreShippingOption = { id: 'me-1', name: 'Correios SEDEX', price: brl(3590), days: 2, free: false }
const free: StoreShippingOption = { id: 'rule-2', name: 'Frete grátis', price: brl(0), days: 0, free: true }

function view(overrides: Partial<ShippingView> = {}): ShippingView {
  return { cep: '', loading: false, cepError: null, error: null, result: null, chosenId: null, notice: null, blocked: null, ...overrides }
}

const answered = (overrides: Partial<NonNullable<ShippingView['result']>> = {}): ShippingView['result'] => ({ options: [local, sedex], carrierFailed: false, toAgree: false, ...overrides })

describe('ShippingCalculator', () => {
  it('asks the CEP with its hint, "Calcular" and the way to find a CEP', () => {
    const wrapper = mount(ShippingCalculator, { props: { view: view() } })

    expect(read(wrapper)).toContain('Calcular frete')
    expect(read(wrapper)).toContain('Só números, como 69050000.')
    expect(wrapper.get('input').attributes('inputmode')).toBe('numeric')
    expect(wrapper.findAll('button').map((button) => button.text())).toEqual(['Calcular'])
    const find = wrapper.get('a')
    expect(find.text()).toBe('Não sei meu CEP')
    expect(find.attributes('target')).toBe('_blank')
    expect(find.attributes('rel')).toBe('noopener noreferrer')
  })

  it('emits what the client does: the typed CEP and "Calcular" (with Enter too)', async () => {
    const wrapper = mount(ShippingCalculator, { props: { view: view() } })

    await wrapper.get('input').setValue('69050-000')
    await wrapper.get('form').trigger('submit')

    expect(wrapper.emitted('update:cep')).toEqual([['69050-000']])
    expect(wrapper.emitted('calculate')).toHaveLength(1)
  })

  it('shows the CEP error next to the field and waits while blocked', () => {
    const wrapper = mount(ShippingCalculator, {
      props: { view: view({ cepError: 'Confira o CEP: use 8 dígitos.', blocked: 'Escolha Cor da capa para calcular o frete.' }) },
    })

    expect(wrapper.get('input').attributes('aria-invalid')).toBe('true')
    expect(read(wrapper)).toContain('Confira o CEP: use 8 dígitos.')
    expect(read(wrapper)).toContain('Escolha Cor da capa para calcular o frete.')
    expect(wrapper.get('button').attributes('disabled')).toBeDefined()
  })

  it('says it is calculating, and disables the button', () => {
    const wrapper = mount(ShippingCalculator, { props: { view: view({ loading: true }) } })

    expect(wrapper.get('[aria-live=polite]').text()).toBe('Calculando o frete…')
    expect(wrapper.get('[role=alert]').text()).toBe('')
    expect(wrapper.get('button').attributes('disabled')).toBeDefined()
  })

  it('lists the options with price, "Grátis" and the carrier days', () => {
    const wrapper = mount(ShippingCalculator, { props: { view: view({ result: answered({ options: [free, local, sedex] }) }) } })
    const text = read(wrapper)

    expect(text).toContain('Frete grátis Grátis Chega no dia em que é enviado')
    expect(text).toContain('Entrega local R$ 15,00 Chega em até 1 dia útil depois de enviado')
    expect(text).toContain('Correios SEDEX R$ 35,90 Chega em até 2 dias úteis depois de enviado')
    expect(text).toContain('O prazo da transportadora começa quando o pedido sai da loja.')
    expect(wrapper.find('input[type=radio]').exists()).toBe(false)
  })

  it('says "Frete a combinar com a loja" when there is no option, and nothing about why', () => {
    const wrapper = mount(ShippingCalculator, { props: { view: view({ result: answered({ options: [], toAgree: true }) }) } })

    expect(read(wrapper)).toContain('Frete a combinar com a loja')
    expect(read(wrapper)).toContain('A loja combina o frete com você pelo WhatsApp.')
    expect(read(wrapper)).not.toContain('transportadora agora')
  })

  it('says the carriers failed above the store\'s own options', () => {
    const wrapper = mount(ShippingCalculator, { props: { view: view({ result: answered({ options: [local], carrierFailed: true }) }) } })

    expect(wrapper.get('[aria-live=polite]').text()).toBe('Não foi possível calcular o frete por transportadora agora.')
    expect(read(wrapper)).toContain('Entrega local')
  })

  it('shows a failed quote as an alert and the notice about the choice', () => {
    const failed = mount(ShippingCalculator, { props: { view: view({ error: 'Não foi possível calcular o frete agora. Tente de novo.' }) } })
    expect(failed.get('[role=alert]').text()).toBe('Não foi possível calcular o frete agora. Tente de novo.')

    const noticed = mount(ShippingCalculator, { props: { view: view({ notice: 'O CEP mudou. Escolha o frete de novo.' }) } })
    expect(noticed.get('[aria-live=polite] .ship-calc__notice').text()).toBe('O CEP mudou. Escolha o frete de novo.')
  })

  it('draws no field and no title when told so (Finalizar has its own CEP field)', () => {
    const wrapper = mount(ShippingCalculator, { props: { view: view({ result: answered() }), form: false, heading: null, selectable: true } })

    expect(wrapper.find('input[type=text], input:not([type=radio])').exists()).toBe(false)
    expect(wrapper.find('h3').exists()).toBe(false)
    expect(wrapper.findAll('input[type=radio]')).toHaveLength(2)
  })

  it('is a radio group of the options when selectable, and emits the choice', async () => {
    const wrapper = mount(ShippingCalculator, { props: { view: view({ result: answered(), chosenId: 'me-1' }), selectable: true } })

    expect(wrapper.find('[role=radiogroup]').exists()).toBe(true)
    expect((wrapper.get('input[value="me-1"]').element as HTMLInputElement).checked).toBe(true)
    await wrapper.get('input[value="rule-1"]').setValue(true)

    expect(wrapper.emitted('choose')).toEqual([['rule-1']])
  })
})

describe('ShippingOptions', () => {
  it('names each radio by its words, so a screen reader hears the carrier, the price and the days', () => {
    const wrapper = mount(ShippingOptions, { props: { options: [sedex], selectable: true } })

    expect(wrapper.get('label').text()).toContain('Correios SEDEX')
    expect(wrapper.get('label').text()).toContain('Chega em até 2 dias úteis depois de enviado')
    expect(wrapper.get('input').attributes('name')).toBeTruthy()
  })
})

const post = (overrides: Partial<ClientShipment> = {}): ClientShipment => ({
  carrier: 'correios',
  carrierName: 'Correios',
  serviceName: 'SEDEX',
  tracking: { carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR', site: 'https://rastreamento.correios.com.br/app/index.php', siteHasCode: false },
  state: 'posted',
  events: [{ kind: 'posted', at: '2026-12-05T17:35:00Z' }],
  ...overrides,
})

describe('TrackingShipments', () => {
  it('shows "Envio" with the carrier, the code, "Copiar código" and "Abrir site da transportadora"', async () => {
    const wrapper = mount(TrackingShipments, { props: { shipments: [post()] } })

    expect(wrapper.get('h2').text()).toBe('Envio')
    expect(read(wrapper)).toContain('Transportadora: Correios SEDEX')
    expect(read(wrapper)).toContain('Código de rastreio: AA123456789BR')
    expect(wrapper.get('a').attributes('href')).toBe('https://rastreamento.correios.com.br/app/index.php')
    expect(wrapper.get('a').text()).toBe('Abrir site da transportadora')
    await wrapper.findAllComponents(BaseButton)[0]?.trigger('click')
    expect(wrapper.emitted('copy')).toEqual([['AA123456789BR']])
  })

  it('shows "Código copiado." once the app says so', () => {
    const wrapper = mount(TrackingShipments, { props: { shipments: [post()], copied: true } })

    expect(wrapper.get('[aria-live=polite]').text()).toBe('Código copiado.')
  })

  it('keeps its live region in the page before the code is copied', async () => {
    const wrapper = mount(TrackingShipments, { props: { shipments: [post()] } })
    const live = wrapper.get('[aria-live=polite]')
    expect(live.text()).toBe('')

    await wrapper.setProps({ copied: true })

    expect(wrapper.get('[aria-live=polite]').element).toBe(live.element)
    expect(live.text()).toBe('Código copiado.')
  })

  it.each([
    ['posted', 'Postado'],
    ['out_for_delivery', 'Saiu para entrega'],
    ['delivered', 'Entregue'],
    ['undelivered', 'Não entregue'],
  ] as const)('words the %s event with an icon, never colour alone', (kind, words) => {
    const wrapper = mount(TrackingShipments, { props: { shipments: [post({ events: [{ kind, at: '2026-12-05T17:35:00Z' }] })] } })

    const event = wrapper.get('li li')
    expect(event.text()).toMatch(new RegExp(`^${words} em .*05/12/2026 às \\d{2}:\\d{2}$`))
    expect(event.find('svg[aria-hidden="true"]').exists()).toBe(true)
  })

  it('has no site link for a carrier that has none, and says a label is prepared before a code exists', () => {
    const wrapper = mount(TrackingShipments, {
      props: {
        shipments: [
          post({ carrier: 'other', carrierName: 'Rodonaves', serviceName: undefined, tracking: { carrier: 'other', carrierName: 'Rodonaves', trackingCode: 'RD1234' }, events: [] }),
          post({ state: 'prepared', tracking: undefined, events: [] }),
        ],
      },
    })

    expect(wrapper.findAll('a')).toHaveLength(0)
    expect(read(wrapper)).toContain('Transportadora: Rodonaves')
    expect(read(wrapper)).toContain('A loja já preparou o envio. O código de rastreio aparece aqui quando o pacote for postado.')
  })

  it('refuses a carrier link that is not https', () => {
    const wrapper = mount(TrackingShipments, {
      props: { shipments: [post({ tracking: { carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR', site: 'javascript:alert(1)', siteHasCode: false } })] },
    })

    expect(wrapper.findAll('a')).toHaveLength(0)
  })

  it('names each copy button by its code when there are several packages', () => {
    const wrapper = mount(TrackingShipments, { props: { shipments: [post(), post({ tracking: { carrier: 'correios', carrierName: 'Correios', trackingCode: 'BB987654321BR', siteHasCode: false } })] } })

    expect(wrapper.findAll('button').map((button) => button.attributes('aria-label'))).toEqual(['Copiar código AA123456789BR', 'Copiar código BB987654321BR'])
  })
})

describe('PaymentBlock with a frete', () => {
  const totals = { total: brl(11590), paid: brl(0), balanceDue: brl(11590) }

  it('shows "Frete R$ {valor} ({opção})" in Pagamento', () => {
    const wrapper = mount(PaymentBlock, { props: { totals, freight: brl(3590), shipping: { name: 'Correios SEDEX', days: 2 } } })

    expect(read(wrapper)).toContain('Frete R$ 35,90 (Correios SEDEX)')
  })

  it('shows no frete line without a chosen option', () => {
    const wrapper = mount(PaymentBlock, { props: { totals } })

    expect(read(wrapper)).not.toContain('Frete')
  })
})

function quote(overrides: Partial<StoreQuote> = {}): StoreQuote {
  return {
    lines: [{ price: brl(8000), items: [{ name: 'Espelho', quantity: 1, unitPrice: brl(8000), options: [], readyNow: false }] }],
    total: brl(8000),
    deposit: brl(4000),
    depositPercent: 50,
    noDepositDue: false,
    readyBy: '2026-12-12',
    freightToAgree: true,
    ...overrides,
  }
}

describe('OrderSummary with a frete', () => {
  it('draws the Frete block of a delivery: the CEP, then the options to choose', async () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote(), handover: 'delivery', shipping: view({ result: answered() }) } })

    expect(read(wrapper)).toContain('Frete')
    expect(read(wrapper)).toContain('Correios SEDEX')
    expect(read(wrapper)).toContain('O frete não entra no sinal.')
    expect(read(wrapper)).not.toContain('Frete a combinar com a loja')
    await wrapper.get('input[value="me-1"]').setValue(true)
    expect(wrapper.emitted('chooseShipping')).toEqual([['me-1']])
  })

  it('relays the CEP and "Calcular"', async () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote(), handover: 'delivery', shipping: view() } })

    await wrapper.get('input:not([type=radio])').setValue('69050000')
    await wrapper.get('form').trigger('submit')

    expect(wrapper.emitted('shippingCep')).toEqual([['69050000']])
    expect(wrapper.emitted('calculateShipping')).toHaveLength(1)
  })

  it('shows "Frete ({opção}): R$ {valor}" with "Trocar" once the server priced the choice', async () => {
    const priced = quote({ total: brl(11590), freight: brl(3590), shipping: { name: 'Correios SEDEX', days: 2 }, freightToAgree: false })
    const wrapper = mount(OrderSummary, { props: { quote: priced, handover: 'delivery', shipping: view({ result: answered(), chosenId: 'me-1' }) } })

    expect(read(wrapper)).toContain('Frete (Correios SEDEX): R$ 35,90')
    expect(read(wrapper)).toContain('Chega em até 2 dias úteis depois de enviado')
    expect(read(wrapper)).toContain('Total R$ 115,90')
    expect(read(wrapper)).toContain('Sinal para confirmar R$ 40,00 (50%)')
    expect(wrapper.find('input[type=radio]').exists()).toBe(false)
    await wrapper.findAll('button').find((button) => button.text() === 'Trocar')?.trigger('click')
    expect(wrapper.emitted('changeShipping')).toHaveLength(1)
  })

  it('is read only in Finalizar: the chosen frete, nothing to choose or change', () => {
    const priced = quote({ freight: brl(3590), shipping: { name: 'Correios SEDEX', days: 2 }, freightToAgree: false })
    const chosen = mount(OrderSummary, { props: { quote: priced, handover: 'delivery', editable: false, shipping: view({ result: answered(), chosenId: 'me-1' }) } })
    const open = mount(OrderSummary, { props: { quote: quote(), handover: 'delivery', editable: false, shipping: view({ result: answered() }) } })

    expect(read(chosen)).toContain('Frete (Correios SEDEX): R$ 35,90')
    expect(chosen.findAll('button')).toHaveLength(0)
    expect(read(open)).not.toContain('Correios SEDEX')
    expect(read(open)).not.toContain('Frete a combinar com a loja')
  })

  it('keeps the old line "Frete a combinar com a loja" only where the page has no Frete block', () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote(), handover: 'delivery' } })

    expect(read(wrapper)).toContain('Frete a combinar com a loja')
  })

  it('offers "Calcular frete" to a pickup too, and says nothing of the sinal and the frete', () => {
    const wrapper = mount(OrderSummary, { props: { quote: quote({ freightToAgree: false }), handover: 'pickup', shipping: view({ result: answered(), chosenId: 'me-1' }) } })

    expect(wrapper.get('h3').text()).toBe('Calcular frete')
    expect(read(wrapper)).toContain('Correios SEDEX')
    expect(read(wrapper)).not.toContain('Frete (Correios SEDEX)')
    expect(read(wrapper)).not.toContain('O frete não entra no sinal.')
  })
})

describe('Calcular frete on the details', () => {
  const item: StoreItem = { id: 'it-9', name: 'Capacete', price: brl(45000), priceOnRequest: false, readyDays: 4, fitsValueIds: [], options: [], photos: [] }
  const kit: StoreKit = {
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
    items: [{ itemId: 'it-1', name: 'Escapamento', quantity: 1, unitPrice: brl(60000), readyDays: 5, swappable: false, alternatives: [], options: [] }],
  }

  it('shows the block in the item detail and relays the CEP and "Calcular"', async () => {
    const wrapper = mount(ItemDetail, { props: { item, quantity: 0, shipping: view() }, attachTo: document.body })

    expect(read(wrapper)).toContain('Calcular frete')
    await wrapper.get('input:not([type=radio])').setValue('69050000')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('shippingCep')).toEqual([['69050000']])
    expect(wrapper.emitted('calculateShipping')).toHaveLength(1)
    wrapper.unmount()
  })

  it('has none for an item on request, or when the page does not pass it', () => {
    const request = mount(ItemDetail, { props: { item: { ...item, price: undefined, priceOnRequest: true }, quantity: 0, shipping: view() }, attachTo: document.body })
    const without = mount(ItemDetail, { props: { item, quantity: 0 }, attachTo: document.body })

    expect(read(request)).not.toContain('Calcular frete')
    expect(read(without)).not.toContain('Calcular frete')
    request.unmount()
    without.unmount()
  })

  it('shows the block in the kit detail, and none for a kit on request', async () => {
    const wrapper = mount(KitDetail, { props: { kit, words: { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: null, fitsQuestion: null }, swaps: [], picks: [], shipping: view() } })
    const request = mount(KitDetail, {
      props: { kit: { ...kit, price: undefined, priceOnRequest: true }, words: { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: null, fitsQuestion: null }, swaps: [], picks: [], shipping: view() },
    })

    expect(read(wrapper)).toContain('Calcular frete')
    await wrapper.get('input:not([type=radio])').setValue('69050000')
    expect(wrapper.emitted('shippingCep')).toEqual([['69050000']])
    expect(read(request)).not.toContain('Calcular frete')
  })
})

describe.each([undefined, ...presentationKeys])('under the page style %s', (key) => {
  it('draws the calculator and the Envio block through the shared frame with the store\'s colour variables', () => {
    const wrapper = mount({
      components: { StoreFrame, ShippingCalculator, TrackingShipments },
      props: { shipments: { type: Array, required: true }, shipping: { type: Object, required: true } },
      template: '<StoreFrame colour="azul" :presentation-key="k"><ShippingCalculator :view="shipping" selectable /><TrackingShipments :shipments="shipments" /></StoreFrame>',
      data: () => ({ k: key }),
    }, { props: { shipments: [post()], shipping: view({ result: answered(), chosenId: 'me-1' }) } })

    expect(wrapper.get('.enc-store').attributes('data-presentation')).toBe(key)
    expect(read(wrapper)).toContain('Correios SEDEX')
    expect(read(wrapper)).toContain('Código de rastreio: AA123456789BR')
    expect(wrapper.findAll('[style*="#"]').filter((node) => !node.classes().includes('enc-store'))).toHaveLength(0)
  })
})
