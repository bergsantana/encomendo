import type { Page, Route } from '@playwright/test'

// "Calcular frete" and Envio of the store page (milestone 11, ADR 0038) for the
// specs that run against `vite preview` with no backend (store-frete.mock.spec.ts).
// Register it after `mockStore`: a later route wins, and a call this mock does
// not answer falls back to `mockStore`'s. The answers are written from
// docs/api/openapi.yaml, tag `store`: the quote and the order are computed here
// the way the server would, since the page itself never adds a frete up. The
// real server is covered by the real-stack flow (m11-store-flow.ts).

const money = (cents: number) => ({ cents, currency: 'BRL' })

/** localRule is the store's own "Entrega local" option; sedex is Correios SEDEX through Melhor Envio. */
export const options = {
  local: { id: 'rule-0190f3c4-5e1a-7b2c-8d3e-0000000000aa', name: 'Entrega local', price: money(1500), days: 1, free: false },
  sedex: { id: 'me-1', name: 'Correios SEDEX', price: money(3590), days: 2, free: false },
}

export interface FreteMockOptions {
  /** options are the ways to ship the mock offers, cheapest first; none is "Frete a combinar com a loja". */
  offered?: (keyof typeof options)[]
  /** carrierFailed makes the answer say Melhor Envio did not answer. */
  carrierFailed?: boolean
  /** shipments are the packages of the order the tracking page reads; left out, the order has none. */
  shipments?: unknown[]
  /** inTransit puts the order on the store's Enviado step (ADR 0041): the earlier steps done, Enviado current, Entregue still to come. */
  inTransit?: boolean
}

export interface FreteMock {
  /** shippingQuotes are the bodies of "Calcular frete" calls. */
  shippingQuotes: Record<string, unknown>[]
  /** orders are the bodies of the orders placed. */
  orders: Record<string, unknown>[]
}

interface Line {
  kitId?: string
  itemId?: string
  quantity?: number
}

/** linesTotal is what the server would charge for the mock's lines: a kit's price, or an item's price times its quantity. */
function linesTotal(lines: Line[]): number {
  return lines.reduce((sum, line) => sum + (line.kitId === undefined ? 8000 * (line.quantity ?? 1) : 90000), 0)
}

function json(route: Route, body: unknown, status = 200): Promise<void> {
  return route.fulfill({ status, contentType: status >= 400 ? 'application/problem+json' : 'application/json', body: JSON.stringify(body) })
}

/** mockFrete answers "Calcular frete", the quote and the order with the chosen frete, and the tracking read with the shipments. */
export async function mockFrete(page: Page, config: FreteMockOptions = {}): Promise<FreteMock> {
  const seen: FreteMock = { shippingQuotes: [], orders: [] }
  const offered = (config.offered ?? ['local', 'sedex']).map((key) => options[key])
  const find = (optionId: string | undefined) => offered.find((candidate) => candidate.id === optionId)

  await page.route('**/api/v1/store/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/store', '')
    if (path === '/shipping/quote') {
      seen.shippingQuotes.push(request.postDataJSON() as Record<string, unknown>)
      return json(route, { options: offered, carrierFailed: config.carrierFailed === true, toAgree: offered.length === 0 })
    }
    if (path === '/quote') {
      const body = request.postDataJSON() as { lines: Line[]; handover: string; shipping?: { cep: string; optionId: string } }
      const chosen = find(body.shipping?.optionId)
      const sum = linesTotal(body.lines)
      return json(route, {
        lines: body.lines.map((line) => ({
          price: money(linesTotal([line])),
          items: [{ name: line.kitId === undefined ? 'Espelho retrovisor' : 'Banco Touring', quantity: line.quantity ?? 1, unitPrice: money(linesTotal([line])), options: [], readyNow: false }],
        })),
        total: money(sum + (chosen?.price.cents ?? 0)),
        deposit: money(sum / 2),
        depositPercent: 50,
        noDepositDue: false,
        // Paid when it is made (ADR 0048): the sinal, the frete outside it.
        checkout: { kind: 'deposit', amount: money(sum / 2) },
        readyBy: '2026-12-12',
        freightToAgree: body.handover === 'delivery' && chosen === undefined,
        ...(chosen === undefined ? {} : { freight: chosen.price, shipping: { name: chosen.name, days: chosen.days } }),
      })
    }
    if (path === '/orders') {
      const body = request.postDataJSON() as { expected: { totalCents: number; readyBy: string }; lines: Line[]; shippingOptionId?: string }
      seen.orders.push(body)
      const chosen = find(body.shippingOptionId)
      return json(
        route,
        {
          number: 'P-0231',
          total: money(body.expected.totalCents),
          deposit: money(linesTotal(body.lines) / 2),
          noDepositDue: false,
          checkout: { kind: 'deposit', amount: money(linesTotal(body.lines) / 2), expiresAt: new Date(Date.now() + 24 * 3_600_000).toISOString() },
          readyBy: body.expected.readyBy,
          trackingUrl: 'https://altarpm.encomendo.com.br/p/tok_abc123',
          replayed: false,
          whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Sobre%20o%20pedido%20P-0231',
          confirmationEmail: false,
          ...(chosen === undefined ? {} : { freight: chosen.price, shipping: { name: chosen.name, days: chosen.days } }),
        },
        201,
      )
    }
    if (path.startsWith('/track/') && request.method() === 'GET' && !path.endsWith('/payment')) {
      const shipments = config.shipments ?? []
      return json(route, {
        order: {
          store: { name: 'Alta RPM', slug: 'altarpm' },
          number: 'P-0231',
          steps: config.inTransit === true
            ? [
                { label: 'Pedido recebido', state: 'done' },
                { label: 'Pronto', state: 'done' },
                { label: 'Enviado', state: 'current' },
                { label: 'Entregue', state: 'upcoming' },
              ]
            : [
                { label: 'Pedido recebido', state: 'done' },
                { label: 'Em produção', state: 'current' },
                { label: 'Enviado', state: 'upcoming' },
              ],
          cancelled: false,
          awaitingDeposit: false,
          deliveryDate: '2026-12-12',
          handover: 'delivery',
          items: [{ name: 'Espelho retrovisor', quantity: 1, options: [], state: 'in_production' }],
          total: money(9500),
          paid: money(4000),
          balanceDue: money(5500),
          depositDue: money(0),
          linked: false,
          freight: money(1500),
          shipping: { name: 'Entrega local', days: 1 },
          ...(shipments.length === 0 ? {} : { shipments }),
        },
        whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Sobre%20o%20pedido%20P-0231',
      })
    }
    return route.fallback()
  })
  return seen
}

/** posted is a package of Correios SEDEX with its code, posted and out for delivery. */
export const posted = {
  carrier: 'correios',
  carrierName: 'Correios',
  serviceName: 'SEDEX',
  tracking: { carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR', site: 'https://rastreamento.correios.com.br/app/index.php', siteHasCode: false },
  state: 'posted',
  events: [
    { kind: 'posted', at: '2026-12-05T17:35:00Z' },
    { kind: 'out_for_delivery', at: '2026-12-07T12:10:00Z' },
  ],
}
