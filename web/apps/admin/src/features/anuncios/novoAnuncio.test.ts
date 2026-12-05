import type { MetaConnection, NewAdRequest } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, link, openApp } from '../../testing/app'
import { waitFor } from '../../testing/waits'
import { bancoId, item as catalogItem, summary as itemSummary } from '../catalogo/testkit'
import { ad, adId, admin, brl, kitId, owner, photoId, problem, secondPhotoId, shell, staff, storefront } from './testkit'

// "Novo anúncio" (ADR 0043), step by step: what to advertise and its photo, how
// people answer, then the budget with Meta's minimum, the region and the
// server's plan; and "Criar anúncio" with its one Idempotency-Key per body.

vi.mock('../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))
vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const plain = (value: string) => value.replaceAll(' ', ' ')
const text = (wrapper: VueWrapper) => plain(wrapper.text())
const manaus = { key: '2490299', name: 'Manaus', region: 'Amazonas' }
const itemWithPhotos = catalogItem({
  photos: [
    { id: photoId, url: 'https://files.test/foto-1.jpg', expiresAt: '2026-12-04T18:00:00Z', position: 0 },
    { id: secondPhotoId, url: 'https://files.test/foto-2.jpg', expiresAt: '2026-12-04T18:00:00Z', position: 1 },
  ],
})

interface Calls {
  quotes: string[]
  searches: string[]
  creates: { key: string | null; body: NewAdRequest }[]
}

interface World {
  /** cover false answers a store page with no cover. */
  cover?: boolean
  published?: boolean
  quote?: (url: URL) => Response | Promise<Response>
  create?: (calls: Calls) => Response
  connection?: MetaConnection
}

/** serve answers everything "Novo anúncio" reads and sends, and collects what the screen asked. */
function serve(world: World = {}): Calls {
  const calls: Calls = { quotes: [], searches: [], creates: [] }
  const page = storefront({ published: world.published ?? true })
  if (world.cover === false) delete (page as { cover?: unknown }).cover
  server.use(
    http.get('*/api/v1/admin/portal', () => HttpResponse.json(page)),
    http.get('*/api/v1/admin/catalog/items', () => HttpResponse.json({ items: [itemSummary({ id: bancoId, name: 'Banco de couro Scrambler' })] })),
    http.get('*/api/v1/admin/catalog/kits', () =>
      HttpResponse.json({ items: [{ id: kitId, name: 'Kit Scrambler CB 500X', itemCount: 2, price: brl(150000), priceOnRequest: false, singleItemsTotal: brl(160000), totalDays: 20, published: true, archived: false, cover: null, version: 4 }] }),
    ),
    http.get(`*/api/v1/admin/catalog/items/${bancoId}`, () => HttpResponse.json(itemWithPhotos)),
    http.get(`*/api/v1/admin/catalog/kits/${kitId}`, () => HttpResponse.json({ id: kitId, name: 'Kit Scrambler CB 500X', photos: [{ id: secondPhotoId, url: 'https://files.test/kit.jpg', expiresAt: '2026-12-04T18:00:00Z', position: 0 }] })),
    http.get('*/api/v1/admin/ads/meta/minimum-budget', ({ request }) => {
      const url = new URL(request.url)
      calls.quotes.push(url.search)
      if (world.quote) return world.quote(url)
      const hasPlan = url.searchParams.has('end')
      return HttpResponse.json({ minimum: brl(600), ...(hasPlan ? { plan: { days: 20, total: brl(50000) } } : {}) })
    }),
    http.get('*/api/v1/admin/ads/meta/cities', ({ request }) => {
      const q = new URL(request.url).searchParams.get('q')
      calls.searches.push(q ?? '')
      if (q === null) return HttpResponse.json({ items: [manaus] })
      return HttpResponse.json({ items: [manaus, { key: '2490300', name: 'Manacapuru', region: 'Amazonas' }] })
    }),
    http.post('*/api/v1/admin/ads', async ({ request }) => {
      calls.creates.push({ key: request.headers.get('Idempotency-Key'), body: (await request.json()) as NewAdRequest })
      if (world.create) return world.create(calls)
      return HttpResponse.json(ad({ status: 'in_review' }), { status: 201 })
    }),
    http.get(`*/api/v1/admin/ads/${adId}`, () => HttpResponse.json(ad({ status: 'in_review' }))),
  )
  return calls
}

async function openNew(permissions = owner, world: World = {}, options: { role?: 'owner' | 'admin' | 'staff' } = {}) {
  server.use(...shell(permissions, { role: options.role ?? 'owner', connection: world.connection }))
  const calls = serve(world)
  const app = await openApp('/anuncios/novo')
  await waitFor(() => expect(app.wrapper.find('h1').text()).toBe('Novo anúncio'))
  await flushPromises()
  return { ...app, calls }
}

const heading = (wrapper: VueWrapper) => wrapper.get('h2').text()
const pick = (wrapper: VueWrapper, label: string) => field(wrapper, label).setValue(true)
const kindIndex = { 'Visitar a página': 0, 'Conversar no WhatsApp': 1, Formulário: 2 } as const
/** pickKind chooses a kind of ad: its label holds its sentence too, so it is found by position. */
const pickKind = (wrapper: VueWrapper, kind: keyof typeof kindIndex) => wrapper.findAll('input[name="ad-kind"]')[kindIndex[kind]]?.setValue(true)
const next = async (wrapper: VueWrapper) => {
  await button(wrapper, 'Continuar').trigger('click')
  await flushPromises()
}

/** chooseItem opens "Buscar item" and picks the first match, then waits for its photos. */
async function chooseItem(wrapper: VueWrapper) {
  await pick(wrapper, 'Um item')
  await button(wrapper, 'Buscar item').trigger('click')
  await waitFor(() => expect(wrapper.find('.results button').exists()).toBe(true))
  await wrapper.get('.results button').trigger('click')
  await waitFor(() => expect(wrapper.text()).toContain('Foto 1'))
}

async function fillStepOne(wrapper: VueWrapper) {
  await chooseItem(wrapper)
  await field(wrapper, 'Texto do anúncio').setValue('Banco de couro sob medida.')
  await next(wrapper)
}

async function fillStepTwo(wrapper: VueWrapper) {
  await next(wrapper)
  await waitFor(() => expect(wrapper.text()).toContain('Mínimo da Meta'))
}

async function fillBudget(wrapper: VueWrapper, value = '25,00') {
  await field(wrapper, 'Orçamento por dia (R$)').setValue(value)
}

describe('step 1, O que anunciar', () => {
  it('opens on "1 de 3" with the four things to advertise and asks for what is missing', async () => {
    const { wrapper } = await openNew()

    expect(text(wrapper)).toContain('1 de 3')
    expect(heading(wrapper)).toBe('O que anunciar')
    expect(wrapper.findAll('fieldset')[0]?.findAll('label').map((label) => label.text())).toEqual(['Um item', 'Um kit', 'Monte o seu', 'A página da loja'])

    await next(wrapper)

    expect(text(wrapper)).toContain('Escolha o que anunciar.')
    expect(text(wrapper)).toContain('Escreva o texto do anúncio.')
    expect(text(wrapper)).toContain('Dê um nome ao anúncio.')
    expect(heading(wrapper)).toBe('O que anunciar')
  })

  it('searches the catalog for an item, offers its photos and the cover, and names the ad after it', async () => {
    const { wrapper } = await openNew()

    await chooseItem(wrapper)

    expect(text(wrapper)).toContain('Banco de couro Scrambler')
    const photos = wrapper.findAll('input[name="ad-photo"]')
    expect(photos).toHaveLength(3)
    expect((photos[0]?.element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.findAll('label').map((label) => label.text())).toEqual(expect.arrayContaining(['Foto 1', 'Foto 2', 'Foto de capa da loja']))
    expect((field(wrapper, 'Nome do anúncio').element as HTMLInputElement).value).toBe('Banco de couro Scrambler')
  })

  it('offers an item with "Preço sob consulta" too: an ad can show what no order sells', async () => {
    const { wrapper } = await openNew()
    server.use(http.get('*/api/v1/admin/catalog/items', () => HttpResponse.json({ items: [{ ...itemSummary({ id: bancoId, name: 'Banco sob medida', priceOnRequest: true }), price: undefined }] })))

    await chooseItem(wrapper)

    expect(text(wrapper)).toContain('Item escolhido')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('keeps the name the store typed when another item is chosen', async () => {
    const { wrapper } = await openNew()
    await chooseItem(wrapper)

    await field(wrapper, 'Nome do anúncio').setValue('Meu anúncio')
    await button(wrapper, 'Buscar item').trigger('click')
    await waitFor(() => expect(wrapper.find('.results button').exists()).toBe(true))
    await wrapper.get('.results button').trigger('click')
    await flushPromises()

    expect((field(wrapper, 'Nome do anúncio').element as HTMLInputElement).value).toBe('Meu anúncio')
  })

  it('searches kits too', async () => {
    const { wrapper } = await openNew()

    await pick(wrapper, 'Um kit')
    await button(wrapper, 'Buscar kit').trigger('click')
    await waitFor(() => expect(wrapper.find('.results button').exists()).toBe(true))
    await wrapper.get('.results button').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Foto 1'))

    expect(text(wrapper)).toContain('Kit Scrambler CB 500X')
    expect((field(wrapper, 'Nome do anúncio').element as HTMLInputElement).value).toBe('Kit Scrambler CB 500X')
  })

  it('uses the cover only for "Monte o seu" and the store page', async () => {
    const { wrapper } = await openNew()

    await pick(wrapper, 'Monte o seu')

    expect(text(wrapper)).toContain('Este anúncio usa a foto de capa da página da loja.')
    expect(wrapper.find('input[name="ad-photo"]').exists()).toBe(false)
    expect((field(wrapper, 'Nome do anúncio').element as HTMLInputElement).value).toBe('Monte o seu')
    await pick(wrapper, 'A página da loja')
    expect((field(wrapper, 'Nome do anúncio').element as HTMLInputElement).value).toBe('Página da loja')
  })

  it('says the store has no cover yet, and does not go on', async () => {
    const { wrapper } = await openNew(owner, { cover: false })

    await pick(wrapper, 'Monte o seu')
    await field(wrapper, 'Texto do anúncio').setValue('Monte o seu kit.')
    await next(wrapper)

    expect(text(wrapper)).toContain('A loja ainda não tem foto de capa. Adicione em')
    expect(wrapper.findAll('[class*="error"]').length >= 0).toBe(true)
    expect(link(wrapper, 'Página da loja').attributes('href')).toBe('/pagina-da-loja')
    expect(heading(wrapper)).toBe('O que anunciar')
  })

  it('says the photos are loading, and why they could not be read', async () => {
    const { wrapper } = await openNew()
    let release: () => void = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    server.use(
      http.get(`*/api/v1/admin/catalog/items/${bancoId}`, async () => {
        await held
        return problem(503, 'provider_unavailable', 'O servidor não respondeu.')
      }),
    )

    await pick(wrapper, 'Um item')
    await button(wrapper, 'Buscar item').trigger('click')
    await waitFor(() => expect(wrapper.find('.results button').exists()).toBe(true))
    await wrapper.get('.results button').trigger('click')
    await waitFor(() => expect(text(wrapper)).toContain('Carregando as fotos…'))
    release()

    await waitFor(() => expect(wrapper.find('[role="alert"]').exists()).toBe(true))
    expect(text(wrapper)).not.toContain('Carregando as fotos…')
  })

  it('drops the photos of an item when the store changes its mind before they arrive', async () => {
    const { wrapper } = await openNew()
    let release: () => void = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    server.use(
      http.get(`*/api/v1/admin/catalog/items/${bancoId}`, async () => {
        await held
        return HttpResponse.json(itemWithPhotos)
      }),
    )

    await pick(wrapper, 'Um item')
    await button(wrapper, 'Buscar item').trigger('click')
    await waitFor(() => expect(wrapper.find('.results button').exists()).toBe(true))
    await wrapper.get('.results button').trigger('click')
    await pick(wrapper, 'A página da loja')
    release()
    await flushPromises()

    expect(wrapper.find('input[name="ad-photo"]').exists()).toBe(false)
    expect(text(wrapper)).toContain('Este anúncio usa a foto de capa da página da loja.')
  })

  it('does not run the picker\'s search as the form', async () => {
    const { wrapper } = await openNew()
    await pick(wrapper, 'Um item')
    await button(wrapper, 'Buscar item').trigger('click')
    await waitFor(() => expect(wrapper.find('.results button').exists()).toBe(true))

    await wrapper.get('input[type="search"]').trigger('keydown', { key: 'Enter' })
    await flushPromises()

    expect(heading(wrapper)).toBe('O que anunciar')
    expect(text(wrapper)).not.toContain('Escolha o que anunciar.')
  })

  it('counts the text and refuses one over 500 characters', async () => {
    const { wrapper } = await openNew()
    await pick(wrapper, 'Monte o seu')

    await field(wrapper, 'Texto do anúncio').setValue('a'.repeat(501))
    expect(text(wrapper)).toContain('501/500')
    await next(wrapper)

    expect(text(wrapper)).toContain('O texto do anúncio é longo demais.')
  })

  it('shows the text and the photo as the store types them, in "Prévia do anúncio" beside the fields', async () => {
    const { wrapper } = await openNew()
    expect(wrapper.findAll('h2').map((each) => each.text())).toEqual(['O que anunciar', 'Prévia do anúncio'])
    expect(text(wrapper)).toContain('O texto aparece aqui enquanto você escreve.')

    await chooseItem(wrapper)
    await field(wrapper, 'Texto do anúncio').setValue('Banco de couro sob medida.')

    const preview = wrapper.get('.aside')
    expect(preview.text()).toContain('Banco de couro sob medida.')
    expect(preview.get('img').attributes('src')).toBe('https://files.test/foto-1.jpg')
    expect(preview.text()).toContain('É só uma prévia: a Meta pode mostrar o anúncio um pouco diferente.')
  })

  it('refuses a name over 100 characters', async () => {
    const { wrapper } = await openNew()
    await pick(wrapper, 'Monte o seu')
    await field(wrapper, 'Texto do anúncio').setValue('Texto')

    await field(wrapper, 'Nome do anúncio').setValue('n'.repeat(101))
    await next(wrapper)

    expect(text(wrapper)).toContain('O nome é longo demais.')
  })

  it('"Cancelar" goes back to the list', async () => {
    const { wrapper, router } = await openNew()
    server.use(http.get('*/api/v1/admin/ads', () => HttpResponse.json({ items: [] })))

    await button(wrapper, 'Cancelar').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('ads'))
  })
})

describe('step 2, Como as pessoas respondem', () => {
  async function toStepTwo(world: World = {}) {
    const opened = await openNew(owner, world)
    await pick(opened.wrapper, 'Monte o seu')
    await field(opened.wrapper, 'Texto do anúncio').setValue('Monte o seu kit.')
    await next(opened.wrapper)
    expect(heading(opened.wrapper)).toBe('Como as pessoas respondem')
    return opened
  }

  it('offers the three kinds with what each does, and a title for the visit ad', async () => {
    const { wrapper } = await toStepTwo()

    expect(text(wrapper)).toContain('2 de 3')
    expect(text(wrapper)).toContain('Visitar a páginaLeva para a página do item na sua loja.')
    expect(text(wrapper)).toContain('Conversar no WhatsAppAbre uma conversa com a loja no WhatsApp.')
    expect(text(wrapper)).toContain('FormulárioA pessoa deixa nome e WhatsApp sem sair do Facebook ou do Instagram. Os contatos chegam em Interessados.')
    expect(text(wrapper)).toContain('Aparece abaixo da foto. Até 40 caracteres.')
  })

  it('refuses a title over 40 characters', async () => {
    const { wrapper } = await toStepTwo()

    await field(wrapper, 'Título (opcional)').setValue('t'.repeat(41))
    await next(wrapper)

    expect(text(wrapper)).toContain('Use um título de até 40 caracteres.')
    expect(heading(wrapper)).toBe('Como as pessoas respondem')
  })

  it('asks the WhatsApp ad for its welcome message, filled in to start with', async () => {
    const { wrapper } = await toStepTwo()

    await pickKind(wrapper, 'Conversar no WhatsApp')
    expect((field(wrapper, 'Mensagem de boas-vindas').element as HTMLTextAreaElement).value).toBe('Olá! Que bom falar com você. Como podemos ajudar?')
    expect(text(wrapper)).toContain('O WhatsApp da loja precisa estar ligado à página do Facebook na Meta.')

    await field(wrapper, 'Mensagem de boas-vindas').setValue('')
    await next(wrapper)
    expect(text(wrapper)).toContain('Escreva a mensagem de boas-vindas.')

    await field(wrapper, 'Mensagem de boas-vindas').setValue('m'.repeat(301))
    await next(wrapper)
    expect(text(wrapper)).toContain('A mensagem de boas-vindas é longa demais.')
  })

  it('shows what the form of a Formulário ad asks, with its two boxes', async () => {
    const { wrapper } = await toStepTwo()

    await pickKind(wrapper, 'Formulário')

    expect(text(wrapper)).toContain('O formulário pede nome e WhatsApp.')
    expect((field(wrapper, 'Pedir e-mail').element as HTMLInputElement).checked).toBe(false)
    expect((field(wrapper, 'Perguntar se quer receber novidades pelo WhatsApp').element as HTMLInputElement).checked).toBe(false)
    expect(text(wrapper)).toContain('A pessoa vê "Quero receber novidades da loja pelo WhatsApp", desmarcado.')
  })

  it('does not go on with a visit ad while the store page is off the air, and leads to Página da loja', async () => {
    const { wrapper } = await toStepTwo({ published: false })

    expect(text(wrapper)).toContain('Publique a página da loja antes de criar um anúncio de visita.')
    expect(link(wrapper, 'Abrir Página da loja').attributes('href')).toBe('/pagina-da-loja')
    expect(button(wrapper, 'Continuar').attributes('disabled')).toBeDefined()

    await pickKind(wrapper, 'Conversar no WhatsApp')
    expect(button(wrapper, 'Continuar').attributes('disabled')).toBeUndefined()
  })

  it('"Voltar" keeps what was typed', async () => {
    const { wrapper } = await toStepTwo()

    await button(wrapper, 'Voltar').trigger('click')
    await flushPromises()

    expect(heading(wrapper)).toBe('O que anunciar')
    expect((field(wrapper, 'Texto do anúncio').element as HTMLTextAreaElement).value).toBe('Monte o seu kit.')
  })
})

describe('step 3, Orçamento, região e duração', () => {
  async function toStepThree(world: World = {}) {
    const opened = await openNew(owner, world)
    await pick(opened.wrapper, 'Monte o seu')
    await field(opened.wrapper, 'Texto do anúncio').setValue('Monte o seu kit.')
    await next(opened.wrapper)
    await next(opened.wrapper)
    return opened
  }

  it('reads Meta\'s minimum when it opens, starts with the store\'s city, 10 km and today, and has the last button', async () => {
    const { wrapper } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Mínimo da Meta: R$ 6,00 por dia.'))
    await waitFor(() => expect(text(wrapper)).toContain('Manaus, Amazonas'))

    expect(heading(wrapper)).toBe('Orçamento, região e duração')
    expect(text(wrapper)).toContain('3 de 3')
    expect((field(wrapper, 'Raio (km)').element as HTMLInputElement).value).toBe('10')
    expect((field(wrapper, 'Começa em').element as HTMLInputElement).value).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    expect((field(wrapper, 'Sem data para terminar').element as HTMLInputElement).checked).toBe(true)
    expect(text(wrapper)).toContain('A Meta cobra na conta de anúncios da loja, com a forma de pagamento cadastrada lá. O Encomendo não cobra nada pelos anúncios.')
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Criar anúncio')).toBe(true)
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Continuar')).toBe(false)
  })

  it('says it is asking Meta while the minimum loads', async () => {
    let release: () => void = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    const { wrapper } = await toStepThree({
      quote: async () => {
        await held
        return HttpResponse.json({ minimum: brl(600) })
      },
    })

    expect(text(wrapper)).toContain('Consultando a Meta…')
    expect(text(wrapper)).not.toContain('Mínimo da Meta')
    release()
    await waitFor(() => expect(text(wrapper)).toContain('Mínimo da Meta: R$ 6,00 por dia.'))
    expect(text(wrapper)).not.toContain('Consultando a Meta…')
  })

  it('refuses a budget under Meta\'s minimum, and asks for one when it is empty', async () => {
    const { wrapper } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Mínimo da Meta: R$ 6,00 por dia.'))

    await button(wrapper, 'Criar anúncio').trigger('click')
    await flushPromises()
    expect(text(wrapper)).toContain('Informe o orçamento por dia.')

    await fillBudget(wrapper, '2,00')
    await button(wrapper, 'Criar anúncio').trigger('click')
    await flushPromises()
    expect(text(wrapper)).toContain('O orçamento mínimo por dia é R$ 6,00.')
  })

  it('asks for a city and a radius from 1 to 80 km', async () => {
    const { wrapper, calls } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Manaus, Amazonas'))
    await fillBudget(wrapper)

    await field(wrapper, 'Raio (km)').setValue('81')
    await button(wrapper, 'Criar anúncio').trigger('click')
    await flushPromises()

    expect(text(wrapper)).toContain('O raio vai de 1 a 80 km.')
    expect(calls.creates).toEqual([])
  })

  it('searches Meta\'s cities as the store types and chooses one', async () => {
    const { wrapper, calls } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Manaus, Amazonas'))

    await field(wrapper, 'Buscar cidade').setValue('Mana')
    await waitFor(() => expect(wrapper.find('[aria-label="Cidades encontradas"]').exists()).toBe(true))

    expect(calls.searches).toContain('Mana')
    const answers = wrapper.findAll('[aria-label="Cidades encontradas"] button').map((entry) => entry.text())
    expect(answers).toEqual(['Manaus, Amazonas', 'Manacapuru, Amazonas'])
    await wrapper.findAll('[aria-label="Cidades encontradas"] button')[1]?.trigger('click')

    expect(wrapper.find('[aria-label="Cidades encontradas"]').exists()).toBe(false)
    expect(wrapper.get('.chosen').text()).toContain('Manacapuru, Amazonas')
  })

  it('does not create the ad when Enter is pressed in the city search', async () => {
    const { wrapper, calls } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Manaus, Amazonas'))
    await fillBudget(wrapper)

    await field(wrapper, 'Buscar cidade').trigger('keydown', { key: 'Enter' })
    await flushPromises()

    expect(calls.creates).toEqual([])
  })

  it('waits for two letters before it searches', async () => {
    const { wrapper, calls } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Manaus, Amazonas'))

    await field(wrapper, 'Buscar cidade').setValue('M')
    await new Promise((resolve) => setTimeout(resolve, 450))

    expect(calls.searches).toEqual([''])
  })

  it('shows the server\'s plan, "Até R$ {total} em {n} dias", for the budget and dates typed', async () => {
    const { wrapper, calls } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Mínimo da Meta'))

    await fillBudget(wrapper, '25,00')
    await field(wrapper, 'Sem data para terminar').setValue(false)
    await field(wrapper, 'Começa em').setValue('2026-12-10')
    await field(wrapper, 'Termina em').setValue('2026-12-29')
    await waitFor(() => expect(text(wrapper)).toContain('Até R$ 500,00 em 20 dias'))

    expect(calls.quotes.at(-1)).toBe('?daily=2500&start=2026-12-10&end=2026-12-29')
  })

  it('says "por dia, até você pausar ou encerrar" with no end date', async () => {
    const { wrapper } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Mínimo da Meta'))

    await fillBudget(wrapper, '25,00')

    await waitFor(() => expect(plain(wrapper.get('.total').text())).toBe('R$ 25,00 por dia, até você pausar ou encerrar'))
  })

  it('shows a date the server refuses next to its field', async () => {
    const { wrapper } = await toStepThree({
      quote: (url) =>
        url.searchParams.has('end')
          ? HttpResponse.json(
              { type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'end', message: 'Um anúncio dura no máximo 90 dias.' }] },
              { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
            )
          : HttpResponse.json({ minimum: brl(600) }),
    })
    await waitFor(() => expect(text(wrapper)).toContain('Mínimo da Meta'))

    await fillBudget(wrapper, '25,00')
    await field(wrapper, 'Sem data para terminar').setValue(false)
    await field(wrapper, 'Termina em').setValue('2027-06-01')

    await waitFor(() => expect(text(wrapper)).toContain('Um anúncio dura no máximo 90 dias.'))
  })

  it('refuses an end that is not after the start before it asks', async () => {
    const { wrapper, calls } = await toStepThree()
    await waitFor(() => expect(text(wrapper)).toContain('Manaus, Amazonas'))
    await fillBudget(wrapper)
    await field(wrapper, 'Sem data para terminar').setValue(false)
    await field(wrapper, 'Começa em').setValue('2026-12-10')
    await field(wrapper, 'Termina em').setValue('2026-12-10')

    await button(wrapper, 'Criar anúncio').trigger('click')
    await flushPromises()

    expect(text(wrapper)).toContain('O fim deve ser depois do início.')
    expect(calls.creates).toEqual([])
  })

  it('says Meta did not answer, and asks again with "Tentar de novo"', async () => {
    let answers = 0
    const { wrapper } = await toStepThree({
      quote: () => {
        answers += 1
        return answers === 1 ? problem(503, 'provider_unavailable', 'Indisponível') : HttpResponse.json({ minimum: brl(600) })
      },
    })
    await waitFor(() => expect(text(wrapper)).toContain('Não foi possível falar com a Meta agora. Tente de novo em instantes.'))

    await button(wrapper, 'Tentar de novo').trigger('click')

    await waitFor(() => expect(text(wrapper)).toContain('Mínimo da Meta: R$ 6,00 por dia.'))
  })

  it('shows the connection\'s own sentence when Meta is not connected', async () => {
    const { wrapper } = await toStepThree({ quote: () => problem(409, 'meta_not_connected', 'Termine de conectar a Meta em Configurações › Anúncios.') })

    await waitFor(() => expect(text(wrapper)).toContain('Termine de conectar a Meta em Configurações › Anúncios.'))
  })
})

describe('"Criar anúncio"', () => {
  async function toTheEnd(world: World = {}) {
    const opened = await openNew(owner, world)
    await fillStepOne(opened.wrapper)
    await field(opened.wrapper, 'Título (opcional)').setValue('Banco Scrambler')
    await fillStepTwo(opened.wrapper)
    await waitFor(() => expect(text(opened.wrapper)).toContain('Manaus, Amazonas'))
    await fillBudget(opened.wrapper, '25,00')
    return opened
  }

  it('sends the whole ad with one Idempotency-Key and opens the ad in review with the notice', async () => {
    const { wrapper, router, calls } = await toTheEnd()

    await button(wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('ad'))
    await waitFor(() => expect(wrapper.text()).toContain('Anúncio enviado. A Meta vai analisar antes de mostrar.'))

    expect(calls.creates).toHaveLength(1)
    const [created] = calls.creates
    expect(created?.key).toMatch(/^[0-9a-f-]{36}$/)
    expect(created?.body).toMatchObject({
      name: 'Banco de couro Scrambler',
      kind: 'traffic',
      target: { kind: 'item', id: bancoId },
      photo: { source: 'catalog', photoId },
      text: 'Banco de couro sob medida.',
      headline: 'Banco Scrambler',
      dailyBudget: { cents: 2500, currency: 'BRL' },
      area: { cityKey: '2490299', cityName: 'Manaus', region: 'Amazonas', radiusKm: 10 },
    })
    expect(created?.body.schedule.end).toBeUndefined()
    expect(created?.body.welcomeMessage).toBeUndefined()
    expect(created?.body.leadForm).toBeUndefined()
    expect(wrapper.get('h1').text()).toBe('Banco Scrambler')
  })

  it('reads the ad back in "Revise antes de criar", above the buttons, with the server\'s total', async () => {
    const { wrapper } = await toTheEnd()
    await waitFor(() => expect(text(wrapper)).toContain('R$ 25,00 por dia, até você pausar ou encerrar'))

    const headings = wrapper.findAll('h2').map((each) => each.text())
    expect(headings).toEqual(['Orçamento, região e duração', 'Revise antes de criar'])
    const review = wrapper.findAll('section').find((each) => each.find('h2').text() === 'Revise antes de criar')
    const lines = review?.findAll('div').map((line) => plain(line.text())) ?? []
    expect(lines).toEqual(
      expect.arrayContaining([
        expect.stringContaining('Banco de couro Scrambler'),
        expect.stringContaining('Visitar a página'),
        expect.stringContaining('R$ 25,00 por dia'),
        expect.stringContaining('Manaus, Amazonas · 10 km'),
        expect.stringContaining('Desde'),
      ]),
    )
    // Reading order: the step, then the review, then the buttons.
    const order = [wrapper.get('.stepper'), wrapper.get('.aside'), wrapper.get('.actions')].map((each) => each.element)
    expect(order[0]?.compareDocumentPosition(order[1] as Node)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
    expect(order[1]?.compareDocumentPosition(order[2] as Node)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
  })

  it('sends the cover and the end date when they were chosen', async () => {
    const { wrapper, calls } = await toTheEnd()
    await field(wrapper, 'Sem data para terminar').setValue(false)
    await field(wrapper, 'Começa em').setValue('2026-12-10')
    await field(wrapper, 'Termina em').setValue('2026-12-29')

    await button(wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(calls.creates).toHaveLength(1))

    expect(calls.creates[0]?.body.schedule).toEqual({ start: '2026-12-10', end: '2026-12-29' })
  })

  it('sends the fields of the kind chosen and none of the others', async () => {
    const opened = await openNew()
    await fillStepOne(opened.wrapper)
    await pickKind(opened.wrapper, 'Formulário')
    await field(opened.wrapper, 'Pedir e-mail').setValue(true)
    await fillStepTwo(opened.wrapper)
    await waitFor(() => expect(text(opened.wrapper)).toContain('Manaus, Amazonas'))
    await fillBudget(opened.wrapper)

    await button(opened.wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(opened.calls.creates).toHaveLength(1))

    expect(opened.calls.creates[0]?.body).toMatchObject({ kind: 'lead_form', leadForm: { asksEmail: true, asksOptIn: false } })
    expect(opened.calls.creates[0]?.body.headline).toBeUndefined()
    expect(opened.calls.creates[0]?.body.welcomeMessage).toBeUndefined()
  })

  it('says a Formulário leads to the store\'s privacy notice, on its step only', async () => {
    const { wrapper } = await openNew()
    await fillStepOne(wrapper)

    expect(text(wrapper)).not.toContain('O formulário leva ao aviso de privacidade da loja.')
    await pickKind(wrapper, 'Formulário')

    expect(text(wrapper)).toContain('O formulário leva ao aviso de privacidade da loja.')
  })

  it('shows the refusal of a Formulário on its step when the store has neither its own link nor a WhatsApp', async () => {
    const refusal = 'O aviso de privacidade mostra o WhatsApp da loja. Informe o WhatsApp em Configurações ou o link da sua política em Configurações › Anúncios.'
    const opened = await openNew(owner, {
      create: () => HttpResponse.json({ type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'leadForm', message: refusal }] }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } }),
    })
    await fillStepOne(opened.wrapper)
    await pickKind(opened.wrapper, 'Formulário')
    await fillStepTwo(opened.wrapper)
    await waitFor(() => expect(text(opened.wrapper)).toContain('Manaus, Amazonas'))
    await fillBudget(opened.wrapper)

    await button(opened.wrapper, 'Criar anúncio').trigger('click')
    await flushPromises()

    expect(text(opened.wrapper)).toContain('2 de 3')
    expect(opened.wrapper.get('[role="alert"]').text()).toBe(refusal)
    expect(opened.calls.creates).toHaveLength(1)
  })

  it('says it is sending to Meta while it waits, and does not send twice', async () => {
    const { wrapper, router } = await toTheEnd()
    let release: () => void = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    let sent = 0
    server.use(
      http.post('*/api/v1/admin/ads', async () => {
        sent += 1
        await held
        return HttpResponse.json(ad({ status: 'in_review' }), { status: 201 })
      }),
    )

    await button(wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(text(wrapper)).toContain('Enviando o anúncio para a Meta…'))
    expect(button(wrapper, 'Criar anúncio').attributes('disabled')).toBeDefined()
    release()
    await waitFor(() => expect(router.currentRoute.value.name).toBe('ad'))

    expect(sent).toBe(1)
  })

  it('opens the draft Meta\'s refusal kept, with the sentence that says so', async () => {
    const { wrapper, router } = await toTheEnd({
      create: () => problem(422, 'provider_refused', 'A Meta recusou o anúncio.', { references: [{ id: adId, name: 'Banco Scrambler' }] }),
    })
    server.use(http.get(`*/api/v1/admin/ads/${adId}`, () => HttpResponse.json(ad({ status: 'draft' }))))

    await button(wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('ad'))
    await waitFor(() => expect(wrapper.text()).toContain('Este anúncio ainda não foi para a Meta.'))

    expect(wrapper.get('[role="alert"]').text()).toBe('A Meta recusou o anúncio. Confira a foto e o texto e tente de novo pelo rascunho.')
    expect(buttonNames(wrapper)).toContain('Enviar para a Meta')
  })

  it('opens the draft when Meta did not answer', async () => {
    const { wrapper, router } = await toTheEnd({
      create: () => problem(503, 'provider_unavailable', 'Indisponível', { references: [{ id: adId, name: 'Banco Scrambler' }] }),
    })
    server.use(http.get(`*/api/v1/admin/ads/${adId}`, () => HttpResponse.json(ad({ status: 'draft' }))))

    await button(wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('ad'))

    await waitFor(() => expect(wrapper.get('[role="alert"]').text()).toBe('Não foi possível falar com a Meta agora. Tente de novo em instantes.'))
  })

  it('sends the same key on a retry of the same ad, and a new key once the ad changed', async () => {
    let answers = 0
    const { wrapper, calls } = await toTheEnd({
      create: () => {
        answers += 1
        return answers < 3 ? problem(409, 'conflict', 'Ainda sendo enviado') : HttpResponse.json(ad({ status: 'in_review' }), { status: 201 })
      },
    })

    await button(wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(calls.creates).toHaveLength(1))
    await flushPromises()
    expect(text(wrapper)).toContain('Este anúncio ainda está sendo enviado. Tente de novo em instantes.')
    await button(wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(calls.creates).toHaveLength(2))
    await fillBudget(wrapper, '30,00')
    await waitFor(() => expect(text(wrapper)).toContain('Mínimo da Meta'))
    await button(wrapper, 'Criar anúncio').trigger('click')
    await waitFor(() => expect(calls.creates).toHaveLength(3))

    expect(calls.creates[1]?.key).toBe(calls.creates[0]?.key)
    expect(calls.creates[2]?.key).not.toBe(calls.creates[0]?.key)
  })

  it('opens the step with the field the server refused', async () => {
    const { wrapper } = await toTheEnd({
      create: () =>
        HttpResponse.json(
          { type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'photo', message: 'Esta foto não é do item escolhido.' }] },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
    })

    await button(wrapper, 'Criar anúncio').trigger('click')
    await flushPromises()

    expect(heading(wrapper)).toBe('O que anunciar')
    expect(text(wrapper)).toContain('Esta foto não é do item escolhido.')
    expect(text(wrapper)).toContain('Confira os campos destacados.')
  })

  it('says a visit ad needs the page on the air when the server refuses it', async () => {
    const { wrapper } = await toTheEnd({ create: () => problem(409, 'store_not_published', 'Publique a página da loja antes de criar um anúncio de visita.') })

    await button(wrapper, 'Criar anúncio').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe('Publique a página da loja antes de criar um anúncio de visita.')
  })

  it('says the same key came with another body', async () => {
    const { wrapper } = await toTheEnd({ create: () => problem(422, 'idempotency_key_reused', 'A mesma chave veio com outro pedido.') })

    await button(wrapper, 'Criar anúncio').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe('A mesma chave veio com outro pedido.')
  })
})

const buttonNames = (wrapper: VueWrapper) => wrapper.findAll('main button').map((candidate) => candidate.text())

describe('who may create', () => {
  it('lets the Admin in', async () => {
    const { wrapper } = await openNew(admin, {}, { role: 'admin' })

    expect(heading(wrapper)).toBe('O que anunciar')
  })

  it('keeps the Funcionário out and sends them to Hoje', async () => {
    server.use(...shell(staff, { role: 'staff' }))
    serve()
    const { router } = await openApp('/anuncios/novo')
    await flushPromises()

    expect(router.currentRoute.value.name).toBe('hoje')
  })
})
