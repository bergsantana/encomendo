import { type AdsSettings, ApiError, getAdsSettings, saveAdsSettings } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../../api'
import { type FieldCheck, useForm } from '../../../composables/useForm'
import { errorMessage } from '../../../errorMessage'

const maxLength = 200
const httpsWords = 'Use um link que comece com https://.'
const codes = {
  version_conflict: 'As configurações de anúncios mudaram. Recarregue e tente de novo.',
}

/** checks is what the link needs before "Salvar" calls the API: empty (Encomendo's notice) or an https address of up to 200 characters. */
function checks(url: string): FieldCheck[] {
  return [
    ['privacyUrl', url, httpsWords, (text) => text === '' || /^https:\/\/\S+$/i.test(text)],
    ['privacyUrl', url, 'O link é longo demais.', (text) => text.length <= maxLength],
  ]
}

/**
 * useAdsPrivacyStore backs "Privacidade" in Configurações › Anúncios (ADR 0043,
 * phase 3): the store's own privacy link and the notice Encomendo serves when
 * there is none. Every role that reads Anúncios reads it (`ads:read`); the Dono
 * (`ads:connect`) saves. It works in any state of the Meta connection. The
 * link applies to the next "Formulário" ads only, as the screen says; the
 * server fixes it in the form when the form is made. A stale `version` is a
 * conflict with "Recarregar".
 */
export const useAdsPrivacyStore = defineStore('adsPrivacy', () => {
  const settings = shallowRef<AdsSettings | null>(null)
  const loadError = ref<string | null>(null)
  const notice = ref<string | null>(null)
  const conflict = ref(false)
  const form = useForm()

  /** open reads the settings, forgetting the messages of an earlier visit. */
  async function open(): Promise<void> {
    loadError.value = null
    notice.value = null
    conflict.value = false
    form.clear()
    try {
      settings.value = await getAdsSettings(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      settings.value = null
      // Meta off on the server: the section as a whole is not drawn, so there is nothing to say here.
      loadError.value = failure.status === 404 ? null : errorMessage(failure)
    }
  }

  /** save is "Salvar": the typed link, or none to go back to Encomendo's notice. It resolves whether it was saved. */
  async function save(typed: string): Promise<boolean> {
    const current = settings.value
    if (current === null) return false
    const url = typed.trim()
    notice.value = null
    conflict.value = false
    let refusal: string | null = null
    const saved = await form.attempt(checks(url), { byCode: codes }, async () => {
      try {
        settings.value = await saveAdsSettings(api, { privacyUrl: url === '' ? null : url, version: current.version })
      } catch (failure) {
        if (failure instanceof ApiError) refusal = failure.code
        throw failure
      }
    })
    conflict.value = refusal === 'version_conflict'
    if (saved) notice.value = url === '' ? 'Agora os formulários usam o aviso do Encomendo.' : 'Link salvo.'
    return saved
  }

  return { settings, loadError, notice, conflict, saving: form.submitting, error: form.error, fieldErrors: form.fieldErrors, open, save }
})
