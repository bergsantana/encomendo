# 0033 — Milestone 7 store page model: public writes, store functions, client reads, client accounts, photos, meta tags

- Status: proposed (the points marked "(user)" were answered on 2026-11-28; the rest was settled while planning milestone 7)
- Date: 2026-11-28
- Amended by ADR 0036 (store styles).
- Amended by ADR 0034 (2026-11-29): staff emails are ASCII only too. `identity.ParseEmail` itself refuses non-ASCII, and `ParseClientEmail` is gone.

## Context

Milestone 7 opens the product to clients (`docs/plans/m7-store-page.md`). A client opens `{slug}.encomendo.com.br`, builds an order, pays the sinal and follows it, without an account. Optional client accounts read their orders from every store. ADR 0023 already answered the open questions: payments by hand, a Vite SPA with server-set meta tags, subdomains only, presets only, and Google sign-in in M7.

The earlier milestones built every table for staff and left these traps (ADR 0030, ADR 0031, ADR 0032, and the hand-offs in `docs/plans/m5-code-design.md` and `m6-code-design.md`, section 7):

- **The store page scope** is a tenant with no user. Every write path refuses it:
  - `authz.Require` in the use cases;
  - `hasStaff` in the order repository;
  - the staff-only RLS tier on `order_item_sourcing`, the stock tables and purchasing;
  - `system_or_staff` on `order_item_progress`.
- **`tenant_isolation` is `FOR ALL`** on `orders`, `order_lines`, `order_items`, `payments` and `customers`. At the database level, a store page scope may read every customer and update or delete any order row. Only app code stops it.
- **Client projections.** Reading `order_items.expected_date`, `check_result` or the raw status gives away the supplier's date and "Pode atrasar". `order_status_history`, progress, marks and jobs are staff wording.
- **Availability and capacity.** The stock tables and `order_item_progress` are invisible to a store page scope. So a store page quote would promise stock it can't see and count no started units.
- **Nothing looks up a store by its slug.** RLS on `tenants` shows a row only inside its own scope or to its members.
- **Owner and table rights.** `encomendo_owner` owns the tables, and FORCE RLS holds it to the policies too.
- **The `/auth` origin check** accepts only the admin origin. The refresh cookie is `__Host-`, which can't be shared across subdomains.
- **Photos** are signed per admin caller. Receipts share the bucket under `t/{tenant}/receipts/`.
- **The tracking token** exists in plain only in the answer that issued it.

## Decision

### The user's answers

- **Sinal (user):** the confirmation shows the deposit and the store's **PIX key**, with a copy button, and a `wa.me` button to the store carrying the order number. Staff record the deposit by hand, as today.
- **Store page orders always wait for the sinal (user).**
  - They start at the first status of `awaiting_deposit`.
  - Nothing is bought, reserved or queued until staff record the sinal or the owner releases the order.
  - "Liberar compras antes do sinal" applies only to orders made by staff.
- **Spam (user):** rate limits per IP and per phone, and a honeypot field. No third-party challenge.
- **Entrega (user):** the client picks Entrega and types an address, or picks Retirada.
  - Entrega shows "Frete a combinar".
  - Staff add the Frete before the sinal.
  - The sinal shown leaves the frete out.
- **Templates (user):** Genérico, Motos, Energia solar and Móveis planejados, as data.
  - Applying one sets the words and the store page look.
  - It adds the template's categories and its "Serve em" field only when they are missing. It never renames or removes anything.
  - It shows the suggested status list without applying it, and creates no sample kits.
- **Publish (user):** the page reads "Loja em preparação" until the owner publishes it. A switch takes it offline again.
- **Brand colour (user):** one of ten named palette swatches, each AA with white text.
- **Stock on the store page (user):** the quote learns only yes or no, for the cart's own quantity ("Pronta entrega"), and is rate-limited. The promise is set again at the sinal, as for every order.
- **Client emails (user):** one confirmation after placing an order, when the client typed an email or is logged in. Nothing else goes out automatically.
- **Unpaid orders (user):** never cancelled automatically. Hoje lists store page orders waiting for the sinal.
- **Tracking words (user):**
  - a reserved stock item reads "Separado para você";
  - a bought item reads "A caminho", then "Pronto";
  - an in-house item reads "Em produção", then "Pronto".
