import { themePresets } from '@encomendo/storefront'
import { describe, expect, it } from 'vitest'

import {
  checkFooter,
  checkHeader,
  checkHero,
  checkStrip,
  checkTheme,
  dirtyGroups,
  draftFrom,
  firstGroupWithIssue,
  fitQuestionFor,
  footerRequest,
  heroDraft,
  heroRequest,
  lookRequest,
  mergePreview,
  sectionsRequest,
  sameValue,
  sectionState,
  themeDraft,
} from './form'
import { genericWords, motoField, motosPage, motoWords, page, presetColours, previewOf } from './testkit'

describe('fitQuestionFor', () => {
  it('is the Modelo\'s own question for its field, else "Qual {campo}?"', () => {
    expect(fitQuestionFor(motoField, motoWords)).toBe('Qual a sua moto?')
    expect(fitQuestionFor({ ...motoField, name: 'Cor' }, motoWords)).toBe('Qual Cor?')
    expect(fitQuestionFor(motoField, genericWords)).toBe('Qual Moto?')
  })
})

const emptyHero = { title: '', text: '', cta: '' as const, label: '', focal: null, shade: null, panel: false }

describe('heroDraft', () => {
  it('reads the stored hero, even on a page with no style', () => {
    const saved = page({ hero: { title: 'Alta RPM', cta: 'fit', focalPoint: { x: 10, y: 90 } } })

    expect(heroDraft(saved)).toEqual({ title: 'Alta RPM', text: '', cta: 'fit', label: '', focal: { x: 10, y: 90 }, shade: null, panel: false })
  })

  it('is empty when the page has no hero', () => {
    expect(heroDraft(page())).toEqual({ title: '', text: '', cta: '', label: '', focal: null, shade: null, panel: false })
    expect(draftFrom(page()).presentationKey).toBe('')
    expect(draftFrom(motosPage()).presentationKey).toBe('motos_cruiser_2')
  })
})

describe('heroRequest', () => {
  it('trims and leaves out what is empty', () => {
    expect(heroRequest({ ...emptyHero, title: '  Alta RPM  ', text: '   ' })).toEqual({ title: 'Alta RPM' })
  })

  it('is null when nothing is left', () => {
    expect(heroRequest({ ...emptyHero, title: ' ' })).toBeNull()
  })

  it('keeps a point and a button alone', () => {
    expect(heroRequest({ ...emptyHero, cta: 'build', focal: { x: 0, y: 100 } })).toEqual({ cta: 'build', focalPoint: { x: 0, y: 100 } })
  })
})

describe('lookRequest', () => {
  const saved = motosPage()

  it('sends only the colour and the version when nothing else changed', () => {
    expect(lookRequest(draftFrom(saved), saved, 4)).toEqual({ colour: 'grafite', version: 4 })
  })

  it('always sends the colour, whatever changed', () => {
    const draft = { ...draftFrom(saved), colour: 'vinho' as const }

    expect(lookRequest(draft, saved, 1)).toEqual({ colour: 'vinho', version: 1 })
  })

  it('sends the style when it changed, and null for Padrão', () => {
    const sport = { ...draftFrom(saved), presentationKey: 'motos_sport' }
    const padrao = { ...draftFrom(saved), presentationKey: '' }

    expect(lookRequest(sport, saved, 1).presentationKey).toBe('motos_sport')
    expect(lookRequest(padrao, saved, 1).presentationKey).toBeNull()
  })

  it('sends a style to a page that had none, and nothing for Padrão over Padrão', () => {
    const plain = page()

    expect(lookRequest({ ...draftFrom(plain), presentationKey: 'motos_sport' }, plain, 1).presentationKey).toBe('motos_sport')
    expect('presentationKey' in lookRequest(draftFrom(plain), plain, 1)).toBe(false)
  })

  it('sends the hero when it changed, trimmed', () => {
    const draft = draftFrom(saved)
    draft.hero.title = '  Peças de moto  '

    expect(lookRequest(draft, saved, 1).hero).toEqual({ title: 'Peças de moto', text: 'Peças para a sua moto', cta: 'kits', focalPoint: { x: 30, y: 60 } })
  })

  it('leaves the hero out when only blanks around the same words were typed', () => {
    const draft = draftFrom(saved)
    draft.hero.title = ' Alta RPM '

    expect('hero' in lookRequest(draft, saved, 1)).toBe(false)
  })

  it('clears the hero with null when everything was emptied', () => {
    const draft = draftFrom(saved)
    draft.hero = { ...emptyHero, text: ' ' }

    expect(lookRequest(draft, saved, 1).hero).toBeNull()
  })

  it('leaves an empty hero out when the page had none', () => {
    const plain = page()

    expect('hero' in lookRequest(draftFrom(plain), plain, 1)).toBe(false)
  })

  it('sends the point alone when only it moved', () => {
    const draft = draftFrom(saved)
    draft.hero.focal = { x: 50, y: 50 }

    expect(lookRequest(draft, saved, 1).hero).toMatchObject({ focalPoint: { x: 50, y: 50 } })
  })
})

