import type { CatalogDisplay } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { defaultCatalogDisplay, priceLines } from './priceDisplay'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const display = (overrides: Partial<CatalogDisplay> = {}): CatalogDisplay => ({ ...defaultCatalogDisplay, ...overrides })

describe('priceLines', () => {
  it('shows the price, with a buy button, by default', () => {
    expect(priceLines({ price: brl(8000) })).toEqual({ state: 'price', lines: [{ kind: 'cash', money: brl(8000) }], canBuy: true })
  })

  it('falls back to the price when the owner puts installments first, because there is no installment data', () => {
    const view = priceLines({ price: brl(8000) }, display({ priority: 'installments' }))

    expect(view.state).toBe('price')
    expect(view.lines).toEqual([{ kind: 'cash', money: brl(8000) }])
  })

  it('shows no installment line whatever the installment switches say', () => {
    const view = priceLines({ price: brl(8000) }, display({ showInstallments: true, showInstallmentTotal: true, priority: 'installments' }))

    expect(view.lines.every((line) => line.kind === 'cash')).toBe(true)
  })

  it('hides the price but leaves the product for sale when "Mostrar preço à vista" is off', () => {
    const view = priceLines({ price: brl(8000) }, display({ showCash: false }))

    expect(view).toEqual({ state: 'hidden', lines: [], canBuy: true })
  })

  it('hides the price with the installment priority too, when the cash price is off', () => {
    expect(priceLines({ price: brl(8000) }, display({ showCash: false, priority: 'installments' })).state).toBe('hidden')
  })

  it('is "sob consulta" with a wa.me link, and cannot be bought', () => {
    const view = priceLines({ priceOnRequest: true, inquiryUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1' })

    expect(view).toEqual({ state: 'on_request', lines: [], inquiryUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1', canBuy: false })
  })

  it('keeps "sob consulta" whatever the display says, even with the price hidden', () => {
    expect(priceLines({ priceOnRequest: true }, display({ showCash: false })).state).toBe('on_request')
  })

  it('drops an inquiry link that is not wa.me, and has none without one', () => {
    expect(priceLines({ priceOnRequest: true, inquiryUrl: 'https://evil.example/x' }).inquiryUrl).toBeUndefined()
    expect(priceLines({ priceOnRequest: true }).inquiryUrl).toBeUndefined()
  })

  it('is unavailable, never R$ 0,00, for a product with no price and no flag, or a zero price', () => {
    expect(priceLines({})).toEqual({ state: 'unavailable', lines: [], canBuy: false })
    expect(priceLines({ price: brl(0) }).state).toBe('unavailable')
  })
})
