import type { StorePrivacy } from '@encomendo/api'
import { safeWhatsappUrl } from '@encomendo/storefront'

/** Span is a piece of a line of the notice: plain, bold, or a link. */
export interface Span {
  text: string
  strong?: boolean
  href?: string
}

/** Block is one part of the notice, in reading order. */
export type Block =
  | { kind: 'title'; spans: Span[] }
  | { kind: 'heading'; spans: Span[] }
  | { kind: 'text'; spans: Span[] }
  | { kind: 'list'; items: Span[][] }

/**
 * noticeSource is the approved text of `docs/product/privacy-notice.md`
 * (approved 2026-12-04), line by line and word for word, with its placeholders in
 * braces. It is Encomendo's text, never the store's: changing a word needs a new
 * legal review (ADR 0043), and a test compares it with that file so the two
 * cannot drift apart. A line marked "(se houver)" is left out, or loses that
 * phrase, when its data is missing.
 */
const noticeSource = [
  '## Aviso de privacidade — {nome da loja}',
  'Atualizado em {data}.',
  'Este aviso explica como **{nome da loja}** trata os dados que você informa nos formulários dos nossos anúncios no Facebook e no Instagram e nos pedidos feitos na nossa página.',
  '### Quem cuida dos seus dados',
  '- **{nome da loja}** decide como os seus dados são usados (controladora). {CNPJ: 00.000.000/0000-00} (se houver).',
  '- O **Encomendo** é o sistema que a loja usa para receber contatos e pedidos. Ele guarda e processa os dados só para a loja, seguindo as instruções dela (operador).',
  '### Quais dados coletamos',
  'Pelo formulário do anúncio:',
  '- nome;',
  '- número de WhatsApp;',
  '- e-mail (se você informar);',
  '- as respostas que você der às perguntas do formulário;',
  '- de qual anúncio você veio.',
  'Se você fizer um pedido, também coletamos o que o pedido precisa, como endereço de entrega e CPF ou CNPJ. Isso está descrito na página do pedido.',
  '### Para que usamos',
  '- Para **responder ao seu contato**: falar com você pelo WhatsApp sobre o produto, o orçamento ou o pedido que você procurou.',
  '- Para **saber de quais anúncios vêm os contatos**, e assim decidir onde anunciar.',
  '- **Novidades pelo WhatsApp:** só se você marcar "Quero receber novidades da loja pelo WhatsApp". Você pode parar a qualquer momento, respondendo "Parar" ou pedindo à loja.',
  'Não vendemos os seus dados.',
  '### Com quem os dados são compartilhados',
  '- **Meta (Facebook e Instagram):** o formulário é da Meta, então ela recebe o que você digitou, conforme a política de privacidade dela.',
  '- **Encomendo:** o sistema da loja, como descrito acima.',
  '- **Autoridades:** só quando a lei exigir.',
  '### Por quanto tempo guardamos',
  '- O seu contato fica guardado enquanto for útil para responder a você.',
  '- Se não virar pedido, ele é apagado em até {12 meses} depois do último contato.',
  '- Os dados de um pedido ficam pelo tempo que a lei exige (por exemplo, para fins fiscais).',
  '### Seus direitos (LGPD, art. 18)',
  'Você pode pedir a qualquer momento:',
  '- confirmar se temos dados seus e ver quais são;',
  '- corrigir dados errados;',
  '- apagar os seus dados, quando a lei permitir;',
  '- parar de receber novidades;',
  '- saber com quem compartilhamos os seus dados.',
  'Para pedir, fale com a loja:',
  '- **WhatsApp:** {WhatsApp da loja}',
  '- **E-mail:** {e-mail da loja} (se houver)',
  'Respondemos em até 15 dias.',
  '### Segurança',
  'Os dados ficam em servidores com acesso restrito à equipe da loja. Documentos como CPF e CNPJ são guardados criptografados.',
  '### Mudanças neste aviso',
  'Se este aviso mudar, a nova versão aparece nesta página, com a data de atualização.',
]

const cnpjPattern = /^[0-9A-Z]{12}[0-9]{2}$/
const cnpjPhrase = / \{CNPJ: 00\.000\.000\/0000-00\} \(se houver\)\./