describe('checkHero', () => {
  const hero = (title: string, text = '', label = '') => ({ ...emptyHero, title, text, label })

  it('accepts 60 characters of title and 160 of text, counted after trimming', () => {
    expect(checkHero(hero(` ${'a'.repeat(60)} `, ` ${'b'.repeat(160)} `))).toEqual({})
  })

  it('refuses one more character', () => {
    expect(checkHero(hero('a'.repeat(61), 'b'.repeat(161)))).toEqual({
      'hero.title': 'Use um título de até 60 caracteres.',
      'hero.text': 'Use um texto de até 160 caracteres.',
    })
  })

  it('counts a multi-byte character as one, as the server does', () => {
    expect(checkHero(hero('ç'.repeat(60), '😀'.repeat(160)))).toEqual({})
    expect(checkHero(hero('😀'.repeat(61)))).toEqual({ 'hero.title': 'Use um título de até 60 caracteres.' })
  })
})

describe('dirtyGroups', () => {
  const saved = motosPage()

  it('is empty for the form as saved', () => {
    expect(dirtyGroups(draftFrom(saved), saved)).toEqual([])
  })

  it('does not count trimming as a change', () => {
    const draft = draftFrom(saved)
    draft.hero.title = ` ${draft.hero.title} `
    draft.info.description = '  '

    expect(dirtyGroups(draft, saved)).toEqual([])
  })

  it('names the tab of each change', () => {
    const draft = draftFrom(saved)
    draft.presentationKey = 'motos_sport'
    draft.sections.tracking = false
    draft.info.hours = 'Seg a sex'
    draft.pix.key = '12345678909'

    expect(dirtyGroups(draft, saved)).toEqual(['identidade', 'catalogo', 'informacoes', 'pagamento'])
  })

  it('sees the colour as Identidade e cores, and the hero and the point as Banner principal', () => {
    const colour = draftFrom(saved)
    colour.colour = 'azul'
    const text = draftFrom(saved)
    text.hero.text = 'Outro texto'
    const point = draftFrom(saved)
    point.hero.focal = null

    expect([colour, text, point].map((draft) => dirtyGroups(draft, saved))).toEqual([['identidade'], ['banner'], ['banner']])
  })
})