- **"Serve em" first (user):** when the store marks a field "Filtro da página", the page opens by asking for it. The client can skip it.
- **Store information (user):**
  - a short description (also the `og:description`);
  - the WhatsApp button;
  - the pickup address;
  - opening hours;
  - up to five fields of the store's own, each a title and a text.
- **Claiming an order (user):** the first claim wins. The store can unlink it from the order screen.

### Which context depends on which

There is no cycle:

```text
adapter/http ──► app/storefront ──Pages──────► inproc ──► app/portal
                        ├──Catalog────► inproc ──► app/catalog   (PublicCatalog, photos)
                        ├──Orders─────► inproc ──► app/order     (ForStorefront)
                        └──Confirmations (mail) ──► adapter/notify
adapter/http ──► app/clientarea ──Orders (ForClients) ──► inproc ──► app/order
adapter/http ──► app/portal ──Catalog (seed) ──► inproc ──► app/catalog
app/order ──Catalog.StoreLines──► inproc ──► app/catalog
app/order ──StockReserver.AvailableForStore──► inproc ──► app/inventory
```

- `app/order` stays the only writer of orders. A store page order is made by `apporder.ForStorefront.Place`, the same build, price and date code as `Create`. ADR 0030 asked for exactly one implementation.
- `app/order` knows nothing of portal or storefront. The confirmation's PIX key and the email come from `app/storefront`, after the order commits.
- `app/portal` writes storefront settings only. It seeds the catalog through `appcatalog`, never through its tables.

### The store page scope, marked in the database

The store page is the first scope anyone on the internet gets, for any store they choose, just by picking the Host. "A tenant and no user" is not enough to fence it in.

- **The same scope elsewhere.** Invitation preview and acceptance, and tenant creation, use that scope too. Under `FOR ALL tenant_isolation` it may:
  - insert memberships;
  - rewrite invitations;
  - update settings and the catalog;
  - read every staff and client email in the global identity tables.
- **So the store page scope is marked.**
  - `appshared.Scope` gains `Store bool`. Only the `storefront` middleware sets it, and `Scope.Validate` refuses it with a user, a client account or `System`.
  - The TxManager sets `app.store` (`'on'` or `''`) on every transaction, as it sets `app.system`. `0021` adds `current_is_store()`.
- **A deny-by-default fence.** Every table outside an allow-list gets an `AS RESTRICTIVE` policy `USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())`.
  - The global identity tables (`users`, `client_accounts`, `client_identities`, `client_login_codes`, `password_reset_codes`, `refresh_families`, `refresh_tokens`) get RLS for the first time, with only that policy, so nothing changes for any other scope.
  - The allow-list:

| Table | The store page scope may |
| --- | --- |
| `tenants`, `tenant_settings`, `storefronts`, `templates` (global), `status_workflows` and `workflow_statuses` (global) | read |
| `categories`, `attributes`, `attribute_values`, `items`, `item_attribute_values`, `customization_options`, `kits`, kit tables, catalog `photos` | read |
| `orders`, `order_lines`, `order_items` | insert a new store order, and nothing else (below) |
| `order_status_history` | insert `created` and `client_linked` entries on an order made in the same transaction |
| `outbox_events` | insert |
| `order_counters`, `idempotency_keys` | read, insert, update |

  - Every other table is refused, the stock and production tables included: the store page reaches them only through the store functions.
  - An RLS test walks `pg_class` and checks that a store scope can't write any table outside the list, nor read any table the list doesn't name.
