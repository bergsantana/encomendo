# 0034 — Milestone 8 hardening: the sinal moves the status, the outbox relay and staff notices, audit views, rate-limit ceilings, pt-BR collation, client account deletion, backups and test tooling

- Status: proposed (the points marked "(user)" were answered on 2026-11-29; the rest was settled while planning milestone 8, then changed by a security review of the design before any code: see "Changed by the design review")
- Date: 2026-11-29

## Context

Milestone 8 hardens what milestones 1 to 7 built (`docs/plans/m8-hardening.md`). It also takes the leftovers of milestone 7, which the user answered on 2026-11-29 as a "milestone 7.5" and then folded into this one.

This is where things stand:

- **The outbox** gets an event in the same transaction as each order, tenancy and portal write, and nothing reads it. `encomendo_app` may only insert. The worker's platform role is read-only (`default_transaction_read_only`) and has no grant on the outbox at all. The events written so far never had a consumer.
- **Every email sent today carries a secret:** a reset code, a login code, an invitation link, or a tracking link. None of them may be stored, so none can move to the outbox (ADR 0033).
- **`audit_log`** holds whole before and after rows from 14 tables, written by `audit_row()`. Every staff role can read them through RLS, but no Go code reads them. Cost, supplier, purchasing, stock and production tables were left out, because every role could read the log.
- **Rate limits** exist only on `/auth`, client sign-in and the store page (ADR 0021). `/api/v1/admin/*` and `/api/v1/me/*` have none, beyond a few per-user caps inside handlers. No test notices a route without a rule.
- **Names sort by `lower(name)`**, which is byte order: "Água" comes after "Zebra". The fakes don't even agree among themselves: the supplier fake does no lower-casing.
- **A client account can't be deleted.** The `ON DELETE SET NULL` on `orders.client_account_id` hits the M7 guard trigger, and the orders' audit rows need a tenant.
- **Production has no backups.**

## Decision

### The user's answers

- **M7.5 folds into M8 (user).** Its answers stand:
  - the sinal moves the status;
  - the swap sheet is reworded;
  - store page photos get their own rule;
  - staff emails are ASCII only. Since `identity.ParseEmail` itself refuses non-ASCII, so are invitation, customer and placed-contact emails, and Google's hosted domain is compared ASCII-only. A stored non-ASCII email would no longer restore; production has none;
  - Claude opens the `feat/m7-deploy-ci` PR;
  - a phone over `adb` walks M3.5 to M8.
- **The outbox's first handler emails staff about store page orders (user).** One email per order, to each member who has "Avisos por e-mail" on. It is on by default for the Dono and off for everyone else, and each member sets it in their own "Minha conta".
- **Audit views (user):**
  - The Dono and the Admin read them, through the new permission `audit:read`.
  - Cost, supplier, purchasing, stock and production tables join the audit.
  - The view drops cost and price-paid fields for anyone who is not the owner (`identity.SeesCosts`).
- **Retention (user):** audit rows are kept 12 months and relayed outbox events 30 days. The worker purges both every night.
- **Rate-limit ceilings everywhere (user):**
  - a per-user ceiling on every admin and `/me` route, one number for reads and one for writes;
  - a per-IP ceiling on every route that has no per-IP rule yet;
  - a test that fails when a route has no rule and is not on the exempt list.
- **Backups (user):** WAL-G archives the WAL continuously and takes a nightly base backup to a separate, encrypted R2 bucket. That allows a restore to any minute of the last 14 days. The drill runs from a script against the local stack, and the user repeats it on the production host before launch.
- **Load test (user):** k6, run from its Docker image, against the built-image stack. There is a manual workflow, and the results are written up in `docs/`.
- **Mutation testing (user):** gremlins, installed in the nightly workflow with `go install`, so it is not a module dependency. The nightly run fails below a floor about 5 points under the first run's score, and it never runs on PRs. The user restated that GORM stays the ORM.
- **Android shell smoke test (user):** an emulator job in CI, run nightly and by hand, with a UiAutomator test. The walkthrough on a physical phone stays a separate step.
- **pt-BR collation (user):** every list sorted by name uses it: stores in the picker, catalog items and kits, categories, customers, suppliers, stock items and templates. Equipe stays in join order, because it is not sorted by name.
- **Workflow edits (user):** the user runs `gh auth refresh -s workflow` once. Claude opens the workflow PRs, and the user approves each one before it merges.
- **Client account deletion (user):** "Excluir minha conta" in Minhas encomendas.

