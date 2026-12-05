# ADR 0045: Observability, part 1: operator alerts by email

Status: Proposed (2026-12-05). To be built later, as part of an observability milestone. The table of answers is the user's (2026-12-05). The design is Claude's proposal, to be confirmed when the milestone is planned.

## Context

Production failures are only written to the logs today. Nobody is told when something breaks:
- a provider stops answering (the Melhor Envio sandbox answered 500 to every cart request on 2026-12-05);
- a store's provider token is refused;
- a worker job keeps failing;
- the nightly backup does not run;
- the site goes down.

The Encomendo operator (the user) wants to learn about these failures by email, without the inbox filling up during a long outage.

`docs/architecture.md` lists "observability" under `platform/`, but nothing is built beyond structured `slog` logs, `/healthz` and `/readyz`.

## Decision

### The user's answers (2026-12-05)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Which failures | **All four groups:** providers down or refusing; internal errors (API 500s, worker jobs); backup and database; site down |
| 2 | How often | **The first occurrence at once, then at most one summary an hour** while it lasts, and a "voltou ao normal" email when it stops |
| 3 | To whom | **The operator's own email**, set only in production configuration (`ALERT_EMAIL`), never in the repository |

### What raises an alert

Each alert has a **key**: a kind plus what it is about. Repeats of the same key are grouped together.

| Group | Key (examples) | Raised by |
| --- | --- | --- |
| **Providers** | `provider:melhorenvio:unavailable`, `provider:asaas:refused`, `provider:meta:busy` | The Melhor Envio, Asaas and Meta clients, when a call ends unavailable (5xx, timeout, transport error) or refused in a way the store cannot fix |
| **Store needs to reconnect** | `provider:melhorenvio:reconnect:{store slug}` | A store's token refused (`needs_reconnect`). The store sees it on its own screen; the operator learns that it happened |
| **Webhook signatures** | `webhook:{provider}:bad-signature` | A webhook with a missing or wrong signature. Repeated ones may be an attack or a wrong secret |
| **Internal errors** | `http:500:{route}`, `worker:{job}` | The API's internal-error path (`respond/problem.go`, 500 `internal`), and every worker loop or outbox handler that gives up or keeps failing |
| **Database and cache** | `infra:postgres`, `infra:redis` | A worker probe every minute. The API's `/readyz` stays as it is |
| **Backup** | `backup:missing`, `backup:failed` | The backup job writes a heartbeat after each success. The worker alerts when the last success is more than 26 hours old, or the job reports a failure |
| **Site down** | — | An **external** uptime monitor, because a server that is down cannot send its own email. The monitor checks `https://api.encomendo.com.br/readyz`, the admin and one store page, and emails the operator |

### How often (answer 2)

- **First occurrence of a key:** an email at once, "[Encomendo] Falha: {descrição}", with the time, the count so far and what to check.
- **While it lasts:** at most one summary per key per hour, "[Encomendo] Ainda falhando: {descrição} ({n} vezes na última hora)".
- **When it stops** (no occurrence for an hour): "[Encomendo] Voltou ao normal: {descrição}", with the total and the duration.
- **Counters:** they live in Redis under a global, non-tenant prefix (`g:alerts:{key}`), so the API and the worker share them and several instances never send twice.
  - If Redis itself is down, an in-memory fallback per process limits each key to one email an hour, and `infra:redis` is raised.
- **A hard cap:** at most 30 alert emails an hour in total. Past it, one "[Encomendo] Muitos alertas" email lists the keys.

### What an email may carry

- The key, the provider or route, the error class (unavailable / refused / timeout / panic), counts and times, the store's slug or id when the key names one, and the request ids to look up in the logs.
- **Never:** tokens, secrets, request or response bodies, a client's name, phone, email, document or address, or a payment detail. Provider error texts are left out, because they can echo what was sent.
- This follows the existing logging rule ("never log tokens… mask customer email and phone", `backend/CLAUDE.md`).

### Where it lives

- **`platform/alerts`:** an `Alerter` with one method, `Raise(ctx, Alert{Key, Group, Summary, Store, RequestID})`. It never returns an error to its caller: an alert failing to send must never fail a request or a job. It is not a bounded context: it is operations, like the logger.
- **Callers:**
  - provider clients get the alerter in their options, as they get a logger;
  - the API's problem mapper raises on 500s;
  - the worker raises from its loops and the outbox relay's give-up path.
- **The digest and "voltou ao normal" sweep** runs in `cmd/worker` every minute.
- **Email goes through the existing SMTP sender** (`adapter/notify`), with ASCII subjects like the staff emails.
- **The backup heartbeat:** a tiny table `ops_heartbeats(name, at, ok)`, written by the backup job through a dedicated role with INSERT/UPDATE on that table only (no tenant data, no RLS needed). Alternatively the backup script sends its own failure email with the same SMTP settings. To decide when building.

### Configuration

- `ALERT_EMAIL`: one or more addresses, comma-separated. **Empty turns alerts off**, which is the default in development and CI.
- `ALERT_DIGEST_INTERVAL` (default 1h), `ALERT_RESOLVE_AFTER` (default 1h), `ALERT_HOURLY_CAP` (default 30).
- In development, alerts go to Mailpit when `ALERT_EMAIL` is set, so they can be tried locally.

### The external monitor (site down)

- **A free external uptime service** (for example UptimeRobot or Better Stack) checks every 5 minutes:
  - `https://api.encomendo.com.br/readyz`;
  - `https://admin.encomendo.com.br`;
  - one store page.
- It emails `ALERT_EMAIL`. The operator creates the account; `deploy/README.md` gets the steps.
- No code; listed here so the four groups are covered.

## Part of observability

This ADR is the alerting part. An observability milestone would also weigh:
- request metrics (latency and error rate per route);
- worker job metrics;
- log shipping and retention (Marco Civil art. 15 asks for 6 months of access logs: see the open point in `docs/product/store-terms.md`);
- traces.

Those need their own decisions and are out of scope here.

## Consequences

- The operator learns about provider outages, failing jobs, missing backups and downtime without reading logs.
- One more place where data could leak: the content rules above, and a test that renders every alert kind and checks it for tokens and personal data, keep it closed.
- Alerts depend on SMTP. If SMTP fails, nothing is sent (logged at ERROR). The external monitor is independent of it.

## Alternatives considered

- **Alert on every ERROR log line:** simplest, but noisy and too easy to leak data from a log message into an email. Explicit `Raise` points were chosen.
- **A hosted error tracker (Sentry and similar):** richer, but it sends stack traces and request data to a third party, and needs its own data-processing review. It could come later in the observability milestone.
- **WhatsApp or SMS alerts:** email was the user's preference. WhatsApp would also need the paid API that rule 8 limits to marketing campaigns.
