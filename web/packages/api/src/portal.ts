import { maxPhotoEdge, prepareImage } from './photoResize'
import { defaultStorageTimeoutMs, PhotoFileError, putToStorage } from './catalog'
import type { HttpClient } from './http'
import type { StoreWords } from './store'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** Storefront is the Página da loja as the owner and admins edit it, with its `version`. */
export type Storefront = Schemas['Storefront']
/** Template is one niche template: its words, categories, "Serve em" field and suggested status list. */
export type Template = Schemas['Template']
/** TemplatePresentation is one "Estilo da página" of a Modelo, Padrão not included. */
export type TemplatePresentation = Schemas['TemplatePresentation']
/** StoreHeroRequest is the hero as the owner sends it: blank title or text means the store's own, an empty cta no button. */
export type StoreHeroRequest = Schemas['StoreHeroRequest']
/** StoreHeader is "Cabeçalho" as stored (ADR 0037). */
export type StoreHeader = Schemas['StoreHeader']
/** StoreHeaderRequest is "Cabeçalho" as the owner sends it. */
export type StoreHeaderRequest = Schemas['StoreHeaderRequest']
/** StoreStrip is "Faixa abaixo do banner" as stored. */
export type StoreStrip = Schemas['StoreStrip']
/** StoreStripRequest is the strip as the owner sends it. */
export type StoreStripRequest = Schemas['StoreStripRequest']
/** StoreFooter is "Rodapé" as stored. */
export type StoreFooter = Schemas['StoreFooter']
/** StoreFooterRequest is "Rodapé" as the owner sends it. */
export type StoreFooterRequest = Schemas['StoreFooterRequest']
/** TemplateList is every template the store may use. */
export type TemplateList = Schemas['TemplateList']
/** TemplateApplied is the page after "Usar este modelo", and the status list the template suggests when it differs. */
export type TemplateApplied = Schemas['TemplateApplied']
/** UseTemplateRequest is the body of PUT /portal/template. */
export type UseTemplateRequest = Schemas['UseTemplateRequest']
/** PortalLookRequest is the body of PUT /portal/look: the brand colour. */
export type PortalLookRequest = Schemas['PortalLookRequest']
/** PortalSectionsRequest is the body of PUT /portal/sections: the switches and the "Filtro da página". */
export type PortalSectionsRequest = Schemas['PortalSectionsRequest']
/** PortalInfoRequest is the body of PUT /portal/info. */
export type PortalInfoRequest = Schemas['PortalInfoRequest']
/** PortalPixRequest is the body of PUT /portal/pix; a null `pix` removes the key. */
export type PortalPixRequest = Schemas['PortalPixRequest']
/** PortalPhotoSlot is which photo of the page: the logo or the cover. */
export type PortalPhotoSlot = Schemas['PortalPhotoSlot']
/** PortalPhotoUploadRequest asks where to upload a logo or a cover. */
export type PortalPhotoUploadRequest = Schemas['PortalPhotoUploadRequest']
/** PortalPhotoRequest is the body of PUT /portal/photos/{slot}; a null `key` removes the photo. */
export type PortalPhotoRequest = Schemas['PortalPhotoRequest']
/** PortalVersionRequest is the body of publish and unpublish: the page's `version`. */
export type PortalVersionRequest = Schemas['VersionRequest']
/** StorePreview is the page and catalog as clients would see them, published data, for the builder's preview. */
export type StorePreview = Schemas['StorePreview']

// Every call is for staff with `portal:write`, so none is anonymous. The words
// call is for any member (the admin shows the store's niche words).

const admin = '/api/v1/admin'
const portal = `${admin}/portal`

/** getStorefront calls GET /api/v1/admin/portal. */
export function getStorefront(client: HttpClient): Promise<Storefront> {
  return client.get<Storefront>(portal)
}

/** listTemplates calls GET /api/v1/admin/portal/templates. */
export function listTemplates(client: HttpClient): Promise<TemplateList> {
  return client.get<TemplateList>(`${portal}/templates`)
}

/**
 * useTemplate calls PUT /api/v1/admin/portal/template ("Usar modelo"). The
 * store's words change; missing categories and the "Serve em" field are
 * created and nothing is deleted. The answer names the status list the
 * template suggests when it is not the store's.
 */
export function useTemplate(client: HttpClient, body: UseTemplateRequest): Promise<TemplateApplied> {
  return client.put<TemplateApplied>(`${portal}/template`, body)
}

/** saveStorefrontLook calls PUT …/portal/look ("Cor da loja"). A stale `version` throws `version_conflict`. */
export function saveStorefrontLook(client: HttpClient, body: PortalLookRequest): Promise<Storefront> {
  return client.put<Storefront>(`${portal}/look`, body)
}