/** formatCnpj shows the 14 characters as "12.345.678/0001-95". */
function formatCnpj(cnpj: string): string {
  return `${cnpj.slice(0, 2)}.${cnpj.slice(2, 5)}.${cnpj.slice(5, 8)}/${cnpj.slice(8, 12)}-${cnpj.slice(12)}`
}

/** formatPhone shows the API's 55 + DDD + number as "(92) 99123-4567". */
function formatPhone(digits: string): string {
  const local = digits.slice(4)
  const split = local.length - 4
  return `(${digits.slice(2, 4)}) ${local.slice(0, split)}-${local.slice(split)}`
}

/** formatLongDate shows a civil day as "4 de dezembro de 2026"; a civil day has no time zone, so the viewer's never moves it. */
function formatLongDate(day: string): string {
  return new Intl.DateTimeFormat('pt-BR', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${day}T12:00:00Z`))
}

/** months is "{12 meses}": the retention in months, with the singular for one. */
function months(count: number): string {
  return count === 1 ? '1 mês' : `${count} meses`
}

type Values = Record<string, Span>

/**
 * inline turns one line's text into spans: `**bold**` becomes a strong span and a
 * `{placeholder}` is replaced by its value. A placeholder with no value stays as
 * written, so a gap in `values` shows in the page and in the test.
 */
function inline(text: string, values: Values): Span[] {
  const spans: Span[] = []
  let last = 0
  for (const found of text.matchAll(/\*\*(.+?)\*\*|\{([^}]+)\}/g)) {
    const from = found.index
    if (from > last) spans.push({ text: text.slice(last, from) })
    const bold = found[1]
    const name = found[2]
    if (bold !== undefined) spans.push(...inline(bold, values).map((span) => ({ ...span, strong: true })))
    else spans.push(values[name ?? ''] ?? { text: found[0] })
    last = from + found[0].length
  }
  if (last < text.length) spans.push({ text: text.slice(last) })
  return spans
}

/**
 * buildNotice fills the approved text with the store's data and returns it as
 * blocks to show. The CNPJ phrase appears only for a real CNPJ (a CPF is a
 * person's and never shown: it would not even match the pattern), the e-mail
 * line only when the store typed one, and the WhatsApp line only while the store
 * has a number; each of them is the whole text left out, never a gap.
 */
export function buildNotice(data: StorePrivacy): Block[] {
  const cnpj = data.cnpj !== undefined && cnpjPattern.test(data.cnpj) ? data.cnpj : undefined
  const whatsappUrl = safeWhatsappUrl(data.whatsappUrl)
  const values: Values = {
    'nome da loja': { text: data.storeName },
    CNPJ: { text: cnpj === undefined ? '' : formatCnpj(cnpj) },
    data: { text: formatLongDate(data.updatedOn) },
    '12 meses': { text: months(data.retentionMonths) },
    'WhatsApp da loja': { text: data.whatsapp === undefined ? '' : formatPhone(data.whatsapp), ...(whatsappUrl === undefined ? {} : { href: whatsappUrl }) },
    'e-mail da loja': { text: data.email ?? '', href: `mailto:${data.email ?? ''}` },
  }

  const blocks: Block[] = []
  for (const source of noticeSource) {
    if (source.includes('{WhatsApp da loja}') && data.whatsapp === undefined) continue
    if (source.includes('{e-mail da loja}') && data.email === undefined) continue
    // The CNPJ phrase goes first: it carries its own "(se houver)" and the full stop that ends the line.
    const filled = source.replace(cnpjPhrase, cnpj === undefined ? '' : ' CNPJ: {CNPJ}.').replace(' (se houver)', '')
    if (source.startsWith('- ')) {
      const item = inline(filled.slice(2), values)
      const last = blocks[blocks.length - 1]
      if (last?.kind === 'list') last.items.push(item)
      else blocks.push({ kind: 'list', items: [item] })
    } else if (source.startsWith('### ')) blocks.push({ kind: 'heading', spans: inline(filled.slice(4), values) })
    else if (source.startsWith('## ')) blocks.push({ kind: 'title', spans: inline(filled.slice(3), values) })
    else blocks.push({ kind: 'text', spans: inline(filled, values) })
  }
  return blocks
}
