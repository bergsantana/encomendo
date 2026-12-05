import type { StorePrivacy } from '@encomendo/api'
import { enableAutoUnmount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { createPinia, setActivePinia } from 'pinia'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { clientSession } from '../../api'
import { button, field, link, openStore, placedOrderKept, type Seen, say, serveStore, settle, typeDocument } from '../../testing/app'
import { filter, ids, looseItem, money, placedOrder, quoteOf, storeCatalog, storePage } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'
import { type Arrival, arrivalFrom, readArrival, takeArrival } from './arrival'
import { answerMonths, createMeasurementStorage, noticeVersion } from './consent'
import { savedShownMs, useMeasurementStore } from './store'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
beforeEach(() => localStorage.clear())
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  localStorage.clear()
  clientSession.clear()
  window.history.replaceState(null, '', '/')
  vi.useRealTimers()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const now = new Date('2026-12-04T12:00:00.000Z')
const daysAgo = (days: number): Date => new Date(now.getTime() - days * 24 * 60 * 60 * 1000)
const adId = '0190f3c4-5e1a-7b2c-8d3e-0000000000f9'
/** fromAd is the arrival of a click on a store ad: Meta's click id and the utm_* the ad's link carries. */
const fromAd = (landed: Date = new Date()): Arrival => ({ fbclid: 'IwAR0abc_-xyz', utm: { source: 'meta', medium: 'paid', campaign: adId }, landedAt: landed.toISOString() })
const measuring = () => storePage({ measuresAds: true, privacyNotice: true })
const privacy: StorePrivacy = { storeName: 'Alta RPM', updatedOn: '2026-12-04', retentionMonths: 12 }
const answerKey = 'encomendo:store:altarpm:measurement-answer'
const arrivalKey = 'encomendo:store:altarpm:measurement-arrival'

describe('the arrival, read from the address', () => {
  it('takes the click id and the utm_* values, and drops what does not fit the contract', () => {
    const arrival = readArrival(`?fbclid=IwAR0abc_-xyz&utm_source=meta&utm_campaign=${adId}&utm_term=${'x'.repeat(101)}&other=1`, now)

    expect(arrival).toEqual({ fbclid: 'IwAR0abc_-xyz', utm: { source: 'meta', campaign: adId }, landedAt: now.toISOString() })
    expect(readArrival('?fbclid=bad%20id!', now)).toBeNull()
    expect(readArrival('?fbclid=' + 'a'.repeat(501), now)).toBeNull()
    expect(readArrival('?item=1&utm_source=', now)).toBeNull()
    expect(readArrival('', now)).toBeNull()
  })

  it('reads the address once and takes fbclid and utm_* off it, leaving the item and the hash', () => {
    window.history.replaceState({ position: 3 }, '', `/monte?item=${ids.item}&fbclid=IwAR0abc&utm_source=meta&utm_campaign=${adId}#topo`)

    const arrival = takeArrival(window, now)

    expect(arrival).toMatchObject({ fbclid: 'IwAR0abc', utm: { source: 'meta', campaign: adId } })
    expect(window.location.pathname + window.location.search + window.location.hash).toBe(`/monte?item=${ids.item}#topo`)
    expect(window.history.state).toEqual({ position: 3 })
  })

  it('cleans an address whose values were all invalid, and leaves a clean one alone', () => {
    window.history.replaceState(null, '', '/?fbclid=bad!&utm_source=')
    expect(takeArrival(window, now)).toBeNull()
    expect(window.location.search).toBe('')

    const replace = vi.spyOn(window.history, 'replaceState')
    window.history.replaceState(null, '', '/?item=1')
    replace.mockClear()
    expect(takeArrival(window, now)).toBeNull()
    expect(replace).not.toHaveBeenCalled()
    replace.mockRestore()
  })
})

describe('the remembered answer', () => {
  const store = () => createMeasurementStorage('altarpm')

  it('is none until the visitor answers, and nothing is written meanwhile', () => {
    expect(store().readAnswer(now)).toBeNull()
    expect(localStorage.length).toBe(0)
  })

  it.each(['accepted', 'refused'] as const)('remembers %s for 6 months, then asks again', (answer) => {
    store().writeAnswer(answer, now)

    expect(store().readAnswer(now)).toBe(answer)
    const edge = new Date(now)
    edge.setMonth(edge.getMonth() + answerMonths)
    expect(store().readAnswer(new Date(edge.getTime() - 1000))).toBe(answer)
    expect(store().readAnswer(edge)).toBeNull()
    expect(localStorage.getItem(answerKey)).toBeNull()
  })

  it('asks again for a new version of the text, and for a record it cannot read', () => {
    localStorage.setItem(answerKey, JSON.stringify({ answer: 'accepted', version: noticeVersion + 1, answeredAt: now.toISOString() }))
    expect(store().readAnswer(now)).toBeNull()

    localStorage.setItem(answerKey, 'not json')
    expect(store().readAnswer(now)).toBeNull()
    localStorage.setItem(answerKey, JSON.stringify({ answer: 'maybe', version: noticeVersion, answeredAt: now.toISOString() }))
    expect(store().readAnswer(now)).toBeNull()
  })

  it('keeps the arrival for 7 days, and erases an older or damaged one', () => {
    store().writeArrival(fromAd(daysAgo(6)))
    expect(store().readArrival(now)).toMatchObject({ fbclid: 'IwAR0abc_-xyz' })

    store().writeArrival(fromAd(daysAgo(8)))
    expect(store().readArrival(now)).toBeNull()
    expect(localStorage.getItem(arrivalKey)).toBeNull()

    localStorage.setItem(arrivalKey, JSON.stringify({ fbclid: 'bad id', landedAt: now.toISOString() }))
    expect(store().readArrival(now)).toBeNull()
    expect(localStorage.getItem(arrivalKey)).toBeNull()
  })
})

describe('the measurement store', () => {
  function open(captured: Arrival | null = null) {
    setActivePinia(createPinia())
    const measurement = useMeasurementStore()
    measurement.open('altarpm', captured)
    return measurement
  }

  it('keeps the arrival in memory only, until the visitor says "Aceitar"', () => {
    const measurement = open(fromAd())

    expect(measurement.asking).toBe(true)
    expect(measurement.arrival).not.toBeNull()
    expect(localStorage.length).toBe(0)
    expect(measurement.forOrder()).toBeUndefined()

    measurement.accept()

    expect(JSON.parse(localStorage.getItem(answerKey) ?? 'null')).toMatchObject({ answer: 'accepted', version: noticeVersion })
    expect(JSON.parse(localStorage.getItem(arrivalKey) ?? 'null')).toMatchObject({ fbclid: 'IwAR0abc_-xyz', utm: { campaign: adId } })
    expect(measurement.forOrder()).toMatchObject({ consent: true, fbclid: 'IwAR0abc_-xyz', utm: { campaign: adId } })
  })

  it('drops the arrival at "Recusar", and sends nothing', () => {
    const measurement = open(fromAd())

    measurement.refuse()

    expect(measurement.arrival).toBeNull()
    expect(localStorage.getItem(arrivalKey)).toBeNull()
    expect(JSON.parse(localStorage.getItem(answerKey) ?? 'null')).toMatchObject({ answer: 'refused' })
    expect(measurement.forOrder()).toBeUndefined()
  })

  it('erases a kept arrival when "Recusar" comes after "Aceitar"', () => {
    const measurement = open(fromAd())
    measurement.accept()

    measurement.change()
    measurement.refuse()

    expect(localStorage.getItem(arrivalKey)).toBeNull()
    expect(measurement.forOrder()).toBeUndefined()
  })

  it('keeps a later arrival, replacing the older one, once the page says the store measures, and not before', () => {
    createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    createMeasurementStorage('altarpm').writeArrival({ fbclid: 'OLD', landedAt: daysAgo(2).toISOString() })

    const measurement = open(fromAd())

    expect(JSON.parse(localStorage.getItem(arrivalKey) ?? 'null')).toMatchObject({ fbclid: 'OLD' })
    expect(measurement.forOrder()).toMatchObject({ consent: true, fbclid: 'IwAR0abc_-xyz' })
    measurement.keepArrival()
    expect(JSON.parse(localStorage.getItem(arrivalKey) ?? 'null')).toMatchObject({ fbclid: 'IwAR0abc_-xyz' })
  })

  it('writes nothing for a remembered "Aceitar" on a store that does not measure, and keeps no arrival for "Recusar" or no answer', async () => {
    createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    serveStore(server, { page: storePage() })
    await openStore('/', undefined, fromAd())
    expect(localStorage.getItem(arrivalKey)).toBeNull()

    setActivePinia(createPinia())
    const none = useMeasurementStore()
    localStorage.clear()
    none.open('altarpm', fromAd())
    none.keepArrival()
    expect(localStorage.length).toBe(0)
  })

  it('keeps the arrival of a remembered "Aceitar" when the store page measures', async () => {
    createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    serveStore(server, { page: measuring() })
    await openStore('/', undefined, fromAd())

    await waitFor(() => expect(JSON.parse(localStorage.getItem(arrivalKey) ?? 'null')).toMatchObject({ fbclid: 'IwAR0abc_-xyz' }))
  })

  it('reads the kept arrival when the page opens with none, and sends only "consent" when there is none', () => {
    createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    createMeasurementStorage('altarpm').writeArrival({ utm: { campaign: adId }, landedAt: daysAgo(3).toISOString() })
    expect(open().forOrder()).toEqual({ consent: true, utm: { campaign: adId }, landedAt: daysAgo(3).toISOString() })

    localStorage.removeItem(arrivalKey)
    expect(open().forOrder()).toEqual({ consent: true })
  })

  it('drops an arrival older than 7 days when the order goes', () => {
    createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    const measurement = open(arrivalFrom('IwAR0abc', undefined, daysAgo(8)))

    expect(measurement.forOrder()).toEqual({ consent: true })
    expect(localStorage.getItem(arrivalKey)).toBeNull()
  })

  it('does not use a refused answer\'s arrival, and drops a stale arrival when the answer ran out', () => {
    createMeasurementStorage('altarpm').writeAnswer('refused', new Date())
    expect(open(fromAd()).arrival).toBeNull()
    expect(localStorage.getItem(arrivalKey)).toBeNull()

    localStorage.clear()
    createMeasurementStorage('altarpm').writeArrival(fromAd())
    const expired = open()
    expect(expired.asking).toBe(true)
    expect(localStorage.getItem(arrivalKey)).toBeNull()
  })

  it('says "Preferência salva." for a few seconds after an answer', () => {
    vi.useFakeTimers()
    const measurement = open()

    measurement.refuse()
    expect(measurement.saved).toBe(true)
    vi.advanceTimersByTime(savedShownMs)
    expect(measurement.saved).toBe(false)
  })
})

describe('the notice on the store page', () => {
  it('is not asked on a store that does not measure its ads', async () => {
    serveStore(server, { page: storePage() })
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).not.toContain('Medição dos anúncios')
    expect(wrapper.text()).not.toContain('Preferências de privacidade')
    expect(localStorage.length).toBe(0)
  })

  it('opens on the store\'s pages with the words of the design document, Recusar first and both buttons alike', async () => {
    serveStore(server, { page: measuring() })
    const { wrapper } = await openStore('/')

    const bar = wrapper.get('section[aria-labelledby="consent-title"]')
    expect(bar.get('h2').text()).toBe('Medição dos anúncios')
    expect(say(bar)).toContain('Usamos dados da sua visita e do seu pedido para medir os anúncios desta loja no Facebook e no Instagram.')
    expect(say(bar)).toContain('Só enviamos à Meta se você aceitar: o valor do pedido, o seu e-mail e telefone em código e de qual anúncio você veio.')
    expect(say(bar)).toContain('Nunca o seu CPF ou CNPJ, o seu endereço ou os itens do pedido.')
    expect(link(bar as never, 'Saiba mais').attributes('href')).toBe('/privacidade#medicao')
    const buttons = bar.findAll('button')
    expect(buttons.map((found) => found.text())).toEqual(['Recusar', 'Aceitar'])
    expect(buttons[0]?.classes()).toEqual(buttons[1]?.classes())
    expect(localStorage.length).toBe(0)
  })

  it('does not block the page: the client still browses and orders with no answer', async () => {
    serveStore(server, { page: measuring() })
    const { wrapper } = await openStore('/')

    expect(wrapper.find('[inert]').exists()).toBe(false)
    expect(wrapper.find('[aria-modal="true"]').exists()).toBe(false)
    expect(wrapper.find('section[aria-labelledby="consent-title"]').exists()).toBe(true)
    await link(wrapper, 'Falar com a loja').trigger('click')
    expect(wrapper.text()).toContain('Kits prontos')
  })

  it.each(['/privacidade', '/p/tok_abc123', '/pedido-feito', '/entrar', '/minhas-encomendas'])('does not open by itself on %s', async (path) => {
    serveStore(server, { page: measuring() })
    server.use(
      http.get('*/api/v1/store/privacy', () => HttpResponse.json(privacy)),
      http.get('*/api/v1/store/track/:token', () => HttpResponse.json({}, { status: 404 })),
      http.get('*/api/v1/me/orders', () => HttpResponse.json({ items: [] })),
      http.post('*/auth/client/refresh', () => HttpResponse.json({}, { status: 401 })),
    )
    placedOrderKept(placedOrder())
    const { wrapper } = await openStore(path)

    expect(wrapper.find('section[aria-labelledby="consent-title"]').exists()).toBe(false)
  })

  it('remembers "Aceitar" with the arrival, says "Preferência salva." and closes', async () => {
    serveStore(server, { page: measuring() })
    const { wrapper } = await openStore('/', undefined, fromAd())
    expect(localStorage.length).toBe(0)

    await button(wrapper, 'Aceitar').trigger('click')

    expect(say(wrapper)).toContain('Preferência salva.')
    // The answered button is gone with the text: focus moves on to "Fechar", so a keyboard keeps its place.
    await waitFor(() => expect(document.activeElement?.textContent?.trim()).toBe('Fechar'))
    expect(JSON.parse(localStorage.getItem(answerKey) ?? 'null')).toMatchObject({ answer: 'accepted' })
    expect(JSON.parse(localStorage.getItem(arrivalKey) ?? 'null')).toMatchObject({ fbclid: 'IwAR0abc_-xyz' })
    await button(wrapper, 'Fechar').trigger('click')
    expect(wrapper.find('section[aria-labelledby="consent-title"]').exists()).toBe(false)
  })

  it('does not ask again after an answer, and "Preferências de privacidade" changes it', async () => {
    serveStore(server, { page: measuring() })
    const first = await openStore('/')
    await button(first.wrapper, 'Recusar').trigger('click')
    first.wrapper.unmount()

    const { wrapper } = await openStore('/')
    expect(wrapper.find('section[aria-labelledby="consent-title"]').exists()).toBe(false)

    await button(wrapper, 'Preferências de privacidade').trigger('click')
    const bar = wrapper.get('section[aria-labelledby="consent-title"]')
    expect(say(bar)).toContain('Você recusou a medição dos anúncios.')
    expect(bar.findAll('button').map((found) => found.text())).toEqual(['Recusar', 'Aceitar', 'Fechar'])

    await button(wrapper, 'Aceitar').trigger('click')
    expect(JSON.parse(localStorage.getItem(answerKey) ?? 'null')).toMatchObject({ answer: 'accepted' })
    await button(wrapper, 'Fechar').trigger('click')
    await button(wrapper, 'Preferências de privacidade').trigger('click')
    expect(say(wrapper)).toContain('Você aceitou a medição dos anúncios.')
  })

  it('erases the kept arrival at "Recusar"', async () => {
    createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    createMeasurementStorage('altarpm').writeArrival(fromAd())
    serveStore(server, { page: measuring() })
    const { wrapper } = await openStore('/')

    await button(wrapper, 'Preferências de privacidade').trigger('click')
    await button(wrapper, 'Recusar').trigger('click')

    expect(localStorage.getItem(arrivalKey)).toBeNull()
    expect(JSON.parse(localStorage.getItem(answerKey) ?? 'null')).toMatchObject({ answer: 'refused' })
  })

  it('asks again when the remembered answer is older than 6 months', async () => {
    const old = new Date()
    old.setMonth(old.getMonth() - answerMonths - 1)
    localStorage.setItem(answerKey, JSON.stringify({ answer: 'accepted', version: noticeVersion, answeredAt: old.toISOString() }))
    serveStore(server, { page: measuring() })

    const { wrapper } = await openStore('/')

    expect(wrapper.find('section[aria-labelledby="consent-title"]').exists()).toBe(true)
  })

  it('asks again when the text of the notice has a new version', async () => {
    localStorage.setItem(answerKey, JSON.stringify({ answer: 'accepted', version: noticeVersion - 1, answeredAt: new Date().toISOString() }))
    serveStore(server, { page: measuring() })

    const { wrapper } = await openStore('/')

    expect(wrapper.find('section[aria-labelledby="consent-title"]').exists()).toBe(true)
    expect(localStorage.getItem(answerKey)).toBeNull()
  })

  it('shows the foot links on every style, with the owner\'s footer or without it', async () => {
    const styles = [undefined, 'motos_cruiser_1', 'motos_cruiser_2', 'motos_sport'] as const
    const footer = { brand: true, about: 'Oficina de motos.', social: [] }
    for (const presentationKey of styles) {
      for (const withFooter of [true, false]) {
        serveStore(server, { page: storePage({ presentationKey, hero: presentationKey === undefined ? undefined : { cta: 'kits' }, privacyNotice: true, measuresAds: true, ...(withFooter ? { footer } : {}) }) })
        const { wrapper } = await openStore('/')

        expect(link(wrapper, 'Privacidade').attributes('href'), `${presentationKey ?? 'padrao'} ${withFooter ? 'with' : 'without'} footer`).toBe('/privacidade')
        expect(button(wrapper, 'Preferências de privacidade').exists()).toBe(true)
        wrapper.unmount()
      }
    }
  })

  it('links "Privacidade" without "Preferências" on a store that does not measure, and shows neither without the notice', async () => {
    serveStore(server, { page: storePage({ privacyNotice: true }) })
    const only = await openStore('/')
    expect(link(only.wrapper, 'Privacidade').attributes('href')).toBe('/privacidade')
    expect(only.wrapper.text()).not.toContain('Preferências de privacidade')
    only.wrapper.unmount()

    serveStore(server, { page: storePage() })
    const none = await openStore('/')
    expect(none.wrapper.text()).not.toContain('Privacidade')
  })

  it('opens the notice from "Privacidade" without leaving the app', async () => {
    serveStore(server, { page: measuring() })
    server.use(http.get('*/api/v1/store/privacy', () => HttpResponse.json(privacy)))
    const { wrapper, router } = await openStore('/')

    await link(wrapper, 'Privacidade').trigger('click')
    await settle()

    expect(router.currentRoute.value.path).toBe('/privacidade')
  })
})

