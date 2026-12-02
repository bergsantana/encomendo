import { describe, expect, it } from 'vitest'

import { checkHero, dirtyGroups, draftFrom, fitQuestionFor, heroDraft, heroRequest, lookRequest, mergePreview } from './form'
import { genericWords, motoField, motosPage, motoWords, page, previewOf } from './testkit'

describe('fitQuestionFor', () => {
  it('is the Modelo\'s own question for its field, else "Qual {campo}?"', () => {
    expect(fitQuestionFor(motoField, motoWords)).toBe('Qual a sua moto?')
    expect(fitQuestionFor({ ...motoField, name: 'Cor' }, motoWords)).toBe('Qual Cor?')
    expect(fitQuestionFor(motoField, genericWords)).toBe('Qual Moto?')
  })
})

describe('heroDraft', () => {
  it('reads the stored hero, even on a page with no style', () => {
    const saved = page({ hero: { title: 'Alta RPM', cta: 'fit', focalPoint: { x: 10, y: 90 } } })

    expect(heroDraft(saved)).toEqual({ title: 'Alta RPM', text: '', cta: 'fit', focal: { x: 10, y: 90 } })
  })

  it('is empty when the page has no hero', () => {
    expect(heroDraft(page())).toEqual({ title: '', text: '', cta: '', focal: null })
    expect(draftFrom(page()).presentationKey).toBe('')
    expect(draftFrom(motosPage()).presentationKey).toBe('motos_cruiser_2')
  })
})

describe('heroRequest', () => {
  it('trims and leaves out what is empty', () => {
    expect(heroRequest({ title: '  Alta RPM  ', text: '   ', cta: '', focal: null })).toEqual({ title: 'Alta RPM' })
  })

  it('is null when nothing is left', () => {
    expect(heroRequest({ title: ' ', text: '', cta: '', focal: null })).toBeNull()
  })

  it('keeps a point and a button alone', () => {
    expect(heroRequest({ title: '', text: '', cta: 'build', focal: { x: 0, y: 100 } })).toEqual({ cta: 'build', focalPoint: { x: 0, y: 100 } })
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
    draft.hero = { title: '', text: ' ', cta: '', focal: null }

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
  const hero = (title: string, text = '') => ({ title, text, cta: '' as const, focal: null })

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

    expect(dirtyGroups(draft, saved)).toEqual(['aparencia', 'secoes', 'informacoes', 'pagamento'])
  })

  it('sees the colour, the hero and the point as Aparência', () => {
    const colour = draftFrom(saved)
    colour.colour = 'azul'
    const text = draftFrom(saved)
    text.hero.text = 'Outro texto'
    const point = draftFrom(saved)
    point.hero.focal = null

    expect([colour, text, point].map((draft) => dirtyGroups(draft, saved))).toEqual([['aparencia'], ['aparencia'], ['aparencia']])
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
      draft.hero = { title: '  Alta RPM ', text: ' Peças ', cta: 'kits', focal: { x: 30, y: 60 } }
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

  it('keeps the fit button when a filter is drafted, labelled by the page\'s question', () => {
    const { page: preview } = merged((draft) => {
      draft.presentationKey = 'motos_cruiser_1'
      draft.hero.cta = 'fit'
      draft.sections.filterAttributeId = motoField.id
    })

    expect(preview.hero?.cta).toBe('fit')
    expect(preview.filter?.question).toBe('Qual a sua moto?')
  })

  it('drops catalog photos and keeps the whole catalog', () => {
    const { catalog } = merged(() => undefined)

    expect(catalog.items).toHaveLength(1)
    expect(catalog.items[0]?.photos).toEqual([])
    expect(catalog.kits[0]?.photos).toEqual([])
  })
})
