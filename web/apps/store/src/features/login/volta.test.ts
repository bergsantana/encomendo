import { describe, expect, it } from 'vitest'

import type { Site } from '../../site'
import { isClaimablePath, tokenOfTrackingUrl } from '../tracking/claimNext'
import { parseVolta } from './volta'

const account: Site = { kind: 'account' }
const store: Site = { kind: 'store', slug: 'altarpm' }
const base = 'encomendo.com.br'

describe('parseVolta on the conta host', () => {
  it.each([
    ['https://altarpm.encomendo.com.br/', 'https://altarpm.encomendo.com.br/'],
    ['https://altarpm.encomendo.com.br', 'https://altarpm.encomendo.com.br/'],
    ['https://altarpm.encomendo.com.br/pedido-feito', 'https://altarpm.encomendo.com.br/pedido-feito'],
    ['https://altarpm.encomendo.com.br/p/tok_abc123?x=1#y', 'https://altarpm.encomendo.com.br/p/tok_abc123?x=1#y'],
    ['HTTPS://ALTARPM.ENCOMENDO.COM.BR/entrar', 'https://altarpm.encomendo.com.br/entrar'],
    ['https://a-1.encomendo.com.br/minhas-encomendas', 'https://a-1.encomendo.com.br/minhas-encomendas'],
  ])('accepts the store page %s', (raw, want) => {
    expect(parseVolta(raw, account, base)).toEqual({ kind: 'store', url: want })
  })

  it.each([
    ['another domain', 'https://evil.example/'],
    ['a look-alike suffix', 'https://altarpm.encomendo.com.br.evil.example/'],
    ['the base domain itself', 'https://encomendo.com.br/'],
    ['the base domain inside the path', 'https://evil.example/altarpm.encomendo.com.br'],
    ['userinfo', 'https://evil.example@altarpm.encomendo.com.br/'],
    ['userinfo with a password', 'https://user:pass@altarpm.encomendo.com.br/'],
    ['userinfo naming a store before the real host', 'https://altarpm.encomendo.com.br@evil.example/'],
    ['a port', 'https://altarpm.encomendo.com.br:8443/'],
    ['plain http', 'http://altarpm.encomendo.com.br/'],
    ['a backslash', 'https://evil.example\\@altarpm.encomendo.com.br/'],
    ['a backslash before the path', 'https://altarpm.encomendo.com.br\\.evil.example/'],
    ['a tab', 'https://altarpm.encomendo.com.br\t.evil.example/'],
    ['a newline', 'https://altarpm.encomendo.com.br/\nx'],
    ['the conta host itself', 'https://conta.encomendo.com.br/entrar'],
    ['a reserved name (www)', 'https://www.encomendo.com.br/'],
    ['a reserved name (api)', 'https://api.encomendo.com.br/'],
    ['a reserved name (admin)', 'https://admin.encomendo.com.br/'],
    ['a nested host', 'https://a.b.encomendo.com.br/'],
    ['a slug with an underscore', 'https://al_tarpm.encomendo.com.br/'],
    ['a slug starting with a hyphen', 'https://-altarpm.encomendo.com.br/'],
    ['an address with a unicode letter', 'https://altärpm.encomendo.com.br/'],
    ['javascript:', 'javascript:alert(1)'],
    ['javascript: with the host in a comment', 'javascript://altarpm.encomendo.com.br/%0aalert(1)'],
    ['data:', 'data:text/html,<script>alert(1)</script>'],
    ['a protocol-relative URL', '//altarpm.encomendo.com.br/'],
    ['a protocol-relative URL of another host', '//evil.example/'],
    ['a path with a backslash', '/\\evil.example'],
    ['a text with no scheme', 'altarpm.encomendo.com.br/'],
    ['an empty value', ''],
    ['a very long value', `https://altarpm.encomendo.com.br/${'a'.repeat(2100)}`],
  ])('refuses %s', (_name, raw) => {
    expect(parseVolta(raw, account, base)).toBeNull()
  })

  it('refuses nothing it was never given', () => {
    expect(parseVolta(null, account, base)).toBeNull()
    expect(parseVolta(undefined, account, base)).toBeNull()
  })

  it('accepts a path of the conta host itself', () => {
    expect(parseVolta('/minhas-encomendas', account, base)).toEqual({ kind: 'path', path: '/minhas-encomendas' })
  })

  it('takes http and a port only for the local base domain', () => {
    expect(parseVolta('http://altarpm.localhost:4174/pedido-feito', account, 'localhost')).toEqual({ kind: 'store', url: 'http://altarpm.localhost:4174/pedido-feito' })
    expect(parseVolta('https://altarpm.localhost/', account, 'localhost')).toEqual({ kind: 'store', url: 'https://altarpm.localhost/' })
    expect(parseVolta('http://altarpm.localhost:4174@evil.example/', account, 'localhost')).toBeNull()
    expect(parseVolta('http://evil.example/', account, 'localhost')).toBeNull()
    expect(parseVolta('http://altarpm.encomendo.com.br/', account, 'encomendo.com.br')).toBeNull()
  })
})

describe('parseVolta on a store host', () => {
  it.each([
    ['/pedido-feito', '/pedido-feito'],
    ['/p/tok_abc123', '/p/tok_abc123'],
    ['/minhas-encomendas?x=1#y', '/minhas-encomendas?x=1#y'],
    ['/', '/'],
  ])('accepts the path %s', (raw, want) => {
    expect(parseVolta(raw, store, base)).toEqual({ kind: 'path', path: want })
  })

  it.each([
    ['an absolute URL, even of its own store', 'https://altarpm.encomendo.com.br/'],
    ['a protocol-relative URL', '//evil.example/'],
    ['a backslash', '/\\evil.example'],
    ['a slash then a tab then a slash', '/\t/evil.example'],
    ['javascript:', 'javascript:alert(1)'],
    ['Entrar itself, which would loop', '/entrar'],
    ['Entrar with a query', '/entrar?volta=/entrar'],
    ['a text with no slash', 'pedido-feito'],
  ])('refuses %s', (_name, raw) => {
    expect(parseVolta(raw, store, base)).toBeNull()
  })
})

describe('the pages that may add an order after Entrar', () => {
  it.each([
    ['/pedido-feito', true],
    ['/pedido-feito?a=1', true],
    ['/p/tok_abc123', true],
    ['/p/tok_abc123/', true],
    ['/', false],
    ['/p/', false],
    ['/p/a/b', false],
    ['/minhas-encomendas', false],
  ])('%s is %s', (path, want) => {
    expect(isClaimablePath(path)).toBe(want)
  })

  it('reads the token out of the order link of the confirmation', () => {
    expect(tokenOfTrackingUrl('https://altarpm.encomendo.com.br/p/tok_abc123')).toBe('tok_abc123')
    expect(tokenOfTrackingUrl('https://altarpm.encomendo.com.br/pedido/tok')).toBeNull()
    expect(tokenOfTrackingUrl('not a url')).toBeNull()
    expect(tokenOfTrackingUrl(undefined)).toBeNull()
  })
})
