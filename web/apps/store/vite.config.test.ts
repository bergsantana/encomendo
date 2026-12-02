import { describe, expect, it } from 'vitest'

import config from './vite.config'

// The API tells stores apart by the request's Host (altarpm.localhost), so the dev
// proxy must pass the browser's Host through. Vite's default rewrites it to the API's
// address, and the store page then answers "Loja não encontrada" under `make dev-up`.
describe('the dev proxy', () => {
  it('keeps the browser Host for every proxied path', () => {
    const proxy = config.server?.proxy ?? {}
    expect(Object.keys(proxy).sort()).toEqual(['/api', '/auth'])
    for (const [path, rule] of Object.entries(proxy)) {
      expect(rule, path).toMatchObject({ changeOrigin: false })
    }
  })
})
