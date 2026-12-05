import type { HttpClient } from './http'
import { idempotencyHeaders } from './idempotency'
import { queryString } from './query'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** StorePage is the store page's settings: name, words, colour, sections, filter and info. It never carries an internal setting. */
export type StorePage = Schemas['StorePage']
/** PresentationKey is a store page style ("Estilo da página"); no key is Padrão (ADR 0036). */
export type PresentationKey = Schemas['PresentationKey']
/** StoreHero is the "Capa" over the cover photo: plain text, a fixed-label button target and the focal point. */
export type StoreHero = Schemas['StoreHero']
/** HeroCta is where the hero button leads: the fit question or a section target (ADR 0037). */
export type HeroCta = Schemas['HeroCta']
/** StoreTheme is "Cores da loja": a preset key and the thirteen role colours (ADR 0037). */
export type StoreTheme = Schemas['StoreTheme']
/** StoreThemeColours are the thirteen colour roles of a store page. */
export type StoreThemeColours = Schemas['StoreThemeColours']
/** ThemePreset is the ready-made combination a theme started from. */
export type ThemePreset = Schemas['ThemePreset']
/** SectionTarget is a section of the store page a link leads to. */
export type SectionTarget = Schemas['SectionTarget']
/** HeaderBrand says whether the header shows the logo, the name or both. */
export type HeaderBrand = Schemas['HeaderBrand']
/** CartDisplay is how the header shows the cart: icon, icon and words, or words. */
export type CartDisplay = Schemas['CartDisplay']
/** StoreHeaderLink is one header link: its words and its section. */
export type StoreHeaderLink = Schemas['StoreHeaderLink']
/** StorePageHeader is the header of the public page, with only the links whose section is on. */
export type StorePageHeader = Schemas['StorePageHeader']
/** StripIcon is an icon of the strip under the banner, from a fixed list. */
export type StripIcon = Schemas['StripIcon']
/** StripItemKind is how a strip item shows: plain text, a link or a button. */
export type StripItemKind = Schemas['StripItemKind']
/** StoreStripItem is one item of the strip under the banner. */
export type StoreStripItem = Schemas['StoreStripItem']
/** StorePageStrip is the strip of the public page, present only with items. */
export type StorePageStrip = Schemas['StorePageStrip']
/** CatalogDisplay is "Exibição de preços" of the product cards. */
export type CatalogDisplay = Schemas['CatalogDisplay']
/** SocialNetwork is a network of the footer. */
export type SocialNetwork = Schemas['SocialNetwork']
/** SocialLink is one social link of the footer. */
export type SocialLink = Schemas['SocialLink']
/** FooterImageMode is where the footer photo goes: a strip above it, or its background. */
export type FooterImageMode = Schemas['FooterImageMode']
/** StorePageFooter is the footer of the public page, with only the parts that are on and not empty. */
export type StorePageFooter = Schemas['StorePageFooter']
/** CoverFocalPoint is the point of the cover photo kept in view, in percent of each axis. */
export type CoverFocalPoint = Schemas['CoverFocalPoint']
/** StoreWords are the niche words of the store's template; components show them and never hard-code them. */
export type StoreWords = Schemas['StoreWords']
/** PaletteColour is the named swatch the owner picked as "Cor da loja". */
export type PaletteColour = Schemas['PaletteColour']
/** StoreSections says which of Kits prontos, Monte o seu and the tracking box show. */
export type StoreSections = Schemas['StoreSections']
/** StoreInfo is the "Sobre a loja" text: description, hours, pickup address and the store's own fields. */
export type StoreInfo = Schemas['StoreInfo']
/** StorePhoto is a store photo by its stable, redirecting URL. */
export type StorePhoto = Schemas['StorePhoto']
/** StoreFilter is the "Filtro da página" the page asks first ("Serve em"). */
export type StoreFilter = Schemas['StoreFilter']
/** Pix is the store's PIX key, shown with the sinal. */
export type Pix = Schemas['Pix']
/** PixKind is the kind of a PIX key. */
export type PixKind = Schemas['PixKind']
/** StoreCatalog is what the page offers: categories, items and kits. */
export type StoreCatalog = Schemas['StoreCatalog']
/** StoreCategory is one category chip of Monte o seu. */
export type StoreCategory = Schemas['StoreCategory']
/** StoreItem is a published item, with no supplier, cost, margin or stock count. */
export type StoreItem = Schemas['StoreItem']
/** StoreKit is a published kit with its items, swaps and options. */
export type StoreKit = Schemas['StoreKit']
/** StoreKitItem is one item of a kit, with the alternatives a client may swap it for. */
export type StoreKitItem = Schemas['StoreKitItem']
/** StoreOption is a client option of an item ("Cor da costura"). */
export type StoreOption = Schemas['StoreOption']
/** StoreChoice is one choice of an option, with its extra price and days. */
export type StoreChoice = Schemas['StoreChoice']
/** StoreQuoteRequest is the body of POST /store/quote. */
export type StoreQuoteRequest = Schemas['StoreQuoteRequest']
/** StoreQuote is the total, sinal and "Pronto até" the server computed for the cart. */
export type StoreQuote = Schemas['StoreQuote']
/** StoreShippingQuoteRequest is the body of POST /store/shipping/quote: the cart's lines and the destination CEP as 8 digits. */
export type StoreShippingQuoteRequest = Schemas['StoreShippingQuoteRequest']
/** StoreShippingQuote is "Calcular frete": the options, whether carriers failed, and whether the frete is "a combinar" (ADR 0038). */
export type StoreShippingQuote = Schemas['StoreShippingQuote']
/** StoreShippingOption is one way to ship: its id, name, price, carrier days and whether it is free. It never carries a cost or an account. */
export type StoreShippingOption = Schemas['StoreShippingOption']
/** StoreShippingPick is the option the client chose and its CEP, sent with the cart's quote. */
export type StoreShippingPick = Schemas['StoreShippingPick']
/** StoreShippingChoice is the frete an order took, in the client's words. */
export type StoreShippingChoice = Schemas['StoreShippingChoice']
/** ClientShipment is a package of an order on its way, as the client sees it. */
export type ClientShipment = Schemas['ClientShipment']
/** StoreOrderRequest is the body of POST /store/orders, with the quote the client saw in `expected`. */
export type StoreOrderRequest = Schemas['StoreOrderRequest']
/** StoreMeasurementInput is the client's "Aceitar" of the measuring notice and the arrival kept with it, sent with "Fazer pedido" (ADR 0043). */
export type StoreMeasurementInput = Schemas['StoreMeasurementInput']
/** StoreUtmInput is the arrival's `utm_*` values, as the address had them. */
export type StoreUtmInput = Schemas['StoreUtmInput']
/** StoreAddressInput is where to deliver; it stays on the order only. */
export type StoreAddressInput = Schemas['StoreAddressInput']
/** StorePlacedOrder is the confirmation of a placed order: number, sinal, PIX and links. */
export type StorePlacedOrder = Schemas['StorePlacedOrder']
/** StoreCheckout is the payment an order placed under "Pagar ao fazer o pedido" waits for: the kind, the amount and the deadline (ADR 0046). */
export type StoreCheckout = Schemas['StoreCheckout']
/** StoreCheckoutDue is what the quote says "Fazer pedido e pagar" would ask at once (ADR 0046). */
export type StoreCheckoutDue = Schemas['StoreCheckoutDue']
/** ClientCheckout is an order still awaiting its checkout payment, or cancelled unpaid, as its client sees it (ADR 0046). */
export type ClientCheckout = Schemas['ClientCheckout']
/** StoreTracking is an order as its client sees it, with the PIX block while the sinal is due. */
export type StoreTracking = Schemas['StoreTracking']
/** ClientOrder is the order as its client sees it; it never carries internal data. */
export type ClientOrder = Schemas['ClientOrder']
/** ClientItemState is an item's word for the client: waiting, reserved, in production or ready. */
export type ClientItemState = Schemas['ClientItemState']
/** ClientStore is the store a client order belongs to: name, slug and logo. */
export type ClientStore = Schemas['ClientStore']
/** StorePayment is the payment block of the confirmation and the tracking page: what is due and how to pay it (ADR 0039). */
export type StorePayment = Schemas['StorePayment']
/** StorePaymentDue is what the page asks the client to pay now: the sinal, a store Cobrança or the rest of the order. */
export type StorePaymentDue = Schemas['StorePaymentDue']
/** StoreInstallmentLine is one line of "Em quantas vezes?", priced by the server. */
export type StoreInstallmentLine = Schemas['StoreInstallmentLine']
/** StorePix is a Pix code: the QR image, the "copia e cola" text and when it expires. */
export type StorePix = Schemas['StorePix']
/** StoreCard is a card payment: the Asaas page where the client types the card. */
export type StoreCard = Schemas['StoreCard']
/** StorePayerRequest is "Nome de quem paga" and "CPF de quem paga", sent to Asaas only. */
export type StorePayerRequest = Schemas['StorePayerRequest']
/** StoreCardRequest is the payer and the number of installments. */
export type StoreCardRequest = Schemas['StoreCardRequest']
/** StorePaymentCheck is what a check of the pending payment found. */
export type StorePaymentCheck = Schemas['StorePaymentCheck']
/** ClaimResult says whether the order was added to the account now or already was. */
export type ClaimResult = Schemas['ClaimResult']

