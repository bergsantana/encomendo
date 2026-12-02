import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { targetAvailable } from '@encomendo/storefront'
import { describe, expect, it } from 'vitest'

import { dirtyGroups, type Draft, draftFrom, footerRequest, headerRequest, heroRequest, sameValue, sectionState, stripRequest, themeRequest } from './form'
import {
  exportStyle,
  fileTooBig,
  groupProblems,
  maxStyleFileBytes,
  type ParsedStyle,
  parseStyleFile,
  styleChanges,
  styleFileName,
  styleFileText,
  styleGroups,
} from './styleFile'
import { motosPage, page, presetColours } from './testkit'

// The example is read from docs/, so it cannot drift from the format the app reads.
const ironGarageText = readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), '../../../../../../docs/examples/store-style/iron-garage.json'), 'utf8')

const styleKeys = ['motos_cruiser_1', 'motos_cruiser_2', 'motos_sport']
const base = { format: 'encomendo/store-style', version: 1 }

function parse(file: unknown) {
  return parseStyleFile(typeof file === 'string' ? file : JSON.stringify(file), { styleKeys })
}

/** accepted is the style of a file that must pass, so a test reads its groups. */
function accepted(file: unknown): ParsedStyle {
  const result = parse(file)
  if (!result.ok) throw new Error(`refused: ${result.message} ${JSON.stringify(result.problems)}`)
  return result.style
}

function refused(file: unknown) {
  const result = parse(file)
  if (result.ok) throw new Error('the file was accepted')
  return result
}

/** applied is what the draft is after the file, as the store applies it. */
function applied(file: unknown, from: Draft = draftFrom(page())): Draft {
  return { ...from, ...styleChanges(accepted(file), from) }
}

describe('the IRON GARAGE example', () => {
  it('imports with no error and fills every look group', () => {
    const result = parseStyleFile(ironGarageText, { styleKeys })

    expect(result.ok).toBe(true)
    const draft = applied(ironGarageText)
    expect(draft.presentationKey).toBe('motos_cruiser_1')
    expect(draft.theme.preset).toBe('garagem')
    expect(draft.theme.colours).toEqual(presetColours('garagem'))
    expect(draft.header.brand).toBe('name')
    expect(draft.header.links.map((link) => link.label)).toEqual(['Kits', 'Como funciona', 'Acompanhar pedido'])
    expect(draft.header.cart).toBe('icon')
    expect(draft.hero).toMatchObject({ title: 'TRANSFORME SUA SHADOW 600!', cta: 'kits', label: 'ESCOLHER MEU KIT', shade: 40, panel: false })
    expect(draft.strip.items.map((item) => [item.text, item.icon, item.kind])).toEqual([
      ['Videoaulas de instalação', 'video', 'info'],
      ['Suporte direto', 'headset', 'info'],
      ['Grupo exclusivo', 'users', 'info'],
      ['Sem mensalidade', 'calendar', 'info'],
    ])
    expect(draft.footer).toMatchObject({ visible: true, imageMode: 'banner', showHighlight: true, highlightTitle: 'PREPARADO SOB ENCOMENDA', social: [], email: '', phone: '' })
    expect(draft.footer.bannerTitle).toBe('Você recebe orientação. Do início à instalação.')
    expect(styleGroups(accepted(ironGarageText)).map((group) => group.label)).toEqual(['Identidade e cores', 'Cabeçalho', 'Banner principal', 'Faixa', 'Catálogo', 'Rodapé'])
  })

  it('carries no photo, contact data, section switch, filter or Modelo', () => {
    const file = JSON.parse(ironGarageText) as Record<string, unknown>

    expect(Object.keys(file).sort()).toEqual(['catalogDisplay', 'colour', 'footer', 'format', 'header', 'hero', 'presentationKey', 'strip', 'theme', 'version'])
    expect(ironGarageText).not.toMatch(/@|https?:|photo|logo|cover/i)
  })
})

