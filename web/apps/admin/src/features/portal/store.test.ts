import type { Permission } from '@encomendo/api'
import { enableAutoUnmount } from '@vue/test-utils'
import { delay, http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'
import { problem } from '../catalogo/testkit'
import { conflictMessage, draftFrom } from './form'
import { parseStyleFile } from './styleFile'
import { type Backend, generico, motos, motosPage, page, presetColours, serve } from './testkit'
import { usePortalStore } from './store'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const owner: Permission[] = ['portal:write', 'catalog:read', 'order:read', 'settings:read', 'settings:write']

beforeEach(() => {
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: owner }))))
})

/** open serves the page and returns the store after the screen read it, with the form as saved. */
async function open(backend: Backend = {}, ...extra: Parameters<typeof server.use>) {
  const kit = serve({ page: motosPage(), ...backend })
  server.use(...extra, ...kit.handlers)
  const { wrapper } = await openApp('/pagina-da-loja')
  await waitFor(() => expect(wrapper.text()).toContain('Prévia: mostra só o que está marcado No portal.'))
  return { kit, store: usePortalStore() }
}

function draftOf(store: ReturnType<typeof usePortalStore>) {
  if (store.draft === null) throw new Error('not loaded')
  return store.draft
}

describe('what the editor offers', () => {
  it('lists the styles of the Modelo in use and names the one the page has', async () => {
    const { store } = await open()

    expect(store.presentations.map((style) => style.name)).toEqual(['Custom', 'Clássica', 'Esportiva'])
    expect(store.styleName).toBe('Clássica')
    expect(draftOf(store).presentationKey).toBe('motos_cruiser_2')
  })

  it('says Padrão for a page with no style, and lists none for a Modelo without styles', async () => {
    const { store } = await open({ page: page(), templates: [generico, motos] })

    expect(store.presentations).toEqual([])
    expect(store.styleName).toBe('Padrão')
  })

  it('says Padrão when the stored style is not one of the Modelo any more', async () => {
    const { store } = await open({ page: motosPage({ presentationKey: 'outro_estilo' }) })

    expect(store.styleName).toBe('Padrão')
  })
})

describe('the save state', () => {
  it('goes clean, dirty, saving, saved, and dirty again on the next edit', async () => {
    const { store } = await open({}, http.put('*/api/v1/admin/portal/look', async () => {
      await delay(50)
      return undefined
    }))
    expect(store.saveState).toBe('clean')

    draftOf(store).hero.title = 'Novo título'
    expect(store.saveState).toBe('dirty')
    expect(store.unsaved).toEqual(['banner'])

    const saving = store.saveLook()
    await waitFor(() => expect(store.saveState).toBe('saving'))
    await saving
    expect(store.saveState).toBe('saved')

    draftOf(store).colour = 'azul'
    expect(store.saveState).toBe('dirty')
  })

  it('is clean again when the edit is undone', async () => {
    const { store } = await open()

    draftOf(store).presentationKey = 'motos_sport'
    expect(store.saveState).toBe('dirty')
    draftOf(store).presentationKey = 'motos_cruiser_2'
    expect(store.saveState).toBe('clean')
  })

  it('does not say saving while the page is published or taken down', async () => {
    const { store } = await open({}, http.post('*/api/v1/admin/portal/publish', async () => {
      await delay(50)
      return undefined
    }))

    const publishing = store.publish()
    await waitFor(() => expect(store.busy).toBe(true))
    expect(store.saveState).toBe('clean')
    await publishing
    expect(store.saveState).toBe('clean')
    expect(store.storefront?.published).toBe(true)
  })

  it('does not say saving while a photo goes up', async () => {
    const { store } = await open()
    draftOf(store).hero.title = 'Mudou'

    const upload = store.uploadPhoto('cover', new File(['x'], 'capa.jpg', { type: 'image/jpeg' }))
    await waitFor(() => expect(store.uploading).toBe('cover'))
    expect(store.saveState).toBe('dirty')
    await upload
  })

  it('shows the conflict when someone saved first, and Recarregar brings the page back to clean', async () => {
    const { store } = await open({}, http.put('*/api/v1/admin/portal/look', () => problem(409, 'version_conflict', 'Conflito')))
    draftOf(store).hero.title = 'Novo título'

    expect(await store.saveLook()).toBe(false)
    expect(store.saveState).toBe('conflict')
    expect(store.error).toBe(conflictMessage)
    expect(conflictMessage).toBe('Outra pessoa alterou esta página. Recarregue para ver a versão atual.')

    server.resetHandlers()
    server.use(...serve({ page: motosPage({ version: 7 }) }).handlers)
    await store.reload()
    expect(store.saveState).toBe('clean')
    expect(store.storefront?.version).toBe(7)
  })

  it('conflict survives dismissMessages: a tab change keeps the stale-version warning until Recarregar', async () => {
    const { store } = await open({}, http.put('*/api/v1/admin/portal/look', () => problem(409, 'version_conflict', 'Conflito')))
    draftOf(store).hero.title = 'Novo título'
    expect(await store.saveLook()).toBe(false)

    store.dismissMessages()

    expect(store.conflict).toBe(true)
    expect(store.saveState).toBe('conflict')
    expect(store.error).toBe(conflictMessage)

    server.resetHandlers()
    server.use(...serve({ page: motosPage({ version: 7 }) }).handlers)
    await store.reload()
    expect(store.conflict).toBe(false)
  })

  it('keeps the form dirty when the server refuses a field', async () => {
    const { store } = await open({}, http.put('*/api/v1/admin/portal/look', () =>
      problem(400, 'invalid', 'Inválido', { errors: [{ field: 'presentationKey', message: 'Escolha um estilo do modelo em uso.' }] })))
    draftOf(store).presentationKey = 'motos_sport'

    expect(await store.saveLook()).toBe(false)
    expect(store.saveState).toBe('dirty')
    expect(store.issues.presentationKey).toBe('Escolha um estilo do modelo em uso.')
    expect(store.error).toBe('Confira os campos destacados.')
  })
})

