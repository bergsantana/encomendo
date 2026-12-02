import { describe, expect, it } from 'vitest'

import { trackingToken } from './trackingLink'

const host = 'altarpm.encomendo.com.br'

describe('trackingToken', () => {
  it.each([
    ['https://altarpm.encomendo.com.br/p/tok_abc123', 'tok_abc123'],
    ['  https://altarpm.encomendo.com.br/p/tok_abc123/  ', 'tok_abc123'],
    ['altarpm.encomendo.com.br/p/tok_abc123', 'tok_abc123'],
    ['HTTPS://ALTARPM.encomendo.com.br/p/tok-abc_123', 'tok-abc_123'],
    ['tok_abc123', 'tok_abc123'],
  ])('reads the token of %s', (pasted, want) => {
    expect(trackingToken(pasted, host)).toBe(want)
  })

  it.each([
    [''],
    ['   '],
    ['https://outra.encomendo.com.br/p/tok_abc123'],
    ['https://altarpm.encomendo.com.br/pedido/tok_abc123'],
    ['https://altarpm.encomendo.com.br/p/'],
    ['https://altarpm.encomendo.com.br/p/a/b'],
    ['https://altarpm.encomendo.com.br/p/%E0%A4%A'],
    ['not a token!'],
    ['javascript:alert(1)//altarpm.encomendo.com.br/p/x'],
  ])('refuses %j', (pasted) => {
    expect(trackingToken(pasted, host)).toBeNull()
  })
})
