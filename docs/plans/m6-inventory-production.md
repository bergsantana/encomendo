# Milestone 6 — Inventory and production

Written 2026-11-28 on Opus with `/plan-milestone 6`, against `main` at `d6b5906`. Build each step with `/build-step 6.<n>`.

Goal (build plan): stores that keep stock or make things themselves get the same dates and alerts.

## Result (2026-11-28)

**Closed but for the device walkthrough.** Steps 6.1 to 6.18 are merged. The build plan's M6 section is 7 of 9. The two boxes left, phone size and "Done when", are checked on the real stack at 390 × 844 and wait only for the Android shell on a phone over `adb`, as M3.5's, M4's and M5's do.

| PR | Steps | What it holds |
| --- | --- | --- |
| #99 | plan, 6.13 | This plan, ADR 0032, the code design's outline and the M6 wording |
| #100 | 6.1 | The code design and the M6 contract, marked `x-unserved` until 6.11 |
| #101 | 6.2–6.4 | `domain/inventory`, `domain/production`, the capacity plan in `domain/schedule`, the stock and board paths in `domain/order` |
| #102 | 6.5 | Migrations 0017–0019: stock and production tables staff-only, the `system_or_staff` tier, the `encomendo_platform` role |
| #103 | 6.14–6.15 | The web API clients and the Estoque screen |
| #104 | 6.6, part of 6.10 | The order side: stock held and released on every save, the board port, the capacity plan on read |
| #105 | 6.7–6.11 | `app/inventory`, `app/production`, restock lines and receiving into stock, the repositories, every M6 endpoint and the wiring |
| #106 | follow-up | `outOfStock` in A comprar and `kept` on a receipt's units |
| #107 | 6.12 | `cmd/worker`: the daily Pode atrasar / Atrasada check |
| #108 | 6.16–6.17 | Web Produção, Semanas and their settings; the M6 parts of Catálogo, Compras, Receber itens, the order screen and Hoje |
| #109 | fix | A Visualizador's order reads no longer refused with Estoque on (milestone-wide security review) |
| #110 | fix | "Na fila" on the order screen and the started jobs in Semanas (found by the real-stack run) |
| this PR | 6.18 | The real-stack Playwright specs at desktop and phone size, restock lines in the pedido de compra's actions and dialogs (prazo, trânsito, preço pago, Receber itens), and the close |

**What changed from the plan**