- **`authz.RequireStore(ctx) (StoreCaller, error)`** accepts only a scope with `Store` set, with no principal or a client principal, and refuses a staff or system principal. Every `ForStorefront` method calls it. A staff preview of the store page uses admin routes.
- **Client bearers on store routes.** Store page routes accept only a client bearer, and only where it matters. A backoffice token there is `401`, never read as a client (the build plan's security box).
- A client principal attached on a store page never changes the scope: `authz.WithPrincipal` already leaves a tenant scope alone.

### Writes from the store page: a new order only, and store functions

**Orders.** `0021` replaces `FOR ALL tenant_isolation` with one policy per command on `orders`, `order_lines`, `order_items` and `payments`. `SELECT` is by tenant, outside a store scope. `UPDATE` and `DELETE` are staff only, and `payments` is staff only for every write. In a store scope, `INSERT` is allowed only for a brand-new store order:

- **`orders`:**
  - `origin = 'store'`, no `created_by`, no `client_account_id`;
  - the status is the first `awaiting_deposit` status of its workflow;
  - no release, no confirmed deposit, no freight, no discount, not cancelled.
- **`order_lines`, `order_items`:**
  - the parent order passes `store_order_is_new(order_id)`: a store order inserted by this same transaction (`xmin = pg_current_xact_id()`);
  - items start at `to_buy` or `planned`, with no check and no arrival.
- So a store scope can't add to another client's order, can't change one, and can't make an order that shows up in Compras.
- That closes the M5 hand-off on `SET NULL` cascades.

**Customers.** `customers` and `customer_addresses` become staff-only (a tenant and a user) for every command. The worker reads none (checked in review). The store page never reads a customer.

**Store functions.**

- Where the store page needs one fact from a table it may not touch, a `SECURITY DEFINER` function answers that fact and nothing more.
- **Their owner.** The functions, and the client views below, are owned by a dedicated `NOLOGIN` role, **`encomendo_store_fn`**, never by `encomendo_owner`.
  - It holds only column grants for what they read and write.
  - Its RLS policies are written `TO encomendo_store_fn`, each limited to the current tenant (or account) and to its command.
  - Like `encomendo_platform`, it is created outside migrations: in `deploy/postgres` locally and in CI, once by the user in production.
  - `encomendo_owner` is granted it `WITH INHERIT FALSE`, only so migrations can hand it objects.
- **Each function:**
  - has `SET search_path = pg_catalog, public, pg_temp`;
  - returns a scalar;
  - refuses to run unless `current_is_store()` (`store_tenant`, which runs before any tenant is known, requires an empty scope instead);
  - takes no tenant as a parameter.

| Function | Answers | Reads or writes |
| --- | --- | --- |
| `store_tenant(slug)` | the store's id and state (`active`, `suspended`), or no row | `tenants (id, slug, status)` |
| `store_customer(phone, name)` | the customer id for this WhatsApp phone; a new customer when none. An existing customer's name is never changed. Retries the insert-or-select once under a race | `customers (id, tenant_id, whatsapp_phone, name)` |
| `store_stock_available(item, choice_key, quantity)` | yes or no, for a quantity of 1 to 99, without a lock; false unless Estoque is on and the item is published, unarchived and of origin Estoque | `stock_*`, `items`, `tenant_settings` |
| `store_started_units(from, to)` | units started in the store between two days (at most 7 days apart) | `order_item_progress` |
| `store_order_by_token(token)` | the order id for a plain tracking token, hashed inside with `pgcrypto`, in the current store | `orders (id, tenant_id, tracking_token_hash)` |
| `store_claim_order(token, account)` | `claimed`, `already_yours`, `other_account` or `not_found`; sets `client_account_id` only when it is null; refuses a null account | `orders (id, tenant_id, tracking_token_hash, client_account_id)` |
| `staff_unlink_client(order, account)` | unlinks when the order is linked to that account; needs a staff scope | `orders (id, tenant_id, client_account_id)` |
| `store_order_is_new(order)` | the RLS helper above | `orders` |

**The client account column.**
- The app role loses every write on `orders.client_account_id`. The 0013 insert grant already leaves it out.
- A trigger refuses any change to it unless `current_user = 'encomendo_store_fn'`, which inside a definer function is its owner. So only `store_claim_order` sets it and only `staff_unlink_client` clears it.
- The repository's `Update` never writes the column, so a staff save can't undo a claim made meanwhile.
- The account id `store_claim_order` gets comes from a verified client token.

**The tracking hash.** The app role reads `orders` through a column grant that leaves out `tracking_token_hash` (7.5 first checks that nothing reads it). Lookups go through `store_order_by_token` and `store_claim_order`, which take the plain token.

### A store page order

- `orders` gains `origin` (`admin` or `store`) and `placed_contact` (`jsonb`: the name, email and note the client typed).
  - The customer is matched by phone only and keeps its stored name.
  - **No client-facing output ever uses `customers.name`:** the confirmation, the email, tracking, the `wa.me` texts and `/me` use `placed_contact` only, so typing a stranger's phone reveals nothing. Staff screens show the typed name and flag it when it differs from the stored one.
  - The order keeps its own delivery address (ADR 0030: no customer facts and no stored address in the answer).
- It starts at the first `awaiting_deposit` status. `Purchasable` ignores `PurchaseBeforeDeposit` for a store order (user).
- **The sourcing snapshot waits for staff.** `order_item_sourcing` is staff-only, so a store page order is inserted without it.
  - The first staff save of the order (the sinal, a release, a change) takes the snapshot from the catalog, through the catalog port, in that save's transaction.
  - Until then the order screen says "Fornecedor e custo são fixados no sinal."
  - Its cost is the catalog's cost at that save, which is the moment the store commits. That's the same cost a staff order takes when it is made.
  - Purchasing reads orders only after release, which is always a staff save.
- **The client sends no terms.** Deposit percent and time zone are the store's; assembly days and safety margin are what a staff order of the same lines takes (a kit's own days, else the store's; amended by 0022 in step 7.11); freight is null ("a combinar"). The request carries the total and ready date the client saw. If either changed, the answer is `409 store_quote_changed` with the new quote.
- **The lines are public only.** `appcatalog.StoreLines` reads only published, unarchived items and kits, and published alternatives (ADR 0027 D1). It reads no supplier and no cost (`items.ready_days`, ADR 0025).
- **Idempotency.**
  - `Idempotency-Key` is required, per tenant as today. The request hash includes the client account when one is logged in.
  - Store page keys are namespaced: `s:` and the SHA-256 of the client's key in base64url. 0022's restrictive `store_own_keys` lets a store page scope read, write and delete only keys of that shape, so it never sees the staff's keys (step 7.11).
  - The tracking token can't be shown again. So a replay answers the order's number, totals and the PIX block, without the tracking link.
  - The confirmation then asks the client to get the link from the store. A logged-in client finds the order in Minhas encomendas.
- **History** gets a `created` entry with `origin: store`, written without `RETURNING`, as 0013 planned. New kinds: `client_linked` and `client_unlinked`.
- **Hoje** gets a new need, `store_order`: a store order waiting for the sinal. After 3 days it becomes the existing `awaiting_deposit` need ("Aguardando o sinal há {n} dias").

### Client reads: views the database restricts

- Tracking, Minhas encomendas and the order detail are built from `apporder.ClientOrderRecord`. That's a read model, never the aggregate, so nothing that restores an order runs in a client or store page scope.
- It holds:
  - the store name and logo;
  - the number;
  - the workflow version and the status key, mapped to the client labels;
  - the promise, or "aguardando o sinal" before it;
  - whether the order is cancelled;
  - the handover, with the pickup address for Retirada;
  - its lines and items: name, quantity, option labels and a **client state**;
  - total, paid and balance due.
- **The database restricts the columns**, not only app code.
  - `0021` drops 0013's `client_read` policies on `orders`, `order_lines`, `order_items` and `payments`.
  - Clients and the store page read orders only through three views, owned by `encomendo_store_fn` (not `security_invoker`, with `security_barrier`): `client_orders`, `client_order_items` and `client_order_payments`.
  - Each view selects only the allowed columns and filters rows itself:
    - in a client scope, the account's orders;
    - in a store scope, the store's orders.
    - The app looks a tracked order up by `store_order_by_token`.
- **What the views carry:**
  - `client_orders`: id, tenant, number, the workflow and status key, the phase's "cancelled" and "awaiting the sinal", the promise, the handover, the totals' parts, and the deposit due;
  - `client_order_items`: line, position, the snapshot's name, quantity and option labels, and `client_state` (`waiting`, `reserved`, `in_production`, `ready`), computed by a `CASE`;
  - `client_order_payments`: sums of payments that are not voided, by kind.
  - None carries:
    - `expected_date`, `check_result` or the raw status;
    - an address, `placed_contact`, the customer or the tracking hash;
    - who recorded a payment, or a void reason;
    - `safety_margin_days` or `assembly_days`.
  - An integration test pins the `CASE` to the domain's `order.ClientState` for every status and phase.
- **In a store scope** the views show client-safe data of every order of that store (numbers, item names, totals; no person). The tracking token is what keeps one client from another at the app level, and that's the accepted residue.
- Client scope reads of `tenants` (name, slug) and `storefronts` (logo) get a `client_read` policy: rows of stores where the account has an order.
- **Amended in step 7.11 (0022):** `client_orders` also carries the store's PIX key (`store_pix_kind`, `store_pix_value`, `store_pix_receiver`) and its WhatsApp number (`store_whatsapp_phone`), so Minhas encomendas answers as the tracking page does: the key while the sinal is due, and "Falar com a loja". This opens nothing new: anyone who places an order there is shown the key and its receiver, and the number is the store's public WhatsApp. `encomendo_store_fn` reads `tenant_settings` in a client scope only for stores where the account has an order (`store_fn_client_read`). The store page's tracking answer still reads both from the portal, never from the view.
- No client projection reads:
  - `order_status_history`;
  - `order_item_sourcing`;
  - `order_messages`;
  - `order_item_progress`, `order_alert_marks`, production or stock tables.
- `NewTrackingView(*order.Order, …)` is removed.

### Availability and capacity on the store page

- `inventory.ForStorefront.AvailableForStore` calls `store_stock_available` once per stock item of the cart. The choice key is `inventory`'s domain key. It needs a store page scope, and its endpoint is rate-limited with the quote.
- **The residue.** A yes or no over quantities 1 to 99 still reveals the exact count by binary search, in about 7 quotes per item. The `store-quote` limit (120 per 10 minutes per IP) slows that but doesn't stop it. The user accepted the yes or no (Q9), and this ADR records what it costs.
- The capacity plan's started units come from `store_started_units`, so a store page quote plans like staff do (M6 hand-off, N3).
- A store page quote never shows the assembly days or the safety margin apart: only the ready-by date.
- **The residue.** A kit's `totalDays` less its slowest item's `readyDays` gives its assembly days plus the safety margin. The store page shows the item days ("Pronto em até") on purpose, so this stays; the split is never shown.

### Client accounts

- **Email code.**
  - Six digits, valid 10 minutes, 5 wrong attempts per code, as the reset code.
  - Two budgets:
    - 10 wrong attempts per email and client IP in 24 hours;
    - a ceiling of 50 per email from any IP, so one attacker can't lock the real owner out for a day.
  - Stored in `client_login_codes` as an HMAC keyed by the server's code key over email and code.
  - Asking for a code always answers `202`, at the same speed, so no account can be found by email.
  - **No residue left (amended in 7.6).** `google_needs_email_code` answers every email Google doesn't vouch for, with or without an account, so it tells no one whether the email has one. The code it sends counts against the email's send limit: one `CodeSendLimiter` port checked by both send paths in the use case (7.10 builds it over Redis, 7.12 wires it).
- **Google.**
  - Google Identity Services accepts no wildcard JavaScript origin, so the Google button renders only on `conta.{base}`.
  - On a store page, "Continuar com o Google" opens `conta.{base}/entrar?volta={store page URL}`. That page signs in and returns. The shared client cookie then gives the store page its session on its next refresh.
  - The `volta` URL, parsed as a URL, must be `https:` with no user or password and no port in production. Its host must be exactly `{slug}.{base}`, with a valid, unreserved slug other than `conta`. It never carries a token.
  - The email code works on every host directly.
  - The page sends the ID token from Google Identity Services.
  - `adapter/auth/google.go` checks it with `golang-jwt` (already a dependency) and a JWKS client written on the standard library, with a 1-hour cache:
    - signature RS256 against Google's keys;
    - `iss` is `accounts.google.com` or `https://accounts.google.com`;
    - `aud` is the configured client id;
    - `exp` and `iat`;
    - `azp` when present;
    - the `nonce` the server issued for this sign-in, single use, held 10 minutes in Redis;
    - `email_verified`.
  - The account is found by Google `sub`. With no Google identity yet:
    - **A trusted email links.** An email Google vouches for (`@gmail.com`, or a token with an `hd` claim) that already has an email identity links to that account.
    - **Any other email asks for a code first**, whether or not it has an account (security review of 7.6). It needs one email code before anything is linked or created: the answer is `google_needs_email_code`, and a code is sent to that email. Without the code, whoever holds a Google account on an address they no longer control (an old work or ISP mailbox) could sign up first and own the real owner's account from then on.
    - A trusted email with no account gets a new account with both identities; an untrusted one gets it from `verifyClientEmailCode` with the `googleLink`.
  - The `googleLink` that finishes the linking is an opaque, single-use server token held 10 minutes. It is bound to the Google account and to the email, and is never the Google account's id. Otherwise anyone could verify their own email while naming someone else's Google account (security review of 7.1).
  - Dev and tests verify against a fake JWKS (ADR 0023).
- **Session.**
  - The access token is `aud: client`, 15 minutes, with no `tid`, kept in memory by the store app.
  - The refresh family is `audience = 'client'` with the account id, rotated as staff families are (ADR 0013).
  - The cookie is `__Secure-encomendo_client`:
    - `Domain` is the base domain from `STORE_ORIGIN_TEMPLATE`;
    - `Path=/auth/client`, `HttpOnly`, `Secure`, `SameSite=Strict`, since all store hosts are the same site.
    - In development it is host-only on plain HTTP, so a login holds for one store host.
  - Staff refresh cookies don't change.
  - *Amended in step 7.12:*
    - The browser sends the cookie to every name under the base domain on `/auth/client/*`, so **every name under `BASE_DOMAIN` is served by our own proxy**. No third-party CNAME (status page, docs, marketing) and no dangling DNS record may sit under it: a page there could read the cookie on its own host and take every visitor's client session. The API refuses those hosts (`CrossOriginSelf`), and 7.14's Caddy answers `/auth/client/*` only on `{slug}.{base}` and `conta.{base}`.
    - The cookie's name follows the store template's scheme: the `__Secure-` one on `Domain={base}` over https, the plain host-only one over http, which only a local stack uses.
    - The per-email limit of `verifyClientEmailCode` counts before the code is checked, so whoever knows a client's email can keep new sign-ins to it refused while they keep trying, as ADR 0021 accepts for staff login. A signed-in client stays signed in: refresh is limited per IP only.
    - On a local stack, when a proxy drops the Host's port (nginx's `$host`), the origin check accepts any port of the same `http://` name. Accepted for local stacks, which the configuration allows only in development.
