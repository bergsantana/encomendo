/**
 * The shape of a legal text the admin bundles (the payment terms, the store
 * terms) and the small reading of its markdown that `LegalText.vue` draws:
 * sub-headings, paragraphs, lists (one level of nesting), tables and
 * `**bold**`. The texts are hand copies of files in docs/, each kept equal to
 * its file by a test, so this reads only what those files use.
 */

/** LegalTerms is one bundled text: its version label, title, opening paragraph and numbered sections, each a list of markdown lines. */
export interface LegalTerms {
  /** label is what follows "Versão:" in the file, such as "2026-12-05". */
  label: string
  title: string
  intro: string
  sections: { heading: string; lines: string[] }[]
}

/** LegalBlock is one thing on the page: a sub-heading, a paragraph, a list or a table. */
export type LegalBlock =
  | { kind: 'heading'; text: string }
  | { kind: 'paragraph'; text: string }
  | { kind: 'list'; items: { text: string; nested: boolean }[] }
  | { kind: 'table'; head: string[]; rows: string[][] }

/** Span is a run of text, bold or not. */
export interface Span {
  text: string
  strong: boolean
}

const listItem = /^(\s*)- (.*)$/
const tableRow = /^\|.*\|$/
const separatorRow = /^\|(\s*:?-+:?\s*\|)+$/

function cells(line: string): string[] {
  return line
    .slice(1, -1)
    .split('|')
    .map((cell) => cell.trim())
}

/** legalBlocks groups markdown lines into blocks: consecutive list items into one list, consecutive table rows into one table (its first row the head). */
export function legalBlocks(lines: readonly string[]): LegalBlock[] {
  const blocks: LegalBlock[] = []
  for (const line of lines) {
    const last = blocks.at(-1)
    const item = listItem.exec(line)
    if (item !== null) {
      const entry = { text: item[2] ?? '', nested: (item[1] ?? '').length > 0 }
      if (last?.kind === 'list') last.items.push(entry)
      else blocks.push({ kind: 'list', items: [entry] })
      continue
    }
    const trimmed = line.trim()
    if (tableRow.test(trimmed)) {
      if (separatorRow.test(trimmed)) continue
      if (last?.kind === 'table') last.rows.push(cells(trimmed))
      else blocks.push({ kind: 'table', head: cells(trimmed), rows: [] })
      continue
    }
    if (trimmed.startsWith('### ')) blocks.push({ kind: 'heading', text: trimmed.slice(4) })
    else blocks.push({ kind: 'paragraph', text: trimmed })
  }
  return blocks
}

/** spans splits a line at its `**` marks into plain and bold runs, and drops the backticks of `code`, which the text uses only for addresses. */
export function spans(text: string): Span[] {
  return text
    .replace(/`/g, '')
    .split('**')
    .map((part, index) => ({ text: part, strong: index % 2 === 1 }))
    .filter((span) => span.text !== '')
}