### The sinal moves the status

- `workflow.Workflow.FirstAfter(p Phase) (Status, bool)` returns the first status of the list after the last status of phase `p`.
- `Order.RecordPayment` confirms the deposit. If the order's status is then in `awaiting_deposit`, it also moves the order to `FirstAfter(awaiting_deposit)`, checking every phase the move enters, as `Advance` does. `Order.Release` (Liberar sem sinal) does the same.
- The move is recorded as a `HistoryStatus` entry with no user. The web reads that as "O sistema moveu para {status}". The release entry stays the owner's. The app publishes `order.Advanced` alongside `order.deposit_confirmed` or `order.released`.
- **The user said "the next status of its own list".** This reads it as the first status after the waiting ones. In every preset that is the very next status. In a list with two waiting statuses, a sinal that moved the order to the second one would leave it still waiting, which the answer did not mean.
- The rule branches only on the phase (rule 9). Staff orders and store page orders follow it alike.

### The outbox relay

- **It runs in the worker, store by store, as `encomendo_app` in the store's system scope**, as the daily check does. The platform role stays read-only. It gets `SELECT (tenant_id, published_at, failed_at, next_attempt_at)` on `outbox_events` with a `platform_list` policy, only to find the stores that have pending events.
- **What `encomendo_app` gets.** Until now it never read the outbox. It now gets `SELECT`, `UPDATE (published_at, attempts, next_attempt_at, last_error, failed_at)` and `DELETE` on `outbox_events`, under policies that need `current_is_system()` and the row's own tenant.
  - The `FOR ALL` `tenant_isolation` policy on `outbox_events` is dropped and replaced by an `INSERT`-only `outbox_write`. Otherwise, once those grants exist, every scope with a tenant could read, change and delete the store's events: staff, invitation preview and acceptance, and sign-up.
  - So only the system scope reads, changes or deletes events. The M7 store fence keeps the store page scope out as well.
- **`last_error`** holds the error's kind and a fixed text, never an email address or the payload.
- **No separate worker role (considered, declined).** The API and the worker share `encomendo_app`, so an SQL injection in the API could set `app.system` and reach the relay's rights. But the same injection could already set `app.tenant_id` to another store, which is worse. A worker-only login role would add a production step and protect little. Revisit this if the API ever stops sharing the role's tenant powers.
- **A batch** of 10 events is claimed with `FOR UPDATE SKIP LOCKED` in one short transaction that leases them: their `next_attempt_at` moves ahead by the lease, and their `attempts` grow by one.
  - The lease (about 17 minutes) is longer than the batch's worst case, 10 hand-overs of at most a minute and 10 marks of at most 10 seconds, so two workers never handle the same event. A worker that dies leaves the events due again when the lease ends.
  - The claim counts the attempt, so an event that kills the worker before it is marked still runs out of attempts. Once past 10, it is set failed without running.
  - Each handler then runs outside any transaction, within a minute, and a panic counts as an ordinary failure. Each event is marked in a transaction of its own, which outlives a shutdown by up to 10 seconds. So a slow mail server holds no lock or connection, a panicking event never wedges the outbox, and a later failure never sends an earlier event again.
