# Adapting Encomendo Admin to v2

Use this guide to bring the [v2 prototype](index.html) into the existing Vue admin. The four captured views establish the patterns for owners and attendants working at a desk, at the counter, or on a phone. Preserve the task order shown in the captures and use the guidance below to extend it to the remaining admin views, storefront, and Android shell. Use the live app's components, tenant data, permissions, and existing workflows. The prototype's fixtures and simulated actions illustrate the design.

Use [DESIGN.md](../../../DESIGN.md) and [the web conventions](../../../web/CLAUDE.md) for shared UI, and [the product design document](../../product/design-document.md) for approved pt-BR copy and behavior.

## Shared layout

| Context | Adaptation |
| --- | --- |
| Desktop | Keep the 220 px sidebar and the content column capped at 1200 px. Use side-by-side panels where comparing information helps the task. Keep labeled table columns and align numeric values for scanning. |
| Intermediate widths | Let columns stack when real content stops fitting. Check long tenant names, workflow labels, addresses, and Brazilian currency values. Keep the existing shell breakpoint and use local layout changes for each screen. |
| Phone | At the app's 640 px shell breakpoint, use the existing drawer and bottom navigation. Stack the main task in reading order, use 16 px content padding and 48 px controls, and keep content clear of sticky navigation, sheet actions, and the safe area. Check the 390 × 844 reference size and a 320 px narrow viewport. |
| Workshop screens | Retain the existing workshop sizing rules on Receber itens, Estoque “Contagem,” and Produção. |

Reuse `PageHeader`, `PageSection`, `PageToolbar`, buttons, dialogs, status badges, `enc-cards`, and the shared spacing and color tokens. Use one graphite primary action for the current task. Keep status colors paired with an icon and text. Reserve yellow for selection and focus. Keep DOM order aligned with reading and tab order as panels reflow.

Use [DashboardLayout.vue](../../../web/apps/admin/src/layouts/DashboardLayout.vue) and [BottomNav.vue](../../../web/apps/admin/src/layouts/BottomNav.vue) for shell behavior. The prototype shortcuts make the four demo views easy to reach. Keep the production destinations and their role and feature visibility when applying the layouts.

## Pedidos

**Desktop.** Place the order code and current status above a single band for the delivery promise and the next valid action. Below it, put timeline, items, and payments in the main column. Keep the customer note, WhatsApp, document mismatch, and account actions together in a customer panel.

**Phone.** Put the promised date and the next valid action in the first viewport of the normal ready-to-ship example. Let long content wrap and keep the full screen scrollable. Put account and origin details behind labeled disclosure. Keep the customer note and mismatch visible in the customer section, and link to the relevant customer record when the operator can view it.

- For an eligible carrier order in the ready phase without tracking, promote “Informar código de rastreio” when the role can add it. Show “Comprar etiqueta” only where the existing flow permits it, with the existing reason when the action is unavailable.
- Explain the automatic transition only when it applies. Manual tracking advances a qualifying order when the server guards pass. A purchased label advances it on confirmed posting. Use the status label from the order's own workflow and refresh from the server response.
- Keep the existing next step for pickup, own delivery, already shipped orders, and orders using a workflow version without the shipped phase. Keep the server guards, role checks, retry paths, and error feedback. While shipment facts load, show their loading state before choosing a shipping action.
- Show “Entrega prevista” and “Precisa chegar até” as distinct facts. Label the timeline milestones next to their dates. Collapse a one-day assembly range into one date, and keep delays and pending items visible when they affect the promise.

Start with [OrderView.vue](../../../web/apps/admin/src/features/pedidos/views/OrderView.vue), [AdvanceButtons.vue](../../../web/apps/admin/src/features/pedidos/components/AdvanceButtons.vue), [ShipmentsPanel.vue](../../../web/apps/admin/src/features/pedidos/components/ShipmentsPanel.vue), and [DeadlineTimeline.vue](../../../web/apps/admin/src/features/pedidos/components/DeadlineTimeline.vue). [ADR 0041](../../adr/0041-shipped-phase.md) defines shipping behavior. Compare the [desktop](pedidos.png) and [phone](mobile-pedidos.png) captures.

