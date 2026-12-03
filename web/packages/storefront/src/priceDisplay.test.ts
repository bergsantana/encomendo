import type { CatalogDisplay } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { defaultCatalogDisplay, priceLines } from './priceDisplay'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const display = (overrides: Partial<CatalogDisplay> = {}): CatalogDisplay => ({ ...defaultCatalogDisplay, ...overrides })

describe('priceLines', () => {
  it('shows the price, with a buy button, by default', () => {
    expect(priceLines({ price: brl(8000) })).toEqual({ state: 'price', lines: [{ kind: 'cash', money: brl(8000) }], canBuy: true })
  })

  it('falls back to the price when the owner puts installments first and the product has no installment offer', () => {
    const view = priceLines({ price: brl(8000) }, display({ priority: 'installments' }))

    expect(view.state).toBe('price')
    expect(view.lines).toEqual([{ kind: 'cash', money: brl(8000) }])
  })

  it('shows no installment line without an offer from the server, whatever the installment switches say', () => {
    const view = priceLines({ price: brl(8000) }, display({ showInstallments: true, showInstallmentTotal: true, priority: 'installments' }))

    expect(view.lines.every((line) => line.kind === 'cash')).toBe(true)
  })

  describe('the server\'s card installments (ADR 0039)', () => {
    const storePays = { count: 3, noInterest: true, installment: brl(2666) }
    const clientPays = { count: 12, noInterest: false }

    it('adds the installment with its value after the price when the store pays the interest', () => {
      const view = priceLines({ price: brl(8000), cardInstallments: storePays })

      expect(view.lines).toEqual([
        { kind: 'cash', money: brl(8000) },
        { kind: 'installments', count: 3, installment: brl(2666) },
      ])
    })

    it('adds only the count when the client pays the interest, since the value needs rates the page never shows', () => {
      const view = priceLines({ price: brl(8000), cardInstallments: clientPays })

      expect(view.lines).toEqual([
        { kind: 'cash', money: brl(8000) },
        { kind: 'installments', count: 12 },
      ])
    })

    it('never shows a value the server did not send for a no-interest offer', () => {
      const view = priceLines({ price: brl(8000), cardInstallments: { count: 3, noInterest: true } })

      expect(view.lines[1]).toEqual({ kind: 'installments', count: 3 })
    })

    it('puts the installments first when the owner\'s "Destaque" is the card', () => {
      const view = priceLines({ price: brl(8000), cardInstallments: storePays }, display({ priority: 'installments' }))

      expect(view.lines.map((line) => line.kind)).toEqual(['installments', 'cash'])
    })

    it('leaves the line out when "Mostrar parcelas" is off', () => {
      const view = priceLines({ price: brl(8000), cardInstallments: storePays }, display({ showInstallments: false }))

      expect(view.lines).toEqual([{ kind: 'cash', money: brl(8000) }])
    })

    it('shows only the installments when the cash price is hidden, and nothing when both are off', () => {
      expect(priceLines({ price: brl(8000), cardInstallments: storePays }, display({ showCash: false })).lines).toEqual([{ kind: 'installments', count: 3, installment: brl(2666) }])
      expect(priceLines({ price: brl(8000), cardInstallments: storePays }, display({ showCash: false, showInstallments: false }))).toEqual({ state: 'hidden', lines: [], canBuy: true })
    })

    it('never adds a total, with "Mostrar total parcelado" on or off, because the server sends none', () => {
      const on = priceLines({ price: brl(8000), cardInstallments: storePays }, display({ showInstallmentTotal: true }))
      const off = priceLines({ price: brl(8000), cardInstallments: storePays }, display({ showInstallmentTotal: false }))

      expect(on).toEqual(off)
      expect(on.lines).toHaveLength(2)
    })

    it('shows no installment line for a product on request', () => {
      const view = priceLines({ priceOnRequest: true, cardInstallments: storePays })

      expect(view).toEqual({ state: 'on_request', lines: [], inquiryUrl: undefined, canBuy: false })
    })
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
