# Plan: Plans and billing (ADR 0049)

Twelve pull requests, in the order below. Each ships its tests (rule 5), and every bug found on the way starts with a failing test. Migrations 0045 and 0046 are taken here. 0044 is ADR 0048's `0044_drop_pix_key.sql`; if it has not landed first, the numbers follow landing order (ADR 0014).

Model per PR: **O** = Opus (schema, RLS, money rules, auth, cross-context), **S** = Sonnet (follows this plan and the ADR).

The design is ADR 0049. The screens and their pt-BR copy are in `docs/product/design-document.md`, "Planos e assinatura (ADR 0049)". The user's answers to the plan's four open questions (2026-12-05) are in the ADR:
- **Q1:** a trial with no plan chosen falls to Básico mensal.
- **Q2:** the Dono pays the installment cost of a yearly plan in up to 12x.
- **Q3:** the Dono cancels in Configurações › Plano.
- **Q4:** one trial per store.

## Order

1 → 2 → 3 → 4 → (5 and 6 in parallel) → 7 → 8 → 9 → 10 → 11 → 12.

`BILLING_ENABLED` stays off throughout. Nothing writes `unpaid` or changes a fee until PR 9's worker runs with the flag on. So every reader (`tenancy.RestoreTenant` in PR 2, the web in PR 10) ships before the user turns it on.

## PRs

1. **O — docs (this PR).** ADR 0049; this plan; `docs/architecture.md` 4.1, 4.2, 4.3, 5.4, 5.5, 7 and 12; the CLAUDE.md glossary rows; the design document's "Planos e assinatura (ADR 0049)".

2. **O — `domain/billing`, plus `identity` and `tenancy`.**
   - `plan.go`:
     - `PlanKey`, `Cycle`, `Feature`, `PlanPrice`;
     - `Catalogue`, checked on load, with `Includes` and `Compare` by rank.
   - `subscription.go` and `transitions.go`:
     - `StartTrial`;
     - `EndTrial`: the pending choice, else **Básico mensal** (Q1); with a cancel pending, `cancelled` and no invoice;
     - `IssueRenewal`, which issues nothing while a cancel is pending;
     - `RollPeriod`, which applies a pending change, or a pending cancel instead;
     - `MarkPastDue`, `Suspend`, `ApplyPaid` (re-dates on reactivation);
     - `ChangePlan`, refused while a cancel is pending (`ErrCancelPending`), and `CancelChange`;
     - `RequestCancel(today)`, which gives the effective date per state of ADR 0049 section 5: at once when the current period is unpaid (its invoice open on its due date, or past due), refused with an open proration (`ErrProrationOpen`), and `ErrNotCancellable` when suspended or cancelled;
     - `WithdrawCancel`;
     - `NextActionAt`.
   - `proration.go`: `Prorate` (round down, waived below R$ 5,00, plus the prepaid next period).
   - `invoice.go`: kinds `first` / `renewal` / `proration` / `reactivation`, with `Redate`.
   - `payment.go`:
     - sources, states, and one confirmed payment per invoice;
     - 12x only on a yearly-cycle invoice, each installment at least R$ 5,00;
     - `InstallmentLines(price, rates)` and the surcharge through `charge.CardCost` ("o cliente paga", anticipation off; Q2).
   - The rest: `calendar.go` (America/Sao_Paulo, 14 / 7 / 7 days), `details.go`, `events.go` (`PlanChanged`, `FeaturesRemoved`, `StoreSuspended{Reason}`, `StoreReactivated`, `InvoiceIssued`, `InvoicePaid`, `CancelRequested`, `CancelWithdrawn`, `SubscriptionChanged`), `errors.go` and `doc.go`.
   - `identity.PermBillingManage`, owner only (the role table test).
   - `tenancy.StatusUnpaid`, `Tenant.Unpaid()` and `ErrTenantUnpaid`. `RestoreTenant` accepts `unpaid`.
   - The `testkit` catalogue.
   - Tests:
     - the catalogue;
     - a proration table and a fuzz test (never negative, never above the difference);
     - every transition, allowed and refused;
     - the dates of the trial, renewal, grace and suspension;
     - the trial's end with a choice, with none (Básico, `FeaturesRemoved`) and with a cancel;
     - a cancel in each state, the effective date with a prepaid next period, withdrawing it, and a change refused while it is pending;
     - the 12x lines and surcharge (Profissional anual R$ 800,00 in 12x with the table rates gives R$ 808,34);
     - re-dating.