- **Delivery is at least once.**
  - A handler that succeeds marks the event published.
  - A failure adds an attempt and sets `next_attempt_at` with exponential backoff (1 minute doubling, at most 1 hour).
  - After 10 attempts the event is set `failed_at`, logged as an error and left for a person to look at.
  - A crash between sending and marking can send an email twice. That is accepted.
  - The store page order email tries every recipient. It fails, to be retried, when none went out or when the handler's minute ran out. A retry emails everyone again, so a member whose message alone fails misses that one notice.
  - A known limit: with a mail server so slow that each message takes its whole 10 seconds, a store with more than about 6 opted-in members never gets through the minute, and the last members miss the notice after 10 attempts. A per-recipient sent marker fixes it if teams grow that large.
- **A round** drains at most 25 batches per store, and a batch with a failed hand-over ends that store's round, so a mail server that is down costs each round one batch per store and the daily check is not held up for hours.
- **An event name with no handler** is marked published at once, so the queue never fills with events nobody reads.
- **The migration marks every existing event published.** They had no consumer when they were written, so relaying them now would email staff about orders that may be weeks old.
- The relay polls every `OUTBOX_INTERVAL` (default 30 s), apart from the daily check's `WORKER_INTERVAL`.

### Staff notices

- `order.Created` gains `Origin`. Older events have none and are read as `admin`.
- **The handler is `apporder.StaffNotices.StoreOrderPlaced`**, a use case in the order context that `authz.RequireSystem` guards. It reads the order and asks two ports:
  - `StaffRecipients` (inproc over `apptenancy`): the members whose switch is on;
  - `StaffMailer` (`adapter/notify`).
- So there is no new bounded context, and order never imports tenancy.
- **The switch** is `memberships.notify_store_orders`:
  - false by default;
  - set true for the owner in the migration and when a store is created;
  - kept when a role changes.
- **The email carries no client data:** no name, phone, email or address. It has the store, the order number, the number of items, the total, the sinal to confirm, and a link to the order in the admin. Email crosses third-party servers, and staff see the client in the admin. This follows the rule for supplier messages.

### Audit views

- **A new bounded context, `audit`**, read only:
  - `domain/audit` holds the field catalogue and `Explain`;
  - `app/audit` holds `List` and `Purge`;
  - `adapter/postgres/audit_repo.go` holds the reads.
  - The triggers stay the writer. Nothing in Go writes the log.
- **`audit_log` gains two columns:**
  - `xact_id`, so the rows of one write show as one entry. It is set from `pg_current_xact_id()` by `audit_row()` and is null on rows written before M8. A null row is its own entry, so the migration doesn't make all past history one "transaction".
  - `actor_kind`, which `audit_row()` reads from the scope:
    - `system` for the worker;
    - `store` for the store page;
    - `member` when there is a staff user;
    - `client` when there is a client account;
    - `anonymous` otherwise: invitation preview and acceptance, and sign-up before the user exists.
  - Old rows are backfilled: `member` with a user, `store` for order rows inserted with none, `anonymous` for the rest.
- **The field catalogue** in `domain/audit` lists, for each audited table:
  - its area, its subject, and the fields that may be shown;
  - each field's pt-BR label, its kind (text, money, date, date and time, number, yes/no, list), and whether it is a cost.
