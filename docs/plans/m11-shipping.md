# Milestone 11 — Shipping: frete, labels and tracking codes

Written 2026-12-02 on Opus; rebased 2026-12-03 onto `main` at `c436936` (milestone 10, online payments, merged). Build each step with `/build-step 11.<n>`.

Goal: a store calculates the frete through its own Melhor Envio account or its own table. The client picks a shipping option on the store page. The store buys and prints the label inside Encomendo. Everyone follows the package by its código de rastreio, including the parcels suppliers send to the store.

- Decisions: ADR 0038. It amends ADR 0030 (the frete leaves the sinal) and ADR 0033 (store page orders may carry a quoted frete).
- Numbering: milestone 11 (the user's choice, 2026-12-03); the frete leaves the sinal on every order, admin and store page alike (the user's confirmation, 2026-12-03).
- Step 11.1 writes the code design (`docs/plans/m11-code-design.md`) and the screen wording in `docs/product/design-document.md`, before any code.

## Result (2026-12-03)

**Built, but for the Melhor Envio sandbox run and the Android shell walkthrough.** Steps 11.1 to 11.14 are done in one branch, `feat/m11-shipping`, delivered as one commit and one PR (R1). The build plan's M11 section is 10 of 12; the two boxes left wait for the user's sandbox credentials.

- **Validation:**
  - Backend: lint, race tests twice, coverage 93.0% overall and 94.3% for domain and app, `make test-integration`.
  - Web: lint, typecheck, every package's tests with its coverage gate.
  - The API e2e against the stack with the dev fake.
  - Playwright: 279 mocked specs, 34 on the real stack with the shipping profile, and the payments specs.
  - Not run here: gradle and the Android Java tests (no Android SDK on this machine); CI runs them.
- **Reviews:**
  - `tenancy-security-reviewer` reviewed the design (one High, the typed UF, fixed in the design as §11), the code (no Critical, High or Medium), and the fixes (one High, the Android shell exposing the native bridge to Melhor Envio pages, fixed: no `allowNavigation`, a native rule for exact OAuth hosts, cookies cleared on return).
  - `go-reviewer` and `web-reviewer` findings are fixed.