## Clientes

**Desktop.** Put the search above the table and “Novo cliente” in the header for roles that can create a customer. Make the customer name the obvious entry point. Keep WhatsApp, order count, and last order in stable columns.

**Phone.** Keep the search full width and the creation action near the heading. Convert rows to cards with the name first and explicit labels for the remaining values. Make the customer entry point at least 48 px tall.

Preserve the existing search and results behavior. Give an empty search result a clear way back to the list. Check that missing phone numbers or order history and long customer names remain readable. Keep search context when returning from customer details where the existing flow supports it.

Start with [ClientesView.vue](../../../web/apps/admin/src/features/clientes/views/ClientesView.vue), [CustomersToolbar.vue](../../../web/apps/admin/src/features/clientes/components/CustomersToolbar.vue), and [CustomerTable.vue](../../../web/apps/admin/src/features/clientes/components/CustomerTable.vue). Compare the [desktop](clientes.png) and [phone](mobile-clientes.png) captures.

## Financeiro

**Desktop.** Put active-order balances under “A receber” with their own scope label. Place the date range inside “Resultado do período,” alongside receipts and delivered-order margins. On a phone, stack the balance section and period report, and use labeled cards for tables that need to reflow.

Keep the balance independent of the period selection. Preserve any existing refund section, limits on covered orders, and the permissions for margin data. Use the existing period picker and date formatting in pt-BR, and show each report's loading and empty state where it belongs. Changing the range should update the period report while the active-order balance keeps its existing scope.

Start with [FinanceiroView.vue](../../../web/apps/admin/src/features/financeiro/views/FinanceiroView.vue), [ToReceivePanel.vue](../../../web/apps/admin/src/features/financeiro/components/ToReceivePanel.vue), and [PeriodPicker.vue](../../../web/apps/admin/src/features/financeiro/components/PeriodPicker.vue). See the [Financeiro capture](financeiro.png).

## Página da loja

**Desktop.** Keep the editor section list, preview, and settings visible together where space allows. Put “Computador” and “Celular” with the preview and explain preview editing before the frame. Group the live address and publication actions together. Place style import and export with the appearance controls. Explain that “Modelo” changes the shop's vocabulary, while page style controls its appearance.

**Phone.** Keep the selected editor form easy to reach and use “Ver prévia” to open the existing full-screen preview. Let section controls wrap or scroll with a visible active state. Keep the labeled section list available for keyboard navigation and retain the app's conditions for offering the desktop preview.

Keep save state and publication state visible as separate facts. Preserve publish and unpublish confirmation, style validation, save conflict recovery, and focus return when closing the preview. Keep the preview driven by public storefront data and the sections marked “No portal.”

Start with [PortalView.vue](../../../web/apps/admin/src/features/portal/views/PortalView.vue), [PortalToolbar.vue](../../../web/apps/admin/src/features/portal/components/PortalToolbar.vue), [PortalPreview.vue](../../../web/apps/admin/src/features/portal/components/PortalPreview.vue), and [TemplateTab.vue](../../../web/apps/admin/src/features/portal/components/TemplateTab.vue). See the [editor capture](pagina-da-loja.png) and [ADR 0036](../../adr/0036-store-presentations.md).

## Hoje

Start with the work that needs attention. Give each alert enough context to act: the order or purchase code, what changed, the date that matters, and the existing link to resolve it. Keep summary counts secondary to the linked work. At a desk, use the extra width to keep schedule and workload context visible. On a phone, stack alert groups with the most urgent items first and keep each row's label and action together.