- **Routes:**
  - `/auth/client/email-code`, `/auth/client/email-code/verify`, `/auth/client/google`, `/auth/client/refresh` and `/auth/client/logout`;
  - `/api/v1/me`, `/api/v1/me/orders` and `/api/v1/me/orders/{orderId}`.
  - The origin check of these routes (`CrossOriginSelf`):
    - requires exactly one `Origin` header, equal to the request's own origin, with a host that is a store host or `conta.{base}`;
    - refuses `Sec-Fetch-Site` other than `same-origin`.
    - Clients are web only, so a request with no `Origin` is refused. `SameSite=Strict` doesn't separate store hosts, which are all one site.
- **Linking:**
  - at checkout when logged in, in the order's transaction;
  - later with `POST /api/v1/store/track/{token}/claim` and a client bearer.
  - Both go through `store_claim_order`. The first claim wins (user).
  - `POST /api/v1/admin/orders/{id}/unlink-client` unlinks (`order:manage`), through `staff_unlink_client`.
  - **Unlinking replaces the tracking link,** and the answer carries a `wa.me` message to send the new one. Whoever claimed by mistake held the old link and could claim again at once, since the first claim wins (security review of PR B).
  - **Client emails are ASCII only** (`identity.ParseClientEmail`). Go's and Postgres' case folding turn some non-ASCII letters into ASCII ones (the Kelvin sign into "k"), so a look-alike address could share a code and an identity with a real one (security review of PR B). Staff emails parse as before; the same check for them is a follow-up.
  - **Refresh families carry their audience strictly.** A family that is neither clearly staff nor clearly client has none, and refresh and logout refuse a family of the other audience before any write (7.6).
  - **Tracking paths** stay under `/track/` and `/p/`, which the nginx log mask already hides. A config test feeds both through the mask.
  - Linking never touches `customers` (architecture 4.2).