3. **O — migration `0045_billing.sql`** (`/new-migration`).
   - The tables, the seed and the backfill of ADR 0049 section 12, including `subscriptions.cancel_*` (all or none) and `billing_payments.surcharge_cents`.
   - RLS `system_or_staff` plus `not_store`, and the column grants.
   - `subscriptions_staff_guard`:
     - state, trial, period and grace stay unchanged, except `active` or `past_due` → `cancelled` with `cancel_effective_on` = today;
     - `plan` may only go up in rank;
     - `cancel_effective_on` may be set only to today or later, and cleared only before `cancelled`.
   - Staff `INSERT` of invoices: `proration` while `active`, `reactivation` while `cancelled` (at most one open).
   - `billing_sync_tenant` (fee and status; nothing for a trial not started; never touches `suspended`), owned by `encomendo_billing_fn`.
   - The `tenants.status` `CHECK`, the platform list grants and the audit triggers.
   - The role in `deploy/postgres/init.sql`, `init-prod.sh`, `deploy/README.md` and the testcontainers setup.
   - Tests:
     - integration: the trigger sets the fee and the status, and does nothing before a trial;
     - `migration_0045_test.go`: the backfill, and the seed equal to the testkit;
     - RLS: the five cases per table, the store page and client scopes reading none, the guard's refusals and its one allowed staff state move, invoice inserts by kind, system writes, platform columns.

4. **O — `app/billing` + Postgres adapter.**
   - Use cases:
     - `Plan` (`settings:read`), `Billing`, `SetDetails`, `PreviewChange`, `ChangePlan` (also the reactivation choice);
     - `CancelChange`, `Cancel` and `KeepSubscription`, each publishing `billing.subscription_changed`;
     - `Invoices`, `InstallmentLines` and `Pay`.
   - `System`: `Advance`, `ApplyEvents`, `Reconcile` (C22), `Remind`, `EnsureWebhook`.
   - Fakes. `adapter/postgres/billing_repo.go`, `models/billing.go`, `billing_platform.go`.
   - Contract suites in `test/contract/billingports`: the Repository against the fake and Postgres.
   - What 0045 requires of the writes:
     - write the subscription before the proration it issues (`subscriptions_staff_guard` refuses a plan change while a proration is open);
     - `Payment.MarkCreated` (creating → pending) in a system-scoped transaction, since payment updates are the system's;
     - staff never write the Asaas subscription id; staff `next_action_at` writes only move it earlier.
   - Tests:
     - `billing:manage` is owner only;
     - upgrade, downgrade, withdrawing a change;
     - a cancel in each state, and keeping the subscription;
     - `Reconcile` voids a renewal invoice and deletes or re-creates the Asaas subscription;
     - Pay reuses a pending payment, re-prices 12x on the server, and reconciles `creating`;
     - the events: confirmed, a duplicate refunded, a payment for a voided invoice refunded, a chargeback, an unknown event;
     - every worker step idempotent on replays;
     - `Features` with billing off.

5. **S — `adapter/asaas` billing client and fake.**
   - `billing.go` with the calls of ADR 0049 section 10, including the parent's `/myAccount/fees` and installment payments with `totalValue`.
   - `billing_assumptions.go` and fixtures `testdata/billing_*.json`.
   - `asaasfake`: parent customers, subscriptions and "Gerar próxima fatura", parent webhooks with `authToken`, `/myAccount/fees` for the parent, the `UNDEFINED` pay page with installments, and the dev actions.
   - Contract: the Provider against the fake and the fixtures.