describe('Fazer pedido', () => {
  function serveOrders(): Seen[] {
    const seen: Seen[] = []
    server.use(
      http.post('*/api/v1/store/orders', async ({ request }) => {
        seen.push({ url: new URL(request.url), body: await request.json(), key: request.headers.get('Idempotency-Key') })
        return HttpResponse.json(placedOrder(), { status: 201 })
      }),
    )
    return seen
  }

  async function place(page = measuring(), arrival: Arrival | null = null, before: () => void = () => undefined) {
    sessionStorage.setItem('encomendo:store:altarpm:cart', JSON.stringify({ entries: [{ name: 'Espelho retrovisor', line: { itemId: ids.item, quantity: 1 } }], handover: 'pickup', seen: null }))
    before()
    serveStore(server, { page, quote: quoteOf({ total: money(8000), deposit: money(4000) }) })
    const seen = serveOrders()
    const { wrapper, router } = await openStore('/finalizar', undefined, arrival)
    await waitFor(() => expect(say(wrapper)).toContain('Sinal para confirmar'))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')
    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))
    return seen
  }

  const bodyOf = (seen: Seen[]) => seen[0]?.body as { measurement?: unknown }

  it('sends the consent and the arrival once the client said "Aceitar"', async () => {
    const landed = fromAd()
    const seen = await place(measuring(), landed, () => {
      createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    })

    expect(bodyOf(seen).measurement).toEqual({ consent: true, fbclid: 'IwAR0abc_-xyz', utm: { source: 'meta', medium: 'paid', campaign: adId }, landedAt: landed.landedAt })
  })

  it('sends only the consent when the accepting client came from no ad', async () => {
    const seen = await place(measuring(), null, () => {
      createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    })

    expect(bodyOf(seen).measurement).toEqual({ consent: true })
  })

  it('sends nothing about the measuring after "Recusar"', async () => {
    const seen = await place(measuring(), fromAd(), () => {
      createMeasurementStorage('altarpm').writeAnswer('refused', new Date())
    })

    expect(bodyOf(seen)).not.toHaveProperty('measurement')
  })

  it('sends nothing with no answer: no answer counts as "Recusar"', async () => {
    const seen = await place(measuring(), fromAd())

    expect(bodyOf(seen)).not.toHaveProperty('measurement')
    expect(localStorage.length).toBe(0)
  })

  it('sends nothing on a store that does not measure, whatever the browser remembers', async () => {
    const seen = await place(storePage(), fromAd(), () => {
      createMeasurementStorage('altarpm').writeAnswer('accepted', new Date())
    })

    expect(bodyOf(seen)).not.toHaveProperty('measurement')
  })
})