const store = '/api/v1/store'

/**
 * StoreCallOptions tune one public store call. Left out, the call is
 * anonymous: it sends no Authorization header and never refreshes (ADR 0033).
 */
export interface StoreCallOptions {
  /**
   * signedIn makes the call carry the client session of the HTTP client's
   * hooks, so the API can read the account (a logged-in client's order is
   * linked at once). Set it only when the client really is signed in: an
   * anonymous visitor must not trigger a refresh.
   */
  signedIn?: boolean
  signal?: AbortSignal
}

function callOptions(options: StoreCallOptions): { anonymous: boolean; signal?: AbortSignal } {
  const anonymous = options.signedIn !== true
  return options.signal === undefined ? { anonymous } : { anonymous, signal: options.signal }
}

/**
 * getStorePage calls GET /api/v1/store/page. An unpublished page answers
 * `published: false` ("Loja em preparação"); a Host that names no store throws
 * `store_not_found`.
 */
export function getStorePage(client: HttpClient, options: StoreCallOptions = {}): Promise<StorePage> {
  return client.get<StorePage>(`${store}/page`, callOptions(options))
}

/**
 * getStoreCatalog calls GET /api/v1/store/catalog. `fits` is the value id the
 * client chose in "Serve em"; left out, it lists everything. An unpublished
 * page throws `store_not_published`.
 */
