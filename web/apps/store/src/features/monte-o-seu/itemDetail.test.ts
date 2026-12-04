import { enableAutoUnmount } from '@vue/test-utils'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { openStore, say, serveStore } from '../../testing/app'
import { ids, looseItem, optionItem, quoteOf, storeCatalog, storePage } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const buildOnly = () => storePage({ sections: { kits: false, build: true, tracking: false } })
const described = () =>
  storeCatalog({
    items: [
      looseItem({ description: 'Par de espelhos.\nAcabamento preto.', photos: [{ url: '/api/v1/store/photos/p1' }, { url: '/api/v1/store/photos/p2' }] }),
      optionItem(),
    ],
  })

/** buttonIn finds a button of a dialog by its accessible name (its aria-label, else its text). */
function buttonIn(dialog: { findAll(selector: string): { text(): string; attributes(name: string): string | undefined; trigger(event: string): Promise<void> }[] }, name: string) {
  const found = dialog.findAll('button').find((candidate) => (candidate.attributes('aria-label') ?? candidate.text()) === name)
  if (found === undefined) throw new Error(`no button named ${name}`)
  return found
}

/** nameOf finds the button that opens an item's detail, by the item's name. */
function nameOf(wrapper: Awaited<ReturnType<typeof openStore>>['wrapper'], name: string) {
  const found = wrapper.findAll('h3 button').find((candidate) => candidate.text() === name)
  if (found === undefined) throw new Error(`no card named ${name}`)
  return found
}

describe.each([
  ['the home page', '/'],
  ['Monte o seu', '/monte'],
])('the item detail on %s', (_name, path) => {
  it('opens beside the page with the description, photos and price, and closes with "Fechar"', async () => {
    serveStore(server, { page: buildOnly(), catalog: described() })
    const { wrapper } = await openStore(path)

    await nameOf(wrapper, 'Espelho retrovisor').trigger('click')
    const dialog = wrapper.get('[role="dialog"]')

    // Product rule: a sheet is fixed to the viewport, so no size container may hold it (docs/plans/store-styles-phases-3-4.md).
    expect(dialog.element.closest('.store-home, .monte')).toBeNull()
    expect(dialog.get('h2').text()).toBe('Espelho retrovisor')
    expect(dialog.get('.item-detail__description').element.textContent).toBe('Par de espelhos.\nAcabamento preto.')
    expect(dialog.findAll('button[aria-label^="Ver foto"]')).toHaveLength(2)
    expect(say(dialog)).toContain('R$ 80,00')
    expect(say(dialog)).toContain('Pronto em até 4 dias')

    await buttonIn(dialog, 'Fechar').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('adds from the detail and shows the stepper there and on the card', async () => {
    const seen = serveStore(server, { page: buildOnly(), catalog: described(), quote: quoteOf() })
    const { wrapper } = await openStore(path)

    await nameOf(wrapper, 'Espelho retrovisor').trigger('click')
    await buttonIn(wrapper.get('[role="dialog"]'), 'Adicionar Espelho retrovisor').trigger('click')

    await waitFor(() => expect(seen.quotes).toHaveLength(1))
    const dialog = wrapper.get('[role="dialog"]')
    expect(dialog.get('output').text()).toBe('1')
    await buttonIn(dialog, 'Aumentar Espelho retrovisor').trigger('click')
    await waitFor(() => expect(dialog.get('output').text()).toBe('2'))
  })

  it('opens the options sheet above the detail for an item with options, and keeps the detail', async () => {
    serveStore(server, { page: buildOnly(), catalog: described(), quote: quoteOf() })
    const { wrapper } = await openStore(path)

    await nameOf(wrapper, 'Capa de banco').trigger('click')
    await buttonIn(wrapper.get('[role="dialog"]'), 'Adicionar Capa de banco').trigger('click')

    const dialogs = wrapper.findAll('[role="dialog"]')
    expect(dialogs).toHaveLength(2)
    // The options sheet comes last in the page, so it covers the detail it was opened from.
    expect(dialogs[1]?.find('input[type="radio"]').exists()).toBe(true)

    await dialogs[1]?.get('input[type="radio"]').setValue(true)
    await dialogs[1]?.findAll('button').find((candidate) => candidate.text() === 'Adicionar')?.trigger('click')
    await waitFor(() => expect(wrapper.findAll('[role="dialog"]')).toHaveLength(1))
    expect(wrapper.get('[role="dialog"] h2').text()).toBe('Capa de banco')
    await waitFor(() => expect(wrapper.get('[role="dialog"] output').text()).toBe('1'))
  })

  it('gives focus back to the card\'s name when it closes with Escape', async () => {
    serveStore(server, { page: buildOnly(), catalog: described() })
    const { wrapper } = await openStore(path)
    const trigger = nameOf(wrapper, 'Espelho retrovisor')

    await trigger.trigger('click')
    await wrapper.get('[role="dialog"]').trigger('keydown', { key: 'Escape' })

    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(document.activeElement).toBe(trigger.element)
  })

  it('shows "Preço sob consulta" and "Consultar produto" for an item on request, with no way to add it', async () => {
    const inquiry = 'https://wa.me/5592991234567?text=Ol%C3%A1'
    const onRequest = looseItem({ id: ids.itemWithOption, name: 'Escapamento sob medida', price: undefined, priceOnRequest: true, inquiryUrl: inquiry, description: 'Feito para a sua moto.' })
    serveStore(server, { page: buildOnly(), catalog: storeCatalog({ items: [onRequest] }) })
    const { wrapper } = await openStore(path)

    await nameOf(wrapper, 'Escapamento sob medida').trigger('click')
    const dialog = wrapper.get('[role="dialog"]')

    expect(say(dialog)).toContain('Preço sob consulta')
    expect(say(dialog)).toContain('Feito para a sua moto.')
    expect(say(dialog)).not.toContain('R$')
    expect(dialog.get('a').attributes('href')).toBe(inquiry)
    expect(dialog.find('button[aria-label^="Adicionar"]').exists()).toBe(false)
  })
})

describe('the link of a store ad, /monte?item={id}', () => {
  it('opens the detail of that item once the catalog is there, and leaves the query as it came', async () => {
    serveStore(server, { page: buildOnly(), catalog: described() })
    const { wrapper, router } = await openStore(`/monte?item=${ids.item}&utm_source=meta&utm_campaign=banco`)

    await waitFor(() => expect(wrapper.find('[role="dialog"]').exists()).toBe(true))
    expect(wrapper.get('[role="dialog"] h2').text()).toBe('Espelho retrovisor')
    expect(router.currentRoute.value.query).toEqual({ item: ids.item, utm_source: 'meta', utm_campaign: 'banco' })

    await buttonIn(wrapper.get('[role="dialog"]'), 'Fechar').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('shows the catalog and no detail for an id the page does not list', async () => {
    serveStore(server, { page: buildOnly(), catalog: described() })
    const { wrapper, router } = await openStore('/monte?item=0190f3c4-5e1a-7b2c-8d3e-ffffffffffff&utm_source=meta')

    await waitFor(() => expect(wrapper.text()).toContain('Espelho retrovisor'))
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(router.currentRoute.value.query).toEqual({ item: '0190f3c4-5e1a-7b2c-8d3e-ffffffffffff', utm_source: 'meta' })
  })

  it('opens nothing without the query', async () => {
    serveStore(server, { page: buildOnly(), catalog: described() })
    const plain = await openStore('/monte')
    await waitFor(() => expect(plain.wrapper.text()).toContain('Espelho retrovisor'))
    expect(plain.wrapper.find('[role="dialog"]').exists()).toBe(false)
  })
})
