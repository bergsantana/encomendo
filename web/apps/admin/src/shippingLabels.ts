import type { Carrier, ShipmentEventKind, ShipmentState, ShippingOption, ShippingProviderState, ShippingQuote } from '@encomendo/api'

/**
 * The words of the shipping screens (ADR 0038, "Milestone 11 screens" in
 * docs/product/design-document.md), in one place so the order form, the order
 * screen, Compras and Hoje say the same thing. The states and kinds are the
 * API's; this only words them.
 */

/** carrierChoices are the choices of "Transportadora", in the design document's order and words. */
export const carrierChoices: readonly { value: Carrier; label: string }[] = [
  { value: 'correios', label: 'Correios' },
  { value: 'jadlog', label: 'Jadlog' },
  { value: 'loggi', label: 'Loggi' },
  { value: 'jet', label: 'J&T Express' },
  { value: 'total', label: 'Total Express' },
  { value: 'other', label: 'Outra' },
]

/** isCarrier narrows what a select gave back to a carrier key. */
export function isCarrier(value: string): value is Carrier {
  return carrierChoices.some((choice) => choice.value === value)
}

/**
 * daysLine is the carrier's time as its own line: "Chega em até {n} dias
 * úteis depois de enviado". The promise ("Entrega prevista") never moves with
 * it (ADR 0038).
 */
export function daysLine(days: number): string {
  if (days === 0) return 'Chega no dia em que é enviado'
  return `Chega em até ${days} ${days === 1 ? 'dia útil' : 'dias úteis'} depois de enviado`
}

/** optionName is "{Transportadora} {serviço}", such as "Correios SEDEX", or the store's rule name for its own delivery. */
export function optionName(option: Pick<ShippingOption, 'carrierName' | 'serviceName'>): string {
  return option.carrierName === undefined || option.carrierName === '' ? option.serviceName : `${option.carrierName} ${option.serviceName}`
}

/** shipmentStateLabels are the words of a package's state; a typed code is always `posted`. */
export const shipmentStateLabels: Readonly<Record<ShipmentState, string>> = {
  cart: 'Etiqueta no carrinho',
  paid: 'Etiqueta paga',
  generated: 'Etiqueta pronta para imprimir',
  posted: 'Postado',
  delivered: 'Entregue',
  undelivered: 'Não entregue',
  cancelled: 'Cancelada',
}

/** eventLabels are the words of the tracking events of a label. */
export const eventLabels: Readonly<Record<ShipmentEventKind, string>> = {
  posted: 'Postado',
  out_for_delivery: 'Saiu para entrega',
  delivered: 'Entregue',
  undelivered: 'Não entregue',
}

/** eventLine is "Postado em 03/12/2026 às 10:30", in the store's time zone when it is known. */
export function eventLine(kind: ShipmentEventKind, at: string, timeZone?: string): string {
  const day = new Intl.DateTimeFormat('pt-BR', { day: '2-digit', month: '2-digit', year: 'numeric', timeZone }).format(new Date(at))
  const time = new Intl.DateTimeFormat('pt-BR', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone }).format(new Date(at))
  return `${eventLabels[kind]} em ${day} às ${time}`
}

/** copiedMessage and copyFailedMessage are what "Copiar código" says. */
export const copiedMessage = 'Código copiado.'
export const copyFailedMessage = 'Não foi possível copiar. Selecione o código e copie.'

/** noCarrierMessage is the line beside the options when Melhor Envio gave none, or null when there is nothing to say. `owner` is the Dono, who alone connects the account. */
export function providerMessage(quote: Pick<ShippingQuote, 'melhorEnvio' | 'missing'>, owner: boolean): string | null {
  const state: ShippingProviderState = quote.melhorEnvio
  switch (state) {
    case 'ok':
    case 'off':
      return null
    case 'not_connected':
      return owner ? 'Conecte o Melhor Envio em Configurações › Envio para ver as transportadoras.' : null
    case 'reconnect':
      return owner ? 'Reconecte o Melhor Envio para calcular fretes.' : 'O Melhor Envio da loja precisa ser reconectado pelo Dono.'
    case 'no_origin':
      return 'Preencha o Endereço de envio em Configurações › Envio para calcular por transportadora.'
    case 'missing_packages':
      return `Sem peso e medidas: ${(quote.missing ?? []).join(', ')}. Preencha em Catálogo para calcular por transportadora.`
    case 'unavailable':
    case 'busy':
      return 'Não foi possível calcular o frete por transportadora agora.'
  }
}

/** noOptionMessage is the line when no option at all came back. */
export const noOptionMessage = 'Nenhuma opção de frete para este CEP. Digite o frete.'

/**
 * shippingProblems are the sentences of the problem codes of the shipping
 * calls, so one problem reads the same on every screen. `provider_refused`
 * is left to its title, which carries the reason ("O Melhor Envio recusou:
 * {motivo}.").
 */
export const shippingProblems: Readonly<Record<string, string>> = {
  provider_unavailable: 'Não foi possível falar com o Melhor Envio agora. Tente de novo em instantes.',
  shipping_balance: 'Saldo insuficiente no Melhor Envio. Adicione saldo e tente de novo.',
  shipping_no_origin: 'Preencha o Endereço de envio em Configurações › Envio.',
  shipping_not_connected: 'Conecte o Melhor Envio em Configurações › Envio.',
  shipping_reconnect: 'Reconecte o Melhor Envio para calcular fretes.',
  label_state: 'Este pedido não pode ter etiqueta agora.',
  conflict: 'Esta ação ainda está sendo feita. Tente de novo em instantes.',
  shipping_quote_changed: 'O frete mudou. Confira o novo valor e salve de novo.',
  shipping_option_gone: 'Esta opção de frete não está mais disponível. Escolha outra.',
}
