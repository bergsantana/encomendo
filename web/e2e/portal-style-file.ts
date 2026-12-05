import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { expect, type Page } from '@playwright/test'

import type { Mock } from './portal-mock'
import { expectNoSideScroll, expectThumbSized } from './support'

// The flows of "Importar estilo" and "Exportar estilo" (ADR 0037 section 10),
// shared by the desktop spec (portal-style-file.mock.spec.ts) and the phone
// spec (phone-portal-style-file.mock.spec.ts). At phone width the preview is
// a sheet behind "Ver prévia"; `phone` tells which one to look in.

/** ironGarage is the example file of docs/examples/store-style, the one the app never hard-codes. */
export const ironGaragePath = fileURLToPath(new URL('../../docs/examples/store-style/iron-garage.json', import.meta.url))

/** Seen is what the preview holds. */
async function previewText(page: Page, phone: boolean): Promise<string> {
  if (!phone) return (await page.getByRole('img', { name: 'Prévia da página da loja' }).innerText()) ?? ''
  await page.getByRole('button', { name: 'Ver prévia' }).click()
  const sheet = page.getByRole('dialog', { name: 'Prévia da página' })
  const text = await sheet.innerText()
  await sheet.getByRole('button', { name: 'Fechar' }).click()
  return text
}

/** openAppearance opens "Identidade e cores", where the style file's buttons are (the page head has none). */
async function openAppearance(page: Page): Promise<void> {
  await page.getByRole('tab', { name: 'Identidade e cores' }).click()
  await expect(page.getByRole('tabpanel').getByRole('group', { name: 'Arquivo de estilo' })).toBeVisible()
}

async function openImport(page: Page) {
  await openAppearance(page)
  await page.getByRole('button', { name: 'Importar estilo', exact: true }).click()
  return page.getByRole('dialog', { name: 'Importar estilo (JSON)' })
}

/** importIronGarage opens the dialog, picks the example, and confirms; the draft then holds it, unsaved. */
async function importIronGarage(page: Page): Promise<void> {
  const dialog = await openImport(page)
  await dialog.getByLabel('Arquivo de estilo').setInputFiles(ironGaragePath)
  const ask = page.getByRole('dialog', { name: 'Importar estilo?' })
  await expect(ask).toContainText('O arquivo substitui no formulário: Identidade e cores, Cabeçalho, Banner principal, Faixa, Catálogo, Rodapé. Nada é salvo até você clicar em Salvar.')
  await ask.getByRole('button', { name: 'Importar estilo', exact: true }).click()
  await expect(ask).toBeHidden()
}

/** importPreviewsAndSaves is the owner's request end to end: the example fills the preview at once, and Salvar sends it. */
export async function importPreviewsAndSaves(page: Page, mock: Mock, phone: boolean): Promise<void> {
  await page.goto('/pagina-da-loja')
  await openAppearance(page)
  await expect(page.getByRole('button', { name: 'Importar estilo', exact: true })).toBeVisible()
  expect(await previewText(page, phone)).not.toContain('TRANSFORME SUA SHADOW 600!')

  await importIronGarage(page)

  await expect(page.getByRole('status').filter({ hasText: 'Estilo importado. Confira a prévia e clique em Salvar. O Catálogo tem o seu próprio Salvar.' })).toBeVisible()
  await expect(page.getByText('Alterações não salvas')).toBeVisible()
  expect(mock.writes, 'importing saves nothing').toEqual([])
  const text = await previewText(page, phone)
  expect(text).toContain('TRANSFORME SUA SHADOW 600!')
  for (const item of ['Videoaulas de instalação', 'Suporte direto', 'Grupo exclusivo', 'Sem mensalidade']) expect(text).toContain(item)

  await page.getByRole('tab', { name: 'Cabeçalho' }).click()
  await page.getByRole('button', { name: 'Salvar', exact: true }).click()
  await expect(page.getByText('Página da loja salva.').first()).toBeVisible()

  expect(mock.writes.map((write) => write.name)).toEqual(['look'])
  const body = mock.writes[0]?.body as { presentationKey?: string; theme?: { preset: string }; hero?: { title: string; label: string; shade: number }; strip?: { items: { text: string; icon: string }[] }; header?: { links: unknown[]; cart: string }; footer?: { highlightTitle: string } }
  expect(body.presentationKey).toBe('motos_cruiser_1')
  expect(body.theme?.preset).toBe('garagem')
  expect(body.hero).toMatchObject({ title: 'TRANSFORME SUA SHADOW 600!', label: 'ESCOLHER MEU KIT', shade: 40 })
  expect(body.strip?.items.map((item) => [item.text, item.icon])).toEqual([
    ['Videoaulas de instalação', 'video'],
    ['Suporte direto', 'headset'],
    ['Grupo exclusivo', 'users'],
    ['Sem mensalidade', 'calendar'],
  ])
  expect(body.header).toMatchObject({ cart: 'icon' })
  expect(body.header?.links).toHaveLength(3)
  expect(body.footer?.highlightTitle).toBe('PREPARADO SOB ENCOMENDA')
  await expectNoSideScroll(page)
}