Check a quiet day, several simultaneous alerts, a delivery risk, and the view available to a restricted role. Start with [HojeView.vue](../../../web/apps/admin/src/features/hoje/views/HojeView.vue).

## Pedidos list and order forms

- **Pedidos list.** Put search, status filters, and “Novo pedido” in the toolbar. Retain code, customer, status, and promised date as the core row. On a phone, use labeled cards and keep the active filter and any delay warning visible. Preserve list filters and pagination behavior when opening or returning from an order. [PedidosView.vue](../../../web/apps/admin/src/features/pedidos/views/PedidosView.vue)
- **Novo pedido and Alterar pedido.** Group the form by customer, items, delivery or pickup, and terms. Keep the current quote, deposit, and promised date easy to review as selections change. On desktop, place the summary alongside the form when it fits. On a phone, keep the form in one column and place the summary before the action that commits the order. Preserve drafts, validation, price and date recalculation, change review, and WhatsApp actions supplied by the existing flow. [OrderFormView.vue](../../../web/apps/admin/src/features/pedidos/views/OrderFormView.vue)

Check a large order, a changed delivery option, and recovery from an invalid field or stale quote without losing entered work.

## Compras, fornecedores, and receiving

| Screen | Adaptation and acceptance |
| --- | --- |
| Compras | Keep “A comprar,” “Enviadas,” and “Fornecedores” easy to switch. In “A comprar,” group lines by supplier and show quantity and “Precisa chegar até” beside the item. Keep selection and the existing supplier action together. On a phone, use one supplier group per block, wrap filter controls, and keep selection apparent while scrolling. Check multiple suppliers and a supplier with no purchasable lines. [ComprasView.vue](../../../web/apps/admin/src/features/compras/views/ComprasView.vue) |
| Pedido de compra | Group purchase code, supplier, status, and arrival commitment in the header. Keep the WhatsApp action and “Marcar como enviada ao fornecedor” distinct. Show what remains to receive alongside the line items. Check partial receipt and a revised supplier promise. [SupplierOrderView.vue](../../../web/apps/admin/src/features/compras/views/SupplierOrderView.vue) |
| Fornecedores | Keep supplier name and contact details scannable in list and card layouts. Reuse the existing create and edit forms, with one column and anchored actions in phone sheets. Check long supplier names and missing contact details. [FornecedoresTab.vue](../../../web/apps/admin/src/features/compras/components/FornecedoresTab.vue) |
| Receber itens | Put item, quantity to receive, and supplier or purchase context directly above “Tudo certo” and “Com defeito.” Use the workshop sizing tier and keep the defect form tied to the selected item. Check one-handed use, partial receipt, defect recovery, and the updated remaining quantity. [ReceberView.vue](../../../web/apps/admin/src/features/compras/views/ReceberView.vue) |

## Catálogo, Estoque, and Produção

| Screen | Adaptation and acceptance |
| --- | --- |
| Catálogo | Keep items and kits easy to distinguish. Show identifying information, sourcing mode, and storefront visibility where the operator scans the list. In edit forms, group fields by item identity, sourcing and lead time, price, and storefront content. On mobile, stack kit components and their substitutions in a readable order. Check all three sourcing modes, a kit with substitutions, prices on request, and role-based costs. [CatalogoView.vue](../../../web/apps/admin/src/features/catalogo/views/CatalogoView.vue) · [KitsTab.vue](../../../web/apps/admin/src/features/catalogo/views/KitsTab.vue) |
| Estoque | Keep on-hand, reserved, and available quantities together and explicitly labeled. Put movement actions next to the relevant item and keep history reachable. In “Contagem,” prioritize item identification, quantity entry, and confirmation with workshop-sized controls. Check zero quantity, reserved stock, invalid counts, and recovery when a count submission fails. [EstoquePage.vue](../../../web/apps/admin/src/features/estoque/views/EstoquePage.vue) |
| Produção | Keep the weekly capacity and work queue in the same view. Show due date, quantity, and the available next action on each work item. Use the board when there is room and an ordered view with explicit stage labels and actions on a phone. Apply the workshop sizing tier and keep moves usable with touch and keyboard. Check a full week, an overdue item, and an unavailable transition. [ProducaoPage.vue](../../../web/apps/admin/src/features/producao/views/ProducaoPage.vue) |