describe('saveLook', () => {
  it('sends only the colour when the style and the hero were not touched', async () => {
    const { store, kit } = await open()
    draftOf(store).colour = 'vinho'

    await store.saveLook()

    expect(kit.seen.writes).toEqual([{ name: 'look', body: { colour: 'vinho', version: 1 } }])
  })

  it('sends the style and the trimmed hero, and takes back what the server kept', async () => {
    const { store, kit } = await open()
    const draft = draftOf(store)
    draft.presentationKey = 'motos_sport'
    draft.hero = { ...draft.hero, title: '  Alta RPM Motos ', text: '', cta: 'build', focal: { x: 20, y: 80 } }

    expect(await store.saveLook()).toBe(true)

    expect(kit.seen.writes[0]?.body).toEqual({
      colour: 'grafite',
      presentationKey: 'motos_sport',
      hero: { title: 'Alta RPM Motos', cta: 'build', focalPoint: { x: 20, y: 80 } },
      version: 1,
    })
    expect(store.storefront?.presentationKey).toBe('motos_sport')
    expect(store.styleName).toBe('Esportiva')
    expect(draftOf(store).hero.title).toBe('Alta RPM Motos')
    expect(store.saveState).toBe('saved')
  })

  it('returns to Padrão with null and clears the hero with null, keeping nothing of them', async () => {
    const { store, kit } = await open()
    const draft = draftOf(store)
    draft.presentationKey = ''
    draft.hero = { title: '', text: '', cta: '', label: '', focal: null, shade: null, panel: false }

    await store.saveLook()

    expect(kit.seen.writes[0]?.body).toEqual({ colour: 'grafite', presentationKey: null, hero: null, version: 1 })
    expect(store.storefront?.presentationKey).toBeUndefined()
    expect(store.storefront?.hero).toBeUndefined()
    expect(store.styleName).toBe('Padrão')
  })

  it('does not call the server with a title or a text over the limit', async () => {
    const { store, kit } = await open()
    draftOf(store).hero.title = 'a'.repeat(61)
    draftOf(store).hero.text = 'b'.repeat(161)

    expect(await store.saveLook()).toBe(false)

    expect(kit.seen.writes).toEqual([])
    expect(store.issues).toEqual({ 'hero.title': 'Use um título de até 60 caracteres.', 'hero.text': 'Use um texto de até 160 caracteres.' })
    expect(store.error).toBe('Confira os campos destacados.')
  })

  it('shows the server message next to the hero field', async () => {
    const { store } = await open({}, http.put('*/api/v1/admin/portal/look', () =>
      problem(400, 'invalid', 'Inválido', { errors: [{ field: 'hero.cta', message: 'Escolha um destino da lista.' }] })))
    draftOf(store).hero.cta = 'fit'

    await store.saveLook()

    expect(store.issues['hero.cta']).toBe('Escolha um destino da lista.')
  })
})

