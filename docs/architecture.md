# Encomendo — Architecture Prompt

You are a senior engineer building **Encomendo**, a multi-tenant SaaS for small Brazilian businesses that sell made-to-order, customized or assembled products (solar kits, custom PCs, planned furniture, vehicle customization and many other niches). Each business (tenant) gets a store page at its own subdomain, for example `altarpm.encomendo.com.br`, set up from a niche template. The end client builds an order there (a ready kit or "Monte o seu"), sees the price, deposit and ready-by date update live, pays a deposit and follows the order through a link, **with no login required**. Clients may also create one Encomendo account to follow all their orders from every Encomendo store in one place. The business buys from suppliers, takes from stock or makes in-house only what was sold, checks what arrives, assembles, and delivers the order or hands it over for pickup. Each store chooses the list of order statuses that fits how it works.

Repository: `github.com/bergsantana/encomendo` (monorepo, branch `main`).

Follow this document as the source of truth for architecture. Product behaviour comes from the Encomendo product overview and design document; when they disagree with this prompt on product behaviour, the design document wins. If something here is ambiguous, choose the option that keeps the dependency rule, tenant isolation and testability intact, and record the decision as an ADR in `docs/adr/`.

---

## 1. Stack

| Part | Technology |
| --- | --- |
| Backend | Go (latest stable), ports and adapters (hexagonal), modular monolith |
| HTTP | Standard library `net/http` router (Go 1.22+ method patterns), no web framework |
| Database | PostgreSQL 17+, **GORM** over the pgx driver, row level security (RLS) |
| Migrations | goose, SQL files only, embedded in the binary |
| Cache | Redis 7+ (go-redis v9), used from the service layer |
| Auth | JWT access tokens (EdDSA / Ed25519, golang-jwt v5), opaque rotating refresh tokens, argon2id passwords; optional client accounts (email code or Google); opaque tracking tokens |
| Web | Vue 3 + TypeScript + Vite + Pinia + Vue Router, pnpm workspace (admin app + store page app with the client area) |
| Mobile | **Kotlin Multiplatform** with Compose Multiplatform UI, **Android only in v1** (iOS postponed) — management (backoffice) only |
| UI | Brazilian Portuguese (pt-BR); design tokens from the Repair Shop design system |
| Shipping | Melhor Envio (quotes, labels, tracking; OAuth per store) behind a port, plain `net/http`, no SDK (ADR 0038) |
| CI | GitHub Actions |
| Local dev | Docker Compose |

---

## 2. Non-negotiable rules