/** saveStorefrontSections calls PUT …/portal/sections. Both Kits prontos and Monte o seu off throws `invalid`. */
export function saveStorefrontSections(client: HttpClient, body: PortalSectionsRequest): Promise<Storefront> {
  return client.put<Storefront>(`${portal}/sections`, body)
}

/** saveStorefrontInfo calls PUT …/portal/info ("Informações"). */
export function saveStorefrontInfo(client: HttpClient, body: PortalInfoRequest): Promise<Storefront> {
  return client.put<Storefront>(`${portal}/info`, body)
}

/** saveStorefrontPix calls PUT …/portal/pix ("Pagamento"); the server normalizes the key and refuses a wrong one with `invalid`. */
export function saveStorefrontPix(client: HttpClient, body: PortalPixRequest): Promise<Storefront> {
  return client.put<Storefront>(`${portal}/pix`, body)
}

/** requestPortalPhotoUpload calls POST …/portal/photo-uploads: where to send the logo or the cover. */
export function requestPortalPhotoUpload(client: HttpClient, body: PortalPhotoUploadRequest): Promise<Schemas['PhotoUpload']> {
  return client.post<Schemas['PhotoUpload']>(`${portal}/photo-uploads`, body)
}

/** setPortalPhoto calls PUT …/portal/photos/{slot}: it confirms an upload by its `key`, or removes the photo with a null one. */
export function setPortalPhoto(client: HttpClient, slot: PortalPhotoSlot, body: PortalPhotoRequest): Promise<Storefront> {
  return client.put<Storefront>(`${portal}/photos/${slot}`, body)
}

/** publishStorefront calls POST …/portal/publish. With no item or kit "No portal" it throws `nothing_published` and publishes nothing. */
export function publishStorefront(client: HttpClient, body: PortalVersionRequest): Promise<Storefront> {
  return client.post<Storefront>(`${portal}/publish`, body)
}

/** unpublishStorefront calls POST …/portal/unpublish ("Tirar do ar"); tracking links keep working. */
export function unpublishStorefront(client: HttpClient, body: PortalVersionRequest): Promise<Storefront> {
  return client.post<Storefront>(`${portal}/unpublish`, body)
}

/** previewStorefront calls GET …/portal/preview: the store page and catalog shapes, with published data. */
export function previewStorefront(client: HttpClient): Promise<StorePreview> {
  return client.get<StorePreview>(`${portal}/preview`)
}

/** getStoreWords calls GET /api/v1/admin/store-words: the niche words of the store's template, for every screen of the admin. */
export function getStoreWords(client: HttpClient): Promise<StoreWords> {
  return client.get<StoreWords>(`${admin}/store-words`)
}

/** PortalPhotoUploadInput names the slot and the file to upload. */
export interface PortalPhotoUploadInput {
  slot: PortalPhotoSlot
  file: Blob
  version: number
  /** signal aborts the storage `PUT`. The abort is rethrown as is. */
  signal?: AbortSignal
}

// The server is the gate (size and dimensions); this spares a pointless
// upload of a file that is clearly too big for a logo or a cover (5 MB).
const maxPortalPhotoBytes = 5 * 1024 * 1024

function portalPhotoType(file: Blob): PortalPhotoUploadRequest['contentType'] {
  const type = file.type
  if (type !== 'image/jpeg' && type !== 'image/png' && type !== 'image/webp') throw new PhotoFileError('photo_type_unsupported')
  if (file.size > maxPortalPhotoBytes) throw new PhotoFileError('photo_too_large')
  return type
}

/**
 * uploadPortalPhoto stores the logo, the cover or the footer photo: it shrinks
 * the photo to the slot's longest edge (512 px for the logo, 2400 px for the
 * others, prepareImage), requests an upload,
 * sends the file to storage and confirms it. A file that is not JPEG, PNG or
 * WebP, or is over 5 MB, throws PhotoFileError before any request. The API's
 * refusals (`photo_invalid`, `photo_not_uploaded`) throw ApiError; a failed
 * storage `PUT` throws PhotoUploadError and confirms nothing.
 */
export async function uploadPortalPhoto(client: HttpClient, input: PortalPhotoUploadInput): Promise<Storefront> {
  // Shrunk before the upload is requested: the signed upload pins the Content-Type of the blob that is sent.
  const file = await prepareImage(input.file, maxPhotoEdge[input.slot])
  const contentType = portalPhotoType(file)
  const upload = await requestPortalPhotoUpload(client, { slot: input.slot, contentType })
  await putToStorage(upload, file, input.signal, defaultStorageTimeoutMs)
  return setPortalPhoto(client, input.slot, { key: upload.key, version: input.version })
}
