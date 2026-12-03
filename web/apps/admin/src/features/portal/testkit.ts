import type { Attribute, StoreFooterRequest, StoreThemeColours, ThemePreset, StoreHeaderRequest, StoreHero, StoreHeroRequest, StorePreview, Storefront, StoreWords, Template, TemplateApplied, TemplatePresentation } from '@encomendo/api'
import { themePresets } from '@encomendo/storefront'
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
/** motoStyles are the page styles of Motos, in display order, Padrão left out as the server does. */
export const motoStyles: TemplatePresentation[] = [
  { key: 'motos_cruiser_1', name: 'Custom' },
  { key: 'motos_cruiser_2', name: 'Clássica' },
  { key: 'motos_sport', name: 'Esportiva' },
]

export const motos: Template = {
  key: 'motos',
  name: 'Motos',
  words: motoWords,
  categories: ['Bancos'],
  presentations: motoStyles,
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
    onlinePaymentApproved: false,
    address: 'https://altarpm.encomendo.com.br',
    version: 1,
    ...overrides,
  }
}

/** motosPage is a Storefront of the Motos template, with a style and a hero, as the server answers one. */
export function motosPage(overrides: Partial<Storefront> = {}): Storefront {
  return page({
    template: { key: 'motos', name: 'Motos' },
    presentationKey: 'motos_cruiser_2',
    hero: { title: 'Alta RPM', text: 'Peças para a sua moto', cta: 'kits', focalPoint: { x: 30, y: 60 } },
    ...overrides,
  })
}

/** presetColours are the thirteen colours of a ready-made combination, so a test starts from one the server accepts. */
export function presetColours(key: ThemePreset): StoreThemeColours {
  const found = themePresets.find((entry) => entry.key === key)
  if (found === undefined) throw new Error(`no combination ${key}`)
  return { ...found.colours }
}

/** propOf reads a prop of a mounted component as the type the test knows it has (a wrapper made by `mount` loses its props' types). */
export function propOf<T>(wrapper: { props: () => unknown }, key: string): T {
  return (wrapper.props() as Record<string, unknown>)[key] as T
}

const money = (cents: number) => ({ cents, currency: 'BRL' })

