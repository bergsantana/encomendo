import type { TenantSettings, TimeZone, UpdateSettingsRequest } from '@encomendo/api'

import type { FieldCheck } from '../../composables/useForm'
import { formatWhatsapp, isWhatsappNumber, whatsappDigits } from '../../phone'

/**
 * DefaultsDraft is the "Prazos e sinal", "Compras", "Estoque e Produção",
 * "WhatsApp da loja" and "Fuso horário" fields as the person edits them:
 * numbers as text, the WhatsApp number as typed.
 */
export interface DefaultsDraft {
  /** asksDeposit is "Pedir sinal": off, no new order asks for a sinal (ADR 0039 section 9). */
  asksDeposit: boolean
  /** paysAtCheckout is "Pagar ao fazer o pedido": the store page order is paid online when it is placed (ADR 0046). */
  paysAtCheckout: boolean
  depositPercent: string
  assemblyDays: string
  safetyMarginDays: string
  purchaseBeforeDeposit: boolean
  stockEnabled: boolean
  productionEnabled: boolean
  /** weeklyCapacity is the "Capacidade por semana" as typed; empty means no limit. */
  weeklyCapacity: string
  whatsapp: string
  timeZone: TimeZone
}

/** timeZoneChoices are the four zones, named as the design document names them (docs/product, Configurações). */
export const timeZoneChoices: { value: TimeZone; label: string }[] = [
  { value: 'America/Sao_Paulo', label: 'Horário de Brasília' },
  { value: 'America/Manaus', label: 'Horário do Amazonas (Manaus)' },
  { value: 'America/Rio_Branco', label: 'Horário do Acre (Rio Branco)' },
  { value: 'America/Noronha', label: 'Horário de Fernando de Noronha' },
]

/** draftFromSettings fills the form from the settings the API sent. */
export function draftFromSettings(settings: TenantSettings): DefaultsDraft {
  return {
    // The server always sends it; a missing one reads as the default, on.
    asksDeposit: settings.asksDeposit !== false,
    // Never chosen (null on the server) reads as off here, and the suggestion asks.
    paysAtCheckout: settings.paysAtCheckout === true,
    depositPercent: String(settings.depositPercent),
    assemblyDays: String(settings.assemblyDays),
    safetyMarginDays: String(settings.safetyMarginDays),
    purchaseBeforeDeposit: settings.purchaseBeforeDeposit,
    stockEnabled: settings.stockEnabled,
    productionEnabled: settings.productionEnabled,
    weeklyCapacity: settings.weeklyCapacity == null ? '' : String(settings.weeklyCapacity),
    whatsapp: settings.whatsappPhone === null ? '' : formatWhatsapp(settings.whatsappPhone),
    timeZone: settings.timeZone,
  }
}

/** maxWeeklyCapacity is the most units a week may hold (the API checks it again). */
const maxWeeklyCapacity = 100_000

/** isCapacity says whether a typed "Capacidade por semana" is empty (no limit) or a whole number from 1 to 100000. */
function isCapacity(text: string): boolean {
  if (text.trim() === '') return true
  if (!/^\d{1,6}$/.test(text.trim())) return false
  const value = Number(text.trim())
  return value >= 1 && value <= maxWeeklyCapacity
}

/** whole reads digits only, so "3,5" or "-1" is not a number of days. */
function whole(text: string): number | null {
  return /^\d{1,4}$/.test(text.trim()) ? Number(text.trim()) : null
}

function within(max: number): (text: string) => boolean {
  return (text) => {
    const value = whole(text)
    return value !== null && value <= max
  }
}

/** defaultsChecks are the checks run before the call; the API checks the same limits again. */
export function defaultsChecks(draft: DefaultsDraft): FieldCheck[] {
  const days = 'Use de 0 a 365 dias.'
  return [
    // With "Pedir sinal" off the percent is hidden and keeps what it was: nothing to check.
    ['depositPercent', draft.depositPercent, 'Use um sinal de 0 a 100%.', (text) => !draft.asksDeposit || within(100)(text)],
    ['assemblyDays', draft.assemblyDays, days, within(365)],
    ['safetyMarginDays', draft.safetyMarginDays, days, within(365)],
    ['weeklyCapacity', draft.weeklyCapacity, 'Use de 1 a 100000 unidades.', isCapacity],
    ['whatsappPhone', draft.whatsapp, 'Confira o número: use DDD e 8 ou 9 dígitos.', (text) => text.trim() === '' || isWhatsappNumber(text)],
  ]
}

/**
 * paysAtCheckoutField is what a save says of "Pagar ao fazer o pedido", or
 * nothing. While the server hides it (no Asaas on this server) nothing is sent.
 * With the option available it is sent only when the owner changed it, or when
 * "Pedir sinal" goes off in this save (the server then defaults it on unless
 * told otherwise), so an unrelated save never turns "never chose" into "off"
 * and ends the suggestion (ADR 0046, choice L). With the account not approved
 * the server refuses `true` (`account_not_approved`), so only turning a stored
 * `true` off is sent.
 */
function paysAtCheckoutField(draft: DefaultsDraft, saved: TenantSettings): Pick<UpdateSettingsRequest, 'paysAtCheckout'> {
  if (saved.paysAtCheckoutAvailable === undefined) return {}
  const stored = saved.paysAtCheckout === true
  if (!saved.paysAtCheckoutAvailable) return stored && !draft.paysAtCheckout ? { paysAtCheckout: false } : {}
  const turnsOffSinal = saved.asksDeposit !== false && !draft.asksDeposit
  return draft.paysAtCheckout !== stored || turnsOffSinal ? { paysAtCheckout: draft.paysAtCheckout } : {}
}

/**
 * toUpdateRequest builds the body of the save: every field, with the
 * `version` read and the time zone. An empty WhatsApp field clears the number.
 * `saved` is the settings as read, which say whether the switch "Pagar ao
 * fazer o pedido" is available.
 */
export function toUpdateRequest(draft: DefaultsDraft, saved: TenantSettings): UpdateSettingsRequest {
  const version = saved.version
  return {
    stockEnabled: draft.stockEnabled,
    productionEnabled: draft.productionEnabled,
    weeklyCapacity: draft.weeklyCapacity.trim() === '' ? null : Number(draft.weeklyCapacity.trim()),
    purchaseBeforeDeposit: draft.purchaseBeforeDeposit,
    asksDeposit: draft.asksDeposit,
    ...paysAtCheckoutField(draft, saved),
    depositPercent: Number(draft.depositPercent.trim()),
    assemblyDays: Number(draft.assemblyDays.trim()),
    safetyMarginDays: Number(draft.safetyMarginDays.trim()),
    whatsappPhone: draft.whatsapp.trim() === '' ? null : whatsappDigits(draft.whatsapp),
    timeZone: draft.timeZone,
    version,
  }
}