export function getStoreCatalog(client: HttpClient, fits?: string, options: StoreCallOptions = {}): Promise<StoreCatalog> {
  return client.get<StoreCatalog>(`${store}/catalog${queryString({ fits })}`, callOptions(options))
}

/** getStoreKit calls GET /api/v1/store/kits/{kitId}; a kit no longer offered throws `not_found`. */
export function getStoreKit(client: HttpClient, kitId: string, options: StoreCallOptions = {}): Promise<StoreKit> {
  return client.get<StoreKit>(`${store}/kits/${encodeURIComponent(kitId)}`, callOptions(options))
}

/**
 * quoteStoreOrder calls POST /api/v1/store/quote: the total, the sinal and the
 * "Pronto até" date of the cart. Nothing is saved; the page adds nothing up
 * itself. An item no longer offered throws `not_on_store`, whose field issues
 * name each line as `lines[i]`.
 */
export function quoteStoreOrder(client: HttpClient, body: StoreQuoteRequest, options: StoreCallOptions = {}): Promise<StoreQuote> {
  return client.post<StoreQuote>(`${store}/quote`, body, callOptions(options))
}

/**
 * quoteStoreShipping calls POST /api/v1/store/shipping/quote: "Calcular frete"
 * for the cart's lines (or the one line of a detail page) to a CEP. Nothing is
 * saved. The answer never says why Melhor Envio gave nothing. Too many tries
 * throw `rate_limited` with `retryAfterSeconds`.
 */
export function quoteStoreShipping(client: HttpClient, body: StoreShippingQuoteRequest, options: StoreCallOptions = {}): Promise<StoreShippingQuote> {
  return client.post<StoreShippingQuote>(`${store}/shipping/quote`, body, callOptions(options))
}

/**
 * placeStoreOrder calls POST /api/v1/store/orders. `idempotencyKey` is made
 * once per "Fazer pedido" (`newIdempotencyKey`) and sent again, unchanged, on
 * every retry: the retry answers the first result with `replayed: true` and no
 * tracking link. When the total or the date moved since the client saw them,
 * it throws `store_quote_changed` and the error's `quote` holds the new
 * values; nothing was saved.
 */