describe('an item\'s ad on a store with the "Serve em" question', () => {
  const asking = () => storePage({ filter, measuresAds: true, privacyNotice: true })
  const path = `/monte?item=${ids.item}`

  it('goes to the question with ?item= kept, keeps the arrival, and opens Monte o seu with the item once answered', async () => {
    serveStore(server, { page: asking() })
    const { wrapper, router } = await openStore(path, undefined, fromAd())

    expect(router.currentRoute.value.fullPath).toBe(`/?item=${ids.item}`)
    expect(wrapper.text()).toContain('Qual a sua moto?')
    expect(useMeasurementStore().arrival).toMatchObject({ fbclid: 'IwAR0abc_-xyz' })

    await button(wrapper, 'CG 160').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.fullPath).toBe(path))
    await waitFor(() => expect(wrapper.find('[role="dialog"]').exists()).toBe(true))
    expect(wrapper.get('[role="dialog"] h2').text()).toBe('Espelho retrovisor')
    expect(useMeasurementStore().arrival).toMatchObject({ fbclid: 'IwAR0abc_-xyz' })

    await button(wrapper, 'Aceitar').trigger('click')
    expect(JSON.parse(localStorage.getItem(arrivalKey) ?? 'null')).toMatchObject({ utm: { campaign: adId } })
  })

  it('opens Monte o seu without the item when the answer does not serve it', async () => {
    serveStore(server, { page: asking() })
    server.use(
      http.get('*/api/v1/store/catalog', ({ request }) =>
        HttpResponse.json(new URL(request.url).searchParams.get('fits') === null ? storeCatalog() : storeCatalog({ items: [looseItem({ id: ids.itemWithOption, name: 'Capa de banco' })] })),
      ),
    )
    const { wrapper, router } = await openStore(path)

    await button(wrapper, 'XRE 300').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.fullPath).toBe('/monte'))
    await settle()

    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('opens the item after "Ver tudo", which serves every item', async () => {
    serveStore(server, { page: asking() })
    const { wrapper, router } = await openStore(path)

    await wrapper.findAll('button').find((found) => found.text() === 'Ver tudo')?.trigger('click')
    await waitFor(() => expect(router.currentRoute.value.fullPath).toBe(path))
  })

  it('goes straight on when the answer is already remembered for the visit', async () => {
    sessionStorage.setItem('encomendo:store:altarpm:fits', JSON.stringify({ value: ids.cg }))
    serveStore(server, { page: asking() })
    const { wrapper, router } = await openStore(path)

    expect(router.currentRoute.value.fullPath).toBe(path)
    await waitFor(() => expect(wrapper.find('[role="dialog"]').exists()).toBe(true))
  })

  it('leaves a home visit with no item where it is', async () => {
    serveStore(server, { page: asking() })
    const { wrapper, router } = await openStore('/')

    await button(wrapper, 'CG 160').trigger('click')
    await settle()

    expect(router.currentRoute.value.path).toBe('/')
  })
})