- **A field the catalogue doesn't list is never shown,** so a new column stays out of the view until someone labels it. Ids, tenant ids, versions, timestamps and `*_hash` columns are never listed.
- **Cost fields** are dropped unless the reader `SeesCosts`. A row left with no field, such as an `item_costs` row for an Admin, is dropped whole.
- **Entry ids and page cursors are opaque.** `xact_id` and `audit_log.id` count for the whole cluster, so showing them would let a store watch other stores' activity. The id is an HMAC of the store, the transaction and its first row, and the cursor is sealed (AES-GCM). Both use a key derived from the reset-code key, as ADR 0021 derives the rate-limit key. Only the server reads them back, under RLS.
- **Only a staff member's entry names the actor.** A client account id spans stores, so a `client` actor carries its kind alone.
- **The labels are pt-BR strings in the backend,** like the supplier message and the problem titles. That keeps one source. They use no niche word.
- **Subject labels that aren't in the rows** (an order's number for a payment, an item's name for an order item) are read in the reader's own staff transaction, through each context's read use case with its normal permission. When the reader lacks the permission, the subject's generic word is shown. They are never read in a system scope from the API, because only `cmd/worker` makes system principals and the staff-only tables refuse a system scope anyway.
- **RLS stays `staff_read`.** As with `item_costs`, the owner-only rule lives in the app layer, because RLS doesn't know roles. `audit:read` is held by `owner` and `admin`.
- **New triggers** on `item_costs`, `suppliers`, `supplier_items`, `supplier_orders`, `purchase_lines`, `purchase_line_costs`, `stock_items`, `stock_movements`, `production_jobs` and `production_stages`.
- **The cost columns** include `item_costs.cost_cents`, `supplier_items.cost_cents` and `purchase_line_costs.paid_cost_cents`, which is the price paid.
- **A schema-driven test** fails when any column of an audited table whose name contains `cost`, `paid` or `margin` (`safety_margin`, a number of days, excepted) isn't catalogued as a cost. So a new cost column can't slip through.
- **Still not audited:**
  - `order_item_sourcing`, a snapshot already shown by the order;
  - `order_messages`, which is itself a log;
  - `stock_reservations`, which is derived;
  - `receipts`, which hold only who received and when: the purchase lines they move carry the change;
  - `photos` and `receipt_photos`, which are keys only;
  - `idempotency_keys`.
- **The purge** is `app/audit.Purge`, run nightly by the worker in each store's system scope. A `DELETE` policy, paired with a `SELECT` policy for the system scope (a delete reads first, and `staff_read` needs a user), lets it remove only rows older than 12 months.

### Rate-limit ceilings (amends ADR 0021)

