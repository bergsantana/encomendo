# Milestone 7 — Store page

Written 2026-11-28 on Opus with `/plan-milestone 7`, against `main` at `ff036dc`. Build each step with `/build-step 7.<n>`.

Goal (build plan): a client opens `{slug}.encomendo.com.br`, builds an order, pays the deposit and follows it, without needing an account.

- Decisions: ADR 0033.
- Code design: `docs/plans/m7-code-design.md`, written in this plan's PR (the user asked for the architecture and code design with the plan). Step 7.1 writes only the contract from it.
- Wording: "Milestone 7 screens" in `docs/product/design-document.md`, drafted in this PR for the user's review.

## Result (2026-11-29)

**Closed but for the device walkthrough and the production certificate.** Steps 7.1 to 7.20 are merged. The build plan's M7 section is 11 of 13. The two boxes left are partial:
- the builder at phone size waits only for the Android shell walkthrough on a device, as M3.5's to M6's do;
- the wildcard certificate waits for the user's Cloudflare token, DNS records and approval of the workflow edits.

| PR | Steps | What it holds |
| --- | --- | --- |
| #112 | plan, 7.21 | This plan, the code design, ADR 0033, the M7 wording |
| #113 | 7.1 | The contract, marked `x-unserved` |
| #114 | 7.2–7.4 | `domain/portal`; client sign-in codes, Google claims, client families, `Scope.Store` and `RequireStore`; store page orders in `domain/order` |
| #115 | 7.15 | The web API clients and `packages/storefront` |
| #116 | 7.5 | Migrations 0020 and 0021: the store scope fence, the store functions, the client views, the `encomendo_store_fn` role |
| #117 | 7.6 | Client sign-in use cases |
| #118 | 7.16 | The store page, Monte o seu and checkout |
| #119 | 7.18–7.19 | Página da loja, the store's words, store page orders on Pedidos and Hoje |
| #120 | 7.17 | Tracking, client sign-in and Minhas encomendas |
| #121 | 7.10 | Client sign-in adapters: Postgres, Redis, Google, SMTP |
| #122 | fix | Async waits with room under CI load, and three real test races |
| #123 | 7.7–7.9, 7.11 | `app/portal`, the catalog's store reads, the order's store paths, `app/storefront`, `app/clientarea`, migration 0022, the store repositories and the inproc adapters |
| #124 | 7.12 | Client sign-in routes, `/me`, the store page middleware |
| #125 | 7.13 | The store page, portal and client area routes; visibility tests; the API e2e |
| #126 | 7.14 | Wildcard TLS, the SSI head, CSP and log masks (the workflow edits held back) |
| this PR | 7.20 | The real-stack specs at desktop and phone size, and the close |

**What changed from the plan**

- **The store scope is marked in the database.** A design review before any code found the store page's scope indistinguishable from invitation and sign-up scopes, so `app.store` and a deny-by-default fence were added. That came with:
  - a dedicated `encomendo_store_fn` role for the store functions;
  - client reads only through column-restricted views (ADR 0033).
- **Reviews changed several rules:**
  - Unlinking an order rotates its tracking link.
  - Client emails are ASCII only.
  - Every untrusted Google email needs a code first, and `googleLink` is an opaque single-use token.
  - No tracking token travels in a URL query; a claim intent stays in the store's own tab storage.
  - Store page orders take a kit's own days (0022).
  - The store's PIX key and WhatsApp reach Minhas encomendas through the `client_orders` view.