describe('export and import', () => {
  it('a draft written out and read back makes the same requests, group by group', () => {
    const rich = draftFrom(
      motosPage({
        theme: { preset: 'noite', colours: presetColours('noite') },
        header: { brand: 'logo', links: [{ label: 'Kits', target: 'kits' }], cart: 'icon_text', cartLabel: 'Sacola' },
        hero: { title: 'Alta RPM', text: 'Peças', cta: 'build', label: 'Montar', focalPoint: { x: 20, y: 80 }, shade: 30, panel: true },
        strip: {
          visible: false,
          items: [
            { text: 'Entrega', icon: 'truck', kind: 'info' },
            { text: 'Zap', kind: 'link', url: 'https://wa.me/5592991234567' },
            { text: 'Kits', kind: 'button', target: 'kits' },
          ],
        },
        catalogDisplay: { priority: 'installments', showCash: false, showInstallments: true, showInstallmentTotal: false },
        footer: {
          visible: true, showBrand: false, showAbout: true, showContact: true, showSocial: true, showImage: true,
          about: 'Linha um\nLinha dois', email: 'oi@loja.com.br', phone: '92991234567',
          social: [{ network: 'instagram', url: 'https://instagram.com/loja' }, { network: 'site', url: 'https://loja.com.br' }],
          imageMode: 'background', imageFocalPoint: { x: 10, y: 10 }, imageShade: 70, bannerTitle: 'Titulo', bannerText: 'Texto\ncom quebra',
          showHighlight: true, highlightTitle: 'Destaque', highlightText: 'Prazo', highlightNote: 'Nota',
        },
      }),
    )

    const back = applied(styleFileText(rich))

    expect(back.presentationKey).toBe(rich.presentationKey)
    expect(back.colour).toBe(rich.colour)
    expect(sameValue(themeRequest(back.theme), themeRequest(rich.theme))).toBe(true)
    expect(sameValue(headerRequest(back.header), headerRequest(rich.header))).toBe(true)
    expect(sameValue(heroRequest(back.hero), heroRequest(rich.hero))).toBe(true)
    expect(sameValue(stripRequest(back.strip), stripRequest(rich.strip))).toBe(true)
    expect(sameValue(back.catalogDisplay, rich.catalogDisplay)).toBe(true)
    expect(sameValue(footerRequest(back.footer), footerRequest(rich.footer))).toBe(true)
  })

  it('a store that never styled its page writes nulls, and reading them back changes nothing', () => {
    const plain = draftFrom(page())

    const file = exportStyle(plain)

    expect(file).toEqual({ ...base, presentationKey: null, colour: 'grafite', theme: null, header: null, hero: null, strip: null, catalogDisplay: null, footer: null })
    expect(dirtyGroups(applied(styleFileText(plain), plain), page())).toEqual([])
  })

  it('writes two-space JSON ending in a line break, and names the download after the store', () => {
    const text = styleFileText(draftFrom(page()))

    expect(text.startsWith('{\n  "format": "encomendo/store-style",\n  "version": 1,')).toBe(true)
    expect(text.endsWith('}\n')).toBe(true)
    expect(styleFileName('altarpm')).toBe('altarpm-estilo.json')
  })

  it('the example read and written again is the same look', () => {
    const first = applied(ironGarageText)

    const again = applied(styleFileText(first))

    expect(sameValue(exportStyle(again), exportStyle(first))).toBe(true)
  })
})

