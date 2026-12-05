# deploy/

Docker Compose for development and production. Decision: `docs/adr/0007-compose-dev-and-deploy.md`.

| Path | What it is |
| --- | --- |
| `docker-compose.yml` | Base stack (built images). CI and e2e use it as is. |
| `docker-compose.dev.yml` | Development overlay: hot reload. |
| `docker-compose.prod.yml` | Production stack for one host. |
| `api.Dockerfile`, `web.Dockerfile`, `caddy/Dockerfile` | Production images (built by `release.yml` on a `v*` tag). Caddy is built with the Cloudflare DNS module. |
| `web.dev.Dockerfile` | Vite dev servers for development. |
| `web/nginx.conf.template` | nginx config for the web image; `ADMIN_HOST`, `BASE_DOMAIN` and `STORAGE_HOST` are filled in at start. |
| `web/test/run.sh`, `caddy/test/run.sh` | Docker-only checks of nginx (SSI head, Referrer-Policy, CSP, log masks) and of Caddy (module, Caddyfile, log filter). |
| `sandbox/test/run.sh` | Renders the local stacks (stack, dev, sandbox) and checks that each admin origin may upload photos to Silo (`MINIO_API_CORS_ALLOW_ORIGIN`). Starts nothing. |
| `caddy/Caddyfile` | TLS and reverse proxy in production: the admin and API hosts, and the store pages' wildcard. |
| `postgres/` | `init.sql` (dev roles), `init-prod.sh` (prod roles from env), `database.sqlinc` (shared grants). |
| `postgres/Dockerfile` | Production Postgres: Debian 17 plus WAL-G, with WAL archiving on (`postgresql.backup.conf`), and the `backup` sidecar's scripts. Published as `{IMAGE_REPO}/postgres` by `release.yml` once the workflow PR for it has merged. |
| `docker-compose.backup.yml` | Overlay for `scripts/backup-drill.sh` only: the same two backup services against Silo, plus a scratch server to restore into. |
| `prod.env.example` | Template for `deploy/.env.prod`. |

## Development

```bash
make setup      # .env and web dependencies, once
make dev-up     # postgres, redis, migrate, api, Vite admin and store, with hot reload
```

- Admin: http://localhost:5173 · Store: http://altarpm.localhost:5174 · API: http://localhost:8081
- Edit `backend/` and the api rebuilds; edit `web/` and Vite reloads. Changing `web/pnpm-lock.yaml` rebuilds the web images.
- `make stack-up` starts the built-image stack behind nginx instead (admin at `admin.localhost:8080`), as CI does.
- Several worktrees at once: `scripts/worktree-env.sh <slot 1-9>` gives each its own project name and ports.

### Online payments locally (fake Asaas)

Online payments (ADR 0039) run against `cmd/fakeasaas`, an in-memory fake of Asaas with dev pages to approve an account, pay, refund and charge back. It is built from `fakeasaas.dev.Dockerfile` and never goes into a production image or `docker-compose.prod.yml`.

- `make dev-up` always starts it.
- `make stack-up` starts it only with the compose profile `payments`.
- The api and worker use it only when `ASAAS_ENABLED=true`. Off is the default, and then nothing about Asaas is read.

Set these in `.env` (other variables keep their defaults):

```bash
ASAAS_ENABLED=true
COMPOSE_PROFILES=payments     # make stack-up starts fakeasaas
FAKEASAAS_PORT=8082           # API and the /dev pages, plain HTTP: http://localhost:8082/dev
FAKEASAAS_TLS_PORT=8083       # invoice pages over https, as Asaas's (the database takes https only)
OUTBOX_INTERVAL=5s            # optional: the worker applies payments and releases sooner (5s is the least)
```

The fake makes its TLS certificate at start. Accept it once in the browser before paying by card. Its state lives in memory and is lost when it restarts.

The payment specs (`web/e2e/payments.spec.ts`, `web/e2e/phone-payments.spec.ts`) need a fresh stack with the variables above. Run them from `web/` with `E2E_FAKEASAAS_URL` naming the fake's plain HTTP port. `E2E_SHOTS_DIR` is optional and saves a screenshot of each key screen:

```bash
E2E_BASE_URL=http://admin.localhost:$WEB_PORT E2E_MAILPIT_URL=http://localhost:$MAILPIT_PORT \
E2E_FAKEASAAS_URL=http://localhost:$FAKEASAAS_PORT pnpm e2e payments
```

Without `E2E_FAKEASAAS_URL`, or with payments off on the stack, the specs skip.

### Shipping locally (fake Melhor Envio)

Shipping (ADR 0038) runs against `cmd/fakemelhorenvio`, an in-memory fake of Melhor Envio with an authorize endpoint that approves at once and redirects with a code (`?deny=1` plays a refusal), the quote, cart, checkout, label and tracking calls, and a `/dev` page that posts signed `order.posted` and `order.delivered` webhooks to the API. It is built from `fakemelhorenvio.dev.Dockerfile` and never goes into a production image or `docker-compose.prod.yml`.

