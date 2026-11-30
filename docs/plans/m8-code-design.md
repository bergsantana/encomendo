# Milestone 8 — code design

Written 2026-11-29 on Opus with the plan (`docs/plans/m8-hardening.md`). Decisions: ADR 0034. Wording: "Milestone 8 screens" in `docs/product/design-document.md`.

This file says what each step builds: types, signatures, SQL and the tests that pin them. Where a name here and the code disagree once a step is merged, the code wins, and the step corrects this file in its PR.

Conventions, as in M4–M7:

- Each use case calls `authz.Require…` first, runs in one `WithinTx`, and returns a view.
- System work (the worker) runs in `shared.NewSystemPrincipal(tenant)` and is guarded by `authz.RequireSystem`.
- GORM is the ORM in every repository. `Raw` is used only where the builder gets unclear (the relay claim, the transaction pages of the audit), always with bound parameters.

---

## 1. Domain

### 1.1 `domain/workflow` (step 8.2)

```go
// FirstAfter returns the first status of the list after the last status of
// phase p, and false when p is not in the list or nothing follows it.
// Cancelled is never returned.
func (w Workflow) FirstAfter(p Phase) (Status, bool)
```

Tests: every preset; a list where `awaiting_deposit` has two statuses (a fixture) returns the first status of the next phase; `handed_over` returns false.

### 1.2 `domain/order` (step 8.2)

**The sinal moves the status.** ADR 0034 settles how to read the answer. *As built in step 8.2:*

- `RecordPayment` and `Release` keep their signatures. When the payment first confirms the deposit, or the owner releases the order, `moveOnFromDeposit(now)` runs:
  - it is a no-op unless the status is in `awaiting_deposit`. That covers a staff order with "Liberar compras antes do sinal" that has already moved, a draft, and a second confirmation after a void;
  - otherwise it moves the order to `o.workflow.FirstAfter(awaiting_deposit)` when that move's guards hold.