| Rule | Keyed on | Limit | Window | Where |
| --- | --- | --- | --- | --- |
| `api-ip` | IP | 300 | 10 minutes | every `/api/v1/admin` and `/api/v1/me` route: counts only requests whose token authn refuses (a genuine but expired token is never counted) |
| `switch-tenant` | IP | 300 | 10 minutes | `POST /auth/switch-tenant`, every request (it has no bearer, and its own rule so a flood of junk tokens at the admin routes can't block "Trocar de loja") |
| `health` | IP | 120 | 1 minute | `GET /healthz`, `GET /readyz` (`/readyz` is proxied publicly by nginx and pings Postgres and Redis) |
| `admin-read` | user | 600 | 1 minute | every admin `GET`, after authn |
| `admin-write` | user | 120 | 1 minute | every other admin method, after authn |
| `me-read` | client account | 300 | 1 minute | `/api/v1/me` `GET`s |
| `me-write` | client account | 30 | 1 minute | `/api/v1/me` writes, deletion included |
| `store-photo` | IP | 3000 | 10 minutes | `GET /api/v1/store/photos/{photoId}`, in place of `store-page` (M7.5) |

- **The per-user ceilings run in a middleware after authn,** not in the handlers. A ceiling is the same for every route, unlike ADR 0021's per-email caps. The specific per-user caps in handlers (photo uploads, invitations, new stores) stay as they are and count as well.
- **`api-ip` counts only failed authentication.** Authenticated traffic is limited only by its principal. A per-IP ceiling on every request would let any website a staff member opens, with no-cors requests, or a stranger behind the same carrier NAT, lock a whole shop out of the admin for ten minutes. A request with no token or a bad one spends the IP's budget, and past it gets `429` instead of `401`.
  - **Authn still runs on every request, including those past the limit.** The `Limiter` can only count, not peek, so the middleware runs authn first and counts only if authn refuses. Each request past the limit costs one signature check (bounded by `MaxTokenLength`, 2048 bytes). It is also what lets a valid token through while a stranger has spent the IP's budget.
  - **A genuine but expired token is the exception:** one whose signature, `typ`, `kid`, issuer, audience and claims all verify, and whose only fault is a passed `exp`. It is never counted and always gets its `401`, never a `429`. The web client refreshes only after a `401`, and an access token lives 15 minutes, so a `429` would end every session on an IP whose budget a stranger spent. The verifier proves "genuine" by verifying the token again at a moment inside its own lifetime (`appidentity.ErrAccessTokenExpired`), so a forged token with a past `exp` never gets the exception. The exemption covers tokens expired for up to 24 hours (`auth.ExpiredTokenWindow`), so a tab left open overnight still refreshes; an older token is an ordinary, counted refusal, since a free account could otherwise keep one for ever. A client can tell a genuine expired token from a forged one only once the IP's budget is spent (401 against 429), which grants nothing: the answer reveals nothing about a token the client does not already hold. A 503 from an unreadable denylist is not counted either.
- **On `/me` writes, the origin check runs before any limit,** as on `/auth`, so a cross-site page can't spend a client's budget.
- **Exempt:** `POST /auth/logout` and `POST /auth/client/logout`, because a logout must always work.
- **Every route registers through one recording builder,** and the mux is unexported. The router test checks the recorded table against the paths in `openapi.yaml` too, and proves each rule with a limiter that refuses.
- **Redis down lets the request through,** as for every rule.

### pt-BR collation

- **Migration `0024` creates the collation** `encomendo_ptbr (provider = icu, locale = 'pt-BR', deterministic = true)`. `postgres:17-alpine` is built `--with-icu`.
- **The `lower(name)` paging indexes are replaced** by `(tenant_id, name COLLATE encomendo_ptbr, id)`. The keyset compares `(name COLLATE encomendo_ptbr, id)`.
- **The uniqueness indexes on `lower(name)` stay**, for categories and attributes. They are about equality, not order.
- **The fakes** sort with `golang.org/x/text/collate` (`language.BrazilianPortuguese`). The module is already in `go.sum` as indirect, and it becomes direct. Each name-paged port's contract suite pins one fixed list of names:
  - accents ("Água", "Ágata", "abacaxi", "Zebra");
  - case ("ana", "Ana");
  - digits and punctuation.
  - Both sides must return it in the same order.
- **ICU and CLDR can differ in rare punctuation cases.** If the contract finds one, the list says which order wins.
- **After an ICU upgrade in the Postgres image, the indexes must be rebuilt** (`REINDEX` and `ALTER COLLATION ... REFRESH VERSION`). `deploy/README.md` says so, and Postgres warns about a version mismatch.

### Client account deletion

- `DELETE /api/v1/me` first revokes every refresh family of the account through the existing revoke, which denylists their recent access tokens, so other devices end too. Then, in the same transaction, the repository:
  - calls `client_unlink_own_orders()`;
  - deletes the account's login codes (by its identities' emails) with `encomendo_app`'s own grants of 0002;
  - deletes the account. The cascade removes the identities, families and tokens.
- **`client_unlink_own_orders()`** is a `SECURITY DEFINER` function owned by `encomendo_store_fn`, the one role the 0021 guard trigger lets change `orders.client_account_id`:
  - **It takes no parameter.** It acts on `current_client_account_id()`, and raises unless the scope is a client's: no user, no store page and no system flag.
  - **It collects the stores** of the account's linked orders (`array_agg(DISTINCT tenant_id)`) while the client read policy still applies, before it changes any setting.
  - **For each store,** it sets that store's tenant, clears `client_account_id` on the store's orders (the guard trigger and the audit rows hold), and adds the history entry "O cliente excluiu a conta" (kind `client_deleted`).
  - **It is declared `SET app.tenant_id = ''`,** so Postgres puts the caller's value back on every exit, an error or a later early `RETURN` included. Attaching a custom setting to a function needs a one-time `GRANT SET ON PARAMETER app.tenant_id TO encomendo_owner`, given by the superuser in `deploy/postgres/database.sqlinc`.
  - **No lock is taken.** A claim that links another order meanwhile makes the account's `DELETE` cascade into the guard trigger, and the whole transaction fails safely; the client tries again.
  - **Its only new grant** is `INSERT` on `order_status_history`. It already held `SELECT` and `UPDATE (client_account_id)` on `orders`.
