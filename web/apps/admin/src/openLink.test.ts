import { afterEach, describe, expect, it, vi } from 'vitest'

import { isWhatsappUrl, openWhatsapp } from './openLink'

afterEach(() => vi.restoreAllMocks())

describe('openWhatsapp', () => {
  it('opens a wa.me link in a new tab, with noopener', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    openWhatsapp('https://wa.me/5592991234567?text=Ol%C3%A1')

    expect(open).toHaveBeenCalledOnce()
    expect(open).toHaveBeenCalledWith('https://wa.me/5592991234567?text=Ol%C3%A1', '_blank', 'noopener')
  })

  it.each(['', 'https://evil.example/', 'http://wa.me/5592991234567', 'https://wa.me.evil.example/x', 'javascript:alert(1)', '//wa.me/55', 'wa.me/55', 'https://wa.me@evil.example/x', 'https://wa.me:443@evil.example/x', 'https://user:pass@wa.me/55', 'https://wa.me:8443/55'])('ignores %s', (url) => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    openWhatsapp(url)

    expect(open).not.toHaveBeenCalled()
  })
})

describe('isWhatsappUrl', () => {
  it('accepts an https wa.me link, with or without a query', () => {
    expect(isWhatsappUrl('https://wa.me/5592991234567')).toBe(true)
    expect(isWhatsappUrl('https://wa.me/5592991234567?text=Ol%C3%A1')).toBe(true)
  })

  it.each(['', 'not a url', 'https://wa.me@evil.example/', 'https://wa.me:443@evil.example/', 'https://wa.me:8443/55', 'https://user@wa.me/55', 'https://evil.example/wa.me/', 'http://wa.me/55'])('refuses %s', (url) => {
    expect(isWhatsappUrl(url)).toBe(false)
  })
})
