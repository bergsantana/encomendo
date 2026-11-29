import { createRouter, createWebHistory, type RouterHistory } from 'vue-router'

import ConfirmationView from './features/checkout/views/ConfirmationView.vue'
import CheckoutView from './features/checkout/views/CheckoutView.vue'
import SummaryView from './features/checkout/views/SummaryView.vue'
import KitView from './features/kits/views/KitView.vue'
import LoginView from './features/login/views/LoginView.vue'
import OrderView from './features/minhas-encomendas/views/OrderView.vue'
import OrdersView from './features/minhas-encomendas/views/OrdersView.vue'
import MontePage from './features/monte-o-seu/views/MontePage.vue'
import TrackingView from './features/tracking/views/TrackingView.vue'
import type { Site } from './site'
import HomeView from './views/HomeView.vue'

declare module 'vue-router' {
  interface RouteMeta {
    /** cartBar shows the bar "{n} {peças} · R$ {total}" with "Ver pedido" on this screen. */
    cartBar?: boolean
    /** anyStatus lets the screen open while the page is unpublished or the store is unknown to the page route (tracking, the confirmation). */
    anyStatus?: boolean
  }
}

/** accountRoutes are the only screens the `conta` host opens. */
const accountRoutes = new Set(['entrar', 'minhas-encomendas', 'minhas-encomenda'])

/**
 * createStoreRouter builds the routes of the store app. The `conta` host
 * opens only Minhas encomendas (the list and one order) and Entrar.
 */
export function createStoreRouter(site: Site, history: RouterHistory = createWebHistory()) {
  const router = createRouter({
    history,
    routes: [
      { path: '/', name: 'home', component: HomeView, meta: { cartBar: true } },
      { path: '/kits/:id', name: 'kit', component: KitView, meta: { cartBar: true } },
      { path: '/monte', name: 'monte', component: MontePage, meta: { cartBar: true } },
      { path: '/pedido', name: 'pedido', component: SummaryView },
      { path: '/finalizar', name: 'finalizar', component: CheckoutView },
      { path: '/pedido-feito', name: 'pedido-feito', component: ConfirmationView, meta: { anyStatus: true } },
      { path: '/p/:token', name: 'acompanhar', component: TrackingView, meta: { anyStatus: true } },
      { path: '/entrar', name: 'entrar', component: LoginView, meta: { anyStatus: true } },
      { path: '/minhas-encomendas', name: 'minhas-encomendas', component: OrdersView, meta: { anyStatus: true } },
      { path: '/minhas-encomendas/:id', name: 'minhas-encomenda', component: OrderView, meta: { anyStatus: true } },
      { path: '/:rest(.*)*', redirect: '/' },
    ],
    scrollBehavior: (to) => (to.hash === '' ? { top: 0 } : { el: to.hash, behavior: 'smooth' }),
  })
  if (site.kind === 'account') {
    router.beforeEach((to) => (typeof to.name === 'string' && accountRoutes.has(to.name) ? true : { name: 'minhas-encomendas' }))
  }
  return router
}
