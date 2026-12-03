import type { ShippingPackage } from '@encomendo/api'

import type { FormCheck } from './itemForm'

/**
 * PackageDraft is "Peso e medidas" as the form holds it: texts as typed. All
 * four blank means the item or kit has none (ADR 0038).
 */
export interface PackageDraft {
  /** weight is in grams. */
  weight: string
  height: string
  width: string
  length: string
}

/** emptyPackage is the group with nothing typed. */
export function emptyPackage(): PackageDraft {
  return { weight: '', height: '', width: '', length: '' }
}

/** packageDraft fills the group from the package an item or kit has, or leaves it blank. */
export function packageDraft(value: ShippingPackage | null | undefined): PackageDraft {
  if (value === null || value === undefined) return emptyPackage()
  return { weight: String(value.weightGrams), height: String(value.heightCm), width: String(value.widthCm), length: String(value.lengthCm) }
}

const digits = (text: string): number => (/^\d+$/.test(text.trim()) ? Number(text.trim()) : Number.NaN)

const isBlank = (value: PackageDraft): boolean => Object.values(value).every((text) => text.trim() === '')

/**
 * toPackageInput is what a write sends: `null` for a blank group (the item
 * has none, which also clears a stored one), the numbers otherwise. The checks
 * must have passed, so each field reads as a whole number.
 */
export function toPackageInput(value: PackageDraft): ShippingPackage | null {
  if (isBlank(value)) return null
  return { weightGrams: digits(value.weight), heightCm: digits(value.height), widthCm: digits(value.width), lengthCm: digits(value.length) }
}

const inRange = (text: string, low: number, high: number): boolean => {
  const number = digits(text)
  return Number.isInteger(number) && number >= low && number <= high
}

/**
 * packageChecks says what is wrong with "Peso e medidas" before the call, in
 * the design document's words: all four or none, 1 g to 100 kg, 1 to 200 cm a
 * side (amendment A15). The server checks again.
 */
export function packageChecks(value: PackageDraft): FormCheck[] {
  if (isBlank(value)) return []
  const filled = Object.values(value).every((text) => text.trim() !== '')
  const checks: FormCheck[] = [
    { field: 'package', message: 'Preencha peso, altura, largura e comprimento, ou deixe todos em branco.', ok: filled },
  ]
  if (!filled) return checks
  checks.push({ field: 'package.weight', message: 'Use um peso de 1 g a 100 kg.', ok: inRange(value.weight, 1, 100_000) })
  for (const side of ['height', 'width', 'length'] as const) {
    checks.push({ field: `package.${side}`, message: 'Use de 1 a 200 cm.', ok: inRange(value[side], 1, 200) })
  }
  return checks
}

/** packageField maps a field name the API reports for the package (`package.weightGrams`) to the key of the form input that shows it, or null when it is not about the package. */
export function packageField(apiField: string): string | null {
  if (apiField === 'package') return 'package'
  const names: Record<string, string> = {
    'package.weightGrams': 'package.weight',
    'package.heightCm': 'package.height',
    'package.widthCm': 'package.width',
    'package.lengthCm': 'package.length',
  }
  return names[apiField] ?? null
}
