import { ApiError, getClientGoogleNonce, loginClientWithGoogle, requestClientEmailCode, verifyClientEmailCode } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

import { api } from '../../api'
import { storeErrorMessage } from '../../errors'
import { useClientStore } from '../../stores/client'

/** resendAfterSeconds is how long "Reenviar código" waits after a code was sent. */
export const resendAfterSeconds = 60

/** LoginStep is the screen: first the e-mail, then the code that was sent to it. */
export type LoginStep = 'email' | 'code'

// Client emails are ASCII only (ADR 0033): a look-alike letter must not share an account with a real address.
const emailShape = /^[!-~]+@[!-~]+\.[!-~]+$/

const googleRefused = 'Não conseguimos entrar com o Google. Tente de novo ou use o e-mail.'

const codeErrors = {
  code_expired: 'Código vencido. Peça um novo.',
  code_attempts: 'Muitas tentativas com este código. Peça um novo.',
}

/**
 * useLoginStore is the Entrar flow: ask for a code, send it back, or hand
 * over the Google ID token. A successful sign-in goes to the client store,
 * which keeps the session in memory. Messages are the design document's.
 */
export const useLoginStore = defineStore('login', () => {
  const client = useClientStore()
  const step = ref<LoginStep>('email')
  const email = ref('')
  const code = ref('')
  const emailError = ref<string | null>(null)
  const codeError = ref<string | null>(null)
  /** formError is a refusal that belongs to no field: Google refused, a rate limit, no connection. */
  const formError = ref<string | null>(null)
  /** notice explains why a code was sent, when the client did not ask for it by e-mail. */
  const notice = ref<string | null>(null)
  /** accountDeleted says the client just deleted their account, so Entrar greets them with "Sua conta foi excluída." */
  const accountDeleted = ref(false)
  const busy = ref(false)
  const resendIn = ref(0)
  /** googleLink is the single-use token a `google_needs_email_code` answer sent; it goes back with the code. */
  const googleLink = ref<string | undefined>(undefined)
  /** nonce is the single-use value Google's ID token must carry; null while none is ready. */
  const nonce = ref<string | null>(null)
  /** googleReady is false when no nonce could be had: the Google button is then left out. */
  const googleReady = ref(true)
  let timer: ReturnType<typeof setInterval> | undefined

  const resendLabel = computed(() => (resendIn.value > 0 ? `Reenviar em ${resendIn.value} s` : 'Reenviar código'))

  function stopCountdown(): void {
    clearInterval(timer)
    timer = undefined
  }

  function startCountdown(): void {
    stopCountdown()
    resendIn.value = resendAfterSeconds
    timer = setInterval(() => {
      resendIn.value -= 1
      if (resendIn.value <= 0) stopCountdown()
    }, 1000)
  }

  function clearErrors(): void {
    emailError.value = null
    codeError.value = null
    formError.value = null
  }

  function validEmail(): boolean {
    const text = email.value.trim()
    if (text === '') emailError.value = 'Informe seu e-mail.'
    else if (!emailShape.test(text)) emailError.value = 'Confira o e-mail.'
    else return true
    return false
  }

  async function sendCode(): Promise<boolean> {
    try {
      await requestClientEmailCode(api, email.value.trim())
      return true
    } catch (error) {
      if (error instanceof ApiError && error.status === 400) emailError.value = 'Confira o e-mail.'
      else formError.value = error instanceof ApiError ? storeErrorMessage(error) : 'Não foi possível enviar o código. Tente de novo.'
      return false
    }
  }

  /** requestCode is "Receber código": it validates the e-mail, sends the code and moves to the code step. */
  async function requestCode(): Promise<void> {
    clearErrors()
    if (!validEmail()) return
    busy.value = true
    const sent = await sendCode()
    busy.value = false
    if (!sent) return
    email.value = email.value.trim()
    code.value = ''
    notice.value = null
    accountDeleted.value = false
    step.value = 'code'
    startCountdown()
  }

  /** resend is "Reenviar código"; it does nothing while the wait runs. */
  async function resend(): Promise<void> {
    if (resendIn.value > 0 || busy.value) return
    clearErrors()
    busy.value = true
    const sent = await sendCode()
    busy.value = false
    if (sent) startCountdown()
  }

  /** verify is "Entrar" on the code step. */
  async function verify(): Promise<void> {
    clearErrors()
    const digits = code.value.replace(/\s+/g, '')
    if (!/^\d{6}$/.test(digits)) {
      codeError.value = 'Informe o código de 6 dígitos.'
      return
    }
    busy.value = true
    try {
      const session = await verifyClientEmailCode(api, { email: email.value, code: digits, ...(googleLink.value === undefined ? {} : { googleLink: googleLink.value }) })
      googleLink.value = undefined
      stopCountdown()
      client.signIn(session)
    } catch (error) {
      explainCodeFailure(error)
    } finally {
      busy.value = false
    }
  }

  function explainCodeFailure(error: unknown): void {
    if (!(error instanceof ApiError)) {
      formError.value = 'Não foi possível entrar. Tente de novo.'
      return
    }
    if (error.code === 'invalid_code') {
      const left = error.attemptsLeft
      codeError.value = left === undefined ? 'Código incorreto.' : `Código incorreto. Você tem mais ${left} ${left === 1 ? 'tentativa' : 'tentativas'}.`
      return
    }
    if (error.status === 400 && error.code === 'invalid') {
      codeError.value = 'Informe o código de 6 dígitos.'
      return
    }
    const message = storeErrorMessage(error, codeErrors)
    if (error.code === 'code_expired' || error.code === 'code_attempts') {
      // The code is dead: the client must be able to ask for a new one now, not after the wait.
      codeError.value = message
      stopCountdown()
      resendIn.value = 0
    } else formError.value = message
  }

  /** useOtherEmail is "Usar outro e-mail": back to the first step, forgetting the code and any Google link bound to the old address. */
  function useOtherEmail(): void {
    stopCountdown()
    resendIn.value = 0
    clearErrors()
    code.value = ''
    googleLink.value = undefined
    notice.value = null
    step.value = 'email'
  }

  /** prepareGoogle gets a fresh nonce for the Google button; it asks again after each attempt, because a nonce is single use. */
  async function prepareGoogle(): Promise<void> {
    try {
      nonce.value = (await getClientGoogleNonce(api)).nonce
      googleReady.value = true
    } catch {
      nonce.value = null
      googleReady.value = false
    }
  }

  /** loginWithGoogle sends the ID token Google Identity Services gave. */
  async function loginWithGoogle(idToken: string): Promise<void> {
    clearErrors()
    const used = nonce.value
    if (used === null || busy.value) return
    busy.value = true
    try {
      client.signIn(await loginClientWithGoogle(api, { idToken, nonce: used }))
    } catch (error) {
      explainGoogleFailure(error)
      await prepareGoogle()
    } finally {
      busy.value = false
    }
  }

  function explainGoogleFailure(error: unknown): void {
    if (error instanceof ApiError && error.code === 'google_needs_email_code' && error.email !== undefined) {
      email.value = error.email
      googleLink.value = error.googleLink
      code.value = ''
      notice.value = 'Para entrar com o Google, confirme este e-mail com o código.'
      step.value = 'code'
      startCountdown()
      return
    }
    if (error instanceof ApiError && (error.code === 'rate_limited' || error.status === 0 || error.status >= 500)) {
      formError.value = storeErrorMessage(error)
      return
    }
    formError.value = googleRefused
  }

  /** googleUnavailable leaves the Google button out: Google's script could not be loaded. */
  function googleUnavailable(): void {
    googleReady.value = false
  }

  /** reset forgets everything typed or held, for "Sair": the next client on this device must not find an address, a code or a Google link. */
  function reset(): void {
    stopCountdown()
    resendIn.value = 0
    step.value = 'email'
    email.value = ''
    code.value = ''
    clearErrors()
    notice.value = null
    accountDeleted.value = false
    googleLink.value = undefined
    nonce.value = null
    googleReady.value = true
    busy.value = false
  }

  /** showAccountDeleted makes Entrar say the account is gone; call it after `reset`, which clears it. */
  function showAccountDeleted(): void {
    accountDeleted.value = true
  }

  /** dispose stops the resend countdown when the screen goes away. */
  function dispose(): void {
    stopCountdown()
  }

  return {
    step,
    email,
    code,
    emailError,
    codeError,
    formError,
    notice,
    accountDeleted,
    busy,
    resendIn,
    resendLabel,
    googleLink,
    nonce,
    googleReady,
    requestCode,
    resend,
    verify,
    useOtherEmail,
    prepareGoogle,
    loginWithGoogle,
    googleUnavailable,
    showAccountDeleted,
    reset,
    dispose,
  }
})