## Customer detail, Anúncios, Interessados, and Campanhas

- **Customer detail.** Keep the direct link to the existing drawer. Put contact information and order history first, with “Novidades pelo WhatsApp” giving clear access to the current preference, its source, and permitted changes. On a phone, use a full-screen sheet and return focus to the customer entry on close. Check a direct link, a customer without orders, and consent and opt-out states. [ClientesView.vue](../../../web/apps/admin/src/features/clientes/views/ClientesView.vue) · [CustomerDetails.vue](../../../web/apps/admin/src/features/clientes/components/CustomerDetails.vue)
- **Anúncios list, creation, and detail.** Put ad name, state, and the relevant result or connection issue first. Keep the creation form in decision order, with the preview close to creative controls and a readable review before the action that sends the ad. On a phone, stack form and preview, and keep rejection or recovery details close to the affected step. Check a disconnected account, a rejected ad, and read-only access. [Anúncios views](../../../web/apps/admin/src/features/anuncios/views/)
- **Interessados list and detail.** Keep name, source, and lead status together. In detail, put permitted contact and order-conversion actions near the header, and group consent, notes, and history below. Preserve the erased-record state and its restricted actions. Check a converted lead, an erased lead, and a role without write access. [Interessados views](../../../web/apps/admin/src/features/interessados/views/)
- **Campanhas de WhatsApp and Modelos de mensagem.** Keep list status and recipient criteria visible. In creation, show the approved template preview, audience, server-calculated count, and cost together before confirmation. On a phone, keep the recipient and cost review above “Enviar campanha.” In detail, keep progress and aggregate results readable, with the existing cancellation and recovery actions. Check no approved templates, a changed recipient count, a paused send, and an opt-out. [Campanhas views](../../../web/apps/admin/src/features/campanhas/views/)

## Staff access and administration

| Screen | Adaptation and acceptance |
| --- | --- |
| Entrar, Criar conta, Esqueci a senha, Convite, and Lojas | Use one focused column for each task. Keep the invited or selected store clear, and put instructions next to the field or action they refer to. Check a failed login, an expired invitation, and returning to the intended store after signing in. Preserve password manager and autofill behavior. [Staff access views](../../../web/apps/admin/src/features/auth/views/) |
| Configurações | Group workflow and order defaults, payment, shipping, and integrations into labeled sections. Keep settings-specific save state, validation, reconnect actions, and conflict recovery beside their form. On a phone, stack sections in the same order and keep save controls reachable. Check owner and restricted-role views, including server-disabled integrations. [SettingsView.vue](../../../web/apps/admin/src/features/settings/views/SettingsView.vue) |
| Equipe | Keep member, role, and invitation state together. Bring the member and change into focus before a role or access confirmation. Use labeled cards and full-screen forms on phones. Check pending or expired invitations and an action refused by the API. [MembersView.vue](../../../web/apps/admin/src/features/members/views/MembersView.vue) |
| Atividade | Keep filters close to the history. In each entry, preserve when it happened, who acted, what changed, and the related record link where available. On a phone, wrap event text and keep timestamps with their entries. Check an empty filter result, a long history, and role-based access. [AtividadeView.vue](../../../web/apps/admin/src/features/atividade/views/AtividadeView.vue) |
| Minha conta | Group identity and personal preferences separately from store settings. Keep feedback near its form and preserve the current confirmation and notification behavior. Check an update followed by leaving the screen and returning. [ContaView.vue](../../../web/apps/admin/src/features/conta/views/ContaView.vue) |

