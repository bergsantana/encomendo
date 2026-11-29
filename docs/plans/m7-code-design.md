# Milestone 7 — code design

Written on Opus while planning milestone 7, against `main` at `ff036dc`. It is the code-level design that every step of `docs/plans/m7-store-page.md` builds from: packages, types, signatures, SQL, endpoints, problem codes, web files and test names. ADR 0033 holds the decisions. The contract is written in step 7.1 from section 5, and marked `x-unserved` until the steps that serve it.

If a step finds this design wrong, it stops and says so, then amends this file in its PR instead of redesigning.

**Two rules shape everything:**
- No two contexts have ports to each other (`backend/CLAUDE.md`).
- A store page scope (a tenant, no user, not system) reads only public data and writes only an order insert.

```text
adapter/http ──► app/storefront ──Pages────────► inproc ──► app/portal
                        ├──Catalog──────► inproc ──► app/catalog   (PublicCatalog, StorePhoto)
                        ├──Orders───────► inproc ──► app/order     (ForStorefront)
                        └──Confirmations ──► adapter/notify (SMTP)
adapter/http ──► app/clientarea ──Orders──► inproc ──► app/order   (ForClients)
                        └──Stores──► inproc ──► app/portal          (name, logo for Minhas encomendas)
adapter/http ──► app/portal ──Catalog──► inproc ──► app/catalog     (template seed, photo checks)
adapter/http ──► app/identity                                        (client sign-in; no new port to other contexts)
app/order ──Catalog (StoreLines, Sourcing)──► inproc ──► app/catalog
app/order ──StockReserver.AvailableForStore──► inproc ──► app/inventory
app/portal, app/catalog, app/inventory ──► (nothing of order, storefront or clientarea)
```

---

## 1. Domain

### 1.1 `domain/shared` (step 7.3)

- `id.go`: `StorefrontID`, `TemplateKey` (a string type: `^[a-z][a-z0-9_]{1,62}$`, the `tenants.niche` check), `LoginCodeID`.
- `principal.go`: no change. A client principal on a store page keeps the scope `{TenantID}` (`authz.WithPrincipal`, M2).

### 1.2 `domain/identity` (step 7.3)

- `login_code.go`, after `reset_code.go`:

```go
// LoginCodeLifetime, MaxLoginAttempts, LoginBudget and LoginBudgetWindow
// mirror the reset code: 10 minutes, 5 wrong tries per code, 10 wrong tries
// per email in 24 hours (ADR 0033).
const (
	LoginCodeLifetime = 10 * time.Minute
	MaxLoginAttempts  = 5
	LoginBudget       = 10
	LoginBudgetWindow = 24 * time.Hour
)

// LoginCode is a client's six-digit sign-in code. It prints redacted.
type LoginCode struct{ digits string }

func ParseLoginCode(s string) (LoginCode, error)        // ValidationError "code": "Informe o código de 6 dígitos."
func LoginCodeFrom(s shared.Secret) LoginCode            // as ResetCodeFrom
func HashLoginCode(key []byte, email Email, code LoginCode) CodeHash // HMAC-SHA256 over the canonical email ‖ 0x00 ‖ code

// ClientLoginCode is one stored code: never the digits, only their hash.
type ClientLoginCode struct{ /* ID, Email, Hash, CreatedAt, ExpiresAt, Attempts, UsedAt */ }

func NewClientLoginCode(id shared.LoginCodeID, email Email, h CodeHash, now time.Time) ClientLoginCode
func (c ClientLoginCode) UsableAt(now time.Time) error   // ErrCodeExpired, ErrCodeUsed, ErrCodeAttempts
func (c ClientLoginCode) Matches(h CodeHash) bool         // constant time
func LoginBudgetSpent(wrong int) bool
```

- `google.go`:
  - `GoogleClaims{Sub string; Email Email; EmailVerified bool}` is what the adapter hands the app.
  - `NewGoogleIdentity` already exists (M2).
- `refresh.go`: `RefreshFamily` gains `Audience shared.Audience` and `ClientAccount shared.ClientAccountID`. `NewClientRefreshFamily(id, account)` sits next to `NewRefreshFamily(id, user)`, which keeps `backoffice`.
- Errors: `ErrCodeExpired`, `ErrCodeUsed`, `ErrCodeAttempts`, `ErrGoogleTokenInvalid`, `ErrGoogleEmailUnverified`.
- **Tests:**
  - `TestParseLoginCode` (table)
  - `TestHashLoginCode_DependsOnEmailAndKey`
  - `TestClientLoginCode_UsableAt` (expired, used, five attempts)
  - `TestLoginCode_StringIsRedacted`
  - `TestNewClientRefreshFamily`

### 1.3 `domain/tenancy` (step 7.3)

- `slug.go`: `reservedSlugs` gains `ajuda`, `blog`, `cdn`, `docs`, `fotos`, `loja`, `lojas`, `status`, `suporte`, `www2`.
  - `0004`'s CHECK and `web/apps/store/src/site.ts` follow in 7.5 and 7.15.
  - The test that keeps the lists in step is extended.
  - A store whose slug becomes reserved keeps it: `RestoreSlug` doesn't check reserved words, and 7.5 checks existing rows.

### 1.4 `domain/portal` (step 7.2)

New package. Files:

- `palette.go`:
  - `type Colour string` with ten constants: `grafite`, `azul`, `verde`, `vinho`, `laranja`, `petroleo`, `roxo`, `marrom`, `oliva`, `indigo`;
  - `ParseColour`. The hex values live in the web tokens; the backend stores only the key.
- `sections.go`:
  - `type Section string`: `kits`, `build` (Monte o seu), `tracking`;
  - `Sections struct{ Kits, Build, Tracking bool }` with `Validate`: Kits or Build must be on (`sections`, "Deixe Kits prontos ou Monte o seu ligado.").
- `info.go`:
  - `Info{Description, Hours, PickupAddress string; Extra []InfoField}` and `InfoField{Title, Text string}`;
  - limits: description 160, hours 120, pickup address 200, up to 5 extras, title 1–30, text 1–300. Trimmed; no line breaks except in `Text`. Errors on `info.description`, `info.extra[i].title` and the rest, with the pt-BR messages of the design document.
- `pix.go`:
  - `PixKind` (`cpf`, `cnpj`, `email`, `phone`, `random`), `PixKey{Kind; Value; Receiver string}`, `ParsePixKey(kind, value, receiver string) (PixKey, error)`.
  - The value is normalized: digits for CPF and CNPJ, which must pass their check digits; lower-case email; `+55` and 10–11 digits for a phone; a lower-case UUID for a random key.
  - Receiver 0–60. `PixKey.Zero()` means none.
- `template.go`:
  - `Template{Key shared.TemplateKey; Name string; Words Words; Categories []string; Field *TemplateField; SuggestedWorkflow string}`;
  - `Words{Item, Items, Assembly string; Fits string /* "" for none */; FitsQuestion string}`;
  - `TemplateField{Name string; Values []string}`;
  - `ParseTemplate(key, name string, data []byte) (Template, error)` validates the seed's JSON: words non-empty, at most 30 categories and 100 values, no repeats by `lower`.
  - `GenericWords()` returns the fallback.
- `storefront.go`, the aggregate:

```go
// Storefront is a store's page settings: everything the store page shows
// besides its catalog. It holds no catalog data and no order data.
type Storefront struct{ /* tenant, template, colour, logo, cover, sections, filter, info, pix, publishedAt, version */ }

func NewStorefront(tenant shared.TenantID) *Storefront // Genérico, grafite, Kits+Build+Tracking on, unpublished, version 1
func RestoreStorefront(r StorefrontRecord) (*Storefront, error)

func (s *Storefront) UseTemplate(t Template)                    // sets the key only; seeding is the app's
func (s *Storefront) SetLook(c Colour)
func (s *Storefront) SetPhoto(slot PhotoSlot, key string) error // slot logo | cover; key from PortalPhotoKey
func (s *Storefront) RemovePhoto(slot PhotoSlot)
func (s *Storefront) SetSections(x Sections, filter shared.AttributeID) error // zero filter = none
func (s *Storefront) SetInfo(i Info) error
func (s *Storefront) SetPix(p PixKey)
func (s *Storefront) Publish(now time.Time, hasPublished bool) error // ErrNothingPublished when !hasPublished
func (s *Storefront) Unpublish()
func (s *Storefront) Published() bool
```

- `photo_key.go`:
  - `PortalPhotoKey(tenant, slot, id) string` gives `t/{tenant}/portal/{logo|cover}/{id}`;
  - `ParsePortalPhotoKey` mirrors `catalog.ParsePhotoKey`.
- `TemplateKey` lives in `domain/portal` (review of PR B), not in `domain/shared`. Errors: `ErrNothingPublished` ("Marque ao menos um item ou kit No portal antes de publicar."), `ErrTemplateNotFound`, `ErrStorefrontNotFound`.
- **Tests:**
  - `TestParsePixKey` (table: valid and invalid CPF, CNPJ, email, phone, random; normalization)
  - `FuzzParsePixKey`
  - `TestInfo_Limits`
  - `TestSections_OneOfKitsOrBuild`
  - `TestStorefront_PublishNeedsSomethingPublished`
  - `TestParseTemplate_Seeds`, which parses the four seed JSON files under `testdata/` that 7.5's migration also holds (the test reads the migration's JSON blocks to keep them equal)
  - `TestPortalPhotoKey_RoundTrip`

### 1.5 `domain/order` (step 7.4)