describe('mergePreview', () => {
  const saved = motosPage({ presentationKey: undefined, hero: undefined })
  const merged = (change: (draft: ReturnType<typeof draftFrom>) => void, attributes = [motoField]) => {
    const draft = draftFrom(saved)
    change(draft)
    return mergePreview(previewOf(motoWords), { draft, storefront: saved, attributes, words: motoWords })
  }

  it('carries no style and no hero on Padrão, even with a hero typed', () => {
    const { page: preview } = merged((draft) => {
      draft.hero.title = 'Alta RPM'
    })

    expect(preview.presentationKey).toBeUndefined()
    expect(preview.hero).toBeUndefined()
  })

  it('carries the drafted style and an empty hero, which the store name and description fill', () => {
    const { page: preview } = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
    })

    expect(preview.presentationKey).toBe('motos_cruiser_1')
    expect(preview.hero).toEqual({})
  })

  it('carries the hero as drafted: trimmed, with the point, and the button when its section is on', () => {
    const { page: preview } = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero = { ...emptyHero, title: '  Alta RPM ', text: ' Peças ', cta: 'kits', focal: { x: 30, y: 60 } }
    })

    expect(preview.hero).toEqual({ title: 'Alta RPM', text: 'Peças', cta: 'kits', focalPoint: { x: 30, y: 60 } })
  })

  it('drops the button when its target is off in the draft, and keeps the draft untouched', () => {
    const kitsOff = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero.cta = 'kits'
      draft.sections.kits = false
    })
    const buildOff = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero.cta = 'build'
      draft.sections.build = false
    })
    const noFilter = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero.cta = 'fit'
    })

    expect(kitsOff.page.hero).toEqual({})
    expect(buildOff.page.hero).toEqual({})
    expect(noFilter.page.hero).toEqual({})
  })

  it('carries the button words, the shade and the panel, and the words only with a button', () => {
    const withButton = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero = { ...emptyHero, cta: 'kits', label: ' Ver tudo ', shade: 40, panel: true }
    })
    const noButton = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero = { ...emptyHero, label: 'Ver tudo', shade: 40 }
    })

    expect(withButton.page.hero).toEqual({ cta: 'kits', label: 'Ver tudo', shade: 40, panel: true })
    expect(noButton.page.hero).toEqual({ shade: 40 })
  })

  it('opens the hero to the new targets only when they have something to show', () => {
    const none = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero.cta = 'about'
    })
    const some = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero.cta = 'about'
      draft.info.hours = 'Seg a sex'
    })

    expect(none.page.hero).toEqual({})
    expect(some.page.hero).toEqual({ cta: 'about' })
  })

  it('keeps the fit button when a filter is drafted, labelled by the page\'s question', () => {
    const { page: preview } = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero.cta = 'fit'
      draft.sections.filterAttributeId = motoField.id
    })

    expect(preview.hero?.cta).toBe('fit')
    expect(preview.filter?.question).toBe('Qual a sua moto?')
  })

  it('keeps the whole catalog with the photos the server signed for the preview', () => {
    const { catalog } = merged(() => undefined)

    expect(catalog.items).toHaveLength(1)
    expect(catalog.items[0]?.photos).toEqual([{ url: 'https://photos.example/t/p1?sig=1' }])
    expect(catalog.kits[0]?.photos).toEqual([{ url: 'https://photos.example/t/p2?sig=1' }])
  })
})

const garagem = presetColours('garagem')

describe('the colours of the page (ADR 0037)', () => {
  const plain = page()

  it('starts "Automática" and sends nothing for it', () => {
    expect(themeDraft(plain).preset).toBe('')
    expect('theme' in lookRequest(draftFrom(plain), plain, 1)).toBe(false)
  })

  it('sends the combination and its thirteen colours, and null to go back to Automática', () => {
    const draft = draftFrom(plain)
    draft.theme = { preset: 'garagem', colours: { ...garagem }, touched: [] }
    const request = lookRequest(draft, plain, 3)

    expect(request.theme).toEqual({ preset: 'garagem', colours: garagem })

    const saved = page({ theme: { preset: 'garagem', colours: { ...garagem } } })
    const back = draftFrom(saved)
    back.theme.preset = ''
    expect(lookRequest(back, saved, 1).theme).toBeNull()
    expect('theme' in lookRequest(draftFrom(saved), saved, 1)).toBe(false)
  })

  it('names the pair that fails, in the words of the server, on the role\'s field', () => {
    const draft = draftFrom(plain)
    draft.theme = { preset: 'claro', colours: { ...presetColours('claro'), text: '#F5F4F0' }, touched: [] }

    const issues = checkTheme(draft.theme)
    expect(Object.keys(issues)).toContain('theme.colours.text')
    expect(issues['theme.colours.text']).toMatch(/^Texto principal sobre Fundo da loja: \d,\d:1 \(mínimo 4,5:1\)\.$/)
  })

  it('does not read a saved combination as a change when the server lists its colours in another order', () => {
    const reversed = Object.fromEntries(Object.entries(garagem).reverse()) as typeof garagem
    const saved = page({ theme: { preset: 'garagem', colours: reversed } })
    const draft = draftFrom(saved)
    draft.theme = { preset: 'garagem', colours: { ...garagem }, touched: [] }

    expect('theme' in lookRequest(draft, saved, 1)).toBe(false)
    expect(dirtyGroups(draft, saved)).toEqual([])
  })

  it('accepts every combination and ignores the colours of Automática', () => {
    for (const preset of themePresets) expect(checkTheme({ preset: preset.key, colours: preset.colours, touched: [] })).toEqual({})
    expect(checkTheme({ preset: '', colours: { ...presetColours('claro'), text: '#FFFFFF' }, touched: [] })).toEqual({})
  })
})

