import {
  ApiError,
  disconnectMelhorEnvio,
  getPostingFee,
  getShippingConnection,
  getShippingSettings,
  savePostingFee as savePostingFeeCall,
  saveShippingRules,
  saveShippingSettings,
  type ShippingConnection,
  type ShippingPostingFee,
  type ShippingSettings,
  startMelhorEnvioConnection,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../../api'
import { type FieldCheck, useForm } from '../../../composables/useForm'
import { errorMessage } from '../../../errorMessage'
import { useSessionStore } from '../../../stores/session'
import { goToAuthorization } from './authorize'
import { originChecks, originField, type ShippingDraft, toSettingsRequest } from './originForm'
import { postingFeeChecks, type PostingFeeDraft, postingFeeField, toPostingFeeRequest } from './postingFeeForm'
import { type RuleDraft, rulesChecks, toRulesRequest } from './rulesForm'

const fixTheFields = 'Confira os campos destacados.'
/** conflictMessage is the design document's sentence for a settings version someone else moved. */
export const conflictMessage = 'Outra pessoa alterou o envio. Recarregue para ver a versão atual.'
const unavailable = 'Não foi possível falar com o Melhor Envio agora. Tente de novo em instantes.'

/**
 * useShippingSettingsStore backs Configurações › Envio (the Dono): the sender
 * ("Endereço de envio") with "Declarar o valor dos produtos", the "Tabela de
 * frete" and the Melhor Envio link, as the API sends them. The state of the
 * link, the balance and every rule's wording about regions are the server's;
 * nothing is worked out here. The account and the balance are read only for
 * the role that connects (`shipping:connect`) and only while the server's
 * switch is on, so a server with Melhor Envio off never sees a 404 from here.
 *
 * "Remuneração por postagem" (ADR 0040) is its own form with its own save
 * (`shipping:fee`, the Dono and the Admin). It shares the settings' one
 * version: each save hands the new version to the other forms, so none of
 * them meets a false conflict. The Dono reads the fee with the settings
 * (`open`); the Admin, who never reads the sender, reads it alone
 * (`openPostingFee`).
 */
export const useShippingSettingsStore = defineStore('shippingSettings', () => {
  const session = useSessionStore()
  const settings = shallowRef<ShippingSettings | null>(null)
  /** connection is the account read from Melhor Envio, or null when not connected, not readable or off. */
  const connection = shallowRef<ShippingConnection | null>(null)
  const loadError = ref<string | null>(null)
  /** originKey and rulesKey change when a form must start over from the settings, after a read or its own save; a save of one never discards what is typed in the other. */
  const originKey = ref(0)
  const rulesKey = ref(0)
  /** postingFee is the fee and the settings' version, from the settings (the Dono) or read alone (the Admin). */
  const postingFee = shallowRef<ShippingPostingFee | null>(null)
  const postingFeeKey = ref(0)
  const origin = useForm()
  const rules = useForm()
  const fee = useForm()
  const originNotice = ref<string | null>(null)
  const rulesNotice = ref<string | null>(null)
  const feeNotice = ref<string | null>(null)
  /** conflict is set when a save met a newer version: "Recarregar" is offered. */
  const conflict = ref(false)
  const connectionNotice = ref<string | null>(null)
  const connectionError = ref<string | null>(null)
  /** connecting is true from "Conectar Melhor Envio" until the browser leaves for Melhor Envio; it is reset when the address is refused and when Back restores this page. */
  const connecting = ref(false)
  const disconnecting = ref(false)

  // Back from Melhor Envio can restore this page from the browser's back-forward cache with
  // `connecting` still true; a page shown from that cache starts over.
  if (typeof window !== 'undefined') {
    window.addEventListener('pageshow', (event) => {
      if (event.persisted) connecting.value = false
    })
  }

  function forgetMessages(): void {
    origin.clear()
    rules.clear()
    fee.clear()
    originNotice.value = null
    rulesNotice.value = null
    feeNotice.value = null
    conflict.value = false
    connectionNotice.value = null
    connectionError.value = null
  }

  /** readConnection reads the account and balance of a connected store; the screen works without them, so a failed read leaves them out. */
  async function readConnection(read: ShippingSettings): Promise<void> {
    connection.value = null
    if (!read.melhorEnvioEnabled || read.connection.state !== 'connected' || !session.can('shipping:connect')) return
    try {
      connection.value = await getShippingConnection(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /** adopt keeps settings the API answered, and the fee and version in them for the fee form. */
  function adopt(read: ShippingSettings): void {
    settings.value = read
    postingFee.value = { postingFee: read.postingFee, version: read.version }
  }

  /** open reads the settings and, for a connected store, the account. It forgets the messages of an earlier visit. */
  async function open(): Promise<void> {
    loadError.value = null
    forgetMessages()
    try {
      const read = await getShippingSettings(api)
      adopt(read)
      originKey.value += 1
      rulesKey.value += 1
      postingFeeKey.value += 1
      await readConnection(read)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      loadError.value = errorMessage(failure)
    }
  }

  /**
   * openPostingFee reads the fee alone, for a role that sets it without
   * reading the rest of Envio (`shipping:fee` without `settings:write`).
   */
  async function openPostingFee(): Promise<void> {
    loadError.value = null
    forgetMessages()
    try {
      postingFee.value = await getPostingFee(api)
      postingFeeKey.value += 1
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      loadError.value = errorMessage(failure)
    }
  }

  /** run saves through a form: its checks, its messages, and the version conflict. `key` is the form's, restarted from the answer `call` kept. */
  function run(form: ReturnType<typeof useForm>, checks: FieldCheck[], call: () => Promise<void>, done: string, notice: typeof originNotice, key: typeof originKey): Promise<boolean> {
    forgetMessages()
    return form.attempt(checks, { byCode: { version_conflict: conflictMessage, invalid: fixTheFields } }, async () => {
      try {
        await call()
        key.value += 1
        notice.value = done
      } catch (failure) {
        conflict.value = failure instanceof ApiError && failure.code === 'version_conflict'
        throw failure
      }
    })
  }

  /** saveOrigin is "Salvar" on "Endereço de envio" and "Declarar o valor dos produtos". It resolves whether it was saved. */
  async function saveOrigin(draft: ShippingDraft): Promise<boolean> {
    const current = settings.value
    if (current === null) return false
    const saved = await run(origin, originChecks(draft.origin), async () => adopt(await saveShippingSettings(api, toSettingsRequest(draft, current.version))), 'Endereço de envio salvo.', originNotice, originKey)
    origin.fieldErrors.value = Object.fromEntries(Object.entries(origin.fieldErrors.value).map(([field, message]) => [originField(field), message]))
    if (saved) await readConnection(settings.value ?? current)
    return saved
  }

  /** saveRules is "Salvar tabela": every rule, in order. It resolves whether it was saved. */
  async function saveRules(rows: readonly RuleDraft[]): Promise<boolean> {
    const current = settings.value
    if (current === null) return false
    return run(rules, rulesChecks(rows), async () => adopt(await saveShippingRules(api, toRulesRequest(rows, current.version))), 'Tabela de frete salva.', rulesNotice, rulesKey)
  }

  /**
   * savePostingFee is "Salvar remuneração". It sends the version the screen
   * holds now, which an origin or rules save may have moved, and hands the
   * new one to the other forms without restarting what is typed in them. It
   * resolves whether it was saved.
   */
  async function savePostingFee(draft: PostingFeeDraft): Promise<boolean> {
    const current = postingFee.value
    if (current === null) return false
    const saved = await run(
      fee,
      postingFeeChecks(draft),
      async () => {
        const answer = await savePostingFeeCall(api, toPostingFeeRequest(draft, settings.value?.version ?? current.version))
        postingFee.value = answer
        if (settings.value !== null) settings.value = { ...settings.value, postingFee: answer.postingFee, version: answer.version }
      },
      'Remuneração por postagem salva.',
      feeNotice,
      postingFeeKey,
    )
    fee.fieldErrors.value = Object.fromEntries(Object.entries(fee.fieldErrors.value).map(([field, message]) => [postingFeeField(field), message]))
    return saved
  }

  /**
   * connect is "Conectar Melhor Envio" and "Reconectar": the API makes the
   * authorization address (and sets the cookie that binds the callback to this
   * browser), and the browser goes there in the same tab.
   */
  async function connect(): Promise<void> {
    connectionNotice.value = null
    connectionError.value = null
    connecting.value = true
    try {
      if (!goToAuthorization((await startMelhorEnvioConnection(api)).authorizeUrl)) {
        connecting.value = false
        connectionError.value = unavailable
      }
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      connecting.value = false
      connectionError.value = errorMessage(failure, { provider_unavailable: unavailable })
    }
  }

  /** disconnect is "Desconectar": the tokens are forgotten; labels already bought stay valid. It resolves whether it worked. */
  async function disconnect(): Promise<boolean> {
    connectionNotice.value = null
    connectionError.value = null
    disconnecting.value = true
    try {
      await disconnectMelhorEnvio(api)
      adopt(await getShippingSettings(api))
      connection.value = null
      connectionNotice.value = 'Melhor Envio desconectado.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      connectionError.value = errorMessage(failure)
      return false
    } finally {
      disconnecting.value = false
    }
  }

  return {
    settings,
    connection,
    loadError,
    originKey,
    rulesKey,
    originSaving: origin.submitting,
    originError: origin.error,
    originFieldErrors: origin.fieldErrors,
    originNotice,
    rulesSaving: rules.submitting,
    rulesError: rules.error,
    rulesFieldErrors: rules.fieldErrors,
    rulesNotice,
    postingFee,
    postingFeeKey,
    feeSaving: fee.submitting,
    feeError: fee.error,
    feeFieldErrors: fee.fieldErrors,
    feeNotice,
    conflict,
    connectionNotice,
    connectionError,
    connecting,
    disconnecting,
    open,
    openPostingFee,
    saveOrigin,
    saveRules,
    savePostingFee,
    connect,
    disconnect,
  }
})