- `origin.go`: `type Origin string` with `OriginAdmin = "admin"` and `OriginStore = "store"`.
  - `NewSpec` gains `Origin` and `Contact *PlacedContact`.
  - `PlacedContact{Name PersonName; Email Email /* zero for none */; Note string /* 0–500 */}`.
  - A spec with `OriginStore`:
    - needs a zero `By` and a contact;
    - starts at the workflow's first `awaiting_deposit` status;
    - has a nil freight;
    - takes the store's terms only.
  - A spec with `OriginAdmin` needs a staff `By` (today's rule).
- `purchasing.go`: `Purchasable(beforeDeposit bool)` becomes `Purchasable(beforeDeposit bool) bool { if o.origin == OriginStore { beforeDeposit = false } … }`. The rule is documented on the method and the test table gains the store rows.
- `sourcing.go`: `Item.Sourcing()` may be pending.
  - `Item.SourcingPending() bool` is true for a store order's items until `Order.FillSourcing(map[ItemID]Sourcing) error`.
  - `FillSourcing` refuses an item that isn't pending, or a sourcing whose mode differs from the item's. After it, `SourcingPending()` is false.
  - `Restore` accepts pending sourcing only for `OriginStore`.
  - `Order.HasPendingSourcing() bool`.
- `client_state.go`:

```go
// ClientState is the one word the client sees for an item (ADR 0033): no
// status, no date, no check. Waiting covers every item before the sinal.
type ClientState string

const (
	ClientWaiting      ClientState = "waiting"       // bought, not arrived: "A caminho"
	ClientReserved     ClientState = "reserved"      // "Separado para você"
	ClientInProduction ClientState = "in_production" // in-house, not ready: "Em produção"
	ClientReady        ClientState = "ready"         // arrived, received, ready or installed: "Pronto"
)

// ClientStateOf maps a status and its order's phase. Before release (phase
// draft or awaiting_deposit) it returns "" and the page shows no word.
func ClientStateOf(s ItemStatus, mode catalog.SourcingMode, phase workflow.Phase) ClientState
```

  `TestClientStateOf_EveryStatusAndPhase` is the table that 7.5's view test compares against.
- `client_account.go`:
  - `Order.ClientAccount() shared.ClientAccountID` (read only; restored from the record);
  - `Order.UnlinkClient(by shared.Principal, now) error` (`ErrNotLinked`) writes a `client_unlinked` history entry.
  - Linking is not a domain method: `store_claim_order` sets the column. `app/order` writes the `client_linked` entry with the claim.
- `history.go`: kinds `client_linked` and `client_unlinked`. `created` gains `Detail.Origin`.
- `record.go`: `Record` gains `Origin`, `Contact`, `ClientAccount`, and a per-item `SourcingPending`.
- **Tests:**
  - `TestNew_StoreOrderStartsAwaitingDeposit` (every preset)
  - `TestNew_StoreOrderNeedsContactAndNoStaff`
  - `TestPurchasable_StoreOrderIgnoresBeforeDeposit`
  - `TestFillSourcing_OnlyPending`
  - `TestRestore_PendingSourcingOnlyForStoreOrders`
  - `TestUnlinkClient`
  - `TestClientStateOf_EveryStatusAndPhase`
  - the Kit Scrambler reference through a store spec: 15 + 3 + 2 = day 20 from the placing day.

---

## 2. Migrations (step 7.5)

Two files, numbered as they land (ADR 0014): `0020_portal.sql` and `0021_store_orders.sql`. Both are written with `/new-migration`, Up and Down, and covered by RLS tests.

### 2.1 `0020_portal.sql`

```sql
CREATE TABLE templates (                       -- global, read-only to tenants (no RLS, like status_workflows)
    key        text PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9_]{1,62}$'),
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    position   int  NOT NULL,
    data       jsonb NOT NULL                   -- words, categories, field {name, values}, suggested_workflow
);
-- seed rows: generico, motos, solar, moveis (wording in docs/product/design-document.md, Milestone 7 screens)
GRANT SELECT ON templates TO encomendo_app;

ALTER TABLE tenants ADD CONSTRAINT tenants_niche_fk FOREIGN KEY (niche) REFERENCES templates (key);

CREATE TABLE storefronts (
    tenant_id           uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    colour              text NOT NULL DEFAULT 'grafite' CHECK (colour IN (…ten keys…)),
    logo_key            text, cover_key text,          -- t/{tenant}/portal/{slot}/{id}, CHECKed by prefix
    sections            jsonb NOT NULL DEFAULT '{"kits":true,"build":true,"tracking":true}',
    filter_attribute_id uuid,
    info                jsonb NOT NULL DEFAULT '{}',
    pix_kind            text CHECK (pix_kind IN ('cpf','cnpj','email','phone','random')),
    pix_value           text, pix_receiver text,
    published_at        timestamptz,
    version             int  NOT NULL DEFAULT 1,
    created_at, updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, filter_attribute_id) REFERENCES attributes (tenant_id, id) ON DELETE SET NULL (filter_attribute_id),
    CHECK ((pix_kind IS NULL) = (pix_value IS NULL))
);
```

- **RLS on `storefronts`:**
  - `tenant_isolation` `FOR SELECT`, so the store page reads it;
  - `staff_write` for `INSERT` and `UPDATE` (tenant and user). No `DELETE` grant.
  - `client_read` `FOR SELECT` when `current_tenant_id() IS NULL` and an order of the account is in the store.
  - Audited (`audit_log` trigger), since it holds the PIX key.
- A row is created lazily on the first portal write. The store page treats no row as "unpublished, Genérico".
- Down drops the table, the foreign key and the seed.

### 2.2 `0021_store_orders.sql`

This is the security core of the milestone. The tenancy security review of the design (2026-11-28) shaped it, and ADR 0033 has the reasons.

**The role.** `encomendo_store_fn` is created outside migrations, like `encomendo_platform`.

- 7.5 adds it to `deploy/postgres/init.sql` and `init-prod.sh` (`NOLOGIN NOSUPERUSER NOBYPASSRLS NOINHERIT`).
- It also adds `GRANT encomendo_store_fn TO encomendo_owner WITH INHERIT FALSE`, so migrations can hand it objects (`ALTER FUNCTION … OWNER TO`) without taking on its policies.
- `deploy/README.md` gets the one-time statement for an existing database.

**The store scope marker:**

```sql
CREATE FUNCTION current_is_store() RETURNS boolean STABLE LANGUAGE sql
  AS $$ SELECT coalesce(current_setting('app.store', true), '') = 'on' $$;
-- GRANT EXECUTE to encomendo_app and encomendo_store_fn (default privileges revoke it)
```

`tx.go`'s `setScopeSQL` sets `app.store` with the other four settings. `appshared.Scope.Store` is set only by `middleware/storefront.go`.

**The fence**, generated in the migration from one list, so the `pg_class` test and the SQL can't drift:

```sql
-- every RLS table and the identity tables outside the allow-list (ADR 0033):
CREATE POLICY not_store ON <table> AS RESTRICTIVE FOR ALL
  USING (NOT current_is_store()) WITH CHECK (NOT current_is_store());
-- the identity tables (users, client_accounts, client_identities, client_login_codes,
-- password_reset_codes, refresh_families, refresh_tokens) get ENABLE + FORCE ROW LEVEL SECURITY,
-- a permissive `everyone` policy USING (true) WITH CHECK (true), and the restrictive `not_store`.
-- read-only allow-listed tables get a restrictive policy refusing INSERT, UPDATE and DELETE in a store scope.
```

**Columns:**

```sql
ALTER TABLE orders ADD COLUMN origin text NOT NULL DEFAULT 'admin' CHECK (origin IN ('admin','store')),
                   ADD COLUMN placed_contact jsonb,          -- {name, email, note}; null for admin orders
                   ADD CONSTRAINT orders_store_contact CHECK ((origin = 'store') = (placed_contact IS NOT NULL)),
                   ADD CONSTRAINT orders_store_creator CHECK (origin = 'admin' OR created_by IS NULL);
GRANT INSERT (origin, placed_contact) ON orders TO encomendo_app;
-- no write on client_account_id for encomendo_app (0013 already left it out of INSERT and UPDATE)
-- SELECT on orders becomes a column grant without tracking_token_hash, after 7.5 checks nothing reads it
-- history kinds: + 'client_linked', 'client_unlinked' (the 0019 CHECK list, extended)
```

**Policies split per command** (`DROP POLICY tenant_isolation`, and `DROP POLICY client_read` on the four order tables):

```sql
-- orders
CREATE POLICY tenant_read   ON orders FOR SELECT USING (tenant_id = current_tenant_id());   -- the fence keeps store scopes out
CREATE POLICY tenant_insert ON orders FOR INSERT WITH CHECK (tenant_id = current_tenant_id() AND (
    current_user_id() IS NOT NULL
    OR (current_is_store() AND origin = 'store' AND created_by IS NULL AND client_account_id IS NULL
        AND release_date IS NULL AND deposit_confirmed_cents IS NULL AND freight_cents IS NULL
        AND discount_cents = 0 AND cancelled_at IS NULL
        AND store_first_deposit_status(workflow_id, workflow_version, status_key))));
CREATE POLICY staff_update  ON orders FOR UPDATE USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
                                                  WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY staff_delete  ON orders FOR DELETE USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
-- order_lines: insert by staff, or in a store scope when store_order_is_new(order_id)
-- order_items: the same, with status IN ('to_buy','planned') AND check_result IS NULL AND arrived_on IS NULL
-- payments: read by tenant; insert, update, delete staff only
-- order_status_history: history_write keeps any non-store scope; in a store scope only kind IN ('created','client_linked')
--   and store_order_is_new(order_id) for 'created'
```

The store scope reads none of these tables directly. Its INSERTs carry no `RETURNING`, and foreign key checks need no SELECT policy.

- `customers` and `customer_addresses`: `staff_only` for every command (a tenant and a user). The worker reads neither (the review checked).
- `order_counters` and `idempotency_keys` stay `tenant_isolation`, and are allow-listed for the store scope.

**Trigger on the client account column:**

```sql
CREATE FUNCTION orders_client_account_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.client_account_id IS DISTINCT FROM OLD.client_account_id AND current_user <> 'encomendo_store_fn' THEN
    RAISE EXCEPTION 'client_account_id changes only through store_claim_order or staff_unlink_client' USING ERRCODE = '42501';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER orders_client_account_guard BEFORE UPDATE OF client_account_id ON orders
  FOR EACH ROW EXECUTE FUNCTION orders_client_account_guard();
```

Inside a `SECURITY DEFINER` function, `current_user` is the function's owner (the review confirmed it). So only the two functions owned by `encomendo_store_fn` pass.

**Functions.** All are `SECURITY DEFINER`, `OWNER TO encomendo_store_fn`, with `SET search_path = pg_catalog, public, pg_temp`, `REVOKE ALL … FROM PUBLIC` and `GRANT EXECUTE … TO encomendo_app`. None takes a tenant.

```sql
store_tenant(p_slug text) RETURNS TABLE (tenant_id uuid, status text) STABLE
  -- requires current_tenant_id() IS NULL AND current_user_id() IS NULL AND NOT current_is_store(); exact slug
store_customer(p_phone text, p_name text) RETURNS uuid VOLATILE
  -- requires current_is_store(); phone checked as the column; INSERT … ON CONFLICT DO NOTHING, then SELECT;
  -- loops once more if the SELECT finds nothing (a racing first order); never updates a name
store_stock_available(p_item uuid, p_choice_key text, p_quantity int) RETURNS boolean STABLE
  -- requires current_is_store() and 1 <= p_quantity <= 99; false unless tenant_settings.stock_enabled and the item
  -- is published, not archived and sourcing_mode = 'stock'; on hand − active reservations >= p_quantity; no lock
store_started_units(p_from date, p_to date) RETURNS int STABLE
  -- requires current_is_store() and 0 <= p_to − p_from <= 7
store_order_by_token(p_token text) RETURNS uuid STABLE
  -- requires current_is_store(); decode(p_token, base64url) must be 32 bytes, else null; digest(…, 'sha256')
store_claim_order(p_token text, p_account uuid) RETURNS text VOLATILE
  -- requires current_is_store() and p_account IS NOT NULL; row FOR UPDATE; the four outcomes
staff_unlink_client(p_order uuid, p_account uuid) RETURNS boolean VOLATILE
  -- requires current_user_id() IS NOT NULL AND NOT current_is_store(); clears only when it equals p_account
store_order_is_new(p_order uuid) RETURNS boolean STABLE
  -- origin = 'store' AND xmin = pg_current_xact_id()::xid, in the current tenant (the RLS helper)
store_first_deposit_status(p_workflow uuid, p_version int, p_key text) RETURNS boolean STABLE
  -- the key is the first status of phase awaiting_deposit in that workflow version (global tables)
```

**Policies and grants for `encomendo_store_fn`**, column grants only, each policy `TO encomendo_store_fn`:

| Table | Columns | Policy |
| --- | --- | --- |
| `tenants` | `id, slug, status, name` | `SELECT`, when the scope is empty, or the row is the current tenant, or a client scope with an order there |
| `tenant_settings` | `tenant_id, stock_enabled` | `SELECT` current tenant |
| `items` | `id, tenant_id, published, archived_at, sourcing_mode` | `SELECT` current tenant |
| `stock_items`, `stock_movements`, `stock_reservations` | the ids, keys, quantities and state | `SELECT` current tenant |
| `order_item_progress` | `tenant_id, started_on, quantity` (as 0017 names them) | `SELECT` current tenant |
| `customers` | `id, tenant_id, whatsapp_phone, name` | `SELECT` and `INSERT` current tenant |
| `orders` | `id, tenant_id, origin, tracking_token_hash, client_account_id` and the view's columns | `SELECT` current tenant or the client's own; `UPDATE (client_account_id)` current tenant |
| `order_lines`, `order_items`, `payments`, `storefronts` | the views' columns | `SELECT` current tenant or the client's own |

**The client views.** All three are owned by `encomendo_store_fn`, `WITH (security_barrier = true)`, not `security_invoker`. `SELECT` is granted to `encomendo_app`.

```sql
CREATE VIEW client_orders WITH (security_barrier = true) AS
SELECT o.id, o.tenant_id, o.number, o.workflow_id, o.workflow_version, o.status_key,
       o.cancelled_at IS NOT NULL AS cancelled, o.delivery_date, o.handover,
       o.subtotal_cents, o.freight_cents, o.discount_cents, o.deposit_percent, o.deposit_confirmed_cents, o.client_account_id IS NOT NULL AS linked
FROM orders o
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND o.client_account_id = current_client_account_id());

CREATE VIEW client_order_items  … -- line_id, position, kit name from order_lines, snapshot name/quantity/option labels, client_state CASE
CREATE VIEW client_order_payments … -- order_id, kind, sum(amount_cents) FILTER (WHERE voided_at IS NULL)
-- same WHERE through the parent order
```

`client_read` on `tenants` and `storefronts` (store name and logo in Minhas encomendas) is answered through the views' join columns, so no new `encomendo_app` policy is needed.

**Identity:**
- `client_login_codes.attempts` gains `CHECK (attempts <= 5)`, plus a table `client_login_attempts (email, ip_pseudonym, at)` for the two budgets.
- A partial index on `(email, created_at)`.
- Grants on `refresh_families` and `refresh_tokens` already cover the client audience (0002).

**RLS tests** (`test/integration/rls/m7_test.go`):
- **The fence:** `TestStoreScope_FenceAllowList` walks `pg_class` for every table. In a store scope it tries `SELECT`, `INSERT`, `UPDATE` and `DELETE`, and checks each answer against the allow-list. The same test in an invitation-accept scope (a tenant, no user, no store flag) shows nothing changed for it.
- **The identity tables:** a store scope reads zero rows of `users`, `client_accounts`, `client_identities`, `client_login_codes`, `password_reset_codes` and `refresh_*`. Sign-in and refresh still work in their own scopes.
- `storefronts`: the five cases; a store page scope reads but doesn't write.
- **Split order tables:**
  - a store page scope inserts a store order;
  - it can't insert an admin order, a store order past the first deposit status, with a release, a deposit, a freight, a discount or an account, update one or delete one;
  - it can't add lines or items to an order made in another transaction;
  - it can't read any order table directly;
  - payments: none.
- **History:** a store scope inserts `created` on its own new order only, and nothing else.
- `customers`: a store page scope reads zero rows and inserts none directly.
- **Each function:**
  - inside a store page scope it answers;
  - in a staff scope, a system scope, a client scope, an invitation-accept scope or no scope it raises (`staff_unlink_client` the other way round);
  - it answers nothing of another tenant.
  - `store_stock_available` refuses quantity 0 and 100, and is false for an unpublished, archived or non-stock item, or with Estoque off.
  - `store_order_by_token` returns null for a token of another store and for a malformed token.
  - `store_customer` keeps an existing name, and two concurrent first orders for one phone get one customer.
- **The trigger:** the app role can't change `client_account_id` at all, not even to null, and a staff `Update` leaves a claim made in between in place.
- **The views:**
  - `TestClientOrderItems_MatchesClientStateOf` inserts every status × phase and compares with the Go table;
  - each view's columns are an allow-list, read from `information_schema`;
  - a client scope reads only its own orders, and a store scope only its store's;
  - a client scope reads zero rows of `orders`, `order_items` and `payments` directly.
- **`tenants` through the views:** the account sees only stores where it has an order.

**Amendments (step 7.5).** Building `0021` found these; the migration follows them.

- **The fence names `encomendo_app`.** Written without a role, the restrictive `not_store` policies also bind `encomendo_store_fn`, so every store function and client view would read nothing in the store scope it serves. Each fence policy is `TO encomendo_app`, the only role that sets `app.store`.
- **`audit_log` is on the allow-list, for insert.** The audit trigger runs as the caller, so the store page's order insert writes audit rows. A restrictive `store_own_order` policy lets the store scope write only `insert` rows of `orders`, `order_lines` and `order_items`, with no actor, for an order that passes `store_order_is_new`. Residue: a store scope could write a forged audit row about its own new order.
- **`idempotency_keys` is read, insert and delete,** not update: a recall deletes an expired key (0014) and never updates one. A restrictive `store_expired_only` keeps live keys.
- **`freight_cents = 0`,** not `IS NULL`: the column is `NOT NULL DEFAULT 0`, and the domain stores a store order's "a combinar" freight as zero. `tenant_insert` also requires no `released_by`, no hand-over, no hand-moved promise, version 1, and `orders_store_contact` holds a JSON object.
- **`store_order_is_new` survives savepoints and claims.**
  - A row written inside a savepoint carries the savepoint's xid, so `xmin = pg_current_xact_id()` fails there. The function instead widens `xmin` to the xid8 nearest the transaction's own and asks `pg_xact_status` for `in progress`: the only visible rows whose writer is still running are this transaction's.
  - `store_claim_order` rewrites an old order's row in a store scope, which gives it this transaction's `xmin`. So the function also needs `client_account_id IS NULL`: lines, items and the `created` entry go in before a claim at checkout (7.11's `InsertFromStore`, then `Claim`).
  - It returns false outside a store scope instead of raising, because the RLS policies call it.
- **History in a store scope** also needs `by_user IS NULL`, for both kinds. `client_linked` also needs `store_order_claimed_now(order_id)`: an order this transaction linked to an account. `written_by_this_transaction(xid)` is the plain xmin helper the two RLS helpers share.
- **From the tenancy security review of 7.5:**
  - In a store scope, `tenant_insert` also requires the store's own workflow, deposit percent, assembly days and safety margin (`tenant_settings`), and the number the counter gave this transaction.
  - A trigger on `order_counters` lets the store scope only make the counter at 0 and move it by one, as `Orders.NextNumber` does.
  - `outbox_events` takes only `order.created` from the store scope, for its new order or one it claimed in this transaction.
  - `store_started_units` refuses a window starting more than 8 days back.
  - The store-scope branches of the `audit_log` and `outbox_events` narrowings use `CASE`, so their casts never run in other scopes.
- **Hand-offs from that review:**
  - **Deleting a client account that has linked orders fails** under the trigger. The `ON DELETE SET NULL` runs as the owner, and the orders audit row then needs a tenant. No deletion is planned in M7. Whoever builds it adds an `encomendo_store_fn` function that unlinks store by store, then deletes the account (M8).
  - **The store scope can read every idempotency key of its store,** staff keys included. A replay still needs the same request hash. 7.11 or 7.12 should namespace store page keys and add a restrictive policy on that prefix.
  - **`store_customer` returns an existing customer's UUIDv7,** whose time prefix shows when the phone first ordered. The app must never echo that id to the client.
- **`member_stores` on `tenants` names `encomendo_app`.** Its subquery reads `memberships`, and a policy's subquery is checked against the reader's grants, so the client views (which join `tenants` as `encomendo_store_fn`) failed with `permission denied for table memberships`. It only ever served the store picker.
- **More columns for `encomendo_store_fn`.** `store_started_units` sums `order_items.quantity` (the progress row has no quantity). Each function guards its arguments with `22023`, and its scope with `42501`. `tracking_token_hash(text)` is one plain helper that the two token functions share: it takes only the canonical 43-character spelling, the same rule as `shared.ParseSecret`. `store_customer` makes a UUIDv7 in SQL. The store functions' new customer, claim and unlink write their audit rows as `encomendo_store_fn`, which holds `INSERT` on `audit_log`.
- **The views carry the join columns** their readers need, and nothing internal:
  - `client_orders` adds `origin` (the freight "a combinar"), `currency`, `created_at` (the list order), and `store_name`, `store_slug`, `store_logo_key` and `store_pickup_address`, the last read from `storefronts.info ->> 'pickupAddress'`, so 7.11 stores `info` with that key;
  - `client_order_items` is `id, tenant_id, order_id, line_id, line_position, kit_name, position, name, quantity, options ([{name, label}]), client_state`;
  - `client_order_payments` lists only kinds with a payment that is not voided.
  - The `storefronts.store_fn_read` policy covers the client scope; in a store scope `tenant_read` already applies.
- **The `orders` SELECT grant stays table-wide.** `models.Order` reads `tracking_token_hash` to restore an order, so the column grant waits for 7.11 to stop selecting it.
- **The new reserved slugs** are the full `domain/tenancy` list, including the mail and sign-in hosts from the review of PR B.
- **The customer contract changes.** `customerports`' "a scope with no user" case now expects nothing to be visible, and the fake's `sees` needs a user too, because `customers` is staff-only.
- **`client_login_attempts`** is `(id identity, email citext ASCII, ip_pseudonym 64-hex, at)`, indexed on `(email, at DESC)` and on `at` (for the purge). There is no partial index.

**Amendments (step 7.11, `0022_store_order_days.sql`).** Building the repositories found these; the migration and the code follow them.

- **A store page order takes a kit's own days.** 0021's store-scope `tenant_insert` pinned `assembly_days` and `safety_margin_days` to `tenant_settings`, which refused every kit with days of its own. They are now bounded only by the columns' CHECKs (0 to 60), and `app/order`'s `storeTerms` uses `newBaseline`, as a staff order does. The workflow, the deposit percent and the counter's number stay pinned.
- **Store page idempotency keys are fenced.** `app/order` names them `s:` plus the SHA-256 of the client's key in unpadded base64url (43 characters). The restrictive `store_own_keys` (`FOR ALL TO encomendo_app`, a `CASE` read only in a store scope) keeps a store page scope to keys matching `^s:[A-Za-z0-9_-]{43}$`, which closes the 7.5 hand-off. Residue: a staff client could send a key of that shape; reaching it from the store page still needs a SHA-256 preimage, and the replay checks the order's origin.
- **`client_orders` carries the store's PIX key and WhatsApp number** for Minhas encomendas (7.9 hand-off). The view is replaced as `encomendo_store_fn` with four columns at the end; `encomendo_store_fn` gets their column grants and `tenant_settings.store_fn_client_read`, bounded by an order of the account in the store. `app/order` exposes them only in `MyOrder` (`ClientOrderView.Pix` while the sinal is due, and `WhatsApp`), never in `Track`.
- **The template is `tenants.niche`.** The portal repository reads it in `Get` and writes it in `Save` when the settings name another template (the port's "Save stores s"); `apptenancy.SetNiche` (portal:write) writes the same column in the same "Usar este modelo" transaction. One column, two guarded writers; the inproc wiring may drop the tenancy call later.
- **Pending sourcing is the absence of a row.** An item with no `order_item_sourcing` row is pending only when a staff scope read the sourcing; an empty fill still writes a row, so a later save never takes the catalog's sourcing again.

---

## 3. Application layer

### 3.1 `authz` and `appshared` (step 7.6)

```go
// StoreCaller is who calls a store page use case: the store, and the
// client account when a client token came with the request.
type StoreCaller struct {
	Tenant shared.TenantID
	Client shared.ClientAccountID // zero when not logged in
}

// RequireStore accepts only a store page scope ({TenantID, Store: true}, no
// user, not system) with no principal or a client principal. A staff or
// system principal is ErrForbidden: staff preview the page through admin
// routes. A tenant scope without Store (an invitation, a sign-up) is refused.
func RequireStore(ctx context.Context) (StoreCaller, error)
```

- `appshared.Scope` gains `Store bool`. `Validate` refuses it with a user, a client account or `System`, and without a tenant.
- `WithPrincipal` keeps it for a client principal and refuses a staff or system principal on a store scope.
- The TxManager sets `app.store`.

Tests:
- `TestRequireStore` (no principal, client, staff → refused, system → refused, client scope → refused, a tenant scope without `Store` → refused)
- `TestScope_StoreValidate`
- `TestTx_SetsAppStore` (integration)

### 3.2 `app/identity`: client sign-in (step 7.6)

A new driving port, `ClientUseCases`, implemented by `ClientService` (`NewClientService(Deps, ClientDeps)`; amended in 7.6: growing `UseCases` would break every `UseCases` fake of the staff handlers, and the client handlers of 7.12 need only these):

```go
RequestEmailCode(ctx, in EmailCodeInput) error                  // always nil to the caller except validation and rate limits
VerifyEmailCode(ctx, in VerifyCodeInput) (ClientSession, error) // identity.WrongCodeError{Left}, ErrCodeExpired, ErrCodeAttempts
GoogleNonce(ctx) (string, error)                                // single use, 10 minutes, in Redis
LoginWithGoogle(ctx, in GoogleInput) (ClientSession, error)      // {IDToken, Nonce}; GoogleNeedsEmailCodeError{Email, Link} for every untrusted email
RefreshClient(ctx, in RefreshInput) (ClientSession, error)
LogoutClient(ctx, refresh string) error
ClientProfile(ctx) (ClientProfileView, error)                   // RequireClient
RenameClient(ctx, name string, version int) (ClientProfileView, error)
```

- **New ports** in `ports.go`:
  - `ClientAccounts`: `ByEmail`, `ByGoogleSub`, `Insert`, `AddIdentity`, `ByID`, `Identities` (for the profile's emails and `google`), `Update`;
  - `LoginCodes`: `Insert`, `LockNewest`, `AddWrongAttempt(id, ip, at)`, `MarkUsed`, `WrongAttemptsSince(email, ip, since) (fromIP, total)`. `LockNewest` takes a transaction-scoped lock on the email's key (an advisory lock), not the code's row: a row lock would let two verifications run at once across a new code and overshoot the budgets (security review of 7.6);
  - `GoogleVerifier`: `Verify(ctx, idToken, nonce string) (identity.GoogleClaims, error)`; the adapter checks the nonce claim, the app takes the nonce from Redis first;
  - `LoginCodeMailer`: `SendLoginCode(ctx, LoginCodeEmail)`, fire-and-forget like the reset code.
  - `OneTimeTokens`: `Put(ctx, purpose, hash, value, ttl)` and an atomic `Take(ctx, purpose, hash)`, for the nonce and the `googleLink` (Redis in 7.10).
  - `RefreshTokens` gains `CreateClientFamily`, and every method that reads or changes tokens takes an audience (`RevokeUserFamilies` stays staff only).
- `session.go`: `startClientLogin(ctx, account)` issues `aud: client` through `NewClientPrincipal` and a client family. `ClientSession{AccessToken, AccessExpiresAt, Refresh shared.Secret, RefreshExpiresAt, Account ClientProfileView}`.
- **Scopes:** sign-in runs in `publicScope`, like reset. The `client_*` tables get RLS in 0021 only for the store fence, so sign-in reads them as before.
- **Google linking:** a Google email is trusted only when it ends in `@gmail.com` or the token has `hd`.
  - A trusted email links to an existing email identity, or creates an account with both identities.
  - An untrusted one, with or without an account, answers `GoogleNeedsEmailCodeError` and sends a code (amended in 7.6: creating an account from Google alone let whoever holds a Google account on an address they no longer control sign up first and own the real owner's account; it also removes the existence residue). The answer carries an opaque `googleLink`: single use, 10 minutes in Redis, bound to the Google `sub` and the email. `VerifyEmailCode` with that email and `googleLink` then links it; a mismatch, an expired or a used link is `ErrGoogleTokenInvalid` and links nothing (security review of 7.1).
  - With the right code and the `googleLink`, `VerifyEmailCode` creates the account if needed, then links.
- **Emails:** sign-in parses with `identity.ParseClientEmail` (ASCII only), never `ParseEmail`.
- **Audience:** `rotateLocked`, `RefreshClient` and both logouts refuse a family whose `Audience()` is not the route's, before any write (security review of PR B).
- **Send limit:** a `CodeSendLimiter` port in `ClientDeps` (`Allow(ctx, email) error`, rate-limited past 5 an hour per email), checked by `sendCode` on both paths, the Google one included. 7.10 builds it over the Redis limiter and 7.12 wires it (open finding of the 7.6 security review).
- **Code budgets:** wrong attempts are counted per (email, IP pseudonym), at most 10 in 24 hours, and per email from any IP, at most 50 (`LoginCodes.WrongAttemptsSince(email, ip)`).
- **Fakes:** `fake.ClientAccounts`, `fake.LoginCodes`, `fake.GoogleVerifier`, `fake.LoginCodeMailer`, `fake.OneTimeTokens`; `fake.Store.IgnoreAudience` stands for an adapter that forgot its audience condition. Contract suites `RunClientAccountsContract`, `RunLoginCodesContract`, `RunOneTimeTokensContract` and `RunClientRefreshContract` run against the fakes; 7.10 runs them against Postgres and Redis.
- **Tests:**
  - `TestRequestEmailCode_UnknownEmailStillSends`: a code is sent to any email, and accounts are created only on verify;
  - `TestVerifyEmailCode_CreatesAccountOnce`
  - `TestVerifyEmailCode_WrongCodeCountsAndLeft`
  - `TestVerifyEmailCode_BudgetAcrossCodes`
  - `TestLoginWithGoogle_LinksTrustedEmailOnly`
  - `TestLoginWithGoogle_UntrustedEmailNeedsCode`
  - `TestLoginWithGoogle_NonceSingleUse`
  - `TestVerifyEmailCode_OneIPCannotLockOut`
  - `TestLoginWithGoogle_UnverifiedEmailRefused`
  - `TestLoginWithGoogle_NewAccountGetsBothIdentities`
  - `TestRefreshClient_ReuseRevokesFamily`
  - `TestRefreshClient_StaffTokenRefused`
  - `TestClientProfile_StaffRefused`
  - `TestRefresh_ClientFamilyRefusedBeforeAnyWrite`
  - `TestLoginWithGoogle_UntrustedNewEmailNeedsCodeToo`

### 3.3 `app/portal` (step 7.7)

```go
type UseCases interface {
	Storefront(ctx) (StorefrontView, error)                 // portal:write
	Templates(ctx) ([]TemplateView, error)                  // portal:write
	UseTemplate(ctx, key shared.TemplateKey, version int) (TemplateApplied, error)
	SaveLook(ctx, in LookInput) (StorefrontView, error)     // colour; photos through the upload pair below
	SaveSections(ctx, in SectionsInput) (StorefrontView, error)
	SaveInfo(ctx, in InfoInput) (StorefrontView, error)
	SavePix(ctx, in PixInput) (StorefrontView, error)
	RequestPhotoUpload(ctx, slot portal.PhotoSlot, in UploadRequest) (UploadTicket, error)
	ConfirmPhoto(ctx, slot portal.PhotoSlot, in ConfirmInput) (StorefrontView, error)
	RemovePhoto(ctx, slot portal.PhotoSlot, version int) (StorefrontView, error)
	Publish(ctx, version int) (StorefrontView, error)       // ErrNothingPublished via Catalog.HasPublished
	Unpublish(ctx, version int) (StorefrontView, error)
	StoreWords(ctx) (portal.Words, error)                   // order:read (every staff role)
}

// ForStorefront is what the store page reads (inproc). It needs only a tenant.
type ForStorefront interface {
	Page(ctx) (PageFacts, error)    // cached t:{tenant}:portal:page 5 min; dropped on every portal write
	Pix(ctx) (portal.PixKey, error) // never cached
}
// ForClients gives Minhas encomendas each store's name, slug and logo (client scope, client_read).
```

- **As built (step 7.7):** the code differs from the sketch above in these ways, and the code wins:
  - the writes take input types that carry the version (`UseTemplateInput`, `LookInput`, `SectionsInput`, `InfoInput`, `PixInput`, `PhotoInput`); `PixInput.Pix` nil removes the key;
  - `ConfirmPhoto` and `RemovePhoto` are one `SetPhoto(PhotoInput{Slot, Key *string, Version})`, as `setPortalPhoto` is;
  - `ForStorefront` gains `Photo(ctx, id)` (the logo and cover keys, from the cached page); `ForClients` is `Stores(ctx, ids)`;
  - the portal's `Catalog` port also has `Field(ctx, id)` (validates the filter, and fills the page's filter name and values on every read, so they are never cached); `Tenancy` has `SetNiche`, `StoreFacts` and `Stores`; `Workflows` has `Preset(ctx, key)`; `Repository` also has `Logos`;
  - `Repository.Save` returns the stored version; the first save creates the row at version 2;
  - `PhotoStore` has the portal's own `ObjectInfo`, `SignedUpload`, `ErrObjectMissing` and `ErrObjectChanged`, so `adapter/inproc` or `adapter/storage` adapts them (7.11);
  - `SavePix` publishes `portal.pix_changed` (who, never the key) for the contract's "audited";
  - after `UseTemplate` commits the portal drops `t:{tenant}:catalog` too, because the catalog's own drop runs inside the shared transaction;
  - catalog: `ItemFacts` gains `SourcingMode` and `Options` (filled by `PublicFacts`), `PublishedItem` gains `Photos`, `StoreKitItem` gains `Options`, and `StoreQueries` gains `StorePhoto`; `HasPublished` reads `Items.Published` and `Kits.Published`, so the repositories need no new method.
- **Ports:**
  - `Repository`: `Get`, `Save` (optimistic version), `Template`, `Templates`;
  - `Catalog`: `HasPublished(ctx) (bool, error)`, `EnsureCategories(ctx, names []string) error` and `EnsureField(ctx, name string, values []string) (shared.AttributeID, error)`, all through `appcatalog` in the caller's staff scope;
  - `PhotoStore`, the M3 storage port, under `t/{tenant}/portal/`;
  - `Cache`, `TxManager`, `Clock`, `IDGenerator`.
- **`UseTemplate`:**
  - sets the key and `tenants.niche` (through tenancy's `Tenants` port, `apptenancy.SetNiche`, owner or admin);
  - calls `EnsureCategories` and `EnsureField`;
  - sets the filter to the field when none is set;
  - returns `TemplateApplied{View, SuggestedWorkflow, CurrentWorkflow}`.
  - `EnsureCategories` and `EnsureField` match by `lower(name)` and never rename (ADR 0033).
- **Tests:**
  - `TestUseTemplate_AddsOnlyMissing`
  - `TestUseTemplate_SetsFilterOnlyWhenNone`
  - `TestPublish_NeedsPublishedCatalog`
  - `TestSave_InvalidatesPageCache`
  - `TestStoreWords_EveryStaffRole`
  - `TestPortal_ViewerRefused`
  - `TestPix_NeverCached`

### 3.4 `app/catalog` additions (step 7.7)

- `StoreLines(ctx, reqs []OrderLineRequest) ([]OrderLine, error)`:
  - `authz.RequireStore`;
  - published, unarchived items and kits only (`ErrNotOnStore`, carrying the line index);
  - alternatives published only;
  - `MainSupplier`, `BackupSupplier` and `Cost` left empty; days from `items.ready_days`;
  - reads `Items.PublicFacts` and `Kits.Published`, never `ByID`.
- `Sourcing(ctx, ids []shared.ItemID) (map[ItemID]SupplierSnapshot, error)`: `order:write`, the supplier and cost part of `OrderLines` for items already chosen.
- `StorePhoto(ctx, id shared.PhotoID) (key string, err error)`: from the cached `StoreCatalog`; `ErrPhotoNotFound` otherwise.
- `StoreCatalog`, `StoreItem` and `StoreKit` gain `Photos []StorePhotoRef{ID}`, which the HTTP layer turns into `/api/v1/store/photos/{id}`.
- `HasPublished`, `EnsureCategories` and `EnsureField` back portal's port.
- The cache gains an invalidation from portal: the page and the catalog are separate keys, so none is needed.
- **Tests:**
  - `TestStoreLines_UnpublishedRefused`
  - `TestStoreLines_NoSupplierOrCost` (reflection on the result)
  - `TestStoreLines_StaffScopeRefused`
  - `TestStorePhoto_OnlyPublished` (archived, unpublished, other tenant, receipt key)
  - `TestEnsureField_KeepsExistingValues`

### 3.5 `app/inventory` addition (step 7.8)

`AvailableForStore(ctx, reqs []StockRequest) ([]bool, error)`:
- `authz.RequireStore`;
- builds each choice key with the domain function, then calls `Repo.StoreAvailable(ctx, item, key, qty)` (the store function);
- returns false when Estoque is off or the item has no stock item.

`order.StockReserver` gains the method; the inproc adapter passes it through.

Test: `TestAvailableForStore_ScopeAndKey`.

### 3.6 `app/order` (step 7.8)

```go
// ForStorefront is what the store page asks of orders. Every method calls
// authz.RequireStore; none returns a customer, a supplier, a cost or a date
// other than the promise.
type ForStorefront interface {
	Quote(ctx, in StoreQuoteInput) (StoreQuoteView, error)
	Place(ctx, in StorePlaceInput) (StorePlacedView, error)
	Track(ctx, token shared.Secret) (ClientOrderView, error)          // ErrTrackingNotFound
	Claim(ctx, token shared.Secret) (ClaimResult, error)              // needs caller.Client; ErrClaimedByOther
}

// ForClients is what the client area asks (authz.RequireClient).
type ForClients interface {
	MyOrders(ctx, page appshared.PageRequest) (appshared.Page[ClientOrderSummary], error)
	MyOrder(ctx, id shared.OrderID) (ClientOrderView, error)        // not the account's: ErrOrderNotFound
}
```

- **Inputs:**
  - `StoreQuoteInput{Lines []LineRequest; Handover order.Handover}`
  - `StorePlaceInput{Lines; Handover; Address *order.DeliveryAddress; Contact ContactInput{Name, Phone, Email, Note}; Expected ExpectedQuote{TotalCents int64; ReadyBy CivilDate}; Idempotency}`
- **Views:**
  - `StoreQuoteView{Lines []StoreQuoteLine; Total, Deposit Money; DepositPercent int; ReadyBy CivilDate; FreightToAgree bool}`, where `StoreQuoteLine` has items with name, quantity, unit price, options and `ReadyNow bool` (only for stock items available now);
  - `StorePlacedView{Number string; Total, Deposit Money; ReadyBy CivilDate; TrackingURL string /* "" on replay */; Replayed bool; ContactEmail string}`;
  - `ClientOrderView`, rebuilt from `ClientOrderRecord`:

```go
type ClientOrderView struct {
	ID          shared.OrderID // only in the client area; the tracking answer leaves it out
	Store       ClientStore    // name, slug, logo photo id
	Number      string
	Steps       []TrackingStep
	Cancelled   bool
	AwaitingDeposit bool
	DeliveryDate *shared.CivilDate // nil while awaiting the sinal
	Handover    order.Handover
	Items       []ClientItem      // Name, Quantity, Options []string, State order.ClientState
	Total, Paid, BalanceDue, DepositDue shared.Money
	Linked      bool              // tracking answer: whether this order is in an account (never whose)
}
```

- **`Place`:** `RequireStore`, then one transaction:
  1. replay by key;
  2. `Settings.StoreDefaults`;
  3. `Catalog.StoreLines`;
  4. `Customers.ForStoreOrder(phone, name)`, the inproc adapter over the `store_customer` function, through the customer repository;
  5. build `NewSpec{Origin: OriginStore, Contact}` with the store's terms;
  6. `prepare`, with stock through `AvailableForStore` and capacity through `Repo.StoreStartedUnits`;
  7. compare `Expected` (`ErrQuoteChanged{Quote}`);
  8. `Repo.InsertFromStore`;
  9. history `created` (origin store);
  10. `events.Publish(order.Created)`;
  11. when `caller.Client` is set, `Repo.Claim(token, account)` and history `client_linked`.
  After commit it returns the tracking URL.
- **`Track`:** `RequireStore`, then `Repo.ClientByToken(token)`: `store_order_by_token`, then the client views by id. Unknown, malformed or another tenant gives `ErrTrackingNotFound`. The function looks up only the current tenant, so the answer is the same either way.
- **`Claim`:** `RequireStore` with a client, then `Repo.Claim`. `already_yours` is a success; `other_account` is `ErrClaimedByOther`. History `client_linked`.
- **Staff side:**
  - `ensureSourcing(ctx, o)` runs in `save` before `Update` when `o.HasPendingSourcing()`, through `Catalog.Sourcing`.
  - `UnlinkClient(ctx, id, version)` needs `order:manage`.
  - `View` gains `Origin`, `Contact`, `ClientLinked` and `SourcingPending`.
  - Hoje gains `NeedStoreOrder`, and the list filter gains `Origin`.
- **Repository additions** (`Repository`):
  - `InsertFromStore(ctx, *order.Order) error` refuses a staff scope, and writes orders, lines, items and history only;
  - `StoreStartedUnits(ctx, from, to)`;
  - `ClientByToken(ctx, token shared.Secret) (ClientOrderRecord, error)`;
  - `ClientOrders(ctx, page)`, `ClientOrder(ctx, id)`;
  - `Claim(ctx, token, account) (ClaimOutcome, error)` calls `store_claim_order`;
  - `UnlinkClient(ctx, order, account) (bool, error)` calls `staff_unlink_client`.
  - `Update` never writes `client_account_id`: the model keeps `<-:false`, which a test pins.
  - `UnlinkClient` rotates the tracking token in the same save (the domain does it) and returns the new link with its `wa.me` message (`UnlinkedOrder`).
  - **The authorless order.** The repository contract's "order with no user" becomes a real store page order (`testkit` `FromStore`), and `order.checkOrigin`'s admin branch then also requires a staff author (review of PR B; it waited for the origin column). `models.Order.toRecord` maps the `origin` column instead of assuming admin.
- **Tests:**
  - `TestPlace_StoreScopeOnly` (staff and system refused)
  - `TestPlace_StartsAwaitingDepositEvenWithBeforeDeposit`
  - `TestPlace_UnpublishedItemRefused`
  - `TestPlace_QuoteChanged`
  - `TestPlace_ExistingPhoneKeepsCustomerName`
  - `TestPlace_ReplayHasNoTrackingURL`
  - `TestPlace_LoggedInClaims`
  - `TestPlace_KitScramblerDate`
  - `TestQuote_StockReadyNowOnlyWhenAvailable`
  - `TestQuote_UsesStartedUnits`
  - `TestQuote_NoAssemblyOrMarginInView` (reflection)
  - `TestTrack_OtherTenantNotFound`
  - `TestTrack_AwaitingDepositHasNoDate`
  - `TestClaim_FirstWins`
  - `TestMyOrders_OnlyOwn`
  - `TestEnsureSourcing_OnDeposit`
  - `TestEnsureSourcing_OnRelease`
  - `TestUnlink_NeedsManage`
  - `TestToday_StoreOrderNeed`

### 3.7 `app/storefront` (step 7.9)

```go
type UseCases interface {
	Page(ctx) (PageView, error)                // published or not; unpublished → PageView{Published:false, Name, WhatsApp}
	Catalog(ctx, fits shared.AttributeValueID) (CatalogView, error) // published only (ErrNotPublished)
	Kit(ctx, id shared.KitID) (KitView, error)
	Quote(ctx, in apporder.StoreQuoteInput) (apporder.StoreQuoteView, error)
	Place(ctx, in apporder.StorePlaceInput) (PlacedView, error) // + Pix, the store's wa.me link; sends the confirmation
	Track(ctx, token shared.Secret) (TrackingView, error)       // + Pix when the sinal is unpaid; works unpublished
	Claim(ctx, token shared.Secret) (apporder.ClaimResult, error)
	Photo(ctx, id shared.PhotoID) (key string, err error)       // catalog photos when published; logo and cover always
	Head(ctx) (HeadView, error)                                 // title, description, image photo id, url
}
```

- **Ports:** `Pages` (portal `ForStorefront`), `Catalog` (PublicCatalog, PublicKit, StorePhoto), `Orders` (`apporder.ForStorefront`), `Store` (tenancy `StoreDefaults`: name, slug, WhatsApp), `Confirmations` (`SendOrderConfirmation(ctx, OrderConfirmation)`, fire-and-forget), `Links` (the `wa.me` builder).
- **`Catalog(fits)`** filters kits and items by the attribute value when one is given.
- **`Place`** sends the email to `Contact.Email` only; for a logged-in client the store app fills it from `/me`, so storefront never reads identity tables in a store scope.
  - It sends nothing on a replay.
  - It allows 3 emails an hour per recipient (`store-confirmation-email`).
  - The body carries neither the typed name nor the note.
- **Client outputs use `placed_contact` only,** never `customers.name`. `TestPlace_ExistingPhoneRevealsNothing` places an order with a stranger's phone and checks the answer, the email and tracking for the stored name.
- **Tests:**
  - `TestPage_Unpublished`
  - `TestCatalog_UnpublishedRefused`
  - `TestCatalog_FitsFilter`
  - `TestPlace_SendsConfirmationOnce`
  - `TestPlace_NoEmailNoSend`
  - `TestTrack_PixOnlyWhileDepositDue`
  - `TestPhoto_LogoWhenUnpublished`
  - `TestHead_Unpublished`
  - `TestViews_HaveNoInternalFields`, a reflection walk over every view type for `cost`, `margin`, `supplier`, `alert`, `expected`, `safety` and `assembly`

### 3.8 `app/clientarea` (step 7.9)

`Orders(ctx, page)` and `Order(ctx, id)` over `apporder.ForClients`, adding the store's name and logo from portal `ForClients`. `RequireClient`.

Tests:
- `TestOrders_StaffRefused`
- `TestOrder_NotOwnNotFound`

---

## 4. Adapters

### 4.1 `adapter/postgres` (step 7.11)

- **`portal_repo.go`:**
  - `Get` (no row gives a fresh `NewStorefront`);
  - `Save` (`INSERT … ON CONFLICT (tenant_id) DO UPDATE … WHERE version = ?`);
  - `Template` and `Templates` (`g:template:{key}` cached by the app, not here).
- **`identity_repo.go`:**
  - the client tables;
  - client families: `staffAudience` becomes a parameter, and every query names its audience;
  - login codes.
- **Order repository:**
  - `InsertFromStore` writes orders with `origin`, `placed_contact` and null `created_by`, then lines, items and history (no `RETURNING`). It writes no sourcing, progress or payments.
  - `ClientByToken`, `ClientOrders` and `ClientOrder` select only from `client_orders`, `client_order_items` and `client_order_payments`, plus the global workflow tables for client labels. The database refuses anything else to those scopes. That code lives in `order_client_reads.go`, one file, so review reads one place.
  - `StoreStartedUnits` calls `store_started_units`.
  - `Claim` calls `store_claim_order`.
  - `saveParts` writes sourcing for items that just stopped being pending.
- **`customer_repo.go`:** `ForStoreOrder(ctx, phone, name)` calls `store_customer`.
- **`inventory_repo.go`:** `StoreAvailable` calls `store_stock_available`.
- **Tenants:**
  - `tenancy_repo.go`: `TenantBySlugForStore(ctx, slug)` calls `store_tenant` in a scope with nothing set;
  - `SetNiche`.
- **Contract suites:**
  - `test/contract/portal_repository.go`
  - `client_accounts.go`
  - `login_codes.go`
  - `order_store_reads.go` (fake and Postgres: tracking by hash, another tenant, claim outcomes, the view's states)
- **Integration tests:**
  - `TestOrders_StoreInsertWritesNoStaffTable`
  - `TestOrders_FirstStaffSaveFillsSourcing`
  - `TestClientReads_SelectNoInternalColumn`: parses the SQL the repository sends through a GORM callback and checks each column against an allow-list

### 4.2 `adapter/auth` (step 7.10)

- `google.go`:
  - `NewGoogleVerifier(clientID string, jwks JWKSSource, clock)`;
  - `HTTPJWKS{URL; Client *http.Client; TTL}` fetches `https://www.googleapis.com/oauth2/v3/certs`, honours `Cache-Control: max-age`, and refetches on an unknown `kid` at most once a minute;
  - `golang-jwt` `ParseWithClaims` with `WithValidMethods([]string{"RS256"})`, `WithAudience`, `WithIssuedAt` and a leeway of 30 s, plus issuer in the two Google forms.
  - `testdata/` has a fake JWKS, and `NewFakeJWKS(t)` signs test tokens.
  - Amended in 7.10: the fake is `adapter/auth/googletest` (`NewFakeJWKS(t)` serves a JWK set over `httptest` and signs tokens). Its RSA keys are drawn at start, never committed: a private key in the repository would fail the gitleaks scan. A dev JWKS for `GOOGLE_JWKS_URL` is 7.12's (a dev-only signer built on the same package).
  - Amended in 7.10: the verifier also refuses `email_verified: false` with `ErrGoogleEmailUnverified`, on an otherwise valid token; the use case checks it again. A key set that can't be fetched is `shared.ErrUnavailable` (503), never `google_invalid`.
- `email_code.go`: `DeriveLoginCodeKey` derives from `AUTH_RESET_CODE_KEY` with a label (HKDF-style HMAC). No new secret.
- `adapter/redis` (amended in 7.10): `OneTimeTokens` under `g:ott:{purpose}:{hash hex}` with `GETDEL`, failing closed; `CodeSendLimiter` counts `client-email-code` by email (`redis.CodeSendRule`, 5 an hour) for both send paths, failing open. The handler of 7.12 counts only the per-IP half of that rule.
- **Tests:**
  - `TestGoogle_WrongAudience`
  - `TestGoogle_WrongIssuer`
  - `TestGoogle_Expired`
  - `TestGoogle_AlgNone`
  - `TestGoogle_HS256WithPublicKey`
  - `TestGoogle_UnknownKidRefetchesOnce`
  - `TestGoogle_UnverifiedEmail`
  - `TestTracking_GuessingIsConstantTime`: a lookup is by hash; the test asserts the handler path never compares tokens itself
  - `TestJWT_ClientTokenOnStoreRouteOnly` (with HTTP)

### 4.3 `adapter/notify` (step 7.10 for codes, 7.13 for confirmations)

- `smtp.go` gains `SendLoginCode` and `SendOrderConfirmation`, both on the reset code's goroutine with `WithoutCancel` and a timeout. pt-BR texts come from the design document.
- The confirmation body is built by a pure function, `orderConfirmationText(OrderConfirmation) (subject, body string)`. Its test asserts the body holds no supplier, cost, margin or alert word, and holds the tracking link.
- No email body is logged.

### 4.4 `adapter/inproc` (steps 7.8, 7.9, 7.13)

- `storefront_pages.go` (portal → storefront)
- `storefront_catalog.go`
- `storefront_orders.go`
- `order_store_catalog.go`, for `StoreLines` and `Sourcing`
- `order_store_customers.go`
- `stock_reserver.go` gains `AvailableForStore`
- `clientarea_orders.go`, `clientarea_stores.go`
- `portal_catalog.go`, for `HasPublished`, `EnsureCategories` and `EnsureField`
- `portal_tenancy.go`, for `SetNiche`
- `storefront_client_email.go`, identity → storefront

Each has a compile-time assertion and a test over fakes.

---

## 5. HTTP and contract (steps 7.1, 7.12, 7.13)

### 5.1 Middleware

- **`middleware/storefront.go`:**
  - `Storefront(resolver StoreResolver, baseDomain string, log)` reads `r.Host`, lower-cased and without the port.
  - The host must be exactly one label under the base domain. The label must not be reserved or `conta`, and must parse as a slug; otherwise `404 store_not_found`.
  - `resolver.Resolve(ctx, slug) (StoreRef{Tenant, Suspended}, error)` is cached in Redis for 60 s under `g:storefront:slug:{slug}`, with no invalidation (amended in 7.12): a suspension, made by SQL, reaches the store page within 60 s. No use case changes or frees a slug today; one that ever does must delete `g:storefront:slug:{old}` after its commit.
  - It sets `appshared.WithScope(ctx, Scope{TenantID, Store: true})`, the only place `Store` is set, and puts `StoreRef` in the context for the suspended check. A suspended store refuses every route but tracking.
- **`authn.go`:** `OptionalClient()` reads a bearer when present.
  - A `client` audience token is attached through `WithPrincipal`, which leaves the store scope as it is.
  - Any other audience, an invalid token or a denylisted one is `401`.
  - No header means anonymous.
- **`crossorigin.go`:** `CrossOriginSelf(baseDomain, log)` for `/auth/client/*` and `/api/v1/me/*` writes.
  - It requires exactly one `Origin`, equal to `https://` + Host (`http://` in development), and the Host must be a store host or `conta.{base}`.
  - It refuses a missing `Origin`.
  - It refuses `Sec-Fetch-Site` other than `same-origin` when present.
- **Tests:**
  - `TestStorefront_ResolvesSlug`
  - `TestStorefront_ReservedAndNestedHosts404`
  - `TestStorefront_SuspendedOnlyTracking`
  - `TestStorefront_PortStripped`
  - `TestOptionalClient_StaffTokenIs401` (the build plan's security box)
  - `TestOptionalClient_NoHeaderAnonymous`
  - `TestCrossOriginSelf_OtherStoreOriginRefused`
  - `TestCrossOriginSelf_AdminOriginRefused`
- **Amended in 7.12:**
  - `middleware.StoreHosts` holds the host rules both middlewares share: one label under `BASE_DOMAIN` that `tenancy.SlugPolicy.Parse` accepts (the reserved words and the admin and API host labels refused), or `conta.{base}`. The port is ignored and the name lower-cased. The `Storefront` constructor is `NewStorefront(resolver, hosts, log)`, with `Open()` for every store route and `EvenSuspended()` for tracking. A suspended store is `404 store_not_found`, like an unknown one. It refuses, as a 500, a request that already carries a scope or a caller, so it must run first.
  - `StoreResolver.Resolve(ctx, tenancy.Slug) (StoreRef, error)` is the port; `middleware.CachedStores` caches it for 60 s under `g:storefront:slug:{slug}` through `appshared.Cache`. An unknown slug is never cached, so a new store is found at once. 7.13 writes the resolver over `TenantBySlugForStore` and mounts it.
  - `OptionalClient` refuses, as a 500, a request without the store page scope, so a client principal never gets a scope of its own on a store route. `Authn.RequireClient()` guards `/api/v1/me` and answers closed problems.
  - The Origin is compared with the Host's name and the store hosts' scheme. Over https the Origin has no port. Over plain http (a local stack only), its port must be the Host's, unless a proxy dropped the Host's port (nginx's `$host`). `Sec-Fetch-Site: none` is refused too. `CrossOriginSelf` also checks the JSON `Content-Type`, which is the "AuthGuard" of 5.2: the staff `CrossOrigin` would refuse every store origin.
  - `CrossOriginConta` guards the two Google routes, which `conta.{base}` alone serves (`403` on a store host). With no `GOOGLE_CLIENT_ID` (a local stack) they are not mounted (`404`), and `auth.GoogleOff` refuses any token that reaches the use case. No dev JWKS signer is built: `googletest` stays test-only.
  - The client cookie's name follows `STORE_ORIGIN_TEMPLATE`'s scheme: `__Secure-encomendo_client` on `Domain={base}` over https, and `encomendo_client`, host-only, over http. `BASE_DOMAIN` is read from the template, and when set it must match it.
  - Client answers go through `respond.StoreError`, which drops `references` and `guard`; `respond.StoreNotFound` writes `store_not_found`. `/api/v1/me/orders` waits for `app/clientarea` (7.13): its view types come from PR E.

### 5.2 Routes

**Store** (`/api/v1/store`, behind `Storefront`, `OptionalClient` and `store-page` ByIP unless noted):

| Method and path | Operation | Notes |
| --- | --- | --- |
| `GET /page` | `getStorePage` | `StorePage`: published, name, words, colour, logo and cover URLs, sections, filter `{name, question, values}`, info, `whatsappUrl` |
| `GET /catalog?fits=` | `getStoreCatalog` | `404 store_not_published` |
| `GET /kits/{kitId}` | `getStoreKit` | |
| `POST /quote` | `quoteStoreOrder` | `store-quote` |
| `POST /orders` | `placeStoreOrder` | `Idempotency-Key`; `store-order` by IP and phone; honeypot `website`; `201 StorePlacedOrder` (`pix`, `whatsappUrl`, `trackingUrl` or none); `409 store_quote_changed` with `quote` |
| `GET /track/{token}` | `getStoreTracking` | `store-tracking`; `404 tracking_not_found` for every failure, the token's shape included |
| `POST /track/{token}/claim` | `claimStoreOrder` | client bearer required (`401`); `store-claim`; `200 {result}`; `409 claimed_by_other` |
| `GET /photos/{photoId}` | `getStorePhoto` | `302`, `Cache-Control: public, max-age=600`; `404` |
| `GET /head` | `getStoreHead` | `text/html` fragment, every value HTML-escaped; not in the OpenAPI JSON schemas, documented as text |

**Client auth** (`/auth/client`, behind `CrossOriginSelf`, `AuthGuard` and `Deadline`):
- `POST /email-code` (`202`)
- `POST /email-code/verify`
- `POST /google`
- `POST /refresh`
- `POST /logout`

The refresh cookie is `__Secure-encomendo_client` (`handler/clientcookie.go`). A body transport is not offered, since clients are web only.

**Me** (`/api/v1/me`, behind `authn.Require(client)`):
- `GET /me`
- `PUT /me` (`version`)
- `GET /me/orders` (cursor)
- `GET /me/orders/{orderId}`

**Admin** (`/api/v1/admin`):
- `GET /portal`
- `GET /portal/templates`
- `PUT /portal/template`
- `PUT /portal/look`
- `PUT /portal/sections`
- `PUT /portal/info`
- `PUT /portal/pix`
- `POST /portal/photo-uploads` and `PUT /portal/photos/{slot}` (`key` null removes it)
- `POST /portal/publish`
- `POST /portal/unpublish`
- `GET /portal/preview`, the store page and catalog shapes, published data, for a staff scope
- `GET /store-words`
- `POST /orders/{orderId}/unlink-client`

Order views gain `origin`, `contact`, `clientLinked` and `sourcingPending`. `listOrders` gains `origin`, and Hoje gains the kind `store_order`.

### 5.3 Problem codes (`respond/problem.go`)

- `404`: `store_not_found`, `store_not_published`, `tracking_not_found`, `not_on_store` (an item or kit no longer offered, with `errors[].field = lines[i]`).
- `409`: `store_quote_changed` (the body carries `quote`), `claimed_by_other`, `nothing_published`.
- `400`: `invalid_code` (with `attemptsLeft`), `code_expired`, `code_attempts`, `google_invalid`, `google_email_unverified`.
- `409`: `google_needs_email_code` (with `email` and the opaque `googleLink`; a code was sent), `not_linked`.
- Store, tracking, client sign-in and `/me` answers use the closed `StoreProblem` (security review of 7.1).
- `invalid` for the honeypot.

### 5.4 Visibility tests

- `TestStoreDTOs_NoInternalFields`: a reflection walk from every store, tracking and `/me` response type finds no field named or tagged `cost`, `margin`, `supplier`, `alert`, `atRisk`, `expected`, `safety`, `assembly`, `checkResult`, `history` or `createdBy`.
- `TestStoreResponses_AgainstOpenAPI`: every store, `/me` and `/auth/client` operation is validated against the contract with `additionalProperties: false`.
- `TestStoreSurface_RealServicesWithFakes`:
  - places an order on the store page with a supplier and a cost in the fakes;
  - makes it late;
  - reads tracking, `/me/orders` and the head fragment;
  - finds neither the supplier's name, the cost, "Pode atrasar" nor the expected date in any byte of the answers.
- `TestStoreHead_Escapes`: a store name with `<script>` and quotes.

### 5.5 Rate limits

The rules of ADR 0033 go in `ratelimit.go` and `Rules()`, and ADR 0021's table gains them. Per-phone and per-email limits run in the handlers, as `Auth.allowEmail` does, with `Pseudonyms.Phone` added.

### 5.6 API e2e (step 7.13)

`test/e2e/store_test.go`, against compose, with Host headers `{slug}.localhost`:
1. sign up a store, items, a kit;
2. publish;
3. quote;
4. place an order with no account;
5. track it;
6. staff record the sinal, and the sourcing appears;
7. the client verifies an email code (read from Mailpit's API) and claims the order;
8. `/me/orders` lists it;
9. a second account's claim is `409`;
10. staff unlink;
11. the second account claims.

---

## 6. Web

### 6.1 `packages/api` (step 7.15)

- `store.ts`: page, catalog, kit, quote, place (idempotency key), tracking, claim, all `anonymous` unless the client session is given.
- `clientAuth.ts`: email code, verify, google, refresh and logout, with the client session holder in memory and refresh on load.
- `me.ts`: profile and orders.
- `portal.ts`: every admin portal operation, and `storeWords`.
- `orders.ts`: `origin`, `contact`, `clientLinked`, `sourcingPending`, `unlinkClient`; `today.ts` gets the new kind.
- Types regenerated with `make api-types`.

### 6.2 `packages/storefront`, new (step 7.15)

The store page's presentational components, used by the store app and by the admin preview:
- `StoreHeader`
- `FitsStep`
- `KitCard`
- `KitDetail`
- `SwapSheet`
- `OptionsSheet`
- `ItemCard`
- `CartBar`
- `OrderSummary`
- `TrackingSteps`
- `TrackingItems`
- `PaymentBlock`
- `AboutStore`

They take props and emit events. They never call the API. `palette.ts` holds the ten swatches' hex values, with a test that each one is AA with white.

### 6.3 Store app (steps 7.16, 7.17)

```text
apps/store/src/
  main.ts (site from the Host, router, pinia), router.ts (/, /kits/:id, /monte, /pedido, /finalizar, /pedido-feito, /p/:token, /entrar, /minhas-encomendas)
  stores/page.ts, stores/cart.ts (lines, quote on every change, debounced 300 ms), stores/client.ts (session)
  features/kits/, features/monte-o-seu/, features/checkout/, features/tracking/, features/login/, features/minhas-encomendas/
  sections/KitsProntos.vue, MonteOSeu.vue, AcompanharPedido.vue
```

- **The cart** is kept in `sessionStorage` per store. The confirmation (number, link) is kept in `sessionStorage` too, so a reload of "Pedido feito" still shows the link. It is never kept in `localStorage`.
- **Google:** the Identity Services script loads only on `conta.{base}/entrar`, from `accounts.google.com/gsi/client`. Store hosts never load it: their button links to `conta.{base}/entrar?volta=…` (section 7). It is the one third-party script, and only the `conta` host's CSP allows it.
- **`conta.{base}`** opens Minhas encomendas and Entrar only.
- **The CSP on store hosts** (nginx default server):
  - `default-src 'self'`;
  - `img-src 'self' data:` plus the storage public host;
  - `script-src 'self'`;
  - `connect-src 'self'`.
  - The `conta` host adds `https://accounts.google.com/gsi/client` to `script-src`, and `https://accounts.google.com` to `frame-src` and `connect-src`.
  - `volta` is checked against the store host pattern before redirecting.
- **Tests:**
  - Vitest per store and component, with MSW;
  - `apps/store/e2e` mock specs at 390 × 844 and desktop: `store-order.mock.spec.ts`, `store-tracking.mock.spec.ts`, `store-login.mock.spec.ts`.

### 6.4 Admin (steps 7.18, 7.19)

- `features/portal/`:
  - `PortalView.vue` with tabs;
  - `TemplateTab`, `LookTab` (photo upload reuses catalog's composable), `SectionsTab`, `InfoTab`, `PixTab`;
  - `PortalPreview.vue`, the `packages/storefront` components at 390 px inside a phone frame, fed by `GET /portal/preview` merged with the unsaved form;
  - `store.ts`.
- The menu entry "Página da loja" (`portal:write`), and routes `pagina-da-loja`.
- `words.ts` replaces `niche.ts`: a Pinia store loaded with the session's store from `GET /store-words`, falling back to Genérico. Every `niche.montagem` use moves to it.
- `pedidos`:
  - the badge "Da loja" and the filter;
  - the order screen's store block, "Desvincular", and the sourcing-pending note;
  - the new history kinds.
- `hoje`: the `store_order` need.
- Tests: Vitest; Playwright mock `portal.mock.spec.ts` at desktop and phone; the real-stack specs in 7.20.

---

## 7. Deploy (step 7.14)

- **`deploy/caddy/Dockerfile`:** `caddy:2-builder` with `xcaddy build --with github.com/caddy-dns/cloudflare@<pinned>`, then `caddy:2-alpine`. `release.yml` builds and pushes it. That's a workflow edit, so it waits for the user's yes, and the step writes it in its PR description.
- **`Caddyfile`:** a site `*.{$BASE_DOMAIN}, {$BASE_DOMAIN}` with `tls { dns cloudflare {env.CLOUDFLARE_API_TOKEN} }` proxies to `web:8080`. The admin and API sites stay as they are, and specific names match first.
- **`nginx.conf.template`:**
  - `ssi on; ssi_types text/html; ssi_silent_errors on;` only in the default server's `location = /index.html`;
  - the store CSP of 6.3;
  - `proxy_set_header Host $host` already holds for the SSI subrequest;
  - the log mask hides `/p/{token}` and `/track/{token}` (the store API path, `/api/v1/store/track/`). A config test runs `nginx -T` and feeds both through the `map` in a container.
- **Compose:**
  - `BASE_DOMAIN` (`localhost` in dev), `GOOGLE_CLIENT_ID` (empty in dev means the fake JWKS at `GOOGLE_JWKS_URL`);
  - Mailpit already takes the client emails.
  - The e2e helper reads codes from Mailpit's API.
- **`prod.env.example`:** `BASE_DOMAIN`, `CLOUDFLARE_API_TOKEN`, `GOOGLE_CLIENT_ID`, and a note that the R2 bucket stays private.
- **`deploy/README.md`:** a section "Store pages", covering the Cloudflare token's scope (Zone, DNS, Edit, one zone), the Google client (authorized JavaScript origins: every store host is a wildcard Google does not accept, so Google sign-in uses the redirect-free button on `conta.{base}` only, and store pages open `conta.{base}/entrar?volta=…` for Google), and the wildcard DNS record.

**Google and wildcard origins.** Google Identity Services takes no wildcard JavaScript origin. So on a store page, "Continuar com o Google" opens `https://conta.{base}/entrar?volta={store page url}`, which signs in and returns. The shared cookie then gives the store page its session on refresh. The email code works on every host directly. The design document's wording holds; only where the Google button renders changes.

---

## 8. Hand-offs and risks

- **The store functions are the new trusted surface.** `tenancy-security-reviewer` reads each one in 7.5 and again in 7.11. Any new one needs an ADR 0033 amendment.
- **Sourcing at the first staff save.** A staff read of a pending store order shows no supplier. If owners want the margin before the sinal, a staff "provisional" read through the catalog is a later addition, not M7.
- **A replayed checkout has no link** (ADR 0033).
- **M8:** the load test of store page reads, the e2e across all clients, the outbox relay (still no consumer: the confirmation email is sent after commit).
- **Not in M7:**
  - default sourcing per category from a template;
  - sample kits;
  - client cancellation;
  - a client-visible history.
