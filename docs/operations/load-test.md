# Load test

Decision: ADR 0034, "Test tooling". Build step: 8.20. Files: `test/load/` (`seed.sql`, `store-reads.js`, `compras.js`, `run.sh`).

Two k6 scripts run against the built-image stack (`make stack-up`, nginx in front of the API, as CI and e2e run it):

- **`store-reads.js`**: store page reads at a constant 100 requests per second for 5 minutes, over 50 stores. The mix is 60% page, 25% catalog, 10% kit, 5% head. Thresholds: p95 under 300 ms, failed requests under 0.1%, no `429`.
- **`compras.js`**: the owner of a store with 500 active orders reads "A comprar" (`GET /api/v1/admin/purchasing/to-buy`) at 5 per second and "Receber itens" (`to-receive`) at 3 per second, for 3 minutes. Thresholds: p95 under 500 ms for each, failed requests under 0.1%, no `429`.

## Running it

```bash
scripts/worktree-env.sh 9      # optional: a project name and ports of its own
make stack-up
test/load/run.sh
```

`run.sh` seeds the database, clears the rate-limit counts in Redis, runs both scripts with `grafana/k6` (pinned by digest, k6 v2.4.0) on the compose network, samples `docker stats` every 20 seconds, and prints what Postgres and Redis saw. Summaries and samples land in `test/load/results/` (not committed). It exits 1 when a threshold fails. Knobs: `ONLY=store-reads|compras`, `DURATION_STORE`, `DURATION_COMPRAS` (such as `30s`), `TO_RECEIVE_RATE` (`0` measures "A comprar" alone), `SKIP_SEED=1`.

Tear the stack down with its volumes afterwards: `docker compose --env-file .env -f deploy/docker-compose.yml down -v`.

### What keeps it local

- `run.sh` refuses any `TARGET` whose host is not the compose network's `web` service, `localhost` or `*.localhost`. It seeds and clears Redis only through the compose project's own containers, so it cannot reach another host.
- `seed.sql` runs as the `postgres` superuser, which bypasses row level security, and refuses to run unless the session sets `encomendo.local_throwaway=on` (`run.sh` does). It creates a user with a known password, so it must never meet a shared or production database. A rerun removes only its own stores (`carga-*`) and user.

### The data

`seed.sql` makes 51 stores, `carga-001` to `carga-050` and `carga-compras`, each with 5 categories, 40 published items (every 8th is stock, the next in-house, the rest bought), 6 published kits, one photo per item and kit, and a published storefront, on the four seeded templates in turn. `carga-compras` also has 10 suppliers, 50 customers, 20 pedidos de compra and 500 active orders of two bought items each. The orders are paid, released and spread over the purchasing states: 40% with both items in "A comprar", 20% with one sent and one to buy, 20% with both in transit, 20% with one received and one in transit. Its owner is `carga@encomendo.localhost`. The 500 orders are exactly the 500 that "A comprar" reads before it says `truncated`.

### Rate limits in the path

The ceilings of step 8.12 stay on. The local stack trusts its private-range proxies (ADR 0021), so `X-Forwarded-For` names the client:

- `store-reads.js` draws, for each request, one of 5000 public addresses. The per-IP `store-page` limit is 600 per 10 minutes, so one address at 100 requests per second would be refused after 6 seconds; the pool puts about 6 requests on each address. Zero `429`s therefore says the limiter doesn't mis-key clients behind the proxies, not that it never fires.
- `compras.js` signs the owner in once. The `admin-read` ceiling is 600 reads a minute per user, 10 per second. "A comprar" at 5 and "Receber itens" at 3 per second are 480 a minute, under it. Both at 5 per second would sit on the ceiling, so "Receber itens" runs at 3.

## The measurement

- **Commit:** `a3eaa20` (`origin/main` after step 8.12), with `test/load/` added. Date: 2026-11-30 (UTC).
- **Host:** AMD Ryzen 7 5800X3D, 8 cores and 16 threads (`nproc` 16), 19 GiB RAM, WSL2 (Linux 6.6.87.2), Docker 29.4.0. It was not idle: other containers ran on it, and its load average was 6 to 10 before the run. The stack had no resource limits.
- **Stack:** `make stack-up` at slot 9: `postgres:17-alpine` with default settings, `redis:7-alpine`, the API and worker images, nginx (the `web` image) and Silo, all on one Docker network. k6 ran on the same host and network, so it took CPU from the stack.

### Store page reads: passes

| Metric | Result | Threshold |
| --- | --- | --- |
| Requests | 30001 at 100.0 per second | |
| `http_req_duration` p95 | 5.89 ms | under 300 ms |
| average, median, p90, max | 2.64 ms, 1.45 ms, 3.43 ms, 710 ms | |
| `http_req_failed` | 0.00% (0 of 30001) | under 0.1% |
| `429` | 0 | 0 |
| Virtual users | at most 40 of 100 | |

The max is the first requests of the run, before the 5-minute caches of the page and the catalog are warm. A 20-second run on a cold stack gave p95 43.8 ms.

