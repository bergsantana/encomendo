import { ApiError, completeWhatsAppSignup, disconnectWhatsApp, getWhatsAppAccount, startWhatsAppSignup, type WhatsAppAccount } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../../api'
import { errorMessage } from '../../../errorMessage'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { loadFacebookSdk, openEmbeddedSignup, type SignupResult } from './embeddedSignup'

/** codes is the screen's wording for the answers the WhatsApp routes add (docs/product/design-document.md, "WhatsApp para campanhas"). Meta's own text never reaches the screen. */
const codes = {
  forbidden: 'Só o dono da loja pode conectar o WhatsApp.',
  provider_refused: 'Não foi possível conectar o WhatsApp. Tente de novo.',
  provider_unavailable: 'Não foi possível falar com a Meta agora. Tente de novo em instantes.',
}

const failed = 'Não foi possível conectar o WhatsApp. Tente de novo.'

/** endings is what each way the popup can end says when the connection did not finish. */
const endings: Record<Exclude<SignupResult['kind'], 'finished'>, string> = {
  cancelled: 'A conexão com o WhatsApp foi cancelada.',
  blocked: 'O navegador bloqueou a janela da Meta. Permita janelas deste site e tente de novo.',
  timeout: 'O tempo para conectar acabou. Tente de novo.',
}

/** completeMessage words a refusal of "completar": the field the server blames says what to tell the Dono. */
function completeMessage(failure: ApiError): string {
  if (failure.status === 400) {
    const fields = failure.fieldIssues.map((issue) => issue.field)
    if (fields.includes('phoneNumberId')) return 'Este número de WhatsApp já está conectado a outra loja do Encomendo.'
    if (fields.includes('state')) return endings.timeout
    return failed
  }
  if (failure.status === 403) return codes.forbidden
  return errorMessage(failure, codes)
}

/**
 * useWhatsAppStore backs "WhatsApp para campanhas" in Configurações › Anúncios
 * (ADR 0043, phase 5): the store's WhatsApp account as the API sends it (`none`,
 * `connected`, `needs_reconnect`). Everyone who reads Anúncios (`ads:read`)
 * reads it; the Dono (`ads:connect`) connects and disconnects. Connecting loads
 * Meta's SDK and opens its popup only on the click, and only here in the admin;
 * the popup's answer is then finished on the server, which checks the ids with
 * Meta. The state, the number, the quality and the limit are the server's and
 * nothing is worked out here. With WhatsApp campaigns off on the server the API
 * answers 404 and the section is not drawn (`available` is false).
 */
export const useWhatsAppStore = defineStore('whatsApp', () => {
  const account = shallowRef<WhatsAppAccount | null>(null)
  const available = ref(true)
  const loadError = ref<string | null>(null)
  const notice = ref<string | null>(null)
  const actionError = ref<string | null>(null)
  /** connecting is true from the click until the connection ended or failed. */
  const connecting = ref(false)
  /** waiting is true while Meta's window is open: "Termine a conexão na janela da Meta.". */
  const waiting = ref(false)
  const disconnecting = ref(false)

  function forget(): void {
    notice.value = null
    actionError.value = null
  }

  function turnedOff(failure: ApiError): boolean {
    if (failure.status !== 404) return false
    available.value = false
    account.value = null
    useStoreFeaturesStore().campaignsTurnedOff()
    return true
  }

  /** open reads the account, forgetting the messages of an earlier visit. */
  async function open(): Promise<void> {
    forget()
    loadError.value = null
    available.value = true
    try {
      account.value = await getWhatsAppAccount(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      account.value = null
      if (!turnedOff(failure)) loadError.value = errorMessage(failure)
    }
  }

  /** finish gives the server what Meta's popup answered and keeps the account it answers. */
  async function finish(state: string, result: Extract<SignupResult, { kind: 'finished' }>): Promise<void> {
    account.value = await completeWhatsAppSignup(api, { state, code: result.code, wabaId: result.wabaId, phoneNumberId: result.phoneNumberId })
    notice.value = 'WhatsApp conectado.'
  }

  /**
   * connect is "Conectar o WhatsApp". The server's parameters and Meta's script
   * are asked for together, so the popup opens as soon as both are there and
   * the browser still counts it as the click's. A script the browser blocks, a
   * popup it holds back and a window the Dono closes each say so.
   */
  async function connect(): Promise<void> {
    if (connecting.value) return
    forget()
    connecting.value = true
    try {
      const [signup] = await Promise.all([startWhatsAppSignup(api), loadFacebookSdk()])
      waiting.value = true
      const result = await openEmbeddedSignup(signup)
      waiting.value = false
      if (result.kind === 'finished') await finish(signup.state, result)
      else actionError.value = endings[result.kind]
    } catch (failure) {
      waiting.value = false
      if (failure instanceof ApiError) {
        if (!turnedOff(failure)) actionError.value = completeMessage(failure)
      } else if (failure instanceof Error && failure.name === 'SdkLoadError') actionError.value = failed
      else throw failure
    } finally {
      connecting.value = false
      waiting.value = false
    }
  }

  /** disconnect is "Desconectar": the token is forgotten and a campaign in sending is cancelled; templates, campaigns and aceites stay. It resolves whether it worked. */
  async function disconnect(): Promise<boolean> {
    forget()
    disconnecting.value = true
    try {
      await disconnectWhatsApp(api)
      account.value = account.value === null ? null : { state: 'none', costPerMessage: account.value.costPerMessage }
      notice.value = 'WhatsApp desconectado.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      actionError.value = errorMessage(failure, codes)
      return false
    } finally {
      disconnecting.value = false
    }
  }

  return { account, available, loadError, notice, actionError, connecting, waiting, disconnecting, open, connect, disconnect }
})