describe('the cover and the point', () => {
  const file = () => new File(['x'], 'capa.jpg', { type: 'image/jpeg' })

  it('clears the point of the form with a new cover and leaves the rest as typed', async () => {
    const { store } = await open()
    draftOf(store).hero.title = 'Ainda não salvo'
    draftOf(store).colour = 'azul'

    await store.uploadPhoto('cover', file())

    expect(draftOf(store).hero).toEqual({ title: 'Ainda não salvo', text: 'Peças para a sua moto', cta: 'kits', label: '', focal: null, shade: null, panel: false })
    expect(draftOf(store).colour).toBe('azul')
    expect(store.storefront?.hero?.focalPoint).toBeUndefined()
  })

  it('clears the point when the cover is removed', async () => {
    const { store } = await open()

    await store.removePhoto('cover')

    expect(draftOf(store).hero.focal).toBeNull()
  })

  it('leaves the point alone when the logo changes', async () => {
    const { store } = await open()

    await store.uploadPhoto('logo', file())
    await store.removePhoto('logo')

    expect(draftOf(store).hero.focal).toEqual({ x: 30, y: 60 })
  })

  it('does not take the point when the cover was refused', async () => {
    const { store } = await open({}, http.put('*/api/v1/admin/portal/photos/:slot', () => problem(409, 'version_conflict', 'Conflito')))

    await store.uploadPhoto('cover', file())

    expect(draftOf(store).hero.focal).toEqual({ x: 30, y: 60 })
    expect(store.saveState).toBe('conflict')
  })
})

describe('changing the Modelo', () => {
  it('sends the drafted style back to Padrão when the server did, keeping the other unsaved values', async () => {
    const { store } = await open({ templates: [{ ...motos }, { ...generico }] })
    draftOf(store).hero.title = 'Meu título'
    draftOf(store).colour = 'oliva'

    expect(await store.useTemplate(generico)).toBe(true)

    expect(draftOf(store).presentationKey).toBe('')
    expect(store.storefront?.presentationKey).toBeUndefined()
    expect(draftOf(store).hero.title).toBe('Meu título')
    expect(draftOf(store).colour).toBe('oliva')
    expect(store.saveState).toBe('dirty')
  })

  it('keeps the style when the new Modelo has it', async () => {
    const { store } = await open()
    draftOf(store).presentationKey = 'motos_sport'

    await store.useTemplate(motos)

    expect(draftOf(store).presentationKey).toBe('motos_sport')
  })

  it('does not keep a style that was only drafted for another Modelo', async () => {
    const { store } = await open({ page: page() })
    draftOf(store).presentationKey = 'motos_sport'

    await store.useTemplate(generico)

    expect(draftOf(store).presentationKey).toBe('')
  })
})


describe('the look groups share one write', () => {
  it('saves the colours, header, strip and footer in one versioned write, and reads back what the server kept', async () => {
    const { store, kit } = await open({ page: page() })
    const draft = draftOf(store)
    draft.theme = { preset: 'noite', colours: { ...presetColours('noite') }, touched: [] }
    draft.header = { brand: 'logo', links: [{ label: ' Kits ', target: 'kits' }], cart: 'icon', cartLabel: '' }
    draft.strip = { visible: true, items: [{ text: 'Frete', icon: 'truck', kind: 'info', target: '', url: '' }] }
    draft.footer = { ...draft.footer, visible: true, about: ' Oficina ' }
    expect(store.unsaved).toEqual(['identidade', 'cabecalho', 'faixa', 'rodape'])

    expect(await store.saveLook()).toBe(true)

    expect(kit.seen.writes).toHaveLength(1)
    const body = kit.seen.writes[0]?.body
    expect(Object.keys(body ?? {}).sort()).toEqual(['colour', 'footer', 'header', 'strip', 'theme', 'version'])
    expect((body?.header as { links: unknown }).links).toEqual([{ label: 'Kits', target: 'kits' }])
    expect(store.storefront?.theme?.preset).toBe('noite')
    expect(draftOf(store).header.links).toEqual([{ label: 'Kits', target: 'kits' }])
    expect(draftOf(store).footer.about).toBe('Oficina')
    expect(store.unsaved).toEqual([])
    expect(store.saveState).toBe('saved')
  })

  it('keeps the roles the owner set by hand after a save, so a ground changed later does not re-pick them', async () => {
    const { store } = await open({ page: page() })
    draftOf(store).theme = { preset: 'claro', colours: { ...presetColours('claro') }, touched: ['text'] }

    await store.saveLook()

    expect(draftOf(store).theme.touched).toEqual(['text'])
  })

  it('stops a contrast failure before the call and names the group to open', async () => {
    const { store, kit } = await open({ page: page() })
    draftOf(store).theme = { preset: 'claro', colours: { ...presetColours('claro'), text: '#F5F4F0' }, touched: ['text'] }
    draftOf(store).footer = { ...draftOf(store).footer, email: 'sem-arroba' }

    expect(await store.saveLook()).toBe(false)

    expect(kit.seen.writes).toEqual([])
    expect(Object.keys(store.issues)).toContain('theme.colours.text')
    expect(store.groupToFix).toBe('identidade')
    expect(store.error).toBe('Confira os campos destacados.')
  })

  it('opens the group of the first field the server refuses', async () => {
    const { store } = await open({ page: page() }, http.put('*/api/v1/admin/portal/look', () =>
      problem(400, 'invalid', 'Inválido', { errors: [{ field: 'strip.items[0].url', message: 'Confira o endereço.' }, { field: 'footer.email', message: 'Confira o e-mail.' }] })))
    draftOf(store).strip = { visible: true, items: [{ text: 'Loja', icon: '', kind: 'link', target: 'external', url: 'https://loja.com.br' }] }

    expect(await store.saveLook()).toBe(false)

    expect(store.issues['strip.items[0].url']).toBe('Confira o endereço.')
    expect(store.groupToFix).toBe('faixa')
  })

  it('clears the group to open with the next write', async () => {
    const { store } = await open({ page: page() })
    draftOf(store).footer = { ...draftOf(store).footer, email: 'sem-arroba' }
    await store.saveLook()
    expect(store.groupToFix).toBe('rodape')

    draftOf(store).footer = draftFrom(page()).footer
    await store.saveLook()

    expect(store.groupToFix).toBeNull()
  })
})

