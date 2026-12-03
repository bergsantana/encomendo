import { describe, expect, it } from 'vitest'

import { isCnpj, isCpf } from './validators'

describe('document checks', () => {
  it('accepts a CPF with right check digits, with or without punctuation', () => {
    expect(isCpf('529.982.247-25')).toBe(true)
    expect(isCpf('52998224725')).toBe(true)
  })

  it('refuses a CPF with a wrong digit, a repeated digit or the wrong length', () => {
    expect(isCpf('529.982.247-24')).toBe(false)
    expect(isCpf('111.111.111-11')).toBe(false)
    expect(isCpf('5299822472')).toBe(false)
  })

  it('accepts a CNPJ with right check digits and refuses the rest', () => {
    expect(isCnpj('11.222.333/0001-81')).toBe(true)
    expect(isCnpj('11.222.333/0001-80')).toBe(false)
    expect(isCnpj('00000000000000')).toBe(false)
  })
})