export function placeStoreOrder(
  client: HttpClient,
  body: StoreOrderRequest,
  idempotencyKey: string,
  options: StoreCallOptions = {},
): Promise<StorePlacedOrder> {
  return client.post<StorePlacedOrder>(`${store}/orders`, body, { ...callOptions(options), headers: idempotencyHeaders(idempotencyKey) })
}

/**
 * getStoreTracking calls GET /api/v1/store/track/{token}. Every failure,
 * the token's shape included, throws `tracking_not_found`; the app words it by
 * where the token came from. The token is a secret: never put it in a URL
 * other than `/p/{token}`.
 */
export function getStoreTracking(client: HttpClient, token: string, options: StoreCallOptions = {}): Promise<StoreTracking> {
  return client.get<StoreTracking>(`${store}/track/${encodeURIComponent(token)}`, callOptions(options))
}

/**
 * claimStoreOrder calls POST /api/v1/store/track/{token}/claim: "Adicionar às
 * minhas encomendas". It needs a client session, so it is never anonymous. An
 * order in another account throws `claimed_by_other`.
 */
export function claimStoreOrder(client: HttpClient, token: string): Promise<ClaimResult> {
  return client.post<ClaimResult>(`${store}/track/${encodeURIComponent(token)}/claim`, {})
}

/**
 * getStorePayment calls GET /api/v1/store/track/{token}/payment: the payment
 * block (ADR 0039). It answers 404 while the server's online payments are off,
 * which the page reads as "keep the manual flow".
 */
export function getStorePayment(client: HttpClient, token: string, options: StoreCallOptions = {}): Promise<StorePayment> {
  return client.get<StorePayment>(`${store}/track/${encodeURIComponent(token)}/payment`, callOptions(options))
}

/**
 * payStoreOrderWithPix calls POST /api/v1/store/track/{token}/payment/pix.
 * The CPF in `payer` goes to Asaas only: this function never keeps, logs or
 * puts it in a URL. The store page sends no Idempotency-Key (ADR 0039):
 * tapping again answers the code that is still open.
 */
export function payStoreOrderWithPix(client: HttpClient, token: string, payer: StorePayerRequest, options: StoreCallOptions = {}): Promise<StorePix> {
  return client.post<StorePix>(`${store}/track/${encodeURIComponent(token)}/payment/pix`, payer, callOptions(options))
}

/**
 * payStoreOrderWithCard calls POST /api/v1/store/track/{token}/payment/card
 * and answers the Asaas page where the client types the card. The card number
 * is never typed in this app.
 */
export function payStoreOrderWithCard(client: HttpClient, token: string, request: StoreCardRequest, options: StoreCallOptions = {}): Promise<StoreCard> {
  return client.post<StoreCard>(`${store}/track/${encodeURIComponent(token)}/payment/card`, request, callOptions(options))
}

/**
 * checkStorePayment calls POST /api/v1/store/track/{token}/payment/check: the
 * server reads Asaas back for the client's own pending payment. Call it
 * politely and respect the `Retry-After` of a 429.
 */
export function checkStorePayment(client: HttpClient, token: string, options: StoreCallOptions = {}): Promise<StorePaymentCheck> {
  return client.post<StorePaymentCheck>(`${store}/track/${encodeURIComponent(token)}/payment/check`, {}, callOptions(options))
}

/** StorePrivacy is what the store's privacy notice fills in: the store's name, its CNPJ when it has one, WhatsApp, e-mail, the text's date and the retention. */
export type StorePrivacy = Schemas['StorePrivacy']

/**
 * getStorePrivacy calls GET /api/v1/store/privacy: the data Encomendo's approved
 * notice (`/privacidade`) fills in. It answers for an unpublished store too,
 * because a Meta form may link to the notice while the page is off the air; a
 * Host that names no store throws `store_not_found`. Anonymous, never signed in.
 */
export function getStorePrivacy(client: HttpClient, options: StoreCallOptions = {}): Promise<StorePrivacy> {
  return client.get<StorePrivacy>(`${store}/privacy`, callOptions(options))
}
