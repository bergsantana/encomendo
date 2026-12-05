import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import type { Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { closeApps, field, link, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { button, group, problem } from '../catalogo/testkit'
import { type Backend, motoField, motos, motoWords, motosPage, page, presetColours, previewOf as previewPage, serve } from './testkit'
import { waitFor } from '../../testing/waits'
import PortalPreview from './components/PortalPreview.vue'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const builder: Permission[] = ['portal:write', 'catalog:read', 'order:read', 'settings:read']
const owner: Permission[] = [...builder, 'settings:write']

const signedInAs = (role: 'owner' | 'admin' | 'staff' | 'viewer', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

/** use answers the reads and writes of Página da loja; `extra` handlers go first, so a test can change one answer. */
function use(backend: Backend = {}, ...extra: Parameters<typeof server.use>) {
  const kit = serve(backend)
  server.use(...extra, ...kit.handlers)
  return kit
}

async function openPortal(ready = 'altarpm.encomendo.com.br') {
  const app = await openApp('/pagina-da-loja')
  await waitFor(() => expect(app.wrapper.text()).toContain(ready))
  await waitFor(() => expect(app.wrapper.text()).toContain('Prévia: mostra só o que está marcado No portal.'))
  return app
}

/** tab opens one tab of the builder by its name. */
async function tab(wrapper: VueWrapper, name: string) {
  const found = wrapper.findAll('[role=tab]').find((candidate) => candidate.text() === name)
  if (found === undefined) throw new Error(`no tab ${name}`)
  await found.trigger('click')
  await flushPromises()
}

/** previewOf is the picture of the store page, named as an image. */
function previewOf(wrapper: VueWrapper) {
  const found = wrapper.findAll('[role=img]').find((image) => image.attributes('aria-label') === 'Prévia da página da loja')
  if (found === undefined) throw new Error('no preview')
  return found
}

/** extras are the "Mais informações" groups, named "Informação 1", "Informação 2" and so on. */
const extras = (wrapper: VueWrapper) => wrapper.findAll('fieldset').filter((fieldset) => /^Informação \d$/.test(fieldset.find('legend')?.text() ?? ''))

const dialog = (wrapper: VueWrapper) => wrapper.get('[role=dialog]')
const alerts = (wrapper: VueWrapper) => wrapper.findAll('[role=alert]').map((alert) => alert.text())

beforeEach(() => {
  signedInAs('owner', owner)
})

describe('the Página da loja menu entry and route', () => {
  it('sits between Financeiro and Equipe for a role with portal:write', async () => {
    signedInAs('owner', [...owner, 'finance:read', 'members:manage'])
    use()
    const { wrapper } = await openPortal()

    const entries = wrapper.findAll('nav a.menu-link').map((a) => a.text())
    expect(entries.indexOf('Página da loja')).toBe(entries.indexOf('Financeiro') + 1)
    expect(entries.indexOf('Equipe')).toBe(entries.indexOf('Página da loja') + 1)
    expect(link(wrapper, 'Página da loja').attributes('href')).toBe('/pagina-da-loja')
  })

  it('is not in the menu for a role without portal:write', async () => {
    signedInAs('staff', ['order:read'])
    use()
    const { wrapper } = await openApp('/hoje')
    await flushPromises()

    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).not.toContain('Página da loja')
  })
})

describe('the top of the page', () => {
  it('shows the address, whether the page is published, and the tabs', async () => {
    use()
    const { wrapper } = await openPortal()

    expect(wrapper.get('h1').text()).toBe('Página da loja')
    expect(wrapper.text()).toContain('Em preparação')
    expect(wrapper.findAll('[role=tab]').map((t) => t.text())).toEqual(['Modelo', 'Identidade e cores', 'Cabeçalho', 'Banner principal', 'Faixa', 'Catálogo', 'Rodapé', 'Informações', 'Pagamento'])
    expect(button(wrapper, 'Publicar').exists()).toBe(true)
  })

  it('gives the top buttons different weights: Publicar primary, Ver prévia secondary, Copiar and Tirar do ar quiet with an icon', async () => {
    use()
    const { wrapper } = await openPortal()

    expect(button(wrapper, 'Publicar').classes()).toContain('enc-button--primary')
    expect(button(wrapper, 'Ver prévia').classes()).toContain('enc-button--secondary')
    const copy = button(wrapper, 'Copiar')
    expect(copy.classes()).toContain('enc-button--quiet')
    expect(copy.get('svg').attributes('aria-hidden')).toBe('true')
    expect(copy.attributes('aria-label')).toBeUndefined()
  })

  it('shows Tirar do ar as a quiet button with an icon, after the other buttons, once published', async () => {
    use({ page: page({ published: true }) })
    const { wrapper } = await openPortal()

    const down = button(wrapper, 'Tirar do ar')
    expect(down.classes()).toContain('enc-button--quiet')
    expect(down.get('svg').attributes('aria-hidden')).toBe('true')
    expect(wrapper.findAll('.enc-page-header__actions button').map((control) => control.text())).not.toContain('Publicar')
    // One group, in reading order: the address first, the publication action last, apart from "Ver prévia" (shown only below 901 px).
    expect(wrapper.findAll('.enc-page-header__actions > *').map((control) => control.text())).toEqual(['Abrir', 'Copiar', 'Ver prévia', 'Tirar do ar'])
  })

  it('opens the address outside, with no way back to this page', async () => {
    use({ page: page({ published: true }) })
    const { wrapper } = await openPortal()

    const open = link(wrapper, 'Abrir')
    expect(open.attributes('href')).toBe('https://altarpm.encomendo.com.br')
    expect(open.attributes('target')).toBe('_blank')
    expect(open.attributes('rel')).toBe('noopener')
    expect(wrapper.text()).toContain('No ar')
    expect(button(wrapper, 'Tirar do ar').exists()).toBe(true)
  })

  it('copies the address and says so', async () => {
    use()
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { wrapper } = await openPortal()

    await button(wrapper, 'Copiar').trigger('click')
    await flushPromises()

    expect(writeText).toHaveBeenCalledWith('https://altarpm.encomendo.com.br')
    expect(wrapper.text()).toContain('Endereço copiado.')
  })

  it('says why the page did not load, and tries again', async () => {
    let fail = true
    use({}, http.get('*/api/v1/admin/portal', () => (fail ? problem(500, 'internal', 'Erro') : HttpResponse.json(page()))))
    const { wrapper } = await openApp('/pagina-da-loja')
    await waitFor(() => expect(alerts(wrapper).join(' ')).toContain('O servidor não respondeu. Tente de novo em instantes.'))

    fail = false
    await button(wrapper, 'Tentar de novo').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('altarpm.encomendo.com.br'))
  })
})

describe('Modelo', () => {
  it('lists the templates with their words and marks the one in use', async () => {
    use()
    const { wrapper } = await openPortal()

    expect(wrapper.get('#panel-modelo h2').text()).toBe('Modelo do negócio')
    expect(wrapper.get('#panel-modelo').text()).toContain('O modelo muda as palavras da loja, como Peças, Produtos ou Módulos. A aparência da página é o estilo, em Identidade e cores.')
    const cards = wrapper.findAll('#panel-modelo li')
    expect(cards.map((card) => card.get('h3').text())).toEqual(['Genérico', 'Motos'])
    expect(cards[0]?.text()).toContain('Itens · Montagem')
    expect(cards[0]?.text()).toContain('Em uso')
    expect(cards[1]?.text()).toContain('Peças · Moto · Instalação')
  })

  it('asks before changing the words, and Voltar changes nothing', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()

    await button(wrapper, 'Usar este modelo').trigger('click')
    expect(dialog(wrapper).text()).toContain('Usar o modelo Motos?')
    expect(dialog(wrapper).text()).toContain('As palavras da loja passam a ser Peças, Moto e Instalação. As categorias e o campo Moto que faltam são criados; nada é apagado.')
    await button(dialog(wrapper), 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(seen.writes).toEqual([])
  })

  it('uses the template, shows its words everywhere and offers the suggested status list', async () => {
    const { seen } = use({ words: motoWords, attributes: [motoField] })
    const { wrapper } = await openPortal()

    await button(wrapper, 'Usar este modelo').trigger('click')
    await button(dialog(wrapper), 'Usar modelo').trigger('click')
    await flushPromises()

    expect(seen.writes[0]).toEqual({ name: 'template', body: { key: 'motos', version: 1 } })
    expect(wrapper.text()).toContain('Modelo Motos em uso.')
    expect(wrapper.text()).toContain('Este modelo sugere a lista de status Pronta entrega. Você pode trocar em Configurações.')
    expect(link(wrapper, 'Ir para Configurações').attributes('href')).toBe('/configuracoes')
    // The words reach the preview at once.
    expect(previewOf(wrapper).text()).toContain('Escolha peça por peça.')
  })

  it('offers the suggested status list without the link to Configurações to a role that cannot open it', async () => {
    signedInAs('admin', builder)
    use({ words: motoWords })
    const { wrapper } = await openPortal()

    await button(wrapper, 'Usar este modelo').trigger('click')
    await button(dialog(wrapper), 'Usar modelo').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Este modelo sugere a lista de status Pronta entrega.')
    expect(() => link(wrapper, 'Ir para Configurações')).toThrow('no link')
  })

  it('says another person saved first, and Recarregar reads the page again', async () => {
    use({}, http.put('*/api/v1/admin/portal/template', () => problem(409, 'version_conflict', 'Conflito')))
    const { wrapper } = await openPortal()

    await button(wrapper, 'Usar este modelo').trigger('click')
    await button(dialog(wrapper), 'Usar modelo').trigger('click')
    await flushPromises()

    expect(alerts(wrapper).join(' ')).toContain('Outra pessoa alterou esta página. Recarregue para ver a versão atual.')
    await button(wrapper, 'Recarregar').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })
})

describe('Identidade e cores and Banner principal', () => {
  const jpeg = (size = 10, type = 'image/jpeg') => {
    const file = new File(['x'], 'logo.jpg', { type })
    Object.defineProperty(file, 'size', { value: size })
    return file
  }

  async function choose(wrapper: VueWrapper, label: string, file: File) {
    const input = field(wrapper, label)
    Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
    await input.trigger('change')
    await flushPromises()
    await waitFor(() => expect(wrapper.text()).not.toContain('Enviando a foto…'))
  }

  it('offers the ten swatches by name with the current one chosen', async () => {
    use({ page: page({ colour: 'vinho' }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Identidade e cores')

    const names = wrapper.findAll('.swatch').map((swatch) => swatch.text())
    expect(names).toEqual(['Grafite', 'Azul', 'Verde', 'Vinho', 'Laranja queimado', 'Petróleo', 'Roxo', 'Marrom', 'Oliva', 'Índigo'])
    expect((field(wrapper, 'Vinho').element as HTMLInputElement).checked).toBe(true)
  })

  it('shows the colour in the preview before saving, then saves it', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Identidade e cores')

    await field(wrapper, 'Azul').setValue(true)
    expect(wrapper.get('.screen').attributes('style')).toContain('#1F4E8C')
    expect(seen.writes).toEqual([])

    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]).toEqual({ name: 'look', body: { colour: 'azul', version: 1 } })
    expect(wrapper.text()).toContain('Página da loja salva.')
  })

  it('uploads the logo, shows it, and removes it', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Identidade e cores')

    await choose(wrapper, 'Enviar logo', jpeg())
    expect(wrapper.get('img[alt="Logo atual"]').attributes('src')).toBe('http://storage.test/photo/logo')
    expect(seen.writes[0]).toEqual({ name: 'photo:logo', body: { key: 't/x/portal/logo/k1', version: 1 } })

    await button(wrapper, 'Remover logo').trigger('click')
    await flushPromises()
    expect(seen.writes[1]).toEqual({ name: 'photo:logo', body: { key: null, version: 2 } })
    expect(wrapper.find('img[alt="Logo atual"]').exists()).toBe(false)
  })

  it('uploads the cover with its own words', async () => {
    use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Banner principal')

    expect(wrapper.text()).toContain('Larga, com pelo menos 1200 × 400 px.')
    await choose(wrapper, 'Enviar foto de capa', jpeg())

    expect(wrapper.find('img[alt="Foto de capa atual"]').exists()).toBe(true)
    expect(field(wrapper, 'Trocar foto de capa').element).toBeInstanceOf(HTMLInputElement)
  })

  it.each([
    ['a file over 5 MB', jpeg(6 * 1024 * 1024), null, 'Esta foto passa de 5 MB.'],
    ['a file that is not a JPEG, PNG or WebP', jpeg(10, 'image/gif'), null, 'Use uma foto JPEG, PNG ou WebP.'],
    ['a photo the server refuses', jpeg(), problem(400, 'photo_invalid', 'Foto inválida'), 'Use uma foto JPEG, PNG ou WebP de até 5 MB.'],
    ['a photo that was never uploaded', jpeg(), problem(400, 'photo_not_uploaded', 'Foto não enviada'), 'A foto não foi enviada. Tente de novo.'],
  ])('says so for %s', async (_name, file, refusal, message) => {
    use({}, ...(refusal === null ? [] : [http.put('*/api/v1/admin/portal/photos/:slot', () => refusal)]))
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Identidade e cores')

    await choose(wrapper, 'Enviar logo', file)

    expect(alerts(wrapper).join(' ')).toContain(message)
  })

  it('says the photo was not sent when storage refuses it', async () => {
    use({}, http.put('http://storage.test/up/:slot', () => new HttpResponse(null, { status: 403 })))
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Identidade e cores')

    await choose(wrapper, 'Enviar logo', jpeg())

    expect(alerts(wrapper).join(' ')).toContain('A foto não foi enviada. Tente de novo.')
  })
})

