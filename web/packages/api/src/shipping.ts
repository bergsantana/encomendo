import type { HttpClient } from './http'
import { idempotencyHeaders } from './idempotency'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** Carrier is a fixed carrier key: `correios`, `jadlog`, `loggi`, `jet`, `total` or `other` (the name is typed). */
export type Carrier = Schemas['Carrier']
/** TrackingInput is a carrier and a "Código de rastreio" typed by staff. */
export type TrackingInput = Schemas['TrackingInput']
/** TrackingRef is a code as the screens show it, with the carrier's site for "Abrir site da transportadora". */
export type TrackingRef = Schemas['TrackingRef']
/** ShippingPackage is "Peso e medidas": weight in grams and the box in cm. */
export type ShippingPackage = Schemas['Package']
/** ShippingOrigin is "Endereço de envio", the label's sender. The Dono's only. */
export type ShippingOrigin = Schemas['ShippingOrigin']
/** ShippingOriginInput is the "Endereço de envio" form as it is sent. */
export type ShippingOriginInput = Schemas['ShippingOriginInput']
/** ShippingRegion is "Todo o Brasil", "Estados (UF)" or "Faixas de CEP". */
export type ShippingRegion = Schemas['ShippingRegion']
/** CepRange is one "De" and "Até" of a rule's "Faixas de CEP". */
export type CepRange = Schemas['CepRange']
/** ShippingRule is one rule of the "Tabela de frete". */
export type ShippingRule = Schemas['ShippingRule']
/** ShippingRuleInput is one rule as it is saved. */
export type ShippingRuleInput = Schemas['ShippingRuleInput']
/** ShippingConnectionState is `none`, `connected` or `needs_reconnect`. */
export type ShippingConnectionState = Schemas['ShippingConnectionState']
/** ShippingSettings is Configurações › Envio: the origin, "Declarar o valor dos produtos", "Remuneração por postagem", the rules and the Melhor Envio state. */
export type ShippingSettings = Schemas['ShippingSettings']
/** PostingFee is "Remuneração por postagem" (ADR 0040): a percent in hundredths (`basisPoints`) plus a fixed amount, added by the server to every Melhor Envio option. Staff data only. */
export type PostingFee = Schemas['PostingFee']
/** PostingFeeInput is "Remuneração por postagem" as it is saved: `basisPoints` and `fixedCents`, both integers. */
export type PostingFeeInput = Schemas['PostingFeeInput']
/** ShippingPostingFee is the "Remuneração por postagem" form: the fee and the shipping settings' version, nothing else of them. */
export type ShippingPostingFee = Schemas['ShippingPostingFee']
/** SavePostingFeeRequest is the body of "Salvar remuneração": the fee and the shipping settings' version. */
export type SavePostingFeeRequest = Schemas['SavePostingFeeRequest']
/** SaveShippingSettingsRequest is the body of "Salvar" on "Endereço de envio": the origin and the switch. */
export type SaveShippingSettingsRequest = Schemas['SaveShippingSettingsRequest']
/** SaveShippingRulesRequest is the body of "Salvar tabela". */
export type SaveShippingRulesRequest = Schemas['SaveShippingRulesRequest']
/** ShippingConnection is the store's Melhor Envio account: state, account, who connected it and the balance. The Dono's only. */
export type ShippingConnection = Schemas['ShippingConnection']
/** MelhorEnvioAuthorization is the address to send the browser to, to authorize Encomendo. */
export type MelhorEnvioAuthorization = Schemas['MelhorEnvioAuthorization']
/** ShippingProviderState says why Melhor Envio options are, or are not, in a quote. */
export type ShippingProviderState = Schemas['ShippingProviderState']
/** ShippingOption is one quoted way to ship. */
export type ShippingOption = Schemas['ShippingOption']
/** ShippingQuote is the options for a cart and a CEP, cheapest first, and why Melhor Envio gave none. */
export type ShippingQuote = Schemas['ShippingQuote']
/** OrderShippingQuoteRequest is the body of "Calcular frete" in Novo pedido and Alterar pedido. */
export type OrderShippingQuoteRequest = Schemas['OrderShippingQuoteRequest']
/** OrderShippingChoice is the frete option the order took, as it was quoted. */
export type OrderShippingChoice = Schemas['OrderShippingChoice']
/** ShipmentKind is `typed` (a code staff typed) or `label` (bought in Encomendo). */
export type ShipmentKind = Schemas['ShipmentKind']
/** ShipmentState is the state of a package: Etiqueta no carrinho, paga, pronta para imprimir, Postado, Entregue, Não entregue, Cancelada. */
export type ShipmentState = Schemas['ShipmentState']
/** ShipmentEventKind is Postado, Saiu para entrega, Entregue or Não entregue. */
export type ShipmentEventKind = Schemas['ShipmentEventKind']
/** ShipmentEvent is one tracking event of a label. */
export type ShipmentEvent = Schemas['ShipmentEvent']
/** Shipment is one package of an order on its way. `labelCost` is the Dono's only. */
export type Shipment = Schemas['Shipment']
/** OrderShipments is the order's Envio block. `labelCostTotal`, `postingFee` and `freightEarned` ("Ganho no frete") are the Dono's only. */
export type OrderShipments = Schemas['OrderShipments']
/** TrackingCodeRequest is the body of "Informar código de rastreio". */
export type TrackingCodeRequest = Schemas['TrackingCodeRequest']
/** TrackingCodeAdded is the order, the new shipment and the wa.me link. */
export type TrackingCodeAdded = Schemas['TrackingCodeAdded']
/** BuyLabelRequest is the body of "Comprar etiqueta": the CPF when the carrier needs it, and the optional "Chave da nota fiscal". */
export type BuyLabelRequest = Schemas['BuyLabelRequest']
/** LabelPurchase is the shipments a purchase made, one per volume for some carriers. */
export type LabelPurchase = Schemas['LabelPurchase']
/** LabelPrint is the address of the label's printable page. */
export type LabelPrint = Schemas['LabelPrint']
/** ShipmentMessage is the wa.me link of "Enviar código pelo WhatsApp". */
export type ShipmentMessage = Schemas['ShipmentMessage']

