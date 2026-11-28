import '@encomendo/ui/tokens.css'
import '@encomendo/ui/fonts'

import { createPinia } from 'pinia'
import { createApp } from 'vue'

import App from './App.vue'
import { baseDomain } from './config'
import { createStoreRouter } from './router'
import { resolveSite } from './site'
import { useClientStore } from './stores/client'

const site = resolveSite(window.location.host, baseDomain)

// One client session for the whole page. Signing the client back in from the
// refresh cookie is best effort: any failure (offline, 429, 5xx) keeps the
// visitor anonymous, and ordering and tracking never wait for it.
const pinia = createPinia()
const app = createApp(App, { site }).use(pinia).use(createStoreRouter(site))
if (site.kind !== 'unknown') void useClientStore(pinia).ensureRestored()
app.mount('#app')
