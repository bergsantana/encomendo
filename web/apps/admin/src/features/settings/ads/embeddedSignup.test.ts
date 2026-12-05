import type { WhatsAppSignup } from '@encomendo/api'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadFacebookSdk, openEmbeddedSignup, SdkLoadError, sdkUrl, signupOrigin } from './embeddedSignup'

// Meta's Embedded Signup for the WhatsApp (ADR 0043, phase 5): the SDK is added
// only when asked for, Meta's popup is opened with what the server gave, and the
// `WA_EMBEDDED_SIGNUP` message is believed only from Meta's own origin.

type Login = (response: { authResponse?: { code?: string } | null }) => void

interface FakeSdk {
  init: ReturnType<typeof vi.fn>
  login: ReturnType<typeof vi.fn<(callback: Login, options: Record<string, unknown>) => void>>
}

const signup: WhatsAppSignup = { appId: 'app-1', configId: 'cfg-1', apiVersion: 'v27.0', state: 'state-1', sessionInfoVersion: '3' }

function install(): FakeSdk {
  const sdk: FakeSdk = { init: vi.fn(), login: vi.fn() }
  ;(window as unknown as { FB?: FakeSdk }).FB = sdk
  return sdk
}

function post(data: unknown, origin = signupOrigin): void {
  window.dispatchEvent(new MessageEvent('message', { origin, data: typeof data === 'string' ? data : JSON.stringify(data) }))
}

const finish = (ids: Record<string, string> = { waba_id: 'waba-1', phone_number_id: 'phone-1' }, event = 'FINISH') => ({ type: 'WA_EMBEDDED_SIGNUP', event, data: ids })

beforeEach(() => {
  vi.useFakeTimers()
})
afterEach(() => {
  vi.useRealTimers()
  delete (window as unknown as { FB?: unknown }).FB
  document.head.querySelectorAll('script').forEach((script) => script.remove())
})

describe('the origin and the address of Meta', () => {
  it('are Meta\'s own, with no override in the build', () => {
    expect(signupOrigin).toBe('https://www.facebook.com')
    expect(sdkUrl).toBe('https://connect.facebook.net/pt_BR/sdk.js')
  })
})

describe('loadFacebookSdk', () => {
  it('adds nothing until it is asked, then adds Meta\'s script once and resolves when it loads', async () => {
    expect(document.head.querySelector('script')).toBeNull()

    const first = loadFacebookSdk()
    const second = loadFacebookSdk()
    const scripts = document.head.querySelectorAll('script')
    expect(scripts).toHaveLength(1)
    expect(scripts[0]?.getAttribute('src')).toBe('https://connect.facebook.net/pt_BR/sdk.js')
    ;(window as unknown as { FB?: FakeSdk }).FB = { init: vi.fn(), login: vi.fn() }
    scripts[0]?.dispatchEvent(new Event('load'))

    await expect(first).resolves.toBeUndefined()
    await expect(second).resolves.toBeUndefined()
    // Loaded: a later call needs no second script.
    await loadFacebookSdk()
    expect(document.head.querySelectorAll('script')).toHaveLength(1)
  })

  it('rejects when the script cannot load, and tries again on the next click', async () => {
    const first = loadFacebookSdk()
    document.head.querySelector('script')?.dispatchEvent(new Event('error'))
    await expect(first).rejects.toBeInstanceOf(SdkLoadError)
    expect(document.head.querySelector('script')).toBeNull()

    const again = loadFacebookSdk()
    expect(document.head.querySelectorAll('script')).toHaveLength(1)
    ;(window as unknown as { FB?: FakeSdk }).FB = { init: vi.fn(), login: vi.fn() }
    document.head.querySelector('script')?.dispatchEvent(new Event('load'))
    await expect(again).resolves.toBeUndefined()
  })

  it('rejects a script that loads and leaves no FB', async () => {
    const pending = loadFacebookSdk()
    document.head.querySelector('script')?.dispatchEvent(new Event('load'))

    await expect(pending).rejects.toBeInstanceOf(SdkLoadError)
  })
})

