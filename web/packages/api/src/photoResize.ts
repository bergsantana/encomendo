/**
 * Client-side downscaling of a photo before it goes to storage.
 *
 * A phone photo is 4000 px and 5 MB; no slot of the store needs that, and the
 * store page would download it. Every upload of the admin (catalog item and
 * kit photos, the page's logo, cover and footer) goes through prepareImage
 * first. The server keeps its own limits (10 MB, JPEG, PNG or WebP by the
 * first bytes, ADR 0028): this is a courtesy to the owner's connection and the
 * client's page weight, never a gate.
 */

/**
 * maxPhotoEdge is the longest edge, in pixels, each slot keeps. A photo
 * larger than that is shrunk to it; a smaller one is never enlarged.
 */
export const maxPhotoEdge = { logo: 512, cover: 2400, footer: 2400, catalog: 1600 } as const

/** PhotoEdgeSlot names the slots of maxPhotoEdge. */
export type PhotoEdgeSlot = keyof typeof maxPhotoEdge

/** keepOriginalBytes is the size up to which a photo already within its edge is sent untouched (1 MB). */
export const keepOriginalBytes = 1024 * 1024

/** encodeQuality is the lossy quality of the re-encoded photo. */
export const encodeQuality = 0.85

/** DecodedImage is a photo read into pixels, with its displayed size (EXIF rotation applied). */
export interface DecodedImage {
  width: number
  height: number
  /** close frees the pixels; the browser's ImageBitmap has it. */
  close?: () => void
}

/** EncodedType is a type the browser may be asked to encode. */
export type EncodedType = 'image/webp' | 'image/jpeg'

/**
 * ImageCodec reads and writes pixels. The browser's canvas is the one real
 * implementation (browserImageCodec); tests inject a fake so the size math and
 * the decisions need no canvas.
 */
export interface ImageCodec {
  /** decode rejects when the file is not an image the browser can read. */
  decode(file: Blob): Promise<DecodedImage>
  /**
   * encode draws image at width x height and encodes it as type, or resolves
   * null when the browser cannot. It may also resolve a blob of another type
   * (a canvas that cannot encode WebP answers PNG), which the caller checks.
   * `flatten` paints white behind the image, for a type with no alpha.
   */
  encode(image: DecodedImage, size: { width: number; height: number }, type: EncodedType, quality: number, flatten: boolean): Promise<Blob | null>
}

/**
 * fitWithin returns the size of a width x height image shrunk so its longest
 * edge is at most maxEdge, keeping the aspect ratio and at least 1 px on the
 * short edge. An image already within maxEdge keeps its size: it never grows.
 */
export function fitWithin(width: number, height: number, maxEdge: number): { width: number; height: number } {
  const longest = Math.max(width, height)
  if (longest <= maxEdge) return { width, height }
  const scale = maxEdge / longest
  return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) }
}

const resizableTypes: readonly string[] = ['image/jpeg', 'image/png', 'image/webp']

/**
 * browserImageCodec returns the canvas codec, or undefined where there is no
 * `createImageBitmap` or no `document` (a test or worker without a canvas), in
 * which case prepareImage sends the original.
 */
export function browserImageCodec(): ImageCodec | undefined {
  if (typeof globalThis.createImageBitmap !== 'function' || typeof document === 'undefined') return undefined
  return {
    // 'from-image' applies the EXIF rotation, so a portrait phone photo is not drawn sideways.
    decode: (file) => globalThis.createImageBitmap(file, { imageOrientation: 'from-image' }),
    encode: (image, size, type, quality, flatten) => {
      const canvas = document.createElement('canvas')
      canvas.width = size.width
      canvas.height = size.height
      const context = canvas.getContext('2d')
      if (context === null) return Promise.resolve(null)
      if (flatten) {
        context.fillStyle = '#ffffff'
        context.fillRect(0, 0, size.width, size.height)
      }
      context.imageSmoothingQuality = 'high'
      context.drawImage(image as ImageBitmap, 0, 0, size.width, size.height)
      return new Promise((resolve) => {
        canvas.toBlob(resolve, type, quality)
      })
    },
  }
}

/**
 * prepareImage returns the blob to upload for file in a slot whose photos have
 * a longest edge of maxEdge:
 *
 *  - a photo already within maxEdge and up to keepOriginalBytes is the
 *    original, untouched;
 *  - otherwise it is shrunk to maxEdge (never enlarged, aspect ratio kept,
 *    EXIF rotation applied) and encoded as WebP at 0.85, which keeps a logo's
 *    transparency; a browser that cannot encode WebP gets JPEG at 0.85 on a
 *    white ground;
 *  - a file that is not a JPEG, PNG or WebP, one the browser cannot decode,
 *    and one the browser cannot re-encode are the original, so the usual type
 *    and size checks and the server answer for them;
 *  - a photo that did not need shrinking and would come out no smaller is the
 *    original.
 *
 * The returned blob's `type` is what the upload must declare: the signed
 * upload pins its Content-Type (ADR 0024), so ask for the upload after this.
 * codec defaults to the browser's canvas.
 */
export async function prepareImage(file: Blob, maxEdge: number, codec: ImageCodec | undefined = browserImageCodec()): Promise<Blob> {
  if (codec === undefined || !resizableTypes.includes(file.type)) return file
  let image: DecodedImage
  try {
    image = await codec.decode(file)
  } catch {
    return file
  }
  try {
    const size = fitWithin(image.width, image.height, maxEdge)
    const shrunk = size.width !== image.width || size.height !== image.height
    if (!shrunk && file.size <= keepOriginalBytes) return file
    const encoded = await encodeSmall(codec, image, size)
    if (encoded === null || (!shrunk && encoded.size >= file.size)) return file
    return encoded
  } catch {
    return file
  } finally {
    image.close?.()
  }
}

/** encodeSmall tries WebP, then JPEG, and resolves null when the browser makes neither. */
async function encodeSmall(codec: ImageCodec, image: DecodedImage, size: { width: number; height: number }): Promise<Blob | null> {
  const webp = await codec.encode(image, size, 'image/webp', encodeQuality, false)
  if (webp !== null && webp.type === 'image/webp') return webp
  const jpeg = await codec.encode(image, size, 'image/jpeg', encodeQuality, true)
  return jpeg !== null && jpeg.type === 'image/jpeg' ? jpeg : null
}