1. **No generated code in the backend.** Every line of Go is written by hand: no sqlc, no `gorm/gen`, no mockgen/mockery, no oapi-codegen, no wire/fx. GORM itself is allowed (it is a library, not a generator). The web and mobile clients *may* use generators (e.g. openapi-typescript, Room/KSP).
2. **Dependency rule.** Code points inward only: `adapter → app → domain`. `internal/domain` imports only the Go standard library. The app layer owns the ports (interfaces). Only `cmd/api/main.go` knows every concrete type.
3. **Tenant isolation is enforced three times:** JWT principal (or the store page's subdomain) → app-layer authorization → Postgres RLS. Never rely on only one. A client account crosses tenants only to read its own orders (section 5.5).
4. **GORM never creates schema.** `AutoMigrate` is never called. Schema comes only from SQL migrations.
5. **Heavy testing.** Every feature ships with tests at the levels described in section 9. Every bug fix starts with a failing test.
6. **Clean code everywhere:** small packages per bounded context, descriptive names (no `utils`, `common`, `helpers`), small interfaces defined next to their consumer, constructor injection, no globals, no `init()`, functions around 40 lines max, errors wrapped with context and never swallowed.
7. **Management on every device.** The web admin is the one management app, on desktop and phones; on Android it runs inside a Capacitor shell (ADR 0029). A management feature is done when its web screen works at desktop and phone sizes and the shell opens it. Clients never use the management apps: they use the store page and, if they log in, the client area, both in the browser.
8. **Clients never see internal data.** Store page and tracking responses never contain suppliers, costs, margins or "Pode atrasar" alerts. They use their own view types, and tests assert it.
9. **WhatsApp through links only, except marketing campaigns.** Encomendo builds `wa.me` links with a prefilled message, the user taps to send, and the link is kept in the order history. Conversations stay in WhatsApp. The one exception is a store's marketing campaign (ADR 0043), sent through Meta's Marketing Messages API on the store's own WhatsApp account, only to people with an open aceite, and paid by the store. No other message is sent through a paid API.
10. **Rules hang on phases, names come from data.** Each store picks its own list of order statuses (section 4.2, Status workflows). Code branches on the fixed order phase, never on a status key or label.

---

## 3. Monorepo layout

```text
encomendo/
├── backend/                 Go module: github.com/bergsantana/encomendo/backend
├── web/                     pnpm workspace: admin + store page + shared packages
├── mobile/                  Kotlin Multiplatform app: Android in v1, iOS later (management)
├── deploy/
│   ├── docker-compose.yml       base stack: postgres, redis, migrate, api, web (CI + e2e)
│   ├── docker-compose.dev.yml   development overlay: hot reload (ADR 0007)
│   ├── docker-compose.prod.yml  production stack with Caddy, secrets from env
│   ├── api.Dockerfile           multi-stage, distroless final image
│   ├── web.Dockerfile           build + nginx
│   ├── web.dev.Dockerfile       Vite dev servers
│   ├── caddy/, web/             Caddyfile; nginx template
│   └── postgres/                init.sql (dev roles), init-prod.sh, shared grants
├── docs/
│   ├── architecture.md      this document
│   ├── product/             design-document.md, product-overview.md
│   ├── adr/                 0001-ports-and-adapters.md, 0002-rls.md, 0003-jwt.md, 0004-status-workflows.md …
│   └── api/openapi.yaml     hand-written API contract, checked by API tests
├── .github/
│   ├── workflows/           backend.yml, web.yml, mobile.yml, security.yml, release.yml
│   ├── dependabot.yml
│   └── pull_request_template.md
├── Makefile                 dev-up, test, test-integration, lint, migrate
└── README.md
```

---

## 4. Backend

### 4.1 Top level

```text
backend/
├── cmd/
│   ├── api/main.go            composition root: config → db/redis → adapters → services → http
│   ├── migrate/main.go        runs embedded SQL migrations as encomendo_owner
│   ├── worker/main.go         outbox relay + daily deadline check (Pode atrasar / Atrasada); payment jobs (ADR 0039);
│   │                          shipping jobs: daily token refresh, 6-hourly tracking poll, applying webhook events (ADR 0038);
│   │                          billing loop: inbox and Reconcile every OUTBOX_INTERVAL, Advance every 15 min, Remind at 09:00,
│   │                          EnsureWebhook at start; skipped while BILLING_ENABLED is off (ADR 0049)
│   └── fakemelhorenvio/       dev and e2e stand-in for Melhor Envio (compose profile `shipping`); never in a production image
├── internal/
│   ├── domain/                entities, value objects, rules (stdlib only)
│   ├── app/                   use cases + the ports they need
│   ├── adapter/               http, postgres (GORM), redis, auth, storage, notify, inproc
│   ├── platform/              config, logger (slog), graceful shutdown, observability
│   └── testkit/               test builders (e.g. testkit.NewOrder().WithItems(2).Build())
├── test/
│   ├── contract/              port contract suites run against fakes AND real adapters
│   ├── integration/           testcontainers: postgres/, rls/, redis/
│   └── e2e/                   black-box API tests against docker compose
├── .golangci.yml
├── go.mod
└── Makefile
```

### 4.2 Domain layer (`internal/domain/`)

```text
internal/domain/
├── shared/
│   ├── id.go              typed IDs (TenantID, UserID, OrderID …) over UUIDv7
│   ├── money.go           Money{cents int64, currency string} — never float
│   ├── errors.go          ErrNotFound, ErrConflict, ErrForbidden, ErrInvalid + ValidationError
│   ├── page.go            cursor pagination value types
│   └── principal.go       Principal{Audience, UserID, TenantID, Role, ClientAccountID}
├── identity/              user.go, client_account.go, email.go, password_policy.go, role.go, permission.go
├── tenancy/               tenant.go (status active / suspended / unpaid), membership.go, settings.go
│                          (no plan.go: plans live in billing, ADR 0049)
├── catalog/               item.go, sourcing_mode.go, category.go, attribute.go ("Serve em"),
│                          customization_option.go, kit.go, kit_swap.go, photo.go, photo_key.go
├── supplier/              supplier.go, supplier_item.go (lead time, cost, backup supplier)
├── purchasing/            purchase_line.go, supplier_order.go, supplier_message.go, receipt.go
├── customer/              customer.go, address.go, phone.go
├── inventory/             stock_item.go, movement.go, reservation.go
├── workflow/              phase.go, status_workflow.go, workflow_status.go, validate.go
├── order/                 order.go, item.go, item_status.go, customization.go, payment.go,
│                          transitions.go, tracking_token.go, events.go
├── schedule/              deadline.go, readiness.go, alerts.go
├── production/            job.go, stage.go, capacity.go, assignment.go
├── charge/                account.go, attempt.go, charge.go, money.go (fee rate, card cost, anticipation), refund.go
│                          (online payments through Asaas, the only way a client pays; ADR 0039, ADR 0048)
├── billing/               plan.go (PlanKey, Cycle, PlanPrice, Catalogue, Feature), subscription.go, transitions.go
│                          (trial, renewal, grace, suspension, pending change, pending cancel), proration.go, invoice.go,
│                          payment.go (yearly 12x surcharge through charge.CardCost), calendar.go, details.go, events.go
│                          (the store's plan and its subscription to Encomendo, paid on Encomendo's own Asaas account;
│                          ADR 0049)
├── shipping/              package.go, carrier.go, origin.go, settings.go, table.go (Tabela de frete), option.go, cart.go,
│                          choice.go, connection.go, shipment.go, event.go, label.go (quotes, labels, tracking codes;
│                          imports no other context, and catalog and order import its value types; ADR 0038)
└── portal/                storefront.go, template.go, palette.go, sections.go, info.go, photo_key.go,
                           presentation.go, hero.go
                           (the slug and its reserved words stay in tenancy/slug.go; ADR 0033)
```

Each context also has `errors.go` for its sentinel errors and a `_test.go` per file.

**UI words ↔ code names** (the UI is pt-BR; code is English):

| UI (pt-BR) | Code |
| --- | --- |
| Sob encomenda / Estoque / Produção própria | `SourcingMode`: `to_order` / `stock` / `in_house` |
| Sinal / Saldo | `PaymentKind`: `deposit` / `balance` |
| Precisa chegar até | `ArrivalLimit` |
| Pode atrasar / Atrasada | `Alert`: `at_risk` / `late` |
| Margem de segurança | `SafetyMargin` |
| Monte o seu / Kit pronto | custom order / `Kit` |
| Entrega / Retirada | `Handover`: `delivery` / `pickup` |
| Lista de status da loja | `workflow.StatusWorkflow` (statuses with a `workflow.Phase`) |
| Equipe, membro, papel: Dono / Admin / Funcionário / Visualizador | `tenancy.Membership`, `shared.Role`: `owner` / `admin` / `staff` / `viewer` (ADR 0017) |
| Convite (para a equipe) | `tenancy.Invitation` (ADR 0011) |
| Esqueci a senha, código | password reset code in `identity` (ADR 0011) |
| Loja suspensa ("Suspensa") | `tenancy.StatusSuspended`, `tenancy.ErrTenantSuspended` (ADR 0022) |
| Loja suspensa por falta de pagamento ("Pagamento pendente") | `tenancy.StatusUnpaid`, `tenancy.ErrTenantUnpaid`, `403 tenant_unpaid`; written only by the billing trigger (ADR 0049) |
| Plano Básico / Profissional / Avançado; Mensal / Anual | `billing.PlanKey` `basico` / `profissional` / `avancado`; `billing.Cycle` `monthly` / `yearly` (ADR 0049) |
| Assinatura, Teste grátis, Fatura, Cancelar assinatura | `billing.Subscription` (`trialing` / `active` / `past_due` / `suspended` / `cancelled`), `billing.Invoice`, `Subscription.RequestCancel` (ADR 0049) |
| Categoria; campo do item ("Serve em") e seus valores | `catalog.Category`; `catalog.Attribute` with ordered values (ADR 0025) |
| Opções do cliente, escolha | `catalog.CustomizationOption`, its choices (extra price, extra days; ADR 0024) |
| Fornecedor principal / fornecedor reserva | `supplier.SupplierItem` with role `main` / `backup`, held by `catalog.Item` (ADR 0025) |
| Cliente pode trocar, pode trocar por | swappable `catalog.KitItem` and its alternatives (ADR 0025) |
| Manter o desconto / cobrar a soma avulsa | kit swap mode `keep` / `lose` (ADR 0023) |
| Arquivar / Restaurar | `Archive` / `Restore` on items and kits; nothing in the catalog is deleted (ADR 0025) |
| Calcular frete, Tabela de frete, Endereço de envio | `shipping.Quoter`, `shipping.Table`, `shipping.Origin`; the order keeps a `shipping.Choice` (ADR 0038) |
| Etiqueta, Código de rastreio, Transportadora | a Melhor Envio label behind a `shipping.Shipment`, its tracking code and `shipping.Carrier` (ADR 0038) |

**Domain rules to encode:**

- Aggregates protect their invariants: constructors validate, fields are unexported, state changes go through methods.
- **Sourcing belongs to each catalog item**, not the tenant: `catalog.SourcingMode` is `to_order`, `stock` or `in_house`. One order can mix all three. Tenant settings turn `stock_enabled` and `production_enabled` on or off; when off, that mode is unavailable and its menu is hidden.
- **Kits:** a ready kit has a fixed price and marks which items the client may swap. Each kit says what a swap does to its discount (ADR 0023). By default the discount stays: kit price − removed item + new item, both at single-item price. Otherwise the swapped kit costs the sum of its items' single-item prices. Either way the date is recalculated (`kit_swap.go`).
- **Status workflows (each store picks one).** The order lifecycle has fixed **phases** in code, and each store chooses a **status list** that names the steps its clients and staff see:
  - `workflow.Phase` (`phase.go`): `draft → awaiting_deposit → confirmed → sourcing → assembling → ready → shipped → handed_over`, plus `cancelled`. Phases carry every rule; statuses carry only names and order. `shipped` ("Enviado", ADR 0041) applies only to a carrier order, a delivery whose frete is a Melhor Envio option; every other order skips it.
  - A `workflow.StatusWorkflow` is an ordered list of `WorkflowStatus{key, label (pt-BR), client label (pt-BR, plain words for the store page), phase}`. Several statuses may share a phase (for example "Compras" and "Itens chegando" are both `sourcing`), and phases never go backwards along the list.
  - Every workflow contains `draft`, `awaiting_deposit`, `ready` and `handed_over`. `confirmed`, `sourcing`, `assembling` and `shipped` are optional; `cancelled` is implicit. `validate.go` enforces this, and every preset has a test.
  - Workflows are global presets stored as data (seeded by a migration), read-only to tenants, like templates. The owner picks one in settings, and the niche template suggests a default. Launch presets, wording to confirm with real shops:

    | Preset | Statuses (phase) |
    | --- | --- |
    | `encomenda_montagem` | Rascunho (draft) → Aguardando sinal (awaiting_deposit) → Compras (sourcing) → Itens chegando (sourcing) → Em montagem (assembling) → Pronto (ready) → Enviado (shipped) → Entregue (handed_over) |
    | `orcamento_primeiro` | Orçamento (draft) → Aguardando sinal (awaiting_deposit) → Aprovado (confirmed) → Em preparação (sourcing) → Pronto (ready) → Enviado (shipped) → Entregue (handed_over) |
    | `producao_propria` | Rascunho (draft) → Aguardando sinal (awaiting_deposit) → Na fila (sourcing) → Em produção (sourcing) → Acabamento (assembling) → Pronto (ready) → Enviado (shipped) → Entregue (handed_over) |
    | `pronta_entrega` | Rascunho (draft) → Aguardando sinal (awaiting_deposit) → Separando (sourcing) → Pronto para retirada (ready) → Enviado (shipped) → Retirado (handed_over) |

  - An order keeps the workflow id and version it was created with. Changing the store's workflow affects new orders only, and a published workflow version never changes (an edit is a new version).
  - `Order.Advance(to StatusKey, by Principal, now)` (`transitions.go`) moves to any later status of the order's workflow, but only if the guard of every phase it enters holds; moving back is allowed only between statuses of the same phase. It returns an error for any other move. Guards:
    - leave `awaiting_deposit`: the deposit is paid, or the owner released the order without it; for a store page order placed under "Pagar ao fazer o pedido" (ADR 0046), its checkout amount is paid online or the owner released it, even when no sinal is due;
    - enter `assembling`: every item is received (or ready / reserved) and checked;
    - enter `ready` in a workflow without `assembling`: the same check as for `assembling`;
    - enter `shipped` (carrier orders only, ADR 0041): the order has a tracking code, a posted label or a typed one;
    - enter `handed_over`: the balance is paid; records whether it was `delivery` or `pickup`; for a carrier order, the tracking said delivered, or an owner or admin (`order:manage`) confirms it by hand (ADR 0041);
    - `cancelled` is reachable before `handed_over`; it releases stock reservations and cancels purchase lines not yet sent, and flags lines already sent for the owner.
  - An order with nothing to source can pass `sourcing` at once, because its guards already hold. A workflow without `assembling` uses 0 assembly days in the deadline.
  - The client's tracking page shows the workflow's statuses as its steps, using the client labels.
- **Item lifecycle** (`item_status.go`), per sourcing mode:
  - `to_order`: `to_buy → sent_to_supplier → in_transit → received → installed`
  - `stock`: `reserved → installed` (or the `to_order` path with an `out_of_stock` warning when there is not enough on hand)
  - `in_house`: `planned → in_production → ready → installed`
  - A received item is checked as `ok` or `defective`; a defective item goes back to `to_buy` or `in_production`.
- **Deadline** (`schedule`, pure functions):
  - delivery date = latest ready date among the order's items + assembly days + safety margin.
  - Ready date: `to_order` = release date (deposit date, or the owner's release) + supplier lead time, replaced by the supplier's promised date once recorded; `stock` = today if enough is on hand, otherwise supplier lead time; `in_house` = production days + wait for free weekly capacity.
  - arrival limit ("Precisa chegar até") = delivery date − assembly days.
  - `at_risk` when an item's expected date is after the arrival limit; `late` when the expected date passed and the item has not arrived. Alerts sit on top of the status; they are not statuses.
  - Defaults live in tenant settings (deposit 50%, assembly 3 days, safety margin 2 days) and can be overridden per kit and per order.
  - Reference test: Kit Scrambler CB 500X = 15 days (leather seat, the slowest) + 3 assembly + 2 margin = 20 days.
- **Purchasing:** by default purchase lines are generated only after the deposit; tenant setting `purchase_before_deposit` lets the owner change this, except for an order awaiting its checkout payment (ADR 0046), which never generates one. Every purchase line points to one order item (so one order and one client) or to a stock restock. Lines are grouped by supplier into supplier orders. `supplier_message.go` builds the supplier text and must never include the client's name or phone.
- **Receiving:** a receipt records the checklist result per line, a photo of the item and a photo of the invoice; the order knows when it is complete.
- **Payments:** deposit and balance are recorded against the order; the balance is due at delivery or pickup.
- **Asaas is the only way a client pays (ADR 0048).** A store page order is paid only through Asaas: `Order.OnlineOnly()` is true exactly for `order.OriginStore`, old orders included, and a payment by hand on it is refused three times (`order.ErrOnlineOnly`, `409 online_payment_only`, the `payments` staff `INSERT` policy). Its sinal or total is paid at checkout and its saldo through a staff Cobrança. Staff orders (origin `admin`) may still be paid by hand, with no Taxa do Encomendo. The manual PIX key (`portal.PixKey`) is removed.
- **The Taxa do Encomendo is the store's rate** (`charge.FeeRate`, `tenants.fee_basis_points`), on everything the client pays through Asaas, sinal and saldo alike; each attempt keeps the rate it was made with (ADR 0048, amending ADR 0039 section 4). Since ADR 0049 the rate is the plan's, written only by the Postgres trigger `billing_sync_tenant` from `billing_plans` (70 basis points during the trial); no scope types it. While `BILLING_ENABLED` is off it stays the per-store value of ADR 0048 (1% by default).
- **Plans and billing (ADR 0049):**
  - Each store has one `billing.Subscription` to one row of the versioned plan catalogue `billing_plans`: Básico, Profissional or Avançado, monthly or yearly, each with a price and a rate per sale. Básico has none of the features `ads`, `leads` and `campaigns`.
  - A store gets one 14-day trial of Profissional. At its end the plan chosen applies, else Básico mensal.
  - Invoices (`first`, `renewal`, `proration`, `reactivation`) are paid on Encomendo's own Asaas account: an Asaas subscription for renewals, one-off payments otherwise. A yearly invoice may be paid in up to 12x with an "Acréscimo do cartão" the Dono pays, from `charge.CardCost`.
  - An upgrade applies at once with a prorated invoice (by days, waived below R$ 5,00). A downgrade or a cycle change applies at the end of the paid period.
  - An invoice unpaid one day after its due date makes the subscription `past_due`; 7 days of grace later it is `suspended`.
  - The Dono may cancel ("Cancelar assinatura"). It takes effect at the end of the paid period (at the trial's end during the trial, at once when the current period is unpaid), with no refund.
  - A `suspended` or `cancelled` subscription makes the store `unpaid` (`tenants.status`). The Dono still reaches Configurações › Plano and pays to reactivate, everyone else gets `403 tenant_unpaid`, the store page stays published and takes no orders, and the data is kept.
  - Losing features (Básico, a suspension, a cancel) pauses the store's ads at Meta and cancels its scheduled campaigns, through outbox events. `app/ads`, `app/leads` and `app/campaigns` check the plan through a `PlanFeatures` port (`403 plan_feature_unavailable`).
- **Anticipation (ADR 0048):** `charge.AnticipationRates` come from Asaas's `/myAccount/fees`, else the table `ASAAS_ANTICIPATION_RATES` (2,00% and 2,49% ao mês, "estimado"); a rate above 4% ao mês is suspect and replaced by the table. `charge.AnticipationEstimate = ⌈amount × r(n) × (n + 1) ÷ 20000⌉`, shown to the owner only. `charge.AnticipationPayer` (`store` / `client`, card only, while anticipation is on): when the client pays, the anticipation is grossed up into the "Acréscimo do cartão" with the installment cost, and the store absorbs any gap.
- **The sinal's base is the total less the frete**, on every order: `DepositDue = (total − frete) × percent`, and a frozen sinal stays frozen (ADR 0038, amending ADR 0030; the base ADR 0039 section 9 anticipated). The Taxa do Encomendo still counts the frete, as it counts everything the client pays.
- **Pagar ao fazer o pedido (ADR 0046, ADR 0048):** every new store page order is placed with an `order.Checkout` term (state `awaiting`, `ExpiresAt` = placed + 24 hours); ADR 0046's tenant setting `pays_at_checkout` is gone. A store takes store page orders only while `ASAAS_ENABLED` is on and its Asaas account is approved (`storefront.PageView.TakesOrders`, read live); otherwise the page stays published, Finalizar is off, and Place answers `409 store_not_taking_orders`. The order's amount, `Order.CheckoutDue()`, is `DepositDue()` raised to the online minimum (R$ 5,00) and capped at `Total()` when a sinal is due, else `Total()` with the frete, and `Total()` whenever the saldo left would be above zero and below the minimum. Store page orders placed before ADR 0048 keep no term. The order sits in phase `awaiting_deposit`, at the first status of that phase, and is not released at placement even with no sinal due. Until the system records that payment from Asaas, `Order.AwaitsCheckout()` holds, and every work view leaves the order out: purchases, stock reservations, production and the capacity plan, and Hoje. The worker cancels it as the system 24 hours after it was placed (reason "Não foi pago em 24 horas."), after cancelling its open attempts at Asaas. A payment Asaas confirms after that cancel is refunded whole by the worker through ADR 0039's refund path, with the Taxa do Encomendo; the order records no payment and stays cancelled, and only a refund Asaas refuses falls back to "A devolver" for the owner. "Aguardando pagamento" is a word for this situation, shown in place of the status; it is never a status of a workflow (rule 9). Staff orders never take the term.
- **Pedido mínimo (ADR 0046):** every store page order needs its items' total (frete out) to reach R$ 5,00 (`order.MinStoreOrderCents`, the same value as Asaas's online minimum), or Place answers `below_minimum`; the quote tells the page. Staff orders have no minimum.
- **Shipping (ADR 0038):** a delivery order keeps the `shipping.Choice` it took from a quote (source `melhor_envio` or `table`, carrier, service, price, carrier days, CEP, time, and `order.LinesKey` of the quoted lines). The backend prices everything: a quote is cached for 10 minutes and Place reads the chosen option from it, and the client never sends a price. If the lines change, the frete stays and `Order.ShippingStale` makes the screen offer "Os itens mudaram. Recalcular frete?". A carrier's days are their own line and never move "Entrega prevista". A label posted by the carrier moves the order to Enviado (`workflow.PhaseShipped`) as "O sistema" when a staff member could make that move then, and a delivery Melhor Envio confirms hands it over (`workflow.PhaseHandedOver`); otherwise Hoje shows it (ADR 0041, amending ADR 0038 answer 13). A typed tracking code moves a carrier order in Pronto to Enviado as the staff member who typed it.
- **Changing the date:** when the owner changes the delivery date, the order records the change and returns a `wa.me` link to warn the client. The client is never notified automatically.
- An order item stores a snapshot of item name, price, sourcing mode and chosen options at order time; later catalog edits never change past orders.
- `identity.Permission` constants (`order:read`, `order:write`, `purchase:write`, `receiving:write`, `catalog:write`, `inventory:adjust`, `production:write`, `finance:read`, `members:manage`, `portal:write`, `settings:write`, `shipping:fee`, `customer:document`, `ads:connect`, `ads:manage`, `ads:read` …) and the role → permission map live in code, are reviewed and tested like any rule.
- **Client accounts** are global, not tenant-scoped. An order is linked to a client account when the client is logged in at checkout, or later when a logged-in client opens the order's tracking link and chooses "Adicionar às minhas encomendas". Linking never merges or exposes the per-store `customer` records.
- Each aggregate carries a `version int` for optimistic locking.

Aggregate shape:

```go
// internal/domain/order/order.go
type Order struct {
    id           shared.OrderID
    tenantID     shared.TenantID
    customer     shared.CustomerID
    items        []Item
    workflow     workflow.StatusWorkflow // the version the order was created with
    status       workflow.StatusKey
    total        shared.Money
    payments     []Payment
    deliveryDate time.Time
    version      int
}

func New(tenant shared.TenantID, customer shared.CustomerID, wf workflow.StatusWorkflow, items []Item, now time.Time) (*Order, error)
func (o *Order) Advance(to workflow.StatusKey, by shared.Principal, now time.Time) error
func (o *Order) Phase() workflow.Phase
func (o *Order) Total() shared.Money
func (o *Order) DepositDue() shared.Money
```

### 4.3 Application layer and ports (`internal/app/`)

```text
internal/app/
├── shared/
│   ├── tx.go             TxManager port: WithinTx(ctx, fn) — sets the tenant for RLS
│   ├── cache.go          Cache port: Get/Set/Delete/DeleteByPrefix with TTL
│   ├── clock.go          Clock port (fixed clock in tests)
│   ├── idgen.go          IDGenerator port (UUIDv7)
│   ├── events.go         EventPublisher port → outbox table
│   └── authz.go          Require(ctx, perm) — reads Principal from ctx, checks role map
├── identity/             service.go (Register, Login, Refresh, Logout, SwitchTenant;
│                         client: RequestEmailCode, VerifyEmailCode, LoginWithGoogle), ports.go, inputs.go
├── tenancy/              service.go (CreateTenant, InviteMember, ChangeRole, UpdateSettings,
│                         ChooseStatusWorkflow), ports.go
├── workflow/             queries.go (list presets, get one by id and version; cached), ports.go
├── catalog/              service.go (items, kits, swaps), queries.go (cached reads), ports.go, inputs.go
├── supplier/             service.go (suppliers, lead times, costs, backup supplier), ports.go
├── purchasing/           service.go (GeneratePurchases, SendSupplierOrder → wa.me link,
│                         RecordPromisedDate, Receive), ports.go
├── customer/             service.go, ports.go
├── inventory/            service.go (Receive, Adjust, Reserve, Release, low-stock alerts), ports.go
├── order/                service.go (Create, ConfirmDeposit, ReleaseWithoutDeposit, Advance,
│                         RecordBalance, HandOver, ChangeDeliveryDate → wa.me link, Cancel),
│                         queries.go (Hoje, lists), ports.go, inputs.go
├── schedule/             service.go (Recalculate one order; CheckAll for the worker), ports.go
├── production/           service.go (StartJob, CompleteStage, Assign, SetWeeklyCapacity), ports.go
├── billing/              service.go (Plan summary, Details, PreviewChange, ChangePlan, CancelChange, Cancel,
│                         KeepSubscription, Invoices, InstallmentLines, Pay), system.go (Advance, ApplyEvents, Reconcile,
│                         Remind, EnsureWebhook), ports.go (Repository, Provider, Inbox, Notices), fake/ (ADR 0049)
├── shipping/             service.go (settings and Tabela de frete, Connect / Disconnect Melhor Envio, quotes, labels,
│                         shipments, tracking events: webhook inbox, poll, refresh), ports.go (Provider, Vault,
│                         OAuthStates, WebhookInbox, ProviderBudget), fake/ (ADR 0038)
├── portal/               service.go (ApplyTemplate, UpdateBranding, ToggleSections, Publish), queries.go, ports.go
├── storefront/           service.go (public, login optional: Catalog, Kits, Preview price/deposit/date
│                         for Monte o seu, PlaceOrder, Track by token), ports.go
└── clientarea/           service.go (client audience: MyOrders across stores, OrderDetail, LinkOrder), ports.go
```

Every package has `service_test.go` using hand-written in-memory fakes from `internal/app/<ctx>/fake/`.

**Dependency directions of `billing` (ADR 0049):** `app/ads`, `app/leads` and `app/campaigns → app/billing` only, through their `PlanFeatures` ports (`adapter/inproc/plan_features.go`). No port runs from billing to them: losing features reaches them as the outbox events `billing.features_removed` and `billing.store_suspended`, which the worker turns into `appads.System.PauseForPlan` and `appcampaigns.System.CancelForPlan`. `app/charge` and `app/tenancy` don't depend on billing: the fee and the store status reach them through `tenants`, written by the billing trigger. In the domain, `billing` imports `charge`'s card value types and `CardCost` for the yearly 12x surcharge (as catalog and order import shipping's); `charge` never imports `billing`.

**Dependency directions of `shipping` (ADR 0038, amendment A1):** `app/order → app/shipping` only, through `adapter/inproc` (the order asks for quotes and buys labels through `order.BuyLabel`, which owns the order facts). No port runs from shipping to order: a label posted by the carrier reaches the order as the outbox event `shipping.shipment_posted`, which the worker turns into `apporder.System.HandOverByCarrier`. `storefront`, `clientarea`, `catalog` and `purchasing` read shipping's value types and views, never its tables.

Ports example:

```go
// internal/app/order/ports.go

// Driving port: what HTTP (and any future adapter) calls.
type UseCases interface {
    Create(ctx context.Context, in CreateInput) (OrderView, error)
    Advance(ctx context.Context, id shared.OrderID, to workflow.StatusKey) (OrderView, error)
    Get(ctx context.Context, id shared.OrderID) (OrderView, error)
    List(ctx context.Context, f ListFilter, p shared.PageRequest) (shared.Page[OrderSummary], error)
}

// Driven ports: what the service needs.
type Repository interface {
    Insert(ctx context.Context, o *order.Order) error
    Update(ctx context.Context, o *order.Order) error // optimistic lock on version
    ByID(ctx context.Context, id shared.OrderID) (*order.Order, error)
    List(ctx context.Context, f ListFilter, p shared.PageRequest) (shared.Page[OrderSummary], error)
}

type StockReserver interface {
    Reserve(ctx context.Context, items []order.Item) error
    Release(ctx context.Context, orderID shared.OrderID) error
}

// WorkflowSource returns the store's current status workflow for new orders,
// and a given version for existing ones.
type WorkflowSource interface {
    Current(ctx context.Context) (workflow.StatusWorkflow, error)
    Version(ctx context.Context, id shared.WorkflowID, version int) (workflow.StatusWorkflow, error)
}
```

**How every write use case runs:**

1. `authz.Require(ctx, identity.PermOrderWrite)` — authorization lives in the app layer so every adapter gets it. Public store page use cases need no Principal: they run with the tenant resolved from the subdomain and, for tracking, a valid tracking token. When a client is logged in, their `client` Principal is attached so the order links to their account. Client area use cases require a `client` Principal.
2. Validate input; build or load the aggregate.
3. `tx.WithinTx(ctx, func(ctx context.Context) error { … })` wraps repository calls, stock reservation and the outbox event in one Postgres transaction.
4. After commit, invalidate affected cache keys.
5. Return a view type, never the domain struct. Store page and tracking views are separate types without internal fields.

Services receive dependencies through constructors, e.g. `order.NewService(repo, stock, workflows, schedule, tx, cache, events, clock, ids)`. No service imports another service; cross-context calls go through a port (e.g. `StockReserver` implemented by `adapter/inproc/stock_reserver.go` on top of `inventory.UseCases`, and `WorkflowSource` by `adapter/inproc/workflow_source.go` on top of `workflow` queries and tenant settings).

### 4.4 Adapters (`internal/adapter/`)

```text
internal/adapter/
├── http/
│   ├── server.go              http.Server with timeouts, graceful shutdown
│   ├── router.go              all routes: /api/v1/admin/…, /api/v1/store/…, /api/v1/me/…, /auth/…
│   ├── middleware/
│   │   ├── chain.go           tiny middleware composer
│   │   ├── requestid.go, recover.go, logging.go, cors.go, securityheaders.go
│   │   ├── authn.go           verifies JWT, puts Principal in ctx
│   │   ├── storefront.go      resolves the tenant from the Host subdomain ({slug}.encomendo.com.br)
│   │   └── ratelimit.go       Redis-backed, per IP + per user
│   ├── ratelimit/             rules, keys, pseudonyms and the client IP behind proxies (ADR 0021)
│   ├── respond/
│   │   ├── json.go            Decode (size limit, DisallowUnknownFields) / Encode
│   │   └── problem.go         domain errors → RFC 9457 problem+json + status code
│   └── handler/
│       ├── auth.go, tenancy.go, workflow.go, catalog.go, supplier.go, purchasing.go, customer.go,
│       │   inventory.go, order.go, production.go, portal.go, shipping.go, storefront.go, health.go
│       │   (shipping.go also holds the Melhor Envio OAuth callback and webhook handlers)
│       └── dto/               request/response structs + mappers
├── postgres/
│   ├── db.go                  gorm.Open with the pgx driver: app role, pool size, statement timeout,
│   │                          SkipDefaultTransaction: true, slog logger adapter
│   ├── tx.go                  TxManager: db.Transaction + set_config('app.tenant_id', …, true)
│   ├── conn.go                returns the tx *gorm.DB from ctx (WithContext); repos never take a tx param
│   ├── errors.go              gorm.ErrRecordNotFound + pg codes (23505, 23503, 40001) → domain errors
│   ├── models/                GORM structs with tags, one file per context, + toDomain/fromDomain mappers
│   ├── identity_repo.go, tenancy_repo.go, workflow_repo.go, catalog_repo.go, supplier_repo.go,
│   │   purchasing_repo.go, customer_repo.go, inventory_repo.go, order_repo.go, production_repo.go,
│   │   portal_repo.go, shipping_repo.go, outbox_repo.go,
│   │   idempotency_repo.go    Idempotency-Key storage: a row in the same transaction as the write (ADR 0030)
│   └── migrations/
│       ├── embed.go           //go:embed *.sql
│       └── 0001_… .sql        (section 7)
├── redis/
│   ├── client.go
│   ├── cache.go               implements app/shared.Cache, JSON values, tenant-prefixed keys
│   ├── ratelimiter.go         sliding window (Lua script in a .lua file)
│   └── shipping_oauth.go, shipping_budget.go   Melhor Envio OAuth states (global key, single use) and the per-store quote budget (ADR 0038)
├── melhorenvio/               app/shipping.Provider over the Melhor Envio API: OAuth, calculate, cart, checkout, generate, print,
│                              tracking, cancel, and webhook signature check (HMAC-SHA256); `net/http` only; `mefake/` is the in-memory fake (ADR 0038)
├── secretbox/                 AES-256-GCM with a key ring: the stores' Asaas keys (`PAYMENT_ACCOUNT_KEYS`), Melhor Envio tokens (`SHIPPING_TOKEN_KEYS`) and the clients' CPF or CNPJ (`PERSONAL_DATA_KEYS`, ADR 0042) and the stores' Meta tokens (`META_TOKEN_KEYS`, ADR 0043), each its own ring
├── auth/
│   ├── keys.go                Ed25519 key set, kid = RFC 7638 thumbprint, keys print as their kid (ADR 0019)
│   ├── jwt.go                 issue/verify access tokens (EdDSA, kid rotation)
│   ├── secrets.go             SecretGenerator: 32 random bytes from crypto/rand for refresh tokens, invitation links and reset codes (stored as SHA-256 in domain/shared.Secret; reset codes as HMAC in domain/identity)
│   ├── tracking.go            opaque order tracking tokens: 32 random bytes, stored as SHA-256
│   ├── email_code.go          one-time client login codes: 6 digits, 10 min, stored hashed, attempt limit
│   ├── google.go              verifies Google ID tokens (OIDC: issuer, audience, signature via JWKS)
│   └── argon2id.go            PasswordHasher port (RFC 9106 costs, a memory budget of 4 hashes, a 3 s wait; ADR 0019)
├── inproc/
│   ├── stock_reserver.go      order.StockReserver backed by inventory.UseCases
│   └── workflow_source.go     order.WorkflowSource backed by workflow queries + tenant settings
├── storage/                   s3.go: S3-compatible only, with signed PUT URLs, a confirm step and staging (R2 in production,
│                              Silo, the MinIO fork, in development and CI; ADRs 0024, 0025, 0028) for item, kit, invoice, receiving and logo/cover photos
└── notify/                    whatsapp_link.go (wa.me links with prefilled text, no paid API),
                               smtp.go (staff invites, password reset, client login codes)
```

**GORM repository rules:**

- Persistence models live in `postgres/models/` and carry the `gorm` tags. Domain structs never have ORM tags. Map with `toDomain()` / `fromDomain()`.
- Use GORM's builder (`Where`, `Joins`, `Preload`); use `Raw` only where the builder gets unclear (reports, stock sums, purchases grouped by supplier).
- Optimistic locking: updates add `Where("version = ?", v)` and return `ErrConflict` when `RowsAffected == 0`.
- `SkipDefaultTransaction: true` — the TxManager owns transactions.
- Do not embed `gorm.Model` and do not use `DeletedAt` (no hidden soft-delete filter).
- `Updates(struct)` skips zero values: use `Select("*")` or a map when a field must become 0, "" or false.
- `Preload` only what the use case returns.
- GORM logger goes through slog; slow-query threshold from config.

**Idempotency keys live in Postgres, not Redis (ADR 0030).** A POST that creates a resource (an order, a payment) writes its `idempotency_keys` row (key, a SHA-256 of the user id, method, path and body, and the id of what was created) in the same transaction as the write, so a retry is exactly-once: either both rows exist or neither. A replay answers the resource as it is now, not a stored body; the same key with another request is refused (`idempotency_key_reused`). Keys expire after 24 hours and are ignored after that. Redis could not give that guarantee, because a crash between the write and the key left a window for a duplicate, and an outage of Redis must never fail a request (below).

**Redis cache rules:**

- Keys always start with the tenant: `t:{tenantID}:catalog:item:{id}`. `cache.go` refuses a key without a tenant prefix (RLS does not protect Redis). Global presets (templates, status workflows) use a `g:` prefix and are read-only.
- Cache only hot, safe-to-be-slightly-stale reads: store page catalog and kits, portal config/template, item detail, status workflow presets. TTL 5–10 min plus explicit invalidation after writes.
- Never cache order, tracking or customer data, or anything that depends on the caller's permissions.
- A Redis outage degrades to Postgres reads; it never fails a request.

**Melhor Envio, the external dependency of shipping (ADR 0038).** `app/shipping.Provider` is the port and `adapter/melhorenvio` the only implementation (plain `net/http`, a 10 s client timeout, a 3 s budget for a quote, a `User-Agent` carrying `MELHOR_ENVIO_CONTACT`; no SDK, no new dependency). Each store connects its own account by OAuth2 (owner only); one Encomendo app serves every store, and its client secret is also the HMAC key of the webhook. Rules for the integration:

- **Off switch:** `MELHOR_ENVIO_ENABLED` false (the default) means nothing of Melhor Envio is read or run: the connect routes and the webhook answer `404`, and the Tabela de frete and typed tracking codes keep working.
- **Quotes** merge the store's table with Melhor Envio's options, sorted by price, and are cached in Redis for 10 minutes under the tenant prefix (store, destination CEP and a fingerprint of the cart, whose value is always part of it). A store's Melhor Envio quotes are budgeted (600 per 10 minutes); when it is spent, or Melhor Envio fails, the store page gets the table and "Retirar na loja".
- **Tokens** are sealed with `SHIPPING_TOKEN_KEYS` / `SHIPPING_TOKEN_KEY_ID`, a key ring separate from the payment keys, so one leaked key opens one kind of secret.
- **Webhook:** `POST /api/v1/webhooks/melhor-envio` checks `X-ME-Signature` before reading the body, stores the event through `melhor_envio_webhook_event()` and answers `200` without a body; the worker applies it, confirming with Melhor Envio first (`Provider.OrderStatus`) before it hands an order over, as `charge.payment_seen` does for payments.
- **Worker jobs** (`cmd/worker/shipping.go`, only with the switch on): apply confirmed events every relay tick, poll `shipment/tracking` for labels without a final event every 6 hours (a lost webhook), and refresh every token that expires within 7 days once a day (a refused refresh sets `needs_reconnect`, and Hoje asks the owner to reconnect). The relay handler `shipping.shipment_posted` is registered whatever the switch says, so a label bought before a switch-off still hands its order over.
- **Dev and CI** use `cmd/fakemelhorenvio` through the compose profile `shipping`, as `cmd/fakeasaas` stands in for Asaas.

**Composition root:** `cmd/api/main.go` reads config, opens GORM and Redis, builds each adapter, injects them into service constructors, hands services to handlers, starts the server. Plain and explicit; the only file importing every package.

---

## 5. Auth, authorization and RLS

### 5.1 Tokens

Business users (owners, admins, staff) always log in. Clients may log in, but never have to: ordering and tracking work without an account.

| Token | Format | Lifetime | Client storage | Contents |
| --- | --- | --- | --- | --- |
| Access | JWT, EdDSA, `kid` header | 15 min | Memory (web); encrypted DataStore + Keystore (Android) | `sub`, `tid`, `role`, `aud`, `jti`, `iat`, `exp`, `iss` |
| Refresh | Opaque 32 random bytes | 30 days, rotated on every use | httpOnly Secure SameSite=Strict cookie (web; client cookie on `.encomendo.com.br` so one login works on every store page); Keystore (Android) | Server stores only SHA-256 hash + `family_id` (the family holds `user_id` or `client_account_id`), `tenant_id` |

- `aud` is `backoffice` (staff, carries `tid` and `role`) or `client` (carries `sub` = client account id, no `tid`). Client tokens are rejected on admin routes and staff tokens on `/api/v1/me/*`.
- Refresh rotation with reuse detection: a reused refresh token revokes its whole family. A retry within 2 minutes, while the token it was rotated to is unused, rotates again instead (ADR 0013). Server failures answer 5xx, never 401.
- `POST /auth/switch-tenant` issues a new access token for another tenant the user belongs to.
- `jwt.go` pins the algorithm (reject `none` and HS*), checks `typ` (`at+jwt`), `iss`, `aud`, `exp`, `iat`, `nbf` (30 s leeway) and a lifetime of at most 15 minutes, loads keys by `kid`. Key format, rotation, leaks and the argon2id costs: ADR 0019.
- Logout deletes the refresh family; urgent revocation uses a Redis `jti` denylist until expiry.
- Login rate-limited per IP and per email; passwords hashed with argon2id.

### 5.2 Client access without an account

- An order placed on the store page identifies the client by name and WhatsApp phone (unique per tenant); a returning phone links to the same customer.
- Each order gets an opaque tracking token (32 random bytes, stored only as SHA-256). The tracking page is `{slug}.encomendo.com.br/p/{token}`; the owner shares it through a `wa.me` link, and the client's confirmation screen shows it too.
- The tracking endpoint returns only the client view (forecast, steps from the order's status workflow, items in plain words, payment summary), is rate-limited per IP, and never reveals whether a token exists in another tenant. The owner can rotate the token.
- Order placement is rate-limited per IP and phone and requires an `Idempotency-Key`.

### 5.3 Client accounts

- Optional. Login with a one-time code sent by email or with Google; no passwords for clients. (Codes by WhatsApp or SMS would need a paid API.)
- One global account per client, used on every store page and in the client area (`Minhas encomendas`).
- Orders link to the account at checkout (logged in) or by claiming a tracking link while logged in.
- The client sees, for each linked order: store name, status, forecast, items in plain words and payment summary — the same client view as tracking.
- Because the client cookie is shared across `*.encomendo.com.br`, tenants can never add scripts or custom HTML to store pages (the code-owned style registry in 8.3 guarantees this).
- Code requests are rate-limited per IP and per email; account deletion removes the account and unlinks its orders.

### 5.4 Authorization (RBAC + policy)

| Role | Can do |
| --- | --- |
| `owner` | Everything in the tenant, finance, billing (Configurações › Plano: `billing:manage`, owner only; ADR 0049), status workflow choice, delete tenant |
| `admin` | Catalog, suppliers, purchasing, orders, inventory, production, portal, members (not owner), Melhor Envio labels and the "Remuneração por postagem" (`shipping:buy`, `shipping:fee`; ADR 0038, ADR 0040), the clients' whole CPF or CNPJ (`customer:document`; ADR 0042), Anúncios (`ads:manage`; ADR 0043) |
| `staff` | Orders, receiving and production stages; read catalog and stock; a client's CPF or CNPJ only masked (ADR 0042) |
| `viewer` | Read only, no costs or margins, a client's CPF or CNPJ only masked |
| `client` (no tenant) | Own profile; read own linked orders from every store; link an order by its tracking link |

**An unpaid store (ADR 0049)** stays selectable in a session, but the `ActiveStore` middleware lets it through only on an allow-list of routes, and only for the owner: the billing routes, `GET /admin/plan` (`settings:read`, so every role reads the plan's features and banners) and Minha conta. Everything else answers `403 tenant_unpaid`. The platform's `suspended` (ADR 0022) is unchanged and wins over it.

`authz.Require(ctx, perm)` runs at the start of each use case. Rules finer than a role (e.g. costs and margins visible only to the owner, as on the order screen) are domain policy functions, each with its own tests. Clients only hide UI by permission; the backend is the authority.

### 5.5 Row level security

1. Migrations run as `encomendo_owner` (table owner). The API connects as `encomendo_app`: `NOSUPERUSER NOBYPASSRLS`, not the owner, only `SELECT/INSERT/UPDATE/DELETE` grants.
2. Every tenant table: `ENABLE ROW LEVEL SECURITY` and `FORCE ROW LEVEL SECURITY`.
3. `TxManager.WithinTx` opens a GORM transaction and runs `SELECT set_config('app.tenant_id', $1, true)` (transaction-local, safe with pooling). It also sets `app.user_id` for audit triggers.
4. No tenant set → zero rows (fail closed). The TxManager sets every setting on every transaction, to `''` when unset, and policies read them through the `0005_rls_helpers` functions that turn `''` into NULL: on a pooled connection, `current_setting(…, true)` returns `''` rather than NULL once any earlier transaction set it (ADR 0009).
5. Store page routes resolve the tenant from the Host subdomain, then set the same variable; public reads expose only published data.
6. Cross-tenant platform jobs (the deadline check) use a separate `encomendo_platform` role from `cmd/worker`, never from the API.
7. Client area requests set `app.client_account_id` instead of `app.tenant_id`. The tables a client reads (`orders`, `order_items`, `payments`, `tenants` name only, and the global `status_workflows` / `workflow_statuses` for step names) get a second, `SELECT`-only policy: `current_tenant_id() IS NULL AND client_account_id = current_client_account_id()` (the global workflow tables need no tenant policy). The tenant guard keeps it off in every store scope, like the store picker policies (ADR 0010), and the RLS suite lists every policy besides `tenant_isolation`. No write policy uses it, and supplier, cost and purchasing tables have no client policy at all. Since milestone 7 (ADR 0033), clients and the store page read orders only through three column-restricted views owned by `encomendo_store_fn` (`client_orders`, `client_order_items`, `client_order_payments`), the 0013 `client_read` policies on the order tables are dropped, and a store page scope is marked by `app.store` and refused every table outside an allow-list. Milestone 11 adds a fourth, `client_order_shipments` (carrier, code, service, state, dates and the events a client may see; never the label cost, Melhor Envio's ids or a label still unpaid or cancelled; ADR 0038).
8. **Staff-only tier (ADR 0024).** Internal tables (`item_costs`, `suppliers`, `supplier_items`, `order_item_sourcing`, `order_messages`, and later the purchasing tables) use a `staff_only` policy: a row is visible only with a tenant **and** a staff user set. A store page scope (tenant, no user) reads zero rows from them whatever its query, so a wrong query cannot leak a supplier or a cost. `audit_log` reads are staff-only too, while its inserts keep the tenant check (`0010`). Tables the store page reads (`items`, `kits`, `photos`) keep `tenant_isolation`, and the queries select published rows only. The worker's tables (0017, 0019) and the payment tables of ADR 0039 (`payment_accounts`, `charges`, `charge_attempts`, `charge_events`) use `system_or_staff` instead: a staff user or the worker's system scope, never the store page, which reaches its own order's charges only through token-keyed store functions. The system scope also has narrow per-command policies on the order, sourcing, catalog-sourcing and stock tables for the releases it makes (0029, ADR 0039 "Decided during the build"). The `payments` staff `INSERT` policy refuses a row whose order has origin `store` (0043, ADR 0048): on a store page order only the system scope records a payment, from Asaas; a staff void of an older payment by hand stays allowed.
9. **Shipping tables (ADR 0038, migration 0030).** `shipping_settings`, `shipping_connections`, `shipments` and `shipment_events` use `system_or_staff` and are fenced off from the store page scope entirely. `shipping_rules` is the only new allow-list entry: the store page reads it (read only, writes refused), because the store's Tabela de frete is public in effect. The rest the store page reaches through definer functions owned by `encomendo_store_fn`, which take no tenant argument (they use the scope's own store): `store_shipping_source()` returns the origin CEP, "Declarar o valor dos produtos", the "Remuneração por postagem" (0031, ADR 0040), the connection's state and the sealed access token (never the refresh token, the account or the document), and `store_shipping_choice_ok()` is the RLS helper that checks a table choice against the store's own rule (UF derived from the CEP, never typed). Only the server holds `SHIPPING_TOKEN_KEYS` to open the token. The public Melhor Envio webhook calls `melhor_envio_webhook_event()`, owned by `encomendo_webhook_fn` (as `asaas_webhook_event`), which finds the store from the label's Melhor Envio order id and inserts the event in an empty scope only. `encomendo_platform` gets column grants only: which stores have a connection to refresh, labels to poll or events to apply, never a token, a code or a Melhor Envio id. No new role. Tokens never reach an API response, a log line or the audit log (`audit_row` drops `*_ciphertext`, `*_key_id` and `*_hash` columns). The OAuth callback trusts only a single-use `state` plus a `__Host-` binding cookie on the admin's origin, re-reads the user's role in that store, and sets its own scope (ADR 0038, amendments A5 and A6; added to ADR 0009's list).
10. **Billing tables (ADR 0049, migrations 0045 and 0046).** `billing_plans` is global and read-only to every role. `subscriptions`, `billing_invoices`, `billing_payments`, `billing_events` and `billing_notices` use `system_or_staff` plus the restrictive `not_store`: the store page and client scopes read none. Staff `UPDATE` on `subscriptions` is limited by column grants and by the guard trigger `subscriptions_staff_guard`: state, trial, period and grace stay the system's (the one staff move is `active` or `past_due` → `cancelled` on a cancel that takes effect at once, dated today), and `plan` only goes up in rank. Staff may insert only open `proration` and `reactivation` invoices; every invoice update, the inbox and the notices are the system's. `tenants.fee_basis_points` and `tenants.status = 'unpaid'` are written only by `billing_sync_tenant()`, a definer trigger owned by the new `NOLOGIN` role **`encomendo_billing_fn`**, which has `UPDATE (fee_basis_points, status)` on `tenants` and reads only the rates and what decides a store's rate (the subscription's plan, state, trial and period, and its period invoices' state); the rate never goes down while the current period's invoice is unpaid (ADR 0049 C25); like `encomendo_store_fn`, the role is created outside migrations (`deploy/postgres/init.sql`, `init-prod.sh`, the testcontainers setup). The trigger never touches a store the platform `suspended`. The store page reads the plan's features only through `store_plan()` (`encomendo_store_fn`), and `store_takes_online` and the store page charge functions refuse a store that is not `active`. The parent account's webhook calls `asaas_billing_event()`, owned by `encomendo_webhook_fn`, which finds the store by its Asaas customer id and inserts the event once.

```sql
ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
ALTER TABLE orders FORCE ROW LEVEL SECURITY;

-- current_tenant_id() comes from 0005_rls_helpers: it reads app.tenant_id
-- and turns '' into NULL. Never cast current_setting(…) to uuid directly in a
-- policy: on a pooled connection it can be '' (ADR 0009).
CREATE POLICY tenant_isolation ON orders
  USING (tenant_id = current_tenant_id())
  WITH CHECK (tenant_id = current_tenant_id());
```

---

## 6. API conventions

- Base paths: `/auth/*`, `/api/v1/admin/*` (staff), `/api/v1/me/*` (client accounts: profile, orders from every store, link an order), `/api/v1/store/*` (public; tenant from the Host subdomain: catalog, kits, Monte o seu preview, order placement, tracking by token), `/healthz`, `/readyz`.
- Status workflows: `GET /api/v1/admin/status-workflows` lists the presets; `PUT /api/v1/admin/settings/status-workflow` chooses one (owner). Order responses carry the status key, its label, its client label and its phase, so clients never need their own copy of the list.
- JSON only; errors as RFC 9457 `application/problem+json` with a stable `code` field.
- Cursor pagination (`?cursor=&limit=`), max limit enforced.
- `Idempotency-Key` header supported on POST endpoints that create resources (orders, purchases, receipts, stock movements, uploads).
- Optimistic locking surfaced as `409 Conflict` with code `version_conflict`.
- Endpoints that produce a WhatsApp message return the `wa.me` URL; the client opens it.
- `docs/api/openapi.yaml` is written by hand and kept in sync; API tests validate responses against it.

---

## 7. Database schema and migrations

```text
internal/adapter/postgres/migrations/
├── 0001_roles_and_extensions.sql   pgcrypto, citext; grants for encomendo_app
├── 0002_identity.sql               users, client_accounts, client_identities, client_login_codes,
│                                   refresh_tokens, password_reset_codes
├── 0003_workflows.sql              status_workflows, workflow_statuses (global) + launch presets seed
├── 0004_tenancy.sql                tenants, memberships, tenant_settings (references status_workflows), invitations
├── 0005_rls_helpers.sql            current_tenant_id(), current_user_id(), current_client_account_id(),
│                                   audit trigger function
├── 0006_platform.sql               audit_log, outbox_events
├── 0007_rls_policies.sql           ENABLE + FORCE RLS, policies and grants for the tables of 0004 and 0006
├── 0008_catalog.sql                categories, attributes, attribute_values, items, item_attribute_values,
│                                   customization_options, item_costs (staff-only), kits, kit_items,
│                                   kit_item_alternatives, kit_attribute_values, photos
├── 0009_suppliers.sql              suppliers, supplier_items (both staff-only)
├── 0010_audit_log_staff_reads.sql  audit_log reads become staff-only (writes keep the tenant check)
├── 0011_lower_name_indexes.sql     lower(name) indexes for the keyset pages (ADR 0027)
├── 0012_customers.sql              customers, customer_addresses
├── 0013_orders.sql                 order_counters, orders, order_lines, order_items, order_item_sourcing (staff-only),
│                                   payments, order_status_history, order_messages (staff-only)
├── 0014_idempotency.sql            idempotency_keys
├── 0015_settings_time_zone.sql     tenant_settings.time_zone
├── …                               0016 to 0025: see the directory
├── 0026_store_presentations.sql    storefronts.presentation_key, hero_* and cover_focal_* columns (ADR 0036)
├── …                               0027, 0028: see the directory
├── 0029_online_payments.sql        payment_accounts, charges, charge_attempts, charge_events (system_or_staff);
│                                   payments.charge_attempt_id, card_cost_cents, refunded_cents; asks_deposit on
│                                   tenant_settings and items; the webhook and store page payment functions (ADR 0039)
├── 0030_shipping.sql               shipping_settings, shipping_connections, shipping_rules, shipments, shipment_events;
│                                   package columns on items and kits, shipping columns on orders, tracking columns on
│                                   supplier_orders; store_shipping_source, store_shipping_choice_ok, cep_uf,
│                                   melhor_envio_webhook_event; the client_order_shipments view (ADR 0038)
├── …                               0031 to 0040: see the directory
├── 0041_unlink_payment_account.sql DELETE on payment_accounts (staff only), payment_account_lock_key, the store
│                                   page's charge functions and the checkout check under that lock (ADR 0047)
├── planned (ADR 0048, docs/plans/asaas-only.md):
│   0042_fee_rate_anticipation.sql  tenants.fee_basis_points; payment_accounts.anticipation_payer;
│                                   charge_attempts.fee_basis_points, anticipation_cents, anticipation_source
│   0043_store_orders_asaas_only.sql the payments staff INSERT policy refuses store page orders; every new store
│                                   page order awaits its checkout with an approved account
│   0044_drop_pix_key.sql           storefronts.pix_*, tenant_settings.pays_at_checkout and client_orders.store_pix_*
│                                   dropped
├── planned (ADR 0049, docs/plans/plans-and-billing.md; numbers follow landing order):
│   0045_billing.sql                billing_plans (global, seeded), subscriptions, billing_invoices, billing_payments,
│                                   billing_events, billing_notices; tenants.status widens to unpaid; the staff guard and
│                                   billing_sync_tenant triggers (encomendo_billing_fn); a trialing row per store
│   0046_billing_store_access.sql   store_tenant returns unpaid; store_takes_online and the store page charge functions
│                                   require an active store; store_plan(); asaas_billing_event()
│   0047_plan_effects.sql           ads.paused_for (plan / store_suspended, only on an ad in review, active or paused);
│                                   campaigns.cancel_reason widens to plan / store_suspended
└── planned, in the order they are expected to land; each takes the next free number and
    carries its own RLS policies (ADR 0014):
    purchasing       supplier_orders, purchase_lines, receipts, receipt_photos
    inventory        stock_items, stock_movements, stock_reservations
    production       production_jobs, production_stages (weekly capacity is a tenant setting, ADR 0032)
    portal           templates (global), storefronts (ADR 0033: 0020_portal, then 0021_store_orders)
```

Each file has `-- +goose Up` and `-- +goose Down`; CI runs up → down → up. Versions stay `1, 2, 3 …` with no gap: a unit test fails otherwise, because goose refuses a file numbered below the database's current version (ADR 0014).

| Table | Tenant-scoped | Notes |
| --- | --- | --- |
| `users` | No | Staff identities; `email citext unique`, `password_hash` |
| `client_accounts`, `client_identities` | No | Global client accounts; identities: verified email (`citext unique`) or Google `sub` |
| `client_login_codes` | No | Hashed one-time codes, `expires_at`, attempts |
| `password_reset_codes` | No | HMAC of a 6-digit code, `expires_at`, `attempts` (at most 5), `used_at`; only the newest per user counts (ADR 0011) |
| `refresh_families` | No | One login: `audience`, `user_id` or `client_account_id`, `revoked_at`; every rotation locks it (ADR 0013) |
| `refresh_tokens` | No | `token_hash`, `family_id`, `audience`, `tenant_id`, `access_jti`, `expires_at`, `used_at`, `replaced_by`, `superseded_at` (ADR 0013) |
| `status_workflows`, `workflow_statuses` | No | Global presets, read-only to tenants; `(id, version)` immutable once published; statuses with `key`, `label`, `client_label`, `phase`, `position` |
| `tenants` | Self | `slug unique` (the subdomain label; reserved words blocked), `niche`, `status` (`active` / `suspended` / `unpaid`; the platform sets `suspended` by SQL, ADR 0022; only the billing trigger sets `unpaid`, 0045, ADR 0049), `fee_basis_points` (the Taxa do Encomendo, default 100 = 1%, 1 to 1000, no write grant to `encomendo_app`; 0042, ADR 0048; from 0045 written only by `billing_sync_tenant` from the store's plan, ADR 0049); policy `id = current tenant` |
| `memberships` | Yes | `(tenant_id, user_id) unique`, `role`; policy also lets a user see their own memberships for tenant switching |
| `invitations` | Yes | `email citext`, `role` (never owner), `token_hash`, `invited_by`, `expires_at`, `accepted_at`, `revoked_at`; one pending per `(tenant_id, email)` (ADR 0011) |
| `tenant_settings` | Yes | `status_workflow_id` + `status_workflow_version`, `stock_enabled`, `production_enabled`, `purchase_before_deposit`, `weekly_capacity` (units per week, null = no limit, ADR 0032), `deposit_percent` (50), `asks_deposit` ("Pedir sinal", ADR 0039; it alone decides whether a store page order pays the sinal or the total at checkout), `assembly_days` (3), `safety_margin_days` (2), `time_zone` (one of four Brazilian zones, default `America/Sao_Paulo`; it decides which day "today" is, 0015), currency, WhatsApp phone |
| `categories` | Yes | Store-made, name unique ignoring case; deleting one in use is refused (`category_in_use`); audited (ADR 0024) |
| `attributes`, `attribute_values`, `item_attribute_values`, `kit_attribute_values` | Yes | Template-style fields such as "Serve em" as ordered value lists; values keep their ids across edits; items and kits point at values |
| `items` | Yes | `sourcing_mode`, the optional package (`package_weight_g` and height, width and length in cm, all or none; also on `kits`; ADR 0038), `price_cents`, `currency`, `production_days`, `ready_days` (the main supplier's lead time or `production_days`, kept by the catalog repository so the store page never reads supplier tables), `published` ("No portal"), `archived_at` (items are archived, never deleted), `version`. No cost here (ADR 0025) |
| `customization_options` | Yes | Per-item client options as choices with extra price and extra days (`jsonb`, ADR 0024) |
| `item_costs` | Yes, staff-only | The own cost of an in-house item, the owner's only; not audited (ADR 0025) |
| `kits`, `kit_items`, `kit_item_alternatives` | Yes | Fixed kit price; `swap_discount` (`keep` / `lose`, per kit, ADR 0023); nullable `assembly_days` and `safety_margin_days` overrides; `swappable` per kit item with its owner-picked alternatives |
| `photos` | Yes | One row per confirmed photo of an item or kit: key `t/{tenant}/{items\|kits}/{owner}/{photo id}`, `position`; replaces the `media` table the plan sketched (ADRs 0025, 0028) |
| `suppliers` | Yes, staff-only | Name (not unique: two suppliers may share one, and `lower(name)` is only a paging index), `whatsapp_phone` (`55` + DDD + number); no cost |
| `supplier_items` | Yes, staff-only | An item's `main` or `backup` supplier with `lead_days` and `cost_cents`: the cost is per item and supplier, not per slot, and is null when none was recorded (ADR 0025) |
| `meta_connections` | Yes | One per store (ADR 0043): `state` (`choosing` / `connected` / `needs_reconnect`; no row is "none"), the Business Integration System User token sealed (`token_ciphertext`, `token_key_id`, `META_TOKEN_KEYS`), `business_id` (Meta's `client_business_id`), the chosen Page, ad account (BRL only) and dataset with their names, `connected_at`, `version`; one Page per store (unique `page_id`). `system_or_staff` RLS plus a restrictive `not_store`: the store page scope reads none. Only the Dono (`ads:connect`) writes it |
| `customers`, `customer_addresses` | Yes | A customer belongs to one store (the same person in two stores is two rows). Name, `whatsapp_phone` (`55` + DDD + number, unique per tenant), optional email, notes, optional `client_account_id` (M7), the CPF or CNPJ (`document_kind`, the sealed `document_ciphertext` and its `document_key_id`, and `document_set_at`, all or none; never a plain or masked copy; ADR 0042), `version`. Up to 10 addresses, replaced as a set when the customer is saved. Never deleted: orders point at them. `tenant_isolation`, audited, no client policy (0012) |
| `stock_items`, `stock_movements`, `stock_reservations` | Yes | Movements append-only; on-hand quantity derived from them; minimum quantity per item |
| `order_counters` | Yes | One counter per store; the order's insert transaction takes the next number (`order.Number`, shown as P-0231), so two orders never share one. `tenant_isolation` |
| `orders` | Yes | `number` unique per tenant; `customer_id`; `workflow_id` + `workflow_version` (kept for life, ADR 0004) and `status_key`; `delivery_date` (the promise) with `promise_changed_by_hand`; `release_date` and `released_by` (a release without the deposit) and `deposit_confirmed_cents` (the deposit due, frozen when the deposit was confirmed; null before); `assembly_days`, `safety_margin_days`, `deposit_percent`; `subtotal_cents`, `freight_cents`, `discount_cents`; the shipping choice (`shipping_source`, `shipping_service`, `shipping_carrier`, carrier and service names, `shipping_price_cents`, `shipping_days`, `shipping_postal_code`, `shipping_quoted_at`, `shipping_lines_key`, all or none, delivery only; ADR 0038) and `carrier_posted_at`; `handover` with the order's own copy of the delivery address (`delivery_address_id` and `delivery_address` as `jsonb`, no foreign key); `handed_over_as`, `handed_over_at`; `cancelled_at` and `cancel_reason` (cancelled is never a status row); `checkout_state` (`awaiting` / `paid` / `released` / `expired`) and `checkout_expires_at`, both or neither, store page orders only: every one placed from 0043 on, none placed earlier (ADR 0046, ADR 0048); `tracking_token_hash` (SHA-256, never the token); the order's own copy of the client's CPF or CNPJ (`document_kind`, `document_ciphertext`, `document_key_id`, all or none, written once) and `document_differs` (store page orders only; ADR 0042); `client_account_id` (M7: `encomendo_app` may not insert or update it yet); `created_by` (null for a store page order, M7); `version`. `tenant_isolation` plus the client `SELECT` policy `client_read` (0013) |
| `order_lines` | Yes | One line per kit or loose item sold: `position`, `kit_id` and a `kit` snapshot (name, swaps; null for a loose item), `price_cents`, the kit's own day overrides. `tenant_isolation` plus `client_read` |
| `order_items` | Yes | One row per item of a line (a kit line holds one per kit item): `snapshot` (`jsonb`: name, unit price, quantity, options, lead days), `sourcing_mode`, `status` along its lifecycle, `check_result` (`ok` / `defective`), `expected_date` (the forecast), `arrived_on`. No supplier and no cost, so the client policy can never reach them. `tenant_isolation` plus `client_read` |
| `order_item_sourcing` | Yes, staff-only | The item's supplier, its backup and the cost at order time (per unit, null when unknown). No foreign key to `suppliers`: the snapshot outlives a renamed or removed supplier. Not audited (costs are the owner's). `staff_only`, no client policy |
| `order_status_history` | Yes | Append-only: who did what (`kind`: created, status, item, backup_supplier, payment, payment_voided, released, date, changed, tracking_link, cancelled, tracking_code, carrier_posted), when, and a `jsonb` detail. Holds staff ids and free-text reasons, so it uses the 0010 pair: `history_write` (any scope of the store may insert; the store page writes its own "created" entry in M7, and must not use `RETURNING`) and `staff_read` (a tenant and a user). No client policy |
| `payments` | Yes | `kind` (`deposit` / `balance`), `amount_cents`, `method` (`pix`, `dinheiro`, `cartao_credito`, `cartao_debito`, `transferencia`, `outro`), `recorded_by`, `recorded_at`. Recorded by hand only on staff orders (origin `admin`; a store page order is refused by RLS from 0043, ADR 0048), and never deleted: a wrong one is voided (`voided_at`, `voided_by`, `void_reason`), and a voided payment does not count. An Asaas payment (0029) carries `charge_attempt_id`, its `card_cost_cents` (never counted towards the order) and `refunded_cents`, and is recorded by the system (`recorded_by` null). `tenant_isolation` plus `client_read` |
| `order_messages` | Yes, staff-only | Every `wa.me` link made for the order: `kind` (tracking_link, created, date_changed, changed, shipped), the customer's phone, the text, the `https://wa.me/` url, who and when. The text never holds a tracking link (ADR 0030, Amendments). Not audited. `staff_only`, no client policy |
| `supplier_orders`, `purchase_lines` | Yes | A line points to one order item, or to a restock (`order_item_id` null); expected and promised dates; status. A pedido de compra may carry a `carrier` and `tracking_code` typed by staff (staff-only; it never fills the forecast and never reaches a client; ADR 0038) |
| `receipts`, `receipt_photos` | Yes | `ok` / `defective` per line; item photo and invoice photo |
| `production_jobs`, `production_stages` | Yes | One job per in-house item, written on its first write (the queue is read from orders); the store's ordered stage list. The weekly capacity is `tenant_settings.weekly_capacity`, in units, because orders read it and never depend on production (ADR 0032) |
| `templates` | No | Global niche presets: categories, attributes, default sourcing per category, sample kits, wording, suggested status workflow; read-only to tenants |
| `storefronts` | Yes | One row per store: palette colour, logo and cover photo keys, sections on/off in `jsonb` (Kits prontos, Monte o seu, Acompanhar pedido), the "Filtro da página" field, store information in `jsonb` (the PIX key and receiver columns are dropped by 0044, ADR 0048), the page style `presentation_key` (null = Padrão, no SQL allow-list) and the hero (`hero_title`, `hero_text`, `hero_cta`, `cover_focal_x`/`cover_focal_y`, all nullable; ADR 0036), `published_at`, `version`; the template is `tenants.niche`. Read by the store page; written by staff; `client_read` for Minhas encomendas (ADR 0033, which drops `storefront_sections`) |
| `shipping_settings` | Yes, system_or_staff | One row per store, made on the first save: the Endereço de envio (`origin_*`, all or nothing, the document owner-visible only) and `declare_value`. Fenced from the store page; it gets the CEP and the switch through `store_shipping_source()` (ADR 0038) |
| `shipping_connections` | Yes, system_or_staff | The Melhor Envio link, one per store, deleted on disconnect: `state` (`connected` / `needs_reconnect`), the access and refresh tokens as `*_ciphertext` + `token_key_id` (AES-256-GCM, `adapter/secretbox`), their expiry, account name and email (owner only), who connected and when. Owner only in the app layer. Audited without tokens or key id (ADR 0038) |
| `shipping_rules` | Yes | The Tabela de frete: label, `region` (`all` / `states` / `cep_ranges`), price, days, optional "Grátis acima de"; replaced whole on save. Readable from the store page scope, writable by staff only |
| `shipments`, `shipment_events` | Yes, system_or_staff | A package of an order on its way (`kind` `typed` or `label`, carrier, tracking code, Melhor Envio order id (unique across stores), `label_cost_cents` (owner only), one live label per order and volume) and its tracking events (unique per shipment, kind and time; from the webhook or the poll; applied by the worker). Clients read them only through `client_order_shipments` (ADR 0038) |
| `idempotency_keys` | Yes | `(tenant_id, key)` primary key, a SHA-256 of the user id, method, path and body, the `resource_id` the first call created, `expires_at` (24 hours). Written in the same transaction as the write it guards (ADR 0030); a replay answers the resource as it is now. `tenant_isolation`, not audited |
| `payment_accounts` | Yes, system_or_staff | One per store: the Asaas account and wallet ids, the key as `api_key_ciphertext` + `api_key_key_id` (AES-256-GCM, `adapter/secretbox`), `webhook_token_hash` (SHA-256), `account_ref` (the opaque webhook reference, unique across stores), `state`, `anticipation`, `installment_cost`, `anticipation_payer` (`store` / `client`, 0042, ADR 0048), the terms accepted. Owner only in the app layer. Audited without the key or the hash (ADR 0039). "Desvincular conta do Asaas" deletes the row (staff scope only, a restrictive policy), refused while anything is open; charges, attempts and payments stay, since none points to the account. Creating a Cobrança, an attempt or an order awaiting its checkout payment holds the store's advisory lock (`payment_account_lock_key`) shared, and the unlink holds it exclusively (ADR 0047) |
| `charges`, `charge_attempts` | Yes, system_or_staff | A Cobrança of an order (`kind`, `amount_cents`, `origin`, `expires_at`, `state`) and each Asaas payment made for it (Asaas ids, `method`, `installments`, `card_cost_cents`, `fee_cents` (the Taxa do Encomendo, owner only) and the `fee_basis_points` it was taken at, `anticipation_cents` and `anticipation_source` (`asaas` / `table`; card only, owner only; ADR 0048), the Pix code or invoice URL, `state`, refunds, the `payment_id` it produced). The store page reaches them only through the store functions, by tracking token. Charges audited, attempts not (ADR 0039) |
| `charge_events` | Yes, system_or_staff | The Asaas webhook inbox, unique per store and Asaas event id; the body is dropped once processed. Written only by `asaas_webhook_event` (ADR 0039) |
| `billing_plans` | No | The plan catalogue (ADR 0049): `key` (`basico` / `profissional` / `avancado`), `cycle` (`monthly` / `yearly`), `version`, `price_cents`, `fee_basis_points` (1 to 1000), `rank`, `features` (subset of `ads`, `leads`, `campaigns`). Seeded by migration, read-only to every role; a price change is a new version |
| `subscriptions` | Yes, system_or_staff | One per store (`UNIQUE (tenant_id)`): `state` (`trialing` / `active` / `past_due` / `suspended` / `cancelled`), plan, cycle and version (foreign key to `billing_plans`), `trial_ends_on`, `period_start` and `period_end` (dates), the pending change (`pending_*`, `pending_effective_on`), the pending cancel (`cancel_effective_on`, `cancel_requested_by`, `cancel_requested_at`, all or none), `grace_ends_on` (a date), `suspended_at`, `asaas_customer_id` (unique) and `asaas_subscription_id`, the Dados de cobrança (`billing_name`, `billing_email`, `billing_document_masked`; never the whole document), the terms accepted, `next_action_at`, `version`. Staff update limited columns, under `subscriptions_staff_guard`; its trigger `billing_sync_tenant` writes `tenants.fee_basis_points` and `status`. Audited (ADR 0049) |
| `billing_invoices` | Yes, system_or_staff | `kind` (`first` / `renewal` / `proration` / `reactivation`), the plan snapshot, the period, `amount_cents`, `due_date`, `state` (`open` / `paid` / `void`), `paid_at`, `void_reason`; unique per subscription, kind and period start. Staff insert only open `proration` and `reactivation` invoices; updates are the system's. Audited (ADR 0049) |
| `billing_payments` | Yes, system_or_staff | One Asaas payment for an invoice: `source` (`subscription` / `one_off` / `installments`), the Asaas payment, installment and subscription ids (unique), `installments`, `surcharge_cents` (the Dono's "Acréscimo do cartão" on 12x, never counted towards the invoice), `invoice_url`, `state`, `method`, `confirmed_at`. Staff and system insert; updates are the system's (ADR 0049) |
| `billing_events`, `billing_notices` | Yes, system_or_staff | The parent account's webhook inbox (unique Asaas event id; body dropped once processed; written only by `asaas_billing_event`) and the e-mails already sent (unique per store, kind and date). System only (ADR 0049) |
| `audit_log`, `outbox_events` | Yes | Written by triggers or in the same transaction; append-only for `encomendo_app`, which never reads the outbox. `audit_log` is read by staff only (a scope with a tenant and no user reads nothing, 0010); `item_costs`, `suppliers`, `supplier_items`, `order_item_sourcing` and `order_messages` stay out of the audit because every role reads it and costs and phones are staff-only |

**Conventions:** UUIDv7 primary keys generated in Go. The exception is rows written by a trigger or an adapter rather than built as aggregates (`audit_log`, `outbox_events`): `bigint` identity, which gives insert order, not commit order, so never read it as a cursor. Every tenant table has `tenant_id uuid not null references tenants`, an index starting with `tenant_id`, `created_at`, `updated_at`. Money = `bigint` cents + `char(3)` currency. Composite foreign keys `(tenant_id, id)` so a row can never reference another tenant's row.

---

## 8. Clients

### 8.1 Web (`web/`)

```text
web/
├── pnpm-workspace.yaml
├── packages/
│   ├── api/                    http.ts (fetch wrapper: base URL, JSON, problem+json → ApiError, 401 → refresh once),
│   │                           auth.ts, catalog.ts, suppliers.ts, purchasing.ts, orders.ts, customers.ts,
│   │                           inventory.ts, production.ts, portal.ts, workflows.ts, store.ts,
│   │                           types/ (generated from docs/api/openapi.yaml with openapi-typescript)
│   └── ui/                     Repair Shop design tokens, status badges (icon + word), BaseButton, BaseInput,
│                               DataTable, Modal, Toast …
└── apps/
    ├── admin/src/              main.ts, App.vue, router/ (meta: requiresAuth, permission), stores/session.ts,
    │                           composables/ (usePermission, usePagination, useForm), layouts/,
    │                           features/{auth,hoje,pedidos,compras,producao,estoque,catalogo,clientes,
    │                                     financeiro,members,portal,settings}/{views,components,store.ts}
    └── store/src/              main.ts (tenant from the Host subdomain), one layout per style,
                                sections/{KitsProntos,MonteOSeu,AcompanharPedido},
                                features/{kits,monte-o-seu,checkout,tracking,login,minhas-encomendas}
```

- Admin menu: Hoje · Pedidos · Compras · Produção · Estoque · Catálogo · Clientes · Financeiro. Produção and Estoque appear only when the tenant turns them on. Fornecedores is a tab inside Compras; Kits is a tab inside Catálogo. The status workflow is chosen in settings, with a preview of its steps.
- Inside a feature: view → Pinia store → `packages/api`. Components never call `fetch`; views hold no business logic.
- Access token in memory only; refresh cookie is httpOnly. On load, call `/auth/refresh`. The session ends only when `/auth/refresh` answers 400, 401 or 403, as on Android (ADR 0012).
- `usePermission('order:write')` only hides UI.
- Status badges show the label from the order's workflow; their color comes from the phase, never from the label (`draft`, `awaiting_deposit`, `confirmed` → A comprar / Planejado; `sourcing` → Aguardando fornecedor / Em produção; `assembling` → Em montagem; `ready` → Pronto; `shipped` → Pronto's colour with a truck icon (ADR 0041); `handed_over` → Entregue; `cancelled` → neutral). Alerts sit on top with their own icon and word. An order awaiting its checkout payment (ADR 0046) shows "Aguardando pagamento" in place of its status badge, as a cancelled order shows "Cancelado": a word for the order's payment term, never a status label.
- The store page is mobile-first and light (client phone sizes: 16–17 px body, 48 px controls). Login is optional and never blocks ordering or tracking; `Minhas encomendas` is reachable from every store page and at `conta.encomendo.com.br`, served by the same app.
- Tests: Vitest + Vue Test Utils, MSW for API mocks, Playwright for main flows against docker compose.

### 8.2 Android — Capacitor shell (`web/apps/android`)

Since ADR 0029, the Android management app is a Capacitor project that opens the hosted web admin.
- Release builds open `https://admin.encomendo.com.br`; debug builds open the local stack through `adb reverse`.
- The app id is `br.com.encomendo.app`.
- Distribution is private (signed APKs) first, with the Play Store later.
- The page is same-origin with the API, so auth, the refresh cookie and the `/auth` origin checks work as in a browser.
- Native code is limited to the shell: navigation limited to the admin host, external links (`wa.me`, store pages) opened outside the app, the back button, the status bar, and a release signing config read from outside the repository.
- No offline use in v1.

### 8.2a Frozen — the native Kotlin Multiplatform app (`mobile/`)

Kept as built in milestones 2 and 3. It gets no new features and is removed once the shell reaches the Play Store (ADR 0029).

One Kotlin Multiplatform app, **Android only in v1** (iOS postponed), with **every feature of the web admin app**: the full management side for owners, admins and staff, also used in the workshop (larger targets: 18 px body, 56 px targets, 64 px primary action). Clients never use it. Domain, data, networking, ViewModels and Compose Multiplatform UI live in `shared/` so an iOS shell can be added later without a rewrite; `androidApp` is a thin shell. Keep platform code behind `expect`/`actual` as if iOS existed, but do not add iOS targets, code or CI until it is scheduled.

**Libraries:** Ktor client (OkHttp engine) + kotlinx.serialization; Room 3 (`androidx.room3`, the multiplatform Room) with `BundledSQLiteDriver`; DataStore; Koin; AndroidX Lifecycle ViewModel and Navigation Compose (multiplatform builds); Coil 3; kotlinx-datetime. **Do not use** Hilt or Retrofit (Android-only).

```text
mobile/
├── settings.gradle.kts, build.gradle.kts, gradle/libs.versions.toml
├── build-logic/                    convention plugins, once module setup duplication justifies them (ADR 0005)
├── shared/                         KMP target: androidTarget (iosArm64, iosSimulatorArm64 later)
│   ├── core/
│   │   ├── domain/                 commonMain only: models, repository interfaces, use cases, Permission
│   │   ├── network/                Ktor client, kotlinx.serialization DTOs, Auth bearer plugin with refresh,
│   │   │                           ApiError mapping (problem+json)
│   │   ├── database/               Room KMP: entities, DAOs, migrations (offline cache)
│   │   ├── data/                   repository implementations, mappers, offline write queue
│   │   ├── security/               TokenStore expect/actual: Keystore + DataStore (Android)
│   │   ├── platform/               expect/actual: camera + photo picker, share sheet, open links (wa.me),
│   │   │                           background retry
│   │   ├── ui/                     Repair Shop theme, status badges (label from workflow, color from phase),
│   │   │                           shared composables, UiState helpers, PermissionGate
│   │   ├── navigation/             RootNavHost, BackofficeNavGraph
│   │   ├── di/                     Koin modules: networkModule, databaseModule, dataModule, platformModule
│   │   └── testing/                fakes of every repository, test dispatchers, builders
│   └── feature/                    each feature: XScreen.kt, XViewModel.kt, XUiState.kt, di/XModule.kt
│       ├── auth/                   Login, SignUp, TenantPicker, ForgotPassword
│       ├── hoje/                   summary cards, orders by delivery date, "Precisa de você" alerts, today's purchases
│       ├── pedidos/                OrderList (by workflow status), OrderDetail (item × deadline timeline, delay banner,
│       │                           ways to fix, payments, change date + warn client)
│       ├── compras/                by supplier, send via wa.me, promised dates, Fornecedores tab,
│       │                           ReceiveItems (checklist, item + invoice photos, Tudo certo / Com defeito)
│       ├── producao/               production board, stages, weekly capacity
│       ├── estoque/                StockList, AdjustStockSheet, movements, low-stock alerts
│       ├── catalogo/               items (sourcing, supplier, lead time, cost, price, margin, "No portal"), kits
│       ├── clientes/               CustomerList, CustomerDetail
│       ├── financeiro/             deposits, balances, margins (owner)
│       ├── members/                invite, change role
│       ├── portal/                 PortalBuilder: template, logo, brand color, cover photo, sections,
│       │                           live preview (WebView of the store page preview URL)
│       └── settings/               tenant settings, status workflow, stock/production on/off, defaults, WhatsApp number
└── androidApp/                     MainActivity, EncomendoApplication (startKoin), WorkManager retry
```

**Mobile rules:**

- Layers: Screen (Compose Multiplatform) → ViewModel exposing `StateFlow<UiState>` → use case in `core:domain` → repository interface → implementation in `core:data` (uses `core:network` and `core:database`).
- Code goes in `commonMain` unless it touches a platform API; then use `expect` in `commonMain` with a small `actual` implementation in `androidMain`, behind an interface.
- After login the app opens the management graph, filtered by permissions, or the store picker when the session has no store.
- Auth bearer plugin refreshes once on 401. The session ends only when `/auth/refresh` answers 400, 401 or 403; offline, 429 and 5xx keep it (ADR 0012).
- A request made for one store never runs in another: retries keep their scope, and a token goes out only to screens of its scope, so bearer calls run in ViewModel scopes (ADR 0018).
- Errors: `core:network` maps problem+json to `ApiError`; `core:data` maps that by its code to `Failure` (`core:domain`), the one error type repositories throw and ViewModels catch.
- Offline: recent orders, the receiving checklist and the production board are cached in Room; writes made offline (including receiving photos) queue and retry with WorkManager and an `Idempotency-Key`.
- ViewModels obtained with `koinViewModel()`.
- Tests: kotlin.test, Turbine and coroutines-test in `commonTest` with fakes from `core:testing`; Ktor `MockEngine` for `core:network`; in-memory Room tests; Compose Multiplatform UI tests for order and receiving screens. Shared tests run on the JVM and Android.

### 8.3 Templates are data, the store page has one layout per style

A template is a niche preset stored as data: categories, item attributes ("Serve em"), default sourcing per category, sample kits, wording (e.g. Peças → Módulos, Montagem → Instalação) and a suggested status workflow. It is configuration, not separate code.

A store page is saved as template id + page style key + branding (logo, brand color, cover photo with its hero text, button and focal point) + sections on/off in `jsonb`. There is **one controlled layout per style, one shared commerce implementation** (ADR 0036): styles come from a code-owned registry scoped by the template's niche, no key means "Padrão" (the legacy layout), and an unknown or retired key reads as Padrão. Status colors stay fixed. Since ADR 0037 the owner also sets the page's appearance as validated data, never as CSS: a theme of thirteen role colours that must pass WCAG AA (checked in Go and in the editor), the header (brand, up to three links to a section, the cart), the hero's button words and legibility, a strip of up to four items, the price display of the cards and the footer; each is a `jsonb` object or column on `storefronts`, absent means today's page, and the page drops any link whose section is off. Only the Vue store app renders it; the mobile portal builder previews it in a WebView.

### 8.4 Parity map

Since ADR 0029, Android runs the same web admin screens inside the shell, at phone size. The frozen native app's modules are listed for history.

| Feature | Web (Vue), also in the Android shell | Frozen native module (shared/) | Who uses it |
| --- | --- | --- | --- |
| Hoje | `admin/features/hoje` | `feature/hoje` | owner, admin, staff |
| Pedidos | `admin/features/pedidos` | `feature/pedidos` | owner, admin, staff |
| Compras, fornecedores, receiving | `admin/features/compras` | `feature/compras` | owner, admin; staff receives |
| Produção | `admin/features/producao` | `feature/producao` | owner, admin, staff |
| Estoque | `admin/features/estoque` | `feature/estoque` | owner, admin; staff read-only |
| Catálogo and kits | `admin/features/catalogo` | `feature/catalogo` | owner, admin |
| Clientes | `admin/features/clientes` | `feature/clientes` | owner, admin |
| Financeiro | `admin/features/financeiro` | `feature/financeiro` | owner |
| Members and roles | `admin/features/members` | `feature/members` | owner, admin |
| Portal builder | `admin/features/portal` | `feature/portal` | owner, admin |
| Tenant settings, status workflow | `admin/features/settings` | `feature/settings` | owner |
| Store page: Kits prontos, Monte o seu, checkout, tracking | `store/features/*` | — (web only, in the client's browser) | clients, login optional |
| Minhas encomendas (orders from every store) | `store/features/minhas-encomendas` | — (web only) | logged-in clients |

---

## 9. Testing strategy

Coverage gate: **≥ 90% on `internal/domain` + `internal/app`, ≥ 80% overall** for the backend.

| Level | What it proves | Tools | Where |
| --- | --- | --- | --- |
| Domain unit | Invariants, money math, kit swap pricing, deadline formula and alerts, item transitions, `workflow` validation, and every allowed/forbidden move and phase guard for **every preset workflow** | `testing`, table-driven, native fuzzing (slugs, money parsing) | `internal/domain/**` |
| Use case | Authorization, orchestration, events, cache invalidation, purchases released only after deposit unless the setting allows, new orders take the store's current workflow and keep it after the store changes | Hand-written fakes, fixed clock, fixed ID generator | `internal/app/**/service_test.go` |
| Port contract | Fakes behave like real adapters | One suite per port, run against fake and real adapter | `test/contract/` |
| Repository integration | GORM queries and model mappers correct; locking; constraint errors → domain errors | testcontainers-go, Postgres, migrations applied | `test/integration/postgres/` |
| RLS | No tenant can read/insert/update/delete another tenant's rows; a client account reads only its own linked orders, across tenants, and writes nothing | Two seeded tenants and two client accounts, queries as `encomendo_app` | `test/integration/rls/` |
| Cache | Tenant prefix, TTL, invalidation, Redis-down fallback | testcontainers-go, Redis | `test/integration/redis/` |
| HTTP | Routing, status codes, problem+json, DTO validation, auth middleware, subdomain resolution | `httptest` + fake use cases | `internal/adapter/http/**` |
| Client visibility | Store page and tracking responses never contain suppliers, costs, margins or `at_risk`; supplier messages never contain client name or phone | `httptest` + real services with fakes | `internal/adapter/http/**`, `internal/domain/purchasing` |
| Auth security | Expired, wrong `aud`, `alg: none`, unknown `kid`, refresh reuse; client token on admin routes and staff token on `/me`; login code expiry and attempt limit; Google token with wrong audience; tracking token guessing and cross-tenant lookup | `httptest` + real auth adapter | `internal/adapter/auth/` |
| API e2e | Sign up → tenant → choose status workflow → items and kit → order placed on the store page → deposit → purchases → receive → assemble → delivery or pickup | Go client against docker compose | `test/e2e/` |
| Web | Components, stores, API client, flows (admin and store page) | Vitest, Vue Test Utils, MSW, Playwright | `web/**` |
| Mobile (KMP, Android) | ViewModels, use cases, repositories, screens | kotlin.test + Turbine in commonTest, Ktor MockEngine, fakes, Compose UI tests; JVM + Android | `mobile/**` |

Rules:

- Go tests run with `-race -shuffle=on -count=1`; no test depends on another's order or data.
- Every fake passes the same contract suite as its real adapter.
- The RLS suite checks five cases per tenant table: select, insert with another tenant's id, update, delete, and no tenant set (expects zero rows). Tables with a client policy also check: another client's orders (zero rows) and any write as a client (rejected).
- Nightly mutation testing on `internal/domain`.

---

## 10. GitHub CI

| Workflow | Trigger | Jobs |
| --- | --- | --- |
| `backend.yml` | `backend/**` PR + push to main | lint (gofmt, go vet, golangci-lint) → unit (domain, app, http, `-race`) → integration (testcontainers: repos, RLS, cache) → migrations (up/down/up) → coverage gate → docker build; e2e on PRs to main + nightly |
| `web.yml` | `web/**` | `pnpm install --frozen-lockfile` → eslint + `vue-tsc --noEmit` → Vitest + coverage → build both apps → Playwright against docker compose |
| `mobile.yml` | `mobile/**` | Ubuntu: JDK 21 → detekt + ktlint → shared tests on JVM → Android lint → `assembleDebug` (APK artifact) |
| `security.yml` | Every PR + weekly | govulncheck, gitleaks (no CodeQL or dependency review: ADR 0008) |
| `release.yml` | Tag `v*` | Build + push images to GHCR, run migrations job, signed release APK on the GitHub release |

- Cache Go modules, pnpm store and Gradle with `actions/setup-*` built-in caching.
- Dependabot weekly for Go modules, npm, Gradle and GitHub Actions.
- Signing keys and registry tokens live in GitHub environment secrets, available only to `release.yml`.
- All workflows are required checks on `main`.

---

## 11. Build order

Build security and tenancy first. Each milestone ends with all tests green in CI and every management screen working at desktop and phone sizes (ADR 0029).

1. **Skeleton** — monorepo, docker compose, `platform/config` + logger, `/healthz`, goose runner, GORM setup, five CI workflows with jobs passing, KMP shell (shared, androidApp) with Koin, Room KMP and the management navigation graph.
2. **Identity and tenancy** — users, tenants, memberships, tenant settings, JWT + refresh rotation, RBAC map, `TxManager` with tenant setting, RLS policies + RLS test suite. Login, sign-up and tenant picker on web and mobile.
3. **Catalog and suppliers** — items with sourcing mode, attributes, kits and swaps, suppliers with lead times and costs, photos, Redis cache for store page reads. Catálogo screens on web and mobile.
4. **Customers, orders and deadlines** — status workflows (phases, presets, validation, choice in settings), order aggregate with phase guards, item state machines, deposit and balance, deadline calculation and alerts, tracking tokens, outbox. Hoje, Pedidos, Clientes, Financeiro and the workflow setting on web and mobile.
5. **Purchasing and receiving** — purchase lines after deposit, supplier orders through `wa.me`, promised dates, receiving checklist with photos. Compras screens on web and mobile, including photo capture.
6. **Inventory and production** — stock reservations and low-stock alerts, production board and weekly capacity, worker for outbox and the daily deadline check. Estoque and Produção on web and mobile.
7. **Store page** — niche templates as data, portal builder, store page on `{slug}.encomendo.com.br` (wildcard DNS and TLS) with Kits prontos, Monte o seu (live price, deposit and date), checkout and tracking (steps from the order's workflow); optional client accounts (email code, Google) and Minhas encomendas across stores.
8. **Hardening** — rate limits, audit log views, full e2e suites on all clients, load test of store page reads, backup and restore drill.

---

## 12. How to work

- Start with **milestone 1** unless told otherwise. Before writing code, list the files you will create for the milestone, then implement them.
- Work in small, reviewable commits/PRs, one bounded context or concern at a time. Each PR includes its tests and passes all CI checks.
- Write tests first for domain rules and use cases.
- Keep `docs/api/openapi.yaml` in sync with every endpoint you add or change.
- Record any architecture decision not covered here as an ADR in `docs/adr/`.
- Do not add dependencies beyond those named here without a short justification in the PR description.
- Never weaken a rule in section 2 to make something easier; if a rule blocks you, stop and explain the trade-off.

### Open questions (do not decide silently — ask)

All four below were answered on 2026-11-26 in ADR 0023: payments recorded by hand, a Vite SPA with server-set meta tags, subdomains only, and preset workflows only. They stay listed for history.

- Payments: record deposits and balances manually first, or integrate PIX from milestone 4? *Revisited on 2026-12-02 by ADR 0039: online payments through Asaas subaccounts with the Taxa do Encomendo, and an optional sinal (milestone 10). Revisited again on 2026-12-05 by ADR 0048: Asaas is the only way a client pays through Encomendo, the PIX key is removed, store page orders are paid only through Asaas, the Taxa do Encomendo is the store's rate (1% by default), and recording by hand stays only for orders the team makes.*
- Store page SEO: is a Vite SPA enough, or does the store page need server rendering?
- Custom domains per tenant (`loja.cliente.com.br`) in v1, or only `{slug}.encomendo.com.br`?
- Status workflows: presets only in v1, or may a store later rename statuses or build its own list? Confirm the preset wording with real shops.
- Plans and billing: does a store have a plan, with limits and a price, and what happens when it is not paid? No product document defines plans yet, so `domain/tenancy` has none (decided 2026-11-26; milestone 2 left it out). A suspension (ADR 0022) is per store today; whether it should also stop the person is decided with billing. *Answered on 2026-12-05 by ADR 0049: three plans (Básico, Profissional, Avançado), monthly or yearly, each with a price and a rate per sale; Básico has no Anúncios, Interessados or Campanhas; paid through an Asaas subscription on Encomendo's own account, in a new `billing` context; a 14-day Profissional trial per store, falling to Básico mensal when nothing is chosen; 7 days of grace, then the store is `unpaid` (the Dono can still pay, the page takes no orders, the data is kept); the Dono may cancel, effective at the end of the paid period. A suspension for billing stops the store, not the person. Off in production until `BILLING_ENABLED` is turned on.*