describe('partial files and null groups', () => {
  it('applies only the groups the file has and leaves the rest of the draft alone', () => {
    const before = draftFrom(motosPage({ hero: { title: 'Antes', cta: 'kits' }, theme: { preset: 'claro', colours: presetColours('claro') } }))

    const after = applied({ ...base, header: { brand: 'name', links: [] } }, before)

    expect(after.header.brand).toBe('name')
    expect(after.hero).toEqual(before.hero)
    expect(after.theme).toEqual(before.theme)
    expect(after.presentationKey).toBe(before.presentationKey)
    expect(styleGroups(accepted({ ...base, header: { brand: 'name', links: [] } })).map((group) => group.id)).toEqual(['cabecalho'])
  })

  it('a group set to null returns to its default, and the theme to Automática', () => {
    const before = draftFrom(
      motosPage({
        theme: { preset: 'noite', colours: presetColours('noite') },
        header: { brand: 'name', links: [{ label: 'Kits', target: 'kits' }], cart: 'icon', cartLabel: 'Carrinho' },
        strip: { visible: false, items: [{ text: 'Entrega', kind: 'info' }] },
        catalogDisplay: { priority: 'installments', showCash: false, showInstallments: true, showInstallmentTotal: true },
        footer: { visible: true, showBrand: true, showAbout: true, showContact: true, showSocial: true, showImage: true, social: [], imageMode: 'banner' },
      }),
    )

    const after = applied({ ...base, presentationKey: null, theme: null, header: null, hero: null, strip: null, catalogDisplay: null, footer: null }, before)

    expect(after.presentationKey).toBe('')
    expect(after.theme.preset).toBe('')
    expect(after.theme.colours).toEqual(before.theme.colours)
    expect(headerRequest(after.header)).toBeNull()
    expect(heroRequest(after.hero)).toBeNull()
    expect(stripRequest(after.strip)).toBeNull()
    expect(footerRequest(after.footer)).toBeNull()
    expect(after.catalogDisplay).toEqual({ priority: 'cash', showCash: true, showInstallments: true, showInstallmentTotal: true })
  })

  it('an empty string is Padrão too, as in the request', () => {
    expect(applied({ ...base, presentationKey: '' }, draftFrom(motosPage())).presentationKey).toBe('')
  })

  it('refuses a file with no group', () => {
    expect(refused(base).message).toBe('Este arquivo de estilo não tem nenhum grupo para aplicar.')
  })
})