describe('the footer photo', () => {
  const file = () => new File(['x'], 'rodape.jpg', { type: 'image/jpeg' })

  it('uploads through its own slot and clears the point of the form, leaving the rest as typed', async () => {
    const { store, kit } = await open({ page: page({ footer: { visible: true, showBrand: true, showAbout: true, showContact: true, showSocial: true, showImage: true, social: [], imageMode: 'banner', imageFocalPoint: { x: 10, y: 90 } } }) })
    draftOf(store).footer.about = 'Ainda não salvo'
    expect(draftOf(store).footer.imageFocal).toEqual({ x: 10, y: 90 })

    await store.uploadPhoto('footer', file())

    expect(kit.seen.writes[0]?.name).toBe('photo:footer')
    expect(store.storefront?.footerImage?.url).toBe('http://storage.test/photo/footer')
    expect(draftOf(store).footer.imageFocal).toBeNull()
    expect(draftOf(store).footer.about).toBe('Ainda não salvo')
  })
})

describe('Catálogo', () => {
  it('saves the price display with the sections in one write', async () => {
    const { store, kit } = await open({ page: page() })
    draftOf(store).catalogDisplay.showCash = false

    expect(store.unsaved).toEqual(['catalogo'])
    expect(await store.saveSections()).toBe(true)

    expect(kit.seen.writes[0]?.body.catalogDisplay).toEqual({ priority: 'cash', showCash: false, showInstallments: true, showInstallmentTotal: true })
    expect(store.storefront?.catalogDisplay?.showCash).toBe(false)
    expect(store.unsaved).toEqual([])
  })
})

describe('Importar estilo', () => {
  const style = (file: object) => {
    const result = parseStyleFile(JSON.stringify({ format: 'encomendo/store-style', version: 1, ...file }), { styleKeys: ['motos_cruiser_1'] })
    if (!result.ok) throw new Error(result.message)
    return result.style
  }

  it('fills only the groups of the file, marks them unsaved and sends nothing', async () => {
    const { store, kit } = await open()
    const before = { ...draftOf(store) }

    store.importStyle(style({ hero: { title: 'Novo' } }))

    expect(draftOf(store).hero.title).toBe('Novo')
    expect(draftOf(store).footer).toEqual(before.footer)
    expect(store.unsaved).toEqual(['banner'])
    expect(store.notice).toBe('Estilo importado. Confira a prévia e clique em Salvar.')
    expect(kit.seen.writes).toEqual([])
  })

  it('says the price display has its own Salvar when the file has one', async () => {
    const { store } = await open()

    store.importStyle(style({ catalogDisplay: { priority: 'cash', showCash: false, showInstallments: true, showInstallmentTotal: true } }))

    expect(store.unsaved).toEqual(['catalogo'])
    expect(store.notice).toBe('Estilo importado. Confira a prévia e clique em Salvar. O Catálogo tem o seu próprio Salvar.')
  })

  it('exports the draft as typed, named after the store', async () => {
    const { store } = await open()
    draftOf(store).hero.title = 'Ainda não salvo'

    const { name, text } = store.exportedStyle()

    expect(name).toBe('altarpm-estilo.json')
    expect(JSON.parse(text)).toMatchObject({ hero: { title: 'Ainda não salvo' } })
  })
})
