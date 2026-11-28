import type { Attribute, StorePreview, Storefront, StoreWords, Template, TemplateApplied } from '@encomendo/api'
import { http, HttpResponse } from 'msw'

import { settings } from '../catalogo/testkit'

/**
 * Fixtures and MSW handlers for Página da loja, written from the contract
 * (docs/api/openapi.yaml, tag `portal`): the answers are what the API will
 * send, and the handlers keep the page in memory so a save shows in the next
 * read, as it will on the real server. A test overrides one answer by putting
 * its own handler before these.
 */

export const genericWords: StoreWords = { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null }
export const motoWords: StoreWords = { item: 'peça', items: 'Peças', assembly: 'Instalação', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }

export const generico: Template = { key: 'generico', name: 'Genérico', words: genericWords, categories: [] }
export const motos: Template = {
  key: 'motos',
  name: 'Motos',
  words: motoWords,
  categories: ['Bancos'],
  field: { name: 'Moto', values: ['CB 500X'] },
  suggestedWorkflow: { id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d02', version: 1, name: 'Pronta entrega', statuses: [] },
}

export const motoField: Attribute = {
  id: '0190f3c4-5e1a-7b2c-8d3e-0000000000a9',
  name: 'Moto',
  position: 0,
  values: [{ id: '0190f3c4-5e1a-7b2c-8d3e-0000000000b9', label: 'CB 500X', usageCount: 0 }],
}

/** page is a Storefront with the defaults of a store that never saved its page. */
export function page(overrides: Partial<Storefront> = {}): Storefront {
  return {
    template: { key: 'generico', name: 'Genérico' },
    colour: 'grafite',
    sections: { kits: true, build: true, tracking: true },
    info: { extra: [] },
    published: false,
    address: 'https://altarpm.encomendo.com.br',
    version: 1,
    ...overrides,
  }
}

const money = (cents: number) => ({ cents, currency: 'BRL' })

export const previewOf = (words: StoreWords = genericWords): StorePreview => ({
  page: { published: false, name: 'Alta RPM', words, colour: 'grafite' },
  catalog: {
    categories: [],
    items: [{ id: '0190f3c4-5e1a-7b2c-8d3e-000000000501', name: 'Guidão baixo', price: money(30000), readyDays: 7, fitsValueIds: [], options: [], photos: [{ url: '/api/v1/store/photos/p1' }] }],
    kits: [
      {
        id: '0190f3c4-5e1a-7b2c-8d3e-000000000601',
        name: 'Kit Scrambler',
        price: money(90000),
        singleItemsTotal: money(95000),
        discount: money(5000),
        swapDiscount: 'keep',
        totalDays: 12,
        items: [],
        fitsValueIds: [],
        photos: [{ url: '/api/v1/store/photos/p2' }],
      },
    ],
  },
})

/** Seen is every write the screen made, by name, with its body. */
export interface Seen {
  writes: { name: string; body: Record<string, unknown> }[]
  wordsReads: number
}

/** Backend says what the handlers serve; `page` is changed in place by the writes. */
export interface Backend {
  page?: Storefront
  templates?: Template[]
  attributes?: Attribute[]
  preview?: StorePreview
  words?: StoreWords
  whatsappPhone?: string | null
}

/** serve answers the reads and writes of Página da loja from a page kept in memory. */
export function serve(backend: Backend = {}) {
  let current = backend.page ?? page()
  const seen: Seen = { writes: [], wordsReads: 0 }

  /** save records a write, bumps the version as the server does, and answers the page. */
  async function save(name: string, request: Request, change: (body: Record<string, unknown>) => Partial<Storefront>) {
    const body = (await request.json()) as Record<string, unknown>
    seen.writes.push({ name, body })
    current = { ...current, ...change(body), version: current.version + 1 }
    return current
  }

  const handlers = [
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings({ whatsappPhone: backend.whatsappPhone === undefined ? '5592991234567' : backend.whatsappPhone }))),
    http.get('*/api/v1/admin/store-words', () => {
      seen.wordsReads += 1
      return HttpResponse.json(backend.words ?? genericWords)
    }),
    http.get('*/api/v1/admin/portal', () => HttpResponse.json(current)),
    http.get('*/api/v1/admin/portal/templates', () => HttpResponse.json({ items: backend.templates ?? [generico, motos] })),
    http.get('*/api/v1/admin/catalog/attributes', () => HttpResponse.json({ items: backend.attributes ?? [] })),
    http.get('*/api/v1/admin/portal/preview', () => HttpResponse.json(backend.preview ?? previewOf(backend.words ?? genericWords))),
    http.put('*/api/v1/admin/portal/template', async ({ request }) => {
      const body = (await request.clone().json()) as { key: string }
      const chosen = (backend.templates ?? [generico, motos]).find((template) => template.key === body.key) ?? generico
      const saved = await save('template', request, () => ({ template: { key: chosen.key, name: chosen.name } }))
      const answer: TemplateApplied = { storefront: saved, ...(chosen.suggestedWorkflow === undefined ? {} : { suggestedWorkflow: chosen.suggestedWorkflow }) }
      return HttpResponse.json(answer)
    }),
    http.put('*/api/v1/admin/portal/look', async ({ request }) => HttpResponse.json(await save('look', request, (body) => ({ colour: body.colour as Storefront['colour'] })))),
    http.put('*/api/v1/admin/portal/sections', async ({ request }) =>
      HttpResponse.json(
        await save('sections', request, (body) => ({
          sections: body.sections as Storefront['sections'],
          ...(body.filterAttributeId === null ? { filterAttributeId: undefined } : { filterAttributeId: body.filterAttributeId as string }),
        })),
      ),
    ),
    http.put('*/api/v1/admin/portal/info', async ({ request }) => HttpResponse.json(await save('info', request, (body) => ({ info: body.info as Storefront['info'] })))),
    http.put('*/api/v1/admin/portal/pix', async ({ request }) =>
      HttpResponse.json(await save('pix', request, (body) => (body.pix === null ? { pix: undefined } : { pix: body.pix as Storefront['pix'] }))),
    ),
    http.post('*/api/v1/admin/portal/publish', async ({ request }) => HttpResponse.json(await save('publish', request, () => ({ published: true, publishedAt: '2026-11-28T12:00:00Z' })))),
    http.post('*/api/v1/admin/portal/unpublish', async ({ request }) => HttpResponse.json(await save('unpublish', request, () => ({ published: false })))),
    http.post('*/api/v1/admin/portal/photo-uploads', async ({ request }) => {
      const body = (await request.json()) as { slot: string }
      return HttpResponse.json({ key: `t/x/portal/${body.slot}/k1`, uploadUrl: `http://storage.test/up/${body.slot}`, method: 'PUT', headers: { 'Content-Type': 'image/jpeg' }, expiresAt: '2026-12-01T00:00:00Z' }, { status: 201 })
    }),
    http.put('http://storage.test/up/:slot', () => new HttpResponse(null, { status: 200 })),
    http.put('*/api/v1/admin/portal/photos/:slot', async ({ request, params }) => {
      const slot = String(params.slot) as 'logo' | 'cover'
      const photo = { url: `http://storage.test/photo/${slot}`, expiresAt: '2026-12-01T00:00:00Z' }
      return HttpResponse.json(await save(`photo:${slot}`, request, (body) => ({ [slot]: body.key === null ? undefined : photo })))
    }),
  ]
  return { handlers, seen, page: () => current }
}
