# Encomendo — Build Plan and Progress

Tracks how much of the system is built, milestone by milestone. The milestones and their order come from `docs/architecture.md` section 11; the scope of each item comes from sections 4, 7 and 8 of the same document. This file records **status only**. If it disagrees with the architecture or the product docs, those win.

**Last audited:** 2026-11-28, at the close of milestone 5. Run locally: backend unit, contract and integration tests (Postgres, RLS, Redis, Silo) pass, with golangci-lint v2.15.0 at 0 issues; the backend API e2e suite passes against `docker compose up postgres redis api`, the purchasing path from the deposit to Montagem included; web lint, typecheck and unit tests pass (admin 939); the Playwright suite passes twice in a row against the real stack at desktop and phone size (12 passed, the 13 mock-only tests skipped). CI is green on every milestone 5 PR (#89 to #97). **Not run:** the Android shell walkthrough, which waits for a physical phone over `adb` (KVM is blocked in the WSL VM).

## How to keep this file honest

- Tick a box (`[x]`) only when the work is merged, its tests exist at every level the change touches, and `make lint test` passes (plus `make test-integration` when adapters changed). That is the Definition of Done in `CLAUDE.md`.
- A management feature is done only when **both** the web admin screen and the Android screen work against the same endpoints. Track them as separate boxes and tick the feature only when both are ticked.
- Mark partial work in words next to the unticked box (`(partial: …)`). Never tick a half-done item.
- Update the summary table in the same PR that ticks boxes. Counts are plain boxes: `grep -c '\[x\]'` per section.
- A new decision that the architecture does not cover gets an ADR in `docs/adr/` and a line under "Decisions log" at the bottom.

Legend: `[x]` done · `[ ]` not done · **Blocked** means waiting on an open question.

---

## Summary

| # | Milestone | Done | Total | State |
| --- | --- | --- | --- | --- |
| 1 | Skeleton | 22 | 24 | Almost done: a verified green CI run and the worker shell remain |
| 2 | Identity and tenancy | 26 | 26 | Done: everything is built and checked against the real stack on web and Android, suspended stores included (#47) |
| 3 | Catalog and suppliers | 13 | 14 | Almost done: backend, web and the native Android screens are merged (PRs #52 to #72); the last box is checked in the Android shell in milestone 3.5 (ADR 0029) |
| 3.5 | Android shell | 4 | 6 | In progress: ADR 0029 accepted, every existing admin screen at phone size, and the Capacitor shell built; the release-build check and the device walkthrough remain |
| 4 | Customers, orders and deadlines | 17 | 17 | Done: the backend is built and served (#77 to #82, #84, #85), every web screen is built (#83, #86), and the order flow runs against the real stack at desktop and phone size; only the Android shell walkthrough is pending, on a physical phone |
| 5 | Purchasing and receiving | 8 | 9 | Almost done: built and served (#89 to #97 and the close), checked on the real stack at desktop and phone size; only the camera through the Android shell waits for the device walkthrough |
| 6 | Inventory and production | 7 | 9 | Almost done: built, served and merged (#99 to #111), checked on the real stack at desktop and phone size; the two boxes left wait for the Android shell walkthrough (`docs/plans/m6-inventory-production.md`, ADR 0032) |
| 7 | Store page | 11 | 13 | Almost done: built, served and checked on the real stack at desktop and phone size (#112–#127); the Android shell walkthrough of the builder and the production wildcard certificate (the user's Cloudflare token, DNS and workflow approval) remain |
| 8 | Hardening | 7 | 15 | Planned: `docs/plans/m8-hardening.md` (steps 8.1–8.25, ADR 0034), with milestone 7's leftovers folded in |
| 10 | Online payments | 11 | 12 | Built and checked on the real stack against the fake Asaas at desktop and phone size (`docs/plans/m10-online-payments.md`, ADR 0039), behind `ASAAS_ENABLED`; only the sandbox step (10.12) remains, waiting for the user's Asaas sandbox key |
| 11 | Shipping | 10 | 12 | Built and checked on the real stack against the dev Melhor Envio fake at desktop and phone size (`docs/plans/m11-shipping.md`, ADR 0038); the sandbox run and the Android shell walkthrough of "Conectar Melhor Envio" remain |
|   | **All milestones** | **136** | **157** | **about 87%** (86.6%) |

Percentages count checkboxes, and milestones differ a lot in size (milestone 4 is the heart of the product), so read them as a rough guide, not a schedule.

### What exists today

- **Backend:** config, slog logger, HTTP server with the middleware chain (request ID, logging, recover, security headers, rate limits, authn), RFC 9457 problem responses, `/healthz` and `/readyz`, GORM with the pgx driver, Redis client and cache, goose migrations `0001`–`0015`, and the bounded contexts built so far:
  - `domain/shared`, `identity` and `tenancy` (milestones 1–2; the default status workflow is a reference in tenant settings until the workflow context lands in milestone 4), served through `/auth/*`, tenants, settings and members;
  - milestone 4: `domain/workflow` (phases, the four presets), `domain/schedule` (civil dates, delivery date, arrival limit, alerts), `domain/customer` and `domain/order` (kit lines, item lifecycles, payments by hand with voids, `Advance` with phase guards, promise against forecast dates, cancel, tracking token); `app/workflow`, `app/customer`, `app/order` and `app/schedule`; the order, customer, workflow, idempotency and outbox repositories, with the staff-only and client-read RLS tiers; `Idempotency-Key` in Postgres; and the HTTP operations for orders, payments, customers, status workflows, Hoje and Financeiro, with the `wa.me` links the API builds (nothing is sent). The tracking route and the client area are milestone 7.
  - milestone 3: `domain/catalog` (items, sourcing mode, categories, "Serve em" fields, customization options, kits, kit swap, photos), `domain/supplier` (suppliers, supplier items with lead time, cost and a backup) and `domain/schedule` days; `app/catalog` and `app/supplier` with fakes and owner-only cost views; Postgres repositories with staff-only RLS for internal tables; a Redis-backed cache with tenant-prefixed keys; `adapter/storage`, the S3-compatible photo store with signed uploads staged under `uploads/` (R2 in production, Silo in development and CI); and the catalog and supplier HTTP operations.
- **Web:** pnpm workspace with `admin` and `store` apps, `packages/api` (fetch wrapper, generated types, auth, tenancy, members, catalog, suppliers and the photo upload) and `packages/ui`. Admin has login, sign-up, the store picker, Hoje, Pedidos (list, Novo pedido, the order screen with its timeline), Clientes, Financeiro, Configurações (the status list choice), Equipe and Catálogo (Itens with categories and fields, Kits with swappable items, photos, "No portal"; Custo and Margem only for the owner). Playwright runs the admin, Catálogo and Pedidos flows against the real stack, at desktop and phone size. The store app resolves the tenant from the subdomain and renders a shell.
- **Mobile:** KMP shell with the milestone 2 session, auth and Equipe screens, plus `feature/catalogo`: the Itens list and form, the Kits list and editor, and photo upload and thumbnails (Coil with a bearer-less client). `core:data` caches recent catalog reads in Room per store, keeps costs apart by role, and Sair clears it (ADR 0026). The Fornecedores data layer is built; its screens come with Compras.
- **Delivery:** `docker compose` stack (postgres, redis, migrate, api, web, Mailpit and Silo for photos), API and web Dockerfiles, five GitHub workflows, Dependabot, PR template, ADRs 0001–0030, an OpenAPI file covering the health endpoints, milestone 2, the milestone 3 catalog and supplier API and the milestone 4 order API (all served). `scripts/android-emulator-docker.sh` runs the Android walkthroughs in Docker.

---

## Milestone 1 — Skeleton

Goal: the monorepo builds, runs and is checked by CI before any business code lands.

### Backend

- [x] Go module, `.golangci.yml`, `backend/Makefile`
- [x] `platform/config`: environment config with tests
- [x] `platform/logger`: slog JSON logger with tests
- [x] HTTP server with timeouts and graceful shutdown (`adapter/http/server.go`)
- [x] Middleware: chain, request ID, logging, recover, security headers (with tests)
- [x] `respond`: JSON decode with size limit, `problem+json` errors (with tests)
- [x] `/healthz` and `/readyz` handlers with tests
- [x] `adapter/postgres`: GORM + pgx open, slog logger adapter (with tests)
- [x] `adapter/redis`: client and ping (with tests)
- [x] `cmd/migrate`: goose runner (`up`, `down`, `reset`, `status`)
- [x] Migration `0001_roles_and_extensions.sql`
- [x] Migration integration test: roles and up → reset → up (`test/integration/postgres`)
- [x] `cmd/api/main.go` composition root
- [x] `backend/go.sum` committed
- [ ] `cmd/worker` shell (entry point only; the outbox relay and deadline check come in milestone 6)

### Web

- [x] pnpm workspace, `admin` and `store` apps, shared tsconfig and eslint config
- [x] `packages/api`: fetch wrapper (problem+json → `ApiError`), health call, types generated from OpenAPI (with tests)
- [x] `packages/ui`: Repair Shop tokens, `BaseButton`, `StatusBadge` (icon + word, colour from phase) (with tests)
- [x] Admin shell: router, dashboard layout, Hoje placeholder (with tests); Playwright smoke test

### Mobile

- [x] KMP shell: `androidApp`, `shared:core:{domain,ui,database,navigation,di}`, `shared:feature:hoje`
- [x] Koin modules, Room 3 database, management navigation graph, Hoje placeholder

### Delivery

- [x] `deploy/` compose stack (postgres, redis, migrate, api, web) and Dockerfiles
- [x] Five workflows: `backend.yml`, `web.yml`, `mobile.yml`, `security.yml`, `release.yml`; Dependabot; PR template
- [ ] All five workflows green on `main` (not yet observed; no CI run recorded)

---

## Milestone 2 — Identity and tenancy

Goal: a business owner can sign up, own a tenant, invite staff and log in on web and Android, with RLS proven by tests.

### Backend

- [x] `domain/shared`: typed IDs (UUIDv7), `Money`, `Page`, `Principal`, `Role`
- [x] `domain/identity` (user, client account, email, password policy, password reset code, role, permission) and `domain/tenancy` (tenant, membership, invitation, settings), with tests (the tenant plan moved to billing, an open question in `docs/architecture.md` section 12: no product document defines plans; decided by the user on 2026-11-26)
- [x] `app/shared`: `TxManager` and `Scope`, `Cache`, `Clock`, `IDGenerator`, `EventPublisher`, `authz.Require`; fakes and their contract suites (ADR 0009)
- [x] `app/identity` and `app/tenancy` services with fakes: Register, Login, Refresh, Logout, SwitchTenant, password reset, accept invitation, CreateTenant, InviteMember, RevokeInvitation, ChangeRole, RemoveMember, UpdateSettings
- [x] `adapter/auth`: EdDSA JWT with `kid` rotation, opaque refresh tokens with rotation and reuse detection, Argon2id (ADR 0019; rotation and reuse detection live in `app/identity`, run here on the real tokens)
- [x] Migrations `0002_identity` (with `password_reset_codes`), `0003_workflows` (ADR 0006), `0004_tenancy` (with `invitations`, ADR 0011), `0005_rls_helpers`, `0006_platform`, `0007_rls_policies` (numbered as they land, ADR 0014)
- [x] `adapter/postgres`: `TxManager` that sets `app.tenant_id`, `errors.go` mapping, identity and tenancy repositories (`TxManager` with all three settings and savepoints, `errors.go`, the outbox publisher, and the identity and tenancy repositories on GORM models, all passing their port contracts; the locks of ADR 0013 tested with overlapping requests)
- [x] HTTP: `authn` middleware, cross-origin refusal on `/auth` (no CORS, ADR 0010), rate limits, auth, tenancy and members handlers, new problem codes; signing keys from config, with the development key refused outside `development` and `test` (ADR 0019) (plan steps 2.1 to 2.6: the middleware, the rate limits of ADR 0021, the eighteen handlers checked against `openapi.yaml`, the suspended-store check of ADR 0022, and the configuration that refuses every local-only setting outside development)
- [x] `adapter/notify/smtp.go` for invitations and password reset codes; Mailpit in the dev stack (ADR 0011) (Mailpit in the base stack at `MAILPIT_PORT`; `SMTP_REQUIRE_TLS=false` and an `http` admin origin are refused outside development)
- [x] OpenAPI: `/auth/*`, tenancy and members endpoints (ADRs 0010, 0011)
- [x] RLS test suite (five cases per tenant table) and auth security tests (expired, wrong `aud`, `alg: none`, unknown `kid`, refresh reuse) (the RLS suite with the user-scope policies of ADR 0010; the auth tests in `adapter/auth`, with forged and tampered tokens and fuzzing)
- [x] Contract suites for the identity and tenancy ports, run against fakes and real adapters (the fakes, the Postgres repositories, the inproc ports, the argon2id hasher, the secret generator and the token issuer)

### Web

- [x] `packages/api` auth client with refresh once on 401; session store (token in memory, refresh from cookie)
- [x] Login, sign-up, tenant picker, forgot password, accept invitation, route guards (`requiresAuth`, `permission`), `usePermission`
- [x] Members (`features/members`): list, invite, change role, remove

### Mobile

- [x] Ktor client with bearer-and-refresh plugin and problem+json mapping (`core:network`; `/auth/refresh` is its `TokenRefresher`, in `core:data`)
- [x] `TokenStore` (Keystore + DataStore) and auth graph before the management graph (`core:security`, `RootViewModel`)
- [x] Login, sign-up, tenant picker, forgot password screens, `PermissionGate` (plus logout and creating a store; the gate is fed with the stored session's permissions. Management destinations are filtered by permission, as the web's `meta.permission`, in the menu drawer of ADR 0020: Hoje is open to every role, Equipe needs `members:manage`)
- [x] `feature/members`: list, invite, change role, remove (Equipe in the menu for `members:manage`, ADR 0020)

### Suspended stores (added 2026-11-26, ADR 0022)

- [x] Backend: a suspended store is refused on every tenant-scoped admin route (403 `tenant_suspended`), never selected by login, refresh or switch, and shown in the membership list with `status`
- [x] Web: "Escolha a loja" marks a suspended store "Suspensa", and `tenant_suspended` shows the message and goes back to the picker
- [x] Android: the same

### Done when

- [x] A staff token cannot read another tenant's rows through the API or the database; an expired or tampered token is rejected on every route (`backend/test/e2e`: another store's token reaches nothing through the admin routes; expired, tampered, `alg: none`, unknown-key and wrong-audience tokens are 401 on every protected operation in `openapi.yaml`; the database half is the RLS suite)
- [x] Sign-up → create tenant → log in works on web and Android against the same endpoints (web: `web/e2e/admin.spec.ts` against the real stack, step 2.8; Android: walked on an emulator in Docker against the same stack, step 2.11, with `scripts/android-emulator-docker.sh`)
- [x] Members: invite, change role and remove on web and Android (web: step 2.8; Android: invite, change role and remove walked on the emulator against the real stack, step 2.11)
- [x] Coverage gate (90% domain + app, 80% overall) passes with real code behind it (the CI `coverage` job, on every milestone 2 PR)

---

## Milestone 3 — Catalog and suppliers

Goal: the owner can describe what they sell, where it comes from and what it costs; the store reads it fast.

Plan: `docs/plans/m3-catalog-suppliers.md` (steps 3.1–3.17). Decisions: ADR 0024 and ADR 0025.

### Backend

- [x] `domain/catalog`: item, sourcing mode, category, attribute ("Serve em"), customization option, kit, kit swap (each kit keeps or loses its discount on a swap, both modes tested; ADR 0023) (step 3.3)
- [x] `domain/supplier`: supplier, supplier item (lead time, cost, backup supplier) (#54; `schedule.Days` too)
- [x] `app/catalog` and `app/supplier` services, cached queries, fakes (#61, step 3.6)
- [x] Before the first internal table (suppliers, costs): decide, in an ADR, an RLS tier that keeps internal tables out of scopes with no staff user, such as store page requests. Today a store page scope reads all of its store's rows, and only the queries keep internal data out (security review of `m2-db`) (decided in ADR 0024: staff-only policies and item costs in their own table; built in `0008_catalog` and `0009_suppliers`, step 3.4)
- [x] Migrations for catalog and suppliers, with RLS policies and tests (`0008_catalog`, `0009_suppliers`; the RLS suite's sixth, staff-only case; step 3.4)
- [x] `adapter/postgres` repositories; `adapter/redis` cache (tenant-prefixed keys, `g:` for globals, Redis-down fallback) with integration tests
- [x] `adapter/storage`: S3-compatible photo storage (Cloudflare R2 in production, ADR 0023; signed `PUT` URLs and a confirm step, MinIO in dev and tests, so no local storage, ADR 0024) (step 3.9; Silo, the MinIO fork, replaces MinIO since its images left Docker Hub; ADR 0028)
- [x] HTTP handlers, OpenAPI entries, and the "clients never see costs or suppliers" visibility test (in M3: RLS sixth case, public view types, no cost or margin for non-owners; the store-route part lands with the first store route in M7, ADR 0025)

### Web

- [x] `packages/api`: `catalog.ts`, `suppliers.ts` (#55)
- [x] Catálogo screens: items, sourcing mode, supplier, cost, price, margin, "No portal", photos; Kits tab with swappable items (#59, step 3.13; checked against the real stack by the Playwright flow in `web/e2e/catalogo.spec.ts`, step 3.17)

### Mobile

- [x] `feature/catalogo`: items and kits, with offline cache of recent reads (#64, step 3.16; the emulator walkthrough against the real stack is pending KVM, step 3.17)
- [x] Fornecedores tab data layer (screens ship with Compras in milestone 5) (#57)

### Follow-ups (not milestone boxes)

- Milestone 2's `nullableString` in `adapter/http/handler/dto/tenancy.go` can move to `dto.Optional[string]`, the type the catalog requests use to tell a missing field from a null.

### Done when

- [ ] A catalog item with a supplier and lead time can be created in the web admin and in the Android shell and appears on the other (reworded by ADR 0029; partial: the web side is checked, since a Playwright flow creates an item with a new supplier, a lead time, a cost and a photo against `make stack-up`, and a second flow shows an item created through the API in the web list; the shell walkthrough is step 3.5.5)
- [x] Kit swap price and the Kit Scrambler CB 500X reference case are covered by tests (`domain/catalog`, `domain/schedule`)

---

## Milestone 3.5 — Android shell

Goal: the Android management app is a Capacitor shell that opens the hosted web admin (ADR 0029), and every existing admin screen works at phone size. Plan: `docs/plans/m3_5-android-shell.md`.

- [x] ADR 0029 accepted, and the docs follow it: architecture 8.2 and 8.4, rule 6 in `CLAUDE.md`, `mobile/` frozen, and this plan
- [x] `web/apps/android`: the Capacitor shell, with app id `br.com.encomendo.app`, the hosted admin URL per build, navigation limited to the admin host, external links (`wa.me`, store pages) opened outside the app, the back button, and release signing read from outside the repository (step 3.5.2; hardened after the security review: Capacitor's native HTTP, cookie and WebView plugins replaced by inert stubs, file routes and foreign frames refused, old WebViews refused)
- [x] Phone layouts: login, sign-up, Esqueci a senha, the store picker, the menu, Hoje and Equipe at 390 × 844 (step 3.5.3)
- [x] Phone layouts: Catálogo, covering Itens, Kits, the drawers and dialogs, and photos from the camera or gallery through the shell (step 3.5.4)
- [ ] A signed release APK can be built and installed by following `web/apps/android/README.md`; CI builds the shell (that needs the user's workflow edit)

### Done when

- [ ] Milestone 3's flows run in the shell on a phone or emulator against the local stack, and an item created in the shell appears on the web, and the other way round

---

## Milestone 4 — Customers, orders and deadlines

Goal: the core of the product. An order moves through its store's status list, and the delivery date and delay alerts are always right.

Plan: `docs/plans/m4-customers-orders-deadlines.md` (steps 4.1–4.23). Decisions: ADR 0030.

### Backend

- [x] `domain/workflow`: phases, status workflow, `validate.go`, four launch presets, each with its own test (step 4.2)
- [x] Migration `0003_workflows` with the preset seed (shipped in M2, ADR 0006; step 4.8 loads every seeded preset through `workflow.New` and checks it against `testkit.PresetSpecs`)
- [x] `domain/customer`; customers migration (steps 4.4 and 4.7: `0012_customers`)
- [x] `domain/order`: aggregate, items, item status per sourcing mode, customization snapshot, payments (deposit and balance), `Advance` with phase guards, tracking token, events (steps 4.5 and 4.6)
- [x] `domain/schedule`: delivery date, arrival limit, `at_risk` and `late` alerts (pure functions, fuzz or table tests) (step 4.3)
- [x] Orders migration, with RLS and the client read policy (a client account reads only its own linked orders) (step 4.7: `0013_orders`, `0014_idempotency`, `0015_settings_time_zone`; staff-only sourcing and messages)
- [x] `app/workflow`, `app/customer`, `app/order` (create, confirm deposit, release without deposit, advance, record balance, hand over, change delivery date → `wa.me` link, cancel), `app/schedule` (steps 4.8 to 4.11; `schedule.Recalculate` waits for M5's promised dates to redate)
- [x] Outbox (`outbox_repo`) in the same transaction as order writes (steps 4.10 and 4.12; a failed write leaves no outbox row)
- [x] Tracking tokens (`adapter/auth/tracking.go`); `adapter/notify/whatsapp_link.go` (step 4.13; the lookup by token is milestone 7's)
- [x] Idempotency-Key storage for POST endpoints (step 4.13: Postgres, in the write's transaction, ADR 0030)
- [x] HTTP handlers and OpenAPI: orders, customers, status workflows, payments, Hoje queries (step 4.14; Financeiro too)
- [x] "New orders take the store's current workflow and keep it" use case test; client-visibility test on tracking responses (step 4.10: `TestCreate_TakesTheCurrentWorkflowAndKeepsItAfterTheOwnerPicksAnother`, `TestTrackingView_HasNoInternalField`; the HTTP half joins in 4.14)

### Web

- [x] Hoje (summary cards, orders by delivery date, "Precisa de você"), Pedidos (list by status, detail with item × deadline timeline), Clientes, Financeiro (steps 4.18 to 4.22; the phone check is in 4.23)
- [x] Workflow choice in Settings, with a preview of its steps (step 4.17: Configurações, with its phone check in 4.23)

### Phone (the web admin at phone size, opened by the Android shell; ADR 0029)

- [x] Hoje, Pedidos, Clientes, Financeiro and the workflow setting work at phone size (step 4.23: `web/e2e/phone-pedidos.spec.ts` runs the order flow against `make stack-up` at 390 × 844 and checks no side scroll and 48 px controls on Pedidos, Novo pedido, Pedido, Hoje, Clientes, Financeiro and Configurações. It also opens the customer form, the kit and item pickers, Registrar pagamento, Anular, Liberar sem sinal, Cancelar pedido, Alterar data and the handover question, and checks that each is a full-screen sheet; Com defeito and "Enviar link de acompanhamento" are page buttons, checked for thumb size only. Financeiro's "A receber" is checked with a row. The Android shell walkthrough of these screens is pending, with the rest of 3.5's: see the plan's Result)

### Done when

- [x] Every preset workflow has tests for each allowed and forbidden move and each phase guard (`domain/workflow` `TestPresets_Moves`, `domain/order` `TestAdvance_<Preset>_EveryMove_WithGuardHeldAndBroken`)
- [x] Changing a delivery date returns a `wa.me` link and nothing is sent automatically (steps 4.10, 4.14 and 4.23: no outbound sender exists, because the API only returns the link; `TestChangeDeliveryDate_AnswersTheLinkAndRecordsTheMessage` checks the link and the stored message; `web/e2e/pedidos.spec.ts` changes a date on the real stack, checks that the app opens exactly the `https://wa.me/` link the API answered, with a text that names no supplier, cost or alert, and records that the browser made no request to a WhatsApp host)

**Answered (ADR 0023):** the owner records payments by hand, with no PIX in v1. Stores pick one of the four presets and cannot rename statuses. The deposit is 50% by default, assembly 3 days and safety margin 2 days.

---

## Milestone 5 — Purchasing and receiving

Goal: the business buys only what was sold, tells the supplier without leaking the client, and checks what arrives.

Plan: `docs/plans/m5-purchasing-receiving.md` (steps 5.1–5.16). Decisions: ADR 0031.

### Backend

- [x] `domain/purchasing`: purchase line, supplier order, supplier message (never carries client name or phone, with test), receipt (`ok` / `defective`) (steps 5.2 and 5.3: `TestOrderMessage_NeverCarriesClientData`, `FuzzOrderMessage_Names`; 5.4 makes purchasing the only path for bought items in `domain/order`)
- [x] Purchasing migration, with RLS and tests (step 5.5: `0016_purchasing`, every table staff-only with no client policy and no audit; `test/integration/rls/purchasing_tables_test.go`)
- [x] `app/purchasing`: `GeneratePurchases` (after deposit unless `purchase_before_deposit`), `SendSupplierOrder` → `wa.me` link, `RecordPromisedDate`, `Receive` (steps 5.6–5.8: "A comprar" is read through `app/order`'s `ForPurchasing`, so nothing is generated; ADR 0031)
- [x] Postgres repository (grouping by supplier with `Raw` where clearer); receipt photo upload through storage (step 5.9: `purchasing_repo.go`, the repository contract against the fake and Postgres, `storage.ReceiptStore` tested on Silo)
- [x] HTTP handlers and OpenAPI (steps 5.1 and 5.10: the `purchasing` tag served, the `x-unserved` marks gone, and the API e2e `TestPurchasing_*` from the deposit to Montagem)

### Web

- [x] Compras: by supplier, send via `wa.me`, promised dates; Fornecedores tab (steps 5.12, 5.13; `web/e2e/compras.spec.ts` on the real stack)
- [x] Receber itens: checklist, item and invoice photos, Tudo certo / Com defeito (step 5.14; the defect, its photo and the "Reposição" on the real stack)

### Phone (the web admin at phone size, opened by the Android shell; ADR 0029)

- [ ] Compras and receiving work at phone size, with workshop sizes on the receiving screens, and item and invoice photos from the camera through the shell (partial: `web/e2e/phone-compras.spec.ts` runs the path at 390 × 844 with no side scroll, ≥ 48 px targets, the dialogs as full-screen sheets and Receber itens at workshop sizes, uploading the photo through the file input; the camera through the Android shell waits for the device walkthrough, as M3.5's and M4's)

### Done when

- [x] Order with deposit paid → purchase lines appear → supplier message sent through `wa.me` with no client data → items received on a phone, a dropped save retried without recording twice (reworded 2026-11-28: online only, ADR 0029 and ADR 0031) (step 5.16 and the API e2e: the send and the receipt replay with their `Idempotency-Key`; `phone-compras.spec.ts` receives at 390 × 844)

---

## Milestone 6 — Inventory and production

Goal: stores that keep stock or make things themselves get the same dates and alerts.

Plan: `docs/plans/m6-inventory-production.md` (steps 6.1–6.18). Decisions: ADR 0032.

### Backend

- [x] `domain/inventory` (stock item, append-only movements, reservation) and `domain/production` (job, stage, capacity, assignment) (steps 6.2–6.4: the capacity plan in `domain/schedule/capacity.go`, the stock and board paths in `domain/order`, "Separa o estoque" in `domain/catalog`)
- [x] Inventory and production migrations, with RLS and tests (step 6.5: `0017_inventory`, `0018_production`, `0019_worker`; stock and production tables staff-only, `order_item_progress`, `order_alert_marks` and `daily_checks` under `system_or_staff`, the `encomendo_platform` role's store list; `test/integration/rls/m6_tables_test.go`)
- [x] `app/inventory` (receive, adjust, reserve, release, low-stock alerts) and `app/production` (start job, complete stage, assign, weekly capacity) (steps 6.7–6.9: restock lines and receiving into stock in `app/purchasing`; repositories and contract suites in 6.10)
- [x] `adapter/inproc/stock_reserver.go` implementing `order.StockReserver` (steps 6.6, 6.11; the `stockports` contract runs over the fake, the adapter and Postgres)
- [x] `cmd/worker`: the daily Pode atrasar / Atrasada check, as order history entries (reworded 2026-11-28: the outbox relay moved to milestone 8, ADR 0032) (step 6.12: `cmd/worker`, `app/schedule.Checker`, `apporder.AlertChecker`, the system scope and `encomendo_platform`; `TestDailyCheck_*` on Postgres)
- [x] HTTP handlers and OpenAPI; Produção and Estoque hidden when the tenant setting is off (step 6.11: every M6 operation served, `stock_disabled` / `production_disabled` when off; e2e in `test/e2e/stock_test.go` and `restock_test.go`)

### Web

- [x] Estoque (list, adjust, movements, low-stock) and Produção (board, stages, capacity) (steps 6.15–6.17: `features/estoque` in #103, `features/producao` with Semanas and the stage and capacity settings, and the M6 parts of Catálogo, Compras, Receber itens, the order screen and Hoje)

### Phone (the web admin at phone size, opened by the Android shell; ADR 0029)

- [ ] Estoque and Produção work at phone size, with the production board at workshop sizes (partial: `web/e2e/phone-estoque-producao.spec.ts` runs the Estoque list, an Entrada, an Ajustar and Contagem, and the Produção board's column tabs and a card move at 390 × 844 on the real stack, with 18 px text, 56 px targets, the 64 px main move and no side scroll; the Android shell walkthrough waits for the device, as M3.5's, M4's and M5's)

### Done when

- [ ] An order mixing `to_order`, `stock` and `in_house` items gets a delivery date from the slowest item, on desktop and in the Android shell (partial: `web/e2e/pedido-misto.spec.ts` on the real stack shows the slowest item's date, then the deposit reserves the stock item, the bought item is bought and received, the in-house item is produced, and the order goes through Montagem to Entregue; the API e2e `TestMixedOrder_DeliveryFromSlowestItem`; the shell half waits for the device walkthrough)

---

## Milestone 7 — Store page

Goal: a client opens `{slug}.encomendo.com.br`, builds an order, pays the deposit and follows it, without needing an account.

Plan: `docs/plans/m7-store-page.md` (steps 7.1–7.21), code design `docs/plans/m7-code-design.md`. Decisions: ADR 0033.

### Backend

- [x] `domain/portal`: storefront, template, branding, sections, subdomain (reserved words blocked) (steps 7.2–7.3: `domain/portal`; the slug and its reserved words stay in `domain/tenancy`, now with the hosts M7 uses, and 0021 refuses them in SQL too)
- [x] Portal migration with the niche template seed (templates are data) (step 7.5: `0020_portal`, with `storefronts`; `0021_store_orders` holds the store page fence, the store functions and the client views)
- [x] `app/portal` and `app/storefront`: catalog, kits, Monte o seu preview (price, deposit and date calculated by the backend), place order, track by token (steps 7.7–7.9 and 7.13: the use cases, and the `/api/v1/store/*` and `/api/v1/admin/portal/*` routes that serve them, with the confirmation email and the head fragment)
- [x] `adapter/http/middleware/storefront.go`: tenant from the Host subdomain, and a test that store page routes attach client principals only, so a staff token on a store page route is never taken for one (security review of steps 3.4 and 3.7) (step 7.12: `Storefront`, `OptionalClient` and `CrossOriginSelf` with their tests; the store page routes mount them in 7.13)
- [x] Client accounts: email code and Google sign-in (`adapter/auth/email_code.go`, `google.go`), `app/clientarea`, `/api/v1/me/*`, SMTP notifier (steps 7.6, 7.10, 7.12 and 7.13: sign-in and `/me` since 7.12, Minhas encomendas, `GET /api/v1/me/orders` and `/{orderId}`, and the claim since 7.13)
- [x] Client-visibility tests across the whole store page, tracking and client area surface (step 7.13: `TestStoreDTOs_NoInternalFields`, `TestStoreResponses_AgainstOpenAPI`, `TestStoreSurface_RealServicesWithFakes` and `TestStoreHead_Escapes`, with the contract check on every operation)
- [x] Serve photos publicly for published items and kits: stable public URLs or short-lived signed ones the store page can cache (milestone 3 signs URLs per admin caller only, ADR 0027), with a test that an unpublished or archived item's photos never leave the admin routes (step 7.13: `GET /api/v1/store/photos/{photoId}` redirects to a one-hour signed read, `Cache-Control: public, max-age=600`; `TestStorePhoto_OnlyPublished` and the handler tests)

### Web: store app

- [x] Kits prontos, Monte o seu with live price, deposit and date, checkout, tracking (steps from the order's workflow, client labels) (steps 7.16, 7.17 and 7.20: `web/e2e/store-real.spec.ts` and `phone-store.spec.ts` on the real stack)
- [x] Optional login and Minhas encomendas across stores, also at `conta.encomendo.com.br` (steps 7.17 and 7.20: the email code on the real stack, on a store host and on `conta.localhost`; Google sign-in is off on the local stack and covered by mock specs)

### Web: admin, desktop and phone

- [x] Portal builder on web: template, logo, brand colour, cover photo, sections (steps 7.18 and 7.20: `web/e2e/portal.spec.ts` on the real stack)
- [ ] The portal builder works at phone size, and its live preview of the store page works inside the Android shell (partial: `web/e2e/phone-portal.spec.ts` runs it at 390 × 844 with no side scroll, 48 px targets and full-screen sheets, the preview included; the Android shell walkthrough waits for the device, as M3.5's to M6's)

### Delivery

- [ ] Wildcard DNS and TLS for `*.encomendo.com.br` (Cloudflare DNS, Caddy DNS-01 with the Cloudflare module, ADR 0023) (partial, step 7.14: the Caddy image with the Cloudflare module, the wildcard site and the nginx store server are built and checked by `deploy/caddy/test/run.sh` and `deploy/web/test/run.sh`; the production certificate waits for the user's Cloudflare token and DNS records, and the release workflow edits on branch `feat/m7-deploy-ci` wait for the user's approval)

### Done when

- [x] A client places an order with no account, tracks it by link, and later adds it to Minhas encomendas (step 7.20: on the real stack at desktop and 390 × 844, with the sinal recorded in the admin between, and no supplier, cost, margin or "Pode atrasar" in any store or `/me` answer)

**Answered (ADR 0023):** the store page is a Vite SPA, and the server fills in each store's title, description and Open Graph tags. A store page is only `{slug}.encomendo.com.br`, with no custom domains in v1. Google sign-in ships with the email code.

---

## Milestone 8 — Hardening

Goal: every public route limited, events relayed, the store's changes visible to its managers, the whole product proven end to end on every client, data that survives losing the host, and names that sort the way Portuguese sorts them. Milestone 7's leftovers ("M7.5", answered 2026-11-29) are folded in.

Plan: `docs/plans/m8-hardening.md` (steps 8.1–8.25), code design `docs/plans/m8-code-design.md`. Decisions: ADR 0034 (amends ADR 0021's rate limits).

### Backend

- [x] Redis rate limits per IP and per user on every public route: per-user read and write ceilings on admin and `/me`, a per-IP ceiling on every route without a rule, the `store-photo` rule, and a test that fails on a route with no rule (step 8.12: `api-ip` counts only refused tokens, a genuine token expired up to 24 hours excepted; `switch-tenant`, `health`, `store-photo`; every route through one recording builder, checked against `openapi.yaml`)
- [ ] Outbox relay in `cmd/worker`, built with its first event handler: the staff email on a store page order, with each member's "Avisos por e-mail" switch in Minha conta (moved from milestone 6 on 2026-11-28, ADR 0032; steps 8.5, 8.6, 8.9, 8.11, 8.14)
- [x] Retention: audit rows older than 12 months and relayed outbox events older than 30 days are purged nightly (steps 8.5, 8.7, 8.11) (`audit.Purger` and `relay.Service.Purge`, run by `cmd/worker` after each store's daily check, under 0023's system-only delete policies)
- [ ] The sinal, or the owner's release, moves an order waiting for it to the next status of its own list, recorded as the system's (M7.5; steps 8.2, 8.6, 8.14, 8.15)
- [x] Staff emails are ASCII only, like clients' (M7.5; step 8.3: `identity.ParseEmail` refuses non-ASCII, `ParseClientEmail` is gone, Google's hosted domain compares ASCII-only)
- [ ] Client account deletion: "Excluir minha conta" unlinks every store's orders and customers, keeps the stores' records and the tracking links, and ends every session (steps 8.5, 8.8, 8.13, 8.15)
- [x] Store names sort the way Portuguese sorts them: a pt-BR collation in the repository and the fake, and the order stated in the port contract suite (milestone 2 kept byte order: "Água" after "Zebra"; decided by the user on 2026-11-26). Extended to every name-sorted list on 2026-11-29 (steps 8.5, 8.10) (done: the ICU collation `encomendo_ptbr` in 0024, every name-sorted repository and fake, `appshared.ComparePtBR` for the app-layer sorts, and `ptbr.ContractNames` pinned in each contract suite)

### Web: admin and store app, desktop and phone

- [ ] Audit log views for the Dono and the Admin, costs for the Dono only (desktop and phone) (Atividade; steps 8.4, 8.5, 8.7, 8.13, 8.14)
- [x] The swap sheet says "Com esta troca o kit perde o desconto e passa a custar R$ …", with no article or niche word (M7.5; step 8.15)

### Tests and delivery

- [ ] API e2e suite: sign up → tenant → workflow → items and kit → order on the store page → deposit → purchases → receive → assemble → delivery or pickup (`test/e2e`) (step 8.16)
- [ ] Playwright suites for the main admin and store flows against docker compose, in CI (steps 8.18, 8.23)
- [ ] Playwright flows at phone size for the order and receiving screens, and a smoke test of the Android shell (steps 8.22, 8.23)
- [ ] Nightly mutation testing on `internal/domain` (step 8.19)
- [x] Load test of store page reads (and of Compras for a busy store, ADR 0031) (step 8.20: k6 in `test/load/`, store reads p95 4.9 ms at 100/s, Compras p95 51 ms and 78 ms at 5 + 3/s with 500 orders; it found an N+1 in "Receber itens", fixed with `ByIDs`; `docs/operations/load-test.md`)
- [x] Backup and restore drill, written up in `docs/` (step 8.21: WAL-G to an encrypted R2 bucket, `scripts/backup-drill.sh` restores to a point in time on the local stack in about 13 s, `docs/operations/backup-restore.md`; the production run is the user's, before launch)

**Also in M8, ticking earlier boxes:** step 8.24 walks M3.5 to M8 through the Android shell on the user's phone, and step 8.17 opens `feat/m7-deploy-ci` for the user's approval.

## Milestone 10 — Online payments

Goal: each store opens its own Asaas account from Encomendo; the client pays the sinal (or the whole order, when no sinal is due) by Pix on the store page or by card on Asaas's page in up to 12x; staff send a charge for any amount due by WhatsApp; the payment is recorded on the order by the system; Encomendo keeps 1% of each payment (Taxa do Encomendo); and the owner may stop asking for a sinal, for the store or per item.

Plan: `docs/plans/m10-online-payments.md` (steps 10.0–10.12). Decisions: ADR 0039 (reverses ADR 0023's "no provider"; amends ADR 0030, 0033 and 0037). Needs, from the user: Encomendo's Asaas account with subaccounts and split, a sandbox key, legal review, an accountant for the fee's NFS-e, the privacy notice.

### Backend

- [x] Optional sinal: "Pedir sinal" (store) and "Pede sinal" (item), all or nothing, an order with no sinal released by the system at awaiting_deposit (step 10.2)
- [x] `charge` context: account, charge, Taxa do Encomendo, card cost; `order.Payment` linked to its charge, with a card cost part and no hand void (step 10.3)
- [x] Asaas adapter (hand-written, recorded contract tests) and `adapter/secretbox` for the account key (step 10.4)
- [x] Use cases: open and refresh the account, installment cost, anticipation, quote, pay sinal or order, staff charges, cancel, refund, monthly fees (step 10.5)
- [x] Webhook with an inbox, worker read-back and recording as the system, cancelling charges when the amount due changes, "A devolver" and "Contestada" (step 10.6)
- [x] Migration with RLS for `payment_accounts`, `charges`, `charge_events`, the new columns and the webhook lookup function (step 10.1)
- [x] Endpoints and `openapi.yaml`; store page answers carry no fee, account data or CPF (step 10.7)

### Web: admin and store app, desktop and phone

- [x] Configurações › Pagamento, "Pedir sinal", "Pede sinal" in Catálogo, Cobranças on the order, Hoje's needs (step 10.8)
- [x] Store page: "Pagar com Pix", "Pagar com cartão", "Pagar o pedido agora", "Sem sinal", installments in the price display, tracking and Minhas encomendas (step 10.9)
- [x] Audit lines, reports with the card cost apart, the owner's Taxa do Encomendo report (step 10.10)

### Tests and delivery

- [x] The whole flow on the real stack against the dev fake Asaas at desktop and phone size (`web/e2e/payments.spec.ts`, `phone-payments.spec.ts`): account, Pix, card in 3x with the client paying, the store-pays price line, a staff Cobrança, partial and full refunds, an order changed after a charge and a late payment "A devolver", orders with no sinal; the switch off is covered by the router tests (step 10.11)
- [ ] The sandbox checks and the same flow against the Asaas sandbox, with the user's key (step 10.12)

---

## Milestone 11 — Shipping

Goal: the store calculates the frete through its own Melhor Envio account or its own table, the client picks an option on the store page, the store buys and prints the label in Encomendo, and everyone follows the package by its código de rastreio, the parcels suppliers send included.

Plan: `docs/plans/m11-shipping.md` (steps 11.1–11.14). Decisions: ADR 0038 (amends ADR 0030: the frete leaves the sinal on every order; ADR 0033: store page orders carry a quoted frete).

### Backend

- [x] `shipping` context: package, carriers, origin, Melhor Envio connection with encrypted tokens, Tabela de frete, options, shipments and tracking events (steps 11.2, 11.5)
- [x] Quotes from the store table and Melhor Envio, cached per store, CEP and cart, priced only by the backend (steps 11.5, 11.6, 11.7, 11.8)
- [x] Orders keep the chosen option; store page orders carry a quoted frete; the sinal leaves the frete out (steps 11.3, 11.6)
- [x] Labels bought from the store's Melhor Envio balance, idempotent, cost for the owner only (steps 11.5, 11.7)
- [x] Tracking: signed webhooks, a polling fallback, typed-in codes on orders and on pedidos de compra; posting hands the order over (steps 11.3, 11.6, 11.9)
- [x] Migration with RLS, the store fence kept away from the connection, and the webhook and worker functions (step 11.4)
- [x] Worker jobs: daily token refresh, tracking poll (step 11.9)

### Web: admin and store app, desktop and phone

- [x] Configurações › Envio: Conectar Melhor Envio, Endereço de envio, Tabela de frete; Peso e medidas in Catálogo (step 11.10)
- [x] Calcular frete in Novo pedido and Alterar pedido; Comprar etiqueta and Código de rastreio on the order; carrier and code in Compras (step 11.11)
- [x] Store page checkout by CEP with options and carrier days; tracking code and events in Acompanhar pedido and Minhas encomendas (step 11.12)

### Tests and delivery

- [ ] Contract suite for the Melhor Envio adapter against a recorded sandbox; API e2e quote → label → posted (steps 11.7, 11.9) (API e2e done against the dev fake; the adapter's recorded answers are written from Melhor Envio's docs and wait to be captured from the sandbox)
- [ ] The whole flow on the real stack against the Melhor Envio sandbox, at desktop and phone size (step 11.14) (the whole flow passes on the real stack against the dev fake, desktop and phone; the sandbox run waits for the user's sandbox app credentials)

## Cross-cutting tracks

These are checked in every milestone. Use them to spot a layer that is falling behind.

| Track | Status |
| --- | --- |
| Backend coverage gate (≥ 90% domain + app, ≥ 80% overall) | Script and CI job exist and pass with milestone 2 and 3 code behind them (see "Last audited" for the numbers) |
| Port contract suites (`test/contract/`) | Shared, identity, tenancy, supplier and catalog ports (items, kits, `Photos` and `PhotoStore`) run against the fakes in `make test` and against the real adapters (Postgres, Redis, Silo) in `make test-integration` |
| RLS suite | Running since milestone 2; milestone 3 added the staff-only tier (`item_costs`, `suppliers`, `supplier_items`, and `audit_log` reads) as its sixth case |
| `docs/api/openapi.yaml` kept in sync | In sync with the server through milestone 3: `/auth/*`, tenancy, members, catalog, suppliers and photos are all served |
| Web types generated from OpenAPI | Working (`make api-types`, checked in `web.yml`) |
| Management on every device: each admin screen at desktop and phone size, opened by the Android shell (ADR 0029) | Hoje, Equipe and Catálogo on desktop; their phone layouts and the shell are milestone 3.5. The native app (`mobile/`) is frozen with Hoje, Equipe and Catálogo built |
| Client visibility (no suppliers, costs, margins, "Pode atrasar" for clients) | The milestone 3 tests: public view types carry no cost or margin, the RLS staff-only case reads zero rows in a store page scope, and costs reach the owner only. The store page routes and their end-to-end test land in milestone 7 |
| ADRs | 0001–0034 written |

## Order of migrations

The architecture numbers the migrations in section 7, but `0004_tenancy` references `status_workflows` from `0003_workflows`, while the build order puts identity and tenancy (milestone 2) before workflows (milestone 4). One of two things has to give:

- Land `0003_workflows` (tables and the preset seed only) in milestone 2, with the workflow domain code following in milestone 4; or
- Make `tenant_settings.status_workflow_id` nullable in `0004` and add the foreign key when workflows land.

Decided in ADR 0006: ship `0003_workflows` (tables and seed) in milestone 2.

## Open questions

Do not decide these silently. Copied from `docs/architecture.md` section 12. All four were answered on 2026-11-26 (ADR 0023).

| Question | Answer |
| --- | --- |
| Payments: record manually first, or PIX from milestone 4? | Recorded by hand; no PIX in v1. Revisited on 2026-12-02: online payments through Asaas in milestone 10 (ADR 0039) |
| Store page SEO: is a Vite SPA enough? | Vite SPA, with the store's title, description and Open Graph tags set by the server |
| Custom domains per tenant in v1? | No; `{slug}.encomendo.com.br` only |
| Status workflows: presets only, or can stores rename or build their own? Confirm the preset wording with real shops. | Presets only; the wording is still to be checked with real shops |
| Offline use of the management app: cached orders, an offline receiving checklist and production board, queued writes (was M4 to M6) | Dropped for v1 by ADR 0029; to decide after v1, as a service worker or a bundled shell with its own ADR |

## Decisions log

| Date | Decision | Where |
| --- | --- | --- |
| — | Ports and adapters in a modular monolith | ADR 0001 |
| — | Tenant isolation with Postgres RLS | ADR 0002 |
| — | JWT access tokens with rotating opaque refresh tokens | ADR 0003 |
| — | Fixed order phases, store-chosen status lists | ADR 0004 |
| — | Room 3 and the Android-KMP library plugin | ADR 0005 |
| 2026-11-24 | Workflow tables and preset seed land in milestone 2 | ADR 0006 |
| 2026-11-24 | Docker Compose for development and deployment, all in `deploy/` | ADR 0007 |
| 2026-11-24 | Drop CodeQL and dependency review (they need GHAS on a private repo) | ADR 0008 |
| 2026-11-25 | `app/shared` imported as `appshared`; RLS scope in the context, derived from the principal | ADR 0009 |
| 2026-11-25 | Staff sessions may have no store; switching is a refresh; refresh token by cookie (web) or body (Android) | ADR 0010 |
| 2026-11-25 | Email in milestone 2: invitations by link, password reset by code; members can be removed | ADR 0011 |
| 2026-11-24 | A failed token refresh ends the session only when the server refuses it; offline keeps it | ADR 0012 |
| 2026-11-25 | A 2-minute retry window for lost refresh answers; server failures are never 401; Retry-After on every 429 | ADR 0013 |
| 2026-11-25 | Migrations take the next free number when they land; M2 platform and policies are 0006 and 0007 | ADR 0014 |
| 2026-11-25 | Android keeps the whole session (store, role, permissions) sealed with its tokens | ADR 0015 |
| 2026-11-25 | Android logout clears the device first, then tells the server without waiting | ADR 0016 |
| 2026-11-26 | Client IP behind the proxies, rate-limit numbers, keys and failing open | ADR 0021 |
| 2026-11-26 | A suspended store is refused on every admin request at once and shown in the picker as "Suspensa" | ADR 0022 |
| 2026-11-26 | The tenant plan moves to billing, an open question; milestone 2 has none | `docs/architecture.md` section 12 |
| 2026-11-25 | Fake transactions undo the writes of repository fakes on failure; secrets are drawn through `appshared.SecretGenerator` | ADR 0009 (amended) |
| 2026-11-25 | `tenancy.Lookup` also uses invitations up for `identity`; accepting runs in three transactions | ADR 0011 (refined) |
| 2026-11-25 | Android requests stay in the store they were made for: same-scope retries, tokens only to screens of their scope | ADR 0018 |
| 2026-11-25 | Ed25519 seeds named by thumbprint, rotated in three deploys, never printed; `at+jwt` with a one-string `aud` and at most 15 minutes; argon2id at RFC 9106's second option, within a memory budget and a 3-second wait | ADR 0019 |
| 2026-11-25 | The Android management menu is a navigation drawer, its entries in the web's order and filtered by permission; a screen whose permission goes leaves for Hoje | ADR 0020 |
| 2026-11-26 | v1 scope for milestones 3–7: payments by hand, preset workflows only, Vite SPA with server-set meta tags, subdomains only, per-kit swap discount, R2 photos, Cloudflare DNS-01, Google sign-in in M7 | ADR 0023 |
| 2026-11-28 | Milestone 6: stock reserved at release, per item and the options marked "Separa o estoque", a short item bought whole; restock lines in Compras; the board drives in-house items through the store's stage list; capacity in units per week as a tenant setting, the forecast computed on read; the daily check writes history only; the outbox relay moved to milestone 8 | ADR 0032 |
| 2026-11-29 | Milestone 8 (with M7.5 folded in): the sinal and the owner's release move a waiting order to the first status after `awaiting_deposit`; the outbox relay runs store by store in the system scope with backoff and `failed_at`, old events marked published; its first handler emails opted-in staff about store page orders, with no client data; a read-only `audit` context with a field catalogue and cost fields for the owner only, `audit:read` for Dono and Admin, new triggers on internal tables, 12-month retention; per-user and per-IP rate-limit ceilings with a route coverage test; the ICU collation `encomendo_ptbr` on every name list; client account deletion through a store function; WAL-G backups to a separate encrypted R2 bucket; k6, gremlins and a CI emulator; every workflow edit approved by the user | ADR 0034 |
| 2026-11-28 | Milestone 7: store page orders through the one order write path, always waiting for the sinal; the store page scope marked in the database (`app.store`) and fenced from every table outside an allow-list, guarded by `authz.RequireStore`; order tables take only a brand-new store order from it, customers and payments staff-only; `SECURITY DEFINER` store functions owned by the `NOLOGIN` role `encomendo_store_fn` (slug, customer by phone, stock yes or no, started units, order by token, claim, unlink) and a trigger on `client_account_id`; the sourcing snapshot at the first staff save; client reads only through three column-restricted views; email code and Google (on `conta` only) client sign-in with a `__Secure-` cookie on the base domain; photos by a 302 to a signed URL; meta tags by nginx SSI; templates as a seeded table; PIX key, palette, publish switch and store information on `storefronts` | ADR 0033 |
| 2026-11-26 | Milestone 3: internal tables staff-only in RLS, item costs in their own table; stores create categories and fields; options are choices with extra price and days; photos by signed URL to R2, MinIO in dev and tests | ADR 0024 |
| 2026-11-26 | Milestone 3 plan: costs and margins owner-only (`identity.SeesCosts`), `catalog:read` for every role, cost per supplier item, catalog writes item sourcing (no cycle with `supplier`), `items.ready_days` for the store page, owner-picked swap alternatives, attributes as value lists, archive only, suppliers created inside the item form | ADR 0025 |
| 2026-11-27 | Android catalog cache: the API's JSON per store and per costs view, offline fallback on `Failure.Offline` only, no offline writes, Sair clears it; photo bytes and thumbnails go through a client with no bearer | ADR 0026 |
| 2026-11-27 | Catalog use case choices: an alternative counts as "in the kit", refusals name rows, tri-state cost fields, ids kept only when the row's own, names ordered by `lower(name)`, store page cached 5 minutes | ADR 0027 |
| 2026-11-27 | Photo uploads are staged under `uploads/` and promoted after the confirm check; one lifecycle rule; the storage adapter returns typed errors and signs for the public endpoint | ADR 0028 |
| 2026-11-27 | The user's decision: Silo, the maintained MinIO fork, replaces MinIO in compose, CI and tests since MinIO's images left Docker Hub; pinned by digest, the service keeps the name `minio`, the apps see only an S3 host; R2 stays the production store | ADR 0024 (amended), ADR 0028 |
| 2026-11-27 | `audit_log` reads are staff-only (a scope with a tenant and no user reads nothing); inserts keep the tenant check; internal tables stay out of the audit until audit views hide costs (milestone 8) | migration `0010_audit_log_staff_reads` (security review of step 3.4) |
| 2026-11-27 | The user's decision: the Android management app becomes a Capacitor shell that opens the hosted web admin (`web/apps/android`, app id `br.com.encomendo.app`, private signed APKs first, then the Play Store); the native `mobile/` app is frozen; rule 6 now means every admin screen works at desktop and phone sizes; offline use is dropped for v1; milestone 3.5 builds it | ADR 0029 |
| 2026-11-27 | Milestone 4 order model: staff create orders in the admin; kit lines; staff-only `order_item_sourcing`; promise vs forecast dates in a per-store time zone (the user's choice); items moved by hand until M5 and stock items at lead time until M6 (the user's choice); payments by hand with voids; a new tracking link on every send (the user's choice); `Idempotency-Key` in Postgres in the write's transaction; the user's choices on roles (`order:manage`, `order:override`, `customer:write`), extras (Frete, Desconto, Sinal per order) and changes to paid orders (seller-confirmed approval, before Montagem, "Valor a devolver") | ADR 0030 |
| 2026-11-28 | Milestone 5: online only; Compras is the only path for bought items; pending purchases are read from the order context, so orders never call purchasing; supplier orders numbered C-0001 with a summed message and no client data; defects re-bought; price paid owner-only | ADR 0031 |
| 2026-12-02 | Milestone 10 online payments: Asaas standard subaccounts created by Encomendo; Pix inside Encomendo and cards on Asaas's page up to 12x, the owner choosing who pays the installment cost; staff charges by WhatsApp; payments recorded by the system after a read-back; the 1% Taxa do Encomendo as a fixed split, owner only; the manual PIX key hidden once approved; CPF passed through, never stored; the optional sinal (store and item switches, all or nothing, released by the system when none is due); owner-only account settings | ADR 0039 |
| 2026-12-02 | Milestone 11 shipping: Melhor Envio through each store's own OAuth account plus a store table (the user's choice); the client picks the option on the store page; the frete leaves the sinal on every order; quoted frete fixed but adjustable through the paid-order change; posting counts as handed over; labels bought in Encomendo; carrier days never move the promise; supplier codes link out only | ADR 0038 |
