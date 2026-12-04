import { describe, expect, it } from 'vitest'

import { digitsOf, payerErrors } from './payer'

describe('the payer fields', () => {
  it('keeps only the digits of a masked CPF', () => {
    expect(digitsOf('529.982.247-25')).toBe('52998224725')
  })

  it('words the two errors as the product does', () => {
    expect(payerErrors('', '123')).toEqual({ name: 'Informe o nome de quem paga.', cpf: 'Confira o CPF.' })
    expect(payerErrors('Ana Souza', '529.982.247-25')).toEqual({})
  })

  it('skips the CPF when the order\'s own document is used', () => {
    expect(payerErrors('Ana Souza', '', true)).toEqual({})
    expect(payerErrors('', '', true)).toEqual({ name: 'Informe o nome de quem paga.' })
  })
})
