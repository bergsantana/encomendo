import type { WhatsAppSignup } from '@encomendo/api'

/**
 * Meta's Embedded Signup for the WhatsApp (ADR 0043, phase 5). The Dono's click
 * on "Conectar o WhatsApp" loads Meta's JavaScript SDK, only in the admin and
 * never on the store page, and opens Meta's popup with `FB.login`. The popup
 * answers twice: `FB.login`'s callback carries a `code`, and Meta posts a
 * `WA_EMBEDDED_SIGNUP` message to this page with the ids of the WhatsApp
 * account and number. The two arrive in either order; the connection is
 * finished only with both, and the message is believed only from Meta's own
 * origin. The ids are then checked again by the server with Meta, so nothing
 * here is trusted for what it says. It lives in its own module so a test can
 * replace it.
 */

/** SignupResult is how the popup ended. */
export type SignupResult =
  | { kind: 'finished'; code: string; wabaId: string; phoneNumberId: string }
  | { kind: 'cancelled' }
  | { kind: 'blocked' }
  | { kind: 'timeout' }

interface LoginResponse {
  authResponse?: { code?: string } | null
}

/** FacebookSdk is the small part of Meta's SDK this page uses. */
interface FacebookSdk {
  init(options: { appId: string; version: string; autoLogAppEvents: boolean; xfbml: boolean }): void
  login(callback: (response: LoginResponse) => void, options: Record<string, unknown>): void
}

type SdkWindow = Window & { FB?: FacebookSdk; fbAsyncInit?: () => void }

/** SdkLoadError says Meta's script did not load: blocked by the browser, an extension or the network. */
export class SdkLoadError extends Error {
  constructor() {
    super('Meta SDK did not load')
    this.name = 'SdkLoadError'
  }
}

function fromBuild(value: unknown, fallback: string): string {
  return typeof value === 'string' && value !== '' ? value : fallback
}

/** sdkUrl is where Meta's SDK is loaded from; only the dev stack's fake Meta changes it at build time. */
export const sdkUrl = fromBuild(import.meta.env.VITE_META_SDK_URL, 'https://connect.facebook.net/pt_BR/sdk.js')
/** signupOrigin is the only origin whose `WA_EMBEDDED_SIGNUP` messages are believed. */
export const signupOrigin = fromBuild(import.meta.env.VITE_META_SIGNUP_ORIGIN, 'https://www.facebook.com')

/** popupTimeoutMs is how long the popup may stay open: the `state` the server gave lives 10 minutes. */
const popupTimeoutMs = 10 * 60 * 1000
/** blockedWithinMs is how fast a login with no answer is taken for a blocked window: nobody chooses and closes Meta's popup in this time. */
const blockedWithinMs = 1500

let loading: Promise<FacebookSdk> | null = null

/**
 * loadFacebookSdk adds Meta's script to the page, once, and resolves its `FB`
 * object. It is called only when the Dono clicks "Conectar o WhatsApp". A script
 * that cannot load rejects with `SdkLoadError` and may be tried again.
 */
export function loadFacebookSdk(): Promise<void> {
  const present = (window as SdkWindow).FB
  if (present !== undefined) return Promise.resolve()
  // One script for clicks that come while it loads; once it settled, `FB` itself says it is there, and a failure may be tried again.
  loading ??= new Promise<FacebookSdk>((resolve, reject) => {
    const script = document.createElement('script')
    script.src = sdkUrl
    script.async = true
    script.defer = true
    script.crossOrigin = 'anonymous'
    script.onload = () => {
      const loaded = (window as SdkWindow).FB
      if (loaded === undefined) reject(new SdkLoadError())
      else resolve(loaded)
    }
    script.onerror = () => {
      script.remove()
      reject(new SdkLoadError())
    }
    document.head.appendChild(script)
  }).finally(() => {
    loading = null
  })
  return loading.then(() => undefined)
}

function parseMessage(data: unknown): { type?: unknown; event?: unknown; data?: unknown } | null {
  if (typeof data === 'object' && data !== null) return data
  if (typeof data !== 'string') return null
  try {
    const parsed: unknown = JSON.parse(data)
    return typeof parsed === 'object' && parsed !== null ? parsed : null
  } catch {
    return null
  }
}

function text(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

/**
 * openEmbeddedSignup initialises the SDK with what the server gave and opens
 * Meta's popup. It resolves when the popup ends: `finished` with the code and
 * the two ids, `cancelled`, `blocked` (the browser held the window back) or
 * `timeout`. Call it after `loadFacebookSdk` resolved.
 */
export function openEmbeddedSignup(signup: WhatsAppSignup): Promise<SignupResult> {
  const sdk = (window as SdkWindow).FB
  if (sdk === undefined) return Promise.reject(new SdkLoadError())
  return new Promise<SignupResult>((resolve) => {
    let code = ''
    let ids: { wabaId: string; phoneNumberId: string } | null = null
    let done = false
    const opened = Date.now()

    function finish(result: SignupResult): void {
      if (done) return
      done = true
      clearTimeout(timer)
      window.removeEventListener('message', onMessage)
      resolve(result)
    }

    function settle(): void {
      if (code !== '' && ids !== null) finish({ kind: 'finished', code, ...ids })
    }

    function onMessage(event: MessageEvent): void {
      if (event.origin !== signupOrigin) return
      const message = parseMessage(event.data)
      if (message === null || message.type !== 'WA_EMBEDDED_SIGNUP') return
      if (message.event === 'CANCEL') {
        finish({ kind: 'cancelled' })
        return
      }
      if (message.event !== 'FINISH' && message.event !== 'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING') return
      const details = typeof message.data === 'object' && message.data !== null ? (message.data as Record<string, unknown>) : {}
      const wabaId = text(details.waba_id)
      const phoneNumberId = text(details.phone_number_id)
      if (wabaId === '' || phoneNumberId === '') return
      ids = { wabaId, phoneNumberId }
      settle()
    }

    const timer = setTimeout(() => finish({ kind: 'timeout' }), popupTimeoutMs)
    window.addEventListener('message', onMessage)

    sdk.init({ appId: signup.appId, version: signup.apiVersion, autoLogAppEvents: true, xfbml: false })
    sdk.login(
      (response) => {
        const given = response.authResponse?.code
        if (typeof given === 'string' && given !== '') {
          code = given
          settle()
          return
        }
        finish({ kind: Date.now() - opened < blockedWithinMs ? 'blocked' : 'cancelled' })
      },
      {
        config_id: signup.configId,
        response_type: 'code',
        override_default_response_type: true,
        extras: { setup: {}, ...(signup.featureType === undefined ? {} : { featureType: signup.featureType }), sessionInfoVersion: signup.sessionInfoVersion },
      },
    )
  })
}
