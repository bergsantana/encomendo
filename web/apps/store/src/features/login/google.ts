/** googleScriptUrl is Google Identity Services. It is the one third-party script, loaded on `conta` only (docs/plans/m7-code-design.md, 6.3). */
export const googleScriptUrl = 'https://accounts.google.com/gsi/client'

/** GoogleCredential is what Google Identity Services hands the page after the client chose an account. */
export interface GoogleCredential {
  credential: string
}

/** GoogleIdentity is the part of `window.google.accounts.id` this page uses. */
export interface GoogleIdentity {
  accounts: {
    id: {
      initialize(config: { client_id: string; nonce: string; callback: (response: GoogleCredential) => void; ux_mode?: 'popup' }): void
      renderButton(
        parent: HTMLElement,
        options: { type: 'standard'; theme: 'outline'; size: 'large'; text: 'continue_with'; shape: 'rectangular'; locale: string; width: number },
      ): void
    }
  }
}

let loading: Promise<GoogleIdentity> | null = null

function identityOnWindow(): GoogleIdentity | undefined {
  return (window as unknown as { google?: GoogleIdentity }).google
}

/**
 * loadGoogleIdentity loads the Identity Services script once and resolves
 * with its API. A failure (blocked, offline) rejects and lets a later call
 * try again; the page then only offers the e-mail code.
 */
export function loadGoogleIdentity(): Promise<GoogleIdentity> {
  const existing = identityOnWindow()
  if (existing !== undefined) return Promise.resolve(existing)
  loading ??= new Promise<GoogleIdentity>((resolve, reject) => {
    const script = document.createElement('script')
    script.src = googleScriptUrl
    script.async = true
    script.onload = () => {
      const loaded = identityOnWindow()
      if (loaded === undefined) reject(new Error('google identity missing'))
      else resolve(loaded)
    }
    script.onerror = () => reject(new Error('google identity blocked'))
    document.head.append(script)
  }).catch((error: unknown) => {
    loading = null
    throw error
  })
  return loading
}