const admin = '/api/v1/admin'

function shipmentPath(orderId: string, rest = ''): string {
  return `${admin}/orders/${encodeURIComponent(orderId)}/shipments${rest}`
}

/**
 * getShippingSettings calls GET /api/v1/admin/shipping/settings (`settings:write`,
 * the Dono). A store that never saved has no origin, `declareValue: true` and
 * no rules. `melhorEnvioEnabled` is the server's switch.
 */
export function getShippingSettings(client: HttpClient): Promise<ShippingSettings> {
  return client.get<ShippingSettings>(`${admin}/shipping/settings`)
}

/**
 * saveShippingSettings calls PUT …/shipping/settings: "Endereço de envio" and
 * "Declarar o valor dos produtos". A stale `version` is `409 version_conflict`;
 * a field error names `origin.<field>`.
 */
export function saveShippingSettings(client: HttpClient, body: SaveShippingSettingsRequest): Promise<ShippingSettings> {
  return client.put<ShippingSettings>(`${admin}/shipping/settings`, body)
}

/**
 * getPostingFee calls GET …/shipping/posting-fee (`shipping:fee`, the Dono
 * and the Admin): the "Remuneração por postagem" and the shipping settings'
 * version, nothing else of the settings.
 */
export function getPostingFee(client: HttpClient): Promise<ShippingPostingFee> {
  return client.get<ShippingPostingFee>(`${admin}/shipping/posting-fee`)
}

/**
 * savePostingFee calls PUT …/shipping/posting-fee: "Salvar remuneração". The
 * version is the shipping settings', shared with the origin and the rules, so
 * a stale one is `409 version_conflict`; field errors name
 * `postingFee.basisPoints` and `postingFee.fixedCents`.
 */
export function savePostingFee(client: HttpClient, body: SavePostingFeeRequest): Promise<ShippingPostingFee> {
  return client.put<ShippingPostingFee>(`${admin}/shipping/posting-fee`, body)
}

/** saveShippingRules calls PUT …/shipping/rules: "Salvar tabela" replaces every rule at once, in order. Field errors name `rules[i].<field>`. */
export function saveShippingRules(client: HttpClient, body: SaveShippingRulesRequest): Promise<ShippingSettings> {
  return client.put<ShippingSettings>(`${admin}/shipping/rules`, body)
}

/** getShippingConnection calls GET …/shipping/connection (`shipping:connect`, the Dono): the account, who connected it and the balance. 404 while the server's switch is off. */
export function getShippingConnection(client: HttpClient): Promise<ShippingConnection> {
  return client.get<ShippingConnection>(`${admin}/shipping/connection`)
}

