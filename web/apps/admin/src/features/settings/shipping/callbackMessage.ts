/**
 * The sentences of the way back from Melhor Envio (ADR 0038, amendment A6).
 * The callback redirects to Configurações with `?melhorEnvio=<outcome>`; the
 * section shows one message, then drops the query. A value this list does
 * not know shows nothing, so a hand-made address cannot make the page say
 * something else.
 */
const byOutcome: Readonly<Record<string, { text: string; ok: boolean }>> = {
  conectado: { text: 'Melhor Envio conectado.', ok: true },
  recusado: { text: 'Você não autorizou o Encomendo no Melhor Envio. Nada foi conectado.', ok: false },
  expirado: { text: 'A conexão demorou demais ou foi aberta em outro navegador. Tente de novo.', ok: false },
  'sem-permissao': { text: 'Só o Dono da loja conecta o Melhor Envio.', ok: false },
  falhou: { text: 'Não foi possível conectar o Melhor Envio agora. Tente de novo em instantes.', ok: false },
}

/** callbackMessage is the message for the `melhorEnvio` query value, or null for none or an unknown one. `ok` says whether it is good news (a status) or a problem (an alert). */
export function callbackMessage(outcome: unknown): { text: string; ok: boolean } | null {
  return typeof outcome === 'string' ? (byOutcome[outcome] ?? null) : null
}
