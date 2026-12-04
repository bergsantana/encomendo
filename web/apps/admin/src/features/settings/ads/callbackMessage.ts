/**
 * The sentences of the way back from Meta (ADR 0043). The callback redirects
 * to Configurações with `?meta=<outcome>#anuncios`; the section shows one
 * message, then drops the query. A value this list does not know shows
 * nothing, so a hand-made address cannot make the page say something else.
 */
const byOutcome: Readonly<Record<string, { text: string; ok: boolean }>> = {
  conectado: { text: 'Meta conectada. Agora escolha a página, a conta de anúncios e o conjunto de dados.', ok: true },
  recusado: { text: 'A conexão com a Meta foi cancelada.', ok: false },
  expirado: { text: 'O tempo para conectar acabou. Tente de novo.', ok: false },
  'sem-permissao': { text: 'Só o dono da loja pode conectar a Meta.', ok: false },
  falhou: { text: 'Não foi possível conectar a Meta. Tente de novo.', ok: false },
}

/** callbackMessage is the message for the `meta` query value, or null for none or an unknown one. `ok` says whether it is good news (a status) or a problem (an alert). */
export function callbackMessage(outcome: unknown): { text: string; ok: boolean } | null {
  return typeof outcome === 'string' ? (byOutcome[outcome] ?? null) : null
}