describe('what the file is refused for', () => {
  it('is not JSON', () => {
    expect(refused('{ nope').message).toBe('Este arquivo não é um JSON válido.')
    expect(refused('').message).toBe('Este arquivo não é um JSON válido.')
  })

  it('is not a style of Encomendo', () => {
    for (const text of ['[]', '3', 'null', '"x"', '{}', JSON.stringify({ format: 'outro', version: 1 }), JSON.stringify({ version: 1, header: null })]) {
      expect(refused(text).message, text).toBe('Este arquivo não é um estilo do Encomendo.')
    }
  })

  it('has a version this app does not read', () => {
    for (const version of [2, 0, '1', null]) expect(refused({ format: base.format, version, header: null }).message, String(version)).toBe('Esta versão do arquivo de estilo não é suportada.')
    expect(refused({ format: base.format, header: null }).message).toBe('Esta versão do arquivo de estilo não é suportada.')
  })

  it('is over 64 KB, by bytes, not characters', () => {
    const big = JSON.stringify({ ...base, header: null, filler: 'ç'.repeat(maxStyleFileBytes / 2) })

    expect(refused(big).message).toBe('Este arquivo é grande demais. O limite é 64 KB.')
    expect(fileTooBig(maxStyleFileBytes)).toBe(false)
    expect(fileTooBig(maxStyleFileBytes + 1)).toBe(true)
  })

  it('has unknown fields, listed by path, five at most', () => {
    expect(refused({ ...base, foo: 1, header: { brand: 'name', links: [], bar: true } }).message).toBe('Campos desconhecidos: foo, header.bar.')
    const many = refused({ ...base, a: 1, b: 1, c: 1, d: 1, e: 1, f: 1, g: 1 })
    expect(many.message).toBe('Campos desconhecidos: a, b, c, d, e e mais 2.')
    const nested = refused({ ...base, theme: { preset: 'claro', colours: { ...presetColours('claro'), fundo: '#000000' } }, strip: { visible: true, items: [{ text: 'a', kind: 'info', cor: 'red' }] } })
    expect(nested.message).toBe('Campos desconhecidos: theme.colours.fundo, strip.items[0].cor.')
    expect(nested.problems).toEqual([])
  })

  it('has a theme that breaks a contrast rule, under Identidade e cores', () => {
    const colours = { ...presetColours('claro'), text: '#F0F0F0' }

    const result = refused({ ...base, theme: { preset: 'claro', colours } })

    expect(result.message).toBe('O arquivo tem valores que não podem ser usados. Nada foi importado.')
    expect(result.problems.map((problem) => problem.path)).toEqual(['theme.colours.text'])
    expect(result.problems[0]?.message).toContain('Texto principal sobre')
    expect(groupProblems(result.problems).map((group) => group.label)).toEqual(['Identidade e cores'])
  })

  it('has a colour that is not #RRGGBB', () => {
    for (const bad of ['#FFF', 'FFFFFF', 'red', '#GGGGGG', 'rgb(0,0,0)']) {
      const colours = { ...presetColours('claro'), ground: bad }
      expect(refused({ ...base, theme: { preset: 'claro', colours } }).problems, bad).toEqual([{ path: 'theme.colours.ground', message: 'Use uma cor no formato #RRGGBB.' }])
    }
    expect(refused({ ...base, theme: { preset: 'claro', colours: { ...presetColours('claro'), ground: 12 } } }).problems).toEqual([{ path: 'theme.colours.ground', message: 'Use um texto.' }])
  })

  it('writes the colours in lower case and gets them upper case, as the server stores them', () => {
    const colours = Object.fromEntries(Object.entries(presetColours('claro')).map(([role, hex]) => [role, hex.toLowerCase()]))

    expect(applied({ ...base, theme: { preset: 'claro', colours } }).theme.colours).toEqual(presetColours('claro'))
  })

  it('misses a colour, or names an unknown combination', () => {
    const rest: Record<string, string> = { ...presetColours('claro') }
    delete rest.ground

    expect(refused({ ...base, theme: { preset: 'claro', colours: rest } }).problems).toEqual([{ path: 'theme.colours.ground', message: 'Campo obrigatório.' }])
    expect(refused({ ...base, theme: { preset: 'neon', colours: presetColours('claro') } }).problems[0]?.path).toBe('theme.preset')
  })

  it('has a link that is not https, a bad social address or a duplicate network', () => {
    const footer = { visible: true, showBrand: true, showAbout: true, showContact: true, showSocial: true, showImage: true, imageMode: 'banner' }

    const result = refused({
      ...base,
      strip: { visible: true, items: [{ text: 'Zap', kind: 'link', url: 'http://wa.me/1' }] },
      footer: { ...footer, social: [{ network: 'instagram', url: 'https://facebook.com/x' }, { network: 'instagram', url: 'https://instagram.com/x' }, { network: 'site', url: 'javascript:alert(1)' }] },
    })

    expect(result.problems.map((problem) => problem.path)).toEqual(['strip.items[0].url', 'footer.social[0].url', 'footer.social[1].network', 'footer.social[2].url'])
    expect(groupProblems(result.problems).map((group) => group.label)).toEqual(['Faixa', 'Rodapé'])
  })

  it('has more links, strip items or social networks than the page takes', () => {
    const link = { label: 'Kits', target: 'kits' }
    const item = { text: 'Item', kind: 'info' }
    const net = (network: string) => ({ network, url: `https://${network === 'site' ? 'loja.com.br' : `${network}.com`}/x` })

    const result = refused({
      ...base,
      header: { brand: 'name', links: [link, link, link, link] },
      strip: { visible: true, items: [item, item, item, item, item] },
      footer: { visible: true, showBrand: true, showAbout: true, showContact: true, showSocial: true, showImage: true, imageMode: 'banner', social: ['instagram', 'facebook', 'tiktok', 'youtube', 'x', 'linkedin', 'pinterest'].map(net) },
    })

    expect(result.problems.map((problem) => [problem.path, problem.message])).toEqual([
      ['header.links', 'Use até 3 links.'],
      ['strip.items', 'Use até 4 itens.'],
      ['footer.social', 'Use até 6 redes.'],
    ])
  })

  it('has texts that are too long, or empty where a text is needed', () => {
    const result = refused({
      ...base,
      hero: { title: 'x'.repeat(61), label: 'y'.repeat(31) },
      header: { brand: 'name', links: [{ label: '  ', target: 'kits' }] },
    })

    expect(result.problems.map((problem) => problem.path)).toEqual(['header.links[0].label', 'hero.title', 'hero.label'])
    expect(groupProblems(result.problems).map((group) => group.label)).toEqual(['Cabeçalho', 'Banner principal'])
  })

  it('has a value of the wrong type or outside its list', () => {
    const result = refused({
      ...base,
      presentationKey: 7,
      colour: 'rosa',
      header: { brand: 'other', links: [{ label: 'a', target: 'fit' }], cart: 'big' },
      hero: { title: 5, cta: 'home', shade: 90, panel: 'yes', focalPoint: { x: 120, y: 'a' } },
      strip: { visible: 1, items: [{ text: 'a', kind: 'other', icon: 'rocket' }] },
      catalogDisplay: { priority: 'cash', showCash: true, showInstallments: true },
    })

    expect(result.problems.map((problem) => problem.path)).toEqual([
      'presentationKey', 'colour', 'header.brand', 'header.cart', 'header.links[0].target', 'hero.title', 'hero.cta', 'hero.focalPoint.x', 'hero.focalPoint.y', 'hero.shade', 'hero.panel',
      'strip.visible', 'strip.items[0].icon', 'strip.items[0].kind', 'catalogDisplay.showInstallmentTotal',
    ])
  })

  it('names a page style the Modelo of the store does not have', () => {
    expect(refused({ ...base, presentationKey: 'outro_estilo' }).problems).toEqual([{ path: 'presentationKey', message: 'Este estilo de página não existe no Modelo da loja.' }])
    expect(parseStyleFile(JSON.stringify({ ...base, presentationKey: 'motos_sport' }), { styleKeys: [] }).ok).toBe(false)
  })

  it('gives an informative strip item an address, or a link item two destinations', () => {
    const result = refused({
      ...base,
      strip: { visible: true, items: [{ text: 'a', kind: 'info', target: 'kits' }, { text: 'b', kind: 'link', target: 'kits', url: 'https://loja.com.br' }] },
    })

    expect(result.problems.map((problem) => problem.path)).toEqual(['strip.items[0]', 'strip.items[1]'])
    // A link with no destination is the editor's own check.
    expect(refused({ ...base, strip: { visible: true, items: [{ text: 'c', kind: 'button' }] } }).problems.map((problem) => problem.path)).toEqual(['strip.items[0].target'])
  })

  it('applies nothing when one group is fine and another is not', () => {
    const result = parse({ ...base, header: { brand: 'name', links: [] }, hero: { title: 'x'.repeat(61) } })

    expect(result.ok).toBe(false)
  })

  it('does not take what the format never holds: photos, switches, filter, info, PIX, Modelo, publish state', () => {
    for (const key of ['logo', 'cover', 'footerImage', 'sections', 'filterAttributeId', 'info', 'pix', 'template', 'published']) {
      expect(refused({ ...base, header: null, [key]: key === 'sections' ? { kits: false } : 'x' }).message, key).toBe(`Campos desconhecidos: ${key}.`)
    }
  })
})

