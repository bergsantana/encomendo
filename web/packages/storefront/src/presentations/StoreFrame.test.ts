import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { paletteHex } from '../palette'
import type { StyleEntry } from './registry'
import StoreFrame from './StoreFrame.vue'

const loadFont = vi.fn(() => Promise.resolve())
const entry: StyleEntry = { key: 'motos_cruiser_2', home: {}, header: 'brand', loadFont }

vi.mock('./registry', () => ({
  presentationFor: (key: string | undefined) => (key === 'motos_cruiser_2' ? entry : undefined),
}))

describe('StoreFrame', () => {
  beforeEach(() => loadFont.mockClear())

  it('is the store root with the brand colour only, for Padrão', () => {
    const frame = mount(StoreFrame, { props: { colour: 'azul' }, slots: { default: '<p>loja</p>' } })

    expect(frame.classes()).toEqual(expect.arrayContaining(['enc-store', 'enc-density-store']))
    expect(frame.attributes('data-presentation')).toBeUndefined()
    expect(frame.attributes('style')).toContain(`--enc-brand: ${paletteHex.azul}`)
    expect(frame.attributes('style')).not.toContain('--store-')
    expect(frame.text()).toBe('loja')
    expect(loadFont).not.toHaveBeenCalled()
  })

  it.each(['nope', '__proto__', 'constructor', ''])('reads the key %j as Padrão', (key) => {
    const frame = mount(StoreFrame, { props: { presentationKey: key, colour: 'azul' } })

    expect(frame.attributes('data-presentation')).toBeUndefined()
    expect(loadFont).not.toHaveBeenCalled()
  })

  it('takes data-presentation and the roles from the entry, and loads its font once', async () => {
    const frame = mount(StoreFrame, { props: { presentationKey: 'motos_cruiser_2', colour: 'vinho' } })

    expect(frame.attributes('data-presentation')).toBe('motos_cruiser_2')
    expect(frame.attributes('style')).toContain(`--store-header-bg: ${paletteHex.vinho}`)
    expect(frame.attributes('style')).toContain('--store-ground')
    expect(frame.attributes('style')).toContain(`--enc-primary: ${paletteHex.vinho}`)
    expect(loadFont).toHaveBeenCalledTimes(1)

    await frame.setProps({ colour: 'verde' })
    expect(frame.attributes('style')).toContain(`--store-header-bg: ${paletteHex.verde}`)
    expect(loadFont).toHaveBeenCalledTimes(1)
  })

  it('keeps the page usable when the font fails to load', async () => {
    loadFont.mockImplementationOnce(() => Promise.reject(new Error('offline')))
    const frame = mount(StoreFrame, { props: { presentationKey: 'motos_cruiser_2', colour: 'vinho' } })

    await Promise.resolve()
    expect(frame.attributes('data-presentation')).toBe('motos_cruiser_2')
  })
})
