import type { RequestHandler } from 'msw'
import type * as MswNode from 'msw/node'
import { http, HttpResponse } from 'msw'
import { vi } from 'vitest'

/**
 * Setup shared by every admin test file (`setupFiles` in vite.config.ts).
 *
 * Every screen inside the dashboard layout asks for the store's niche words
 * once (`GET /store-words`), so a test that never meant to talk about them
 * would otherwise log an unhandled request and wait for a real connection to
 * fail. Each server made with `setupServer` therefore starts with a default
 * answer, Genérico's words. It is one of the server's initial handlers, so
 * `resetHandlers()` keeps it, and a test that cares puts its own handler first
 * with `server.use`.
 *
 * The same goes for online payment (ADR 0039): with the server's Asaas switch
 * off every payment route answers 404, and the default here is that, so a
 * screen that asks for the payment account, Hoje's attention list or an
 * order's charges meets a store without the feature unless a test turns it on.
 *
 * Hoje also reads the count of new Interessados (ADR 0043); the default answer
 * is the one of a server with Meta off, `newCount` 0.
 *
 * The menu asks once whether WhatsApp campaigns are on (ADR 0043, phase 5), by
 * reading the WhatsApp account; the default is a server without them, 404, so
 * a screen has no campaigns tab, no "WhatsApp para campanhas" and no aceite lines
 * until a test turns them on.
 *
 * The store's plan (ADR 0049) is read once per store too, for every role; the
 * default is a server with billing off, 404, which means every feature is
 * included, so no screen is gated unless a test turns billing on.
 */
vi.mock('msw/node', async (importOriginal) => {
  const original = await importOriginal<typeof MswNode>()
  const storeWords = http.get('*/api/v1/admin/store-words', () => HttpResponse.json({ item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null }))
  const off = () => HttpResponse.json({ type: 'about:blank', title: 'Não encontrado', status: 404, code: 'not_found' }, { status: 404, headers: { 'Content-Type': 'application/problem+json' } })
  const paymentsOff = [
    http.get('*/api/v1/admin/payments/account', off),
    http.get('*/api/v1/admin/payments/attention', off),
    http.get('*/api/v1/admin/orders/:orderId/charges', off),
  ]
  // Hoje reads the count of new Interessados (ADR 0043); a server with Meta off answers 0, and that is the default here.
  const leadsToday = http.get('*/api/v1/admin/leads/today', () => HttpResponse.json({ newCount: 0 }))
  const campaignsOff = http.get('*/api/v1/admin/campaigns/whatsapp/account', off)
  const billingOff = http.get('*/api/v1/admin/plan', off)
  return { ...original, setupServer: (...handlers: RequestHandler[]) => original.setupServer(storeWords, ...paymentsOff, leadsToday, campaignsOff, billingOff, ...handlers) }
})
