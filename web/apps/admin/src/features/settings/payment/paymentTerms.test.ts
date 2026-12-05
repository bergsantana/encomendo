import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import { paymentTerms } from './paymentTerms'

// The text is read from docs/legal, so the copy the admin ships can never drift from the file the lawyer reviews.
const source = readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), '../../../../../../../docs/legal/termos-pagamento-asaas.md'), 'utf8')

describe('the bundled terms of the online payment', () => {
  it('are the text of docs/legal/termos-pagamento-asaas.md, clause by clause', () => {
    const rendered = [paymentTerms.intro, ...paymentTerms.sections.flatMap((section) => [`## ${section.heading}`, ...section.clauses])]

    const lines = source
      .split('\n')
      .map((line) => line.trim())
      .filter((line) => line !== '' && !line.startsWith('# ') && !line.startsWith('Versão:'))
    const body = lines.slice(lines.findIndex((line) => line.startsWith('Estes termos')))

    expect(rendered).toEqual(body)
  })

  it('carry the version label of the file, and the version the backend calls current', () => {
    expect(source).toContain(`Versão: ${paymentTerms.label}`)
    expect(source).toContain(`# ${paymentTerms.title}`)
    // charge.TermsVersion (backend/internal/app/charge); the account view's `termsCurrent` is checked against it on screen.
    expect(paymentTerms.version).toBe(2)
  })
})