### The portal

- `domain/portal`:
  - `Storefront`: template key, palette key, logo and cover photo keys, sections, the filter field, information, PIX key and receiver name, `published_at`, version;
  - `Template`: key, name, words, categories, the "Serve em" field with values, the suggested workflow;
  - the palette, the PIX key rules (CPF and CNPJ check digits, email, `+55` phone, random key as a UUID), and the information limits.
  - The slug and its reserved words stay in `domain/tenancy`, where they live since M2. The architecture's `portal/subdomain.go` is not written, and the reserved list grows by the hosts M7 uses.
- `templates` is a global table with seed rows (cached under `g:template:*`). `storefronts` is one row per store, with sections and information in `jsonb`; architecture section 7's `storefront_sections` table is dropped for it.
- A template's default sourcing per category is kept in its data but not applied: catalog categories have no default sourcing. The item form keeps its own default.
- **Words.** `GET /api/v1/admin/store-words` (any staff role) and the store page's `GET /store/page` carry the template's words. The admin's `niche.ts` becomes the Genérico fallback.
- **The preview** in the builder renders the store page's own components (a shared package, `web/packages/storefront`) from admin reads. It works in the Android shell with no cross-origin frame.
- **Publishing:**
  - needs at least one published item or kit;
  - an unpublished store answers only `GET /store/page` (`published: false`);
  - tracking, claims and branding photos work whether published or not, because staff orders already carry tracking links since M4.
  - A suspended store (ADR 0022) answers `404 store_not_found` on every store route but tracking and its claim (following an order placed is never cut by a suspension).

