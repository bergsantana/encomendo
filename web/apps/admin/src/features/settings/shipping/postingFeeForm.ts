import type { PostingFee, SavePostingFeeRequest } from '@encomendo/api'

import type { FieldCheck } from '../../../composables/useForm'
import { centsToText, parseCents } from '../../../format'

/**
 * PostingFeeDraft is "Remuneração por postagem" as it is typed (ADR 0040):
 * "Porcentagem sobre o frete" ("10", "12,5") and "Valor fixo por envio"
 * ("2,00"). A blank field is zero.
 */
export interface PostingFeeDraft {
  percent: string
  fixed: string
}

/** maxPostingFeeBasisPoints is 100%, and maxPostingFeeFixedCents R$ 100,00: the API's limits. */
export const maxPostingFeeBasisPoints = 10000
export const maxPostingFeeFixedCents = 10000

// A whole part, then a comma or a dot and one or two decimals, and an optional "%".
const percentText = /^(\d{1,3})(?:[,.](\d{1,2}))?\s*%?$/

/**
 * parseBasisPoints reads a percent as typed ("10", "12,5", "12,50%") as
 * hundredths of a percent (1000, 1250), or null when it is not a percent from
 * 0 to 100 with at most two decimals. A blank field is 0. It works on the
 * digits, never on floats.
 */
export function parseBasisPoints(text: string): number | null {
  const trimmed = text.trim()
  if (trimmed === '') return 0
  const match = percentText.exec(trimmed)
  if (match === null) return null
  const basisPoints = Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0'))
  return basisPoints <= maxPostingFeeBasisPoints ? basisPoints : null
}

/** basisPointsToText fills the percent field: 1000 as "10", 1250 as "12,5", 1205 as "12,05", and 0 as blank. */
export function basisPointsToText(basisPoints: number): string {
  if (basisPoints === 0) return ''
  const whole = String(Math.trunc(basisPoints / 100))
  const decimals = String(basisPoints % 100).padStart(2, '0').replace(/0+$/, '')
  return decimals === '' ? whole : `${whole},${decimals}`
}

/** parseFixedCents reads "Valor fixo por envio" as cents: blank is 0, and anything that is not an amount up to R$ 100,00 is null. */
export function parseFixedCents(text: string): number | null {
  if (text.trim() === '') return 0
  const cents = parseCents(text)
  return cents !== null && cents <= maxPostingFeeFixedCents ? cents : null
}

/** postingFeeDraft fills "Remuneração por postagem" from the API's; no fee leaves both fields blank. */
export function postingFeeDraft(fee: PostingFee | undefined): PostingFeeDraft {
  if (fee === undefined) return { percent: '', fixed: '' }
  return { percent: basisPointsToText(fee.basisPoints), fixed: fee.fixed.cents === 0 ? '' : centsToText(fee.fixed.cents) }
}

/** postingFeeChecks are the fee's checks before the call, keyed as the form's fields. */
export function postingFeeChecks(draft: PostingFeeDraft): FieldCheck[] {
  return [
    ['postingPercent', draft.percent, 'Use uma porcentagem de 0 a 100, com até duas casas decimais.', (text) => parseBasisPoints(text) !== null],
    ['postingFixed', draft.fixed, 'Use um valor de R$ 0,00 a R$ 100,00.', (text) => parseFixedCents(text) !== null],
  ]
}

/**
 * toPostingFeeRequest builds the body of "Salvar remuneração" with the
 * settings' version. Call it after postingFeeChecks passed: a field that does
 * not parse throws, so an unreadable fee is never sent as zero.
 */
export function toPostingFeeRequest(draft: PostingFeeDraft, version: number): SavePostingFeeRequest {
  const basisPoints = parseBasisPoints(draft.percent)
  const fixedCents = parseFixedCents(draft.fixed)
  if (basisPoints === null || fixedCents === null) throw new Error('toPostingFeeRequest: the fee did not pass postingFeeChecks')
  return { postingFee: { basisPoints, fixedCents }, version }
}

const postingFeeFields: Readonly<Record<string, string>> = { 'postingFee.basisPoints': 'postingPercent', 'postingFee.fixedCents': 'postingFixed' }

/** postingFeeField maps a field name the API reports (`postingFee.basisPoints`) to the fee form input's key; other names are kept. */
export function postingFeeField(apiField: string): string {
  return postingFeeFields[apiField] ?? apiField
}
