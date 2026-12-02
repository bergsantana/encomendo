import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { PhotoFileError, PhotoUploadError } from './catalog'
import { createHttpClient } from './http'
import {
  getStoreWords,
  getStorefront,
  listTemplates,
  previewStorefront,
  publishStorefront,
  requestPortalPhotoUpload,
  saveStorefrontInfo,
  saveStorefrontLook,
  saveStorefrontPix,
  saveStorefrontSections,
  setPortalPhoto,
  unpublishStorefront,
  uploadPortalPhoto,
  useTemplate,
} from './portal'

const base = 'http://api.test'
const admin = `${base}/api/v1/admin`
const storage = 'http://storage.test'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.unstubAllGlobals()
})
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })
const storefront = { template: { key: 'motos', name: 'Motos' }, colour: 'grafite', published: false, version: 4 }

function problem(status: number, code: string): Response {
  return HttpResponse.json({ status, code, title: 'Problema' }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

interface Seen {
  method: string
  body: unknown
  authorization: string | null
}

function record(method: 'get' | 'post' | 'put', path: string, answer: unknown, status = 200): Seen[] {
  const seen: Seen[] = []
  server.use(
    http[method](`${admin}${path}`, async ({ request }) => {
      const text = await request.text()
      seen.push({ method: request.method, body: text === '' ? undefined : JSON.parse(text), authorization: request.headers.get('Authorization') })
      return HttpResponse.json(answer as Record<string, unknown>, { status })
    }),
  )
  return seen
}

function first(seen: Seen[]): Seen {
  const found = seen[0]
  if (found === undefined) throw new Error('the call never happened')
  return found
}

describe('reading', () => {
  it('reads the page, the templates, the preview and the words with the staff token', async () => {
    const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
    const seen = [
      record('get', '/portal', storefront),
      record('get', '/portal/templates', { items: [] }),
      record('get', '/portal/preview', { page: { name: 'Alta' }, catalog: { items: [] } }),
      record('get', '/store-words', words),
    ]

    await expect(getStorefront(client)).resolves.toEqual(storefront)
    await expect(listTemplates(client)).resolves.toEqual({ items: [] })
    await expect(previewStorefront(client)).resolves.toMatchObject({ page: { name: 'Alta' } })
    await expect(getStoreWords(client)).resolves.toEqual(words)

    for (const calls of seen) expect(first(calls).authorization).toBe('Bearer access-1')
  })
})

describe('saving', () => {
  it('uses a template with its version', async () => {
    const seen = record('put', '/portal/template', { storefront, suggestedWorkflow: { id: 'w1', version: 1, name: 'Encomenda' } })

    await expect(useTemplate(client, { key: 'motos', version: 4 })).resolves.toMatchObject({ suggestedWorkflow: { name: 'Encomenda' } })
    expect(first(seen)).toMatchObject({ method: 'PUT', body: { key: 'motos', version: 4 } })
  })

  it.each([
    ['look', () => saveStorefrontLook(client, { colour: 'azul', version: 4 }), { colour: 'azul', version: 4 }],
    [
      'sections',
      () => saveStorefrontSections(client, { sections: { kits: true, build: false, tracking: true }, filterAttributeId: null, version: 4 }),
      { sections: { kits: true, build: false, tracking: true }, filterAttributeId: null, version: 4 },
    ],
    ['info', () => saveStorefrontInfo(client, { info: { hours: 'Seg a sex', extra: [] }, version: 4 }), { info: { hours: 'Seg a sex', extra: [] }, version: 4 }],
    ['pix', () => saveStorefrontPix(client, { pix: null, version: 4 }), { pix: null, version: 4 }],
  ])('puts the %s tab with its body', async (path, call, body) => {
    const seen = record('put', `/portal/${path}`, storefront)

    await expect(call()).resolves.toEqual(storefront)
    expect(first(seen)).toMatchObject({ method: 'PUT', body })
  })

  it.each([
    [400, 'invalid'],
    [403, 'forbidden'],
    [409, 'version_conflict'],
  ])('maps %i %s from a save', async (status, code) => {
    server.use(http.put(`${admin}/portal/look`, () => problem(status, code)))

    await expect(saveStorefrontLook(client, { colour: 'azul', version: 1 })).rejects.toMatchObject({ status, code })
  })
})

describe('publishing', () => {
  it('publishes and unpublishes with the version', async () => {
    const published = record('post', '/portal/publish', { ...storefront, published: true })
    const unpublished = record('post', '/portal/unpublish', storefront)

    await expect(publishStorefront(client, { version: 4 })).resolves.toMatchObject({ published: true })
    await unpublishStorefront(client, { version: 5 })

    expect(first(published).body).toEqual({ version: 4 })
    expect(first(unpublished).body).toEqual({ version: 5 })
  })

  it('maps nothing_published without publishing', async () => {
    server.use(http.post(`${admin}/portal/publish`, () => problem(409, 'nothing_published')))

    await expect(publishStorefront(client, { version: 4 })).rejects.toMatchObject({ status: 409, code: 'nothing_published' })
  })
})

describe('photos', () => {
  const upload = { key: 'k1', uploadUrl: `${storage}/put`, method: 'PUT', headers: { 'Content-Type': 'image/png' }, expiresAt: '2026-12-01T00:00:00Z' }
  const png = new Blob(['x'], { type: 'image/png' })

  it('requests an upload for a slot and confirms or removes a photo', async () => {
    const requested = record('post', '/portal/photo-uploads', upload, 201)
    const confirmed = record('put', '/portal/photos/logo', storefront)
    const removed = record('put', '/portal/photos/cover', storefront)

    await requestPortalPhotoUpload(client, { slot: 'logo', contentType: 'image/png' })
    await setPortalPhoto(client, 'logo', { key: 'k1', version: 4 })
    await setPortalPhoto(client, 'cover', { key: null, version: 4 })

    expect(first(requested).body).toEqual({ slot: 'logo', contentType: 'image/png' })
    expect(first(confirmed).body).toEqual({ key: 'k1', version: 4 })
    expect(first(removed).body).toEqual({ key: null, version: 4 })
  })

  it('uploads a file: request, storage PUT without credentials, then confirm', async () => {
    record('post', '/portal/photo-uploads', upload, 201)
    const confirmed = record('put', '/portal/photos/logo', storefront)
    let storageAuth: string | null = 'unset'
    server.use(
      http.put(`${storage}/put`, ({ request }) => {
        storageAuth = request.headers.get('Authorization')
        return new HttpResponse(null, { status: 200 })
      }),
    )

    await expect(uploadPortalPhoto(client, { slot: 'logo', file: png, version: 4 })).resolves.toEqual(storefront)

    expect(storageAuth).toBeNull()
    expect(first(confirmed).body).toEqual({ key: 'k1', version: 4 })
  })

  it.each([
    ['logo', 512, 384],
    ['cover', 2400, 1800],
    ['footer', 2400, 1800],
  ] as const)('shrinks a large %s photo to its slot, as WebP, before asking for the upload', async (slot, width, height) => {
    const sizes: number[][] = []
    const canvas = {
      width: 0,
      height: 0,
      getContext: () => ({ drawImage: () => undefined }),
      toBlob: (done: (blob: Blob | null) => void, type: string) => {
        sizes.push([canvas.width, canvas.height])
        done(new Blob(['shrunk'], { type }))
      },
    }
    vi.stubGlobal('createImageBitmap', () => Promise.resolve({ width: 4000, height: 3000 }))
    vi.stubGlobal('document', { createElement: () => canvas })
    const requested = record('post', '/portal/photo-uploads', upload, 201)
    record('put', `/portal/photos/${slot}`, storefront)
    server.use(http.put(`${storage}/put`, () => new HttpResponse(null, { status: 200 })))
    // 6 MB: over the 5 MB a logo or cover may weigh, so only the shrunk photo passes the check.
    const phonePhoto = new Blob([new Uint8Array(6 * 1024 * 1024)], { type: 'image/jpeg' })

    await expect(uploadPortalPhoto(client, { slot, file: phonePhoto, version: 4 })).resolves.toEqual(storefront)

    expect(first(requested).body).toEqual({ slot, contentType: 'image/webp' })
    expect(sizes).toEqual([[width, height]])
  })

  it('refuses a wrong type or a file over 5 MB before any request', async () => {
    const gif = new Blob(['x'], { type: 'image/gif' })
    const big = new Blob([new Uint8Array(5 * 1024 * 1024 + 1)], { type: 'image/jpeg' })

    await expect(uploadPortalPhoto(client, { slot: 'logo', file: gif, version: 1 })).rejects.toMatchObject({ code: 'photo_type_unsupported' })
    await expect(uploadPortalPhoto(client, { slot: 'cover', file: big, version: 1 })).rejects.toBeInstanceOf(PhotoFileError)
    await expect(uploadPortalPhoto(client, { slot: 'cover', file: big, version: 1 })).rejects.toMatchObject({ code: 'photo_too_large' })
  })

  it('confirms nothing when storage refuses', async () => {
    record('post', '/portal/photo-uploads', upload, 201)
    const confirmed = record('put', '/portal/photos/logo', storefront)
    server.use(http.put(`${storage}/put`, () => new HttpResponse(null, { status: 403 })))

    await expect(uploadPortalPhoto(client, { slot: 'logo', file: png, version: 4 })).rejects.toBeInstanceOf(PhotoUploadError)
    expect(confirmed).toHaveLength(0)
  })

  it('maps photo_invalid from the confirmation', async () => {
    record('post', '/portal/photo-uploads', upload, 201)
    server.use(
      http.put(`${storage}/put`, () => new HttpResponse(null, { status: 200 })),
      http.put(`${admin}/portal/photos/logo`, () => problem(400, 'photo_invalid')),
    )

    await expect(uploadPortalPhoto(client, { slot: 'logo', file: png, version: 4 })).rejects.toMatchObject({ code: 'photo_invalid' })
  })
})