describe('Catálogo', () => {
  it('shows the switches with the store words in the hints', async () => {
    use({ words: motoWords })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    // The words of the template reach the builder once the layout has read them.
    await waitFor(() => expect(wrapper.text()).toContain('O cliente escolhe peça por peça.'))
    expect(wrapper.text()).toContain('Kits montados por você, com preço fechado.')
    expect(wrapper.text()).toContain('Campo para o cliente abrir o pedido pelo link.')
    expect((field(wrapper, 'Acompanhar pedido').element as HTMLInputElement).checked).toBe(true)
  })

  it('does not call the API with both Kits prontos and Monte o seu off', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    await field(wrapper, 'Kits prontos').setValue(false)
    await field(wrapper, 'Monte o seu').setValue(false)
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Deixe Kits prontos ou Monte o seu ligado.')
    expect(seen.writes).toEqual([])
  })

  it('shows the same message when the server refuses it', async () => {
    use({}, http.put('*/api/v1/admin/portal/sections', () => problem(400, 'invalid', 'Inválido', { errors: [{ field: 'sections', message: 'Deixe Kits prontos ou Monte o seu ligado.' }] })))
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(alerts(wrapper).join(' ')).toContain('Deixe Kits prontos ou Monte o seu ligado.')
  })

  it('saves the switches and the filter of the page', async () => {
    const { seen } = use({ attributes: [motoField] })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    await field(wrapper, 'Acompanhar pedido').setValue(false)
    await field(wrapper, 'Filtro da página').setValue(motoField.id)
    expect(wrapper.text()).toContain('O cliente escolhe primeiro: Moto.')
    // The preview asks the question before anything is saved.
    expect(previewOf(wrapper).text()).toContain('Qual Moto?')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]).toEqual({
      name: 'sections',
      body: { sections: { kits: true, build: true, tracking: false }, filterAttributeId: motoField.id, version: 1 },
    })
    expect(wrapper.text()).toContain('Página da loja salva.')
  })

  it('offers Nenhum, and saves it as no filter', async () => {
    const { seen } = use({ attributes: [motoField], page: page({ filterAttributeId: motoField.id }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    await field(wrapper, 'Filtro da página').setValue('')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]?.body.filterAttributeId).toBeNull()
  })
})

