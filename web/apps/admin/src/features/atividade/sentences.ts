import type { AuditEntry, AuditSubject } from '@encomendo/api'

/** Phrase is a subject written with its fixed article, and what its participle must agree with. */
interface Phrase {
  text: string
  feminine: boolean
  plural: boolean
  /** deleted overrides the verb and participle of a `deleted` entry for a subject that is not "excluído": the Asaas account is "desvinculada" (ADR 0047). */
  deleted?: { verb: string; participle: string }
}

function named(noun: string, label: string | undefined): string {
  return label === undefined || label === '' ? noun : `${noun} ${label}`
}

/**
 * subjectPhrase writes what an entry was about with its fixed article ("o
 * pedido P-0231", "a categoria Bancos", "as configurações"). The server
 * leaves the label out when the reader may not read it, so the kind's own
 * word stands alone. A kind the screen does not know reads as "um registro",
 * so an entry from a newer server never breaks the list.
 */
export function subjectPhrase(subject: AuditSubject): Phrase {
  const label = subject.label
  switch (subject.kind) {
    case 'order':
      return { text: named('o pedido', label), feminine: false, plural: false }
    case 'customer':
      return { text: named('o cliente', label), feminine: false, plural: false }
    case 'item':
      return { text: named('o item', label), feminine: false, plural: false }
    case 'kit':
      return { text: named('o kit', label), feminine: false, plural: false }
    case 'category':
      return { text: named('a categoria', label), feminine: true, plural: false }
    case 'attribute':
      return { text: named('o campo', label), feminine: false, plural: false }
    case 'supplier':
      return { text: named('o fornecedor', label), feminine: false, plural: false }
    case 'supplier_order':
      return { text: named('o pedido de compra', label), feminine: false, plural: false }
    // Not in the design document's list: the contract names purchase_line as a subject, and the glossary calls it "linha de compra".
    case 'purchase_line':
      return { text: named('a linha de compra', label), feminine: true, plural: false }
    case 'stock_item':
      return { text: named('o item de estoque', label), feminine: false, plural: false }
    case 'production_job':
      return { text: label === undefined || label === '' ? 'o trabalho de produção' : `o trabalho de ${label}`, feminine: false, plural: false }
    case 'production_stages':
      return { text: 'as etapas da produção', feminine: true, plural: true }
    case 'settings':
      return { text: 'as configurações', feminine: true, plural: true }
    case 'ad':
      return { text: named('o anúncio', label), feminine: false, plural: false }
    // An Interessado's name never reaches the audit log (ADR 0043, phase 3), so the subject is always unnamed.
    case 'lead':
      return { text: 'um interessado', feminine: false, plural: false }
    case 'message_template':
      return { text: named('o modelo de mensagem', label), feminine: false, plural: false }
    case 'campaign':
      return { text: named('a campanha', label), feminine: true, plural: false }
    // An aceite is tied to a phone number, which never reaches the audit log (ADR 0043, phase 5).
    case 'news_consent':
      return { text: 'um aceite de novidades', feminine: false, plural: false }
    // Deleting the row is how the owner leaves Asaas; the account itself stays there (ADR 0047), so it is never "excluída".
    case 'payment_account':
      return { text: 'a conta do Asaas', feminine: true, plural: false, deleted: { verb: 'desvinculou', participle: 'desvinculada' } }
    case 'storefront':
      return { text: 'a página da loja', feminine: true, plural: false }
    case 'invitation':
      return { text: label === undefined || label === '' ? 'o convite' : `o convite para ${label}`, feminine: false, plural: false }
    case 'membership':
      return { text: label === undefined || label === '' ? 'a participação na equipe' : `a participação de ${label} na equipe`, feminine: true, plural: false }
    default:
      return { text: 'um registro', feminine: false, plural: false }
  }
}

const verbs: Record<AuditEntry['action'], string> = { created: 'criou', changed: 'alterou', deleted: 'excluiu' }
// Participle stems by action; the ending agrees with the subject: criado, criada, criados, criadas.
const stems: Record<AuditEntry['action'], string> = { created: 'criad', changed: 'alterad', deleted: 'excluíd' }

function verb(action: AuditEntry['action'], phrase: Phrase): string {
  return action === 'deleted' && phrase.deleted !== undefined ? phrase.deleted.verb : verbs[action]
}

function participle(action: AuditEntry['action'], phrase: Phrase): string {
  if (action === 'deleted' && phrase.deleted !== undefined) return phrase.deleted.participle
  return `${stems[action]}${phrase.feminine ? 'a' : 'o'}${phrase.plural ? 's' : ''}`
}

function capitalise(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1)
}

/** actorName is who did it, as the sentence starts: the member's name, "O sistema", "A página da loja" or "O cliente". */
function actorName(entry: AuditEntry): string | null {
  switch (entry.actor.kind) {
    case 'member':
      return entry.actor.name === '' ? 'Ex-membro' : entry.actor.name
    case 'system':
      return 'O sistema'
    case 'store':
      return 'A página da loja'
    case 'client':
      return 'O cliente'
    default:
      return null
  }
}

/**
 * entrySentence writes an entry as "{quem} {criou | alterou | excluiu} {o
 * assunto}". When no one was signed in (an invitation accepted, the store's
 * creation at sign-up) the sentence names no one: "{nome} entrou na equipe
 * pelo convite.", "A loja foi criada." or "{O assunto} foi {criado | alterado
 * | excluído}." ("foram", and the plural participle, for "as configurações").
 * Everything in it is plain text: labels can hold what a client typed on the
 * store page.
 */
export function entrySentence(entry: AuditEntry): string {
  const who = actorName(entry)
  const phrase = subjectPhrase(entry.subject)
  if (who !== null) return `${who} ${verb(entry.action, phrase)} ${phrase.text}`
  if (entry.subject.kind === 'membership' && entry.action === 'created') {
    const label = entry.subject.label
    return `${label === undefined || label === '' ? 'Uma pessoa' : label} entrou na equipe pelo convite.`
  }
  if (entry.subject.kind === 'settings' && entry.action === 'created') return 'A loja foi criada.'
  return `${capitalise(phrase.text)} ${phrase.plural ? 'foram' : 'foi'} ${participle(entry.action, phrase)}.`
}