describe('the header', () => {
  const plain = page()

  it('sends nothing while it is today\'s header, and null to go back to it', () => {
    expect('header' in lookRequest(draftFrom(plain), plain, 1)).toBe(false)

    const saved = page({ header: { brand: 'logo', links: [{ label: 'Kits', target: 'kits' }], cartLabel: 'Carrinho' } })
    const draft = draftFrom(saved)
    draft.header = { brand: 'logo_name', links: [], cart: '', cartLabel: '' }
    expect(lookRequest(draft, saved, 1).header).toBeNull()
  })

  it('sends the brand, the trimmed links and the cart with its words', () => {
    const draft = draftFrom(plain)
    draft.header = { brand: 'name', links: [{ label: ' Kits ', target: 'kits' }], cart: 'icon_text', cartLabel: ' Sacola ' }

    expect(lookRequest(draft, plain, 1).header).toEqual({ brand: 'name', links: [{ label: 'Kits', target: 'kits' }], cart: 'icon_text', cartLabel: 'Sacola' })
  })

  it('leaves the cart words out with no cart or with blank words', () => {
    const draft = draftFrom(plain)
    draft.header = { brand: 'logo', links: [], cart: '', cartLabel: 'Sacola' }
    expect(lookRequest(draft, plain, 1).header).toEqual({ brand: 'logo', links: [] })

    draft.header = { brand: 'logo', links: [], cart: 'icon', cartLabel: '  ' }
    expect(lookRequest(draft, plain, 1).header).toEqual({ brand: 'logo', links: [], cart: 'icon' })
  })

  it('refuses a fourth link, a link with no words and words over the limit', () => {
    const link = { label: 'Kits', target: 'kits' as const }
    expect(checkHeader({ brand: 'logo_name', links: [link, link, link, link], cart: '', cartLabel: '' })).toEqual({ 'header.links': 'Use até 3 links.' })
    expect(checkHeader({ brand: 'logo_name', links: [{ label: ' ', target: 'kits' }], cart: '', cartLabel: '' })).toEqual({ 'header.links[0].label': 'Informe o texto.' })
    expect(checkHeader({ brand: 'logo_name', links: [{ label: 'a'.repeat(25), target: 'kits' }], cart: 'icon', cartLabel: 'b'.repeat(21) })).toEqual({
      'header.links[0].label': 'Use um texto de até 24 caracteres.',
      'header.cartLabel': 'Use um texto de até 20 caracteres.',
    })
  })
})

describe('the strip', () => {
  const plain = page()

  it('sends nothing with no items and null when the items are all removed', () => {
    expect('strip' in lookRequest(draftFrom(plain), plain, 1)).toBe(false)

    const saved = page({ strip: { visible: true, items: [{ text: 'Frete', kind: 'info' }] } })
    const draft = draftFrom(saved)
    draft.strip.items = []
    expect(lookRequest(draft, saved, 1).strip).toBeNull()
  })

  it('sends plain text with no destination, a section target, or an external address', () => {
    const draft = draftFrom(plain)
    draft.strip = {
      visible: false,
      items: [
        { text: ' Frete ', icon: 'truck', kind: 'info', target: 'kits', url: 'https://x.com.br' },
        { text: 'Kits', icon: '', kind: 'button', target: 'kits', url: '' },
        { text: 'Loja', icon: '', kind: 'link', target: 'external', url: ' https://loja.com.br ' },
      ],
    }

    expect(lookRequest(draft, plain, 1).strip).toEqual({
      visible: false,
      items: [
        { text: 'Frete', icon: 'truck', kind: 'info' },
        { text: 'Kits', kind: 'button', target: 'kits' },
        { text: 'Loja', kind: 'link', url: 'https://loja.com.br' },
      ],
    })
  })

  it('reads a saved external address and section back into the form', () => {
    const saved = page({
      strip: {
        visible: true,
        items: [
          { text: 'Loja', kind: 'link', url: 'https://loja.com.br' },
          { text: 'Kits', kind: 'button', target: 'kits', icon: 'star' },
        ],
      },
    })

    expect(draftFrom(saved).strip.items).toEqual([
      { text: 'Loja', icon: '', kind: 'link', target: 'external', url: 'https://loja.com.br' },
      { text: 'Kits', icon: 'star', kind: 'button', target: 'kits', url: '' },
    ])
  })

  it('refuses a fifth item, empty words, no destination and a bad address', () => {
    const info = { text: 'a', icon: '' as const, kind: 'info' as const, target: '' as const, url: '' }
    expect(checkStrip({ visible: true, items: [info, info, info, info, info] })).toEqual({ 'strip.items': 'Use até 4 itens.' })
    expect(checkStrip({ visible: true, items: [{ ...info, text: ' ' }] })).toEqual({ 'strip.items[0].text': 'Informe o texto.' })
    expect(checkStrip({ visible: true, items: [{ ...info, kind: 'link' }] })).toEqual({ 'strip.items[0].target': 'Escolha um destino da lista.' })
    expect(checkStrip({ visible: true, items: [{ ...info, kind: 'link', target: 'external', url: 'http://x.com.br' }] })).toEqual({
      'strip.items[0].url': 'Use um endereço que comece com https://.',
    })
  })
})

