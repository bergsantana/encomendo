import { describe, expect, it } from 'vitest'

import { digitsOf, isValidCpf, maskCpf, payerErrors } from './payer'

describe('the payer fields', () => {
  it('masks a CPF as it is typed and keeps at most eleven digits', () => {
    expect(maskCpf('529')).toBe('529')
    expect(maskCpf('5299')).toBe('529.9')
    expect(maskCpf('529982')).toBe('529.982')
    expect(maskCpf('529982247')).toBe('529.982.247')
    expect(maskCpf('5299822472')).toBe('529.982.247-2')
    expect(maskCpf('52998224725999')).toBe('529.982.247-25')
    expect(digitsOf('529.982.247-25')).toBe('52998224725')
  })

  it('accepts a CPF with its check digits and refuses a wrong one or a repeated digit', () => {
    expect(isValidCpf('529.982.247-25')).toBe(true)
    expect(isValidCpf('52998224725')).toBe(true)
    expect(isValidCpf('529.982.247-26')).toBe(false)
    expect(isValidCpf('111.111.111-11')).toBe(false)
    expect(isValidCpf('5299822472')).toBe(false)
  })

  it('words the two errors as the product does', () => {
    expect(payerErrors('', '123')).toEqual({ name: 'Informe o nome de quem paga.', cpf: 'Confira o CPF.' })
    expect(payerErrors('Ana Souza', '529.982.247-25')).toEqual({})
  })
})