- **Regrouped:**
  - 7.15 shipped alone, so the web steps could run in parallel.
  - PR E carried 7.7–7.9 and 7.11.
  - 7.10 and 7.6 shipped apart.
  - A test-flake PR (#122) was added.

**For the user**

- **Before the release that carries M7:**
  - create the `encomendo_store_fn` role in production (deploy/README.md);
  - set `GOOGLE_CLIENT_ID` (the API refuses to start without it), `BASE_DOMAIN` and `CLOUDFLARE_API_TOKEN`;
  - add the `*` and apex DNS records (DNS only);
  - approve the workflow edits on `feat/m7-deploy-ci`.
- **Product questions the real stack raised (not decided):**
  - After the sinal, the tracking page keeps "Aguardando o sinal" as the current step until staff move the status. The sinal releases the order but doesn't move its status; the page shows the paid amount and the date.
  - With the Genérico words, the swap sheet reads "a soma das itens". The "das {peças}" pattern only fits a feminine word.
- **Open:** whether store page photos should get their own rate-limit rule. They share the store page's 600 per 10 minutes per IP.

**Follow-ups:**
- staff emails still accept non-ASCII addresses (ADR 0033);
- "Ver tudo" on the "Serve em" step is pressed before the client answers;
- the store app's `settle()` helper waits a fixed 20 ms.

**Pending: the Android shell walkthrough.** On a physical phone over `adb`: the builder and its preview, and opening a store page link outside the app.

## Blocked

Nothing. ADR 0023 answered every question in `docs/architecture.md` section 12 that milestone 7 touches:

- payments are recorded by hand, so the store page shows a PIX key and takes no payment;
- the store page is a Vite SPA with server-set meta tags;
- there are no custom domains;
- the status lists are presets.

Plans and billing (section 12) don't touch the store page.

## The user's answers (2026-11-28)

| # | Question | Answer |
| --- | --- | --- |
| Q1 | How does the client pay the sinal? | The confirmation shows the sinal, the store's PIX key (a new setting, with a copy button) and a `wa.me` button to the store with the order number. Staff record the deposit by hand |
| Q2 | A store page order with "Liberar compras antes do sinal" on? | Always waits for the sinal: nothing bought, reserved or queued until staff record it or the owner releases. The setting applies to staff orders |
| Q3 | Spam? | Rate limits per IP and per phone, plus a honeypot. No third party |
| Q4 | Entrega? | Entrega (address typed) or Retirada. Entrega shows "Frete a combinar"; staff add the frete before the sinal; the sinal shown leaves it out |
| Q5 | Templates? | Genérico, Motos, Energia solar, Móveis planejados |
| Q6 | Applying a template? | Words and look at once. Categories and the "Serve em" field are added only if missing, never renamed or removed. The status list is suggested, not applied. No sample kits |
| Q7 | When is the page live? | "Loja em preparação" until the owner publishes. A switch takes it offline |
| Q8 | Brand colour? | A fixed palette of about ten swatches, each AA with white |
| Q9 | Stock items in Monte o seu? | On hand yes or no for the cart's quantity ("Pronta entrega"), rate-limited. The promise is set again at the sinal |
| Q10 | Client emails? | One confirmation after placing (optional email, or the account's): number, total, sinal, PIX key, tracking link. Nothing else |
| Q11 | Unpaid orders? | Never cancelled automatically. Hoje lists them |
| Q12 | A reserved item on the tracking page? | "Separado para você". Bought: "A caminho" → "Pronto". In-house: "Em produção" → "Pronto" |
| Q13 | "Serve em" first? | Yes, skippable, when the store marks a field "Filtro da página" |
| Q14 | Store information? | Short description, WhatsApp button, pickup address, opening hours, and up to 5 fields of the store's own (Claude read these as title + text pairs; to confirm in this PR) |
| Q15 | Claiming an order that is in another account? | The first claim wins; the store can unlink |
| Q16 | How does the session run? | Like M6 (below) |

## How the session runs

The whole milestone runs in **one session, without stopping to ask**. Every product question is answered above or settled in ADR 0033. If something comes up that neither covers, the session takes the option that keeps the dependency rule, tenant isolation and testability, writes it down as an amendment to ADR 0033, and carries on. It stops only for a decision that can't be undone and could reasonably go either way.

- **Models.**
  - The main session runs on Opus (`claude --model opus`) and builds the opus steps itself.
  - It gives each sonnet step to a subagent with `model: sonnet` and `isolation: worktree`. The subagent gets that step's section of this plan and of the code design, and the `/build-step` instructions.
  - The main session reviews what comes back before it goes into the PR, and pushes the agent branches.
- **PRs.** Eleven, in order.
  - Each PR is green on its own: `make lint test`, plus `make test-integration` when adapters change.
  - Each runs every reviewer its steps list and ticks its boxes in `docs/build-plan.md`.
  - Claude merges it once CI is green and the reviewers find nothing blocking (Q16).
  - The next PR branches from the updated `main`.

| PR | Steps | Branch | Runs on |
| --- | --- | --- | --- |
| A | 7.1 contract | `feat/m7-contract` | Opus |
| B | 7.2–7.4 domain | `feat/m7-domain` | 7.2 Sonnet subagent; 7.3 and 7.4 Opus, in parallel |
| C | 7.5 migrations, RLS, store functions | `feat/m7-migrations` | Opus |
| D | 7.6, 7.10 client sign-in (app, auth adapter, identity repository) | `feat/m7-client-auth` | Opus |
| E | 7.7–7.9, 7.11 portal, catalog, inventory, order, storefront, client area, repositories | `feat/m7-app` | 7.8 Opus; 7.7, 7.9, 7.11 Sonnet subagents after it, with Opus review of the inproc ports |
| F | 7.12, 7.13 HTTP, middleware, wiring, visibility, e2e | `feat/m7-http` | 7.12 Opus; 7.13 Sonnet |
| G | 7.14 deploy | `feat/m7-deploy` | Sonnet, with Opus review of the Caddyfile, CSP and SSI |
| H | 7.15, 7.16 web API, storefront package, store page and checkout | `feat/m7-web-store` | Sonnet subagent, started once A is merged, alongside B–G |
| I | 7.17 tracking, client login, Minhas encomendas | `feat/m7-web-tracking` | Sonnet subagent, after H |
| J | 7.18, 7.19 admin Página da loja, words, order and Hoje changes | `feat/m7-web-admin` | Sonnet subagent, after H |
| K | 7.20 real stack, phone, close | `feat/m7-close` | Opus, with a Sonnet subagent for the Playwright specs |

H, I and J build against MSW from the contract, so they don't wait for the backend; K checks them against the real stack. A web PR that sends a field the server doesn't take yet merges only after F, since the backend DTOs refuse unknown fields.

- **CI workflow edits** (`.github/workflows/`) still need the user's yes. 7.14 needs one:
  - `release.yml` builds the Caddy image;
  - `web.yml`'s e2e job also builds the store app.
  - The step writes both into its PR description and carries on. The user makes the edit, or says yes.
- **Production secrets.** 7.14 documents them, and the user creates them before the release that carries M7:
  - `CLOUDFLARE_API_TOKEN` (DNS edit, one zone);
  - `GOOGLE_CLIENT_ID` (authorized origin `https://conta.encomendo.com.br`);
  - `BASE_DOMAIN`;
  - the wildcard DNS record;
  - the `encomendo_store_fn` role, created once in the production database before the release that carries `0021` (7.5 writes the statement in `deploy/README.md`).
- **Android shell walkthrough.** KVM is still blocked. 7.20 proves phone size at 390 × 844 in Playwright, and the device walkthrough stays pending with M3.5's to M6's. The portal builder's phone box stays partial for the shell half only.

## Decisions in this plan

ADR 0033 records them. The short form:

- **Directions:**
  - storefront → portal, catalog, order, tenancy;
  - clientarea → order, portal;
  - portal → catalog, tenancy;
  - order → catalog (`StoreLines`, `Sourcing`) and inventory (`AvailableForStore`).
  - Order knows nothing of portal or storefront. No cycle.
- **One write path.** `apporder.ForStorefront.Place` uses the same build, price and date code as `Create`, with `Origin: store`.
- **The store page scope** is `{TenantID}` with no principal or a client principal. `authz.RequireStore` guards every store use case. A staff token on a store route is `401`.
- **The database enforces it:**
  - the store scope is marked (`app.store`), and a deny-by-default fence refuses it every table outside an allow-list, the global identity tables included;
  - orders, lines and items take only a brand-new store order from it; payments and customers are staff-only;
  - `SECURITY DEFINER` store functions owned by a `NOLOGIN` role, `encomendo_store_fn`, answer its one-fact questions (slug, customer by phone, stock yes or no, started units, the order for a token, claim, unlink);
  - a trigger keeps `client_account_id` for those functions;
  - clients and the store page read orders only through three column-restricted views.
- **The sourcing snapshot** of a store order is taken at the first staff save.
- **Client reads** come from one read model over the `client_orders`, `client_order_items` and `client_order_payments` views (no expected date, check, raw status, address, contact or tracking hash).
- **Client accounts:**
  - email code like the reset code, with per-IP budgets;
  - Google on `conta.{base}` only, with a nonce, linking by email only for Google-vouched addresses;
  - a `__Secure-` client cookie on the base domain;
  - `Origin` required.
- **Photos** through `GET /store/photos/{id}` → 302 to a signed URL, only for published catalog photos and the store's branding.
- **Meta tags** through an nginx SSI include of `GET /store/head`.
- **Templates** are a seeded global table. `storefronts` is one row per store, with `jsonb` sections and information; the architecture's `storefront_sections` table is dropped.
- The slug and its reserved words stay in `domain/tenancy`.

## Ownership

This session is the only milestone 7 session. It owns `backend/cmd/api/main.go`, `backend/internal/adapter/http/router.go`, `docs/api/openapi.yaml` and the migrations folder. If parallel sessions start:

- 7.1 owns `openapi.yaml` (later changes go through 7.12 and 7.13);
- 7.5 owns the migrations;
- 7.12 owns `router.go` and `main.go`;
- 7.14 owns `deploy/`.

## Steps

| Step | Goal | Model |
| --- | --- | --- |
| 7.1 | The M7 contract in `openapi.yaml` from the code design, marked `x-unserved` | opus |
| 7.2 | `domain/portal`: storefront, template, palette, sections, information, PIX key, photo keys | sonnet |
| 7.3 | `domain/identity` login code, Google claims and client families; `domain/tenancy` reserved slugs; `authz.RequireStore` | opus |
| 7.4 | `domain/order`: origin, placed contact, pending sourcing, client state, unlink; `Purchasable` for store orders | opus |
| 7.5 | Migrations `0020_portal`, `0021_store_orders`: templates seed, storefronts, policy split, store functions, trigger, client view, RLS tests | opus |
| 7.6 | `app/identity`: email code, Google, client refresh and logout, profile | opus |
| 7.7 | `app/portal` and the `app/catalog` additions (`StoreLines`, `Sourcing`, photos, seeding) | sonnet |
| 7.8 | `app/order` `ForStorefront` and `ForClients`, `ensureSourcing`, unlink, Hoje; `app/inventory` `AvailableForStore` | opus |
| 7.9 | `app/storefront` and `app/clientarea` | sonnet |
| 7.10 | `adapter/auth/google.go`, the login code key, `notify` login code email; identity Postgres for client accounts, codes and families | opus |
| 7.11 | `adapter/postgres`: portal repository, order store paths and client reads, store function calls; contract suites | sonnet |
| 7.12 | Middleware (`storefront`, `OptionalClient`, `CrossOriginSelf`), client auth and `/me` routes, rate limits, wiring | opus |
| 7.13 | Store, portal and admin handlers, photo redirect, head fragment, order confirmation email, visibility tests, API e2e | sonnet |
| 7.14 | Deploy: Caddy with Cloudflare DNS-01, wildcard site, nginx SSI and CSP, compose, env, README | sonnet |
| 7.15 | Web `packages/api` (store, client auth, me, portal, order changes) and `packages/storefront` | sonnet |
| 7.16 | Store app: page, "Serve em" step, Kits prontos, Monte o seu, cart, checkout, confirmation | sonnet |
| 7.17 | Store app: tracking, claim, client login, Minhas encomendas, `conta` host | sonnet |
| 7.18 | Admin Página da loja (builder and preview) and the store's words | sonnet |
| 7.19 | Admin changes: Pedidos "Da loja", the order screen's store block and Desvincular, Hoje | sonnet |
| 7.20 | Real stack at desktop and phone, the "Done when" order, close the milestone | sonnet |
| 7.21 | pt-BR wording for the store page, client login, emails and Página da loja | done in the plan PR |

**Order.**

- 7.1 first.
- 7.2, 7.3 and 7.4 are pure and run in parallel once 7.1 is merged.
- 7.5 needs 7.2–7.4.
- 7.6 and 7.10 need 7.3 and 7.5, and land together as PR D.
- 7.8 needs 7.4 and 7.5. 7.7 needs 7.2 and 7.5, and its `StoreLines` and `Sourcing` serve 7.8. They are built as 7.7's catalog part first, then 7.8, then the portal part. 7.9 needs 7.7 and 7.8. 7.11 needs 7.7–7.9.
- 7.12 needs 7.6, 7.10 and E. 7.13 needs 7.12. 7.14 needs 7.13.
- On the web side:
  - 7.21 is done in the plan PR;
  - 7.15 starts once 7.1 is merged;
  - 7.16 to 7.19 follow 7.15 against MSW;
  - 7.20 checks them against the real stack after 7.14.

**Models.** Steps marked opus need `/model opus` or `claude --model opus`: 7.1, 7.3, 7.4, 7.5, 7.6, 7.8, 7.10 and 7.12. `/build-step 7.<n>` builds a sonnet step.

**Phone size.** The store app is phone first (16–17 px text, 48 px controls), and every store screen is checked at 390 × 844 and at desktop. The admin builder follows `web/CLAUDE.md`, Phone layouts.

---

### 7.1 Contract

- **Goal:** write the M7 part of `docs/api/openapi.yaml` from code design section 5, marked `x-unserved: "7.12"` or `"7.13"`. Regenerate `web/packages/api/src/types` (`make api-types`). Ticks: none (the HTTP boxes tick in 7.13).
- **Model:** opus. It fixes the client-tier schemas with `additionalProperties: false`, so it fixes what a client can ever receive.
- **Skill:** none. `/new-endpoint`'s contract section is the checklist for each operation.
- **Files and owner:** `docs/api/openapi.yaml` (owned here), `web/packages/api/src/types`.
- **Contract:**
  - tags `store`, `client-auth`, `me` and `portal`;
  - the operations of code design 5.2, the problem codes of 5.3, and the changed order, Hoje and list schemas;
  - `TrackingOrder` replaced by `ClientOrder`;
  - `StorePage`, `StoreCatalog` with photo URLs, `StoreQuote`, `StorePlacedOrder` and `Pix`;
  - the admin `Storefront`, `Template` and `StoreWords`.
- **Tests:** none (contract). `make api-types` and `web.yml`'s contract check pass.
- **Reviewers:**
  - `tenancy-security-reviewer`: no internal field in any store, tracking or `/me` schema; the claim and photo operations; the cookie and origin notes;
  - `web-reviewer`: the generated types.
- **Depends on:** nothing.

### 7.2 `domain/portal`

- **Goal:** code design 1.4. Ticks: part of "`domain/portal`" (the box ticks with 7.3's slug change).
- **Model:** sonnet. The code design holds the types and rules.
- **Skill:** `/new-bounded-context` as the layout reference (its app and adapter parts come in 7.7 and 7.11).
- **Files:** `backend/internal/domain/portal/`.
- **Tests (domain):** the 1.4 list, with `FuzzParsePixKey`.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 7.1.

### 7.3 Identity, tenancy and `RequireStore`

- **Goal:** code design 1.1–1.3 and 3.1. Ticks: the reserved words part of "`domain/portal` … subdomain (reserved words blocked)", with 7.2.
- **Model:** opus. Auth codes, client families and the store page guard.
- **Files:** `backend/internal/domain/{shared,identity,tenancy}/`, `backend/internal/app/shared/authz/`.
- **Tests (domain, app):** the 1.2 and 3.1 lists; the reserved slugs test across Go and `site.ts`.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 7.1.

### 7.4 `domain/order`

- **Goal:** code design 1.5. Ticks: none alone; it serves 7.8.
- **Model:** opus. The store order's rules and the client state are the client-visibility edge.
- **Files:** `backend/internal/domain/order/`, `internal/testkit`.
- **Tests (domain):** the 1.5 list, every preset workflow.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (client state).
- **Depends on:** 7.1.

### 7.5 Migrations

- **Goal:** `0020_portal.sql` and `0021_store_orders.sql` as code design section 2. Ticks: "Portal migration with the niche template seed (templates are data)".
- **Model:** opus. Schema, RLS and `SECURITY DEFINER` functions.
- **Skill:** `/new-migration`.
- **Files and owner:** the migrations folder (owned here); `test/integration/rls/m7_test.go`; `deploy/postgres/{init.sql,init-prod.sh}` and `deploy/README.md` for the `encomendo_store_fn` role; `backend/internal/adapter/postgres/tx.go` and `internal/app/shared` for `app.store`.
- **First,** confirm:
  - that the worker and every store page path read no `customers` row (grep and `TestDailyCheck_*`);
  - that no tenant's slug is in the new reserved list;
  - that nothing reads `orders.tracking_token_hash`, so its SELECT grant can go.
  - Then write the fence's allow-list once, in the migration, and generate the policies from it.
- **Tests:**
  - RLS: the 2.2 list, the `pg_class` fence test first;
  - migrations up, down, up;
  - the template seeds parse (`TestParseTemplate_Seeds`);
  - `TestClientOrderItems_MatchesClientStateOf`.
- **Reviewers:** `tenancy-security-reviewer` (the fence and its allow-list, each function line by line, the `encomendo_store_fn` grants and policies, the trigger, the views' columns), `go-reviewer`.
- **Depends on:** 7.2–7.4.

### 7.6 `app/identity`: client sign-in

- **Goal:** code design 3.2. Ticks: the app part of "Client accounts: email code and Google sign-in …, `app/clientarea`, `/api/v1/me/*`, SMTP notifier" (the box ticks in 7.13).
- **Model:** opus. Tokens, codes and families.
- **Files:** `backend/internal/app/identity/` with its fakes.
- **Tests (app with fakes):** the 3.2 list.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 7.3, 7.5.

### 7.7 `app/portal` and the catalog additions

- **Goal:** code design 3.3 and 3.4. Ticks: the portal part of "`app/portal` and `app/storefront` …".
- **Model:** sonnet. The ports and rules are written.
- **Skill:** `/new-bounded-context` for `app/portal`.
- **Files:** `backend/internal/app/portal/`, `backend/internal/app/catalog/` (`store_lines.go`, `sourcing.go`, `store_photo.go`, `seed.go`), fakes.
- **Tests (app with fakes):** the 3.3 and 3.4 lists.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (`StoreLines`, `StorePhoto`).
- **Depends on:** 7.2, 7.5. The catalog part is built first, because 7.8 uses it.

### 7.8 `app/order` and `app/inventory` for the store page

- **Goal:** code design 3.5 and 3.6. Ticks: the order part of "`app/portal` and `app/storefront`: catalog, kits, Monte o seu preview …, place order, track by token".
- **Model:** opus. The one write path, the scope, the client read model, and the sourcing deferral.
- **Files:** `backend/internal/app/order/` (`store.go`, `store_place.go`, `client_reads.go`, `sourcing.go`, `today.go`), `backend/internal/app/inventory/store.go`, fakes.
- **Tests (app with fakes):** the 3.5 and 3.6 lists. The existing `Create`, `Quote` and Hoje tests still pass.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 7.4, 7.5, 7.7's catalog part.

### 7.9 `app/storefront` and `app/clientarea`

- **Goal:** code design 3.7 and 3.8. Ticks: the rest of "`app/portal` and `app/storefront` …" (the box ticks in 7.13).
- **Model:** sonnet.
- **Skill:** `/new-bounded-context` for both.
- **Files:** `backend/internal/app/storefront/`, `backend/internal/app/clientarea/`, fakes.
- **Tests (app with fakes):** the 3.7 and 3.8 lists, `TestViews_HaveNoInternalFields` included.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 7.7, 7.8.

### 7.10 Auth and identity adapters

- **Goal:** code design 4.2, 4.3 (login code), and the identity part of 4.1. Ticks: the adapter part of "Client accounts …".
- **Model:** opus. Google token checks, the JWKS cache and client families in SQL.
- **Files:**
  - `backend/internal/adapter/auth/{google.go,email_code.go,testdata/}`;
  - `adapter/notify/smtp.go`;
  - `adapter/postgres/identity_repo.go` and models;
  - `test/contract/{client_accounts,login_codes}.go`.
- **Tests:**
  - auth (the 4.2 list);
  - contract against the fakes and Postgres;
  - integration for client families (refresh reuse revokes; a staff hash never finds a client token, or the reverse);
  - the login code email's text.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 7.3, 7.5, 7.6.

### 7.11 Postgres for the store page

- **Goal:** code design 4.1 (all but identity) and the inproc adapters of 4.4. Ticks: none alone.
- **Model:** sonnet. The SQL and the allow-lists are written.
- **Files:**
  - `backend/internal/adapter/postgres/{portal_repo.go,order_client_reads.go,order_repo.go,customer_repo.go,inventory_repo.go,tenancy_repo.go}`;
  - `adapter/inproc/*`;
  - `test/contract/{portal_repository,order_store_reads}.go`.
- **Tests:** contract against the fakes and Postgres; the 4.1 integration tests, `TestClientReads_SelectNoInternalColumn` included.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 7.7–7.9.

### 7.12 Middleware, client auth routes and wiring

- **Goal:** code design 5.1, the client auth and `/me` routes of 5.2, the rate limits of 5.5, and `main.go`. Ticks: "`adapter/http/middleware/storefront.go`: tenant from the Host subdomain, and a test that store page routes attach client principals only …".
- **Model:** opus. The Host resolution, the token audience on store routes, the client cookie and the origin check.
- **Files and owner:**
  - `backend/internal/adapter/http/middleware/{storefront.go,authn.go,crossorigin.go}`;
  - `handler/{client_auth.go,clientcookie.go,me.go}`;
  - `ratelimit/`;
  - `router.go` and `cmd/api/main.go` (owned here);
  - `platform/config` (`BASE_DOMAIN` derived from `STORE_ORIGIN_TEMPLATE`, `GOOGLE_CLIENT_ID`, `GOOGLE_JWKS_URL`);
  - ADR 0021's table.
- **Tests (HTTP):**
  - the 5.1 list;
  - every client auth operation (status codes, cookie attributes, `Cache-Control: no-store`);
  - `/me` with a staff token is `401`, and an admin route with a client token is `401`;
  - the rate-limit numbers pinned to ADR 0021.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 7.6, 7.10, PR E.

### 7.13 Store and portal handlers, visibility, e2e

- **Goal:** the rest of code design 5.2–5.6 and the confirmation email of 4.3. Ticks:
  - "`domain/portal` …", "`app/portal` and `app/storefront` …" and "Client accounts …", with the earlier steps;
  - "Client-visibility tests across the whole store page, tracking and client area surface";
  - "Serve photos publicly for published items and kits …".
- **Model:** sonnet. The routes and tests are listed.
- **Skill:** `/new-endpoint` for each operation.
- **Files:**
  - `backend/internal/adapter/http/handler/{storefront.go,store_photo.go,store_head.go,portal.go}`;
  - `dto/`;
  - order handler changes;
  - `adapter/notify`;
  - `adapter/inproc` wiring through `router.go` and `main.go` (the 7.12 owner hands them over);
  - `test/e2e/store_test.go`.
  - `x-unserved` marks come off.
- **Tests:**
  - HTTP for every operation against `openapi.yaml`;
  - the 5.4 visibility tests;
  - the e2e of 5.6;
  - `TestStoreHead_Escapes`.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 7.12.

### 7.14 Deploy

- **Goal:** code design section 7. Ticks: "Wildcard DNS and TLS for `*.encomendo.com.br` (Cloudflare DNS, Caddy DNS-01 with the Cloudflare module, ADR 0023)". The box ticks partially: built and checked on the local stack, while the production certificate waits for the user's token and DNS record.
- **Model:** sonnet, with Opus review of the Caddyfile, the CSP and the SSI.
- **Files and owner:**
  - `deploy/caddy/{Dockerfile,Caddyfile}`;
  - `deploy/web/nginx.conf.template`;
  - `deploy/web.Dockerfile` if needed;
  - the compose files, `prod.env.example`, `deploy/README.md` (owned here);
  - `web/apps/store/index.html` (the SSI line).
- **Tests:**
  - `caddy validate` on the new Caddyfile in a container;
  - on the compose stack, `curl -H 'Host: loja-teste.localhost'` on `/` shows the store's `<title>` and `og:` tags, and an unknown host shows Encomendo's;
  - the CSP header on a store host and on `conta`.
- **Reviewers:** `tenancy-security-reviewer` (CSP, SSI injection, the `volta` check, log masks), `go-reviewer` for any Go touched.
- **Depends on:** 7.13.

### 7.15 Web API and the storefront package

- **Goal:** code design 6.1 and 6.2. Ticks: none alone.
- **Model:** sonnet.
- **Files:** `web/packages/api/src/{store,clientAuth,me,portal}.ts` with tests; order and Hoje changes; `web/packages/storefront/` (new); `web/apps/store/src/site.ts` reserved list.
- **Tests (web):**
  - Vitest per client: each call's path, method and body, problem mapping, anonymous calls, the client session's refresh-once;
  - component tests for each storefront component;
  - the palette AA test.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 7.1.

### 7.16 Store page and checkout

- **Goal:** code design 6.3 for the page, the "Serve em" step, Kits prontos, kit detail with swaps and options, Monte o seu, the cart, Finalizar and Pedido feito. Ticks: "Kits prontos, Monte o seu with live price, deposit and date, checkout, tracking …" (with 7.17).
- **Model:** sonnet. The wording is written.
- **Files:** `web/apps/store/src/` (router, stores, `features/{kits,monte-o-seu,checkout}`, sections).
- **Tests (web):**
  - Vitest for the cart store (debounced quote, changed-quote refusal, `sessionStorage` per store, the replay answer) and each view;
  - Playwright mock `store-order.mock.spec.ts` at desktop and 390 × 844.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 7.15.

### 7.17 Tracking, client login, Minhas encomendas

- **Goal:** code design 6.3 for `/p/:token`, claim, Entrar (email code; Google through `conta`), Minhas encomendas and the `conta` host. Ticks: the tracking half of the 7.16 box, and "Optional login and Minhas encomendas across stores, also at `conta.encomendo.com.br`".
- **Model:** sonnet.
- **Files:** `web/apps/store/src/features/{tracking,login,minhas-encomendas}/`, `stores/client.ts`.
- **Tests (web):**
  - Vitest (the claim outcomes, the session restored on load, the `volta` check, the code errors with attempts left);
  - Playwright mock `store-tracking.mock.spec.ts` and `store-login.mock.spec.ts` at both sizes.
- **Reviewers:** `web-reviewer`, `tenancy-security-reviewer` (token handling in the browser: memory only, no token in a URL but `/p/`, `volta`).
- **Depends on:** 7.15, 7.16's router.

### 7.18 Admin Página da loja and words

- **Goal:** code design 6.4: `features/portal`, the preview, the menu entry, and `words.ts` replacing `niche.ts`. Ticks: "Portal builder on web: template, logo, brand colour, cover photo, sections", and the web half of "The portal builder works at phone size, and its live preview … inside the Android shell".
- **Model:** sonnet.
- **Files:** `web/apps/admin/src/features/portal/`, `layouts/DashboardLayout.vue`, `router/`, `words.ts` and every `niche.montagem` use.
- **Tests (web):**
  - Vitest per tab (each error message, the confirmation dialogs, publish refused with nothing published);
  - Playwright mock `portal.mock.spec.ts` at desktop and 390 × 844.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 7.15.

### 7.19 Admin order and Hoje changes

- **Goal:** code design 6.4 for `pedidos` and `hoje`. Ticks: none alone; it serves "Done when".
- **Model:** sonnet.
- **Files:** `web/apps/admin/src/features/{pedidos,hoje}/`.
- **Tests (web):** Vitest for the badge, the filter, the store block, Desvincular, the sourcing note, the history kinds and the Hoje need; the M4 to M6 specs still pass.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 7.15.

### 7.20 Real stack and close

- **Goal:** the "Done when" on the real stack. Ticks: "A client places an order with no account, tracks it by link, and later adds it to Minhas encomendas", the phone box (partial for the shell), and the build plan's summary.
- **Model:** sonnet for the specs; the close on Opus.
- **Files:**
  - `web/e2e/{store-real.spec.ts,phone-store.spec.ts,portal.spec.ts}`;
  - `web/playwright.config.ts` (a store base URL; Node cannot resolve `*.localhost`, so the specs set the Host through a proxy or `--host-resolver-rules`);
  - this plan's Result section, `docs/build-plan.md`.
- **Tests:** Playwright on the compose stack:
  1. publish a store in the admin;
  2. place an order on its page at 390 × 844;
  3. open the tracking link;
  4. staff record the sinal;
  5. the tracking page moves;
  6. log in with an email code from Mailpit;
  7. claim the order;
  8. Minhas encomendas on `conta.localhost` lists it.
- **Reviewers:** `web-reviewer`, `tenancy-security-reviewer` on the milestone-wide diff (as M6's #109 pass).
- **Depends on:** everything above.

### 7.21 Wording

Done in the plan PR: "Milestone 7 screens" in `docs/product/design-document.md`. A step that needs a sentence not written there adds it to that section in its PR and says so.