### Compras: "A comprar" passes alone, "Receber itens" fails

| Run | Endpoint | p95 | Median | Threshold |
| --- | --- | --- | --- | --- |
| `to-buy` 5 per second alone, 3 minutes (`TO_RECEIVE_RATE=0`) | "A comprar" | **200.8 ms** (avg 67 ms, max 539 ms) | 45 ms | under 500 ms: **passes** |
| `to-buy` 5 and `to-receive` 3 per second, 3 minutes | "A comprar" | **8.42 s** (avg 2.14 s) | 817 ms | under 500 ms: **fails** |
| the same | "Receber itens" | **11.6 s** (avg 3.86 s, max 19 s) | 3.39 s | under 500 ms: **fails** |

Failed requests and `429`s were zero in all runs. In the combined run k6 dropped 46 iterations because its virtual users ran out (`maxVUs`), and the stack served 7.7 requests per second instead of 8.

The check ADR 0031 asked for, "A comprar" for a store with 500 active orders at 5 requests per second, holds with room to spare. The same screen next to "Receber itens" does not, and the cause is "Receber itens".

### What Postgres and Redis showed

`docker stats` samples (every 20 seconds):

| Phase | api | postgres | redis | web (nginx) |
| --- | --- | --- | --- | --- |
| Store reads | 10 to 18% CPU, 32 MiB | 0.3 to 4% CPU, 106 MiB | 2 to 17% CPU, 10 to 16 MiB | 3 to 6% CPU, 15 to 17 MiB |
| "A comprar" alone | about 25% CPU, 36 MiB | 11 to 14% CPU, 97 MiB | | |
| "A comprar" and "Receber itens" | **155 to 194% CPU**, 37 to 50 MiB | **89 to 128% CPU**, 102 to 128 MiB | 5 to 8% CPU | 1% CPU |

Percentages are of one core. After the combined run (both scripts, counters reset before the first):

- Postgres: 5303 commits, 6.67 million buffer hits, **0 disk reads** (the whole database fits in `shared_buffers`), 10.9 million tuples returned, 0 deadlocks, 8 connections.
- Redis: 387,889 commands (about 12 for each of the roughly 31,400 requests, the rate-limit scripts and the cache reads together), 5,093 keys, 4.96 MB. The store phase left about 5000 keys, one per address in the pool. No eviction (`noeviction` is set).

During the store reads Postgres was nearly idle: the page, the catalog and the kits come from Redis (5 minutes), so these numbers measure Redis, the API and nginx, not the database.

## What failed, and why

**"Receber itens" makes one set of order queries for each order with an open line.** With the query log on, one call to `GET /api/v1/admin/purchasing/to-receive` on the seed ran about 1800 statements:

| Count | Statement (per order) |
| --- | --- |
| 300 each | `SELECT ... FROM orders WHERE id = $1`, `order_lines`, `order_items`, `payments`, `order_item_sourcing` and `order_item_progress`, each for one order |
| 1 | the rest of the call |

300 is the number of orders with a line still open (the other 200 have everything to buy or received). One call takes 0.6 to 1.4 s alone. At 3 per second plus "A comprar" the work needs more than the 1.5 to 2 cores the API and Postgres used, so requests queue behind each other and latency grows to seconds.

The cause is in `app/purchasing`: `ToReceive` calls `facts`, which calls `Orders.Orders(ctx, ids)`, and the adapter behind it (`inproc` onto `app/order`, `PurchaseOrders`) loads each order with its own `s.load`, six queries each. `loadRecords` in `adapter/postgres/order_queries.go` already takes many orders in one pass (it is what "A comprar" uses, in about a dozen statements for all 500 orders), so the fix is to load the ids in one call.

"A comprar" has a milder version of the same thing: 8 `SELECT * FROM suppliers` lookups for 10 suppliers (`Suppliers.Contact` per group). It does not show at this size.

**Proposed fix (not part of this step, which only measures):** `PurchaseOrders` loads all `ids` with one `loadRecords` call (a `ByIDs` on the order repository), then prepares the orders in memory. That takes "Receber itens" from about 1800 statements to about a dozen, as for "A comprar". Then rerun `ONLY=compras test/load/run.sh` and write the numbers here. Until then, a store with hundreds of orders in flight has a slow "Receber itens" even for one user, and a few people opening it together slow the whole API, since every store shares one database pool.

The threshold was not loosened.

## The manual workflow

`.github/workflows/load.yml` is manual only (`workflow_dispatch`): it builds the stack on a GitHub runner and runs `test/load/run.sh`, then uploads `test/load/results/`. A runner has 4 vCPUs and 16 GB, and k6 shares them with the stack, so its numbers are written down apart from the ones above. Record each run here with its commit and date.

| Date | Where | Commit | Store reads p95 | "A comprar" p95 | "Receber itens" p95 |
| --- | --- | --- | --- | --- | --- |
| 2026-11-30 | local, Ryzen 7 5800X3D, WSL2 | `a3eaa20` | 5.89 ms | 200.8 ms alone, 8.42 s with "Receber itens" | 11.6 s |