describe('the installment choices and the Asaas account', () => {
  it('keeps the installment choices off while the account is not approved', async () => {
    use({ page: page({ onlinePaymentApproved: false }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    expect((field(wrapper, 'Mostrar parcelas').element as HTMLInputElement).disabled).toBe(true)
  })

  it('turns them on when the page says the account is approved, and saves the choice with the page', async () => {
    const { seen } = use({ page: page({ onlinePaymentApproved: true }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    expect((field(wrapper, 'Mostrar parcelas').element as HTMLInputElement).disabled).toBe(false)
    await field(wrapper, 'Mostrar parcelas').setValue(false)
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]?.name).toBe('sections')
    expect(JSON.stringify(seen.writes[0]?.body)).toContain('"showInstallments":false')
  })
})

describe('Informações', () => {
  it('shows the store WhatsApp as people write it, with the way to change it in Configurações', async () => {
    use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    await waitFor(() => expect(wrapper.text()).toContain('(92) 99123-4567'))
    expect(link(wrapper, 'Alterar em Configurações').attributes('href')).toBe('/configuracoes')
  })

  it('hides that link from a role that cannot open Configurações', async () => {
    signedInAs('admin', builder)
    use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    expect(() => link(wrapper, 'Alterar em Configurações')).toThrow('no link')
  })

  it('shows the description in the preview before saving, and saves it trimmed', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    await field(wrapper, 'Descrição curta').setValue('  Bancos e guidões  ')
    await field(wrapper, 'Horário').setValue('Seg a sex, 9h às 18h')
    expect(previewOf(wrapper).text()).toContain('Bancos e guidões')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]).toEqual({ name: 'info', body: { info: { description: 'Bancos e guidões', hours: 'Seg a sex, 9h às 18h', extra: [] }, version: 1 } })
    expect(wrapper.text()).toContain('Página da loja salva.')
  })

  it.each([
    ['Descrição curta', 'x'.repeat(161), 'Use até 160 caracteres.'],
    ['Horário', 'x'.repeat(121), 'Use até 120 caracteres.'],
    ['Endereço para retirada', 'x'.repeat(201), 'Use um endereço de até 200 caracteres.'],
  ])('refuses %s that is too long before calling the API', async (label, text, message) => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    await field(wrapper, label).setValue(text)
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain(message)
    expect(alerts(wrapper).join(' ')).toContain('Confira os campos destacados.')
    expect(seen.writes).toEqual([])
  })

  it('asks for the title and the text of each extra, and adds at most five', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    await button(wrapper, 'Adicionar informação').trigger('click')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Informe o título.')
    expect(wrapper.text()).toContain('Informe o texto.')
    expect(seen.writes).toEqual([])

    for (let n = 0; n < 4; n += 1) await button(wrapper, 'Adicionar informação').trigger('click')
    expect(extras(wrapper)).toHaveLength(5)
    expect(button(wrapper, 'Adicionar informação').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('Use até 5 informações.')
  })

  it('refuses a title or a text that is too long', async () => {
    use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    await button(wrapper, 'Adicionar informação').trigger('click')
    const extra = group(wrapper, 'Informação 1')
    await field(extra, 'Título').setValue('t'.repeat(31))
    await field(extra, 'Texto').setValue('x'.repeat(301))
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Use um título de até 30 caracteres.')
    expect(wrapper.text()).toContain('Use um texto de até 300 caracteres.')
  })

  it('saves an extra, and removes it', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    await button(wrapper, 'Adicionar informação').trigger('click')
    const extra = group(wrapper, 'Informação 1')
    await field(extra, 'Título').setValue('Garantia')
    await field(extra, 'Texto').setValue('Seis meses')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()
    expect(seen.writes[0]?.body.info).toEqual({ extra: [{ title: 'Garantia', text: 'Seis meses' }] })
    expect(previewOf(wrapper).text()).toContain('Garantia')

    await button(wrapper, 'Remover informação 1').trigger('click')
    expect(extras(wrapper)).toHaveLength(0)
  })

  it('puts the server message next to the field it is about', async () => {
    use({}, http.put('*/api/v1/admin/portal/info', () => problem(400, 'invalid', 'Inválido', { errors: [{ field: 'info.hours', message: 'Escreva em uma linha só, sem quebras de linha.' }] })))
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(alerts(wrapper).join(' ')).toContain('Confira os campos destacados.')
    expect(wrapper.text()).toContain('Escreva em uma linha só, sem quebras de linha.')
  })
})