### Photos

- `GET /api/v1/store/photos/{photoId}` answers `302` to a signed GET of 1 hour, with `Cache-Control: public, max-age=600`. It does so only for:
  - a photo of a published, unarchived item or kit of this store;
  - the store's logo or cover.
  - Anything else is `404`, which closes the build plan's "unpublished or archived item" box.
- The decision is read from the cached store catalog and page, so a photo costs no extra query.
- Store page view types carry these relative URLs. Receipt photos never have a public path, and the bucket stays private.
- An archived or unpublished item's photo can stay reachable for up to about 70 minutes: the 10-minute cache plus the 1-hour signature already handed out.

### Meta tags

- The store app's `index.html` has an nginx SSI include, `<!--# include virtual="/api/v1/store/head" -->`, in `<head>`. The default nginx server turns on `ssi` for `index.html` only.
- The API answers an escaped HTML fragment from the cached page:
  - `<title>`, `description`, `og:title`, `og:description`, `og:url`;
  - `og:image`, the cover or the logo, as an absolute photo URL.
  - An unknown or unpublished store gets Encomendo's own tags.
  - `og:url` is built from the resolved slug, never from the raw Host.
  - On a rate limit or a failure the API answers the default fragment, never an error, and nginx has `ssi_silent_errors on`.
