import '@encomendo/ui/tokens.css'
import '@encomendo/ui/fonts'

import { createPinia } from 'pinia'
import { createApp } from 'vue'

import App from './App.vue'
import { clientSession } from './api'
import { createStoreRouter } from './router'
import { resolveSite } from './site'

const baseDomain = import.meta.env.VITE_STORE_BASE_DOMAIN ?? 'encomendo.com.br'
const site = resolveSite(window.location.host, baseDomain)

// One client session for the whole page. Signing the client back in from the
// refresh cookie is best effort: any failure (offline, 429, 5xx) keeps the
// visitor anonymous, and ordering and tracking never wait for it.
if (site.kind !== 'unknown') void clientSession.restore().catch(() => false)

createApp(App, { site }).use(createPinia()).use(createStoreRouter(site)).mount('#app')