describe('Pagamento', () => {
  it('explains where the key shows up and warns who will see it', async () => {
    use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Pagamento')

    expect(wrapper.text()).toContain('Aparece para o cliente depois do pedido, com o valor do sinal. O Encomendo não recebe pagamentos; você registra o sinal no pedido.')
    expect(wrapper.text()).toContain('Quem fizer um pedido vê esta chave e o nome de quem recebe. Prefira uma chave aleatória ou o CNPJ.')
    const kinds = Array.from((field(wrapper, 'Tipo').element as HTMLSelectElement).options).map((option) => option.text)
    expect(kinds).toEqual(['CPF', 'CNPJ', 'E-mail', 'Telefone', 'Chave aleatória'])
  })

  it('says the page shows the Asaas Pix and not this key once the account is approved, and only then', async () => {
    const note = 'Com a conta do Asaas aprovada, a página da loja mostra o Pix do Asaas e não esta chave.'
    use({ page: page({ onlinePaymentApproved: true }) })
    const approved = await openPortal()
    await tab(approved.wrapper, 'Pagamento')
    expect(approved.wrapper.text()).toContain(note)
    approved.wrapper.unmount()

    use({ page: page({ onlinePaymentApproved: false }) })
    const notYet = await openPortal()
    await tab(notYet.wrapper, 'Pagamento')
    expect(notYet.wrapper.text()).not.toContain(note)
  })

  it('saves the key with its type and the receiver', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Pagamento')

    await field(wrapper, 'Tipo').setValue('cnpj')
    await field(wrapper, 'Chave').setValue('11.222.333/0001-81')
    await field(wrapper, 'Nome de quem recebe').setValue('Alta RPM')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]).toEqual({ name: 'pix', body: { pix: { kind: 'cnpj', key: '11.222.333/0001-81', receiver: 'Alta RPM' }, version: 1 } })
    expect(wrapper.text()).toContain('Página da loja salva.')
  })

  it('removes the key when it is left empty', async () => {
    const { seen } = use({ page: page({ pix: { kind: 'email', key: 'loja@altarpm.com.br' } }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Pagamento')
    expect((field(wrapper, 'Chave').element as HTMLInputElement).value).toBe('loja@altarpm.com.br')

    await field(wrapper, 'Chave').setValue('')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]?.body.pix).toBeNull()
  })

  it('shows what the server says about the key next to it', async () => {
    use({}, http.put('*/api/v1/admin/portal/pix', () => problem(400, 'invalid', 'Inválido', { errors: [{ field: 'pix.key', message: 'Confira o CPF.' }] })))
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Pagamento')

    await field(wrapper, 'Tipo').setValue('cpf')
    await field(wrapper, 'Chave').setValue('123')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Confira o CPF.')
    expect(alerts(wrapper).join(' ')).toContain('Confira os campos destacados.')
  })

  it('refuses a receiver name over 60 characters', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Pagamento')

    await field(wrapper, 'Nome de quem recebe').setValue('n'.repeat(61))
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Use um nome de até 60 caracteres.')
    expect(seen.writes).toEqual([])
  })
})

describe('Publicar and Tirar do ar', () => {
  it('asks first, naming the address, and Voltar publishes nothing', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()

    await button(wrapper, 'Publicar').trigger('click')
    expect(dialog(wrapper).text()).toContain('Publicar a página da loja?')
    expect(dialog(wrapper).text()).toContain('Ela fica aberta para qualquer pessoa em altarpm.encomendo.com.br.')
    await button(dialog(wrapper), 'Voltar').trigger('click')

    expect(seen.writes).toEqual([])
    expect(wrapper.text()).toContain('Em preparação')
  })

  it('publishes and shows the page as No ar', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()

    await button(wrapper, 'Publicar').trigger('click')
    await button(dialog(wrapper), 'Publicar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]).toEqual({ name: 'publish', body: { version: 1 } })
    expect(wrapper.text()).toContain('Página publicada.')
    expect(wrapper.text()).toContain('No ar')
    expect(button(wrapper, 'Tirar do ar').exists()).toBe(true)
  })

  it('is refused with nothing marked No portal, and leads to Catálogo', async () => {
    use({}, http.post('*/api/v1/admin/portal/publish', () => problem(409, 'nothing_published', 'Nada publicado')))
    const { wrapper } = await openPortal()

    await button(wrapper, 'Publicar').trigger('click')
    await button(dialog(wrapper), 'Publicar').trigger('click')
    await flushPromises()

    expect(alerts(wrapper).join(' ')).toContain('Marque ao menos um item ou kit No portal antes de publicar.')
    expect(link(wrapper, 'Ir para Catálogo').attributes('href')).toBe('/catalogo')
    expect(wrapper.text()).toContain('Em preparação')
    expect(wrapper.text()).not.toContain('Página publicada.')
  })

  it('takes the page down after asking, and says the order links keep working', async () => {
    const { seen } = use({ page: page({ published: true }) })
    const { wrapper } = await openPortal()

    await button(wrapper, 'Tirar do ar').trigger('click')
    expect(dialog(wrapper).text()).toContain('Tirar a página do ar?')
    expect(dialog(wrapper).text()).toContain('Os clientes veem Loja em preparação. Os links de pedidos continuam funcionando.')
    await button(dialog(wrapper), 'Tirar do ar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]).toEqual({ name: 'unpublish', body: { version: 1 } })
    expect(wrapper.text()).toContain('Página fora do ar.')
    expect(wrapper.text()).toContain('Em preparação')
  })

  it('says another person saved first, with Recarregar', async () => {
    use({}, http.post('*/api/v1/admin/portal/publish', () => problem(409, 'version_conflict', 'Conflito')))
    const { wrapper } = await openPortal()

    await button(wrapper, 'Publicar').trigger('click')
    await button(dialog(wrapper), 'Publicar').trigger('click')
    await flushPromises()

    expect(alerts(wrapper).join(' ')).toContain('Outra pessoa alterou esta página. Recarregue para ver a versão atual.')
    expect(button(wrapper, 'Recarregar').exists()).toBe(true)
  })

  it('says it is the server when the call fails', async () => {
    use({}, http.post('*/api/v1/admin/portal/publish', () => problem(500, 'internal', 'Erro')))
    const { wrapper } = await openPortal()

    await button(wrapper, 'Publicar').trigger('click')
    await button(dialog(wrapper), 'Publicar').trigger('click')
    await flushPromises()

    expect(alerts(wrapper).join(' ')).toContain('O servidor não respondeu. Tente de novo em instantes.')
  })
})