- **The client origin check exempts a bodyless `DELETE` from the Content-Type rule:** one with no body and no Content-Type header. The request has no body, so the web client sends no Content-Type, and a browser preflights a `DELETE` whatever its headers, which is all the rule forces on a `POST`. The Origin check still applies.
- `client_login_attempts` stay for the existing purge: they are per-email abuse budgets, not account data. The stores' audit rows of the unlinked orders keep the account's id in `old_row` until the 12-month purge.
- **`customers.client_account_id` is not touched.** Nothing ever writes it, so there is nothing to clear, and reaching it would open customers outside the store scope.
- **The orders and the store's customer rows stay.** They are the store's records of a sale.
- **Tracking links keep working.** Unlinking by a store rotates the link because the store took the order from someone. Here the client leaves on their own, and the link in their messages is still theirs.
- **The answer clears the client cookie** with the attributes it was set with (the logout helper), and the caller's access token goes on the denylist. One confirmation dialog is enough: client sessions are short and the action changes no store's data.
- **Accepted:** an unlinked order whose link was not rotated can be claimed again by whoever holds the link. That is normally the client themselves, with a new account.

### Backups

- **The image.** `deploy/postgres/Dockerfile` is the Debian `postgres:17`, pinned by digest, plus a WAL-G release binary pinned by version and SHA-256. Not Alpine: WAL-G's release binary is linked against glibc and does not start on musl, and building it from source would put an unreviewed toolchain in the image. The major version, and so the data format, is unchanged. `release.yml` publishes it as `{IMAGE_REPO}/postgres`.
- **The locale.** A new production volume is made with `--locale-provider=builtin --builtin-locale=C.UTF-8`, so text sorts by code point like the Alpine image that development, CI and the integration tests use. A volume made by the old Alpine image keeps its locale and needs `REINDEX DATABASE encomendo`, with only Postgres running, before the API starts (`docs/operations/backup-restore.md`).
- **Settings:**
  - `archive_mode = on`;
  - `archive_command = 'wal-g wal-push %p'`;
  - `archive_timeout = 300`, so at most 5 minutes of writes are at risk.
- **A `backup` sidecar** from the same image shares the data volume. It runs `wal-g backup-push` every night.
  - It connects as `encomendo_backup`, created by `init-prod.sh`, never as the `postgres` superuser. The role is `LOGIN NOREPLICATION`, which is less than the `REPLICATION` this ADR first named: `backup-push` needs only `EXECUTE` on `pg_backup_start` and `pg_backup_stop`, the predefined role `pg_read_all_settings` (it reads `data_directory`) and `CONNECT` on `encomendo`. It reads no table.
  - Retention is done by the bucket, not by `wal-g delete`. An R2 bucket lock keeps every object for 14 days, and a lifecycle rule deletes it after 15. So the backup token, which can write, can't erase recent backups.
  - It records the time of its last success, which `scripts/backup-status.sh` reads. The same script reports a WAL segment waiting more than 15 minutes to be archived (or a failed attempt newer than the last success), so "backup older than 26 hours" and "WAL archiving stopped" can be alerted on.
  - `WALG_PREVENT_WAL_OVERWRITE=true`: a segment already in the bucket is not uploaded again, so a retry after a lost answer does not run into the bucket lock.