6. **O — unpaid stores (the ADR 0022 amendment) + migration `0046_billing_store_access.sql`.**
   - 0046: `store_tenant` returns `unpaid`; `store_takes_online` requires `active`; the charge functions refuse a store that is not active; `store_plan()`; `asaas_billing_event`.
   - 0046 also repeats the 0045 backfill idempotently (`WHERE NOT EXISTS`) for the stores created between the two releases (C26), with a test that every store has exactly one subscription.
   - The Asaas customer: `asaas_billing_event` and the worker verify the customer's `externalReference` (the subscription id) before trusting `subscriptions.asaas_customer_id`, which staff set once; never the customer-id mapping alone.
   - `CheckStore` and `ErrTenantUnpaid`, and the session's `unpaid` flag (login, refresh and switch keep the store selectable).
   - Invitations refused. The store resolver and `TakesOrders` follow the status.
   - The router allow-list `worksWhileUnpaid` and `403 tenant_unpaid`.
   - The outbox relay covers `unpaid` stores (C19).
   - Tests:
     - RLS: an unpaid store's checkout insert and charge attempt are refused;
     - auth: selectable while unpaid, not while suspended;
     - HTTP: the owner passes on billing routes, everyone else is blocked.

7. **O — plan gating (the ADR 0043 amendment) + the charge re-price.**
   - `PlanFeatures` ports in `app/ads`, `app/leads` and `app/campaigns`, with `adapter/inproc/plan_features.go`, and `middleware/planfeature.go`.
   - The exemptions (`leads/today`, opt-outs, lead webhooks stored). The store page flags read `store_plan()`.
   - Outbox consumers: `billing.features_removed` and `billing.store_suspended` (both reasons) → `appads.System.PauseForPlan` and `appcampaigns.System.CancelForPlan`. That includes the trial's end on Básico (Q1).
   - The `app/charge` fix: on 22023 from `store_add_charge_attempt`, cancel the Asaas payment and price once more.
   - Tests:
     - each context refuses on Básico, and the exemptions pass;
     - the pause and cancel on each event;
     - the re-price.

8. **S — billing endpoints** (`/new-endpoint`; owner of `router.go`, `cmd/api/main.go` and `openapi.yaml` for this work).
   - Handlers and DTOs for the routes of ADR 0049 section 13. That includes `POST` and `DELETE /admin/billing/cancel` and `GET /admin/billing/invoices/{invoiceId}/installments`.
   - The webhook handler and the rate rules (`billing-pay`, `billing-webhook`, and one per route; `TestRouter_EveryRouteHasARule`).
   - `config/billing.go` and the wiring.
   - The problem codes, including `billing_cancel_pending` and `billing_not_cancellable`.
   - `openapi.yaml` and `pnpm api:types`.
   - Tests:
     - routes and codes;
     - the webhook token (constant time, 401, unknown customer 200, 413, 429);
     - 404 while billing is off;
     - the client visibility test (no billing field in any store page answer).

9. **S — the worker's billing loop.**
   - The inbox, `Reconcile` through the relay, `Advance` every 15 minutes (cancels that take effect included), `Remind` at 09:00, and `EnsureWebhook`.
   - An outbox consumer of `tenancy.tenant_created` that inserts `billing.New`'s subscription in the store's system scope (C26), idempotent on the store's unique row.
   - The e-mail templates, including the trial e-mails that say "Básico mensal" when nothing was chosen, and the cancel e-mails.
   - Tests: `cmd/worker/main_test.go` (schedule and deadline); each e-mail once (`billing_notices`).
   - Also (decided while building, ADR 0049 C27 and section 11): the Asaas jobs keep the unpaid stores, so a client's payment confirmed after the store went unpaid is still credited; `deploy/docker-compose.prod.yml` passes the `ASAAS_*` and `BILLING_*` variables to the api and the worker; the contract cases of `ads.paused_for` and the plan's cancel reasons left by PR 8.
   - **Built** on `feat/billing-worker`. Hand-off to PR 10: the e-mails link to `/configuracoes/plano`, so the web's `plan` route should live there (or `appbilling.PlanPath` changes with it).