describe('the preview', () => {
  it('draws the Padrão home at phone width, with no photo from the store host', async () => {
    use()
    const { wrapper } = await openPortal()

    const preview = previewOf(wrapper)
    expect(preview.text()).toContain('Alta RPM')
    expect(preview.text()).toContain('Kits prontos')
    expect(preview.text()).toContain('Monte o seu')
    expect(preview.findAll('img').map((img) => img.attributes('src'))).not.toContain('/api/v1/store/photos/p2')
  })

  it('draws the drafted style with the published catalog and an empty order, before saving', async () => {
    use({ page: motosPage({ presentationKey: undefined, hero: undefined }), templates: [motos], attributes: [motoField], words: motoWords })
    const { wrapper } = await openPortal()
    expect(previewOf(wrapper).find('[data-presentation]').exists()).toBe(false)
    await tab(wrapper, 'Identidade e cores')

    await field(wrapper, 'Custom').setValue(true)
    await flushPromises()

    const preview = previewOf(wrapper)
    expect(preview.get('[data-presentation]').attributes('data-presentation')).toBe('motos_cruiser_1')
    expect(preview.text()).toContain('Guidão baixo')
    expect(preview.text()).toContain('Seu pedido está vazio')
  })

  it('opens full screen from "Ver prévia" and closes with Fechar', async () => {
    use()
    const { wrapper } = await openPortal()

    await button(wrapper, 'Ver prévia').trigger('click')
    expect(dialog(wrapper).text()).toContain('Monte o seu')
    await button(dialog(wrapper), 'Fechar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('says when it cannot be read, and the form still works', async () => {
    use({}, http.get('*/api/v1/admin/portal/preview', () => problem(500, 'internal', 'Erro')))
    const { wrapper } = await openApp('/pagina-da-loja')
    await waitFor(() => expect(wrapper.text()).toContain('Não foi possível carregar a prévia.'))

    await tab(wrapper, 'Pagamento')
    expect(field(wrapper, 'Chave').element).toBeInstanceOf(HTMLInputElement)
  })
})

describe('the workspace', () => {
  const frames = (wrapper: VueWrapper) => wrapper.findAllComponents(PortalPreview).map((preview) => preview.props('device'))

  it('shows no device choice below 1360 px and draws the preview as a phone', async () => {
    use()
    const { wrapper } = await openPortal()

    expect(wrapper.find('[role=group][aria-label="Tamanho da prévia"]').exists()).toBe(false)
    expect(frames(wrapper)).toEqual(['phone'])
    await button(wrapper, 'Ver prévia').trigger('click')
    expect(frames(wrapper)).toEqual(['phone', 'phone'])
  })

  it('names the style in use and keeps it apart from the live state', async () => {
    use({ page: motosPage({ published: true }), templates: [motos], attributes: [motoField], words: motoWords })
    const { wrapper } = await openPortal()

    expect(wrapper.text()).toContain('Estilo da página: Clássica')
    expect(wrapper.text()).toContain('No ar')
  })

  it('says Alterações não salvas for an edited field, still No ar, and Página da loja salva. after saving', async () => {
    use({ page: page({ published: true }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    await field(wrapper, 'Horário').setValue('Seg a sex')
    expect(wrapper.get('.save-state').text()).toBe('Alterações não salvas')
    expect(wrapper.text()).toContain('No ar')

    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()
    expect(wrapper.get('.save-state').text()).toBe('Página da loja salva.')
    expect(wrapper.findAll('[role=status]').filter((status) => status.text() === 'Página da loja salva.')).toHaveLength(1)
  })

  it('opens the preview as a sheet and keeps an unsaved Título da capa and the group when it closes, giving focus back to "Ver prévia"', async () => {
    use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Banner principal')
    await field(wrapper, 'Título').setValue('Peças para a sua moto')
    const open = button(wrapper, 'Ver prévia')
    ;(open.element as HTMLElement).focus()

    await open.trigger('click')
    const sheet = dialog(wrapper)
    expect(sheet.attributes('aria-labelledby')).toBeTruthy()
    expect(sheet.text()).toContain('Prévia da página')
    await button(sheet, 'Fechar').trigger('click')
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Banner principal')
    expect((field(wrapper, 'Título').element as HTMLInputElement).value).toBe('Peças para a sua moto')
    expect(wrapper.get('.save-state').text()).toBe('Alterações não salvas')
    expect(document.activeElement).toBe(open.element)
  })

  it('explains the preview before the frame: what it shows and that a click edits', async () => {
    use()
    const { wrapper } = await openPortal()

    const hint = wrapper.get('aside .hint')
    expect(hint.text()).toBe('Prévia: mostra só o que está marcado No portal. Clique em uma parte da prévia para editá-la.')
    expect(hint.element.compareDocumentPosition(previewOf(wrapper).element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('puts the open group on one sheet titled by its name, labelled by its tab', async () => {
    use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Informações')

    const panel = wrapper.get('[role=tabpanel]')
    expect(panel.classes()).toContain('enc-section--surface')
    expect(panel.get('h2').text()).toBe('Informações')
    expect(panel.attributes('aria-labelledby')).toBe('tab-informacoes')
    expect(wrapper.findAll('[role=tabpanel]')).toHaveLength(1)
  })

  it('lays the groups out as a horizontal list below 1360 px', async () => {
    use()
    const { wrapper } = await openPortal()

    expect(wrapper.get('[role=tablist]').attributes('aria-orientation')).toBe('horizontal')
  })

  describe('at 1360 px and up', () => {
    /** stubWidth fakes `matchMedia` and returns the function that moves the window across 1360 px. */
    const stubWidth = (initial: boolean) => {
      let matches = initial
      const listeners = new Set<(event: MediaQueryListEvent) => void>()
      window.matchMedia = ((query: string) => ({
        get matches() {
          return matches
        },
        media: query,
        addEventListener: (_: string, listener: (event: MediaQueryListEvent) => void) => listeners.add(listener),
        removeEventListener: (_: string, listener: (event: MediaQueryListEvent) => void) => listeners.delete(listener),
      })) as unknown as typeof window.matchMedia
      return (next: boolean) => {
        matches = next
        for (const listener of listeners) listener({ matches: next } as MediaQueryListEvent)
      }
    }
    afterEach(() => {
      // @ts-expect-error jsdom has no matchMedia; remove the stub so other tests see none.
      delete window.matchMedia
    })

    it('makes the groups a vertical rail moved with ArrowDown and ArrowUp', async () => {
      stubWidth(true)
      use()
      const { wrapper } = await openPortal()

      expect(wrapper.get('[role=tablist]').attributes('aria-orientation')).toBe('vertical')
      await wrapper.get('#tab-modelo').trigger('keydown', { key: 'ArrowDown' })
      await flushPromises()
      expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Identidade e cores')
      await wrapper.get('#tab-identidade').trigger('keydown', { key: 'ArrowUp' })
      await flushPromises()
      expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Modelo')
    })

    it('shows the Celular frame to begin with, and Computador when asked, in the inline preview only', async () => {
      stubWidth(true)
      use()
      const { wrapper } = await openPortal()
      expect(frames(wrapper)).toEqual(['phone'])
      expect(button(wrapper, 'Celular').attributes('aria-pressed')).toBe('true')

      await button(wrapper, 'Computador').trigger('click')
      expect(frames(wrapper)).toEqual(['desktop'])
      expect(button(wrapper, 'Computador').attributes('aria-pressed')).toBe('true')

      // The full-screen sheet is the phone, whatever the toolbar chose.
      await button(wrapper, 'Ver prévia').trigger('click')
      expect(frames(wrapper)).toEqual(['desktop', 'phone'])
    })

    it('puts Computador and Celular in the preview panel, after its title and before the frame, not in the page head', async () => {
      stubWidth(true)
      use()
      const { wrapper } = await openPortal()

      const panel = wrapper.get('aside .preview-panel')
      expect(panel.get('h2').text()).toBe('Prévia da loja')
      const group = panel.get('[role=group][aria-label="Tamanho da prévia"]')
      expect(group.element.compareDocumentPosition(panel.get('[role=img]').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      expect(wrapper.get('.enc-page-header').find('[role=group]').exists()).toBe(false)
    })

    it('falls back to the phone frame when the window shrinks, and brings Computador back when it grows', async () => {
      const move = stubWidth(true)
      use()
      const { wrapper } = await openPortal()
      await button(wrapper, 'Computador').trigger('click')
      expect(frames(wrapper)).toEqual(['desktop'])

      move(false)
      await flushPromises()
      expect(wrapper.find('[role=group][aria-label="Tamanho da prévia"]').exists()).toBe(false)
      expect(frames(wrapper)).toEqual(['phone'])

      move(true)
      await flushPromises()
      expect(button(wrapper, 'Computador').attributes('aria-pressed')).toBe('true')
      expect(frames(wrapper)).toEqual(['desktop'])
    })
  })
})

describe('the appearance groups (ADR 0037)', () => {
  const jpeg = () => new File(['x'], 'rodape.jpg', { type: 'image/jpeg' })

  /** save presses the open group's "Salvar" and waits for the answer. */
  async function save(wrapper: VueWrapper) {
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()
  }

  it('picks a combination, shows it in the preview at once, and saves its thirteen colours with the one look write', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Identidade e cores')

    await wrapper.findAll('.theme label.card').find((label) => label.text().startsWith('Garagem'))?.get('input').setValue(true)

    expect(previewOf(wrapper).get('.screen').attributes('style')).toContain('--store-header-bg: #000000')
    expect(wrapper.get('.save-state').text()).toBe('Alterações não salvas')
    expect(seen.writes).toEqual([])

    await save(wrapper)

    expect(seen.writes).toHaveLength(1)
    expect(seen.writes[0]?.name).toBe('look')
    expect(seen.writes[0]?.body.theme).toMatchObject({ preset: 'garagem', colours: { ground: '#0B0B0C', button: '#D32F2F' } })
    expect(wrapper.get('.save-state').text()).toBe('Página da loja salva.')
  })

  it('refuses to save colours below the contrast, names the pair, and opens that group from another one', async () => {
    const { seen } = use({ page: page({ theme: { preset: 'claro', colours: { ...presetColours('claro'), text: '#F5F4F0' } } }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Rodapé')

    await save(wrapper)

    expect(seen.writes).toEqual([])
    expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Identidade e cores')
    expect(wrapper.get('.issues').text()).toMatch(/Texto principal sobre Fundo da loja: \d,\d:1 \(mínimo 4,5:1\)\./)
    expect(alerts(wrapper)).toContain('Confira os campos destacados.')

    await button(wrapper, 'Ajustar contraste').trigger('click')
    await save(wrapper)
    expect(seen.writes).toHaveLength(1)
  })

  it('opens the group of the first field the server refuses, keeping its message', async () => {
    use({}, http.put('*/api/v1/admin/portal/look', () => problem(400, 'invalid', 'Inválido', { errors: [{ field: 'header.links[0].label', message: 'Informe o texto.' }] })))
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Rodapé')
    await field(wrapper, 'Mostrar o rodapé').setValue(true)

    await save(wrapper)

    expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Cabeçalho')
    expect(alerts(wrapper)).toContain('Confira os campos destacados.')
    expect(wrapper.find('form[aria-label=Cabeçalho]').exists()).toBe(true)
  })

  it('adds a header link, shows it in the preview before saving, and sends only the header', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Cabeçalho')

    await button(wrapper, 'Adicionar link').trigger('click')
    await field(wrapper, 'Texto do link').setValue('Nossos kits')
    await field(wrapper, 'Só o logo').setValue(true)

    expect(previewOf(wrapper).get('header').text()).toContain('Nossos kits')
    expect(wrapper.get('.save-state').text()).toBe('Alterações não salvas')
    await save(wrapper)

    expect(seen.writes[0]?.body).toEqual({
      colour: 'grafite',
      header: { brand: 'logo', links: [{ label: 'Nossos kits', target: 'kits' }] },
      version: 1,
    })
    expect(wrapper.text()).toContain('Página da loja salva.')
  })

  it('draws a header link as hidden in the preview when its section is off, and says so in the group', async () => {
    use({ page: page({ header: { brand: 'logo_name', links: [{ label: 'Acompanhe', target: 'tracking' }], cartLabel: 'Carrinho' }, sections: { kits: true, build: true, tracking: false } }) })
    const { wrapper } = await openPortal()

    expect(previewOf(wrapper).get('header').text()).not.toContain('Acompanhe')
    await tab(wrapper, 'Cabeçalho')
    expect(wrapper.text()).toContain('Destino oculto: este link não aparece na loja.')
  })

  it('turns "Acompanhar pedido" back on in Catálogo and the link comes back, unsaved', async () => {
    use({ page: page({ header: { brand: 'logo_name', links: [{ label: 'Acompanhe', target: 'tracking' }], cartLabel: 'Carrinho' }, sections: { kits: true, build: true, tracking: false } }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    await field(wrapper, 'Acompanhar pedido').setValue(true)

    expect(previewOf(wrapper).get('header').text()).toContain('Acompanhe')
  })

  it('saves the strip, with a plain-text item that is not a link, and shows it in the preview', async () => {
    const { seen } = use({ page: motosPage({ presentationKey: 'motos_cruiser_1', hero: undefined }), templates: [motos], attributes: [motoField], words: motoWords })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Faixa')

    await button(wrapper, 'Adicionar item').trigger('click')
    await field(wrapper, 'Texto').setValue('Atendimento pelo WhatsApp')
    expect(previewOf(wrapper).text()).toContain('Atendimento pelo WhatsApp')
    expect(previewOf(wrapper).find('[data-edit-group=faixa] a').exists()).toBe(false)
    await save(wrapper)

    expect(seen.writes[0]?.body.strip).toEqual({ visible: true, items: [{ text: 'Atendimento pelo WhatsApp', kind: 'info' }] })
  })

  it('refuses an external strip address that is not https before any call', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Faixa')
    await button(wrapper, 'Adicionar item').trigger('click')
    await field(wrapper, 'Texto').setValue('Nossa loja')
    await field(wrapper, 'Tipo').setValue('link')
    await field(wrapper, 'Leva para').setValue('external')
    await field(wrapper, 'Endereço externo').setValue('http://loja.com.br')

    await save(wrapper)

    expect(seen.writes).toEqual([])
    expect(wrapper.text()).toContain('Use um endereço que comece com https://.')
  })

  it('saves the footer with its text, contact and a network, and draws it in the preview', async () => {
    const { seen } = use({ page: page({ info: { pickupAddress: 'Rua A, 1', extra: [] } }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Rodapé')

    await field(wrapper, 'Mostrar o rodapé').setValue(true)
    await field(wrapper, 'Texto do sobre nós').setValue('Oficina de motos')
    await field(wrapper, 'E-mail').setValue('loja@exemplo.com.br')
    await button(wrapper, 'Adicionar rede').trigger('click')
    await field(wrapper, 'Endereço da rede').setValue('https://instagram.com/loja')

    const footer = previewOf(wrapper).get('footer')
    expect(footer.text()).toContain('Oficina de motos')
    expect(footer.text()).toContain('Rua A, 1')
    await save(wrapper)

    expect(seen.writes[0]?.body.footer).toMatchObject({
      visible: true,
      about: 'Oficina de motos',
      email: 'loja@exemplo.com.br',
      social: [{ network: 'instagram', url: 'https://instagram.com/loja' }],
    })
  })

  it.each([
    ['Padrão', ''],
    ['Custom', 'motos_cruiser_1'],
    ['Clássica', 'motos_cruiser_2'],
    ['Esportiva', 'motos_sport'],
  ])('draws "Privacidade" and "Preferências de privacidade" at the foot of the preview under %s, and no measuring notice', async (_, style) => {
    const base = previewPage()
    use({ preview: { ...base, page: { ...base.page, privacyNotice: true, measuresAds: true } }, ...(style === '' ? {} : { page: page({ presentationKey: style as 'motos_cruiser_1' }) }) })
    const { wrapper } = await openPortal()

    const preview = previewOf(wrapper)
    expect(preview.get('footer nav').text()).toContain('Privacidade')
    expect(preview.get('footer nav').text()).toContain('Preferências de privacidade')
    expect(preview.text()).not.toContain('Medição dos anúncios')
  })

  it('draws no legal row in the preview when the page has neither the notice nor the measuring', async () => {
    use()
    const { wrapper } = await openPortal()

    expect(previewOf(wrapper).find('footer').exists()).toBe(false)
  })

  it('shows the store\'s WhatsApp and address in the footer group, read only, and goes to Informações', async () => {
    use({ page: page({ info: { pickupAddress: 'Rua A, 1', extra: [] } }) })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Rodapé')

    expect(wrapper.text()).toContain('(92) 99123-4567')
    expect(wrapper.text()).toContain('Rua A, 1')
    await button(wrapper, 'Alterar em Informações').trigger('click')

    expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Informações')
  })

  it('uploads the footer photo through its own slot, and removes it', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Rodapé')

    const input = field(wrapper, 'Enviar imagem do rodapé')
    Object.defineProperty(input.element, 'files', { value: [jpeg()], configurable: true })
    await input.trigger('change')
    await flushPromises()
    await waitFor(() => expect(wrapper.text()).not.toContain('Enviando a foto…'))

    expect(seen.writes[0]).toEqual({ name: 'photo:footer', body: { key: 't/x/portal/footer/k1', version: 1 } })
    expect(wrapper.get('img[alt="Imagem do rodapé atual"]').attributes('src')).toBe('http://storage.test/photo/footer')

    await button(wrapper, 'Remover imagem do rodapé').trigger('click')
    await flushPromises()
    expect(seen.writes[1]).toEqual({ name: 'photo:footer', body: { key: null, version: 2 } })
  })

  it('saves the price display with Catálogo', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Catálogo')

    await field(wrapper, 'Mostrar preço à vista / Pix').setValue(false)
    expect(wrapper.get('.save-state').text()).toBe('Alterações não salvas')
    await save(wrapper)

    expect(seen.writes[0]?.body.catalogDisplay).toEqual({ priority: 'cash', showCash: false, showInstallments: true, showInstallmentTotal: true })
  })

  it('keeps every group as typed when one look group is saved, because they share one write', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Cabeçalho')
    await field(wrapper, 'Só o nome').setValue(true)
    await tab(wrapper, 'Faixa')
    await button(wrapper, 'Adicionar item').trigger('click')
    await field(wrapper, 'Texto').setValue('Entrega rápida')

    await save(wrapper)

    expect(Object.keys(seen.writes[0]?.body ?? {}).sort()).toEqual(['colour', 'header', 'strip', 'version'])
    expect(wrapper.get('.save-state').text()).toBe('Página da loja salva.')
  })

  it('opens the group of the part of the preview that was clicked, and gives its tab the focus', async () => {
    use()
    const { wrapper } = await openPortal()

    wrapper.findComponent(PortalPreview).vm.$emit('edit', 'rodape')
    await flushPromises()

    expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Rodapé')
    expect(wrapper.find('form[aria-label=Rodapé]').exists()).toBe(true)
  })

  it('closes the phone sheet when a part of its preview is clicked, so the form is what shows', async () => {
    use()
    const { wrapper } = await openPortal()
    await button(wrapper, 'Ver prévia').trigger('click')
    expect(wrapper.find('[role=dialog]').exists()).toBe(true)

    wrapper.findAllComponents(PortalPreview)[1]?.vm.$emit('edit', 'banner')
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Banner principal')
  })

  it('keeps the unsaved values of every group when the preview opens another', async () => {
    use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Faixa')
    await button(wrapper, 'Adicionar item').trigger('click')
    await field(wrapper, 'Texto').setValue('Entrega rápida')

    wrapper.findComponent(PortalPreview).vm.$emit('edit', 'cabecalho')
    await flushPromises()
    await tab(wrapper, 'Faixa')

    expect((field(wrapper, 'Texto').element as HTMLInputElement).value).toBe('Entrega rápida')
  })
})

describe('Importar estilo and Exportar estilo', () => {
  afterEach(() => vi.restoreAllMocks())

  const ironGarage = readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), '../../../../../../docs/examples/store-style/iron-garage.json'), 'utf8')

  /** chooseStyle puts a file in the dialog's file input, as a person does. */
  async function chooseStyle(wrapper: VueWrapper, text: string) {
    const input = field(dialog(wrapper), 'Arquivo de estilo')
    Object.defineProperty(input.element, 'files', { value: [new File([text], 'estilo.json', { type: 'application/json' })], configurable: true })
    await input.trigger('change')
    await flushPromises()
  }

  it('offers both with the appearance controls, not in the page head or the other groups', async () => {
    use({ page: motosPage(), templates: [motos], attributes: [motoField], words: motoWords })
    const { wrapper } = await openPortal()

    expect(wrapper.find('.enc-page-header').text()).not.toContain('estilo.json')
    expect(wrapper.findAll('button').some((b) => b.text() === 'Importar estilo')).toBe(false)
    await tab(wrapper, 'Identidade e cores')
    const panel = wrapper.get('[role=tabpanel]')
    expect(panel.findAll('button').map((b) => b.text())).toEqual(expect.arrayContaining(['Importar estilo', 'Exportar estilo']))
    expect(panel.get('fieldset.style-file legend').text()).toBe('Arquivo de estilo')
    expect(wrapper.get('.enc-page-header').findAll('button').some((b) => /estilo/.test(b.text()))).toBe(false)
  })

  it('fills the form and the preview from the example after asking, and saves nothing', async () => {
    const { seen } = use({ page: motosPage(), templates: [motos], attributes: [motoField], words: motoWords })
    const { wrapper } = await openPortal()

    await tab(wrapper, 'Identidade e cores')
    await button(wrapper, 'Importar estilo').trigger('click')
    await chooseStyle(wrapper, ironGarage)
    expect(dialog(wrapper).text()).toContain('O arquivo substitui no formulário: Identidade e cores, Cabeçalho, Banner principal, Faixa, Catálogo, Rodapé. Nada é salvo até você clicar em Salvar.')
    expect(previewOf(wrapper).text()).not.toContain('TRANSFORME SUA SHADOW 600!')
    await button(dialog(wrapper), 'Importar estilo').trigger('click')
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    const preview = previewOf(wrapper).text()
    expect(preview).toContain('TRANSFORME SUA SHADOW 600!')
    for (const text of ['Videoaulas de instalação', 'Suporte direto', 'Grupo exclusivo', 'Sem mensalidade']) expect(preview).toContain(text)
    expect(wrapper.get('[role=status].notice').text()).toBe('Estilo importado. Confira a prévia e clique em Salvar. O Catálogo tem o seu próprio Salvar.')
    expect(wrapper.get('.save-state').text()).toBe('Alterações não salvas')
    expect(seen.writes).toEqual([])
  })

  it('saves what was imported with the look Salvar, the server judging it again', async () => {
    const { seen } = use({ page: motosPage(), templates: [motos], attributes: [motoField], words: motoWords })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Identidade e cores')
    await button(wrapper, 'Importar estilo').trigger('click')
    await chooseStyle(wrapper, ironGarage)
    await button(dialog(wrapper), 'Importar estilo').trigger('click')
    await flushPromises()

    await tab(wrapper, 'Cabeçalho')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes).toHaveLength(1)
    const body = seen.writes[0]?.body as {
      presentationKey: string
      theme: { preset: string }
      header: unknown
      hero: { title: string }
      strip: { items: unknown[] }
      footer: { highlightTitle: string }
      catalogDisplay?: unknown
    }
    expect(seen.writes[0]?.name).toBe('look')
    expect(body.presentationKey).toBe('motos_cruiser_1')
    expect(body.theme.preset).toBe('garagem')
    expect(body.header).toEqual({ brand: 'name', links: [{ label: 'Kits', target: 'kits' }, { label: 'Como funciona', target: 'about' }, { label: 'Acompanhar pedido', target: 'tracking' }], cart: 'icon' })
    expect(body.hero.title).toBe('TRANSFORME SUA SHADOW 600!')
    expect(body.strip.items).toHaveLength(4)
    expect(body.footer.highlightTitle).toBe('PREPARADO SOB ENCOMENDA')
    expect(body.catalogDisplay).toBeUndefined()
  })

  it('refuses a broken file with the reason and changes nothing', async () => {
    const { seen } = use({ page: motosPage(), templates: [motos], attributes: [motoField], words: motoWords })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Identidade e cores')
    await button(wrapper, 'Importar estilo').trigger('click')

    await chooseStyle(wrapper, JSON.stringify({ format: 'encomendo/store-style', version: 1, hero: { title: 'Novo' }, header: { brand: 'name', links: [{ label: '', target: 'kits' }] } }))

    expect(alerts(wrapper).join(' ')).toContain('Nada foi importado.')
    expect(alerts(wrapper).join(' ')).toContain('Cabeçalho')
    await button(dialog(wrapper), 'Cancelar').trigger('click')
    expect(previewOf(wrapper).text()).not.toContain('Novo')
    expect(wrapper.get('.save-state').text()).toBe('')
    expect(seen.writes).toEqual([])
  })

  it('downloads the form as {slug}-estilo.json, in the same format', async () => {
    use({ page: motosPage({ hero: { title: 'Alta RPM', cta: 'kits' } }), templates: [motos], attributes: [motoField], words: motoWords })
    const { wrapper } = await openPortal()
    const blobs: Blob[] = []
    const created = vi.fn((blob: Blob) => {
      blobs.push(blob)
      return 'blob:style'
    })
    const revoked = vi.fn()
    Object.assign(URL, { createObjectURL: created, revokeObjectURL: revoked })
    const clicked: { href: string; download: string }[] = []
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push({ href: this.href, download: this.download })
    })

    await tab(wrapper, 'Identidade e cores')
    await button(wrapper, 'Exportar estilo').trigger('click')

    expect(clicked).toEqual([{ href: 'blob:style', download: 'altarpm-estilo.json' }])
    expect(blobs[0]?.type).toBe('application/json')
    const file = JSON.parse(await (blobs[0] as Blob).text()) as Record<string, unknown>
    expect(file).toMatchObject({ format: 'encomendo/store-style', version: 1, presentationKey: 'motos_cruiser_2', hero: { title: 'Alta RPM', cta: 'kits' }, theme: null })
  })
})