describe('the footer', () => {
  const plain = page()
  const base = draftFrom(plain).footer

  it('sends nothing while it is untouched, and sends it once it is on', () => {
    expect('footer' in lookRequest(draftFrom(plain), plain, 1)).toBe(false)

    const draft = draftFrom(plain)
    draft.footer = { ...base, visible: true, about: ' Oficina ', phone: '(11) 98765-4321', email: ' a@b.com.br ' }
    expect(lookRequest(draft, plain, 1).footer).toEqual({
      visible: true,
      showBrand: true,
      showAbout: true,
      showContact: true,
      showSocial: true,
      showImage: true,
      about: 'Oficina',
      email: 'a@b.com.br',
      phone: '11987654321',
      social: [],
      imageMode: 'banner',
    })
  })

  it('sends the shade only for the photo as background', () => {
    expect(footerRequest({ ...base, visible: true, imageMode: 'background', imageShade: 70 })?.imageShade).toBe(70)
    expect(footerRequest({ ...base, visible: true, imageMode: 'banner', imageShade: 70 })).not.toHaveProperty('imageShade')
  })

  it('sends the banner words and the highlight trimmed, and nothing for what is empty or off', () => {
    const words = {
      ...base,
      visible: true,
      bannerTitle: ' Você recebe orientação. ',
      bannerText: ' Linha 1\r\nLinha 2 ',
      showHighlight: true,
      highlightTitle: ' Preparado sob encomenda ',
      highlightText: ' Até 14 dias úteis. ',
      highlightNote: '   ',
    }

    const body = footerRequest(words)

    expect(body).toMatchObject({
      bannerTitle: 'Você recebe orientação.',
      bannerText: 'Linha 1\nLinha 2',
      showHighlight: true,
      highlightTitle: 'Preparado sob encomenda',
      highlightText: 'Até 14 dias úteis.',
    })
    expect(body).not.toHaveProperty('highlightNote')
    const off = footerRequest({ ...base, visible: true })
    expect(off).not.toHaveProperty('showHighlight')
    expect(off).not.toHaveProperty('bannerTitle')
  })

  it('reads the words and the highlight back from the saved footer, and treats them as a change', () => {
    const saved = page({
      footer: {
        visible: true, showBrand: true, showAbout: true, showContact: true, showSocial: true, showImage: true, social: [], imageMode: 'banner',
        bannerTitle: 'Título', bannerText: 'Texto', showHighlight: true, highlightTitle: 'D', highlightText: 'T', highlightNote: 'N',
      },
    })
    const draft = draftFrom(saved)

    expect(draft.footer).toMatchObject({ bannerTitle: 'Título', bannerText: 'Texto', showHighlight: true, highlightTitle: 'D', highlightText: 'T', highlightNote: 'N' })
    expect('footer' in lookRequest(draft, saved, 1)).toBe(false)
    draft.footer = { ...draft.footer, highlightNote: 'Outra' }
    expect(lookRequest(draft, saved, 1).footer).toMatchObject({ highlightNote: 'Outra' })
  })

  it('refuses words past their limits, counted in characters', () => {
    expect(checkFooter({ ...base, bannerTitle: 'ã'.repeat(80), bannerText: 'ã'.repeat(240), highlightTitle: 'ã'.repeat(40), highlightText: 'ã'.repeat(160), highlightNote: 'ã'.repeat(200) })).toEqual({})
    expect(
      checkFooter({ ...base, bannerTitle: 'a'.repeat(81), bannerText: 'a'.repeat(241), highlightTitle: 'a'.repeat(41), highlightText: 'a'.repeat(161), highlightNote: 'a'.repeat(201) }),
    ).toEqual({
      'footer.bannerTitle': 'Use um texto de até 80 caracteres.',
      'footer.bannerText': 'Use um texto de até 240 caracteres.',
      'footer.highlightTitle': 'Use um texto de até 40 caracteres.',
      'footer.highlightText': 'Use um texto de até 160 caracteres.',
      'footer.highlightNote': 'Use um texto de até 200 caracteres.',
    })
  })

  it('refuses a long text, a bad e-mail and phone, a seventh network, a repeated one and an address of another network', () => {
    expect(checkFooter({ ...base, about: 'a'.repeat(301), email: 'sem-arroba', phone: '123' })).toEqual({
      'footer.about': 'Use um texto de até 300 caracteres.',
      'footer.email': 'Confira o e-mail.',
      'footer.phone': 'Confira o telefone: use DDD e 8 ou 9 dígitos.',
    })
    const insta = { network: 'instagram' as const, url: 'https://instagram.com/loja' }
    expect(checkFooter({ ...base, social: [insta, insta] })).toEqual({ 'footer.social[1].network': 'Esta rede já está na lista.' })
    expect(checkFooter({ ...base, social: [{ network: 'instagram', url: 'https://facebook.com/loja' }] })).toEqual({
      'footer.social[0].url': 'Use um endereço do Instagram.',
    })
    const six = (['instagram', 'facebook', 'tiktok', 'youtube', 'x', 'linkedin', 'pinterest'] as const).map((network) => ({ network, url: `https://${network === 'x' ? 'x.com' : `${network}.com`}/a` }))
    expect(checkFooter({ ...base, social: six })).toHaveProperty(['footer.social'], 'Use até 6 redes.')
  })
})