describe('openEmbeddedSignup', () => {
  it('starts Meta\'s SDK with the app and version and opens the login with the configuration and the extras', () => {
    const sdk = install()

    void openEmbeddedSignup({ ...signup, featureType: 'whatsapp_business_app_onboarding' })

    expect(sdk.init).toHaveBeenCalledWith({ appId: 'app-1', version: 'v27.0', autoLogAppEvents: true, xfbml: false })
    expect(sdk.login.mock.calls[0]?.[1]).toEqual({
      config_id: 'cfg-1',
      response_type: 'code',
      override_default_response_type: true,
      extras: { setup: {}, featureType: 'whatsapp_business_app_onboarding', sessionInfoVersion: '3' },
    })
  })

  it('leaves featureType out when the server gave none', () => {
    const sdk = install()

    void openEmbeddedSignup(signup)

    expect(sdk.login.mock.calls[0]?.[1]).toMatchObject({ extras: { setup: {}, sessionInfoVersion: '3' } })
    expect(JSON.stringify(sdk.login.mock.calls[0]?.[1])).not.toContain('featureType')
  })

  it('finishes with the code and the ids when the message comes first, and when the code comes first', async () => {
    const sdk = install()
    const first = openEmbeddedSignup(signup)
    post(finish())
    sdk.login.mock.calls[0]?.[0]({ authResponse: { code: 'code-1' } })
    await expect(first).resolves.toEqual({ kind: 'finished', code: 'code-1', wabaId: 'waba-1', phoneNumberId: 'phone-1' })

    const second = openEmbeddedSignup(signup)
    sdk.login.mock.calls[1]?.[0]({ authResponse: { code: 'code-2' } })
    post(finish({ waba_id: 'waba-2', phone_number_id: 'phone-2' }, 'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING'))
    await expect(second).resolves.toEqual({ kind: 'finished', code: 'code-2', wabaId: 'waba-2', phoneNumberId: 'phone-2' })
  })

  it('reads the message as an object too', async () => {
    const sdk = install()
    const pending = openEmbeddedSignup(signup)

    window.dispatchEvent(new MessageEvent('message', { origin: signupOrigin, data: finish() }))
    sdk.login.mock.calls[0]?.[0]({ authResponse: { code: 'code-1' } })

    await expect(pending).resolves.toMatchObject({ kind: 'finished' })
  })

  it.each(['https://evil.example', 'https://www.facebook.com.evil.example', 'http://www.facebook.com', 'https://web.facebook.com', ''])('does not believe a message from %s', async (origin) => {
    const sdk = install()
    const pending = openEmbeddedSignup(signup)

    post(finish(), origin)
    post({ type: 'WA_EMBEDDED_SIGNUP', event: 'CANCEL' }, origin)
    sdk.login.mock.calls[0]?.[0]({ authResponse: { code: 'code-1' } })
    await vi.advanceTimersByTimeAsync(11 * 60 * 1000)

    await expect(pending).resolves.toEqual({ kind: 'timeout' })
  })

  it('ignores a message that is not Meta\'s signup, is not JSON, or lacks an id', async () => {
    const sdk = install()
    const pending = openEmbeddedSignup(signup)

    post('not json')
    post({ type: 'OTHER', event: 'FINISH', data: { waba_id: 'w', phone_number_id: 'p' } })
    post(finish({ waba_id: 'waba-1' }))
    post(finish({ waba_id: 'waba-1', phone_number_id: '' }))
    post({ type: 'WA_EMBEDDED_SIGNUP', event: 'FINISH' })
    post({ type: 'WA_EMBEDDED_SIGNUP', event: 'PAGE_VIEW' })
    sdk.login.mock.calls[0]?.[0]({ authResponse: { code: 'code-1' } })
    await vi.advanceTimersByTimeAsync(11 * 60 * 1000)

    await expect(pending).resolves.toEqual({ kind: 'timeout' })
  })

  it('ends as cancelled on Meta\'s CANCEL message', async () => {
    install()
    const pending = openEmbeddedSignup(signup)

    post({ type: 'WA_EMBEDDED_SIGNUP', event: 'CANCEL', data: { current_step: 'Phone' } })

    await expect(pending).resolves.toEqual({ kind: 'cancelled' })
  })

  it('takes a login that answers at once with no code for a window the browser held back', async () => {
    const sdk = install()
    const pending = openEmbeddedSignup(signup)

    sdk.login.mock.calls[0]?.[0]({ authResponse: null })

    await expect(pending).resolves.toEqual({ kind: 'blocked' })
  })

  it('takes a login that ends with no code later for a window the person closed', async () => {
    const sdk = install()
    const pending = openEmbeddedSignup(signup)

    await vi.advanceTimersByTimeAsync(8000)
    sdk.login.mock.calls[0]?.[0]({})

    await expect(pending).resolves.toEqual({ kind: 'cancelled' })
  })

  it('gives up after ten minutes, the time the state lives, and stops listening', async () => {
    const sdk = install()
    const pending = openEmbeddedSignup(signup)

    await vi.advanceTimersByTimeAsync(10 * 60 * 1000)
    await expect(pending).resolves.toEqual({ kind: 'timeout' })

    // A late message and a late answer change nothing.
    post(finish())
    sdk.login.mock.calls[0]?.[0]({ authResponse: { code: 'late' } })
  })

  it('rejects when Meta\'s SDK is not there', async () => {
    await expect(openEmbeddedSignup(signup)).rejects.toBeInstanceOf(SdkLoadError)
  })
})