- **The system scope.** The daily check runs with no staff caller, so 0017 adds `current_is_system()` and a `system_or_staff` tier for `order_item_progress`, `order_alert_marks` and `daily_checks`. Only `authz.WithPrincipal` sets it, for the worker's system principal, and the repository refuses those tables in any other scope (ADR 0032, Amendments).
- **The worker builds a narrow checker.** `apporder.AlertChecker` and `apptenancy.Defaults` stand apart from the services, because the services need photo storage, mail and token keys, and their other contexts' reads ask for a staff caller.
- **Orders compute the in-house forecast themselves.** `weekly_capacity` lives in `tenant_settings`, and production moves items only through app/order (`ForProduction`), so no two contexts have ports to each other.
- **Store page and client reads of orders** come back with `Record.ProgressUnread`: a reserved item restores as reserved, and the rest of the progress is empty.
- **Contract additions while building:** `ProductionJobState` for the job actions, `outOfStock` and `kept` (#106), and queued items in `getOrderProductionJobs` (#110).
- **`Available` is `order:read`**, not `order:write`: every role's order reads ask it (#109).

**Hand-offs** (code design, section 7):

- **M7:** the store page's stock and production reads (availability without a count oracle, a store page order with "Liberar compras antes do sinal", started units in a store page quote), the client projections that must leave out history, progress, marks and jobs, and the wording of a reserved item on the tracking page.
- **Follow-ups:**
  - a stage-to-stage move back reads like a forward move in the history, because the entry carries no direction;
  - Estoque names staff through its own join, not the `Team` port;
  - some fakes have no contract suite.
- **Not checked on the real stack:**
  - the Admin, Funcionário and Visualizador roles on Estoque and Produção (the mock specs cover them);
  - "Avisar o fornecedor" with "Guardar no estoque";
  - the stock defect;
  - Produção's "Com defeito", "Voltar para", "Pegar" and "Largar";
  - the worker on the compose stack (it is tested on Postgres).

**Before deploying 0019** on a database made before milestone 6, create the `encomendo_platform` role once (`deploy/README.md`, "The worker's database role") and set `ENCOMENDO_PLATFORM_PASSWORD`.

**Pending: the Android shell walkthrough.** As M5's, on a physical phone over `adb`, add these steps:
- Estoque: an Entrada and a Contagem at workshop sizes;
- Produção: move a card from Na fila to Pronto on the board;
- the mixed order's date on the order screen.

## Blocked

Nothing. Milestone 6 depends on none of the questions in `docs/architecture.md` section 12:

- payments by hand (ADR 0023) don't touch stock or production;
- the stage list is the store's own, but it is not a status list (ADR 0032).

## The user's answers (2026-11-28)

| # | Question | Answer |
| --- | --- | --- |
| Q1 | When does an order reserve stock and take a production slot? | At deposit or release, the moment Compras starts. A quote only reads what is available; unpaid orders hold nothing |
| Q2 | 5 needed, 3 on hand? | The whole item takes the bought path, with the lead time and "sem estoque". Never split |
| Q3 | Stock for items with client options? | Per item and choice |
| Q3b | Which options split stock? | The ones the owner marks "Separa o estoque" in Catálogo. Counts exist only for the combinations stocked |
| Q4 | Restock? | Restock lines in Compras, quantity typed and suggested up to the minimum, sent and received like any line; manual "Entrada" stays. No automatic lines |
| Q5 | What does the weekly capacity count? | Units per week, one number per store |
| Q6 | Board columns? | The store's own stage list in Configurações (default one stage): Na fila · stages · Pronto |
| Q7 | Assignment? | Optional. Dono and Admin assign anyone; a Funcionário takes an unassigned job; filter "Minhas" |
| Q8 | What does the daily check do? | History entries only ("O sistema marcou {item} como Atrasada"); no email |
| Q9 | Extras? | All four: Hoje entries (Estoque baixo, Produção desta semana), "Guardar no estoque" for leftover lines, Contagem de estoque, a 6-week view in Produção |
| Q10 | The outbox relay, which nothing reads under this design? | Deferred to its first consumer: the box moves to milestone 8. M6's worker runs the daily check |
| Q11 | Queue order? | First released, first made (release date, then order number). No manual reorder |
| Q12 | How does the session run? | Like M5 (row "Q8" of its plan). Claude adds the worker to the compose files and the platform role to the init scripts; the user creates the role in an existing production database and sets its password |

ADR 0032 records these and the decisions below. The code-level design is written in step 6.1 (`docs/plans/m6-code-design.md`) before any code, in the same shape as M5's. A later step that finds it wrong stops and says so rather than redesigning.

## How the session runs

The whole milestone runs in **one session, without stopping to ask**. Every product question is answered above or settled in ADR 0032. If something comes up that neither covers, the session takes the option that keeps the dependency rule, tenant isolation and testability, writes it down as an amendment to ADR 0032, and carries on. It stops only for a decision that can't be undone and could reasonably go either way.

- **Models.**
  - The main session runs on Opus (`claude --model opus`) and builds the opus steps itself.
  - It gives each sonnet step to a subagent with `model: sonnet` and `isolation: worktree`. The subagent gets that step's section of this plan and of the code design, and the `/build-step` instructions.
  - The main session reviews what comes back before it goes into the PR, and pushes the agent branches.
- **PRs.** Nine, in order.
  - Each PR is green on its own: `make lint test`, plus `make test-integration` when adapters change.
  - Each runs every reviewer its steps list and ticks its boxes in `docs/build-plan.md`.
  - Claude merges it once CI is green and the reviewers find nothing blocking (Q12).
  - The next PR branches from the updated `main`.

| PR | Steps | Branch | Runs on |
| --- | --- | --- | --- |
| A | 6.1 code design and contract | `feat/m6-contract` | Opus |
| B | 6.2–6.4 domain | `feat/m6-domain` | 6.2 and 6.3 as Sonnet subagents in parallel; 6.4 on Opus |
| C | 6.5 migrations and RLS | `feat/m6-migrations` | Opus |
| D | 6.6 and the order side of 6.10 | `feat/m6-order-app` | 6.6 Opus; the order-side adapters (progress, the queue reads, `splitsStock`, `weeklyCapacity`) as a Sonnet subagent |
| E | 6.7–6.9, the rest of 6.10, 6.11 | `feat/m6-adapters-http` | 6.7, 6.8 Sonnet in parallel, then 6.9; adapters and HTTP Sonnet, with Opus review of the inproc ports and wiring |
| F | 6.12 worker and deploy | `feat/m6-worker` | Opus |
| G | 6.14–6.15 web API and Estoque | `feat/m6-web-estoque` | Sonnet subagent, started once A is merged, alongside B–F |
| H | 6.16–6.17 web Produção and the other screens | `feat/m6-web-producao` | Sonnet subagent, after G |
| I | 6.18 real stack, phone, close | `feat/m6-close` | Opus, with a Sonnet subagent for the Playwright specs |

**Regrouped while building (2026-11-28).** A method added to `app/order.Repository` breaks the Postgres adapter's build, so 6.6 cannot merge without the order side of 6.10. PR D carries both. Until E wires the reserver, `Deps.Stock` may be nil: stock items then stay undecided and are bought, as before milestone 6.

G and H build against MSW from the contract, so they don't wait for the backend; I checks them against the real stack. A web PR that sends a field the server does not take yet (`splitsStock`, `weeklyCapacity`, `restockLineIds`, `keepInStock`) merges only after E, since the backend's DTOs refuse unknown fields; G (Estoque, new endpoints only) may merge before it.

- **CI workflow edits** (`.github/workflows/`) still need the user's yes.
  - The worker builds with `./...`, and its image is the API image, so M6 should need none.
  - If a step finds it does, it writes the change in its PR description and carries on.
- **Production database.** F documents the one-time `CREATE ROLE encomendo_platform` for an existing database, and the new `ENCOMENDO_PLATFORM_PASSWORD`. The user runs it before deploying the release that holds migration `0019`.
- **Android shell walkthrough.** KVM is still blocked (KB5127648).
  - I proves phone size at 390 × 844 in Playwright.
  - The device walkthrough stays pending with M3.5's, M4's and M5's.
  - The phone box and "Done when" stay partial for the shell half only.

## Decisions in this plan

ADR 0032 records them. The short form:

- **Directions:**
  - order → inventory (`StockReserver`, in the order's transaction);
  - purchasing → inventory (restock, receiving into stock);
  - production → order (the queue is read from orders, and board moves go through `app/order`);
  - inventory → catalog.
  Order never reads production. No cycle, no event handler.
- **Reserve at release** (the ADR 0031 "purchasable" moment); a short item stays on the bought path with `OutOfStock`.
- **Stock item** = catalog item + one choice per option marked "Separa o estoque". The order snapshot records which choices split stock. Movements are append-only. "Disponível" = "Em estoque" − reserved.
- **Reservation** from release to install: "Marcar como instalada" consumes it; cancel, removal or change releases it; "Com defeito" writes a unit off and reserves again, or falls to "A comprar".
- **Restock lines** are `pending` purchase-line rows with `stock_item_id`, sent and received like order lines.
- **Produção on:** the board drives in-house items (`409 item_moved_by_production` on the order's move endpoint, which keeps `ready → installed`). Off: as before M6.
- **"Na fila" is read**; a job row is written on its first write.
- **The stage list** is per store, 1 to 10 stages, edited by the Dono in Configurações.
- **New permission `production:assign`** (Dono, Admin); `production:write` moves jobs and lets a Funcionário take or drop one.
- **Capacity** is units started per week, a tenant setting (unset = no limit), with Monday-to-Sunday weeks in the store's time zone. Architecture section 7's `production_capacity` table is dropped for it.
- **The in-house forecast is computed when read** by a pure `schedule` function. Nothing is stored and nothing goes stale.
- **The worker** runs the daily check only:
  - it lists stores as `encomendo_platform` and checks each store in its own tenant scope;
  - it writes history on alert entry.
  The relay moves to M8.

## Ownership

This session is the only milestone 6 session. It owns `backend/cmd/api/main.go`, the new `backend/cmd/worker/main.go`, `backend/internal/adapter/http/router.go`, `docs/api/openapi.yaml` and the migrations folder. If parallel sessions start:

- 6.1 owns `openapi.yaml` (later changes go through 6.11);
- 6.5 owns the migrations;
- 6.11 owns `router.go` and `main.go`;
- 6.12 owns `cmd/worker` and the compose files.

## Steps

| Step | Goal | Model |
| --- | --- | --- |
| 6.1 | Code design and contract: inventory, production, restock, the worker, order and settings changes, problem codes | opus |
| 6.2 | `domain/inventory`: stock item and its choice key, movements, reservation, minimum, count | sonnet |
| 6.3 | `domain/production` (stage list, job, assignment) and the capacity plan in `domain/schedule` | sonnet |
| 6.4 | `domain/order` and `domain/catalog` changes: the stock lifecycle, `OutOfStock`, production-driven moves, the split-stock snapshot; "Separa o estoque" | opus |
| 6.5 | Migrations `0017_inventory`, `0018_production`, `0019_worker_grants`, with RLS | opus |
| 6.6 | `app/order`: reserve, release, consume and write-off through `StockReserver`; the `ForProduction` entry points; the in-house forecast and quote | opus |
| 6.7 | `app/inventory`: entry, adjust, count, minimum, the reserver surface, low stock, Hoje | sonnet |
| 6.8 | `app/production`: board, weeks, moves, assignment, stage list, Hoje | sonnet |
| 6.9 | `app/purchasing` changes: restock lines, receiving into stock, "Guardar no estoque" | sonnet |
| 6.10 | `adapter/postgres`: inventory and production repositories, purchasing restock, with the contract suites | sonnet |
| 6.11 | `inproc` adapters, HTTP handlers, routes, wiring, visibility tests, API e2e | sonnet |
| 6.12 | `cmd/worker`: the daily check, the platform role, compose services, deploy notes | opus |
| 6.13 | pt-BR wording for Estoque, Produção and the changed screens | done in the plan PR |
| 6.14 | Web `packages/api`: `inventory.ts`, `production.ts`, purchasing, settings and order changes | sonnet |
| 6.15 | Web Estoque: list, Entrada, Ajustar, Movimentos, minimum, Contagem, Repor estoque, menu | sonnet |
| 6.16 | Web Produção: board at workshop sizes, Semanas, assignment; Configurações stages and capacity | sonnet |
| 6.17 | Web changes: Catálogo "Separa o estoque", Compras and Receber itens, the order screen, Hoje | sonnet |
| 6.18 | Real stack on desktop and phone; update the M4 and M5 specs; close the milestone | sonnet |

**Order.**

- 6.1 first.
- 6.2, 6.3 and 6.4 are pure and run in parallel once 6.1 is merged.
- 6.5 needs 6.2–6.4, so the columns follow the domain.
- 6.6 needs 6.4 and 6.5. 6.7 and 6.8 need 6.6 (its ports), and run in parallel. 6.9 needs 6.7.
- 6.10 needs 6.5 and 6.7–6.9. 6.11 needs everything above. 6.12 needs 6.11.
- On the web side:
  - 6.13 is done in the plan PR;
  - 6.14 starts once 6.1 is merged;
  - 6.15 to 6.17 follow 6.14 against MSW;
  - 6.18 checks them against the real stack.

**Models.** Steps marked opus need `/model opus` or `claude --model opus`: 6.1, 6.4, 6.5, 6.6 and 6.12.

**Phone size.** Every web step builds its screen at desktop and at 390 × 844 (`web/CLAUDE.md`, Phone layouts). The Produção board and Contagem are workshop screens: 18 px text, 56 px targets and a 64 px primary action (ADR 0029). The build plan's phone box ticks in 6.18, partially, for the shell walkthrough.

---

### 6.1 Code design and contract

- **Goal:** write `docs/plans/m6-code-design.md` (packages, types and signatures, SQL, endpoints, problem codes, web files, test names, as M5's) and the M6 part of `docs/api/openapi.yaml`, marked `x-unserved` until 6.11. Ticks: part of "HTTP handlers and OpenAPI" (the contract half; the box ticks in 6.11).
- **Model:** opus. It fixes:
  - the cross-context ports and their permissions;
  - the capacity function's exact rules;
  - the schema;
  - the worker's scope;
  - the client-visibility edges.
- **Skill:** none. `/new-endpoint`'s contract section is the checklist for each operation.
- **Files and owner:** `docs/plans/m6-code-design.md`, `docs/api/openapi.yaml` (owned here) and `web/packages/api/src/types` regenerated (`make api-types`). Architecture section 7 was amended in the plan's PR (capacity in `tenant_settings`, no `production_capacity`).
- **Contract, at least:**
  - **Inventory:**
    - `GET /admin/inventory/stock` (stock items with choices, "Em estoque", "Reservado", "Disponível", minimum, low, "Revise o estoque");
    - `GET /admin/inventory/stock/{id}/movements`;
    - `POST /admin/inventory/entries` and `POST /admin/inventory/adjustments`, with `Idempotency-Key`;
    - `POST /admin/inventory/counts` (Contagem, with each stock item's version), with `Idempotency-Key`;
    - `PUT /admin/inventory/stock/{id}/minimum`;
    - `GET /admin/inventory/today`.
  - **Production:**
    - `GET /admin/production/board` (filter `mine`);
    - `GET /admin/production/weeks`;
    - on `/admin/production/jobs/{orderItemId}`: `POST …/start`, `POST …/next-stage`, `POST …/previous-stage`, and `POST …/finish` with `ok` or `defective` and a note;
    - `PUT …/assignee` (`production:assign`), `POST …/take` and `POST …/drop`;
    - `GET` and `PUT /admin/production/stages` (Dono);
    - `GET /admin/production/today`.
  - **Purchasing:**
    - `POST /admin/purchasing/restock-lines` (with `Idempotency-Key`) and `DELETE /admin/purchasing/restock-lines/{id}`;
    - restock lines in `to-buy` and `to-receive`;
    - a receipt line's `keepInStock` for a notice line.
  - **Settings:** `weeklyCapacity` (nullable).
  - **Catalog:** an option's `splitsStock`.
  - **Order:**
    - item views gain `reserved` and `outOfStock`, and the production stage name;
    - "Com defeito" on a reserved item;
    - the move endpoint documents `409 item_moved_by_production`.
  - **Problem codes for a disabled feature:** a request to Estoque or Produção while the store has it off.
- **Ports, with every method's contract:**
  - `order.StockReserver` (order → inventory);
  - `app/order`'s `ForProduction` (production → order);
  - purchasing's `Stock` (purchasing → inventory);
  - inventory's `Catalog` (inventory → catalog);
  - production's `Members` (production → tenancy).
- **The worker:**
  - the `encomendo_platform` grants;
  - how a store's check is scoped (a system principal), which tables it reads and how, and how its history entries are written;
  - how it records its last check;
  - the alert-entry dedup.
- **Tests:** none (docs and contract). `make api-types` and the contract lint in `web.yml` pass.
- **Reviewers:**
  - `tenancy-security-reviewer` on the contract and the worker scope: no stock count, stage, assignee or cost in any client-tier schema; the system principal opens nothing to the store page scope;
  - `web-reviewer` on the generated types.
- **Depends on:** nothing.

### 6.2 `domain/inventory`

- **Goal:** the parts below. Ticks: the inventory half of "`domain/inventory` … and `domain/production` …".
  - `stock_item.go`: a catalog item plus a choice key, the minimum, `Low(available)`, and a version;
  - `movement.go`: the kinds, quantity sign rules, a reason for an adjustment, a ref (C-number, order number);
  - `reservation.go`: reserve, release, consume, write-off;
  - `count.go`: a count gives one adjustment per difference.
- **Model:** sonnet. The code design and ADR 0032 hold the design.
- **Skill:** `/new-bounded-context` as the layout reference (its app and adapter parts come in 6.7 and 6.10).
- **Files:** `backend/internal/domain/inventory/`.
- **Tests (domain):**
  - the choice key is the same whatever the order of the choices, and leaves out options not marked "Separa o estoque";
  - "Em estoque" is the sum of movements, and "Disponível" leaves out active reservations;
  - an exit beyond what is on hand is refused (`ErrNotEnoughStock`);
  - an entry needs a positive quantity, and an adjustment needs a reason and a non-zero quantity;
  - a reservation can't be consumed or released twice, and a write-off consumes one unit and leaves the rest reserved;
  - a count with no difference gives no adjustment;
  - low stock exactly at the minimum is not low.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 6.1.

### 6.3 `domain/production` and the capacity plan

- **Goal:** the parts below. Ticks: the production half of "`domain/inventory` … and `domain/production` (job, stage, capacity, assignment)".
  - `stage.go`: the store's stage list (1 to 10, names of 1 to 40 characters, no repeats, the default "Em produção"; a stage with jobs can't be removed);
  - `job.go`: stage index, start, next, previous, finish with a check;
  - `assignment.go`: assign, take, drop, and who may do which;
  - `capacity.go` in `domain/schedule`, the pure plan: capacity, units started this week, today, the week start and the queue in release order give each item its start day and forecast; the 6-week load comes from the same function.
- **Model:** sonnet. The capacity rules are fixed in the code design.
- **Files:** `backend/internal/domain/production/`, `backend/internal/domain/schedule/capacity.go`.
- **Tests (domain):**
  - **Capacity**, as table tests:
    - no limit gives the plain production days (the M4 reference tests still pass);
    - an item that fits starts today;
    - a full week starts the item on next Monday;
    - an item larger than the capacity starts in the first empty week;
    - a week boundary in each Brazilian time zone;
    - releases on the same day are ordered by order number;
    - a cancelled earlier item moves later ones forward;
    - a fuzz test that no item starts before today, and that no week takes more than its capacity unless a single item is larger.
  - **Jobs:** no move past the last stage or before the first; "Com defeito" needs a note and goes back to the first stage.
  - **Assignment:** a Funcionário can't take an assigned job or drop someone else's.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 6.1.

### 6.4 `domain/order` and `domain/catalog` changes

- **Goal:** the parts below. Ticks: none alone; it serves the app steps.
  - The `stock` lifecycle (`reserved → installed`, or the bought path with `OutOfStock`), with `arrived` counting `reserved`.
  - `ReserveStock(results)` at release.
  - `ReleaseStock` on cancel, removal or change, and `ReserveAgain` after a change.
  - `WriteOffReserved(item, note)`.
  - In-house moves refused through `MoveItem` while Produção is on (`ErrItemMovedByProduction`), and the production entry points: `StartProduction`, `FinishProduction(check, note)`, `ReturnToQueue`.
  - The split-stock choices in the item snapshot.
  - `catalog.CustomizationOption` gains `SplitsStock`, allowed only on items whose origin is Estoque.
- **Model:** opus. It changes the aggregate's invariants and the assembly guard, which inventory and production then depend on.
- **Files:** `backend/internal/domain/order/`, `backend/internal/domain/catalog/`.
- **Tests (domain):**
  - a stock item reserved at release is ready on the release day plus its options' days;
  - a short one stays `to_buy` with `OutOfStock` and its lead time;
  - the assembly guard holds with reserved items and fails with a short one still to buy;
  - cancel asks to release every reservation;
  - a change of quantity releases and asks again;
  - a write-off with a note;
  - every in-house move through `MoveItem` except `ready → installed` is refused while Produção is on, and allowed while it is off;
  - the existing `TestAdvance_*` and M5 purchasing tables still pass;
  - `SplitsStock` on a non-stock item is refused.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 6.1.

### 6.5 Migrations `0017_inventory`, `0018_production`, `0019_worker_grants`

- **Goal:** the migrations below. Ticks: "Inventory and production migrations, with RLS and tests".
  - **0017:**
    - `stock_items` (`item_id`, the choice key and its choice ids, `min_quantity`, `version`);
    - `stock_movements` (append-only: `encomendo_app` gets `SELECT, INSERT` only);
    - `stock_reservations` (one active per order item);
    - `customization_options.splits_stock`;
    - the split-stock choices in the order item snapshot, `reserved` as an item status, and `order_item_progress` (`stock_state`), kept out of `order_items`, which has a client policy;
    - `purchase_lines.stock_item_id`, with a CHECK that a line has an order item, a removed one (`order_id` only) or a stock item, and a `pending` status for restock rows.
  - **0018:**
    - `production_stages` (the store's list);
    - `production_jobs` (one per order item, its stage, its assignee) and `order_item_progress.started_on`;
    - `tenant_settings.weekly_capacity` (nullable, 1 to 100000).
  - **0019:** `current_is_system()` and the `system_or_staff` policy (code design 1.1), the worker's tables, and grants to `encomendo_platform` (only the columns the worker lists: each store's id, time zone and suspension state).
- **Model:** opus. Schema, RLS and a new database role.
- **Skill:** `/new-migration`, once per file.
- **Files and owner:**
  - the migrations folder (owned here);
  - the RLS suite;
  - `deploy/postgres` (the role for new databases; 6.12 owns the compose side).
- **Must hold:**
  - composite tenant foreign keys everywhere;
  - **staff-only** RLS on every inventory and production table;
  - no client policy;
  - no audit trigger, since stock movements are their own log and production holds assignees;
  - a partial unique index for one active reservation per order item;
  - the movement table refuses `UPDATE` and `DELETE` for `encomendo_app` by grants;
  - `encomendo_platform` reads no tenant data beyond the listed columns and writes only its last-check table.
- **Tests (RLS, integration):**
  - the tenant cases for every new table;
  - the staff-only case: a store page scope reads zero rows;
  - the client case: zero rows;
  - `UPDATE` and `DELETE` on `stock_movements` are refused;
  - the purchase-line CHECK;
  - a second active reservation is refused;
  - `encomendo_platform` can read the store list and nothing from `orders`, `order_items` or `stock_items`;
  - a cross-tenant foreign key is refused.
- **Reviewers:** `tenancy-security-reviewer`, `go-reviewer`.
- **Depends on:** 6.2–6.4.

### 6.6 `app/order`: stock, production and the in-house forecast

- **Goal:** the `app/order` side of ADR 0032. Ticks: "`adapter/inproc/stock_reserver.go` implementing `order.StockReserver`" (with 6.11, which writes the adapter).
  - **`StockReserver` calls**, each in the order's transaction:
    - `Available` in the quote;
    - `Reserve` when the order becomes purchasable, through every path: the deposit, the owner's release, and leaving draft with the setting on;
    - `Release` on cancel, removal and change, then `Reserve` again;
    - `Consume` on install;
    - `WriteOff` on a defective reserved item.
  - **`ForProduction`:**
    - the queue (in-house `planned` items of purchasable orders, with order number, arrival limit, quantity, name, choices and release date);
    - the started items;
    - `Start`, `Finish`, `ReturnToQueue`.
    Each checks `production:write` and joins the caller's transaction.
  - **The in-house forecast on read**, with the capacity plan from 6.3 and `weekly_capacity` from the settings port, in the order screen, Hoje and the quote.
  - **The `StockReserver` port's fake and its contract suite**, plus the `ForProduction` port contract (against a real `app/order` with fakes).
- **Model:** opus. Cross-context design, transactions across two contexts, and permissions on a port another context calls.
- **Files:** `backend/internal/app/order/`, `backend/internal/app/production/` (port and fake only), `backend/internal/adapter/inproc/` (the production adapter), `backend/test/contract/`.
- **Tests (app with fakes):**
  - a reservation is made on each purchasable path and never for a draft or a quote;
  - a deposit paid again after a void reserves nothing twice;
  - a short item lands in purchasing's `ToBuy` read;
  - cancel releases everything;
  - install consumes;
  - every reservation write rolls back with a failed order write (fake tx);
  - Estoque off reserves nothing;
  - the forecast moves when an earlier order is cancelled, and is plain production days with no capacity;
  - the quote places the new order last;
  - `ForProduction` refuses a caller without `production:write`.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (ports another context calls).
- **Depends on:** 6.4, 6.5.

### 6.7 `app/inventory`

- **Goal:** the parts below. Ticks: "`app/inventory` (receive, adjust, reserve, release, low-stock alerts) and `app/production` …" (the inventory half).
  - The commands `Entry`, `Adjust`, `Count`, `SetMinimum`, and the reserver surface (`Available`, `Reserve`, `Release`, `Consume`, `WriteOff`) that `stock_reserver.go` wraps.
  - `Receive`, which purchasing calls for restock lines and leftovers.
  - The queries `Stock` (with "Revise o estoque"), `Movements`, `Suggest(stockItem)` (minimum − available, at least 1) and `Today` (low stock).
- **Model:** sonnet.
- **Files:** `backend/internal/app/inventory/`.
- **Tests (app with fakes, fixed clock and IDs):**
  - every command checks its permission: `inventory:adjust` for the Dono and Admin; reads for every staff role, so a Funcionário reads but doesn't adjust;
  - Estoque off refuses every call except the reserver's `Release` and `Consume` (existing reservations end normally);
  - an `Idempotency-Key` replay of an entry and a count answers the first result;
  - a count conflicts when a stock item moved since it was read;
  - `Reserve` of an exact choice key only;
  - low stock in `Today`.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 6.6.

### 6.8 `app/production`

- **Goal:** the parts below. Ticks: the production half of the `app/inventory` … `app/production` box.
  - The commands `Start`, `NextStage`, `PreviousStage`, `Finish`, `Assign`, `Take`, `Drop`, `SetStages`; the job row is written on the first write.
  - The queries `Board(mine)`, `Weeks(6)` and `Today`.
  - The weekly capacity is set through the tenancy settings update, not here.
- **Model:** sonnet.
- **Files:** `backend/internal/app/production/`.
- **Tests (app with fakes):**
  - permissions:
    - `production:write` for moves, take and drop;
    - `production:assign` for assign;
    - `settings:write` for stages;
    - a viewer reads only;
  - Produção off refuses everything;
  - `Finish` with a defect sends the item back through `ForProduction` and needs a note;
  - removing a stage that holds a job is refused;
  - `Weeks` matches the order screen's forecast for the same queue;
  - two people moving the same job is a version conflict.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 6.6.

### 6.9 `app/purchasing` changes

- **Goal:** the purchasing side of ADR 0032:
  - `AddRestockLine` (`purchase:write`, with the main supplier from the catalog, the quantity suggested by `Suggest`) and `RemoveRestockLine` while it is pending;
  - restock lines in `ToBuy` (badge "Estoque") and in the supplier message, summed like the rest;
  - receiving a restock line `ok` calls inventory's `Receive`, and `defective` leaves a new pending restock line;
  - a notice line received with `keepInStock` calls `Receive` (Estoque on, item of origin Estoque);
  - the `Stock` port and its fake;
  - `app/purchasing/fake`'s order items learn `reserved` and `Bought()` by state (review of PR B), checked by the `OrderItems` contract suite.
  Ticks: none alone; it serves "Restock" in ADR 0032 and the Compras parts of the web steps.
- **Model:** sonnet.
- **Files:** `backend/internal/app/purchasing/`.
- **Tests (app with fakes):**
  - a restock line is sent in a pedido de compra with order lines of the same supplier;
  - the message never names a client, and reads the same for a restock line (the M5 message test again);
  - a receipt of a restock line adds stock in the same transaction and rolls back with it;
  - `keepInStock` is refused while Estoque is off or for an item not of origin Estoque;
  - removing a sent restock line is refused.
- **Reviewers:** `go-reviewer`.
- **Depends on:** 6.7.

### 6.10 `adapter/postgres`

- **Goal:** the parts below. Ticks: none alone; it serves the HTTP box.
  - `inventory_repo.go`: sums with `Raw` where clearer, version checks, the reservation index mapped to a conflict.
  - `production_repo.go`.
  - The purchasing repository's restock lines.
  - The order repository's new columns, and the queue and started-this-week reads.
  - The tenancy settings' `weekly_capacity`.
- **Model:** sonnet.
- **Files:** `backend/internal/adapter/postgres/`, `backend/test/contract/`.
- **Tests (contract, integration):**
  - the inventory, production and `StockReserver` contract suites run against the fakes in `make test` and against Postgres in `make test-integration`;
  - "Em estoque" from movements;
  - concurrent reservations of the last unit: one wins and the other falls to the bought path;
  - the queue order with equal release dates.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer` (repositories).
- **Depends on:** 6.5, 6.7–6.9.

### 6.11 `inproc` adapters, HTTP, wiring

- **Goal:** the parts below. Ticks: "HTTP handlers and OpenAPI; Produção and Estoque hidden when the tenant setting is off", and "`adapter/inproc/stock_reserver.go`" with 6.6.
  - The adapters `stock_reserver.go`, `production_orders.go` (`ForProduction`), `purchasing_stock.go` and `inventory_catalog.go`.
  - Handlers and DTOs for every operation in 6.1, routes in `router.go` and wiring in `cmd/api/main.go`, with the `x-unserved` marks removed.
  - The feature-off problem answers.
  - Visibility tests: no stock, stage or assignee field in any tracking or client view; costs owner-only on restock lines.
  - The API e2e `TestInventory_*` and `TestProduction_*`, covering: a deposit reserves; a short item shows in Compras; install consumes; a restock is received into stock; a board path from Na fila to Pronto to Montagem; the mixed order of "Done when".
- **Model:** sonnet, with an Opus review of the inproc adapters and wiring before the PR.
- **Skill:** `/new-endpoint` for each operation.
- **Files and owner:** `backend/internal/adapter/inproc/`, `backend/internal/adapter/http/` (`router.go` owned here), `backend/cmd/api/main.go` (owned here), `docs/api/openapi.yaml`, `backend/test/e2e/`.
- **Tests:**
  - handler tests for status codes, problem codes, `Idempotency-Key` and permissions per role;
  - the API e2e against `docker compose up postgres redis api`.
- **Reviewers:** `go-reviewer`, `tenancy-security-reviewer`.
- **Depends on:** 6.6–6.10.

### 6.12 `cmd/worker` and deploy

- **Goal:** the parts below. Ticks: "`cmd/worker`: the daily Pode atrasar / Atrasada check" (reworded; ADR 0032).
  - **`cmd/worker/main.go`:**
    - it wakes hourly and checks each store after 06:00 local, once a day;
    - it lists stores as `encomendo_platform`;
    - it runs each store's check as `encomendo_app` in that store's scope, with the system principal from 6.1;
    - it writes the history entries on alert entry;
    - it records the last check.
  - `app/schedule`'s `CheckStore`.
  - The binary in the API image.
  - A `worker` service in `deploy/docker-compose.yml`, the dev file and `docker-compose.prod.yml`.
  - The role in `deploy/postgres` init for new databases.
  - `deploy/README.md`: the one-time `CREATE ROLE` for an existing database and `ENCOMENDO_PLATFORM_PASSWORD` in `prod.env.example`.
- **Model:** opus. A cross-tenant role, a system principal and RLS.
- **Files and owner:** `backend/cmd/worker/` (owned here), `backend/internal/app/schedule/`, `deploy/` (owned here), `deploy/api.Dockerfile`.
- **Tests:**
  - `CheckStore` with fakes:
    - an entry on entering each alert;
    - none while it stays;
    - a new one after it clears;
    - nothing for handed-over or cancelled orders;
    - the store's local day decides "once a day";
  - integration:
    - a check in one store writes nothing in another;
    - the platform connection reads no order;
    - the system scope reads no staff-only table it was not meant to.
  - `TestVerify_RefusesSystemAudience` in `adapter/auth`, and `TestRequireSystem_*` (review of PR B: `NewSystemPrincipal` exists from 6.4, but nothing may build one before `RequireSystem` and the system scope in `WithPrincipal` land here).
  - a worker smoke run in the compose stack.
- **Reviewers:** `tenancy-security-reviewer`, `go-reviewer`.
- **Depends on:** 6.11.

### 6.13 Wording

Done in this plan's PR: "Milestone 6 screens" in `docs/product/design-document.md`. The steps below use it as written. A gap found while building is filled in the same style and listed in that PR's description.

### 6.14 Web `packages/api`

- **Goal:** the parts below. Ticks: none alone.
  - `inventory.ts` and `production.ts`.
  - The changes to `purchasing.ts` (restock lines, `keepInStock`), `settings` (`weeklyCapacity`), `catalog` (`splitsStock`) and `orders` (reserved, `outOfStock`, stage, the new problem codes).
  - The MSW handlers from the contract.
- **Model:** sonnet.
- **Files:** `web/packages/api/`.
- **Tests (web):** unit tests per client function; the problem codes map to the wording.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 6.1.

### 6.15 Web Estoque

- **Goal:** `admin/features/estoque`:
  - the list (search, "Estoque baixo" filter, "Revise o estoque");
  - "Entrada" and "Ajustar" sheets;
  - "Movimentos";
  - "Estoque mínimo";
  - "Contagem" at workshop sizes;
  - "Repor estoque" (adds a restock line, then offers "Ver em Compras");
  - the menu entry, shown only with Estoque on, and read-only for a Funcionário or a Visualizador.
  Ticks: the Estoque half of "Estoque (list, adjust, movements, low-stock) and Produção (board, stages, capacity)".
- **Model:** sonnet.
- **Files:** `web/apps/admin/src/features/estoque/`, the menu.
- **Tests (web):**
  - unit tests for the sheets and the count's differences;
  - Playwright on MSW at desktop and 390 × 844, with no side scroll and ≥ 48 px targets (56 px in Contagem).
- **Reviewers:** `web-reviewer`.
- **Depends on:** 6.14.

### 6.16 Web Produção and its settings

- **Goal:**
  - `admin/features/producao`:
    - the board at workshop sizes, with columns on desktop, one column at a time with tabs on the phone, and "Minhas";
    - the job card's moves, "Com defeito" with its note, and assign, take and drop;
    - "Semanas";
    - the menu entry, shown only with Produção on.
  - Configurações: "Capacidade por semana" and the "Etapas da produção" list.
  Ticks: the Produção half of the web box.
- **Model:** sonnet.
- **Files:** `web/apps/admin/src/features/producao/`, `web/apps/admin/src/features/settings/`.
- **Tests (web):** unit tests for the board's moves and refusals; Playwright on MSW at desktop and 390 × 844 at workshop sizes.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 6.14.

### 6.17 Web changes to the existing screens

- **Goal:**
  - Catálogo: "Separa o estoque" on options of Estoque items.
  - Compras: restock lines with the badge "Estoque" and "Remover".
  - Receber itens: restock lines, and "Guardar no estoque" on notice lines.
  - The order screen:
    - "Reservado do estoque" and "Sem estoque" on stock items;
    - "Com defeito" on a reserved item;
    - the stage and "Ver em Produção" on in-house items while Produção is on;
    - the `item_moved_by_production` refusal;
    - the new history entries.
  - Hoje: "Estoque baixo" and "Produção desta semana".
  Ticks: none alone.
- **Model:** sonnet.
- **Files:** the `catalogo`, `compras`, `pedidos` and `hoje` feature folders.
- **Tests (web):** unit tests for each change; the M4 and M5 MSW specs updated.
- **Reviewers:** `web-reviewer`.
- **Depends on:** 6.15, 6.16.

### 6.18 Real stack, phone, close

- **Goal:**
  - Real-stack Playwright specs: `estoque.spec.ts`, `producao.spec.ts` and `phone-estoque-producao.spec.ts` at 390 × 844.
  - The "Done when" order: one order mixing `to_order`, `stock` and `in_house` items, whose delivery date comes from the slowest item, then deposit, reserve, buy, receive, produce, Montagem, delivered.
  - The M4 and M5 specs updated where Estoque or Produção is on.
  - The build plan ticked, with the Result section of this plan and the memory resume point.
  Ticks: "Estoque and Produção work at phone size …" (partial: the shell walkthrough) and "Done when" (partial: the shell half).
- **Model:** sonnet for the specs; Opus for the close.
- **Files:** `web/e2e/`, `docs/build-plan.md`, this plan.
- **Tests:** the Playwright suite twice in a row against the real stack; `make lint test test-integration`.
- **Reviewers:** `web-reviewer`, and `tenancy-security-reviewer` over the milestone's diff for the client-visibility hand-offs.
- **Depends on:** 6.11, 6.12, 6.17.

## Hand-offs already known

- **M7, store page dates for stock items:** an availability read (yes or no per item and choice) that never exposes counts to the store page scope; every stock table is staff-only.
- **M7:** see the code design, section 7: client projections never read `order_status_history`, `order_item_progress`, the alert marks or jobs, and the store page's stock date needs a lock-free yes or no read.
- **M8, the outbox relay**, built with its first handler.
