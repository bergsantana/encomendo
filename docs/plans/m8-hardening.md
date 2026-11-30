# Milestone 8 — Hardening

Written 2026-11-29 on Opus with `/plan-milestone 8`, against `main` at `48d7f95`. Build each step with `/build-step 8.<n>`.

Goal (build plan): every public route limited, events relayed, the store's changes visible to its managers, the whole product proven end to end on every client, data that survives losing the host, and names that sort the way Portuguese sorts them. Milestone 7's leftovers ("M7.5") are folded in.

- Decisions: ADR 0034 (amends ADR 0021's rate-limit table). A `tenancy-security-reviewer` pass over the design, before any code, changed seven points; ADR 0034's last section lists them.
- Code design: `docs/plans/m8-code-design.md`, written in this plan's PR, as the user asked for the architecture and code design with the plan.
- Wording: "Milestone 8 screens" in `docs/product/design-document.md`, drafted in this PR for the user's review, with the swap sheet's new sentence.

## Blocked

Nothing.

- None of the open questions in `docs/architecture.md` section 12 is touched:
  - payments stay by hand;
  - the store page stays a Vite SPA;
  - there are no custom domains;
  - the status lists stay presets.
- Plans and billing are still open and stay out of M8.

## The user's answers (2026-11-29)

| # | Question | Answer |
| --- | --- | --- |
| Q1 | M7.5 and M8? | Fold M7.5 into M8 |
| Q2 | The outbox's first handler? | Email staff on a store page order ("Novo pedido na página da loja") |
| Q3 | Who reads the audit? | Dono and Admin |
| Q4 | Cost, supplier, purchasing, stock and production tables? | Audit them; hide cost fields from anyone but the owner |
| Q5 | Retention? | 12 months for the audit log (relayed outbox events: 30 days), purged nightly |
| Q6 | Rate limits on "every public route"? | Ceilings everywhere: per user on admin and `/me` reads and writes, per IP on every route without a rule, and a route coverage test |
| Q7 | Backups? | WAL-G to a separate encrypted R2 bucket: continuous WAL, nightly base backup, restore to any minute of the last 14 days |
| Q8 | Load test? | k6 on the compose stack: p95 under 300 ms with no errors at 100 store page requests/s across 50 stores; written up in `docs/` |
| Q9 | Mutation testing? | gremlins, nightly, with a floor about 5 points under the first run; never on PRs. GORM stays the ORM |
| Q10 | Android shell smoke test? | A CI emulator job (nightly and manual) with UiAutomator, plus the phone walkthrough |
| Q11 | Which lists sort the pt-BR way? | Every name-sorted list |
| Q12 | Workflow edits? | The user runs `gh auth refresh -s workflow`; Claude opens the PRs, the user approves each |
| Q13 | Who gets the staff email? | A per-member switch in "Minha conta": on for the Dono, off for others |
| Q14 | Extras? | Client account deletion ("Excluir minha conta") only |
| Q15 | The backup drill? | Scripted against the local stack and written up; the user repeats it on the production host |
| Q16 | How the session runs? | Like M7 (below) |

The M7.5 answers of the same day still hold:

- the sinal, or the owner's release, moves a waiting order to its next status;
- the swap sheet says "Com esta troca o kit perde o desconto e passa a custar R$ …";
- store page photos get their own `store-photo` rule, about 3000 per 10 minutes per IP;
- staff emails are ASCII only, through `identity.ParseEmail` itself. Production has no real staff accounts yet;
- Claude rebases and opens `feat/m7-deploy-ci`, and the user approves it;
- a physical phone over `adb` (wireless debugging) walks M3.5 to M8 in one step. The user pairs the phone when the step comes.

## How the session runs

The whole milestone runs in **one session, without stopping to ask**. Every product question is answered above or settled in ADR 0034. If something comes up that neither covers, the session takes the option that keeps the dependency rule, tenant isolation and testability, writes it down as an amendment to ADR 0034, and carries on. It stops only for:

- a decision that can't be undone and could reasonably go either way;
- the user's approval of a workflow PR;
- the phone, in step 8.24.

**Models.**
- The main session runs on Opus (`claude --model opus`) and builds the opus steps itself.
- It gives each sonnet step to a subagent with `model: sonnet` and `isolation: worktree`. The subagent gets that step's section of this plan and of the code design, and the `/build-step` instructions.
- The main session reviews what comes back before it goes into the PR, and pushes the agent branches.

**PRs.**
- Each PR is green on its own: `make lint test`, plus `make test-integration` when adapters change.
- Each runs every reviewer its steps list and ticks its boxes in `docs/build-plan.md`.
- Claude merges it once CI is green and the reviewers find nothing blocking. **Workflow PRs (W1, W2) wait for the user's approval.**
- The next PR branches from the updated `main`.

| PR | Steps | Branch | Runs on |
| --- | --- | --- | --- |
| A | 8.1 contract | `feat/m8-contract` | Opus |
| B | 8.2–8.4 domain | `feat/m8-domain` | 8.2 and 8.4 Opus; 8.3 Sonnet subagent, in parallel |
| C | 8.5 migrations | `feat/m8-migrations` | Opus |
| D | 8.6–8.10 use cases, repositories, collation | `feat/m8-app` | 8.8 Opus; 8.6, 8.7, 8.9, 8.10 Sonnet subagents, with Opus review of the inproc ports and the relay repository |
| E | 8.11 worker: relay, staff email, purges | `feat/m8-worker` | Opus |
| F | 8.12, 8.13 rate-limit ceilings, handlers, wiring | `feat/m8-http` | Sonnet subagent, with Opus review of the middleware order |
| G | 8.14, 8.15 web admin and store app | `feat/m8-web` | Sonnet subagent, started once A is merged, alongside B–F |
| H | 8.16 API e2e journey | `feat/m8-e2e` | Sonnet subagent |
| I | 8.20, 8.21 load test, backups and the drill | `feat/m8-ops` | Sonnet subagent, with Opus review of the backup secrets and the Postgres image |
| J | 8.22 shell smoke test (code) | `feat/m8-shell-smoke` | Sonnet subagent |
| W1 | 8.17 the M7 deploy workflows | `feat/m7-deploy-ci` | Sonnet; **the user approves** |
| W2 | 8.18, 8.19, and the workflow halves of 8.20–8.22 | `feat/m8-workflows` | Sonnet; **the user approves** |
| K | 8.23 real stack, close | `feat/m8-close` | Opus, with a Sonnet subagent for the specs |
| L | 8.24 the phone walkthrough, M3.5–M8 | `feat/m8-device` | Opus, with the user's phone |

**Notes on the PRs:**
- W1 can be opened at any time. The user runs `gh auth refresh -s workflow` first, then Claude rebases `feat/m7-deploy-ci` on `main` and opens it.
- G builds against MSW from the contract. A web PR that sends a field the server doesn't take yet merges only after F, because the backend DTOs refuse unknown fields.
- W2 holds every new workflow and edit in one PR, after the scripts they run are merged (H, I, J). So the user approves the CI changes once.

## Ownership

This session is the only milestone 8 session. It owns `backend/cmd/api/main.go`, `backend/internal/adapter/http/router.go`, `docs/api/openapi.yaml` and the migrations folder. If parallel sessions start:

- 8.1 owns `openapi.yaml` (later changes go through 8.13);
- 8.5 owns the migrations;
- 8.12 and 8.13 own `router.go` and `main.go`;
- 8.11 owns `cmd/worker`;
- 8.21 owns `deploy/`;
- W2 owns `.github/workflows/`.

The parallel draft `docs/plans/m9-open-questions.md` (branch `docs/m9-open-questions`) lists several items this plan now takes:
- A1–A3 and A10;
- section C's device checks;
- the M7 rows of table E on staff emails and account deletion.

That branch isn't edited here. When it is planned, those rows go.

## Steps

| Step | Goal | Model |
| --- | --- | --- |
| 8.1 | The M8 contract in `openapi.yaml`, marked `x-unserved`: audit, own membership, `DELETE /me`, 429 on every operation | opus |
| 8.2 | `workflow.FirstAfter`; the sinal and the owner's release move a waiting order; `order.Created.Origin` | opus |
| 8.3 | `identity.ParseEmail` ASCII only; `tenancy.Membership` notification switch | sonnet |
| 8.4 | `domain/audit`: entries, the field catalogue, `Explain` with the cost rule | opus |
| 8.5 | Migrations `0023_audit_outbox_notices`, `0024_ptbr_collation`, `0025_client_account_delete`, with RLS tests | opus |
| 8.6 | `app/order` sinal and release moves, `StaffNotices`; `app/tenancy` own membership and `StaffRecipients`; inproc | sonnet |
| 8.7 | `app/audit`: `List` and `Purge` | sonnet |
| 8.8 | `app/identity`: `DeleteClientAccount` | opus |
| 8.9 | `adapter/postgres`: audit reads, outbox relay, membership switch, account deletion; contract suites | sonnet |
| 8.10 | pt-BR collation in every name-sorted repository and fake, with the order in each contract suite | sonnet |
| 8.11 | Worker: the outbox relay, the staff email, the nightly purges; compose and config | opus |
| 8.12 | Rate-limit ceilings, the `store-photo` rule and the route coverage test; ADR 0021 amended | sonnet |
| 8.13 | Handlers for audit, own membership and `DELETE /me`; wiring; contract served; visibility tests | sonnet |
| 8.14 | Web: `packages/api`; admin Atividade, Minha conta, "O sistema moveu para" in Histórico | sonnet |
| 8.15 | Store app: the swap sheet sentence, "Excluir minha conta", tracking after the sinal | sonnet |
| 8.16 | API e2e: the journey from sign-up to delivery and pickup; the staff email; account deletion | sonnet |
| 8.17 | Rebase and open `feat/m7-deploy-ci` (M7.5) | sonnet |
| 8.18 | CI: real-stack Playwright job; backend e2e with the worker and Mailpit; `openapi.yaml` triggers backend | sonnet |
| 8.19 | Nightly mutation testing with gremlins and its floor | sonnet |
| 8.20 | Load test of store page reads and Compras with k6; written up | sonnet |
| 8.21 | Backups with WAL-G to R2; the restore drill, scripted and written up | sonnet |
| 8.22 | Android shell smoke test: UiAutomator on a CI emulator | sonnet |
| 8.23 | Real stack at desktop and phone, the new specs, close the milestone | opus |
| 8.24 | The phone walkthrough of M3.5 to M8 over `adb` | opus |
| 8.25 | pt-BR wording for Atividade, Minha conta, the staff email, Excluir minha conta and the swap sheet | done in the plan PR |

**Order.**

- 8.1 first.
- 8.2, 8.3 and 8.4 are pure and run in parallel once 8.1 is merged.
- 8.5 needs 8.2–8.4.
- 8.6–8.10 need 8.5. 8.6 needs 8.2 and 8.3, 8.7 needs 8.4, 8.8 needs 8.3, and 8.9 needs 8.6–8.8.
- 8.11 needs 8.6, 8.7 and 8.9.
- 8.12 needs only 8.1 and can run alongside B–E. 8.13 needs 8.9 and 8.12.
- On the web side, 8.14 and 8.15 start once 8.1 is merged.
- 8.16 needs 8.11 and 8.13.
- 8.20 and 8.21 need only `main`. 8.20's numbers are measured after 8.12, so the ceilings are in the path.
- 8.22 needs only `main`.
- 8.17 can go at any time.
- 8.18, 8.19 and the workflow halves of 8.20–8.22 go together in W2, after H, I and J.
- 8.23 needs everything above except 8.24; it ticks the mutation, Playwright and shell boxes once W2's nightly runs have passed once.
- 8.24 comes last.

**Models.** Steps marked opus need `/model opus` or `claude --model opus`: 8.1, 8.2, 8.4, 8.5, 8.8, 8.11, 8.23 and 8.24. `/build-step 8.<n>` builds a sonnet step.

**Phone size.** Atividade and Minha conta follow `web/CLAUDE.md`, Phone layouts, and are checked at 390 × 844 and at desktop. "Excluir minha conta" is in the store app, which is phone first.

---

### 8.1 Contract

- **Goal:** write the M8 part of `docs/api/openapi.yaml` from code design section 6, marked `x-unserved: "8.13"`, and regenerate `web/packages/api/src/types` (`make api-types`). Ticks: none.
- **Model:** opus. It fixes what an Admin can receive from the audit (no cost field in the schema the Admin gets) and the deletion contract.
- **Skill:** none. `/new-endpoint`'s contract section is the checklist for each operation.
- **Files and owner:** `docs/api/openapi.yaml` (owned here), `web/packages/api/src/types`.
- **Contract:**
  - `GET /api/v1/admin/audit` (tag `audit`);
  - `GET /api/v1/admin/membership` and `PUT /api/v1/admin/membership/notifications`;
  - `DELETE /api/v1/me`;
  - a shared `TooManyRequests` response with `Retry-After` on every operation that doesn't have one;
  - the `HistoryEntry` note that a `status` entry with no `by` is the system's;
  - the problem codes of code design 6.3.
- **Tests:** none (contract). `make api-types` and `web.yml`'s contract check pass.
- **Reviewers:**
  - `tenancy-security-reviewer`: the audit schemas are generic (code design 6.1), so 8.13's visibility test carries the cost rule; `DELETE /me` and its cookie;
  - `web-reviewer`: the generated types.
- **Depends on:** nothing.

### 8.2 The sinal moves the status

- **Goal:** code design 1.1 and 1.2. Ticks: the domain part of "The sinal and the owner's release move a waiting order to its next status".
- **Model:** opus. This is the order aggregate's phase rule, for every preset.
- **Files:** `backend/internal/domain/workflow/`, `backend/internal/domain/order/` (`payment.go`, `transitions.go`, `events.go`), `internal/testkit`.
- **Tests (domain), every preset workflow:**
  - `FirstAfter`;
  - the sinal that confirms the deposit moves the order, and one that doesn't confirm it leaves the order;
  - a payment on an order already past `awaiting_deposit` moves nothing;
  - the release moves the order;
  - the history entry has no user;
  - a second confirmation (after a void and a new payment) never moves the order twice;
  - `Created` carries the origin.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 8.1.

### 8.3 ASCII staff emails and the member's switch

- **Goal:** code design 1.3 and 1.4. Ticks: the domain part of "Staff emails are ASCII only".
- **Model:** sonnet. The rule exists in `ParseClientEmail` and moves into `ParseEmail`.
- **Files:** `backend/internal/domain/identity/` (`email.go`, `login_code.go`), `backend/internal/domain/tenancy/membership.go`, the callers of `ParseClientEmail`.
- **Tests (domain):**
  - `ParseEmail` refuses every non-ASCII byte, the Kelvin sign included;
  - `FuzzParseEmail` keeps its properties;
  - `ParseClientEmail` is gone, and its callers pass the same tests;
  - an owner's membership starts with the switch on and any other with it off;
  - a role change keeps the switch.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (email keys).
- **Depends on:** 8.1.

### 8.4 `domain/audit`

- **Goal:** code design 1.5. Ticks: the domain part of "Audit log views".
- **Model:** opus. It is a new context, and its cost rule decides what an Admin sees.
- **Skill:** `/new-bounded-context` as the layout reference (its app and adapter parts come in 8.7 and 8.9).
- **Files:** `backend/internal/domain/audit/`.
- **Tests (domain):**
  - every audited table of 0023 has a catalogue entry, checked against a list the migration test also reads;
  - no listed field is an id, tenant, version, timestamp or `*_hash`;
  - `Explain` groups by transaction, picks the subject, and orders the changes;
  - it drops unlisted fields;
  - for a reader who doesn't see costs, it drops cost fields, and a row left with none;
  - an insert shows its fields as "para", a delete as "de";
  - the actor kinds map as listed;
  - `FuzzExplain` never panics on arbitrary JSON.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (the cost flag on every cost and price-paid column).
- **Depends on:** 8.1.

### 8.5 Migrations

- **Goal:** code design section 2:
  - `0023_audit_outbox_notices.sql`: audit columns and triggers, the audit purge policy, outbox relay columns and policies, existing events marked published, the platform grant, `memberships.notify_store_orders`;
  - `0024_ptbr_collation.sql`;
  - `0025_client_account_delete.sql`.
- **Ticks:** none alone (each box ticks with its app and adapter step).
- **Model:** opus. Schema, RLS, new rights for `encomendo_app`, and a `SECURITY DEFINER` function.
- **Skill:** `/new-migration`.
- **Files and owner:** the migrations folder (owned here); `test/integration/rls/m8_test.go`; `backend/internal/adapter/postgres/migrations/embed_test.go` (numbering).
- **First, confirm:**
  - that no store function sets a GUC today. `client_delete_account` is the first, and it relies on its own `SET app.tenant_id = ''` clause (code design 2.3);
  - the cost columns for 8.4's catalogue: `item_costs.cost_cents`, `supplier_items.cost_cents` and `purchase_line_costs.paid_cost_cents`;
  - that `current_is_system()` exists (0017) and how the store scope is marked (`app.store`, 0021), for `actor_kind`.
- **Tests:**
  - RLS:
    - the outbox: a staff, a store page, a client, an invitation (preview and acceptance) and a sign-up scope each read, update and delete nothing; a system scope of one store reads only that store's rows;
    - the data updates inside the `NO FORCE` / `FORCE` bracket changed the expected row counts;
    - the platform role sees only the listed columns;
    - audit purge: only system scopes, only rows older than 12 months;
    - the new audit triggers fire, and the `actor_kind` of each scope is right;
    - the `memberships.notify_store_orders` update grant;
    - `client_delete_account`: only the caller's own data goes; its orders stay, unlinked, in every store, with their audit rows and history; any scope that isn't a client's raises; the caller's tenant setting is back after the call, also after a failure half-way;
    - `TestCatalogue_CostColumnsFlagged` (code design 1.5);
  - migrations up, down, up;
  - the collation exists and sorts the contract list.
- **Reviewers:** `tenancy-security-reviewer` (each policy and grant; the function line by line; the GUC set and restored), `go-reviewer`.
- **Depends on:** 8.2–8.4.

### 8.6 Order and tenancy use cases

- **Goal:** code design 3.1 and 3.2. Ticks: the app parts of "The sinal and the owner's release …" and of the outbox box.
- **Model:** sonnet. The ports and rules are written.
- **Files:**
  - `backend/internal/app/order/` (`moves.go`, `create.go`, `store_place.go`, new `staff_notices.go`, `ports.go`), with fakes;
  - `backend/internal/app/tenancy/` (`members.go`, `ports.go`), with fakes;
  - `backend/internal/adapter/inproc/staff_recipients.go`.
- **Tests (app with fakes):**
  - `RecordPayment` publishes `Advanced` when it moves the order;
  - `Release` moves the order;
  - `StoreOrderPlaced`:
    - refuses a non-system scope;
    - skips an admin order;
    - sends one email per opted-in member;
    - an email that fails returns the error so the relay retries;
    - the text has no client data;
  - `Members.Mine` and `SetNotifications` work for any role, in their own store only;
  - `StaffRecipients` returns only members with the switch on.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (the system scope; the recipients port).
- **Depends on:** 8.2, 8.3, 8.5.

### 8.7 `app/audit`

- **Goal:** code design 3.3. Ticks: the app part of "Audit log views" and of "Retention".
- **Model:** sonnet.
- **Skill:** `/new-bounded-context` for `app/audit`.
- **Files:** `backend/internal/app/audit/`, with fakes; `backend/internal/domain/identity/permission.go` (`PermAuditRead`).
- **Tests (app with fakes):**
  - `List` refuses Funcionário and Visualizador;
  - an Admin's page has no cost fields, and the owner's does;
  - the filters (area, member, dates in the store's time zone);
  - the cursor is stable across pages of whole transactions;
  - member names come from the port;
  - subject labels are read in the caller's own transaction, and a subject the caller may not read shows its generic word;
  - `Purge` refuses a non-system scope and passes the 12-month cutoff from the clock.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 8.4, 8.5.

### 8.8 `DeleteClientAccount`

- **Goal:** code design 3.4. Ticks: the app part of "Client account deletion".
- **Model:** opus. Client tokens, families and the denylist.
- **Files:** `backend/internal/app/identity/` (`client_account.go`, ports), with fakes.
- **Tests (app with fakes):**
  - only `RequireClient` scopes;
  - it revokes every family of the account first, so other devices' access tokens are denied, and puts the caller's access `jti` on the denylist, before the delete;
  - a second call is `401`, because the token is denied;
  - a repository failure leaves the families alone.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 8.3, 8.5.

### 8.9 Repositories

- **Goal:** code design 5.1. Ticks: the adapter parts of the outbox, audit, retention and deletion boxes.
- **The member's switch, from 8.3's review:** until this step, Postgres doesn't map `MembershipRecord.StoreOrderNotices`, so every membership reads back with it off. This step:
  - maps it both ways and writes it on insert;
  - persists `SetNotifications` with its version check;
  - makes sure the role update never resets it;
  - adds a tenancy contract case for a stored switch.
- **Model:** sonnet. The queries are written; Opus reviews the relay claim.
- **Files:** `backend/internal/adapter/postgres/` (`audit_repo.go`, `outbox_relay.go`, `tenancy_repo.go`, `client_identity_repo.go`, `models/audit.go`), `backend/test/contract/`, `backend/test/integration/postgres/`.
- **Tests:**
  - contract suites for `audit.Rows`, `RelayStore`, `Members.SetNotifications` and `ClientAccounts.Delete`, each against the fake and Postgres;
  - integration:
    - two relays claim disjoint batches;
    - backoff and `failed_at`;
    - the purge cutoffs;
    - the audit page joins whole transactions;
    - deletion as code design 2.3.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 8.6–8.8.

### 8.10 pt-BR collation in repositories and fakes

- **Goal:** code design 5.2. Ticks: "Store names sort the way Portuguese sorts them" (with 8.5's migration).
- **Model:** sonnet.
- **Files:**
  - `backend/internal/adapter/postgres/` (`name_pages.go`, `catalog_repo.go`, `catalog_items.go`, `catalog_kits.go`, `supplier_repo.go`, `customer_repo.go`, `inventory_repo.go`, `tenancy_repo.go`, `portal_repo.go`);
  - the fakes in `internal/app/{catalog,customer,supplier,portal,identity,tenancy,inventory}/fake`;
  - a shared `internal/testkit/ptbr` comparer;
  - `go.mod` (`golang.org/x/text` direct);
  - `backend/test/contract/`.
- **Tests:**
  - each name-paged port's contract suite pins `ptbr.ContractNames`, against the fake and Postgres, across a page boundary;
  - the supplier fake's case bug is fixed by the same list.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 8.5.

### 8.11 Worker

- **Goal:** code design section 4. Ticks: "Outbox relay in `cmd/worker`, built with its first event handler" (with 8.14's Minha conta) and "Retention".
- **Model:** opus. Concurrency, system scopes and at-least-once delivery.
- **Files and owner:**
  - `backend/cmd/worker/` (owned here);
  - `backend/internal/platform/config/` (`OUTBOX_INTERVAL`, `ADMIN_ORIGIN`, the SMTP fields);
  - `backend/internal/adapter/notify/smtp.go` (`SendStoreOrderNotice`);
  - `deploy/docker-compose*.yml` and `deploy/prod.env.example` (the worker's SMTP and admin origin).
- **Tests:**
  - the worker's unit tests with fakes:
    - the relay loop drains a store;
    - an unknown event is marked published;
    - a failing handler backs off;
    - one store's panic doesn't stop the others;
    - the purges run once a day per store, from 06:00 in its time zone, next to the daily check;
  - integration on Postgres: a store page order makes exactly one email in a fake mailer;
  - SMTP: the notice text matches the wording and has no client data.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 8.6, 8.7, 8.9.

### 8.12 Rate-limit ceilings

- **Goal:** code design 6.2. Ticks: "Redis rate limits per IP and per user on every public route".
- **Model:** sonnet. The rules and the order are written; Opus reviews the middleware order.
- **Files and owner:**
  - `backend/internal/adapter/http/ratelimit/`;
  - `middleware/ratelimit.go`;
  - `router.go` and `router_store.go` (owned here);
  - `docs/adr/0021-client-ip-and-rate-limits.md` (an amendment pointing at ADR 0034).
- **Tests (HTTP):**
  - `TestRouter_EveryRouteHasARule` (code design 6.2):
    - the recording builder's table matches `openapi.yaml`;
    - every route has its rules or is one of the two logouts;
    - a limiter that refuses proves each rule applies;
  - `api-ip` counts only refused tokens: a burst of signed-in requests from one IP is never limited by it, and a burst of bad tokens is;
  - the origin check runs before any limit on `/me` writes;
  - `health` on `/healthz` and `/readyz`;
  - each ceiling counts its kind and key;
  - reads and writes count apart;
  - the user ceiling runs after authn and before the active-store check;
  - Redis down lets the request through;
  - `store-photo` replaces `store-page` on photos;
  - `TestRules` pins the new numbers.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 8.1.

### 8.13 Handlers and wiring

- **Goal:** code design 6.1 and 6.4. Serve the 8.1 operations, wire them in `main.go`, and remove `x-unserved`. Ticks: the HTTP parts of the audit and deletion boxes.
- **Model:** sonnet.
- **Skill:** `/new-endpoint` for each operation.
- **Files and owner:**
  - `backend/internal/adapter/http/handler/` (`audit.go`, `membership.go`, `me.go`, DTOs);
  - `router.go` and `backend/cmd/api/main.go` (owned here);
  - `respond/problem.go`;
  - `docs/api/openapi.yaml`.
- **Tests (HTTP):**
  - status codes, problem+json and the responses against `openapi.yaml`;
  - `TestAuditDTO_AdminHasNoCostFields`, with real services over fakes;
  - `DELETE /me` clears the cookie and needs the client origin;
  - the staff token on `/me` and the client token on `/admin/membership` are `401`.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 8.9, 8.12.

### 8.14 Web admin

- **Goal:** code design 7.1 and 7.2. Ticks: "Audit log views for the Dono and the Admin (desktop and phone)"; the Minha conta part of the outbox box; the web part of the sinal box.
- **Model:** sonnet.
- **Files:**
  - `web/packages/api/src/` (`audit.ts`, `membership.ts`, `me.ts`);
  - `web/apps/admin/src/features/atividade/` and `features/conta/`;
  - `layouts/DashboardLayout.vue` (the menu entry and the account block's link);
  - `router/index.ts`;
  - `features/pedidos` (the system's history line).
- **Tests (web):**
  - Vitest:
    - the API clients;
    - the Atividade store (filters, cursor, the owner's and the Admin's pages);
    - the change rows by kind (money, date, yes or no);
    - Minha conta's switch with its saved and error messages;
    - the menu shows Atividade only with `audit:read`;
    - Histórico renders a userless status entry as "O sistema moveu para {status}";
  - MSW mock specs at desktop and 390 × 844.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 8.1.

### 8.15 Store app

- **Goal:** code design 7.3. Ticks: "The swap sheet's sentence"; the web part of "Client account deletion"; the tracking part of the sinal box.
- **Model:** sonnet.
- **Files:**
  - `web/packages/storefront/src/components/SwapSheet.vue` and its tests;
  - `web/apps/store/src/features/minhas-encomendas/`;
  - `web/packages/api/src/me.ts`;
  - the mock specs and `store-real.spec.ts`'s swap regex.
- **Tests (web):**
  - the new sentence with each template's words;
  - "Excluir minha conta": the dialog, the keyboard focus, the answer, sign-out and the message;
  - a failure keeps the dialog open with the message;
  - the tracking page shows the next step after a recorded sinal (mock).
- **Reviewers:** `web-reviewer`.
- **Depends on:** 8.1.

### 8.16 API e2e journey

- **Goal:** code design 8.1. Ticks: "API e2e suite: sign up → … → delivery or pickup".
- **Model:** sonnet.
- **Files:** `backend/test/e2e/journey_test.go`, `harness_test.go` (Mailpit and worker helpers), `client_test.go` (deletion).
- **Tests (e2e):**
  - `TestJourney_SignUpToHandover`, with two subtests, delivery and pickup;
  - `TestStoreOrder_EmailsOptedInStaff`;
  - `TestClientAccount_Delete`.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (no internal field in any store answer along the journey).
- **Depends on:** 8.11, 8.13.

### 8.17 The M7 deploy workflows (M7.5)

- **Goal:** rebase `feat/m7-deploy-ci` on `main`, check it with `deploy/caddy/test/run.sh` and `deploy/web/test/run.sh`, and open the PR. Ticks: none. The M7 wildcard box ticks when production has its certificate.
- **Model:** sonnet.
- **Files and owner:** `.github/workflows/release.yml` and the new `deploy.yml` (W1).
- **Tests:** the deploy checks in the PR's CI.
- **Reviewers:** `tenancy-security-reviewer` (secrets reach only `release.yml`'s environment).
- **Depends on:** the user's `gh auth refresh -s workflow`. **The user approves the merge.**

### 8.18 CI for the real stack

- **Goal:** code design 8.2. Ticks: "Playwright suites for the main admin and store flows against docker compose" (with 8.23).
- **Model:** sonnet.
- **Files and owner:** `.github/workflows/web.yml` (`e2e-stack`), `backend.yml` (e2e with the worker and Mailpit, and the `docs/api/openapi.yaml` path), `Makefile` (`e2e-stack`) (W2).
- **Tests:** the jobs pass on the W2 PR, twice.
- **Reviewers:** `web-reviewer`, `go-reviewer`.
- **Depends on:** 8.16. The job runs the real-stack specs already on `main`; K's new specs join it when K merges. **The user approves the merge.**

### 8.19 Mutation testing

- **Goal:** code design 8.3. Ticks: "Nightly mutation testing on `internal/domain`".
- **Model:** sonnet.
- **Files and owner:** `backend/.gremlins.yaml`, `backend/scripts/mutation.sh`, `docs/operations/mutation-testing.md`, `.github/workflows/mutation.yml` (W2).
- **Tests:** one local run sets the floor, and the first nightly run passes it.
- **Reviewers:** `go-reviewer`.
- **Depends on:** nothing. **The user approves the workflow.**

### 8.20 Load test

- **Goal:** code design 8.4. Ticks: "Load test of store page reads".
- **Model:** sonnet.
- **Files:** `test/load/` (`seed.sql`, `store-reads.js`, `compras.js`, `run.sh`), `docs/operations/load-test.md`, `.github/workflows/load.yml` (W2).
- **Tests:** the run passes its thresholds on the built-image stack, and the write-up records the numbers, the host and the commit.
- **Reviewers:** `go-reviewer` (seed SQL), `tenancy-security-reviewer` (the seed runs only against a local stack; `run.sh` refuses any other host).
- **Depends on:** 8.12 for the measured numbers.

### 8.21 Backups and the drill

- **Goal:** code design 8.5. Ticks: "Backup and restore drill, written up in `docs/`".
- **Model:** sonnet, with Opus reviewing the secrets, the image and the sidecar's rights.
- **Files and owner:**
  - `deploy/postgres/Dockerfile` and `postgresql.backup.conf`;
  - `deploy/docker-compose.prod.yml` (`postgres` image, the `backup` sidecar and its secret), `deploy/postgres/init-prod.sh` and `init.sql` (the `encomendo_backup` role), `deploy/prod.env.example`, `deploy/README.md` (the R2 bucket lock and lifecycle rule);
  - `scripts/backup-drill.sh` and `scripts/backup-status.sh`;
  - `docs/operations/backup-restore.md`;
  - `release.yml`'s postgres image (W2).
- **Tests:**
  - `scripts/backup-drill.sh` passes on the local stack with Silo: point-in-time restore, the goose version, row counts, RLS forced, roles present;
  - the base backup runs as `encomendo_backup`, never `postgres`;
  - the key comes from a secret file, and no log line holds it;
  - the write-up records the times.
- **Reviewers:** `tenancy-security-reviewer` (the key and token never logged; bucket scope), `go-reviewer`.
- **Depends on:** nothing.

### 8.22 Android shell smoke test

- **Goal:** code design 8.6. Ticks: the shell half of "Playwright flows at phone size for the order and receiving screens, and a smoke test of the Android shell".
- **Model:** sonnet.
- **Files and owner:** `web/apps/android/android/app/build.gradle` (test dependencies, the runner), `app/src/androidTest/java/br/com/encomendo/app/ShellSmokeTest.kt`, `scripts/android-shell-smoke.sh`, `.github/workflows/android-shell.yml` (W2).
- **Tests:** the smoke test passes on the CI emulator against the CI stack; `testDebugUnitTest` and the guard tests still pass.
- **Reviewers:** `web-reviewer`.
- **Depends on:** nothing. **The user approves the workflow.**

### 8.23 Real stack and close

- **Goal:** code design 8.2, the new specs. Run the real-stack suites twice at desktop and phone size, run every reviewer over the milestone, tick the boxes and update the summary. Ticks: what is left of every M8 box.
- **Model:** opus, with a Sonnet subagent for the specs.
- **Files:**
  - `web/e2e/` (`atividade.spec.ts`, `phone-atividade.spec.ts`, `conta.spec.ts`, `store-delete-account.spec.ts`, and the sinal step in `store-real.spec.ts`);
  - `docs/build-plan.md`;
  - this plan's Result section.
- **Tests:** the real-stack Playwright suite, the API e2e and the load test, each passing.
- **Reviewers:** all four.
- **Depends on:** 8.1–8.22.

### 8.24 The phone walkthrough

- **Goal:** walk M3.5 to M8 through the Android shell on the user's phone over `adb`, using the checklist in code design 8.7, and tick the shell boxes that waited for it in M3.5 to M7. Ticks:
  - M3's last box;
  - M3.5's two;
  - M4's walkthrough note;
  - M5's camera box;
  - M6's two;
  - M7's builder box.
- **Model:** opus. It runs with the user, who pairs the phone.
- **Files:** `docs/build-plan.md`, `web/apps/android/README.md` (the device checks, as done), this plan.
- **Tests:** the checklist, with screenshots kept out of the repository.
- **Reviewers:** none (manual).
- **Depends on:** 8.23.

### 8.25 Wording

Done in this PR: "Milestone 8 screens" in `docs/product/design-document.md`, and the swap sheet sentence.

## Decisions in this plan

ADR 0034 records them. The short form:

- The sinal and the owner's release move a waiting order to the first status after `awaiting_deposit`. The move is recorded as the system's.
- **The outbox relay:**
  - store by store, in the system scope, as `encomendo_app`, with new rights in that scope only. The outbox's `FOR ALL` policy is replaced by an `INSERT`-only one;
  - the platform role only finds stores with pending events;
  - at least once, with backoff and `failed_at`;
  - unread names are marked published;
  - old events are marked published by the migration.
- **The staff email** comes from `apporder.StaffNotices` over `StaffRecipients` and `StaffMailer`, with no new context and no client data in the email.
- **The audit** is a read-only `audit` context:
  - `xact_id` and `actor_kind` on `audit_log`;
  - a field catalogue with pt-BR labels and cost flags, where unlisted fields are never shown;
  - `audit:read` for Dono and Admin;
  - new triggers on the internal tables;
  - a 12-month purge.
- **Rate limits:**
  - per-user ceilings for reads and writes in a middleware after authn;
  - a per-IP `api-ip` budget for refused tokens on every admin and `/me` route, so no website or carrier NAT can lock a shop out;
  - `health` on `/healthz` and `/readyz`;
  - `store-photo`;
  - only the two logouts exempt;
  - one recording builder, checked against `openapi.yaml`.
- **Collation:** the ICU collation `encomendo_ptbr` with rebuilt paging indexes, `x/text/collate` in the fakes, and one contract name list.
- **Account deletion:** families are revoked first, then a parameterless store function, holding the tenant setting in its `SET` clause, unlinks store by store and deletes the account. Orders, customers and tracking links stay.
- **Backups:** WAL-G in a custom Postgres image, a sidecar for base backups as `encomendo_backup`, and libsodium encryption with a key file, to a separate R2 bucket whose lock and lifecycle hold the retention. Photos are not backed up.
- **Tooling:**
  - k6 with `X-Forwarded-For` spread;
  - gremlins with a nightly floor;
  - UiAutomator on an emulator;
  - every workflow edit in two PRs the user approves.

## Hand-offs and risks

- **Production, before the release that carries M8,** the user:
  - creates the `encomendo-backups` R2 bucket, its token, its 14-day bucket lock and its 15-day lifecycle rule;
  - generates the WAL-G key as a Docker secret file and keeps a copy off the host;
  - creates the `encomendo_backup` role and sets its password, if the database already exists (`init-prod.sh` makes it on an empty volume);
  - sets the worker's SMTP variables and `ADMIN_ORIGIN`;
  - runs the drill on the host.
- **An existing database** needs nothing by hand for 0023–0025 beyond the `encomendo_backup` role above. The collation's indexes are rebuilt by the migration. Production isn't live yet, so the volume will most likely be new.
- **CI minutes.** The nightly mutation run, the emulator job and the real-stack job add time. Each is nightly or path-filtered, and none runs on every PR except `e2e-stack`, on `web/**`.
- **The ICU order and the CLDR order** may disagree on rare punctuation. The contract list catches it.
- **The device walkthrough** depends on the user's phone being paired. Its boxes are M3.5–M7's, not M8's: without it, M8 can still close at 15 of 15, and those earlier boxes stay partial.
