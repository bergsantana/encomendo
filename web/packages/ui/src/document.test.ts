import { describe, expect, it } from 'vitest'

import {
  documentCharacters,
  documentDraftOf,
  documentError,
  documentInput,
  documentLine,
  isValidCnpj,
  isValidCpf,
  maskCnpj,
  maskCpf,
} from './document'

describe('CPF', () => {
  it('accepts a CPF with its check digits, with or without the mask', () => {
    expect(isValidCpf('529.982.247-25')).toBe(true)
    expect(isValidCpf('52998224725')).toBe(true)
  })

  it.each(['529.982.247-26', '529.982.247-35', '5299822472', '529982247250', '', 'abcdefghijk'])('refuses "%s"', (text) => {
    expect(isValidCpf(text)).toBe(false)
  })

  it('refuses a sequence of one repeated digit, which passes the check digits', () => {
    for (const digit of '0123456789') expect(isValidCpf(digit.repeat(11))).toBe(false)
  })

  it('masks a CPF as it is typed and keeps at most eleven digits', () => {
    expect(maskCpf('529')).toBe('529')
    expect(maskCpf('5299')).toBe('529.9')
    expect(maskCpf('529982')).toBe('529.982')
    expect(maskCpf('529982247')).toBe('529.982.247')
    expect(maskCpf('5299822472')).toBe('529.982.247-2')
    expect(maskCpf('52998224725999')).toBe('529.982.247-25')
    expect(maskCpf('52a9')).toBe('529')
  })
})

describe('CNPJ', () => {
  it.each(['11.222.333/0001-81', '11222333000181', '12.ABC.345/01DE-35', '12abc34501de35'])('accepts "%s"', (text) => {
    expect(isValidCnpj(text)).toBe(true)
  })

  it.each(['11.222.333/0001-82', '12.ABC.345/01DE-36', '1122233300018', '112223330001811', '12.ABC.345/01DE-3A', '', '12.ABC.345/01DE'])('refuses "%s"', (text) => {
    expect(isValidCnpj(text)).toBe(false)
  })

  it('refuses a CNPJ of one repeated character', () => {
    expect(isValidCnpj('00000000000000')).toBe(false)
    expect(isValidCnpj('11111111111111')).toBe(false)
  })

  it('masks a CNPJ as it is typed, upper-casing letters and keeping digits only in the last two', () => {
    expect(maskCnpj('12')).toBe('12')
    expect(maskCnpj('12abc')).toBe('12.ABC')
    expect(maskCnpj('12abc345')).toBe('12.ABC.345')
    expect(maskCnpj('12abc34501')).toBe('12.ABC.345/01')
    expect(maskCnpj('12abc34501de')).toBe('12.ABC.345/01DE')
    expect(maskCnpj('12abc34501de3')).toBe('12.ABC.345/01DE-3')
    expect(maskCnpj('12abc34501de35')).toBe('12.ABC.345/01DE-35')
    expect(maskCnpj('12abc34501deAB35999')).toBe('12.ABC.345/01DE-35')
    expect(maskCnpj('11222333000181')).toBe('11.222.333/0001-81')
  })
})

describe('the field helpers', () => {
  it('words the three errors as the product does', () => {
    expect(documentError({ kind: 'cpf', value: '' })).toBe('Informe o CPF ou o CNPJ.')
    expect(documentError({ kind: 'cnpj', value: ' ' })).toBe('Informe o CPF ou o CNPJ.')
    expect(documentError({ kind: 'cpf', value: '123.456.789-00' })).toBe('Confira o CPF.')
    expect(documentError({ kind: 'cnpj', value: '11.222.333/0001-82' })).toBe('Confira o CNPJ.')
    expect(documentError({ kind: 'cpf', value: '529.982.247-25' })).toBeNull()
    expect(documentError({ kind: 'cnpj', value: '12.ABC.345/01DE-35' })).toBeNull()
  })

  it('refuses a CNPJ typed under CPF and the reverse', () => {
    expect(documentError({ kind: 'cpf', value: '11.222.333/0001-81' })).toBe('Confira o CPF.')
    expect(documentError({ kind: 'cnpj', value: '529.982.247-25' })).toBe('Confira o CNPJ.')
  })

  it('sends the characters without punctuation and in capitals', () => {
    expect(documentInput({ kind: 'cnpj', value: '12.abc.345/01de-35' })).toEqual({ kind: 'cnpj', value: '12ABC34501DE35' })
    expect(documentCharacters(' 529.982.247-25 ')).toBe('52998224725')
  })

  it('shows the whole value when the API gave it and the masked one otherwise', () => {
    expect(documentLine({ kind: 'cpf', masked: '***.982.247-**', value: '52998224725' })).toBe('CPF 529.982.247-25')
    expect(documentLine({ kind: 'cpf', masked: '***.982.247-**' })).toBe('CPF ***.982.247-**')
    expect(documentLine({ kind: 'cnpj', masked: '**.222.333/0001-**', value: '11222333000181' })).toBe('CNPJ 11.222.333/0001-81')
    expect(documentLine({ kind: 'cnpj', masked: '**.222.333/0001-**' })).toBe('CNPJ **.222.333/0001-**')
  })

  it('fills the field from a stored document, empty when only the masked form is known', () => {
    expect(documentDraftOf(undefined)).toEqual({ kind: 'cpf', value: '' })
    expect(documentDraftOf({ kind: 'cnpj', value: '11222333000181' })).toEqual({ kind: 'cnpj', value: '11.222.333/0001-81' })
    expect(documentDraftOf({ kind: 'cnpj' })).toEqual({ kind: 'cnpj', value: '' })
  })
})