- **A guard that fails means no move,** not an error. In a list that goes straight to `ready` with items still to arrive, the sinal is still recorded and staff move the order. Refusing the payment would be worse.
- **The history entry:** `HistoryEntry{Kind: HistoryStatus, From, To, At: now}` with a zero `By`, the first userless status entry. The admin already renders it as "O sistema moveu para {status}".
- **The app layer compares the status** before and after (`systemMove` in `app/order/moves.go`) and publishes `order.Advanced` after `PaymentRecorded`/`DepositConfirmed` or `Released`. That avoids a new return type across 43 test call sites.
- **`Created` gains `Origin`:**

  ```go
  type Created struct { Order; Number; Workflow; Version; Origin Origin `json:"origin"` }
  ```

  A missing origin decodes as `OriginAdmin` (`UnmarshalJSON` on `Origin`, or a default in the relay's decoder: 8.11 picks one).
- **Read `store_first_deposit_status(uuid,int,text)` (0021) first.** If the client views work out a "first deposit status", the moved status must agree with it. 8.15's tracking test pins that.

Tests: the plan's 8.2 list.

### 1.3 `domain/identity` (step 8.3)

- `ParseEmail` refuses any byte ≥ `utf8.RuneSelf`, with the message "Confira o e-mail.". That is the body of `ParseClientEmail` today, and `ParseClientEmail` is removed.
- Every caller moves to `ParseEmail`: `google.go`, `smtp.go`, `client_code.go` and the confirmation limiter.
- No restore path is lenient. Production has no real staff accounts (M7.5 answer).

### 1.4 `domain/tenancy` (step 8.3)

```go
// NotifiesStoreOrders reports whether the member gets the store page order
// email. New owners start with it on, every other role with it off; a role
// change keeps it.
func (m *Membership) NotifiesStoreOrders() bool
// SetStoreOrderNotices sets it.
func (m *Membership) SetStoreOrderNotices(on bool)
```

`MembershipRecord` and `RestoreMembership` gain the field.

### 1.5 `domain/audit` (step 8.4)

A new, read-only context. Its `doc.go` says: the database triggers write the log; this package only explains it; nothing outside the catalogue is ever shown.

```go
type Area string       // equipe, configuracoes, catalogo, fornecedores, clientes, pedidos, compras, estoque, producao, pagina_da_loja
type ActorKind string  // member, system, store, client, anonymous
type RowAction string  // insert, update, delete
type FieldKind string  // text, money, date, datetime, number, bool, list
type SubjectKind string // membership, invitation, settings, category, attribute, item, kit, supplier,
                        // customer, order, supplier_order, stock_item, production_job, production_stages, storefront

// Row is one audit_log row as the repository reads it.
type Row struct {
	ID        int64
	Xact      uint64 // 0 for rows written before 0023: such a row is its own entry
	At        time.Time
	Table     string
	Action    RowAction
	Actor     shared.UserID // zero unless ActorKind is member
	ActorKind ActorKind
	Old, New  map[string]json.RawMessage
}

// Field is one column that may be shown.
type Field struct {
	Column string
	Label  string // pt-BR, no niche word
	Kind   FieldKind
	Cost   bool   // shown only to a reader who SeesCosts
}

// Table says how one audited table is explained.
type Table struct {
	Name    string
	Area    Area
	Subject SubjectKind
	// Parent is the column naming the root subject for a child table
	// (order_items.order_id → order); empty for a root table.
	Parent      string
	ParentKind  SubjectKind
	LabelColumn string // name, number, email …; empty when the label comes from a lookup
	Fields      []Field
}

// Catalogue returns every audited table. Its names match the tables with
// an audit trigger (0006, 0008, 0012, 0013, 0020, 0023); a migration test
// compares the two.
func Catalogue() []Table

type Viewer struct{ SeesCosts bool }

// Entry is one write as a person reads it: the rows of one transaction.
type Entry struct {
	Key       string // "{xact}-{first row id}", stable across pages
	At        time.Time
	Actor     shared.UserID
	ActorKind ActorKind
	Action    RowAction // of the subject's own row; update when only children changed
	Area      Area
	Subject   Subject
	Changes   []Change
}
type Subject struct{ Kind SubjectKind; ID string; Label string } // Label empty → the app looks it up
type Change struct {
	Table    string
	Row      RowAction
	Part     string // for a child row, whose it is: "Item {nome}", "Pagamento de R$ 300,00 (Pix)"; empty for the subject's own
	Field    string
	Label    string
	Kind     FieldKind
	From, To json.RawMessage // absent on insert / delete respectively
	Currency string          // for money, from the row's currency column, BRL by default
}

// Explain turns the rows of whole transactions into entries, newest first.
// Rows of tables not in the catalogue, unlisted columns, and cost columns
// for a viewer who does not see costs are dropped; a row left with no
// change is dropped; an entry left with no change is dropped.
func Explain(rows []Row, v Viewer) []Entry
```

- **The subject of an entry** is its first root row. With no root row, it is the parent named by the first child row, such as a payment's order. A transaction that touched two roots gives one entry per root.
- **A field shows only when it changed:** `From != To`, compared as JSON. An insert shows every listed field with a value as `To`, and a delete every one as `From`.
- **The catalogue's cost columns:**
  - `item_costs.cost_cents`;
  - `supplier_items.cost_cents`;
  - `purchase_line_costs.paid_cost_cents` (the price paid; `purchase_lines` itself holds none).
  - `order_item_sourcing` isn't audited.
- **`TestCatalogue_CostColumnsFlagged`,** in 8.5's integration package, reads `information_schema.columns` for every audited table. It fails when a column whose name contains `cost`, `paid` or `margin` (`safety_margin` excepted: days, not money) is missing from the catalogue or isn't `Cost: true`.
- **Labels** follow the screens' own words, such as "Preço", "Prazo de produção (dias)", "No portal", "Chave PIX", "Papel", "WhatsApp" and "Entrega prevista". 8.4 takes them from `docs/product/design-document.md`, screen by screen.

Tests: the plan's 8.4 list. `FuzzExplain` feeds random JSON objects as `Old` and `New`.

---

## 2. Migrations (step 8.5)

Each takes the next free number when it lands (ADR 0014). Below they are 0023–0025.

### 2.1 `0023_audit_outbox_notices.sql`

`encomendo_owner` is `NOBYPASSRLS` and these tables `FORCE` RLS, so every data update below runs inside 0016's bracket: `ALTER TABLE … NO FORCE ROW LEVEL SECURITY; UPDATE …; ALTER TABLE … FORCE ROW LEVEL SECURITY;`. For `memberships`, the audit trigger is also disabled around its update. Without the bracket each update matches no row and fails silently, so the migration test checks the counts.

```sql
-- audit_log: group by transaction, say who acted
ALTER TABLE audit_log
    ADD COLUMN xact_id    xid8,                    -- null on rows written before 0023
    ADD COLUMN actor_kind text NOT NULL DEFAULT 'anonymous'
        CHECK (actor_kind IN ('member', 'system', 'store', 'client', 'anonymous'));
-- backfill inside the bracket: 'member' where actor_user_id IS NOT NULL;
-- 'store' for insert rows of orders, order_lines, order_items with no actor; the rest stay 'anonymous'
CREATE INDEX audit_log_tenant_xact_idx ON audit_log (tenant_id, xact_id);
-- audit_row() (CREATE OR REPLACE, same search_path and hash filter) inserts
--   xact_id = pg_current_xact_id(),
--   actor_kind = CASE WHEN current_is_system() THEN 'system'
--                     WHEN current_is_store() THEN 'store'
--                     WHEN current_user_id() IS NOT NULL THEN 'member'
--                     WHEN current_client_account_id() IS NOT NULL THEN 'client'
--                     ELSE 'anonymous' END
GRANT INSERT (xact_id, actor_kind) ON audit_log TO encomendo_store_fn;  -- its column-level INSERT grant (0021)

-- new audit triggers: item_costs, suppliers, supplier_items, supplier_orders, purchase_lines,
-- purchase_line_costs, stock_items, stock_movements, production_jobs, production_stages

-- retention: only the worker's system scope, only rows past 12 months.
-- A DELETE reads first, and staff_read needs a user, so the purge needs its own SELECT policy.
GRANT DELETE ON audit_log TO encomendo_app;
CREATE POLICY audit_purge_read ON audit_log FOR SELECT TO encomendo_app
    USING (tenant_id = current_tenant_id() AND current_is_system() AND at < now() - interval '12 months');
CREATE POLICY audit_purge ON audit_log FOR DELETE TO encomendo_app
    USING (tenant_id = current_tenant_id() AND current_is_system() AND at < now() - interval '12 months');

-- outbox relay
ALTER TABLE outbox_events
    ADD COLUMN attempts        int NOT NULL DEFAULT 0,
    ADD COLUMN next_attempt_at timestamptz,
    ADD COLUMN last_error      text,
    ADD COLUMN failed_at       timestamptz;
CREATE INDEX outbox_events_pending_idx ON outbox_events (tenant_id, id)
    WHERE published_at IS NULL AND failed_at IS NULL;
-- inside the bracket: no consumer when they were written (ADR 0034)
UPDATE outbox_events SET published_at = now() WHERE published_at IS NULL;
-- FOR ALL with a tenant check would hand the new rights to every scope with a tenant
DROP POLICY tenant_isolation ON outbox_events;
CREATE POLICY outbox_write ON outbox_events FOR INSERT TO encomendo_app WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, DELETE, UPDATE (published_at, attempts, next_attempt_at, last_error, failed_at)
    ON outbox_events TO encomendo_app;
CREATE POLICY relay_read   ON outbox_events FOR SELECT TO encomendo_app USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY relay_update ON outbox_events FOR UPDATE TO encomendo_app USING (…same…) WITH CHECK (…same…);
CREATE POLICY relay_purge  ON outbox_events FOR DELETE TO encomendo_app
    USING (tenant_id = current_tenant_id() AND current_is_system() AND published_at < now() - interval '30 days');
-- id, name and payload stay ungranted; the outbox insert uses no RETURNING
GRANT SELECT (tenant_id, published_at, failed_at, next_attempt_at) ON outbox_events TO encomendo_platform;
CREATE POLICY platform_list ON outbox_events FOR SELECT TO encomendo_platform USING (true);

-- the member's switch
ALTER TABLE memberships ADD COLUMN notify_store_orders boolean NOT NULL DEFAULT false;
-- inside the bracket, with memberships_audit disabled:
UPDATE memberships SET notify_store_orders = true WHERE role = 'owner';
GRANT UPDATE (notify_store_orders) ON memberships TO encomendo_app;
```

- **The M7 store fence** (`not_store_select/update/delete`, 0021) already keeps the store page scope off `outbox_events` and `audit_log`. The restrictive `store_order_created` insert policy stays.
- **The RLS cases for the outbox:** staff, store page, client, invitation preview and acceptance, and sign-up scopes read, change and delete nothing. A system scope of store A sees only A's rows. The platform role reads only the four granted columns.
- **Down** reverses every statement, `tenant_isolation` included. It doesn't "unpublish" events.

### 2.2 `0024_ptbr_collation.sql`

```sql
CREATE COLLATION encomendo_ptbr (provider = icu, locale = 'pt-BR', deterministic = true);
DROP INDEX items_tenant_lower_name_idx, kits_tenant_lower_name_idx,
           suppliers_tenant_lower_name_idx, customers_tenant_name_idx;
CREATE INDEX items_tenant_name_ptbr_idx     ON items     (tenant_id, (name COLLATE encomendo_ptbr), id);
CREATE INDEX kits_tenant_name_ptbr_idx      ON kits      (tenant_id, (name COLLATE encomendo_ptbr), id);
CREATE INDEX suppliers_tenant_name_ptbr_idx ON suppliers (tenant_id, (name COLLATE encomendo_ptbr), id);
CREATE INDEX customers_tenant_name_ptbr_idx ON customers (tenant_id, (name COLLATE encomendo_ptbr), id);
GRANT USAGE … -- collations need no grant; the app role uses them by name
```

- The `lower(name)` unique keys on categories and attributes stay.
- The customer prefix search keeps `lower(c.name) LIKE lower(?)`.
- Down restores the 0011 and 0012 indexes and drops the collation.

### 2.3 `0025_client_account_delete.sql`

```sql
-- client_delete_account(): no parameter; SECURITY DEFINER; owned by encomendo_store_fn;
-- SET search_path = pg_catalog, public, pg_temp; SET app.tenant_id = '' (restored by
-- Postgres on every exit, errors included); EXECUTE to encomendo_app only.
--   0. raise unless current_client_account_id() IS NOT NULL, current_user_id() IS NULL,
--      NOT current_is_store(), NOT current_is_system()
--   1. SELECT 1 FROM client_accounts WHERE id = current_client_account_id() FOR UPDATE
--   2. stores := array_agg(DISTINCT tenant_id) of orders WHERE client_account_id = the account
--      (read before any setting changes, while the client policy applies)
--   3. FOREACH tenant IN ARRAY stores:
--        PERFORM set_config('app.tenant_id', tenant::text, true);
--        UPDATE orders SET client_account_id = NULL WHERE tenant_id = tenant AND client_account_id = the account;
--        INSERT INTO order_status_history (… kind 'client_deleted' …) for each of those orders
--   4. DELETE FROM client_login_codes WHERE email IN (the account's identity emails)
--   5. DELETE FROM client_accounts WHERE id = the account  -- cascades to identities, families, tokens
```

- **The history kind** `client_deleted` joins the `order_status_history.kind` check.
- **Grants to `encomendo_store_fn`, and only these:**
  - `DELETE` on `client_accounts` (the cascade runs as the owner);
  - `SELECT (client_account_id, email)` on `client_identities`;
  - `DELETE` on `client_login_codes`;
  - `INSERT` on `order_status_history`.
  - It already holds `UPDATE (client_account_id)` on `orders`, and each policy it needs is named `TO encomendo_store_fn`, as 0021's are.
- **`customers.client_account_id` is not touched.** Nothing writes it (`<-:false`, no grant). Optionally the migration adds `CHECK (client_account_id IS NULL)` to make that explicit, after confirming that no row has one.
- **`client_login_attempts` stay** for their existing purge.
- **RLS and function tests:**
  - two client accounts with orders in two stores each. Deleting A leaves B's links, unlinks A's in both stores (audit rows under each store with `actor_kind = 'client'`, a `client_deleted` history entry each), and removes every client row of A;
  - a staff, store page, system or no-client scope raises;
  - after the call, `current_setting('app.tenant_id')` is the caller's again, also when the function raised half-way (a forced failure in a test).

---

## 3. Application layer

### 3.1 `app/order` (step 8.6)

- **`pay()`** publishes `order.Advanced{From, To, Phase}` when `PaymentResult.Moved` is set, after `PaymentRecorded` and `DepositConfirmed`. `Release` does the same. Their views already come from the saved order.
- **`Create` and `Storefront.Place`** set `Created.Origin`.
- **`staff_notices.go`:**

```go
// StaffRecipients lists who gets staff notices, in the scope's store.
type StaffRecipients interface {
	// StoreOrderAudience returns the store's name and the members whose
	// "Avisos por e-mail" is on. System scope only.
	StoreOrderAudience(ctx context.Context) (Audience, error)
}
type Audience struct{ StoreName string; Recipients []Recipient }
type Recipient struct{ User shared.UserID; Name string; Email identity.Email }

// StaffMailer sends one staff notice. It returns an error when the message
// did not go out, so the relay retries.
type StaffMailer interface {
	SendStoreOrderNotice(ctx context.Context, n StoreOrderNotice) error
}
type StoreOrderNotice struct{ To identity.Email; Subject, Body string }

// StaffNotices emails staff about orders.
type StaffNotices struct{ /* repo Repository; tx; audience StaffRecipients; mail StaffMailer; adminOrigin string */ }

// StoreOrderPlaced emails every opted-in member about the store page order
// id. System scope only (authz.RequireSystem). An order that is not from
// the store page, or is gone, sends nothing and returns nil. The text
// carries no client data (ADR 0034).
func (s *StaffNotices) StoreOrderPlaced(ctx context.Context, id shared.OrderID) error
```

The text comes from `staffNoticeText(store, number, items, total, deposit, orderURL, accountURL)` in `texts.go`, in the wording of the design document. It is sent to each recipient in turn, and the first failure returns.

### 3.2 `app/tenancy` (step 8.6)

```go
// Mine returns the caller's own membership in the selected store, for any
// role (authz.RequireUser).
func (m *Members) Mine(ctx context.Context) (MyMembershipView, error)
// SetNotifications sets the caller's own switch; version as optimistic lock.
func (m *Members) SetNotifications(ctx context.Context, in SetNotificationsInput) (MyMembershipView, error)
type MyMembershipView struct{ Store shared.TenantID; StoreName string; Role shared.Role; NotifyStoreOrders bool; Version int }

// Notices serves StaffRecipients (system scope).
func (n *Notices) StoreOrderAudience(ctx context.Context) (Audience, error)
```

`adapter/inproc/staff_recipients.go` maps `apptenancy.Audience` to `apporder.Audience`, so order never imports tenancy.

### 3.3 `app/audit` (step 8.7)

```go
type Rows interface {
	// Page returns whole transactions, newest first: at most page.Limit
	// transactions, ordered by (max at, xact) descending, and every row of
	// each one.
	Page(ctx context.Context, f RowFilter, page shared.PageRequest) (RowPage, error)
	// Purge deletes the scope's rows older than before; it returns the count.
	Purge(ctx context.Context, before time.Time) (int64, error)
}
type RowFilter struct{ Tables []string; Actor *shared.UserID; From, To *time.Time }
type Names interface { // inproc over tenancy members and the users table
	Members(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error)
}
type Labels interface { // inproc: order numbers, item names … for subjects with no label in their rows,
	// read in the reader's own staff transaction through each context's read use
	// case with its normal permission; a subject the reader may not read is left out
	Labels(ctx context.Context, subjects []audit.Subject) (map[audit.Subject]string, error)
}

// List returns one page of the store's activity (audit:read: owner, admin).
// Cost fields reach only a caller who SeesCosts. Dates are civil dates in
// the store's time zone.
func (s *Service) List(ctx context.Context, f Filter, page shared.PageRequest) (shared.Page[EntryView], error)
// Purge deletes rows past the retention (12 months). System scope only.
func (s *Service) Purge(ctx context.Context) (int64, error)
```

- `Filter{Area *audit.Area; ActorKind *audit.ActorKind; Member *shared.UserID; From, To *shared.CivilDate}`. The area becomes its tables through the catalogue; `Member` implies `ActorKind = member`; `anonymous` entries are listed only with neither filter.
- **From the review of 8.4:**
  - `Viewer{Store, SeesCosts}` is built from the principal on every call, and `Row.Tenant` comes from the row: `Explain` drops another store's rows;
  - the repository filters on `tenant_id` too, not on RLS alone;
  - only opaque ids leave the service (never `Xact`, `FirstRow`, a row id or `Change.Table`), with a test that no decimal transaction or row id appears in the JSON;
  - `userId` and `name` only for `member` actors;
  - pages are never cached, and raw `Old`/`New` are never logged;
  - for a reader who doesn't see costs, the query that picks transactions leaves out `item_costs` and `purchase_line_costs` rows, so cost-only transactions don't empty an Admin's page or hint at the owner's edits;
  - the area filter applies to entries after `Explain`.
- A member who has left keeps their name, because `users` is global. An unknown id shows as "Ex-membro".
- `identity.PermAuditRead = "audit:read"` is granted to `owner` and `admin`. The pinned permission list in the identity tests changes with it.

### 3.4 `app/identity` (step 8.8)

```go
// DeleteAccount deletes the calling client account (RequireClient): every
// link to a store's order or customer is cleared, the store's records stay,
// and every session ends. After commit the caller's access token is denied;
// a denylist failure is logged, because the account no longer exists.
func (c *ClientAccounts) DeleteAccount(ctx context.Context) error
```

- **Order:**
  1. revoke every client family of the account with the existing family revoke, which returns the recent access `jti`s;
  2. put them, and the caller's own `jti`, on the denylist;
  3. call `ClientAccountStore.Delete(ctx)`, which runs `SELECT client_delete_account()`.
- A denylist failure before the delete stops it, as at logout (ADR 0013). After the delete there is nothing left to deny.
- The handler clears the cookie with the logout helper, so the `Domain`, `Path`, `Secure` and `SameSite` match how it was set.

---

## 4. Worker (step 8.11)

```text
cmd/worker
├── main.go      wiring: app pool, platform pool, Redis, SMTP, the relay, the handlers
├── loop.go      two tickers: relay every OUTBOX_INTERVAL (30 s), daily round every WORKER_INTERVAL (1 h)
└── handlers.go  event name → handler; "order.created" → StaffNotices.StoreOrderPlaced when origin is store
internal/app/relay
├── service.go   Drain(ctx) in a system scope: claim, dispatch, mark; Purge(ctx)
├── ports.go     Store (ClaimDue, MarkPublished, MarkRetry, MarkFailed, Purge), Handler
└── fake/
```

```go
// Handler handles one event's payload. A nil error marks it published.
type Handler func(ctx context.Context, payload json.RawMessage) error

// Drain handles the scope's due events in batches of 50, at most 5 batches
// a round, each batch in one transaction with its rows locked (SKIP LOCKED).
// An event with no handler is marked published. A failure adds an attempt:
// next_attempt_at = now + min(1 min × 2^(attempts-1), 1 h); after 10 it sets
// failed_at and logs at error level (name, id, store; never the payload).
func (s *Service) Drain(ctx context.Context) (Drained, error)
```

- **Stores with work:** `postgres.PlatformStores.WithPendingEvents(ctx, now)` reads the platform columns of 0023:
  - only stores that are not suspended;
  - an event in a suspended store waits, and it is relayed once the store is active again.
- **The handler's own transaction** nests in the batch's (the TxManager's savepoints). So a failed email rolls back only that handler's work, and the event is marked for retry in the batch's transaction.
- **The daily round** for a store that is due runs, in order:
  - `CheckStore` (as today);
  - `audit.Purge`;
  - `relay.Purge` (published more than 30 days ago).
  - A failure in one is logged and doesn't stop the next.
- **Config:** `config.LoadWorker` gains:
  - `OUTBOX_INTERVAL` (default 30 s, minimum 5 s);
  - `ADMIN_ORIGIN` (required; the link in the email);
  - the SMTP block the API already reads, shared through one `config.SMTP` loader.
  - `deploy/docker-compose*.yml` gives the worker the same SMTP variables as the API, and `prod.env.example` documents `ADMIN_ORIGIN`.
- **`notify.SMTP.SendStoreOrderNotice`** is synchronous, like `SendInvitation`, and returns `ErrDelivery`.

---

## 5. Adapters

### 5.1 `adapter/postgres` (step 8.9)

- **`audit_repo.go`:** `AuditRows.Page` runs two queries:
  1. the page of transactions: `SELECT xact_id, max(at) AS at, min(id) FROM audit_log WHERE <filter> GROUP BY xact_id HAVING (max(at), xact_id) < (?, ?) ORDER BY 2 DESC, 1 DESC LIMIT ?`;
  2. their rows, read with GORM `Where("xact_id IN ?")`, mapped by `models.AuditRow.toDomain()`.
  - The cursor is `(at, xact)`, **sealed** with AES-GCM under a key derived from the reset-code key (`HMAC(reset key, "encomendo audit cursor v1")`). The entry id is `HMAC(key, tenant ‖ xact ‖ first row id)`, hex, 32 characters. Neither reveals a counter (ADR 0034).
  - The filter on actor and dates applies to the rows, so an entry shows when any of its rows match.
- **`outbox_relay.go`:** `ClaimDue` is a `Raw` `SELECT … FOR UPDATE SKIP LOCKED LIMIT ?` and the marks are GORM `Updates` with maps. It needs a system scope's transaction and refuses any other with `appshared.ErrForbidden`.
- **`tenancy_repo.go`:** the membership switch and the audience query (members joined to users, `notify_store_orders = true`).
- **`client_identity_repo.go`:** `Delete` calls `SELECT client_delete_account(?)`.
- **Contract suites:** `test/contract/audit_rows.go`, `relay_store.go`, `members_notices.go` and `client_accounts_delete.go`, each against the fake and Postgres.

### 5.2 Collation (step 8.10)

- **`name_pages.go`:** the order and the cursor become `name COLLATE encomendo_ptbr, id`, and `(name COLLATE encomendo_ptbr, id) > (?, ?)`.
- **The other sorted reads:**
  - categories sort by `position, name COLLATE encomendo_ptbr, id`;
  - the store picker (`MembershipsOfUser`) moves its sort from Go into SQL with the collation;
  - templates do the same, after the generic template, which stays first;
  - stock items replace `COLLATE "C"` on their labels.
- **`internal/testkit/ptbr`:**

```go
// Compare orders two names the way encomendo_ptbr does (x/text/collate,
// language.BrazilianPortuguese); ties fall to the caller's id.
func Compare(a, b string) int
// ContractNames is the list every name-paged contract suite pins, in order.
var ContractNames = []string{"abacaxi", "Ágata", "Água", "ana", "Ana", "Ângela", "avião", "Beto", "café", "Café", "Çedilha", "item 2", "item 10", "Zebra"}
```

- The exact order of `ContractNames` is whatever Postgres returns. 8.10 runs the query first and pins that.
- A fake that disagrees is a bug. The supplier fake's case-sensitive compare is the known one.
- **`testkit` must not be imported by production code.** Fakes live under `internal/app/*/fake`, which is test support, as today.

### 5.3 `adapter/notify` (step 8.11)

`SendStoreOrderNotice` sends the subject and body built by `app/order`. No client data reaches it. It logs the masked recipient on failure.

### 5.4 `adapter/inproc` (steps 8.6, 8.7)

- `staff_recipients.go` (order → tenancy).
- `audit_names.go` (audit → tenancy members).
- `audit_labels.go`: audit → order numbers, catalog names, supplier and customer names, each through its own context's read use case **in the reader's own staff transaction**, with that use case's normal permission. Never a system scope: only `cmd/worker` makes system principals, and `customers` and `suppliers` are staff-only. If a label can't be read, the kind's generic word is shown.

---

## 6. HTTP and contract (steps 8.1, 8.12, 8.13)

### 6.1 Routes

| Method and path | Auth | Use case | Notes |
| --- | --- | --- | --- |
| `GET /api/v1/admin/audit` | staff, `audit:read` | `audit.List` | `area`, `memberId`, `from`, `to` (dates), `cursor`, `limit` (≤ 100, default 50) |
| `GET /api/v1/admin/membership` | staff, any role | `Members.Mine` | |
| `PUT /api/v1/admin/membership/notifications` | staff, any role | `Members.SetNotifications` | body `{storeOrders, version}`; `409 version_conflict` |
| `DELETE /api/v1/me` | client, origin check | `DeleteAccount` | `204`, clears the client cookie |

**`AuditEntry`:**

```json
{
  "id": "…",
  "at": "…",
  "actor": { "kind": "member|system|store|client", "userId": "…", "name": "…" },
  "action": "created|changed|deleted",
  "area": "…",
  "subject": { "kind": "…", "id": "…", "label": "…" },
  "changes": [
    { "field": "…", "label": "…", "kind": "…", "row": "insert|update|delete", "from": …, "to": …, "currency": "BRL" }
  ]
}
```

- `from` and `to` are typed as `oneOf` string, integer, boolean and null.
- The schema doesn't list cost fields, because changes are generic. The visibility test (6.4) enforces the cost rule.

### 6.2 Rate limits (step 8.12)

The rules are ADR 0034's table.

```go
// ByPrincipal applies read to GET and HEAD and write to every other method,
// keyed on the authenticated principal: the staff user (KindUser) or the
// client account (KindClient). It must run after authn; without a principal
// it answers 500 and logs, since that is a wiring bug.
func (l *RateLimits) ByPrincipal(read, write ratelimit.Rule) Middleware
```

- **`ByIPOnRefusal(rule, authn)`** wraps authn:
  - It lets a request with a valid token through without counting.
  - A request that authn refuses with `401`, for a missing, malformed, forged or wrong-audience token, counts against the IP. Past the limit the answer is `429` with `Retry-After` in place of the `401`.
  - Authn runs on every request, past the limit too, because the `Limiter` can count but not peek. Each request past the limit costs one signature check, bounded by `MaxTokenLength`. A valid token still passes while a stranger has spent the IP's budget, so signed-in staff are limited only by their principal, and a website or a stranger on the same NAT can't lock a shop out.
  - A genuine but expired token (`appidentity.ErrAccessTokenExpired`) is never counted and always gets its `401`: the web client refreshes only after a `401`. The verifier proves "genuine" by verifying the token again at a moment inside its own lifetime. Authn reports it to the middleware through the request's context. The exemption covers tokens expired up to 24 hours (`auth.ExpiredTokenWindow`); an older genuine token is an ordinary counted refusal.
  - A refusal that is not a `401`, such as `503` for an unreadable denylist, is replayed as authn made it and not counted.
- **The chains:**
  - admin: `ByIPOnRefusal(api-ip, Require(backoffice))` → `ByPrincipal(admin-read, admin-write)` → `activeStore` → handler;
  - `/me`: origin check on writes (first, as on `/auth`) → `ByIPOnRefusal(api-ip, RequireClient)` → `ByPrincipal(me-read, me-write)`;
  - `/auth/switch-tenant`: `ByIP(switch-tenant)`, a rule of its own, since it has no bearer and must not share `api-ip`'s budget with a flood of junk tokens;
  - `/healthz` and `/readyz`: `ByIP(health)`;
  - store photos swap `store-page` for `store-photo`.
- **The route table:**
  - Every route is registered through one recording builder (`routes.handle(pattern, rules, mws…)`), and the `*http.ServeMux` stays unexported, so nothing is mounted around it. `GET /api/v1/store/head`, `/healthz` and `/readyz` move into it.
  - `TestRouter_EveryRouteHasARule` builds the router with every handler and checks three things:
    - the recorded patterns equal `openapi.yaml`'s operations, plus the two health routes;
    - each has a per-IP rule, and each admin and `/me` route a principal rule too, except `exemptRoutes` (`POST /auth/logout`, `POST /auth/client/logout`);
    - each recorded rule really applies: with a fake limiter that refuses that rule, the route answers `429`.

### 6.3 Problem codes

None new. Filter errors use `invalid` with the field named. A too-many answer is the existing `429` problem with `Retry-After`.

### 6.4 Visibility tests (step 8.13)

- `TestAuditDTO_AdminHasNoCostFields`. It runs real `app/audit` over fakes seeded with a transaction that touches `item_costs`, `supplier_items` (cost) and `purchase_lines` (price paid):
  - the Admin's answer has none of those fields, and no entry made only of them;
  - the owner's answer has them all.
- `TestAuditDTO_NeverShowsHashesOrIds`: no `*_hash`, `tenant_id`, `version` or row id appears in any change, and the entry `id` and the cursor contain no transaction or row number in clear.
- **The Admin's whole JSON is scanned,** not only `changes[].field`: no seeded cost amount appears anywhere, `part`, `subject.label` and every `from`/`to` included.
- **Actors:** a `client`, `store`, `system` or `anonymous` actor carries `kind` alone.
- **`client_deleted` history entries** carry only `kind`, `at` and `by: null`.
- `TestMeDelete_*`: cookie cleared, origin required, staff token `401`.

---

## 7. Web

### 7.1 `packages/api` (steps 8.14, 8.15)

- `audit.ts`: `listAudit(client, filter, page)`.
- `membership.ts`: `getMyMembership` and `setStoreOrderNotices`.
- `me.ts`: `deleteClientAccount`.
- Types come from the regenerated schema.

### 7.2 Admin (step 8.14)

- **`features/atividade/`**, route `/atividade`, menu entry "Atividade" after Equipe, with permission `audit:read`.
  - `store.ts` holds the filters, the cursor and "Carregar mais".
  - `ActivityList.vue` shows entries grouped by day; `ActivityEntry.vue` shows the sentence, and opens to its changes.
  - `changes.ts` formats a change by kind: money with `formatMoney`, dates as dd/mm/aaaa, yes or no as "Sim" or "Não", lists joined.
  - Sentences are built from the actor, the action and the subject's kind, with its fixed article, per the wording.
  - Phone: cards, and a full-screen "Filtros" sheet.
- **`features/conta/`**, route `/minha-conta`. The account block in `DashboardLayout.vue` gets a "Minha conta" link above "Trocar de loja".
  - The screen shows name, e-mail, the store and the role.
  - It has the "Avisos por e-mail" switch, which saves at once and shows its message.
- **`features/pedidos`:** Histórico renders a `status` entry with no `by` as "O sistema moveu para {status}", and a `client_deleted` entry as "O cliente excluiu a conta".

### 7.3 Store app (step 8.15)

- **`SwapSheet.vue`:** "Com esta troca o kit perde o desconto e passa a custar {preço}." Its tests change in four places:
  - `components.test.ts`;
  - `order.test.ts`;
  - `store-order.mock.spec.ts`;
  - the regex in `store-real.spec.ts`.
- **`minhas-encomendas`:** "Excluir minha conta" sits under "Sair" in `OrdersView.vue`.
  - The dialog follows the wording, with the keyboard on "Cancelar".
  - On success: `reset()`, then go to `/entrar` with the message.
  - On failure: the message inside the dialog.
- **Tracking:** no code change is expected. The page reads the order's status, which the sinal now moves. A mock spec pins the step after a sinal.

---

## 8. Delivery and tests

### 8.1 API e2e (step 8.16)

`TestJourney_SignUpToHandover`, run against `docker compose` with the worker and Mailpit:

1. Sign up, create a store, choose a status workflow.
2. Add items of each sourcing mode and a kit with a swap. Publish the store page.
3. Place a store page order as a client with no account. The owner's mailbox gets "Novo pedido na página da loja: P-0001", with no client name or phone in it.
4. Record the sinal. The order is now in the first status after `awaiting_deposit`, with a userless history entry.
5. Send the supplier order, receive one item "Tudo certo" and one "Com defeito", then receive the replacement.
6. Produce the in-house item through the stages, then move the order to `assembling` and `ready`.
7. Hand over: subtest `delivery` (with an address) and subtest `pickup`.

At every store and tracking answer along the way, assert no internal field (the M7 helper).

- `TestStoreOrder_EmailsOptedInStaff`: an Admin with the switch on gets the email, a Funcionário with it off does not.
- `TestClientAccount_Delete`: claim, delete, then:
  - `/me` is `401`;
  - the tracking link still works;
  - the staff order screen shows "O cliente excluiu a conta".

### 8.2 Playwright in CI, and the new specs (steps 8.18, 8.23)

- **`web.yml` gets an `e2e-stack` job.** It runs `make stack-up` with the worker, waits for `/readyz`, then runs `E2E_BASE_URL=http://admin.localhost:8080 E2E_MAILPIT_URL=… pnpm e2e`. Every project runs, so the real-stack specs run and the mock specs skip.
  - It runs on `web/**`, `backend/**`, `deploy/**` and `docs/api/openapi.yaml`.
  - On a failure it uploads the report.
  - **The sign-up limit** of 10 per hour per IP (ADR 0021) needs to hold across a full run. Check that the real-stack specs share one owner per file. If they don't, the job's stack sets a distinct `X-Forwarded-For` per worker, which the local stack trusts.
- **`backend.yml`:** the e2e job starts the worker and Mailpit too, and the `pull_request` paths add `docs/api/openapi.yaml`.
- **New specs (8.23):**
  - `atividade.spec.ts`: the owner sees a cost change and the Admin doesn't, plus the filters;
  - `phone-atividade.spec.ts`: 390 × 844, no side scroll, the filter sheet;
  - `conta.spec.ts`: the switch, then the email in Mailpit after a store order;
  - `store-delete-account.spec.ts`;
  - the sinal step in `store-real.spec.ts`.

### 8.3 Mutation (step 8.19)

- `backend/.gremlins.yaml` runs over `internal/domain/...` with the race detector off. Mutants are built per package, and the timeout coefficient is set from the first run.
- `scripts/mutation.sh` runs `gremlins unleash --threshold-efficacy $FLOOR ./internal/domain/...` and prints the summary.
- `mutation.yml` runs nightly at 04:17 UTC and by hand. It installs a pinned `gremlins` with `go install …@vX.Y.Z` and uploads the report.
- **Never on PRs.**
- `docs/operations/mutation-testing.md` records the first score, the floor (5 points under it, rounded down), and how to raise the floor.

### 8.4 Load test (step 8.20)

- **`test/load/seed.sql`** runs as the `postgres` superuser on the local stack only. It makes:
  - 50 stores, each with 40 items, 6 kits, photos and a published storefront;
  - one store with 500 active orders across the purchasing states.
- **`store-reads.js` (k6)** runs a constant arrival rate of 100 per second for 5 minutes:
  - 60% page, 25% catalog, 10% kit, 5% head, spread over the 50 hosts;
  - each client draws an address from public ranges for `X-Forwarded-For`.
  - Thresholds: `http_req_duration{p(95)} < 300`, `http_req_failed < 0.001`, and no `429`.
- **`compras.js`** runs "A comprar" and "A receber" for the 500-order store at 5 per second for 3 minutes, with an owner token. Threshold: p95 < 500 ms.
- **`run.sh`** checks that the target is `*.localhost` or the compose network, and refuses anything else. It runs k6 from `grafana/k6`, pinned by digest, on the compose network.
- **`docs/operations/load-test.md`** records the host (CPU, RAM), the commit, the numbers, and what Redis and Postgres showed.
- **`load.yml`** is manual only. It runs the stack and the test on a GitHub runner, and its numbers are written up apart from the local ones.

### 8.5 Backups (step 8.21)

- **`deploy/postgres/Dockerfile`:**

```dockerfile
FROM postgres:17-alpine@sha256:…
ARG WALG_VERSION=v…  # pinned
ARG WALG_SHA256=…
RUN wget -O /tmp/wal-g.tar.gz https://github.com/wal-g/wal-g/releases/download/${WALG_VERSION}/wal-g-pg-…-amd64.tar.gz \
 && echo "${WALG_SHA256}  /tmp/wal-g.tar.gz" | sha256sum -c - \
 && tar -xzf /tmp/wal-g.tar.gz -C /usr/local/bin && rm /tmp/wal-g.tar.gz
COPY postgresql.backup.conf /etc/postgresql/backup.conf
```

  Check whether WAL-G's release binaries are glibc-only. If they are, base the image on `postgres:17` (Debian) and keep the same major version.
- **`postgresql.backup.conf`:**
  - `archive_mode = on`;
  - `archive_command = 'wal-g wal-push %p'`;
  - `archive_timeout = 300`;
  - `wal_level = replica`.
- **The prod compose:**
  - `postgres` uses `{IMAGE_REPO}/postgres:${VERSION}` with the conf included.
  - `backup` uses the same image, the `postgres-data` volume mounted read-only, and the same uid. Its entrypoint, `/usr/local/bin/backup-loop.sh`, sleeps until 03:30 in `TZ=America/Sao_Paulo`, then runs `wal-g backup-push "$PGDATA"`, connected as `encomendo_backup` (`LOGIN REPLICATION`, created by `init-prod.sh` and `init.sql`; never `postgres`). It writes `/var/lib/backup/last-success`.
  - **Retention is the bucket's, not WAL-G's.** An R2 bucket lock keeps every object for 14 days, and a lifecycle rule deletes objects after 15. There is no `wal-g delete`, so the backup token, which can write, can't erase a recent backup. The write-up says how to set both rules in the R2 dashboard. Locally, Silo has no lock, so the drill skips that check.
  - Check that `backup-push` works with the volume read-only, since it reads and doesn't write. If it doesn't, mount it read-write and say why.
  - **Environment:**
    - `WALG_S3_PREFIX=s3://encomendo-backups/{env}`;
    - `AWS_ENDPOINT` (R2);
    - `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` (the backup token);
    - `AWS_REGION=auto`;
    - `AWS_S3_FORCE_PATH_STYLE=true`;
    - `WALG_LIBSODIUM_KEY_PATH=/run/secrets/walg_key` (a Docker secret file, never an environment variable);
    - `WALG_COMPRESSION_METHOD=zstd`.
  - Only `postgres` and `backup` see these variables.
- **`scripts/backup-status.sh`** prints the age of the last base backup and of the last archived WAL (`wal-g wal-show`). It exits 1 past 26 hours or 15 minutes.
- **`scripts/backup-drill.sh`** runs on the local stack, with Silo as S3:
  1. Start the stack with the backup image.
  2. Seed (`test/load/seed.sql`, small).
  3. Take a base backup.
  4. Write N orders and note time T.
  5. Write M more.
  6. Restore into a scratch container (`wal-g backup-fetch LATEST`, `recovery_target_time = T`, `restore_command`).
  7. Check the result:
     - goose's version equals `main`'s;
     - the order count equals the count at T;
     - every tenant table has RLS forced;
     - the four roles exist.
  8. Print the times, then tear down.
- **`docs/operations/backup-restore.md`:**
  - what is backed up and what is not (photos);
  - RPO 5 minutes, and the RTO measured;
  - the key's custody;
  - the production drill, step by step for the user;
  - the alerts to set: backup age and WAL age.

### 8.6 Android shell smoke test (step 8.22)

- **`app/build.gradle`:**
  - `testInstrumentationRunner "androidx.test.runner.AndroidJUnitRunner"`;
  - `androidTestImplementation` for `androidx.test.ext:junit`, `androidx.test:runner` and `androidx.test.uiautomator:uiautomator`, pinned;
  - test credentials passed as instrumentation arguments, never baked in.
- **`ShellSmokeTest`:**
  - launch the activity;
  - wait (with a deadline, no sleep) for the WebView's "Entrar" heading through UiAutomator's accessibility tree;
  - type the e-mail and password from the arguments and press "Entrar";
  - choose the store if the picker shows;
  - assert "Hoje";
  - assert that a `wa.me` link would leave the app: the navigation policy test already covers it, so only check that the app's process stays in front.
- **`scripts/android-shell-smoke.sh`:** builds the debug APK, signs up a fresh owner on the stack, runs `adb reverse tcp:8080 tcp:8080`, then `connectedDebugAndroidTest` with the arguments.
- **`android-shell.yml`:** runs nightly and by hand, on `ubuntu-latest` with KVM enabled. It starts the stack (`make stack-up`), then `reactivecircus/android-emulator-runner@<sha>` (API 34, `google_apis`, x86_64) runs the script.

### 8.7 Device walkthrough checklist (step 8.24)

On a physical phone over `adb` (wireless debugging), against the local stack with `adb reverse`, with a debug shell build:

- **M3:**
  - a catalog item made on the web appears in the shell, and one made in the shell appears on the web;
  - a photo from the camera.
- **M3.5:**
  - the release build installs and opens `admin.encomendo.com.br`'s login (signature check only, no sign-in);
  - every admin screen opens from the drawer;
  - back and the system back gesture work;
  - the keyboard doesn't cover the focused field.
- **M4:**
  - Novo pedido to "Salvar e enviar ao cliente";
  - the `wa.me` text keeps its spaces (`%20`) in WhatsApp.
- **M5:**
  - "Enviar ao fornecedor" leaves for WhatsApp and comes back;
  - Receber itens with a camera photo.
- **M6:**
  - an Entrada and a Contagem at workshop sizes;
  - a card from Na fila to Pronto;
  - the mixed order's date.
- **M7:**
  - the portal builder and "Ver prévia";
  - a store page link opens in the browser, not the shell.
- **M8:**
  - Atividade and its filters;
  - Minha conta's switch;
  - the staff email's "Abrir o pedido" link opens the order in the shell when the app is the default handler, or in the browser.

---

## 9. Hand-offs and risks

- **The audit grows with every write.** 12 months at a small shop's volume is well under a gigabyte. The purge keeps it there.
- **`Explain` is only as good as its catalogue.** A column added later stays hidden until someone labels it. The migration test that compares triggers with the catalogue fails when a new audited table has no entry.
- **The relay's at-least-once delivery** can send a staff email twice after a crash. ADR 0034 accepts it; v1 has no help page to mention it.
- **The ICU collation is tied to the image's ICU version.** `deploy/README.md` gains the rebuild note.
- **WAL-G's binary and libc** (8.5 above) may push the Postgres image to Debian. The data volume's format doesn't change within major 17.
- **After M8:** the M9 draft's remaining items (`docs/plans/m9-open-questions.md`):
  - billing;
  - preset wording with real shops;
  - offline use;
  - the M4 questions;
  - the code follow-ups the user didn't pick for M8.
