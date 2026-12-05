import { createRouter, createWebHistory, type RouteLocationNormalized, type RouterHistory, type RouterScrollBehavior } from 'vue-router'

import ConfirmationView from './features/checkout/views/ConfirmationView.vue'
import CheckoutView from './features/checkout/views/CheckoutView.vue'
import SummaryView from './features/checkout/views/SummaryView.vue'
import KitView from './features/kits/views/KitView.vue'
import LoginView from './features/login/views/LoginView.vue'
import OrderView from './features/minhas-encomendas/views/OrderView.vue'
import PrivacyView from './features/privacidade/views/PrivacyView.vue'
import OrdersView from './features/minhas-encomendas/views/OrdersView.vue'
import MontePage from './features/monte-o-seu/views/MontePage.vue'
import TrackingView from './features/tracking/views/TrackingView.vue'
import { prefersReducedMotion } from './sectionNavigation'
import type { Site } from './site'
import HomeView from './views/HomeView.vue'

declare module 'vue-router' {
  interface RouteMeta {
    /** cartBar shows the bar "{n} {peças} · R$ {total}" with "Ver pedido" on this screen. */
    cartBar?: boolean
    /** anyStatus lets the screen open while the page is unpublished or the store is unknown to the page route (tracking, the confirmation). */
    anyStatus?: boolean
    /** plainHeader leaves the cart and the section links out of the store header: the privacy notice has no cart. */
    plainHeader?: boolean
    /** noNotice keeps the notices from opening by themselves here: the measuring notice (ADR 0043) and "Esta loja ainda não recebe pedidos pelo site." (ADR 0048). It is the privacy notice, tracking, Pedido feito, Entrar and Minhas encomendas. */
    noNotice?: boolean
  }
}

/**
 * storeScrollBehavior decides where a navigation leaves the scroll. A saved
 * position (back and forward) is restored; a hash scrolls to its anchor; a
 * change that only touches the query of the home (Kits prontos) keeps the
 * position, because `useSectionNavigation().go` scrolls to its target itself
 * and the router's own scroll would run after it and throw the page to the top;
 * every other navigation starts at the top.
 */
export const storeScrollBehavior: RouterScrollBehavior = (to: RouteLocationNormalized, from: RouteLocationNormalized, savedPosition) => {
  if (savedPosition !== null) return savedPosition
  if (to.hash !== '') return { el: to.hash, behavior: prefersReducedMotion() ? 'auto' : 'smooth' }
  if (to.name === 'home' && from.name === 'home' && to.path === from.path) return false
  return { top: 0 }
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
      { path: '/pedido-feito', name: 'pedido-feito', component: ConfirmationView, meta: { anyStatus: true, noNotice: true } },
      { path: '/p/:token', name: 'acompanhar', component: TrackingView, meta: { anyStatus: true, noNotice: true } },
      // Encomendo's approved notice for the store (ADR 0043): it opens while the page is off the air, with no cart.
      { path: '/privacidade', name: 'privacidade', component: PrivacyView, meta: { anyStatus: true, plainHeader: true, noNotice: true } },
      { path: '/entrar', name: 'entrar', component: LoginView, meta: { anyStatus: true, noNotice: true } },
      { path: '/minhas-encomendas', name: 'minhas-encomendas', component: OrdersView, meta: { anyStatus: true, noNotice: true } },
      { path: '/minhas-encomendas/:id', name: 'minhas-encomenda', component: OrderView, meta: { anyStatus: true, noNotice: true } },
      { path: '/:rest(.*)*', redirect: '/' },
    ],
    scrollBehavior: storeScrollBehavior,
  })
  if (site.kind === 'account') {
    router.beforeEach((to) => (typeof to.name === 'string' && accountRoutes.has(to.name) ? true : { name: 'minhas-encomendas' }))
  }
  return router
}