/** brokenFileChangesNothing picks a file with a wrong value: the reason shows, and the form and the server stay as they were. */
export async function brokenFileChangesNothing(page: Page, mock: Mock, phone: boolean): Promise<void> {
  await page.goto('/pagina-da-loja')
  const dialog = await openImport(page)

  const broken = JSON.stringify({ format: 'encomendo/store-style', version: 1, hero: { title: 'NÃO DEVE ENTRAR' }, header: { brand: 'name', links: [{ label: '', target: 'kits' }] } })
  await dialog.getByLabel('Arquivo de estilo').setInputFiles({ name: 'quebrado.json', mimeType: 'application/json', buffer: Buffer.from(broken) })

  const alert = dialog.getByRole('alert')
  await expect(alert).toContainText('Nada foi importado.')
  await expect(alert).toContainText('Cabeçalho')
  await expect(alert).toContainText('header.links[0].label')
  await expectNoSideScroll(page)

  await dialog.getByLabel('Arquivo de estilo').setInputFiles({ name: 'texto.json', mimeType: 'application/json', buffer: Buffer.from('isto não é json') })
  await expect(alert).toHaveText('Este arquivo não é um JSON válido.')

  await dialog.getByRole('button', { name: 'Cancelar' }).click()
  await expect(dialog).toBeHidden()
  expect(await previewText(page, phone)).not.toContain('NÃO DEVE ENTRAR')
  await expect(page.getByText('Alterações não salvas')).toHaveCount(0)
  expect(mock.writes).toEqual([])
}

/** exportedFileComesBack downloads the form after an import and imports the downloaded file again. */
export async function exportedFileComesBack(page: Page): Promise<void> {
  await page.goto('/pagina-da-loja')
  await importIronGarage(page)
  await openAppearance(page)

  const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Exportar estilo', exact: true }).click()])
  expect(download.suggestedFilename()).toBe('altarpm-estilo.json')
  const path = await download.path()
  const exported = JSON.parse(readFileSync(path, 'utf8')) as Record<string, unknown>
  expect(exported).toMatchObject({ format: 'encomendo/store-style', version: 1, presentationKey: 'motos_cruiser_1', hero: { title: 'TRANSFORME SUA SHADOW 600!' } })

  const dialog = await openImport(page)
  await dialog.getByLabel('Arquivo de estilo').setInputFiles(path)
  await expect(page.getByRole('dialog', { name: 'Importar estilo?' })).toContainText('O arquivo substitui no formulário: Identidade e cores, Cabeçalho, Banner principal, Faixa, Catálogo, Rodapé.')
}

/** buttonsFitAPhone checks the style file's buttons at phone size: thumb sized, on screen, no side scroll. */
export async function buttonsFitAPhone(page: Page): Promise<void> {
  await page.goto('/pagina-da-loja')
  await openAppearance(page)
  const importButton = page.getByRole('button', { name: 'Importar estilo', exact: true })
  const exportButton = page.getByRole('button', { name: 'Exportar estilo', exact: true })
  await expectThumbSized(48, importButton, exportButton)
  // The buttons are in the form, under the style cards: a thumb scrolls to them, and they then sit whole on screen.
  await importButton.scrollIntoViewIfNeeded()
  await expect(importButton).toBeInViewport({ ratio: 1 })
  await expect(exportButton).toBeInViewport({ ratio: 1 })
  const [first, second] = await Promise.all([importButton.boundingBox(), exportButton.boundingBox()])
  expect(second?.y, 'the two buttons share a row').toBe(first?.y)
  await expectNoSideScroll(page)

  const dialog = await openImport(page)
  await expectThumbSized(48, dialog.getByRole('button', { name: 'Cancelar' }))
  await expect(dialog.getByLabel('Arquivo de estilo')).toBeVisible()
  await expectNoSideScroll(page)
  await dialog.getByLabel('Arquivo de estilo').setInputFiles({ name: 'quebrado.json', mimeType: 'application/json', buffer: Buffer.from('{') })
  await expect(dialog.getByRole('alert')).toBeVisible()
  await expectNoSideScroll(page)
}
