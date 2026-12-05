import type { Page } from '@playwright/test'

// The API of the order list, Novo pedido and Hoje for the admin v2 layout specs
// (pedidos-hoje.mock.spec.ts and phone-pedidos-hoje.mock.spec.ts), which run
// against `vite preview` with no backend. The answers follow
// docs/api/openapi.yaml (OrderPage, Today, Quote, customers and catalog). The
// orders carry long names, a late and an at-risk alert and a store page order,
// so the layouts are checked with realistic text, not with short fixtures.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const brl = (cents: number) => ({ cents, currency: 'BRL' })
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }

const statuses = [
  { key: 'rascunho', label: 'Rascunho', clientLabel: 'Pedido recebido', phase: 'draft' },
  { key: 'sinal', label: 'Aguardando sinal', clientLabel: 'Aguardando', phase: 'awaiting_deposit' },
  { key: 'comprando', label: 'Comprando peças', clientLabel: 'Comprando', phase: 'sourcing' },
  { key: 'montagem', label: 'Em montagem', clientLabel: 'Montando', phase: 'assembling' },
  { key: 'pronto', label: 'Pronto', clientLabel: 'Pronto', phase: 'ready' },
  { key: 'entregue', label: 'Entregue', clientLabel: 'Entregue', phase: 'handed_over' },
]
const workflow = { id: id(1), version: 1, name: 'Encomenda com montagem', statuses }
const status = (key: string) => statuses.find((candidate) => candidate.key === key) ?? statuses[0]

const customers = ['João Pereira', 'Maria Souza Albuquerque de Nascimento', 'Carlos Eduardo Lima', 'Fernanda Alves', 'Rafael Nogueira']
const summary = (n: number, key: string, alerts: unknown[] = [], extra: Record<string, unknown> = {}) => ({
  id: id(200 + n),
  number: `P-0${230 + n}`,
  customer: { id: id(100 + n), name: customers[n % customers.length] },
  status: status(key),
  itemsReady: n % 3,
  itemsTotal: 3,
  deliveryDate: `2026-12-${String(8 + n).padStart(2, '0')}`,
  total: brl(129990 + n * 1000),
  balanceDue: brl(50000),
  alerts,
  ...extra,
})

/** orders are the five rows of Pedidos and Hoje: one waiting for the sinal, one late, one at risk from the store page, one ready, one buying. */
export const orders = [
  summary(1, 'sinal'),
  summary(2, 'comprando', [{ kind: 'late', itemId: id(1) }]),
  summary(3, 'montagem', [{ kind: 'at_risk', itemId: id(1) }], { origin: 'store' }),
  summary(4, 'pronto'),
  summary(5, 'comprando'),
]

const joao = { id: id(101), name: 'João Pereira', phone: '5592991234567', email: 'joao@example.com', notes: '', version: 1, document: { kind: 'cpf', masked: '***.982.247-**', value: '52998224725' }, addresses: [] }
const farolId = id(504)
const farol = { id: farolId, name: 'Farol LED', description: '', categoryId: null, sourcingMode: 'to_order', price: brl(12000), priceOnRequest: false, productionDays: null, readyDays: 10, mainSupplier: null, backupSupplier: null, attributeValueIds: [], options: [], photos: [], published: true, archived: false, version: 1, asksDeposit: true }
const quote = {
  lines: [{ price: brl(12000), items: [{ catalogItemId: farolId, name: 'Farol LED', expectedDate: '2026-12-15' }] }],
  subtotal: brl(12000),
  freight: brl(0),
  discount: brl(0),
  total: brl(12000),
  refundDue: brl(0),
  depositPercent: 50,
  depositDue: brl(6000),
  noDepositDue: false,
  assemblyDays: 3,
  safetyMarginDays: 2,
  deliveryDate: '2026-12-20',
  daysAfterDeposit: 8,
  arrivalLimit: '2026-12-17',
}

/** Day is how busy Hoje is: `busy` has alerts and purchasing, `quiet` has nothing to do. */
export type Day = 'busy' | 'quiet'

/** Options pick the signed-in role and the day. */
export interface Options {
  /** role is `owner` (buys, manages) or `staff` (writes orders only, so Hoje has no purchasing). */
  role?: 'owner' | 'staff'
  day?: Day
}

/** mockPedidosHoje answers the API for one signed-in member. */
export async function mockPedidosHoje(page: Page, options: Options = {}): Promise<void> {
  const role = options.role ?? 'owner'
  const day = options.day ?? 'busy'
  const permissions = role === 'staff' ? ['order:read', 'order:write', 'settings:read'] : ['order:read', 'order:write', 'order:manage', 'purchase:write', 'catalog:read', 'settings:read']
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role, permissions, memberships: [{ tenant: store, role, status: 'active' }] }
  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/admin', '')
    const answer = (json: unknown) => route.fulfill({ json })
    if (path === '/settings') return answer({ stockEnabled: false, productionEnabled: false, purchaseBeforeDeposit: false, depositPercent: 50, assemblyDays: 3, safetyMarginDays: 2, whatsappPhone: null, timeZone: 'America/Manaus', currency: 'BRL', statusWorkflow: workflow, version: 1 })
    if (path === '/store-words') return answer({ item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null })
    if (path === '/today') {
      const needsYou =
        day === 'quiet'
          ? []
          : [
              { kind: 'late', order: orders[1], itemName: 'Banco de couro Scrambler' },
              { kind: 'late', order: orders[1], itemName: 'Guidão baixo' },
              { kind: 'at_risk', order: orders[2], itemName: 'Escapamento Akrapovic' },
              { kind: 'awaiting_deposit', order: orders[0], days: 4 },
            ]
      const counts = day === 'quiet' ? { active: 0, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 0 } : { active: 12, awaitingDeposit: 3, withAlert: 2, dueIn7Days: 5 }
      return answer({ truncated: false, today: '2026-12-05', counts, needsYou, upcoming: day === 'quiet' ? [] : orders })
    }
    if (path === '/purchasing/today') {
      if (role === 'staff') return route.fulfill({ status: 403, json: { type: 'about:blank', title: 'Sem permissão.', status: 403, code: 'forbidden' } })
      return answer({ toSend: 4, needs: day === 'quiet' ? [] : [{ kind: 'to_send', supplierId: id(7), supplierName: 'Couros Paulista', count: 3 }] })
    }
    if (path === '/leads/today') return answer({ newCount: 0 })
    if (path === '/payments/attention') return answer({ items: [] })
    if (path === '/orders') return answer({ items: orders, nextCursor: 'more' })
    if (path === '/orders/quote') return answer(quote)
    if (path === '/orders/shipping-quote') return answer({ options: [], melhorEnvio: 'ok', hasTable: true })
    if (path === '/customers') return answer({ items: [{ id: joao.id, name: joao.name, phone: joao.phone, orders: 1 }] })
    if (path === `/customers/${joao.id}`) return answer(joao)
    if (path === '/catalog/items') return answer({ items: [{ id: farolId, name: farol.name, categoryId: null, sourcingMode: 'to_order', price: brl(12000), priceOnRequest: false, readyDays: 10, mainSupplierName: null, published: true, archived: false, cover: null, version: 1 }] })
    if (path === `/catalog/items/${farolId}`) return answer(farol)
    if (path === '/catalog/kits') return answer({ items: [] })
    return route.fulfill({ status: 404, json: { type: 'about:blank', title: 'Não encontrado.', status: 404, code: 'not_found' } })
  })
}
