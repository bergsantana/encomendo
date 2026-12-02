import { afterEach, describe, expect, it, vi } from 'vitest'

import {
  browserImageCodec,
  type DecodedImage,
  type EncodedType,
  fitWithin,
  type ImageCodec,
  keepOriginalBytes,
  maxPhotoEdge,
  prepareImage,
} from './photoResize'

const blob = (type: string, size: number) => new Blob([new Uint8Array(size)], { type })

/** fakeCodec decodes to the given size and encodes to whatever `produce` says, recording what it was asked. */
function fakeCodec(
  image: DecodedImage | Error,
  produce: (type: EncodedType) => Blob | null = (type) => blob(type, 10),
): ImageCodec & { asked: { size: { width: number; height: number }; type: EncodedType; quality: number; flatten: boolean }[] } {
  const asked: { size: { width: number; height: number }; type: EncodedType; quality: number; flatten: boolean }[] = []
  return {
    asked,
    decode: () => (image instanceof Error ? Promise.reject(image) : Promise.resolve(image)),
    encode: (_image, size, type, quality, flatten) => {
      asked.push({ size, type, quality, flatten })
      return Promise.resolve(produce(type))
    },
  }
}

describe('fitWithin', () => {
  it.each([
    ['a landscape photo', 4000, 3000, 1600, 1600, 1200],
    ['a portrait photo', 3000, 4000, 1600, 1200, 1600],
    ['a square photo', 2000, 2000, 512, 512, 512],
    ['a photo exactly at the limit', 1600, 900, 1600, 1600, 900],
    ['a smaller photo, which never grows', 800, 600, 1600, 800, 600],
    ['a very wide strip, kept at one pixel', 5000, 1, 1000, 1000, 1],
  ])('%s', (_name, width, height, edge, wantWidth, wantHeight) => {
    expect(fitWithin(width, height, edge)).toEqual({ width: wantWidth, height: wantHeight })
  })

  it('knows the edge of every slot', () => {
    expect(maxPhotoEdge).toEqual({ logo: 512, cover: 2400, footer: 2400, catalog: 1600 })
  })
})

describe('prepareImage', () => {
  it('shrinks a large photo and encodes it as WebP at 0.85', async () => {
    const codec = fakeCodec({ width: 4000, height: 3000 })
    const out = await prepareImage(blob('image/jpeg', 5 * 1024 * 1024), 1600, codec)

    expect(out.type).toBe('image/webp')
    expect(codec.asked).toEqual([{ size: { width: 1600, height: 1200 }, type: 'image/webp', quality: 0.85, flatten: false }])
  })

  it('sends the original when the photo is within the edge and up to 1 MB', async () => {
    const original = blob('image/png', keepOriginalBytes)
    const codec = fakeCodec({ width: 800, height: 600 })

    expect(await prepareImage(original, 1600, codec)).toBe(original)
    expect(codec.asked).toEqual([])
  })

  it('re-encodes a photo within the edge that is over 1 MB, without changing its size', async () => {
    const codec = fakeCodec({ width: 1200, height: 800 })
    const out = await prepareImage(blob('image/jpeg', keepOriginalBytes + 1), 1600, codec)

    expect(out.type).toBe('image/webp')
    expect(codec.asked[0]?.size).toEqual({ width: 1200, height: 800 })
  })

  it('keeps the original when re-encoding a photo that did not need shrinking comes out no smaller', async () => {
    const original = blob('image/jpeg', keepOriginalBytes + 1)
    const codec = fakeCodec({ width: 1200, height: 800 }, (type) => blob(type, keepOriginalBytes + 5))

    expect(await prepareImage(original, 1600, codec)).toBe(original)
  })

  it('uses the shrunk photo even when it is not smaller, since the pixels changed', async () => {
    const codec = fakeCodec({ width: 4000, height: 3000 }, (type) => blob(type, 100))
    const out = await prepareImage(blob('image/jpeg', 50), 1600, codec)

    expect(out.type).toBe('image/webp')
  })

  it('falls back to JPEG on a white ground when the browser cannot encode WebP', async () => {
    // A canvas that cannot encode WebP answers PNG for it.
    const codec = fakeCodec({ width: 4000, height: 3000 }, (type) => (type === 'image/webp' ? blob('image/png', 10) : blob(type, 10)))
    const out = await prepareImage(blob('image/png', 3 * 1024 * 1024), 1600, codec)

    expect(out.type).toBe('image/jpeg')
    expect(codec.asked.map((a) => [a.type, a.quality, a.flatten])).toEqual([
      ['image/webp', 0.85, false],
      ['image/jpeg', 0.85, true],
    ])
  })

  it('sends the original when the browser encodes neither WebP nor JPEG', async () => {
    const original = blob('image/jpeg', 3 * 1024 * 1024)
    const codec = fakeCodec({ width: 4000, height: 3000 }, () => null)

    expect(await prepareImage(original, 1600, codec)).toBe(original)
  })

  it('sends the original when the photo cannot be decoded', async () => {
    const original = blob('image/png', 3 * 1024 * 1024)

    expect(await prepareImage(original, 1600, fakeCodec(new Error('not an image')))).toBe(original)
  })

  it('sends the original when encoding throws', async () => {
    const original = blob('image/png', 3 * 1024 * 1024)
    const codec = fakeCodec({ width: 4000, height: 3000 })
    codec.encode = () => Promise.reject(new Error('canvas lost'))

    expect(await prepareImage(original, 1600, codec)).toBe(original)
  })

  it('leaves a type the server refuses to the usual checks, without decoding', async () => {
    const gif = blob('image/gif', 3 * 1024 * 1024)
    const codec = fakeCodec({ width: 4000, height: 3000 })
    const decode = vi.spyOn(codec, 'decode')

    expect(await prepareImage(gif, 1600, codec)).toBe(gif)
    expect(decode).not.toHaveBeenCalled()
  })

  it('sends the original without a canvas, as in a test or a worker', async () => {
    const original = blob('image/jpeg', 3 * 1024 * 1024)

    expect(await prepareImage(original, 1600, undefined)).toBe(original)
  })

  it('frees the decoded pixels', async () => {
    const close = vi.fn()
    await prepareImage(blob('image/jpeg', 3 * 1024 * 1024), 1600, fakeCodec({ width: 4000, height: 3000, close }))

    expect(close).toHaveBeenCalledOnce()
  })
})