10. **S — web: Configurações › Plano.**
    - The API client and types; `storeFeatures` (`loadPlan`, `planIncludes`, a 404 meaning everything included); the menu gating.
    - The `plan` route (`billing:manage`, `allowWhenUnpaid`) with its screens:
      - `PlanStatus` (the trial text with and without a choice, the pending change, the pending cancel with "Manter a assinatura");
      - `PlanCards`, `PlanChangeDialog`, `BillingDetailsForm` and `InvoiceList`;
      - `PayInvoiceDialog`, whose 12x lines show the "Acréscimo do cartão";
      - `CancelSubscriptionDialog` and `PlanUpsell`.
    - `BillingBanner` in the dashboard layout, the `tenant_unpaid` routing, the "Pagamento pendente" picker mark, and the upsell in Configurações › Anúncios.
    - Tests:
      - Vitest for each of the above;
      - Playwright at 390 × 844: choose a plan and pay on the fake, Básico hides the menus, a suspended Dono sees only Plano, cancel and keep;
      - the Android shell still builds.

11. **O — terms v2.**
    - `docs/legal/termos-pagamento-asaas.md` version 2.
    - `docs/product/store-terms.md`: 6.1, 6.2, 8.1.2, 10.1, 10.2, and 11.1 as worded in ADR 0049 section 14.
    - `docs/product/privacy-notice.md`.
    - `app/charge` `TermsVersion` 2 and the Pagamento re-accept prompt. The terms acceptance is kept on the subscription.
    - **Built** (backend and docs) on `feat/billing-terms`: both `TermsVersion`s are 2 (ADR 0049 C30); the API already carried the "terms changed" fact, so only descriptions changed. With it, the security review's two fix-ups: C28 (no new store for the Dono of an unpaid one, `409 owns_unpaid_store`) and C29 (0046's `online_fn_read` on `tenants` bounded to the client's own stores). Hand-off to the web: `paymentTerms.ts` becomes version 2 with the new text and label `2026-12-05` (its test reads `docs/legal/termos-pagamento-asaas.md`), the open-account form sends `terms: 2`, Plano shows that the terms changed when `termsAccepted < termsVersion`, and the create-store form shows `owns_unpaid_store`.

