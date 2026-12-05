import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import StoreTermsDialog from './StoreTermsDialog.vue'
import { storeTerms } from './storeTerms'

// The text is read from docs/product, so the copy the admin ships can never drift from the file the lawyer reviews.
const source = readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), '../../../../../../../docs/product/store-terms.md'), 'utf8')

describe('the bundled store terms', () => {
  it('are the text of docs/product/store-terms.md, line by line, up to the notes for the reviewer', () => {
    const rendered = [storeTerms.intro, ...storeTerms.sections.flatMap((section) => [`## ${section.heading}`, ...section.lines])]

    const lines = source.split('\n').map((line) => line.trimEnd())
    const start = lines.findIndex((line) => line.startsWith('Estes termos'))
    const end = lines.findIndex((line) => line.startsWith('## Notes for the reviewer'))
    const body = lines.slice(start, end).filter((line) => line.trim() !== '' && line.trim() !== '---')

    expect(rendered).toEqual(body)
  })

  it('carry the title and the version of the file', () => {
    expect(source).toContain(`# ${storeTerms.title}`)
    expect(source).toContain(`Versão: ${storeTerms.label}`)
  })

  it('are drawn to read, with the plans table and bold runs, and only "Fechar"', () => {
    const wrapper = mount(StoreTermsDialog)

    expect(wrapper.text()).toContain('Versão 2 ({data})')
    expect(wrapper.get('h3').text()).toBe('1. Definições')
    expect(wrapper.findAll('strong').map((strong) => strong.text())).toContain('Encomendo:')
    expect(wrapper.findAll('th').map((th) => th.text())).toEqual(expect.arrayContaining(['Plano', 'Mensal', 'Anual']))
    expect(wrapper.text()).not.toContain('**')
    expect(wrapper.findAll('button').map((button) => button.text())).toEqual(['Fechar'])
  })
})
