import type { Carrier, TrackingInput, TrackingRef } from '@encomendo/api'

import type { FieldCheck } from './composables/useForm'
import { isCarrier } from './shippingLabels'

/**
 * TrackingDraft is "Transportadora", "Nome da transportadora" and "Código de
 * rastreio" as typed (ADR 0038). The same three fields are in "Informar código
 * de rastreio", in "Como o pedido foi entregue?" and, for a supplier, in
 * "Marcar como em trânsito" and "Código de rastreio do fornecedor".
 */
export interface TrackingDraft {
  /** carrier is '' until one is chosen. */
  carrier: Carrier | ''
  /** carrierName is typed with "Outra" only. */
  carrierName: string
  code: string
}

/** emptyTracking is the three fields with nothing typed. */
export function emptyTracking(): TrackingDraft {
  return { carrier: '', carrierName: '', code: '' }
}

/** trackingDraftOf fills the fields from a code the API sent, to change it. */
export function trackingDraftOf(tracking: TrackingRef | undefined): TrackingDraft {
  if (tracking === undefined) return emptyTracking()
  return { carrier: tracking.carrier, carrierName: tracking.carrier === 'other' ? tracking.carrierName : '', code: tracking.trackingCode }
}

/** isBlank says whether nothing is typed, which an optional use of the fields reads as "no code". */
export function isBlankTracking(draft: TrackingDraft): boolean {
  return draft.carrier === '' && draft.carrierName.trim() === '' && draft.code.trim() === ''
}

/** chooseCarrier narrows what the select gave back; anything unknown is "no carrier yet". */
export function chooseCarrier(value: string): Carrier | '' {
  return isCarrier(value) ? value : ''
}

// A Correios object code: two letters, nine digits, two letters (AA123456789BR).
const correiosShape = /^[A-Za-z]{2}\d{9}[A-Za-z]{2}$/
const codeShape = /^[A-Za-z0-9-]{1,40}$/

/**
 * trackingChecks are the checks run before the call, in the design document's
 * words. With `optional`, an all-blank draft is no code at all and passes; as
 * soon as one field is typed, the carrier and the code are both needed. The
 * server checks the same rules again.
 */
export function trackingChecks(draft: TrackingDraft, optional: boolean): FieldCheck[] {
  if (optional && isBlankTracking(draft)) return []
  const code = draft.code.trim()
  const checks: FieldCheck[] = [
    ['carrier', draft.carrier, 'Escolha a transportadora.'],
    ['code', code, 'Informe o código de rastreio.'],
    ['code', code, 'Use só letras, números e hífen, até 40 caracteres.', (text) => text === '' || codeShape.test(text)],
  ]
  if (draft.carrier === 'other') checks.splice(1, 0, ['carrierName', draft.carrierName.trim(), 'Informe o nome da transportadora.'])
  if (draft.carrier === 'correios') checks.push(['code', code, 'Confira o código: os dos Correios são como AA123456789BR.', (text) => text === '' || !codeShape.test(text) || correiosShape.test(text)])
  return checks
}

/** toTrackingInput builds the API's carrier and code, or undefined for a blank optional draft. The checks must have passed. */
export function toTrackingInput(draft: TrackingDraft): TrackingInput | undefined {
  if (draft.carrier === '' || isBlankTracking(draft)) return undefined
  return {
    carrier: draft.carrier,
    ...(draft.carrier === 'other' ? { carrierName: draft.carrierName.trim() } : {}),
    trackingCode: draft.code.trim(),
  }
}

/** trackingField maps a field name the API reports (`tracking.trackingCode`, `shipment.carrier`, or bare) to the form's key. */
export function trackingField(apiField: string): string {
  const last = apiField.split('.').pop() ?? apiField
  if (last === 'trackingCode') return 'code'
  return last
}