## Public storefront and customer account

Use the storefront's existing presentation variants and mobile-first components. Carry over v2's emphasis on clear dates, decisions, and action labels through the storefront's own design tokens. Tenant theme, public routes, and customer-visible data follow the existing storefront contract. The [store router](../../../web/apps/store/src/router.ts) and [store presentation ADR](../../adr/0036-store-presentations.md) define the entry points and presentation boundaries.

| Screen | Adaptation and acceptance |
| --- | --- |
| Store home, Kits prontos, item details, and Monte o seu | Keep the offer and its available next step easy to find, and keep price and ready-by date near item or kit choices. Where the cart bar appears, keep it clear of content and safe-area insets. Check a large kit, unavailable content, prices on request, and long item names across the existing presentations. |
| O seu pedido and Finalizar | Keep the selected items, delivery or pickup, promised date, total, and amount due together in the review. On a phone, place the review immediately before the final action and keep errors next to their fields. Preserve guest and account flows, the minimum order, payment states, and optional WhatsApp consent. Check an invalid address, a changed quote, and a failed payment or retry. |
| Pedido feito and Acompanhar pedido | Open with status, expected date, and the customer's next step. Put payment or tracking details next when the customer can act on them. Check pending payment, pickup, carrier tracking, and a missing or invalid tracking link. Render the public order contract and customer-facing status labels. |
| Customer Entrar and Minhas encomendas | Keep sign-in and order recovery distinct. Show order code, status, and date in list rows, then reuse the customer-facing order layout for detail. Keep account deletion in its existing confirmed flow. Check an empty account, expired access, and returning to an order. |
| Privacidade and measurement notice | Use the public header and a readable, single-column text measure. Keep the notice's existing choices easy to reach with touch and keyboard, and keep the privacy page accessible under the router's existing store-state rules. Check accept, decline, and return visits. |

## Android shell

The [Android shell](../../../web/apps/android/README.md) opens the hosted admin. Apply the phone layouts in the shared web app and verify them in its WebView with Android Back, the keyboard, and safe-area insets. Also check the shell's offline retry and WebView update screens, along with the existing browser handoff for integrations that require it.

## Implementation and acceptance

Apply the layouts in this order to address the highest-impact interactions first.

1. **Pedidos.** Check carrier without tracking, carrier with tracking, pickup, own delivery, a legacy workflow, and a read-only role. Use a custom workflow label. Verify the delivery date and permitted next action at 390 × 844. Check confirmation and recovery with the existing [phone shipping scenarios](../../../web/e2e/phone-pedidos-envio.mock.spec.ts).
2. **Clientes and Financeiro.** Check one result, no results, long values, and customer creation permissions. Verify that a period change updates the report and keeps the same active-order balance scope. Cover the owner and any role that sees less financial detail.
3. **Página da loja.** Check preview switching where available, opening and dismissing the phone preview, editing from the section list, and publication or style changes. Use the existing [phone editor scenarios](../../../web/e2e/phone-portal.mock.spec.ts) and [style-file scenarios](../../../web/e2e/portal-style-file.mock.spec.ts).

4. **Remaining staff screens.** Extend the order list and forms first, then Hoje, purchasing and workshop operations, catalog, and administration. Check navigation for each role and feature combination. Validate marketing screens with connection, review, and read-only states.
5. **Storefront and Android.** Walk through a guest order and a signed-in customer following an order. Check narrow-screen layouts across storefront presentations and run the same admin tasks in the Android WebView.

Review the four captured views and any newly adapted screens together at 1440 px, 390 × 844, and around the widths where panels stack. At 320 px and desktop zoom, check wrapping, focus visibility, control labels, and horizontal overflow. Walk through each primary task with touch and keyboard, including sheet dismissal, focus return, and a rejected action. Compare the layout to the captures using representative live data and confirm dates, totals, statuses, and permissions against the app.
