import '@encomendo/ui/tokens.css'
import '@encomendo/ui/fonts'

import { createPinia } from 'pinia'
import { createApp } from 'vue'

import App from './App.vue'
import { baseDomain } from './config'
import { takeArrival } from './features/medicao/arrival'
import { useMeasurementStore } from './features/medicao/store'
import { createStoreRouter } from './router'
import { resolveSite } from './site'
import { useClientStore } from './stores/client'

const site = resolveSite(window.location.host, baseDomain)

// The arrival from an ad (Meta's click id and the utm_* of the address) is read first of all, before the router reads the
// address and before any redirect (the "Serve em" question sends /monte to /), and then taken off the address bar so a link
// the visitor shares does not carry the click (ADR 0043, phase 4). It waits in memory until the visitor answers the notice.
const arrival = site.kind === 'store' ? takeArrival(window) : null

// One client session for the whole page. Signing the client back in from the
// refresh cookie is best effort: any failure (offline, 429, 5xx) keeps the
// visitor anonymous, and ordering and tracking never wait for it.
const pinia = createPinia()
if (site.kind === 'store') useMeasurementStore(pinia).open(site.slug, arrival)
const app = createApp(App, { site }).use(pinia).use(createStoreRouter(site))
if (site.kind !== 'unknown') void useClientStore(pinia).ensureRestored()
app.mount('#app')