describe('the catalog display', () => {
  it('goes with the sections only when it changed, and null for the defaults', () => {
    const saved = page()
    const draft = draftFrom(saved)

    expect(sectionsRequest(draft.sections, 2, { draft: draft.catalogDisplay, saved })).toEqual({
      sections: { kits: true, build: true, tracking: true },
      filterAttributeId: null,
      version: 2,
    })

    draft.catalogDisplay = { ...draft.catalogDisplay, showCash: false }
    expect(sectionsRequest(draft.sections, 2, { draft: draft.catalogDisplay, saved }).catalogDisplay).toEqual({
      priority: 'cash',
      showCash: false,
      showInstallments: true,
      showInstallmentTotal: true,
    })

    const withDisplay = page({ catalogDisplay: { priority: 'cash', showCash: false, showInstallments: true, showInstallmentTotal: true } })
    const reset = draftFrom(withDisplay)
    reset.catalogDisplay = { priority: 'cash', showCash: true, showInstallments: true, showInstallmentTotal: true }
    expect(sectionsRequest(reset.sections, 1, { draft: reset.catalogDisplay, saved: withDisplay }).catalogDisplay).toBeNull()
  })

  it('counts as a change of Catálogo', () => {
    const saved = page()
    const draft = draftFrom(saved)
    draft.catalogDisplay.showCash = false

    expect(dirtyGroups(draft, saved)).toEqual(['catalogo'])
  })
})

describe('the groups of each field', () => {
  it('opens the first group, in the order of the tabs, that holds a wrong field', () => {
    expect(firstGroupWithIssue({ 'footer.email': 'x', 'header.links': 'y' })).toBe('cabecalho')
    expect(firstGroupWithIssue({ 'theme.colours.text': 'x' })).toBe('identidade')
    expect(firstGroupWithIssue({ 'strip.items[1].url': 'x', 'footer.phone': 'y' })).toBe('faixa')
    expect(firstGroupWithIssue({ 'hero.label': 'x' })).toBe('banner')
    expect(firstGroupWithIssue({ catalogDisplay: 'x' })).toBe('catalogo')
    expect(firstGroupWithIssue({ unknown: 'x' })).toBeNull()
  })
})