/** browserCodec is the canvas codec, which the test has made possible by stubbing the browser. */
function browserCodec(): ImageCodec {
  const codec = browserImageCodec()
  if (codec === undefined) throw new Error('the stubbed browser has no codec')
  return codec
}

describe('browserImageCodec', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('is missing where there is no createImageBitmap or no document', () => {
    expect(browserImageCodec()).toBeUndefined()
    vi.stubGlobal('createImageBitmap', vi.fn())
    expect(browserImageCodec()).toBeUndefined()
  })

  it('decodes with the EXIF rotation and draws and encodes on a canvas', async () => {
    const bitmap = { width: 3000, height: 4000 }
    const createImageBitmap = vi.fn(() => Promise.resolve(bitmap))
    const calls: string[] = []
    const context = {
      imageSmoothingQuality: 'low',
      fillStyle: '',
      fillRect: () => calls.push('fill'),
      drawImage: (...args: unknown[]) => calls.push(`draw ${String(args.slice(1))}`),
    }
    const canvas = {
      width: 0,
      height: 0,
      getContext: () => context,
      toBlob: (done: (b: Blob | null) => void, type: string, quality: number) => {
        calls.push(`toBlob ${type} ${quality} ${canvas.width}x${canvas.height}`)
        done(new Blob(['x'], { type }))
      },
    }
    vi.stubGlobal('createImageBitmap', createImageBitmap)
    vi.stubGlobal('document', { createElement: () => canvas })

    const codec = browserCodec()
    const file = blob('image/jpeg', 10)
    const image = await codec.decode(file)
    const out = await codec.encode(image, { width: 1200, height: 1600 }, 'image/jpeg', 0.85, true)

    expect(createImageBitmap).toHaveBeenCalledWith(file, { imageOrientation: 'from-image' })
    expect(calls).toEqual(['fill', 'draw 0,0,1200,1600', 'toBlob image/jpeg 0.85 1200x1600'])
    expect(context.imageSmoothingQuality).toBe('high')
    expect(out?.type).toBe('image/jpeg')
  })

  it('has no blob when the canvas has no 2d context', async () => {
    vi.stubGlobal('createImageBitmap', vi.fn())
    vi.stubGlobal('document', { createElement: () => ({ getContext: () => null }) })

    expect(await browserCodec().encode({ width: 1, height: 1 }, { width: 1, height: 1 }, 'image/webp', 0.85, false)).toBeNull()
  })
})