/**
 * startMelhorEnvioConnection calls POST …/shipping/melhor-envio/connect
 * ("Conectar Melhor Envio" and "Reconectar"). The answer sets the cookie that
 * binds the callback to this browser; send the browser to `authorizeUrl` in
 * the same tab.
 */
export function startMelhorEnvioConnection(client: HttpClient): Promise<MelhorEnvioAuthorization> {
  return client.post<MelhorEnvioAuthorization>(`${admin}/shipping/melhor-envio/connect`, {})
}

/** disconnectMelhorEnvio calls DELETE …/shipping/melhor-envio/connection ("Desconectar"). Labels already bought stay valid. */
export async function disconnectMelhorEnvio(client: HttpClient): Promise<void> {
  await client.delete<unknown>(`${admin}/shipping/melhor-envio/connection`)
}

/**
 * quoteOrderShipping calls POST /api/v1/admin/orders/shipping-quote
 * ("Calcular frete"): nothing is saved. Saving the order with the chosen
 * option's id reads the same quote.
 */
export function quoteOrderShipping(client: HttpClient, body: OrderShippingQuoteRequest, options: { signal?: AbortSignal } = {}): Promise<ShippingQuote> {
  return client.post<ShippingQuote>(`${admin}/orders/shipping-quote`, body, options)
}

/** listOrderShipments calls GET …/orders/{id}/shipments: the Envio block. Only the Dono's answer carries `labelCost`. */
export function listOrderShipments(client: HttpClient, orderId: string): Promise<OrderShipments> {
  return client.get<OrderShipments>(shipmentPath(orderId))
}

/** addOrderTrackingCode calls POST …/shipments ("Informar código de rastreio"). Typed codes get no events. */
export function addOrderTrackingCode(client: HttpClient, orderId: string, body: TrackingCodeRequest): Promise<TrackingCodeAdded> {
  return client.post<TrackingCodeAdded>(shipmentPath(orderId), body)
}

/** removeOrderTrackingCode calls DELETE …/shipments/{id} ("Remover código"): only a typed code; a label is cancelled. */
export async function removeOrderTrackingCode(client: HttpClient, orderId: string, shipmentId: string): Promise<void> {
  await client.delete<unknown>(shipmentPath(orderId, `/${encodeURIComponent(shipmentId)}`))
}

/**
 * buyShippingLabel calls POST …/shipments/label ("Comprar etiqueta", the Dono
 * and the Admin). `idempotencyKey` is made once per user action and sent again
 * on a retry, so a retry never pays twice. A `400` on `recipientDocument`
 * means the carrier needs the CPF. Throws `shipping_balance`, `label_state`,
 * `shipping_not_connected`, `shipping_reconnect` and `shipping_no_origin`.
 */
export function buyShippingLabel(client: HttpClient, orderId: string, body: BuyLabelRequest, idempotencyKey: string): Promise<LabelPurchase> {
  return client.post<LabelPurchase>(shipmentPath(orderId, '/label'), body, { headers: idempotencyHeaders(idempotencyKey) })
}

/** printShippingLabel calls POST …/shipments/{id}/print ("Imprimir etiqueta"): the address of Melhor Envio's printable page. */
export function printShippingLabel(client: HttpClient, orderId: string, shipmentId: string): Promise<LabelPrint> {
  return client.post<LabelPrint>(shipmentPath(orderId, `/${encodeURIComponent(shipmentId)}/print`), {})
}

/** cancelShippingLabel calls POST …/shipments/{id}/cancel ("Cancelar etiqueta"): the money goes back to the store's Melhor Envio balance. Once posted: `409 shipment_state`. */
export function cancelShippingLabel(client: HttpClient, orderId: string, shipmentId: string): Promise<Shipment> {
  return client.post<Shipment>(shipmentPath(orderId, `/${encodeURIComponent(shipmentId)}/cancel`), {})
}

/** sendShipmentMessage calls POST …/shipments/{id}/whatsapp ("Enviar código pelo WhatsApp"): the wa.me link to open. Nothing is sent from here. */
export function sendShipmentMessage(client: HttpClient, orderId: string, shipmentId: string): Promise<ShipmentMessage> {
  return client.post<ShipmentMessage>(shipmentPath(orderId, `/${encodeURIComponent(shipmentId)}/whatsapp`), {})
}
