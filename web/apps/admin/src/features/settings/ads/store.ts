import { ApiError, chooseMetaAssets, disconnectMeta, getMetaConnection, listMetaAssets, type MetaAssets, type MetaAssetsChoice, type MetaConnection, startMetaConnection } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../../api'
import { type FieldCheck, useForm } from '../../../composables/useForm'
import { errorMessage } from '../../../errorMessage'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { goToAuthorization } from '../shipping/authorize'

/** codes is the screen's wording for the answers Meta's routes add (ADR 0043). Meta's own text never reaches the screen. */
const codes = {
  provider_refused: 'A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo.',
  provider_unavailable: 'Não foi possível falar com a Meta agora. Tente de novo em instantes.',
  meta_not_connected: 'Conecte a Meta em Configurações › Anúncios.',
}

/** choiceChecks is what the three pickers need before "Salvar" calls the API. */
function choiceChecks(draft: MetaAssetsChoice): FieldCheck[] {
  return [
    ['pageId', draft.pageId, 'Escolha a Página do Facebook.'],
    ['adAccountId', draft.adAccountId, 'Escolha a conta de anúncios.'],
    ['datasetId', draft.datasetId, 'Escolha o conjunto de dados.'],
  ]
}

/**
 * useAdsSettingsStore backs Configurações › Anúncios (ADR 0043): the store's
 * Meta connection, as the API sends it. The state (`none`, `choosing`,
 * `connected`, `needs_reconnect`) is the server's; nothing is worked out here.
 * Everyone who reads Anúncios (`ads:read`) reads the connection; the Dono
 * (`ads:connect`) also reads the Pages, ad accounts and datasets and acts.
 * With the server's `META_ENABLED` off the connection answers 404 and the
 * section is not drawn at all (`available` is false), as with Melhor Envio.
 */
export const useAdsSettingsStore = defineStore('adsSettings', () => {
  const connection = shallowRef<MetaConnection | null>(null)
  /** available is false once the server answered 404: Meta is off on this server. */
  const available = ref(true)
  const loadError = ref<string | null>(null)
  /** planGated is true once the read answered `plan_feature_unavailable`: the store's plan has no Anúncios (Básico, ADR 0049), and the section offers the plans instead. */
  const planGated = ref(false)
  /** assets is what the pickers offer; null until read, and while the Dono is not choosing. */
  const assets = shallowRef<MetaAssets | null>(null)
  const assetsError = ref<string | null>(null)
  /** replacing is true while a connected Dono changes the choice ("Trocar"). */
  const replacing = ref(false)
  const choice = useForm()
  const notice = ref<string | null>(null)
  const actionError = ref<string | null>(null)
  /** connecting is true from "Conectar a Meta" until the browser leaves for Meta; it is reset when the address is refused and when Back restores this page. */
  const connecting = ref(false)
  const disconnecting = ref(false)

  /** choosing is true while the three pickers are on the screen: a fresh connection, or "Trocar". */
  const choosing = computed(() => connection.value?.state === 'choosing' || (connection.value?.state === 'connected' && replacing.value))

  // Back from Meta can restore this page from the browser's back-forward cache with
  // `connecting` still true; a page shown from that cache starts over.
  if (typeof window !== 'undefined') {
    window.addEventListener('pageshow', (event) => {
      if (event.persisted) connecting.value = false
    })
  }

  function forgetMessages(): void {
    choice.clear()
    notice.value = null
    actionError.value = null
  }

  /** loadAssets reads what the pickers offer; a failure leaves a message and no lists. */
  async function loadAssets(): Promise<void> {
    assets.value = null
    assetsError.value = null
    try {
      assets.value = await listMetaAssets(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      assetsError.value = errorMessage(failure, codes)
    }
  }

  /** open reads the connection and, while it is `choosing`, the assets; the API refuses them to a role other than the Dono, whose screen never shows the pickers. It forgets the messages of an earlier visit. */
  async function open(): Promise<void> {
    loadError.value = null
    planGated.value = false
    forgetMessages()
    replacing.value = false
    assets.value = null
    assetsError.value = null
    try {
      connection.value = await getMetaConnection(api)
      available.value = true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      connection.value = null
      if (failure.code === 'plan_feature_unavailable') {
        available.value = true
        planGated.value = true
        useStoreFeaturesStore().planFeatureUnavailable()
        return
      }
      if (failure.status === 404) {
        available.value = false
        return
      }
      loadError.value = errorMessage(failure, codes)
      return
    }
    if (connection.value.state === 'choosing') await loadAssets()
  }

  /** connect is "Conectar a Meta": the API makes the dialog address (and sets the cookie that binds the callback to this browser), and the browser goes there in the same tab. */
  async function connect(): Promise<void> {
    forgetMessages()
    connecting.value = true
    try {
      if (!goToAuthorization((await startMetaConnection(api)).url)) {
        connecting.value = false
        actionError.value = codes.provider_unavailable
      }
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      connecting.value = false
      actionError.value = errorMessage(failure, codes)
    }
  }

  /** replace is "Trocar": the connected Dono sees the pickers again. */
  async function replace(): Promise<void> {
    forgetMessages()
    replacing.value = true
    await loadAssets()
  }

  /** keep is "Cancelar" on "Trocar": the connection stays as it was. */
  function keep(): void {
    forgetMessages()
    replacing.value = false
  }

  /** saveChoice is "Salvar" on the pickers. It resolves whether it was saved. */
  async function saveChoice(draft: MetaAssetsChoice): Promise<boolean> {
    forgetMessages()
    return choice.attempt(choiceChecks(draft), { byCode: { ...codes, invalid: 'Confira os campos destacados.' } }, async () => {
      connection.value = await chooseMetaAssets(api, draft)
      replacing.value = false
      assets.value = null
      notice.value = 'Meta conectada.'
    })
  }

  /** disconnect is "Desconectar": the token is forgotten; ads already running stay in Meta. It resolves whether it worked. */
  async function disconnect(): Promise<boolean> {
    forgetMessages()
    disconnecting.value = true
    try {
      await disconnectMeta(api)
      connection.value = { state: 'none' }
      replacing.value = false
      assets.value = null
      notice.value = 'Meta desconectada.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      actionError.value = errorMessage(failure, codes)
      return false
    } finally {
      disconnecting.value = false
    }
  }

  return {
    connection,
    available,
    loadError,
    planGated,
    assets,
    assetsError,
    replacing,
    choosing,
    choiceSaving: choice.submitting,
    choiceError: choice.error,
    choiceFieldErrors: choice.fieldErrors,
    notice,
    actionError,
    connecting,
    disconnecting,
    open,
    loadAssets,
    connect,
    replace,
    keep,
    saveChoice,
    disconnect,
  }
})