- No server rendering (ADR 0023).

### The confirmation email

- It goes to whatever address the client typed. So it:
  - is rate-limited per recipient (3 per hour per address);
  - carries neither the typed name nor the note;
  - holds only the number, the items, the totals, the PIX key and the tracking link.
- A mistyped address hands a stranger the link, and the first claim wins. In that case the store unlinks.
- For a logged-in client the store app fills the email from `/me`, so storefront never reads the identity tables in a store scope.
- **The residue (security review of 7.9).** The limit counts the email's canonical key, so a `+tag` or Gmail's dots reach one inbox under several keys; the store page's per-IP limit still applies. `confirmationEmail` in the answer also tells whoever typed an address whether that address has had 3 emails this hour from any store; probing uses the allowance up, so the oracle is weak and accepted.

### Delivery

- Caddy is built with `xcaddy` and `github.com/caddy-dns/cloudflare` (`deploy/caddy/Dockerfile`). It serves `*.{BASE_DOMAIN}` with a DNS-01 certificate, proxying to the web container, whose nginx proxies `/api` and `/auth` as today.
- Production needs a Cloudflare API token limited to DNS edits on the zone, `CLOUDFLARE_API_TOKEN`, and a Google OAuth client id, `GOOGLE_CLIENT_ID`. The user creates both.

