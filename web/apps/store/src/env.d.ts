/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Domain the store subdomains hang from: encomendo.com.br in production, localhost locally. */
  readonly VITE_STORE_BASE_DOMAIN?: string
  /** Google Identity Services client id; empty turns Google sign-in off. */
  readonly VITE_GOOGLE_CLIENT_ID?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
