/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Domain the store subdomains hang from: encomendo.com.br in production, localhost locally. Shown when a store is created. */
  readonly VITE_STORE_BASE_DOMAIN?: string
  /** Where Meta's JavaScript SDK comes from. Unset in production (https://connect.facebook.net/pt_BR/sdk.js); only the dev stack's fake Meta sets it. */
  readonly VITE_META_SDK_URL?: string
  /** The origin whose `WA_EMBEDDED_SIGNUP` messages are believed. Unset in production (https://www.facebook.com); only the dev stack's fake Meta sets it. */
  readonly VITE_META_SIGNUP_ORIGIN?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