describe('mergePreview with the appearance', () => {
  const saved = motosPage({ presentationKey: undefined, hero: undefined })
  const merged = (change: (draft: ReturnType<typeof draftFrom>) => void, storefront = saved) => {
    const draft = draftFrom(storefront)
    change(draft)
    return mergePreview(previewOf(motoWords), { draft, storefront, attributes: [motoField], words: motoWords }).page
  }

  it('carries nothing of it for a store that set none, so the page reads as today\'s', () => {
    const preview = merged(() => undefined)

    expect(preview.theme).toBeUndefined()
    expect(preview.header).toBeUndefined()
    expect(preview.strip).toBeUndefined()
    expect(preview.catalogDisplay).toBeUndefined()
    expect(preview.footer).toBeUndefined()
  })

  it('carries the colours and the header with the links whose section is on', () => {
    const preview = merged((draft) => {
      draft.theme = { preset: 'garagem', colours: { ...garagem }, touched: [] }
      draft.sections.tracking = false
      draft.header = {
        brand: 'logo',
        links: [
          { label: 'Kits', target: 'kits' },
          { label: 'Acompanhar', target: 'tracking' },
          { label: 'Sobre', target: 'about' },
          { label: ' ', target: 'build' },
        ],
        cart: 'icon',
        cartLabel: '',
      }
    })

    expect(preview.theme).toEqual({ preset: 'garagem', colours: garagem })
    expect(preview.header).toEqual({ brand: 'logo', links: [{ label: 'Kits', target: 'kits' }], cart: 'icon', cartLabel: 'Carrinho' })
  })

  it('keeps a link to "Sobre a loja" once the store has something to say, and to the footer once it shows', () => {
    const preview = merged((draft) => {
      draft.info.description = 'Oficina'
      draft.footer = { ...draft.footer, visible: true }
      draft.header = { brand: 'logo_name', links: [{ label: 'Sobre', target: 'about' }, { label: 'Contato', target: 'footer' }], cart: '', cartLabel: '' }
    })

    expect(preview.header?.links.map((link) => link.target)).toEqual(['about', 'footer'])
  })

  it('turns a strip item whose section is off into plain text and keeps external links', () => {
    const preview = merged((draft) => {
      draft.sections.tracking = false
      draft.strip = {
        visible: true,
        items: [
          { text: 'Acompanhe', icon: 'truck', kind: 'button', target: 'tracking', url: '' },
          { text: 'Kits', icon: '', kind: 'link', target: 'kits', url: '' },
          { text: 'Loja', icon: '', kind: 'link', target: 'external', url: 'https://loja.com.br' },
          { text: 'Mal escrito', icon: '', kind: 'link', target: 'external', url: 'http://loja' },
          { text: ' ', icon: '', kind: 'info', target: '', url: '' },
        ],
      }
    })

    expect(preview.strip).toEqual({
      items: [
        { text: 'Acompanhe', icon: 'truck', kind: 'info' },
        { text: 'Kits', kind: 'link', target: 'kits' },
        { text: 'Loja', kind: 'link', url: 'https://loja.com.br' },
        { text: 'Mal escrito', kind: 'info' },
      ],
    })
  })

  it('hides the strip with its switch', () => {
    const preview = merged((draft) => {
      draft.strip = { visible: false, items: [{ text: 'Frete', icon: '', kind: 'info', target: '', url: '' }] }
    })

    expect(preview.strip).toBeUndefined()
  })

  it('carries the footer with only the parts that are on and not empty', () => {
    const preview = merged((draft) => {
      draft.info.pickupAddress = 'Rua A, 1'
      draft.footer = {
        ...draft.footer,
        visible: true,
        showBrand: false,
        about: ' Oficina de motos ',
        email: 'a@b.com.br',
        phone: '(11) 98765-4321',
        social: [
          { network: 'instagram', url: 'https://instagram.com/loja' },
          { network: 'facebook', url: 'http://errado' },
        ],
        showSocial: true,
      }
    })

    expect(preview.footer).toEqual({
      brand: false,
      about: 'Oficina de motos',
      contact: { email: 'a@b.com.br', phone: '11987654321', address: 'Rua A, 1' },
      social: [{ network: 'instagram', url: 'https://instagram.com/loja' }],
    })
  })

  it('draws no footer when it is off or has nothing left', () => {
    expect(merged((draft) => (draft.footer = { ...draft.footer, visible: false })).footer).toBeUndefined()
    expect(merged((draft) => (draft.footer = { ...draft.footer, visible: true, showBrand: false })).footer).toBeUndefined()
  })

  it('carries the footer photo as saved, with its mode, point and shade', () => {
    const withPhoto = motosPage({ presentationKey: undefined, hero: undefined, footerImage: { url: 'http://storage.test/photo/footer', expiresAt: '2026-12-02T12:00:00Z' } })
    const preview = merged((draft) => {
      draft.footer = { ...draft.footer, visible: true, showBrand: false, imageMode: 'background', imageShade: 70, imageFocal: { x: 10, y: 20 } }
    }, withPhoto)

    expect(preview.footer?.image).toEqual({ url: 'http://storage.test/photo/footer', mode: 'background', focalPoint: { x: 10, y: 20 }, shade: 70 })
  })

  it('carries the banner words with the banner photo only, and the highlight with no photo at all', () => {
    const withPhoto = motosPage({ presentationKey: undefined, hero: undefined, footerImage: { url: 'http://storage.test/photo/footer', expiresAt: '2026-12-02T12:00:00Z' } })
    const words = { bannerTitle: ' Título ', bannerText: 'Texto', showHighlight: true, highlightTitle: 'Sob encomenda', highlightText: '', highlightNote: 'Sábados não contam.' }

    const banner = merged((draft) => (draft.footer = { ...draft.footer, ...words, visible: true, showBrand: false, imageMode: 'banner' }), withPhoto)
    const background = merged((draft) => (draft.footer = { ...draft.footer, ...words, visible: true, showBrand: false, imageMode: 'background' }), withPhoto)
    const noPhoto = merged((draft) => (draft.footer = { ...draft.footer, ...words, visible: true, showBrand: false, imageMode: 'banner' }))

    expect(banner.footer?.image).toMatchObject({ mode: 'banner', title: 'Título', text: 'Texto' })
    expect(banner.footer?.highlight).toEqual({ title: 'Sob encomenda', fineprint: 'Sábados não contam.' })
    expect(background.footer?.image).not.toHaveProperty('title')
    expect(noPhoto.footer?.image).toBeUndefined()
    expect(noPhoto.footer?.highlight).toEqual({ title: 'Sob encomenda', fineprint: 'Sábados não contam.' })
  })

  it('draws no highlight without its switch or with only a note, and no footer when it is all that was there', () => {
    const only = { visible: true, showBrand: false, highlightNote: 'Nota' }

    expect(merged((draft) => (draft.footer = { ...draft.footer, ...only, showHighlight: true, highlightTitle: '  ' })).footer).toBeUndefined()
    expect(merged((draft) => (draft.footer = { ...draft.footer, ...only, showHighlight: false, highlightTitle: 'T' })).footer).toBeUndefined()
    expect(merged((draft) => (draft.footer = { ...draft.footer, ...only, showHighlight: true, highlightText: 'T' })).footer?.highlight).toEqual({ text: 'T', fineprint: 'Nota' })
  })

  it('says which targets lead somewhere in the draft', () => {
    const draft = draftFrom(saved)
    draft.sections.build = false

    expect(sectionState(draft, false, { whatsapp: false, photo: false })).toEqual({
      sections: { kits: true, build: false, tracking: true },
      about: false,
      footer: false,
      fit: false,
    })
    expect(sectionState({ ...draft, footer: { ...draft.footer, visible: true } }, true, { whatsapp: false, photo: false })).toMatchObject({ footer: true, fit: true })
  })
})

describe('sameValue', () => {
  it('compares by content, whatever the order of the keys, and keeps arrays ordered', () => {
    expect(sameValue({ a: 1, b: { c: 2, d: 3 } }, { b: { d: 3, c: 2 }, a: 1 })).toBe(true)
    expect(sameValue({ a: [1, 2] }, { a: [2, 1] })).toBe(false)
    expect(sameValue({ a: 1 }, { a: 2 })).toBe(false)
    expect(sameValue(null, { a: 1 })).toBe(false)
    expect(sameValue(null, null)).toBe(true)
  })
})