- **Bugs the tests found and fixed:**
  - store page quotes never read the package columns;
  - Receber itens never showed a supplier's code;
  - a stored choice kept a "Grátis" flag no column holds;
  - the system scope could not consume reserved stock when the carrier posted an order (0030 now lets it insert consumption movements only, and raise the stock item's version);
  - two Página da loja real-stack specs left stale by #154.
- **Decisions taken during the build:** amendments A1–A21 in the code design's §10, all referenced by ADR 0038, including:
  - several labels hand over only when every live label is posted (A18);
  - a post confirmed later hands over then (A19);
  - the UF check applies only to a new or changed address or choice (A20);
  - the shell's Melhor Envio rule (A21).

**For the user**

- Register the sandbox app and send its credentials, so the sandbox run can capture real answers and confirm `assumptions.go` (signature encoding, CPF carriers, tracking URLs, event names).
- Before the release: `SHIPPING_TOKEN_KEYS`, `SHIPPING_TOKEN_KEY_ID`, `MELHOR_ENVIO_CONTACT` and the app credentials (`deploy/README.md`, "Melhor Envio (shipping)"); keep `MELHOR_ENVIO_ENABLED` off until Melhor Envio approves the app.
- The release changes the sinal of open orders still waiting for it (total − frete); a frozen sinal doesn't change.
- On a device: "Conectar Melhor Envio" inside the Android shell, with the other shell walkthroughs. Melhor Envio's login page has reCAPTCHA v2, and the shell refuses every frame: if the captcha appears, the login can't finish inside the app, and connecting from a computer is the way until the shell allows that frame (A21).

## Blocked on the user

Each item gates only the step named; the steps before it go ahead.

| What | Needed by | Why |
| --- | --- | --- |
| Register the Encomendo app in the Melhor Envio **sandbox** (the milestone builds without it; only the real-sandbox box of 11.14 stays pending) (`app-sandbox.melhorenvio.com.br/integracoes/area-dev`) with redirect URI `http://localhost:5173/api/v1/shipping/melhor-envio/callback` (the admin's origin; code design amendment A6), and give its client id and secret | 11.14 (the real-sandbox run) | OAuth credentials belong to the user's account |
| Register the **production** app, with redirect URI `https://admin.encomendo.com.br/api/v1/shipping/melhor-envio/callback` and the webhook `https://api.encomendo.com.br/v1/webhooks/melhor-envio`, and submit it for Melhor Envio's review | before stores use Melhor Envio | Melhor Envio approves apps before production; until then the switch `MELHOR_ENVIO_ENABLED` stays off in production |
| `SHIPPING_TOKEN_KEYS` / `SHIPPING_TOKEN_KEY_ID` (the `secretbox` key ring; code design amendment A8), `MELHOR_ENVIO_CONTACT` (the `User-Agent` email) and the Melhor Envio secrets in `deploy/.env.prod` | the release that carries this milestone | production secrets; the code reads all of them from the environment |
| Read Melhor Envio's partner terms (or tell Claude to fetch them) | before production | rate limits and platform rules were not found in the pages read |

## Steps

Order follows the dependency rule: contract and design, domain, schema, app, adapters, HTTP, then web.

### 11.1 Code design, wording and contract
- **Goal:** settle the context's types, ports, app directions (no import cycle; cross-context calls through inproc adapters), the migration shape, and every screen's pt-BR wording. Write the OpenAPI for every new or changed route, marked `x-unserved`.
- **Model:** opus. Cross-context design, schema and auth.
- **Files and owner:** `docs/plans/m11-code-design.md`, `docs/product/design-document.md` ("Milestone 11 screens"), `docs/api/openapi.yaml` (owned by this milestone's main session).
- **Tests:** the contract lint (`make lint`); `x-unserved` keeps the route-rule test green.
- **Reviewers:** `tenancy-security-reviewer` on the routes and their scopes.
- **Depends on:** this plan's PR.

### 11.2 `domain/shipping`
- **Goal:** `Package` (held by items and, optionally, kits), `Carrier` (list and tracking URL), `Origin`, `Connection` (states, expiry; holds ciphertext only), `Table` and `Rule` (regions by UF, CEP ranges or all of Brazil; "Grátis acima de"), `Option`, `Choice`, `Shipment` and `TrackingEvent` (idempotent apply, final events).
- **Model:** opus. A new context whose rules other contexts import.
- **Skill:** `/new-bounded-context` (domain part only).
- **Files:** `backend/internal/domain/shipping/`.
- **Tests:** domain table tests for every validation message; rule matching (CEP range beats UF beats all of Brazil; several matching rules make several options); event order and repeats.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 11.1.

### 11.3 Domain changes in catalog, order and purchasing
- **Goal:**
  - `catalog.Item` and `catalog.Kit` hold an optional `shipping.Package`; a kit with one ships as one box.
  - `order.Terms.Shipping`.
  - A store page order may carry a quoted frete (replacing the refusal in `order/origin.go`).
  - The deposit base leaves the frete out (an ADR 0030 amendment that ADR 0039 section 9 anticipated; `DepositPercentFor` and the frozen-deposit rule are kept).
  - The hand-over takes an optional carrier and code.
  - "Marcar como em trânsito" on a `SupplierOrder` takes an optional carrier and code.
  - New history entries and audit catalogue fields.
- **Model:** opus. Money and the sinal rule.
- **Files:** `backend/internal/domain/{catalog,order,purchasing,audit}/`.
- **Tests:** domain tests for the new deposit formula (draft, frozen, store orders, a frete changed after a payment); a store order refuses a frete without a choice; the hand-over with and without a code.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 11.2.

### 11.4 Migration: shipping tables, RLS, store and webhook functions
- **Goal:**
  - Tables: `shipping_origins`, `shipping_connections` (ciphertext, `key_id`, expiry, state), `shipping_rules`, `shipments`, `shipment_events`.
  - Package columns on `catalog_items`; choice columns on `orders`; carrier and code on `supplier_orders`.
  - RLS on every new table.
  - The store fence's allow-list gains the rules, the origin CEP and the package columns, but never `shipping_connections`.
  - Definer functions:
    - `store_shipping_token(tenant)`, returning to the server role only;
    - `shipping_shipment_by_provider_order(id)` for the webhook;
    - `shipping_connections_due(before)` for the worker under the platform role.
  - Audit triggers with the token columns excluded.
- **Model:** opus. Schema, RLS, secrets.
- **Skill:** `/new-migration`.
- **Files:** `backend/internal/adapter/postgres/migrations/` (owned by this milestone's main session; next free number at landing, ADR 0014).
- **Tests:** RLS cases for every new table (another tenant, client scope, store scope, platform role); the fence refuses `shipping_connections` from the store scope; audit rows never contain token columns.
- **Reviewers:** `tenancy-security-reviewer`, `go-reviewer`.
- **Depends on:** 11.2, 11.3.

### 11.5 `app/shipping`
- **Goal:** use cases with ports and fakes:
  - `Quotes` (merges the table and Melhor Envio, the Redis cache by store, CEP and cart fingerprint, a 3 s timeout with the table still offered);
  - `Connections` (start OAuth with a state, the callback exchange, disconnect, refresh due);
  - `Labels` (buy: cart → checkout → generate → print link; idempotent per shipment; cancel);
  - `Tracking` (apply a verified webhook event, poll our open labels);
  - `Settings` (Origin, Tabela de frete, "Declarar o valor dos produtos").
  - Permission checks: `shipping:connect`, `shipping:buy`, `settings:write`, `order:write`.
- **Model:** opus. Token handling, idempotent payment, authorization.
- **Files:** `backend/internal/app/shipping/` (ports, fakes), `backend/internal/domain/identity/permission.go` (two permissions and their roles).
- **Tests:** app tests with fakes for every use case and every refusal (a role without the permission, a disconnected store, an item without a package, a provider timeout, a retry that must not pay twice, an expired state).
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 11.2.

### 11.6 App changes: order, storefront, purchasing, catalog, client area
- **Goal:**
  - Admin order create and change take a quoted option (the server reads the cached option, or quotes again; `409` on a changed price).
  - `ForStorefront.Place` does the same with the store's quote.
  - The storefront gets a `Quote` use case.
  - A handed-over order writes a `Shipment` for a typed-in code.
  - Purchasing's in-transit takes the carrier and code.
  - Catalog writes and reads `Package`.
  - The client area and the tracking view show carrier, code and events, and never the label cost or supplier codes.
  - When Melhor Envio reports posted, the system hands the order over only when a staff move would be allowed then; otherwise it raises the Hoje entry.
- **Model:** opus for order and storefront (money, the store scope); the purchasing, catalog and client-area parts go to a sonnet subagent after the order part lands.
- **Files:** `backend/internal/app/{order,storefront,purchasing,catalog,clientarea}/`, `backend/internal/adapter/inproc/`.
- **Tests:** app tests with fakes; the client-visibility test lists the new fields that must never appear.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (store page, tracking, client area).
- **Depends on:** 11.3, 11.5.

### 11.7 Adapter: Melhor Envio
- **Goal:** a standard-library HTTP client for:
  - OAuth authorize URL, token exchange and refresh;
  - `shipment/calculate`, `cart`, `shipment/checkout`, `shipment/generate`, print, `shipment/tracking`, cancel;
  - the required headers (`User-Agent` with the app name and contact);
  - webhook signature check (HMAC-SHA256, constant time).
  - Errors map to the port's errors (insufficient balance, invalid token, unavailable).
- **Model:** sonnet, with an Opus review of the OAuth and signature code.
- **Files:** `backend/internal/adapter/melhorenvio/`, a contract suite in `backend/test/contract/shipping/` run against the fake and an `httptest` server replaying recorded sandbox answers.
- **Tests:** contract suite; signature tests (valid, tampered body, wrong secret, missing header); timeout and retry behaviour.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (tokens, signature).
- **Depends on:** 11.5. The contact email from the user is needed before merge.

### 11.8 Adapters: Postgres, cipher, Redis
- **Goal:**
  - GORM repositories for origins, connections, rules and shipments, and the new columns on items, orders and supplier orders.
  - The AES-256-GCM token cipher with `key_id` and `SHIPPING_TOKEN_KEY`.
  - The Redis quote cache and OAuth state store (keys prefixed by tenant).
  - Log masks for tokens.
- **Model:** sonnet for the repositories; opus writes the cipher.
- **Files:** `backend/internal/adapter/{postgres,redis,crypto}/`, `backend/internal/platform/config/`.
- **Tests:** contract suites against fakes and real adapters (`make test-integration`); cipher round trip, a wrong key, a rotated key; cache keys isolated by tenant.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 11.4, 11.5.

### 11.9 HTTP, wiring and the worker
- **Goal:**
  - Admin routes: Origin, Tabela de frete, connection start and status, disconnect, quote, buy, print and cancel label, shipments, a typed-in code.
  - The OAuth callback.
  - The store route: quote.
  - The webhook route.
  - Rate limit rules `store-quote` and `shipping-webhook`.
  - The `MELHOR_ENVIO_ENABLED` switch.
  - `main.go` wiring.
  - `cmd/worker` jobs: token refresh daily, tracking poll every 6 hours.
  - Remove `x-unserved`.
- **Model:** opus for the callback, the webhook and the store route; sonnet for the admin routes.
- **Files:** `backend/internal/adapter/http/` (`router.go` owned by this milestone's main session), `backend/cmd/api/main.go`, `backend/cmd/worker/`.
- **Tests:** handler tests; route-rule test; visibility tests; API e2e: quote → place → deposit → buy label (fake provider) → webhook posted → handed over.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 11.6, 11.7, 11.8.

### 11.10 Web admin: Envio settings and catalog
- **Goal:**
  - Configurações › Envio:
    - "Conectar Melhor Envio" (owner), its state and "Reconectar";
    - "Endereço de envio";
    - "Tabela de frete" (rules, regions, "Grátis acima de").
  - Catálogo item and kit forms: "Peso e medidas" (on a kit: "Deixe em branco para usar os itens do kit.").
  - "Declarar o valor dos produtos" in Configurações › Envio.
  - Hoje: "Reconecte o Melhor Envio".
  - Desktop and 390 × 844.
- **Model:** sonnet. The design system and wording hold the design.
- **Files:** `web/apps/admin/src/features/{configuracoes,catalogo,hoje}/`, `web/packages/api` (regenerated types).
- **Tests:** component and unit tests; MSW from the contract; Playwright at phone size.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 11.1 (builds against MSW); merges after 11.9.

### 11.11 Web admin: orders and Compras
- **Goal:**
  - Novo pedido and Alterar pedido: "Calcular frete" with the options; picking one fills Frete; after a line change, "Os itens mudaram. Recalcular frete?".
  - Pedido:
    - "Comprar etiqueta" (CPF when the carrier needs it, "Chave da nota fiscal"), "Imprimir etiqueta", "Cancelar etiqueta";
    - "Código de rastreio" with "Copiar código" and "Abrir site da transportadora";
    - the events;
    - "Marcar como entregue" with optional carrier and code;
    - label cost for the owner only.
  - Compras and Receber itens: carrier and code on "Marcar como em trânsito".
  - Hoje: "postado, mas ainda em {status}".
- **Model:** sonnet.
- **Files:** `web/apps/admin/src/features/{pedidos,compras,hoje}/`.
- **Tests:** component tests; Playwright desktop and phone.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 11.1; merges after 11.9.

### 11.12 Web store page and client area
- **Goal:**
  - "Calcular frete" by CEP on the item and kit detail and in the cart (the same route and cache).
  - Checkout with Entrega: "CEP" → the options (price, carrier, "Chega em até {n} dias úteis depois de enviado"); "Frete a combinar com a loja" when the store has no source.
  - The Resumo shows the frete outside the sinal.
  - Acompanhar pedido and Minhas encomendas: carrier, code, "Copiar código", carrier link, events.
  - Every style (Padrão, Custom, Clássica, Esportiva) through the shared composition.
- **Model:** sonnet.
- **Files:** `web/apps/store/`, `web/packages/storefront/`.
- **Tests:** component tests; Playwright desktop and phone; a visibility check that no label cost or supplier code appears.
- **Reviewers:** `web-reviewer`, `tenancy-security-reviewer` (store page, tracking, client area).
- **Depends on:** 11.1; merges after 11.9.

### 11.13 Docs
- **Goal:**
  - `docs/architecture.md`: the context in section 4, the schema in section 7, the worker jobs, the external dependency.
  - `deploy/README.md`: env vars and the Melhor Envio app registration.
  - `CLAUDE.md` glossary from ADR 0038.
  - Build-plan boxes.
- **Model:** sonnet.
- **Depends on:** 11.9.

### 11.14 Real stack and the sandbox, close
- **Goal:**
  - Run the whole flow on `make stack-up` against the Melhor Envio sandbox: connect, quote on the store page, place, deposit, buy a label from the sandbox balance, webhook or poll to posted and delivered, a supplier code in Compras.
  - Desktop and 390 × 844.
  - Close the milestone in this plan and in `docs/build-plan.md`.
- **Model:** opus, with a sonnet subagent for the Playwright specs.
- **Depends on:** everything above. Without the sandbox credentials it runs against the fake provider and leaves the real-sandbox run as the one pending box. Webhooks need a public URL, so a local sandbox run polls.

## Step table

| Step | Goal | Model |
| --- | --- | --- |
| 11.1 | Code design, wording, contract | opus |
| 11.2 | `domain/shipping` | opus |
| 11.3 | Catalog, order (sinal without frete), purchasing domain changes | opus |
| 11.4 | Migration, RLS, store and webhook functions | opus |
| 11.5 | `app/shipping` | opus |
| 11.6 | Order, storefront, purchasing, catalog, client area use cases | opus + sonnet |
| 11.7 | Melhor Envio adapter | sonnet, Opus review |
| 11.8 | Postgres, cipher, Redis adapters | sonnet + opus (cipher) |
| 11.9 | HTTP, wiring, worker jobs | opus + sonnet |
| 11.10 | Admin: Envio settings, catalog package | sonnet |
| 11.11 | Admin: orders, labels, Compras | sonnet |
| 11.12 | Store page checkout, tracking, Minhas encomendas | sonnet |
| 11.13 | Docs | sonnet |
| 11.14 | Real stack with the sandbox, close | opus |

## How the session runs (the user's answers, 2026-12-03)

| # | Question | Answer |
| --- | --- | --- |
| R1 | Delivery | **One commit and one PR** for the whole milestone, on `feat/m11-shipping`, holding this plan and ADR 0038 too |
| R2 | Models | The main session orchestrates and reviews; **Sonnet subagents** build; **Opus subagents only for critical work**: the migration and RLS (11.4), token encryption, the OAuth callback and the webhook signature, and the security review |
| R3 | Sandbox | Build without it; 11.14's real-sandbox run stays pending until the user sends the credentials |
| R4 | Contact email | `MELHOR_ENVIO_CONTACT` from the environment, required when `MELHOR_ENVIO_ENABLED` is on |
| R5 | Shared files | The session edits `main.go`, `router.go`, `openapi.yaml`, the migrations, the CLAUDE.md glossary and `docs/architecture.md` itself |
| R6 | Commit and PR | Made as soon as `make lint test` and `make test-integration` pass, without asking again |
| R7 | Merge | Claude merges once CI is green and no reviewer finding is blocking |

The product answers are in ADR 0038's table. Nothing is left to ask. If something comes up that neither covers, the session takes the option that keeps the dependency rule, tenant isolation and testability, records it as an amendment to ADR 0038, and carries on. It stops only for a decision that can't be undone and could reasonably go either way.

- **Order of work:** 11.1 first (code design, wording, contract). Then the backend in dependency order (11.2 → 11.9), with the web steps (11.10–11.12) started once 11.1 is written, against MSW. 11.13 and 11.14 close.
- **Subagents** run in worktrees branched from `feat/m11-shipping`. Each gets its step's section of this plan and the code design, and the `/build-step` instructions. The main session reviews what comes back and folds it into the one branch.
- **Validation before the commit:** `make lint test`, `make test-integration`, the API e2e, and the Playwright specs at desktop and 390 × 844 against `make stack-up`.
- **Reviewers** run on the whole diff before the commit: `go-reviewer`, `web-reviewer`, and `tenancy-security-reviewer`.
- **CI workflow edits** (`.github/workflows/`) and production secrets still wait for the user. None is expected.
