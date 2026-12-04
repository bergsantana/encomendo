import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

import type { StorePrivacy } from '@encomendo/api'
import { enableAutoUnmount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { button, link, openStore, problem, say, serveStore, settle } from '../../testing/app'
import { storePage } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'

// "/privacidade": Encomendo's approved privacy notice for a store (ADR 0043, phase
// 3). The text is the file `docs/product/privacy-notice.md`, word for word, so one
// test reads the file and compares it with the page: a changed word fails there
// and needs a new legal review.

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const full: StorePrivacy = {
  storeName: 'Alta RPM',
  cnpj: '12345678000195',
  whatsapp: '5592991234567',
  whatsappUrl: 'https://wa.me/5592991234567',
  email: 'contato@altarpm.com.br',
  updatedOn: '2026-12-04',
  retentionMonths: 12,
}

function servePrivacy(data: StorePrivacy | Response = full, page = storePage()): void {
  serveStore(server, { page })
  server.use(http.get('*/api/v1/store/privacy', () => (data instanceof Response ? data : HttpResponse.json(data))))
}

/** approved is the notice of the file as the lines a reader sees, in order: the text between the two rules, markdown taken off. */
function approved(): string[] {
  const file = readFileSync(resolve(process.cwd(), '../../../docs/product/privacy-notice.md'), 'utf8')
  const body = file.split('\n---\n')[1] ?? ''
  return body
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '')
    .map((line) => line.replace(/^#{2,3} /, '').replace(/^- /, '').replaceAll('**', ''))
}

/** shown is the notice of the page as the same lines: each heading, paragraph and list item of the article. */
function shown(wrapper: { findAll(selector: string): { text(): string }[] }): string[] {
  return wrapper.findAll('article.privacy > h2, article.privacy > h3, article.privacy > p, article.privacy > ul > li').map((node) => node.text().replace(/\s+/g, ' '))
}

const whenFull = (lines: string[]): string[] =>
  lines.map((line) =>
    line
      .replaceAll('{nome da loja}', 'Alta RPM')
      .replace('{CNPJ: 00.000.000/0000-00} (se houver)', 'CNPJ: 12.345.678/0001-95')
      .replace('{data}', '4 de dezembro de 2026')
      .replace('{12 meses}', '12 meses')
      .replace('{WhatsApp da loja}', '(92) 99123-4567')
      .replace('{e-mail da loja} (se houver)', 'contato@altarpm.com.br'),
  )

describe('the approved text', () => {
  it('is the file word for word, with the placeholders filled', async () => {
    servePrivacy()
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    const expected = whenFull(approved())
    expect(expected.join(' ')).not.toMatch(/[{}]/)
    expect(shown(wrapper)).toEqual(expected)
  })

  it('leaves out each line marked "(se houver)" whose data is missing, and the WhatsApp line when the store has no number', async () => {
    servePrivacy({ storeName: full.storeName, updatedOn: full.updatedOn, retentionMonths: full.retentionMonths })
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    const text = say(wrapper)
    const lines = shown(wrapper)
    expect(text).not.toContain('CNPJ:')
    expect(lines.some((line) => line.startsWith('E-mail:'))).toBe(false)
    expect(lines.some((line) => line.startsWith('WhatsApp:'))).toBe(false)
    expect(text).not.toContain('(se houver)')
    expect(text).not.toMatch(/[{}]/)
    // The controller line keeps its words and ends in one full stop, with no gap where the CNPJ was.
    expect(text).toContain('decide como os seus dados são usados (controladora).')
    expect(text).not.toContain('(controladora)..')
    expect(text).toContain('Para pedir, fale com a loja:')
  })

  it('shows a CNPJ and never a value that is not one', async () => {
    servePrivacy({ ...full, cnpj: '52998224725' })
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    expect(say(wrapper)).not.toContain('CNPJ:')
    expect(say(wrapper)).not.toContain('529.982.247-25')
    expect(say(wrapper)).not.toContain('52998224725')
  })

  it('writes the retention in the singular for one month and takes a letter CNPJ', async () => {
    servePrivacy({ ...full, retentionMonths: 1, cnpj: '12ABC34501DE35' })
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    expect(say(wrapper)).toContain('apagado em até 1 mês depois do último contato.')
    expect(say(wrapper)).toContain('CNPJ: 12.ABC.345/01DE-35.')
  })

  it('links the store\'s WhatsApp to WhatsApp and its e-mail to a message', async () => {
    servePrivacy()
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    expect(link(wrapper, '(92) 99123-4567').attributes('href')).toBe('https://wa.me/5592991234567')
    expect(link(wrapper, 'contato@altarpm.com.br').attributes('href')).toBe('mailto:contato@altarpm.com.br')
  })

  it('does not link a WhatsApp address that is not wa.me', async () => {
    servePrivacy({ ...full, whatsappUrl: 'https://evil.example/5592991234567' })
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    expect(say(wrapper)).toContain('(92) 99123-4567')
    expect(wrapper.findAll('a').some((anchor) => anchor.text() === '(92) 99123-4567')).toBe(false)
  })
})

describe('the page around it', () => {
  it('names the store in the tab and the header, and offers "Voltar para a loja" when the store is published', async () => {
    servePrivacy()
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    expect(document.title).toBe('Aviso de privacidade — Alta RPM')
    expect(wrapper.get('h1').text()).toBe('Alta RPM')
    expect(link(wrapper, 'Voltar para a loja').attributes('href')).toBe('/')
  })

  it('gives the tab back to the store when the person goes back to it', async () => {
    servePrivacy()
    const { wrapper, router } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))
    expect(document.title).toBe('Aviso de privacidade — Alta RPM')

    await router.push('/')
    await settle()

    expect(document.title).toBe('Alta RPM')
  })

  it('opens for a store that is off the air, with no way back and no store page behind it', async () => {
    servePrivacy(full, storePage({ published: false }))
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    expect(say(wrapper)).toContain('Aviso de privacidade — Alta RPM')
    expect(wrapper.findAll('a').some((anchor) => anchor.text() === 'Voltar para a loja')).toBe(false)
    expect(say(wrapper)).not.toContain('Loja em preparação')
  })

  it('has no cart, no sign-in and no cart bar, even when the owner set a cart in the header', async () => {
    const page = storePage({ header: { brand: 'logo_name', links: [{ label: 'Kits', target: 'kits' }], cart: 'icon_text', cartLabel: 'Meu carrinho' } })
    servePrivacy(full, page)
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(wrapper.find('article.privacy h2').exists()).toBe(true))

    expect(say(wrapper)).not.toContain('Meu carrinho')
    expect(wrapper.find('nav[aria-label="Seções da loja"]').exists()).toBe(false)
    expect(wrapper.findAll('a').some((anchor) => ['Entrar', 'Ver pedido'].includes(anchor.text()))).toBe(false)
  })

  it('says it could not load, and loads again on "Tentar de novo"', async () => {
    servePrivacy(problem(503, 'unavailable'))
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(say(wrapper)).toContain('Não foi possível carregar o aviso. Tente de novo.'))

    server.use(http.get('*/api/v1/store/privacy', () => HttpResponse.json(full)))
    await button(wrapper, 'Tentar de novo').trigger('click')
    await settle()

    expect(say(wrapper)).not.toContain('Não foi possível carregar o aviso')
    expect(say(wrapper)).toContain('Aviso de privacidade — Alta RPM')
  })

  it('shows the store page\'s own "Loja não encontrada" for an unknown store', async () => {
    serveStore(server)
    server.use(
      http.get('*/api/v1/store/page', () => problem(404, 'store_not_found')),
      http.get('*/api/v1/store/privacy', () => problem(404, 'store_not_found')),
    )
    const { wrapper } = await openStore('/privacidade')
    await waitFor(() => expect(say(wrapper)).toContain('Loja não encontrada.'))

    expect(wrapper.find('article.privacy h2').exists()).toBe(false)
  })
})