- It starts only with the compose profile `shipping` (`COMPOSE_PROFILES=shipping`, or `payments,shipping` with the fake Asaas).
- The api and worker use it only when `MELHOR_ENVIO_ENABLED=true`. Off is the default, and then nothing about Melhor Envio is read: the connect routes and the webhook answer 404, while the Tabela de frete and typed tracking codes still work.
- The profile points the api's `MELHOR_ENVIO_*` variables at the fake (see the compose files). The redirect URI is the admin's, `http://localhost:5173/api/v1/shipping/melhor-envio/callback`, which Vite proxies to the API.
- The fake takes `FAKEME_ADDR`, `FAKEME_PUBLIC_URL`, `FAKEME_CLIENT_SECRET` (it signs the webhooks with it, so it must equal `MELHOR_ENVIO_CLIENT_SECRET`), `FAKEME_WEBHOOK_URL` and `FAKEME_BALANCE_CENTS` (the balance a label is paid from). Its state lives in memory and is lost when it restarts.
- The shipping specs (`web/e2e/envio.spec.ts`, `web/e2e/phone-envio.spec.ts`, and the store's `store-frete.spec.ts` and `phone-store-frete.spec.ts`) need a stack started with `MELHOR_ENVIO_ENABLED=true` and `COMPOSE_PROFILES=shipping`. `envio.spec.ts` and its phone twin also need `E2E_FAKEME_URL` naming the fake's published port (`http://localhost:$FAKEME_PORT`). Set `OUTBOX_INTERVAL=5s` so the worker applies a webhook and hands the order over within seconds. Without `E2E_FAKEME_URL` they skip.

### Ads locally (fake Meta)

Anúncios na Meta (ADR 0043) runs against `cmd/fakemeta`, an in-memory fake of Meta: the Facebook Login for Business dialog with "Autorizar" and "Cancelar", the code exchange, `/me` with the `client_business_id`, the Pages, ad accounts (one in BRL, one in USD) and datasets of a new business per login, a Page's token and its `leadgen` subscription, the revoke, and a `/dev` page to take Meta down, hit its rate limit (code 80004) or revoke every token. It checks the app id, the configuration and every call's `appsecret_proof`. It is built from `fakemeta.dev.Dockerfile` and never goes into a production image or `docker-compose.prod.yml`.

- `make dev-up` starts it whatever the profile; `make stack-up` starts it with the profile `ads` (`COMPOSE_PROFILES=ads`).
- The api uses it only when `META_ENABLED=true`. Off is the default, and then nothing about Meta is read and every ads route answers 404.
- The compose files point the api's `META_*` variables at the fake: Graph at `http://fakemeta:8085` inside the network, the dialog at `http://localhost:$FAKEMETA_PORT` (default 8085) for the browser. The redirect URI is the admin's, `http://localhost:5173/api/v1/ads/meta/callback` under `make dev-up`, which Vite proxies to the API.
- The fake takes `FAKEMETA_ADDR`, `FAKEMETA_APP_ID`, `FAKEMETA_APP_SECRET` (it must equal `META_APP_SECRET`), `FAKEMETA_LOGIN_CONFIG_ID` and `FAKEMETA_TOKEN_LIFE` (seconds; 0, the default, issues tokens that do not expire). Its state lives in memory and is lost when it restarts.

### Shipping against the Melhor Envio sandbox

`make dev-up-sandbox` is `make dev-up` with `deploy/docker-compose.sandbox.yml` on top. The api and worker call `https://sandbox.melhorenvio.com.br` instead of the fake.

- **Credentials:** the sandbox app's client id and secret go in `.env` as `MELHOR_ENVIO_SANDBOX_CLIENT_ID` and `MELHOR_ENVIO_SANDBOX_CLIENT_SECRET`.
- **The admin over https:** Melhor Envio accepts only https redirect URIs with a real domain and no port, so `admin-https` (Caddy with its own local CA, `deploy/sandbox/Caddyfile`) serves the admin at `https://admin.localtest.me` on port 443. Register the app with:
  - test environment `https://admin.localtest.me`;
  - redirect URI `https://admin.localtest.me/api/v1/shipping/melhor-envio/callback`.

  Melhor Envio never calls that address; it sends the owner's browser there.
  - `localtest.me` is public DNS whose every name answers 127.0.0.1, so the browser stays on this machine. Its owner could point it elsewhere, which is acceptable for sandbox data only: never use this setup with a production app.
  - Photos upload from that origin too: the overlay adds `https://admin.localtest.me` to Silo's CORS origins (`deploy/sandbox/test/run.sh` checks it). Recreate `minio` after changing it.
- **Trust the local CA once.** Its key stays in the `sandbox-caddy` volume, so the CA is the same on every run. From WSL, with the stack up (Chrome and Edge read the Windows store; restart the browser afterwards):

  ```bash
  docker compose --env-file .env -f deploy/docker-compose.yml -f deploy/docker-compose.dev.yml -f deploy/docker-compose.sandbox.yml \
    cp admin-https:/data/caddy/pki/authorities/local/root.crt /tmp/encomendo-dev-ca.crt
  powershell.exe -Command "Import-Certificate -FilePath '$(wslpath -w /tmp/encomendo-dev-ca.crt)' -CertStoreLocation Cert:\CurrentUser\Root"
  ```

  Remove it when you are done, because anyone holding that key can impersonate any site to your browser:

  ```bash
  powershell.exe -Command "Get-ChildItem Cert:\CurrentUser\Root | Where-Object Subject -like '*Caddy Local Authority*' | Remove-Item"
  ```

- **Tracking notices** reach the api through a Cloudflare quick tunnel (`sandbox-tunnel`) to `webhook-gate`, an nginx that passes `POST /api/v1/webhooks/melhor-envio` and answers 404 to everything else. The dev api runs with published development keys, so it is never exposed as a whole.
  - The tunnel's address changes on every start. Find it with `... logs sandbox-tunnel | grep trycloudflare` and set `https://<it>/api/v1/webhooks/melhor-envio` as the app's webhook.
- **Balance:** labels are paid from the sandbox account's balance, which the sandbox fills with fake money.
- **Carriers:** the sandbox quoted only Correios (PAC, SEDEX, Mini Envios) for our test account, so the other carriers are not tried against it.
- **Comparing with Melhor Envio's calculator:** Melhor Envio packs the cart's boxes itself (two 24×18×20 cm boxes of 0.5 kg go as one 24×36×20 cm box of 1 kg). Type that box, or each box as its own volume, into the calculator. A box with every side doubled holds eight, and is priced by its size.

## Production

On the host (Docker with Compose v2), once:

```bash
cp deploy/prod.env.example deploy/.env.prod   # then fill it in; openssl rand -hex 24 makes a secret
```

Point `ADMIN_HOST` and `API_HOST` DNS records at the host and open ports 80 and 443. Deploy a release:

```bash
# set VERSION in deploy/.env.prod to the tag without the v (v1.2.3 -> 1.2.3)
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml pull
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml up -d
```

`up` runs the `migrate` service first; the API starts only after it succeeds. `make prod-config` checks the file against your env file.

- The Postgres roles are created from the env file only when the data volume is empty. Changing a password later means `ALTER ROLE` by hand and updating the env file.
- Backups: set up once, before the first real data: see "Backups" below. `up` refuses to start without the backup variables and the key file.
- An existing database needs the worker's role created once by hand, before the release with migration `0019_worker`: see below.
- Store pages on `{slug}.encomendo.com.br` need the Cloudflare token, the wildcard DNS record and the Google client: see "Store pages" below, and set them up before the release that carries milestone 7.

### The webhook functions' role

Milestone 10 adds `encomendo_webhook_fn`, another role nobody logs in as (ADR 0039). It owns the two `SECURITY DEFINER` functions the public Asaas webhook calls in migration `0029_online_payments`, and reads only an account's webhook reference and token hash, never its key. `encomendo_owner` is granted it `WITH INHERIT FALSE`, as `encomendo_store_fn`.

A new data volume gets it from `init-prod.sh`. A database created before milestone 10 needs it once, by hand, **before** deploying the release with `0029`, or `migrate` stops there:

```bash
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec -T postgres \
  psql -v ON_ERROR_STOP=1 -U postgres -d encomendo <<'SQL'
CREATE ROLE encomendo_webhook_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_webhook_fn TO encomendo_owner WITH INHERIT FALSE;
CREATE ROLE encomendo_online_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_online_fn TO encomendo_owner WITH INHERIT FALSE;
SQL
```

`encomendo_online_fn` is the same kind of role: it owns `store_takes_online`, which tells Minhas encomendas whether a store has an approved account, and reads only an account's `state` (no key, reference or token hash), so no policy opens an account row to the store page functions' role. Neither has a password. If `CREATE ROLE` says a role already exists, run only its `GRANT`. A local development volume made before milestone 10 needs the same, or `make dev-down` with its volume removed.

### The Meta webhook function's role

Phase 3 of ADR 0043 adds `encomendo_meta_fn`, one more role nobody logs in as. It owns `meta_webhook_event`, the `SECURITY DEFINER` function the public Meta webhook calls in migration `0037_leads`, and reads only which store connected a Page (`meta_connections.page_id`), never a token. `encomendo_owner` is granted it `WITH INHERIT FALSE`, as the other function roles.

A new data volume gets it from `init-prod.sh`. A database created before that release needs it once, by hand, **before** deploying the release with `0037`, or `migrate` stops there:

```bash
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec -T postgres \
  psql -v ON_ERROR_STOP=1 -U postgres -d encomendo <<'SQL'
CREATE ROLE encomendo_meta_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_meta_fn TO encomendo_owner WITH INHERIT FALSE;
SQL
```

If `CREATE ROLE` says the role already exists, run only the `GRANT`. A local development volume made before it needs the same, or `make dev-down` with its volume removed.

### The billing trigger's role

Plans and billing (ADR 0049) add `encomendo_billing_fn`, one more role nobody logs in as. It owns `billing_sync_tenant`, the `SECURITY DEFINER` trigger of migration `0045_billing` that writes a store's Taxa do Encomendo and its `unpaid` status from its subscription. It may read a store's id, status and fee, the plan catalogue's rates, a subscription's plan, state, trial and period, and its invoices' kind, cycle, state and period; it writes (and locks) only the store's fee and status. `encomendo_owner` is granted it `WITH INHERIT FALSE`, as the other function roles.

A new data volume gets it from `init-prod.sh`. A database created before that release needs it once, by hand, **before** deploying the release with `0045`, or `migrate` stops there with "role encomendo_billing_fn does not exist":

```bash
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec -T postgres \
  psql -v ON_ERROR_STOP=1 -U postgres -d encomendo <<'SQL'
CREATE ROLE encomendo_billing_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_billing_fn TO encomendo_owner WITH INHERIT FALSE;
SQL
```

If `CREATE ROLE` says the role already exists, run only the `GRANT`. A local development volume made before it needs the same, or `make dev-down` with its volume removed.

The trigger never touches a store the platform suspended (ADR 0022): that suspension wins. So lifting one by hand must not simply set `active`. Set the status and fee from the store's subscription in the same transaction: `unpaid` when its state is `suspended` or `cancelled`, else `active`, with the rate the trigger would write (ADR 0049 C25): 70 during a started trial; the plan's rate when the current period's invoice is paid; otherwise the higher of the store's rate and the plan's, since the rate never goes down for unpaid days. Leave the fee alone while the trial has not started. A no-op write of the subscription's state as the system (`SET LOCAL app.system = 'on'`, then `UPDATE subscriptions SET state = state WHERE tenant_id = …`) after setting `active` makes the trigger do it.

### Meta (ads)

Stores connect their own Meta business ("Conectar a Meta") to run Instagram and Facebook ads from Encomendo (ADR 0043). There is **one Encomendo app** at Meta, under Encomendo's verified business portfolio. Keep `META_ENABLED=false` in production until Meta's App Review grants the permissions the ADR lists.

**The variables** (`deploy/.env.prod`; none is read while `META_ENABLED` is false, which is the default):

| Variable | What it is |
| --- | --- |
| `META_ENABLED` | `true` turns Anúncios on |
| `META_APP_ID`, `META_APP_SECRET` | The Meta app's id and secret. The secret signs every Graph call (`appsecret_proof`) and checks Meta's webhook signatures, so treat it like a password |
| `META_LOGIN_CONFIG_ID` | The id of the Facebook Login for Business configuration that asks for the ads, Pages and leads permissions |
| `META_API_VERSION` | The pinned Graph version, `v27.0` by default; bump it yearly |
| `META_REDIRECT_URL` | Must be exactly `https://{ADMIN_HOST}/api/v1/ads/meta/callback` (the compose file defaults to it), and registered as a valid OAuth redirect URI in the app; the API refuses to start otherwise |
| `META_GRAPH_BASE_URL`, `META_DIALOG_BASE_URL` | Leave unset in production (`https://graph.facebook.com`, `https://www.facebook.com`); only the dev fake sets them |
| `META_WEBHOOK_VERIFY_TOKEN` | A random secret of at least 16 characters (`openssl rand -hex 24`), typed in the Meta app's Webhooks settings as the "Verify token". The API answers Meta's check of the address only with it; the development value is refused outside development |
| `META_TOKEN_KEYS`, `META_TOKEN_KEY_ID` | The key ring that seals each store's Meta token at rest, a ring of its own: `echo "META_TOKEN_KEYS=2026-12:$(openssl rand -base64 32)"`. The development key is refused outside development; rotate it like the shipping ring |

**The webhook** (Interessados, phase 3). In the Meta app's Webhooks product, subscribe the **Page** object's `leadgen` field with the callback `https://api.{BASE_DOMAIN}/api/v1/webhooks/meta` and the verify token above. Meta signs each delivery with the app secret (`X-Hub-Signature-256`); the API stores the ids only and the worker reads each contact back from Meta with the store's own token.

### Melhor Envio (shipping)

Stores quote freight, buy labels and follow tracking codes through their own Melhor Envio account (ADR 0038). There is **one Encomendo app** at Melhor Envio, which every store connects to by OAuth. Do this once per environment.

**The variables** (`deploy/.env.prod`; none is read while `MELHOR_ENVIO_ENABLED` is false, which is the default):

| Variable | What it is |
| --- | --- |
| `MELHOR_ENVIO_ENABLED` | `true` turns the integration on. Keep it `false` in production until Melhor Envio approves the app (below) |
| `MELHOR_ENVIO_BASE_URL` | `https://sandbox.melhorenvio.com.br` for the sandbox, `https://melhorenvio.com.br` for production. Must be https outside development |
| `MELHOR_ENVIO_AUTHORIZE_BASE_URL` | Optional. Where the owner's browser is sent to authorize; defaults to `MELHOR_ENVIO_BASE_URL`. Only the dev fake needs it (`http://localhost:8084`, while the API reaches the fake as `fakemelhorenvio:8083`). Must be https outside development |
| `MELHOR_ENVIO_CLIENT_ID`, `MELHOR_ENVIO_CLIENT_SECRET` | The app's credentials from the Melhor Envio developer area. The secret is also the key that signs the webhooks, so treat it like a password |
| `MELHOR_ENVIO_REDIRECT_URL` | Must be exactly `https://{ADMIN_HOST}/api/v1/shipping/melhor-envio/callback`; the API refuses to start otherwise (see below for why it is the admin's origin) |
| `MELHOR_ENVIO_CONTACT` | A technical contact email. Melhor Envio requires it in the `User-Agent` of every call |
| `SHIPPING_TOKEN_KEYS`, `SHIPPING_TOKEN_KEY_ID` | The key ring that seals each store's Melhor Envio tokens at rest |

**The key ring** is made like `PAYMENT_ACCOUNT_KEYS`, and separately from it, so one leaked key opens one kind of secret. Each entry is `id:base64` of 32 random bytes, comma separated; the id is 1 to 32 letters, digits, `.`, `_` or `-`:

```bash
echo "SHIPPING_TOKEN_KEYS=2026-12:$(openssl rand -base64 32)"
echo "SHIPPING_TOKEN_KEY_ID=2026-12"      # the key that seals; optional while there is a single key
```

To rotate, add a second entry, point `SHIPPING_TOKEN_KEY_ID` at it and deploy: the daily refresh reseals each connection under it. Drop the old entry only when nothing is sealed with it. The development key is refused outside development. If the ring is lost, every store has to connect again.

**Register the app.** In the Melhor Envio developer area, create an app in the sandbox (`https://app-sandbox.melhorenvio.com.br/integracoes/area-dev`) and, when you go live, a second one in production (the same page on `app.melhorenvio.com.br`). For each:

1. **Redirect URI**, on the **admin's** origin, not the API's: `https://admin.{BASE_DOMAIN}/api/v1/shipping/melhor-envio/callback` (in development `http://localhost:5173/api/v1/shipping/melhor-envio/callback`). The callback is bound to the browser that started the connection by a `__Host-` cookie, and that cookie only exists on the admin's origin; nginx there proxies `/api` to the API.
2. **Webhook URL**, on the **API** host: `https://api.{BASE_DOMAIN}/api/v1/webhooks/melhor-envio`. Melhor Envio signs each event in `X-ME-Signature` (HMAC-SHA256 of the raw body under the app's secret); the API checks it before reading anything, and only sends events for labels this app created.
3. **Scopes:** `cart-read cart-write shipping-calculate shipping-checkout shipping-generate shipping-print shipping-tracking shipping-cancel orders-read users-read`. These are what the authorize link asks for; the app must allow at least these.
4. Copy the client id and secret into `MELHOR_ENVIO_CLIENT_ID` and `MELHOR_ENVIO_CLIENT_SECRET`, and set `MELHOR_ENVIO_BASE_URL` to the matching environment.

**Review before production.** Melhor Envio reviews and approves an app before other accounts can authorize it in production. Submit the production app for review from the developer area (the review is Melhor Envio's, not ours) and **leave `MELHOR_ENVIO_ENABLED=false` in production until it is approved**. Until then stores have the Tabela de frete and typed tracking codes, and nothing else changes. The sandbox only has Correios and Jadlog, so test the whole flow there first: connect a store, quote, buy a label, print it, and watch a webhook arrive.

With the integration on, the worker also runs the shipping jobs: it applies tracking events, polls labels without a final event every 6 hours, and refreshes tokens daily. After a deploy, the owner connects the store under Configurações > Envio.

### Asaas (online payments)

Clients pay through each store's own Asaas subaccount (ADR 0039, ADR 0048). The variables (`deploy/.env.prod`; none is read while `ASAAS_ENABLED` is false, which is the default). `docker-compose.prod.yml` passes them, and those of plans and billing below, to the api and the worker alike (its `x-asaas` block), so turning a switch on needs only `deploy/.env.prod`:

| Variable | What it is |
| --- | --- |
| `ASAAS_ENABLED` | `true` turns online payments on. Set it only with the parent account homologated and split on (ADR 0039 section 14) |
| `ASAAS_BASE_URL` | `https://api.asaas.com/v3`, or the sandbox `https://api-sandbox.asaas.com/v3`. Must be https outside development |
| `ASAAS_API_KEY` | Encomendo's own (parent) key, which opens the stores' subaccounts. Treat it like a password |
| `ASAAS_WALLET_ID` | Encomendo's wallet, which receives the Taxa do Encomendo split of every payment |
| `ASAAS_WEBHOOK_BASE_URL` | The public base of the stores' webhook URLs: `https://api.{BASE_DOMAIN}`. Must be https outside development |
| `PAYMENT_ACCOUNT_KEYS`, `PAYMENT_ACCOUNT_KEY_ID` | The key ring that seals each store's Asaas key at rest, made like `SHIPPING_TOKEN_KEYS` below and separately from it |
| `ASAAS_CARD_RATES` | Optional. The card rates used when Asaas does not give a store's own: `1=2.99,2-6=3.49,7-12=3.99,fixed=0.49` (the default, Asaas's public table) |
| `ASAAS_ANTICIPATION_RATES` | Optional. The monthly anticipation rates, in basis points, for a card in 1x and in installments, used when Asaas reports none for a store or one above 400 (4% ao mês), and shown "(estimado)": `200,249` (the default). Each is 1 to 400; the API and the worker refuse to start otherwise |

### Plans and billing (Encomendo's own Asaas account)

Encomendo bills the stores for their plans through an Asaas subscription on its own (parent) account (ADR 0049). Keep `BILLING_ENABLED=false` in production until every item of "Before go-live" in `docs/plans/plans-and-billing.md` is done. The variables (`deploy/.env.prod`; none is read while `BILLING_ENABLED` is false, which is the default):

| Variable | What it is |
| --- | --- |
| `BILLING_ENABLED` | `true` turns plans and billing on: Configurações › Plano, the plan's gating of Anúncios, Interessados and Campanhas, and the worker's billing loop. Off, every billing route answers 404 and every feature is included |
| `BILLING_LIVE_SINCE` | The day billing went live, `YYYY-MM-DD`. No trial starts before it; every store made before it starts its 14-day trial that day |
| `ASAAS_BASE_URL`, `ASAAS_API_KEY`, `ASAAS_WEBHOOK_BASE_URL` | As for online payments above, and required here even with `ASAAS_ENABLED` off: the key is the parent's |
| `ASAAS_BILLING_WEBHOOK_TOKEN` | The parent webhook's token, at least 32 characters (`openssl rand -hex 24`). The worker registers the webhook at `{ASAAS_WEBHOOK_BASE_URL}/api/v1/webhooks/asaas-billing` with it, and the API compares it with each event's `asaas-access-token`. The development value is refused outside development. Treat it like a password |
| `ASAAS_BILLING_WEBHOOK_EMAIL` | Where Asaas warns when the parent webhook's queue pauses |
| `ASAAS_CARD_RATES` | Optional, shared with online payments: the fallback of Encomendo's own card rates, which price the 12x "Acréscimo do cartão" of a yearly plan |

The role `encomendo_billing_fn` must exist first (above). Turning billing off after it went live freezes the stores that are `unpaid`: see "The billing trigger's role" for the SQL that lifts one.

With `BILLING_ENABLED` on, the worker runs a billing loop of its own (ADR 0049 section 11):

- **At start** it registers the parent webhook (`EnsureWebhook`), and tries again every 15 minutes until Asaas answers. Check the webhook in Asaas's panel after the first start ("Before go-live").
- **Every `OUTBOX_INTERVAL`** it applies the parent webhook's events of each store, reading every payment back from Asaas.
- **Every 15 minutes** it takes each store's dated steps (`Advance`): the trials start on `BILLING_LIVE_SINCE`, then trial ends, renewals, past due, suspensions and cancels taking effect, and the read-back of payments a webhook missed.
- **Daily at 09:00 in Brazil's time** (and at start when that hour has passed) it records the dated e-mails (`Remind`): the trial's end in 3 days and tomorrow, past due, and the suspension in 2 days.

Each round has a deadline and skips the stores the platform suspended. The e-mails to the Dono (trial start, invoice available, past due, suspension in 2 days, suspended, payment received, a duplicate refunded, cancel marked, subscription ended) go out through the outbox relay and the same SMTP as the staff e-mails, to the store's owners whatever their "Avisos por e-mail" says, once each (`billing_notices`), and never carry the CPF or CNPJ. Whatever the switch says, the relay gives each new store its subscription row (`tenancy.tenant_created`), so every store has one before billing is turned on.

An `unpaid` store takes no new online payment (0046), but the Asaas jobs above still read back its clients' payments in flight: a Pix shown before the store stopped paying, and paid after, is credited to the order (ADR 0049 C27).

### Store pages

A store's page lives at `{slug}.{BASE_DOMAIN}`, and `conta.{BASE_DOMAIN}` is the client area and the Google sign-in (ADR 0033). Caddy serves every name under `BASE_DOMAIN` with one wildcard certificate, which Let's Encrypt only gives through a DNS challenge. So Caddy runs from `deploy/caddy/Dockerfile`, the stock image plus the Cloudflare DNS module (pinned there), and `release.yml` publishes it as `{IMAGE_REPO}/caddy` next to `api` and `web`. Do these once, before the release that carries milestone 7:

1. **The Cloudflare API token** (`CLOUDFLARE_API_TOKEN`). In the Cloudflare dashboard, My Profile > API Tokens > Create Token > "Create Custom Token", with one permission, **Zone · DNS · Edit**, and under Zone Resources **Include · Specific zone · `BASE_DOMAIN`**. Nothing else (no Zone read, no other zone, no account scope): Caddy needs to create and delete the `_acme-challenge` TXT records only. Caddy alone holds it; the API and nginx never see it. It is 40 characters of letters, digits, `_` and `-`; if it is longer or shorter, Caddy refuses to start and says the token looks invalid.
2. **The DNS records.** Under the zone, an `A` (and `AAAA` if the host has IPv6) record for `*` and one for the bare domain, both pointing at the host, plus the `admin` and `api` records you already have. **Set them to "DNS only" (grey cloud), not proxied.** Also add `CAA` records on the zone that let only Let's Encrypt issue certificates for it: `0 issue "letsencrypt.org"` and `0 issuewild "letsencrypt.org"`. Without them any CA may issue a certificate for a store host. Caddy ends TLS itself, with the wildcard certificate it gets by DNS challenge, so the proxy adds nothing; and behind Cloudflare's proxy every client would reach Caddy from a Cloudflare address, which would put all clients under a handful of rate-limit keys (`TRUSTED_PROXIES`, ADR 0021, trusts only Caddy and nginx). If you ever turn the proxy on, set the zone's SSL mode to Full (strict) and add Cloudflare's addresses to the trusted proxies first.
3. **The Google OAuth client** (`GOOGLE_CLIENT_ID`). Google Cloud console > APIs & Services > Credentials > Create OAuth client ID > Web application. Under **Authorized JavaScript origins** put exactly `https://conta.{BASE_DOMAIN}`, and no redirect URI. Never a store host and never a wildcard: Google does not accept a wildcard origin, and a client that authorizes every store host would let any store page, which a store owner partly styles, start a sign-in. A store page's "Continuar com o Google" only opens `https://conta.{BASE_DOMAIN}/entrar?volta=...`, and the shared client cookie brings the session back. The client id is public (the page sends it to Google): set it in `deploy/.env.prod` for the API, and as the GitHub repository variable `GOOGLE_CLIENT_ID` for the web image build (`VITE_GOOGLE_CLIENT_ID`, baked into the bundle). Likewise the repository variable `BASE_DOMAIN` is baked in as `VITE_STORE_BASE_DOMAIN` (the build falls back to `encomendo.com.br` when it is unset). Change a variable and the web image has to be built again, by a new tag.
4. **The database role** `encomendo_store_fn`, once, in a database made before milestone 7: see "The store page functions' role" above.
5. **The bucket stays private.** A photo on a store page is an API path that answers `302` to a signed URL of the bucket, so no public bucket, public domain or CORS rule is needed for it. nginx's Content-Security-Policy lets store pages load images from `STORAGE_ENDPOINT`'s host (as `STORAGE_HOST` on the web container) and from `*.BASE_DOMAIN`.

**The invariant: nothing under `BASE_DOMAIN` is served by anyone but this Caddy.** No `CNAME` to a status page, a help center, a marketing site or a hosted mail form, and no record left pointing at a service you stopped using ("dangling"). The browser sends the client's login cookie (`__Secure-encomendo_client`, `Domain=BASE_DOMAIN`) to every name under the domain, so whoever controls a page there receives that cookie in the request and can replay it to take the client's session (it is `HttpOnly`, which stops scripts from reading it, not a server from receiving it). Put those services on another domain. Records that are not web hosts (MX, SPF and DKIM `TXT`) are fine. Check the zone's record list when adding anything.

On the stack, `https://x.{BASE_DOMAIN}` for any `x` reaches nginx's store app (an unknown store shows its not-found page); `/auth/client/*` on the bare domain is `404` from Caddy; admin, API and their certificates are unchanged. Caddy writes no access log; nginx's access log keeps no query string, no tracking token and no Referer, and Caddy's error log is masked the same way.

Checks: `deploy/web/test/run.sh` and `deploy/caddy/test/run.sh` (docker only; the first builds the web image, which takes a few minutes).

### Backups

Postgres archives its WAL continuously, and the `backup` sidecar takes a base backup every night at 03:30 (America/Sao_Paulo), both with WAL-G into the R2 bucket `encomendo-backups`, encrypted with a key that only exists as a file. That restores the database to any minute of the last 14 days. The full guide, with the production steps in order, the key's custody, the alerts and the measured drill, is `docs/operations/backup-restore.md`. In short:

- `deploy/.env.prod` gets `BACKUP_S3_PREFIX`, `BACKUP_ENDPOINT`, `BACKUP_ACCESS_KEY`, `BACKUP_SECRET_KEY`, `ENCOMENDO_BACKUP_PASSWORD` and `WALG_KEY_FILE` (see `prod.env.example`). The backup token is its own, scoped to that one bucket; the photos' token cannot reach it.
- The key file is made once with `openssl rand -hex 32`, owned by uid 999 (the `postgres` user in the image; check `getent passwd 999` on the host first, see the guide, step 3) with mode 0400, and a second copy is kept away from this host. Without it no backup can be read.
- The bucket needs a 14-day bucket lock and a 15-day lifecycle rule. They are the only retention: nothing in this repository deletes a backup, so the token that writes them cannot erase them.
- `scripts/backup-status.sh` exits 1 when the last base backup is older than 26 hours or WAL has waited more than 15 minutes to be archived. Run it from cron on the host.
- `scripts/backup-drill.sh` proves the whole chain on a throwaway local stack, and is run again on the host before launch.
- The sidecar runs as the role `encomendo_backup` (no superuser, no replication, no table). `init-prod.sh` creates it on a new volume; an existing database needs the role created once, with the SQL in the guide.

**The image moved from Alpine to Debian**, because WAL-G's binary does not run on Alpine's musl (the reason is in `deploy/postgres/Dockerfile`).

- `{IMAGE_REPO}/postgres` is published by `release.yml` once the workflow PR for it has merged. Until then the image does not exist in GHCR, and a deploy that names it fails to pull; do not push one built by hand, because the host would then run an image nobody can trace to a commit.
- **A new data volume** is made with `POSTGRES_INITDB_ARGS=--locale-provider=builtin --builtin-locale=C.UTF-8`, so text sorts by code point, as on the Alpine image that development, CI and the integration tests run on. Without it, the Debian image defaults to glibc's `en_US.utf8`, and an `ORDER BY` on text with no `COLLATE` would sort differently in production than in the tests.
- **A volume made by the old `postgres:17-alpine` image** ignores that setting and keeps the locale it has. It needs, before anything else starts: the files' owner changed from uid 70 to 999, and `REINDEX DATABASE encomendo`, because its text indexes (`tenants.slug`, the emails, `lower(name)`) were built by musl and glibc orders text differently; until they are rebuilt a duplicate can get into a unique index. Run it with only Postgres up, never with `up -d` for the whole stack: the exact steps are in the guide, "In production", step 8.
- The base image's digest and WAL-G's pin are not updated automatically (Dependabot's `docker` entry does not reach `deploy/postgres/`; the workflow PR adds it). Bump them on purpose, and rerun `scripts/backup-drill.sh`.

**Upgrading the Postgres image's ICU or glibc** (a new base image digest) can change how text sorts: how `encomendo_ptbr`, the pt-BR collation that a later migration adds, sorts (ICU), and how any database still on a libc locale sorts (glibc). After such an upgrade, run `REINDEX DATABASE encomendo` and then `ALTER COLLATION encomendo_ptbr REFRESH VERSION` as `encomendo_owner` (and `ALTER DATABASE encomendo REFRESH COLLATION VERSION` as the superuser), or Postgres warns about a collation version mismatch and indexes on names can be wrong. Bump the digest, run `scripts/backup-drill.sh`, then do these.

### The worker's database role

Milestone 6 adds `encomendo_platform`, the role `cmd/worker` uses to list the stores for the daily deadline check (ADR 0032). It may read only each store's id, status, time zone and last check, and write nothing: its grants guarantee that. Its transactions also default to read-only, as a second guard. Each store is then checked as `encomendo_app` in that store's own scope.

A new data volume gets it from `init-prod.sh`, with `ENCOMENDO_PLATFORM_PASSWORD`. A database created before milestone 6 needs it once, by hand, **before** deploying the release with migration `0019_worker`, or `migrate` stops at 0019. First set `ENCOMENDO_PLATFORM_PASSWORD` in `deploy/.env.prod`, then:

```bash
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec -T postgres \
  psql -v ON_ERROR_STOP=1 -U postgres -d encomendo <<'SQL'
CREATE ROLE encomendo_platform LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
ALTER ROLE encomendo_platform SET default_transaction_read_only = on;
GRANT CONNECT ON DATABASE encomendo TO encomendo_platform;
SQL
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec postgres \
  psql -U postgres -d encomendo -c '\password encomendo_platform'
```

The second command asks for the password twice: type the one in `deploy/.env.prod`. psql hashes it before sending, so it never reaches the server's log. The role is created without one first for the same reason. If `CREATE ROLE` says the role already exists, skip to the second command. A local development volume made before milestone 6 needs the same, or `make dev-down` with its volume removed.

### The store page functions' role

Milestone 7 adds `encomendo_store_fn`, a role nobody logs in as (ADR 0033). It owns the store page's `SECURITY DEFINER` functions and the client views of migration `0021_store_orders`, and holds only the column grants they need. `encomendo_owner` is granted it `WITH INHERIT FALSE`: migrations can hand it objects, but the owner never acts with its grants.

A new data volume gets it from `init-prod.sh`. A database created before milestone 7 needs it once, by hand, **before** deploying the release with `0021`, or `migrate` stops there:

```bash
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec -T postgres \
  psql -v ON_ERROR_STOP=1 -U postgres -d encomendo <<'SQL'
CREATE ROLE encomendo_store_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_store_fn TO encomendo_owner WITH INHERIT FALSE;
SQL
```

It has no password. If `CREATE ROLE` says the role already exists, run only the `GRANT`. A local development volume made before milestone 7 needs the same, or `make dev-down` with its volume removed.

Milestone 8's `0025_client_account_delete` gives one of those functions a `SET app.tenant_id` clause, which needs a grant only the superuser can give. A new volume gets it from `database.sqlinc`. A database created before milestone 8 needs it once, **before** the release with `0025`:

```bash
docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec -T postgres \
  psql -v ON_ERROR_STOP=1 -U postgres -d encomendo -c 'GRANT SET ON PARAMETER app.tenant_id TO encomendo_owner'
```

`0021` also refuses the store addresses milestone 7 reserves (`domain/tenancy` `ReservedSlugs`, such as `loja`, `blog` or `login`). If a store already has one, `migrate` stops at `0021`; rename that store's slug first.

### Client addresses and IPv6

The API trusts `X-Forwarded-For` only from Caddy and nginx, by their fixed addresses on the compose network (`172.30.0.10` and `.11`, `fd00:30::10` and `::11`; ADR 0021). The production network has IPv6 on, so an IPv6 client reaches Caddy with its own address. Otherwise Docker's userland proxy would hand Caddy the bridge gateway's address for every IPv6 client, and they would all share one rate-limit key.

For that, the host's Docker needs IPv6 with ip6tables, in `/etc/docker/daemon.json`:

```json
{ "ipv6": true, "ip6tables": true }
```

If the API ever logs "a client resolved to a private address", clients are arriving under an internal address, such as the bridge gateway's: check this setting and `TRUSTED_PROXIES`.

### Secrets

`deploy/.env.prod` holds `AUTH_SIGNING_SEED` and `AUTH_RESET_CODE_KEY` (`openssl rand -base64 32` each), and the `PERSONAL_DATA_KEYS` ring that seals the clients' CPFs and CNPJs (ADR 0042): made like the shipping ring below (`echo "PERSONAL_DATA_KEYS=2026-12:$(openssl rand -base64 32)"`), required by the API and the worker, and never the development key. To rotate it, add a second entry and point `PERSONAL_DATA_KEY_ID` at it: new saves seal with it, and the old entry stays until nothing sealed with it is left. Losing the ring loses every stored document. Shipping adds `MELHOR_ENVIO_CLIENT_SECRET` and the `SHIPPING_TOKEN_KEYS` ring (see "Melhor Envio (shipping)"). The API refuses the development values outside development (ADRs 0011 and 0019). To rotate the signing key, follow ADR 0019: move the old seed into `AUTH_VERIFY_SEEDS`, deploy, then drop it after 15 minutes and 30 seconds.