export const previewOf = (words: StoreWords = genericWords): StorePreview => ({
  page: { published: false, name: 'Alta RPM', words, colour: 'grafite' },
  catalog: {
    categories: [],
    items: [{ id: '0190f3c4-5e1a-7b2c-8d3e-000000000501', name: 'Guidão baixo', price: money(30000), readyDays: 7, fitsValueIds: [], options: [], photos: [{ url: 'https://photos.example/t/p1?sig=1' }], priceOnRequest: false }],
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
        photos: [{ url: 'https://photos.example/t/p2?sig=1' }],
        priceOnRequest: false,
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

  /** savedHero is the hero a PUT /portal/look saves: text trimmed, blank parts dropped, nothing left is no hero. */
  function savedHero(hero: StoreHeroRequest | null): StoreHero | undefined {
    if (hero === null) return undefined
    const title = hero.title?.trim() ?? ''
    const text = hero.text?.trim() ?? ''
    const kept: StoreHero = {
      ...(title === '' ? {} : { title }),
      ...(text === '' ? {} : { text }),
      ...(hero.cta === undefined || hero.cta === '' ? {} : { cta: hero.cta }),
      ...(hero.focalPoint === undefined ? {} : { focalPoint: hero.focalPoint }),
      ...(hero.label === undefined || hero.label.trim() === '' ? {} : { label: hero.label.trim() }),
      ...(hero.shade === undefined ? {} : { shade: hero.shade }),
      ...(hero.panel === true ? { panel: true } : {}),
    }
    return Object.keys(kept).length === 0 ? undefined : kept
  }

  /** savedHeader is the header a PUT /portal/look saves: the cart label reads "Carrinho" when blank, as the server normalises it. */
  function savedHeader(header: StoreHeaderRequest): Storefront['header'] {
    return { brand: header.brand, links: header.links, cartLabel: header.cartLabel ?? 'Carrinho', ...(header.cart === undefined || header.cart === '' ? {} : { cart: header.cart }) }
  }

  /** savedFooter is the footer a PUT /portal/look saves: the request as it is, with the shade it leaves out. */
  function savedFooter(footer: StoreFooterRequest): Storefront['footer'] {
    return footer as Storefront['footer']
  }

  /** look is what a PUT /portal/look changes: the colour always, the style and the hero when the body has them (absent keeps, null or empty clears). */
  function look(body: Record<string, unknown>): Partial<Storefront> {
    const change: Partial<Storefront> = { colour: body.colour as Storefront['colour'] }
    if ('presentationKey' in body) change.presentationKey = body.presentationKey === null || body.presentationKey === '' ? undefined : (body.presentationKey as string)
    if ('hero' in body) change.hero = savedHero(body.hero as StoreHeroRequest | null)
    if ('theme' in body) change.theme = (body.theme ?? undefined) as Storefront['theme']
    if ('header' in body) change.header = body.header === null ? undefined : savedHeader(body.header as StoreHeaderRequest)
    if ('strip' in body) change.strip = body.strip === null ? undefined : (body.strip as Storefront['strip'])
    if ('footer' in body) change.footer = body.footer === null ? undefined : savedFooter(body.footer as StoreFooterRequest)
    return change
  }

  /** withoutFocalPoint is the page after a new or removed cover: the server clears the point and keeps the rest of the hero. */
  function withoutFocalPoint(hero: StoreHero | undefined): StoreHero | undefined {
    if (hero === undefined) return undefined
    const rest: StoreHero = { ...hero }
    delete rest.focalPoint
    return Object.keys(rest).length === 0 ? undefined : rest
  }

  /** withoutFooterFocalPoint is the footer after a new or removed footer photo: the server clears the point. */
  function withoutFooterFocalPoint(footer: NonNullable<Storefront['footer']>): Storefront['footer'] {
    const rest = { ...footer }
    delete rest.imageFocalPoint
    return rest
  }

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
      const resets = current.presentationKey !== undefined && !(chosen.presentations ?? []).some((style) => style.key === current.presentationKey)
      const saved = await save('template', request, () => ({
        template: { key: chosen.key, name: chosen.name },
        ...(resets ? { presentationKey: undefined } : {}),
      }))
      const answer: TemplateApplied = {
        storefront: saved,
        ...(chosen.suggestedWorkflow === undefined ? {} : { suggestedWorkflow: chosen.suggestedWorkflow }),
        ...(resets ? { presentationReset: true } : {}),
      }
      return HttpResponse.json(answer)
    }),
    http.put('*/api/v1/admin/portal/look', async ({ request }) => HttpResponse.json(await save('look', request, look))),
    http.put('*/api/v1/admin/portal/sections', async ({ request }) =>
      HttpResponse.json(
        await save('sections', request, (body) => ({
          sections: body.sections as Storefront['sections'],
          ...(body.filterAttributeId === null ? { filterAttributeId: undefined } : { filterAttributeId: body.filterAttributeId as string }),
          ...('catalogDisplay' in body ? { catalogDisplay: (body.catalogDisplay ?? undefined) as Storefront['catalogDisplay'] } : {}),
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
      const slot = String(params.slot) as 'logo' | 'cover' | 'footer'
      const field = slot === 'footer' ? 'footerImage' : slot
      const photo = { url: `http://storage.test/photo/${slot}`, expiresAt: '2026-12-01T00:00:00Z' }
      return HttpResponse.json(
        await save(`photo:${slot}`, request, (body) => ({
          [field]: body.key === null ? undefined : photo,
          ...(slot === 'cover' ? { hero: withoutFocalPoint(current.hero) } : {}),
          ...(slot === 'footer' && current.footer !== undefined ? { footer: withoutFooterFocalPoint(current.footer) } : {}),
        })),
      )
    }),
  ]
  return { handlers, seen, page: () => current }
}
