import { createRouter, createWebHistory, type Router, type RouteRecordRaw, type RouterHistory } from 'vue-router'

import DashboardLayout from '../layouts/DashboardLayout.vue'
import { createAuthGuard } from './guards'

/**
 * Routes are added by each feature as it lands. `requiresAuth` and
 * `requiresStore` on the dashboard protect every screen inside it;
 * `permission` on a screen only hides it, since the API checks every call
 * again.
 */
export const routes: RouteRecordRaw[] = [
  {
    path: '/entrar',
    name: 'login',
    component: () => import('../features/auth/views/LoginView.vue'),
    meta: { guestOnly: true },
  },
  {
    path: '/criar-conta',
    name: 'signup',
    component: () => import('../features/auth/views/SignUpView.vue'),
    meta: { guestOnly: true },
  },
  {
    path: '/esqueci-a-senha',
    name: 'forgot-password',
    component: () => import('../features/auth/views/ForgotPasswordView.vue'),
    meta: { guestOnly: true },
  },
  {
    // Public: a member who is signed in can accept an invitation to another store.
    path: '/convite',
    name: 'invitation',
    component: () => import('../features/auth/views/InvitationView.vue'),
  },
  {
    path: '/lojas',
    name: 'stores',
    component: () => import('../features/auth/views/StorePickerView.vue'),
    meta: { requiresAuth: true },
  },
  {
    // Every role but the Dono lands here while the store is suspended or cancelled for not paying Encomendo (ADR 0049).
    path: '/loja-suspensa',
    name: 'unpaid',
    component: () => import('../features/settings/plan/UnpaidView.vue'),
    meta: { requiresAuth: true },
  },
  {
    path: '/',
    component: DashboardLayout,
    meta: { requiresAuth: true, requiresStore: true },
    children: [
      { path: '', redirect: { name: 'hoje' } },
      { path: 'hoje', name: 'hoje', component: () => import('../features/hoje/views/HojeView.vue') },
      {
        path: 'pedidos',
        name: 'orders',
        component: () => import('../features/pedidos/views/PedidosView.vue'),
        meta: { permission: 'order:read' },
      },
      {
        path: 'pedidos/novo',
        name: 'new-order',
        component: () => import('../features/pedidos/views/OrderFormView.vue'),
        meta: { permission: 'order:write' },
      },
      {
        path: 'pedidos/:orderId',
        name: 'order',
        component: () => import('../features/pedidos/views/OrderView.vue'),
        meta: { permission: 'order:read' },
      },
      {
        // The view asks for `order:manage` when the order is paid or discounted.
        path: 'pedidos/:orderId/alterar',
        name: 'change-order',
        component: () => import('../features/pedidos/views/OrderFormView.vue'),
        meta: { permission: 'order:write' },
      },
      {
        // `?tab=` keeps the tab: a-comprar (the default), enviadas, receber, fornecedores.
        path: 'compras',
        name: 'purchasing',
        component: () => import('../features/compras/views/ComprasView.vue'),
        meta: { permission: 'purchase:write' },
      },
      {
        path: 'compras/pedidos/:supplierOrderId',
        name: 'supplier-order',
        component: () => import('../features/compras/views/SupplierOrderView.vue'),
        meta: { permission: 'purchase:write' },
      },
      {
        // The same screen as the "Receber itens" tab of Compras; staff, who cannot open Compras, reach it here.
        path: 'compras/receber',
        name: 'receive',
        component: () => import('../features/compras/views/ReceberView.vue'),
        // Receber itens has its own sticky "Salvar recebimento" bar, so the bottom navigation bar steps aside.
        meta: { permission: 'receiving:write', hideBottomNav: true },
      },
      {
        // Every role reads the board; `production:write` shows the moves. Produção off is its own state on the screen.
        path: 'producao',
        name: 'production',
        component: () => import('../features/producao/views/ProducaoPage.vue'),
        meta: { permission: 'order:read' },
      },
      {
        // Every role reads the stock; `inventory:adjust` shows the actions. Estoque off is its own state on the screen.
        path: 'estoque',
        name: 'stock',
        component: () => import('../features/estoque/views/EstoquePage.vue'),
        meta: { permission: 'order:read' },
      },
      {
        path: 'catalogo',
        name: 'catalog',
        component: () => import('../features/catalogo/views/CatalogoView.vue'),
        meta: { permission: 'catalog:read' },
      },
      {
        path: 'clientes',
        name: 'customers',
        component: () => import('../features/clientes/views/ClientesView.vue'),
        meta: { permission: 'order:read' },
      },
      {
        // The same screen: the customer's own address opens the drawer over the list.
        path: 'clientes/:customerId',
        name: 'customer',
        component: () => import('../features/clientes/views/ClientesView.vue'),
        meta: { permission: 'order:read' },
      },
      {
        // Every role reads Interessados; `order:write` shows "Novo interessado" and the actions. Hidden while Meta is off on the server (ADR 0043).
        path: 'interessados',
        name: 'leads',
        component: () => import('../features/interessados/views/InteressadosView.vue'),
        meta: { permission: 'order:read' },
      },
      {
        path: 'interessados/:leadId',
        name: 'lead',
        component: () => import('../features/interessados/views/InteressadoView.vue'),
        meta: { permission: 'order:read' },
      },
      {
        path: 'financeiro',
        name: 'finance',
        component: () => import('../features/financeiro/views/FinanceiroView.vue'),
        meta: { permission: 'finance:read' },
      },
      {
        path: 'pagina-da-loja',
        name: 'portal',
        component: () => import('../features/portal/views/PortalView.vue'),
        meta: { permission: 'portal:write', wide: true },
      },
      {
        // Every role reads the ads; `ads:manage` shows "Novo anúncio" and the actions.
        path: 'anuncios',
        name: 'ads',
        component: () => import('../features/anuncios/views/AnunciosView.vue'),
        meta: { permission: 'ads:read' },
      },
      {
        // Three steps with their own sticky bottom bar on a phone, so the bottom navigation steps aside.
        path: 'anuncios/novo',
        name: 'new-ad',
        component: () => import('../features/anuncios/views/NovoAnuncioView.vue'),
        meta: { permission: 'ads:manage', hideBottomNav: true },
      },
      {
        // Messages of news from the store's own WhatsApp (ADR 0043, phase 5): the tab beside Anúncios. Every role reads; `ads:manage` shows the buttons.
        path: 'anuncios/campanhas',
        name: 'campaigns',
        component: () => import('../features/campanhas/views/CampanhasView.vue'),
        meta: { permission: 'ads:read' },
      },
      {
        path: 'anuncios/campanhas/nova',
        name: 'new-campaign',
        component: () => import('../features/campanhas/views/NovaCampanhaView.vue'),
        meta: { permission: 'ads:manage' },
      },
      {
        path: 'anuncios/campanhas/:campaignId',
        name: 'campaign',
        component: () => import('../features/campanhas/views/CampanhaView.vue'),
        meta: { permission: 'ads:read' },
      },
      {
        path: 'anuncios/:adId',
        name: 'ad',
        component: () => import('../features/anuncios/views/AnuncioView.vue'),
        meta: { permission: 'ads:read' },
      },
      {
        path: 'equipe',
        name: 'members',
        component: () => import('../features/members/views/MembersView.vue'),
        meta: { permission: 'members:manage' },
      },
      {
        // Dono and Admin; the API checks `audit:read` again.
        path: 'atividade',
        name: 'activity',
        component: () => import('../features/atividade/views/AtividadeView.vue'),
        meta: { permission: 'audit:read' },
      },
      {
        // Every role: the member's own data and their e-mail notices.
        path: 'minha-conta',
        name: 'account',
        component: () => import('../features/conta/views/ContaView.vue'),
        // The Dono reaches it while the store is unpaid (ADR 0049).
        meta: { allowWhenUnpaid: true },
      },
      {
        // The Dono's own bill (ADR 0049): the one screen of an unpaid store.
        path: 'configuracoes/plano',
        name: 'plan',
        component: () => import('../features/settings/plan/PlanView.vue'),
        meta: { permission: 'billing:manage', allowWhenUnpaid: true },
      },
      {
        path: 'configuracoes',
        name: 'settings',
        component: () => import('../features/settings/views/SettingsView.vue'),
        // The Dono's screen; the Admin opens it for "Remuneração por postagem" (ADR 0040), and every role that reads Anúncios for that section alone (ADR 0043).
        meta: { anyPermission: ['settings:write', 'shipping:fee', 'ads:read'] },
      },
    ],
  },
  { path: '/:pathMatch(.*)*', redirect: { name: 'hoje' } },
]

/** createAppRouter builds the admin router with the auth guard. Tests pass a memory history. */
export function createAppRouter(history: RouterHistory = createWebHistory()): Router {
  const router = createRouter({ history, routes })
  router.beforeEach(createAuthGuard({ login: 'login', home: 'hoje', storePicker: 'stores', plan: 'plan', blocked: 'unpaid' }))
  return router
}
