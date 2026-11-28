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
 */
vi.mock('msw/node', async (importOriginal) => {
  const original = await importOriginal<typeof MswNode>()
  const storeWords = http.get('*/api/v1/admin/store-words', () => HttpResponse.json({ item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null }))
  return { ...original, setupServer: (...handlers: RequestHandler[]) => original.setupServer(storeWords, ...handlers) }
})