describe('a link to a section that is off', () => {
  it('imports, and the editor then marks it as hidden', () => {
    const before = draftFrom(page({ sections: { kits: true, build: true, tracking: false } }))

    const after = applied({ ...base, header: { brand: 'name', links: [{ label: 'Acompanhar', target: 'tracking' }] } }, before)

    const state = sectionState(after, false, { whatsapp: false, photo: false })
    expect(after.header.links).toEqual([{ label: 'Acompanhar', target: 'tracking' }])
    expect(targetAvailable('tracking', state)).toBe(false)
    expect(targetAvailable('kits', state)).toBe(true)
  })
})

describe('what a file can hold', () => {
  it('keeps text as text: markup is data, never code', () => {
    const risky = '<img src=x onerror=alert(1)> <script>1</script>'

    const draft = applied({ ...base, hero: { title: 'Olá', text: risky } })

    expect(draft.hero.text).toBe(risky)
    expect(typeof draft.hero.text).toBe('string')
  })

  it('does not let a __proto__ key through to the draft', () => {
    const result = parse('{"format":"encomendo/store-style","version":1,"header":null,"__proto__":{"polluted":true}}')

    expect(result.ok).toBe(false)
    expect(({} as Record<string, unknown>).polluted).toBeUndefined()
  })
})
