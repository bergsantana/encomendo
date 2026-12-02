import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { setupServer } from 'msw/node'
import { createPinia, setActivePinia } from 'pinia'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { buttonNamed, openStore, say, serveStore } from '../../testing/app'
import { ids, optionItem, quoteOf, storePage } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'
import { useItemPicker } from './useItemPicker'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const buildOnly = () => storePage({ sections: { kits: false, build: true, tracking: false } })

describe('useItemPicker', () => {
  it('keeps one pick per option, the last one chosen', () => {
    setActivePinia(createPinia())
    const picker = useItemPicker()

    picker.add(optionItem())
    picker.choose({ itemId: ids.itemWithOption, optionId: ids.option, choiceId: 'first' })
    picker.choose({ itemId: ids.itemWithOption, optionId: ids.option, choiceId: ids.red })

    expect(picker.sheetItem.value?.id).toBe(ids.itemWithOption)
    expect(picker.picks.value).toEqual([{ itemId: ids.itemWithOption, optionId: ids.option, choiceId: ids.red }])
    picker.closeSheet()
    expect(picker.sheetItem.value).toBeNull()
  })

  it('adds nothing with no item in the sheet', () => {
    setActivePinia(createPinia())
    const picker = useItemPicker()

    picker.addWithOptions()

    expect(picker.sheetItem.value).toBeNull()
    expect(picker.quantities.value).toEqual({})
  })
})

describe('the home page with Monte o seu only', () => {
  it('opens the options sheet beside the page and puts the choice in the cart', async () => {
    const seen = serveStore(server, { page: buildOnly(), quote: quoteOf() })
    const { wrapper } = await openStore('/')

    await buttonNamed(wrapper, 'Adicionar Capa de banco').trigger('click')
    const sheet = wrapper.get('[role="dialog"]')
    // Product rule: the sheet is fixed to the viewport, so no size container may hold it (docs/plans/store-styles-phases-3-4.md).
    expect(sheet.element.closest('.store-home')).toBeNull()

    await sheet.get('input[type="radio"]').setValue(true)
    await sheet.findAll('button').find((candidate) => candidate.text() === 'Adicionar')?.trigger('click')
    await waitFor(() => expect(seen.quotes).toHaveLength(1))
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    await waitFor(() => expect(say(wrapper)).toContain('1 peça · R$ 80,00'))
  })
})

describe('the home choices', () => {
  it('are links to their screens, opened inside the page on a plain click', async () => {
    serveStore(server)
    const { wrapper, router } = await openStore('/')

    expect(wrapper.get('a[href="/?secao=kits"]').text()).toContain('Kits prontos')
    await wrapper.get('a[href="/monte"]').trigger('click', { button: 0 })
    await flushPromises()

    expect(router.currentRoute.value.name).toBe('monte')
  })

  it('leave a click with a modifier key to the browser', async () => {
    serveStore(server)
    const { wrapper, router } = await openStore('/')
    // jsdom cannot open a new tab: stop the browser's own navigation after the page had its say.
    const stopNavigation = (event: Event) => event.preventDefault()
    document.addEventListener('click', stopNavigation)

    await wrapper.get('a[href="/?secao=kits"]').trigger('click', { button: 0, ctrlKey: true })
    await flushPromises()
    document.removeEventListener('click', stopNavigation)

    expect(router.currentRoute.value.fullPath).toBe('/')
  })
})
