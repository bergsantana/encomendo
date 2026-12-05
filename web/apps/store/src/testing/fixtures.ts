import type {
  ClientOrder,
  ClientOrderSummary,
  ClientProfile,
  ClientSession,
  ClientShipment,
  StoreCard,
  StoreCatalog,
  StoreItem,
  StoreKit,
  StoreOrderRequest,
  StorePage,
  StorePayment,
  StorePix,
  StorePlacedOrder,
  StoreQuote,
  StoreShippingOption,
  StoreShippingQuote,
  StoreTracking,
} from '@encomendo/api'

/** money builds an amount in cents of reais. */
export const money = (cents: number) => ({ cents, currency: 'BRL' })

export const ids = {
  kit: '0190f3c4-5e1a-7b2c-8d3e-0000000000a1',
  kit2: '0190f3c4-5e1a-7b2c-8d3e-0000000000a9',
  seat: '0190f3c4-5e1a-7b2c-8d3e-0000000000b1',
  seatAlt: '0190f3c4-5e1a-7b2c-8d3e-0000000000b2',
  grip: '0190f3c4-5e1a-7b2c-8d3e-0000000000b3',
  item: '0190f3c4-5e1a-7b2c-8d3e-0000000000c1',
  itemWithOption: '0190f3c4-5e1a-7b2c-8d3e-0000000000c2',
  category: '0190f3c4-5e1a-7b2c-8d3e-0000000000d1',
  category2: '0190f3c4-5e1a-7b2c-8d3e-0000000000d2',
  option: '0190f3c4-5e1a-7b2c-8d3e-0000000000e1',
  red: '0190f3c4-5e1a-7b2c-8d3e-0000000000e2',
  blue: '0190f3c4-5e1a-7b2c-8d3e-0000000000e3',
  filter: '0190f3c4-5e1a-7b2c-8d3e-0000000000f1',
  cg: '0190f3c4-5e1a-7b2c-8d3e-0000000000f2',
  xre: '0190f3c4-5e1a-7b2c-8d3e-0000000000f3',
}

