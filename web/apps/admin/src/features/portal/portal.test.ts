import type { Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { closeApps, field, link, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { button, group, problem } from '../catalogo/testkit'
import { type Backend, motoField, motos, motoWords, motosPage, page, serve } from './testkit'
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
    expect(wrapper.findAll('[role=tab]').map((t) => t.text())).toEqual(['Modelo', 'Aparência', 'Seções', 'Informações', 'Pagamento'])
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
    expect(wrapper.findAll('.buttons button').map((control) => control.text())).not.toContain('Publicar')
    // The DOM (keyboard) order is kept; the visual order is the stylesheet's `order`, which jsdom does not apply.
    expect(wrapper.findAll('.buttons > *').map((control) => control.text())).toEqual(['Abrir', 'Copiar', 'Tirar do ar', 'Ver prévia'])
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

    const cards = wrapper.findAll('#panel-modelo li')
    expect(cards.map((card) => card.get('h2').text())).toEqual(['Genérico', 'Motos'])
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

describe('Aparência', () => {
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
    await tab(wrapper, 'Aparência')

    const names = wrapper.findAll('.swatch').map((swatch) => swatch.text())
    expect(names).toEqual(['Grafite', 'Azul', 'Verde', 'Vinho', 'Laranja queimado', 'Petróleo', 'Roxo', 'Marrom', 'Oliva', 'Índigo'])
    expect((field(wrapper, 'Vinho').element as HTMLInputElement).checked).toBe(true)
  })

  it('shows the colour in the preview before saving, then saves it', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Aparência')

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
    await tab(wrapper, 'Aparência')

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
    await tab(wrapper, 'Aparência')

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
    await tab(wrapper, 'Aparência')

    await choose(wrapper, 'Enviar logo', file)

    expect(alerts(wrapper).join(' ')).toContain(message)
  })

  it('says the photo was not sent when storage refuses it', async () => {
    use({}, http.put('http://storage.test/up/:slot', () => new HttpResponse(null, { status: 403 })))
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Aparência')

    await choose(wrapper, 'Enviar logo', jpeg())

    expect(alerts(wrapper).join(' ')).toContain('A foto não foi enviada. Tente de novo.')
  })
})

describe('Seções', () => {
  it('shows the switches with the store words in the hints', async () => {
    use({ words: motoWords })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Seções')

    // The words of the template reach the builder once the layout has read them.
    await waitFor(() => expect(wrapper.text()).toContain('O cliente escolhe peça por peça.'))
    expect(wrapper.text()).toContain('Kits montados por você, com preço fechado.')
    expect(wrapper.text()).toContain('Campo para o cliente abrir o pedido pelo link.')
    expect((field(wrapper, 'Acompanhar pedido').element as HTMLInputElement).checked).toBe(true)
  })

  it('does not call the API with both Kits prontos and Monte o seu off', async () => {
    const { seen } = use()
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Seções')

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
    await tab(wrapper, 'Seções')

    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(alerts(wrapper).join(' ')).toContain('Deixe Kits prontos ou Monte o seu ligado.')
  })

  it('saves the switches and the filter of the page', async () => {
    const { seen } = use({ attributes: [motoField] })
    const { wrapper } = await openPortal()
    await tab(wrapper, 'Seções')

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
    await tab(wrapper, 'Seções')

    await field(wrapper, 'Filtro da página').setValue('')
    await button(wrapper, 'Salvar').trigger('click')
    await flushPromises()

    expect(seen.writes[0]?.body.filterAttributeId).toBeNull()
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
    await tab(wrapper, 'Aparência')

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
    await tab(wrapper, 'Aparência')
    await field(wrapper, 'Título da capa').setValue('Peças para a sua moto')
    const open = button(wrapper, 'Ver prévia')
    ;(open.element as HTMLElement).focus()

    await open.trigger('click')
    const sheet = dialog(wrapper)
    expect(sheet.attributes('aria-labelledby')).toBeTruthy()
    expect(sheet.text()).toContain('Prévia da página')
    await button(sheet, 'Fechar').trigger('click')
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Aparência')
    expect((field(wrapper, 'Título da capa').element as HTMLInputElement).value).toBe('Peças para a sua moto')
    expect(wrapper.get('.save-state').text()).toBe('Alterações não salvas')
    expect(document.activeElement).toBe(open.element)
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
      expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('Aparência')
      await wrapper.get('#tab-aparencia').trigger('keydown', { key: 'ArrowUp' })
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