### Rate limits (ADR 0021, amended)

| Rule | Kind | Limit |
| --- | --- | --- |
| `store-page` (page, catalog, kit, photos, head) | ip | 600 / 10 min |
| `store-quote` | ip | 120 / 10 min |
| `store-order` | ip, phone (counted per store) | 10 / h, 5 / h |
| `store-tracking` | ip | 120 / 10 min |
| `store-claim` | user (client account) | 20 / 10 min |
| `store-confirmation-email` | recipient email | 3 / h |
| `client-email-code` | ip, email | 10 / h, 5 / h |
| `client-email-code-verify` | ip, email | 30 / 10 min, 10 / 10 min |
| `client-google` | ip | 60 / 10 min |
| `client-refresh` | ip | 300 / 10 min |

A filled honeypot field is `400 invalid`, like any refused field.

## Consequences

- One write path for orders. The store page adds only `ForStorefront.Place` and a store-scope insert that touches no staff-only table.
- The database now enforces what app code did alone: a store page scope can't read customers or change orders.
- Five `SECURITY DEFINER` functions and their owner policies are new surface. Each gets RLS tests, both inside a store page scope and outside one, and the tenancy security reviewer reads them line by line.
- A store page order has no cost or supplier until staff touch it. Owner margins on such an order show from the sinal on.
- A replayed checkout loses the tracking link. The rule that tokens are stored only as hashes outweighs that rare case.
- The first-claim rule makes a mistaken claim a support call to the store.
- The outbox relay stays in milestone 8. The confirmation email is sent after commit, like the reset code, because it carries the tracking link, which must never be stored.
- Production needs two new secrets, a custom Caddy image, and the `encomendo_store_fn` role created once (like `encomendo_platform`).
- The deny-by-default fence for the store scope means a later table must be added to the allow-list on purpose. The `pg_class` test fails until it is.
- The security review of this ADR (2026-11-28, tenancy-security-reviewer) found two blocking issues and seven to fix. They are folded in above: the store scope marker and its fence, the `/track/` log mask, views the database restricts, a dedicated function owner, claims that a staff save can't undo, strict insert checks, no stored name in client outputs, Google linking by trusted email only, the nonce, and `Origin` required.