12. **S — e2e.**
    - Backend e2e with `fakeasaas` and `BILLING_ENABLED`:
      - trial → (SQL moves the trial end into the past) → a Básico invoice and ads refused (Q1) → pay → active;
      - overdue → suspended → the owner pays → reactivated;
      - cancel → (SQL moves the period end) → unpaid → choose a plan → pay → active;
      - a yearly invoice in 12x with the surcharge.
    - Playwright flows. The CI env for the billing profile, which needs the `workflow` token scope to push.
    - **Built (backend)** on `feat/billing-e2e`, in `backend/test/e2e/billing_test.go`; the Playwright flows stay with PR 10. Decided while building:
      - **Time is moved by SQL, the worker by a restart.** The cases move a date of the subscription into the past as the platform could (the trial's end, an invoice's due date, the grace, the period), with triggers off for that one statement, then restart the worker, whose first round takes every step due. The loop alone waits 15 minutes (`AdvanceEvery`), and no setting shortens it. They never write a state.
      - **Flows covered:**
        - the trial starts at 70 basis points and ends on Básico mensal (Q1) with the first invoice, due that day; paying needs the Dados de cobrança (`billing_details_required`); the Dono pays on the fake, the store is active at 100;
        - an unpaid invoice makes the store past due, then suspended (`tenants.status = unpaid`): staff and the Dono get `tenant_unpaid` on admin routes, only the Dono reads Plano, the store page takes no order (`store_not_taking_orders`); paying the payment Asaas still holds reactivates it;
        - Básico answers `plan_feature_unavailable` on the ads routes; the upgrade to Profissional takes effect at once, drops the rate to 70, opens them and issues the proration invoice (a second change is `billing_invoice_open`);
        - a cancel at the period's end, `billing_cancel_pending` on a change, "Manter a assinatura"; the cancel taking effect makes the store unpaid, then choosing a plan and paying the reactivation brings it back;
        - a yearly first invoice in 12x: the lines, the "Acréscimo do cartão" on the payment and never on the invoice, the rate of Básico anual.
      - **The cases skip** without `E2E_WORKER_RESTART_CMD`, without the fake Asaas, or when `GET /admin/plan` answers 404 for a minute (billing off, decided once for all cases). The ads gate is checked only with `META_ENABLED`, the store page's `takesOrders` only with `ASAAS_ENABLED`.
      - `approveAccount` of the payment cases sends `terms: 2`: PR 11's version 2 left it refused.
      - **Not covered:** a chargeback, the e-mails (the worker's own tests keep each once), and Asaas's real sandbox (the go-live checks).
    - **The CI env for the e2e job** (in `.github/workflows/backend.yml`; the restart command there starts with `cd "$GITHUB_WORKSPACE"`, since the test runs it from its own folder). The job today starts `postgres redis api` only; the billing cases and the payment cases need the worker and the fakes. The whole suite passes this way (89 s locally).
      - Start step:
        ```bash
        cp .env.example .env
        cat >> .env <<'EOF'
        ASAAS_ENABLED=true
        BILLING_ENABLED=true
        BILLING_LIVE_SINCE=2026-12-01
        META_ENABLED=true
        COMPOSE_PROFILES=payments,ads
        OUTBOX_INTERVAL=5s
        EOF
        docker compose --env-file .env -f deploy/docker-compose.yml up -d --build --wait api worker fakeasaas fakemeta
        ```
        `BILLING_LIVE_SINCE` is any day up to today. The billing webhook token and e-mail, the fake Asaas keys and the sealing keys are the compose file's development defaults. `OUTBOX_INTERVAL` is optional (the minimum is 5s, the default 30s; every wait is 90 s).
      - Test step, from the repository root, with the defaults of `harness_test.go` for every address:
        ```bash
        E2E_WORKER_RESTART_CMD="docker compose --env-file .env -f deploy/docker-compose.yml restart -t 2 worker" \
          go test -count=1 -tags e2e ./test/e2e/...   # working-directory: backend
        ```
      - On failure, print the logs of `api worker fakeasaas`, not only `api migrate`.
      - Locally in a worktree: `scripts/worktree-env.sh <slot>`, the lines above in `.env` plus `FAKEASAAS_PORT`, `FAKEASAAS_TLS_PORT` and `FAKEMETA_PORT` of its own, and `E2E_API_URL`, `E2E_MAILPIT_URL`, `E2E_PLATFORM_DATABASE_URL`, `E2E_REDIS_URL`, `E2E_FAKEASAAS_URL` and `E2E_FAKEMETA_URL` pointing at those ports.

## Before go-live (the user turns `BILLING_ENABLED` on)

- [ ] **Lawyer review:**
  - the store terms (plans, the fall to Básico, cancel, suspension);
  - the payment terms version 2 and the privacy notice;
  - the right of withdrawal (CDC art. 49) for a Dono with a CPF;
  - the NFS-e for the plan's price.
- [ ] **The parent webhook token:**
  - `ASAAS_BILLING_WEBHOOK_TOKEN` is set in the production env only (at least 32 characters);
  - `EnsureWebhook` registered the webhook, checked in Asaas's panel;
  - a test event reaches `/api/v1/webhooks/asaas-billing`.
- [ ] **Sandbox checks** of every assumption in `adapter/asaas/billing_assumptions.go`:
  - `UNDEFINED` on subscriptions;
  - when a subscription's payments are generated;
  - what deleting a subscription does to its pending payments;
  - installments on parent payments with `totalValue`;
  - the parent's `/myAccount/fees` card bands;
  - refunds of installments;
  - the chargeback events;
  - `externalReference` filters.
- [ ] **The parent account:** the production API key in `ASAAS_API_KEY`, and the account approved for Pix, boleto and card.
- [ ] **The role:** `encomendo_billing_fn` exists in production (`deploy/postgres/init-prod.sh`) before migration 0045 runs.
- [ ] **The date:** `BILLING_LIVE_SINCE` is chosen, knowing every existing store's trial ends 14 days later. Those that choose nothing fall to Básico mensal that day, and their ads pause.
- [ ] **The readers:** PR 2 and PR 10 are deployed. The SMTP for the Dono's e-mails works.
- [ ] **The way back:** `deploy/README.md` has the SQL that clears `unpaid` if billing is turned off after going live.