/** storePage is a published page of a motorcycle parts store; override only what a test is about. */
export function storePage(overrides: Partial<StorePage> = {}): StorePage {
  return {
    published: true,
    name: 'Alta RPM',
    words: { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' },
    colour: 'azul',
    sections: { kits: true, build: true, tracking: true },
    info: { description: 'Peças e kits para a sua moto.', hours: 'Seg a sex, 9h às 18h', pickupAddress: 'Rua das Flores, 10', extra: [] },
    whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Vim%20pela%20p%C3%A1gina%20da%20loja.',
    takesOrders: true,
    ...overrides,
  }
}

/** withFilter adds the "Serve em" step to a page. */
export const filter = {
  attributeId: ids.filter,
  name: 'Moto',
  question: 'Qual a sua moto?',
  values: [
    { id: ids.cg, label: 'CG 160' },
    { id: ids.xre, label: 'XRE 300' },
  ],
}

/** seatKit is a kit with one swappable item and one required option. */
export function seatKit(overrides: Partial<StoreKit> = {}): StoreKit {
  return {
    id: ids.kit,
    name: 'Kit Banco Touring',
    description: 'Banco e manopla para viagem.',
    price: money(90000),
    priceOnRequest: false,
    singleItemsTotal: money(100000),
    discount: money(10000),
    swapDiscount: 'lose',
    totalDays: 10,
    fitsValueIds: [ids.cg],
    photos: [],
    items: [
      {
        itemId: ids.seat,
        name: 'Banco Touring',
        quantity: 1,
        unitPrice: money(70000),
        readyDays: 8,
        swappable: true,
        alternatives: [{ itemId: ids.seatAlt, name: 'Banco Sport', unitPrice: money(82000), readyDays: 12, kitPrice: money(102000), kitTotalDays: 14 }],
        options: [
          {
            id: ids.option,
            name: 'Cor da costura',
            required: true,
            choices: [
              { id: ids.red, label: 'Vermelha', extraPrice: money(0), extraDays: 0 },
              { id: ids.blue, label: 'Azul', extraPrice: money(2000), extraDays: 2 },
            ],
          },
        ],
      },
      { itemId: ids.grip, name: 'Manopla', quantity: 2, unitPrice: money(15000), readyDays: 5, swappable: false, alternatives: [], options: [] },
    ],
    ...overrides,
  }
}

/** looseItem is an item with no options. */
export function looseItem(overrides: Partial<StoreItem> = {}): StoreItem {
  return { id: ids.item, name: 'Espelho retrovisor', categoryId: ids.category, price: money(8000), priceOnRequest: false, readyDays: 4, fitsValueIds: [ids.cg], options: [], photos: [], ...overrides }
}

/** optionItem is an item whose client option is required. */
export function optionItem(): StoreItem {
  return {
    id: ids.itemWithOption,
    name: 'Capa de banco',
    categoryId: ids.category2,
    price: money(12000),
    priceOnRequest: false,
    readyDays: 6,
    fitsValueIds: [],
    options: [{ id: ids.option, name: 'Cor da capa', required: true, choices: [{ id: ids.red, label: 'Vermelha', extraPrice: money(500), extraDays: 1 }] }],
    photos: [],
  }
}

/** storeCatalog has a kit and two items. */
export function storeCatalog(overrides: Partial<StoreCatalog> = {}): StoreCatalog {
  return {
    categories: [
      { id: ids.category, name: 'Retrovisores' },
      { id: ids.category2, name: 'Capas' },
    ],
    items: [looseItem(), optionItem()],
    kits: [seatKit()],
    ...overrides,
  }
}

/** quoteOf builds the quote of the given lines, as the server would answer: only what a test is about is named. */
export function quoteOf(overrides: Partial<StoreQuote> = {}): StoreQuote {
  return {
    lines: [{ price: money(8000), items: [{ name: 'Espelho retrovisor', quantity: 1, unitPrice: money(8000), options: [], readyNow: false }] }],
    total: money(8000),
    deposit: money(4000),
    depositPercent: 50,
    noDepositDue: false,
    readyBy: '2026-12-12',
    freightToAgree: false,
    ...overrides,
  }
}

/**
 * placedOrder is the first answer of "Fazer pedido": every store page order
 * waits for its payment at checkout since ADR 0048 (the sinal, here), with no
 * PIX key.
 */
export function placedOrder(overrides: Partial<StorePlacedOrder> = {}): StorePlacedOrder {
  return {
    number: 'P-0231',
    total: money(8000),
    deposit: money(4000),
    noDepositDue: false,
    checkout: { kind: 'deposit', amount: money(4000), expiresAt: '2030-01-02T12:00:00Z' },
    readyBy: '2026-12-12',
    trackingUrl: 'https://altarpm.encomendo.com.br/p/tok_abc123',
    replayed: false,
    whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Sobre%20o%20pedido%20P-0231',
    confirmationEmail: true,
    ...overrides,
  }
}

/** clientProfile is a client account. */
export function clientProfile(overrides: Partial<ClientProfile> = {}): ClientProfile {
  return { id: '0190f3c4-5e1a-7b2c-8d3e-0000000000a0', name: 'Ana Souza', emails: ['ana@example.com'], google: false, version: 1, ...overrides }
}

/** clientSessionOf is what a sign-in or a refresh answers. */
export function clientSessionOf(overrides: Partial<ClientSession> = {}): ClientSession {
  return { accessToken: 'access-1', accessExpiresAt: '2030-01-01T00:00:00Z', account: clientProfile(), ...overrides }
}

/** clientOrder is an order past the sinal, in its second step, with a pickup. */
export function clientOrder(overrides: Partial<ClientOrder> = {}): ClientOrder {
  return {
    id: '0190f3c4-5e1a-7b2c-8d3e-0000000000aa',
    store: { name: 'Alta RPM', slug: 'altarpm' },
    number: 'P-0231',
    steps: [
      { label: 'Pedido recebido', state: 'done' },
      { label: 'Em produção', state: 'current' },
      { label: 'Pronto para retirar', state: 'upcoming' },
    ],
    cancelled: false,
    awaitingDeposit: false,
    deliveryDate: '2026-12-12',
    handover: 'pickup',
    pickupAddress: 'Rua das Flores, 10',
    items: [
      { name: 'Espelho retrovisor', quantity: 2, options: ['Cor: Vermelha'], state: 'in_production' },
      { name: 'Manopla', quantity: 1, options: [], state: 'waiting' },
    ],
    total: money(24000),
    paid: money(12000),
    balanceDue: money(12000),
    depositDue: money(0),
    linked: false,
    ...overrides,
  }
}

/** storeTracking is the tracking view of `clientOrder`, with the store's WhatsApp. */
export function storeTracking(order: Partial<ClientOrder> = {}, extra: Partial<StoreTracking> = {}): StoreTracking {
  return { order: clientOrder(order), whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Sobre%20o%20pedido%20P-0231', ...extra }
}

/** orderSummary is one card of Minhas encomendas. */
export function orderSummary(overrides: Partial<ClientOrderSummary> = {}): ClientOrderSummary {
  return {
    id: '0190f3c4-5e1a-7b2c-8d3e-0000000000aa',
    store: { name: 'Alta RPM', slug: 'altarpm' },
    number: 'P-0231',
    step: 'Em produção',
    cancelled: false,
    awaitingDeposit: false,
    deliveryDate: '2026-12-12',
    balanceDue: money(12000),
    ...overrides,
  }
}

/** orderBody reads the JSON body a test server saw as an order request. */
export function asOrder(body: unknown): StoreOrderRequest {
  return body as StoreOrderRequest
}

/** storePayment is the payment block of an order whose sinal is due and whose store has an approved Asaas account. */
export function storePayment(overrides: Partial<StorePayment> = {}): StorePayment {
  return {
    enabled: true,
    number: 'P-0231',
    due: { kind: 'deposit', amount: money(4000) },
    minimum: money(500),
    belowMinimum: false,
    installments: [
      { count: 1, installment: money(4000), first: money(4000), total: money(4000), cardSurcharge: money(0) },
      { count: 3, installment: money(1333), first: money(1334), total: money(4000), cardSurcharge: money(0) },
    ],
    clientPaysInterest: false,
    pix: null,
    card: null,
    ...overrides,
  }
}

/** storePix is a Pix code of the sinal that is good for the next hour. */
export function storePix(overrides: Partial<StorePix> = {}): StorePix {
  return {
    chargeId: '0190f3c4-5e1a-7b2c-8d3e-0000000000c1',
    attemptId: '0190f3c4-5e1a-7b2c-8d3e-0000000000c2',
    amount: money(4000),
    payload: '00020126580014br.gov.bcb.pix0136codigo-pix-copia-e-cola',
    // One transparent pixel: the page only has to draw what the API sent.
    imagePng: 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==',
    expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
    expired: false,
    ...overrides,
  }
}

/** storeCard is a card payment of the sinal in three installments, waiting on Asaas's page. */
export function storeCard(overrides: Partial<StoreCard> = {}): StoreCard {
  return {
    chargeId: '0190f3c4-5e1a-7b2c-8d3e-0000000000c1',
    attemptId: '0190f3c4-5e1a-7b2c-8d3e-0000000000c3',
    invoiceUrl: 'https://sandbox.asaas.com/i/abc123',
    installments: 3,
    amount: money(4000),
    cardSurcharge: money(0),
    total: money(4000),
    returnDropped: false,
    ...overrides,
  }
}

/** shippingOption is one way to ship, cheapest-first lists are the caller's to order. */
export function shippingOption(overrides: Partial<StoreShippingOption> = {}): StoreShippingOption {
  return { id: 'me-1', name: 'Correios SEDEX', price: money(3590), days: 2, free: false, ...overrides }
}

/** shippingQuote is the answer of "Calcular frete": a table rule and a carrier, the cheaper first. */
export function shippingQuote(overrides: Partial<StoreShippingQuote> = {}): StoreShippingQuote {
  return {
    options: [
      shippingOption({ id: 'rule-0190f3c4-5e1a-7b2c-8d3e-0000000000aa', name: 'Entrega local', price: money(1500), days: 1 }),
      shippingOption(),
    ],
    carrierFailed: false,
    toAgree: false,
    ...overrides,
  }
}

/** shipment is a package of a delivery order, posted and with a Correios code. */
export function shipment(overrides: Partial<ClientShipment> = {}): ClientShipment {
  return {
    carrier: 'correios',
    carrierName: 'Correios',
    serviceName: 'SEDEX',
    tracking: { carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR', site: 'https://rastreamento.correios.com.br/app/index.php', siteHasCode: false },
    state: 'posted',
    events: [{ kind: 'posted', at: '2026-12-05T17:35:00Z' }],
    ...overrides,
  }
}
