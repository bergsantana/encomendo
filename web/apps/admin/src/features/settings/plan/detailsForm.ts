import type { BillingDetails, BillingDetailsInput } from '@encomendo/api'
import { type DocumentDraft, documentError, documentInput, emptyDocument } from '@encomendo/ui'

import type { FieldCheck } from '../../../composables/useForm'

/** DetailsDraft is the "Dados de cobrança" form as it is typed. */
export interface DetailsDraft {
  name: string
  /** document is typed again on every save: the API keeps it masked only, so it can never be filled back (ADR 0049, C15). */
  document: DocumentDraft
  email: string
  /** accepted is "Li e aceito os Termos de uso e os Termos do pagamento online". */
  accepted: boolean
}

const emailShape = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/** detailsDraftOf fills the form from the saved details (name and e-mail; never the document) and from whether the current terms were already accepted. */
export function detailsDraftOf(details: BillingDetails | undefined, termsAccepted: boolean): DetailsDraft {
  return { name: details?.name ?? '', document: emptyDocument(), email: details?.email ?? '', accepted: termsAccepted }
}

/**
 * detailsChecks are the checks run before the call, in the words of the design
 * document ("Dados de cobrança", Errors); the API checks the same rules again.
 */
export function detailsChecks(draft: DetailsDraft): FieldCheck[] {
  return [
    ['name', draft.name.trim(), 'Informe o nome ou a razão social.', (name) => name.length >= 1 && name.length <= 100],
    ['document', draft.document.value, documentError(draft.document) ?? '', () => documentError(draft.document) === null],
    ['email', draft.email.trim(), 'Informe um e-mail válido.', (email) => emailShape.test(email) && email.length <= 254],
    ['acceptedTerms', draft.accepted ? 'accepted' : '', 'Aceite os termos para continuar.'],
  ]
}

/** toDetailsInput builds the body of "Salvar dados": the document as its kind and characters, without punctuation. */
export function toDetailsInput(draft: DetailsDraft): BillingDetailsInput {
  return { name: draft.name.trim(), document: documentInput(draft.document), email: draft.email.trim(), acceptedTerms: draft.accepted }
}