- **Encryption:** libsodium, with the key read from a Docker secret file (`WALG_LIBSODIUM_KEY_PATH`), never an environment variable. The user generates it, keeps a copy away from the host, and loses every backup if both copies go.
- **The bucket** is a separate R2 bucket, `encomendo-backups`, with its own token, scoped Object Read and Write to that bucket only. The API's storage token can't reach it.
- **Photos in R2 are not backed up in v1.** They rely on R2's durability, and a photo deleted by mistake can't be recovered. Recorded as a risk.

### Test tooling

- **API e2e:** one journey test, `TestJourney_SignUpToHandover`, from sign-up to delivery and to pickup, with the order placed on the store page. The compose e2e stack gains the worker and Mailpit, so the staff email is checked too.
- **Playwright:** a CI job, `e2e-stack`, in `web.yml` runs the real-stack specs at desktop and phone size against `make stack-up`.
- **Load test:** `test/load/`, with seed SQL run as the superuser for 50 published stores and a store with 500 active orders.
  - k6 spreads its clients over public addresses in `X-Forwarded-For`. The local stack trusts its private-range proxies (ADR 0021), so the per-IP limits stay on and are measured.
  - Store page reads must hold p95 under 300 ms with no errors at 100 requests/s.
  - Compras "A comprar" for the 500-order store must hold p95 under 500 ms at 5 requests/s, the check ADR 0031 asked for.
- **Mutation:** `backend/.gremlins.yaml` and `.github/workflows/mutation.yml`, run nightly.
- **Shell smoke:** `web/apps/android/android/app/src/androidTest/`, with UiAutomator and AndroidX Test (new test-only dependencies). `.github/workflows/android-shell.yml` boots an emulator with `reactivecircus/android-emulator-runner`, pinned by SHA. The test checks "Entrar", a sign-in and Hoje against the CI stack.

## Consequences

- The relay and the purge give `encomendo_app` read, update and delete rights it never had, though only in a system scope. The RLS suite gains those cases: a staff scope, a store page scope and a client scope each read, update and delete nothing in the outbox, and delete nothing in the audit log.
- Every authenticated admin or `/me` request costs one more Redis round trip, for its principal. A refused token costs one for the IP. The load test measures it.
- Admins now see who changed what across the store, customers' phones and the store's PIX key included. They could already see those on their own screens. Costs stay the owner's.
- A client who deletes their account loses Minhas encomendas but keeps their tracking links. Each store keeps its sale.
- Restoring photos is out of scope. A restore brings back the database to any minute of the last 14 days.
- New dependencies:
  - `golang.org/x/text`, direct;
  - WAL-G, in the Postgres image;
  - k6 and gremlins, in CI only;
  - AndroidX Test and UiAutomator, test only;
  - `android-emulator-runner`, a CI action.
- Each one is justified in its PR.

## Changed by the design review (2026-11-29)

A `tenancy-security-reviewer` pass over this ADR and the code design, before any code, changed these points. The sections above already say the new version.

- `client_delete_account` takes no parameter, restores the tenant through its `SET` clause, locks the account, and no longer touches customers. Revoking the families comes first.
- The outbox's `FOR ALL` `tenant_isolation` policy is dropped in favour of an `INSERT`-only one.
- Audit subject labels come from the reader's own transaction, not a system scope.
- `api-ip` counts only failed authentication, and `/readyz` and `/healthz` get the `health` rule. The route test is built on a recording builder and cross-checked with `openapi.yaml`.
- `actor_kind` gains `anonymous`. Old rows are backfilled, `xact_id` is null on old rows, and the purge has its `SELECT` policy.
- The migration's data updates run inside the `NO FORCE` / `FORCE` bracket of 0016, since `encomendo_owner` doesn't bypass RLS.
- `encomendo_store_fn` gets `INSERT (actor_kind)` on `audit_log` if `audit_row()` names the column.
- The price paid is `purchase_line_costs.paid_cost_cents`, audited and flagged. A schema test guards the cost flags.
- Backups use an `encomendo_backup` role, a key file, and bucket-held retention.
- Declined: a worker-only database role (see "The outbox relay").
