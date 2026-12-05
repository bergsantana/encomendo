# ADR 0049: Plans and billing

Status: Accepted (2026-12-05).
- The two tables of answers are the user's (2026-12-05) and bind the design.
- Everything under "Claude's choices" (C1 to C30) is Claude's, made while planning and writing this record. Each one keeps the answers, the dependency rule and tenant isolation; the user may still change any of them.
- C7, C11, C20 and C21 were the plan's open questions Q1 to Q4. The user answered them on 2026-12-05. Three answers overrode the plan's defaults: Q1 (Básico, not Profissional), Q2 (the Dono pays the installment cost) and Q3 (the Dono cancels in the app). Q4 kept the default.

Amends:
- `docs/architecture.md`:
  - 4.1: the worker gets a billing loop.
  - 4.2 and 4.3: the new `billing` context. The `tenancy/plan.go` file that 4.2 listed is never written: plans live in `billing`.
  - 5.4: the new permission `billing:manage`.
  - 5.5 and 7: the billing tables, the `encomendo_billing_fn` role and migrations 0045 and 0046.
  - 12: the "Plans and billing" question is answered.
- ADR 0022: a third store status, `unpaid`, with its own rules (C4, C5). The platform's `suspended` is unchanged and wins over it. The ADR's open point, whether a suspension for billing should also stop the person, is answered no: it stops the store only.
- ADR 0039 section 4, and ADR 0048 answer 6 and choice E: the Taxa do Encomendo is the rate of the store's plan. Postgres writes it from the plan (C3), and the platform no longer types it. The payment terms get a version 2 (C18).
- ADR 0043: Anúncios, Interessados and Campanhas de WhatsApp depend on the plan (C12, C13). The permissions `ads:connect`, `ads:manage` and `ads:read` don't change.
- `docs/product/store-terms.md` (rewritten in PR 11, section 14 below): 6.1 and 6.2 (plans and rates), 10.1 and 10.2 (suspension for non-payment) and 11.1 (the Dono cancels in Configurações › Plano, no longer through support).
- `CLAUDE.md`: the glossary rows.

Plan: `docs/plans/plans-and-billing.md`.

## Context

- ADR 0048 made the Taxa do Encomendo a per-store value, written by the platform, "until plans exist".
- `docs/architecture.md` section 12 left "Plans and billing" open. Milestone 2 left plans out of `domain/tenancy` because no product document defined them.
- On 2026-12-05 the user gave the plans, their prices and rates, what Básico loses, how Encomendo collects, the trial and what happens when a store doesn't pay.

Three facts of the code shaped the design:

- **A suspended store locks its Dono out.** Under ADR 0022, a suspended store can't be selected in a session, and every admin route refuses it. So a store suspended for not paying could not reach the screen where it pays. Billing needs a second kind of suspension that still lets the Dono pay.
- **Only the platform can write the fee.** `encomendo_app` has no `UPDATE` on `tenants.fee_basis_points` (0042). `store_add_charge_attempt` also requires an attempt's rate to equal the store's current rate, so a plan change can race a store page payment.
- **Two contexts can't call each other** (`backend/CLAUDE.md`). Ads, leads and campaigns must read the plan from billing, so billing reaches them only through outbox events.

## Decision

### The user's answers (2026-12-05)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Plans and prices | **Básico:** R$ 50,00 por mês + 1% por venda, or R$ 500,00 por ano + 0,85%. **Profissional:** R$ 110,00 por mês + 0,7%, or R$ 800,00 por ano + 0,6%. **Avançado:** R$ 220,00 por mês + 0,25%, or R$ 1.800,00 por ano + 0,21% |
| 2 | Features per plan | Profissional and Avançado include Anúncios na Meta (Instagram, Facebook and WhatsApp) and Campanhas de WhatsApp. **Básico hides Anúncios, Interessados and Campanhas**, and the server refuses them too. Profissional and Avançado differ only in price and rate |
| 3 | The rate per sale | The plan's rate, on each Asaas payment: the sinal and the saldo each pay it. A payment recorded by hand pays none (ADR 0048 answers 5 and 6) |
| 4 | How Encomendo collects | **An Asaas subscription on Encomendo's own account.** The Dono pays by Pix, boleto or card in Configurações › Plano. It is built against `fakeasaas` and stays off in production until the user switches it on |
| 5 | Trial | **14 days of Profissional**, for new stores and for stores that already exist |
| 6 | A store that doesn't pay | **7 days of grace, then the store is suspended.** Staff are refused and the store page takes no orders. **Data is kept** |

### The user's answers to the plan's open questions (2026-12-05)

| # | Question | Answer |
| --- | --- | --- |
| Q1 | The trial ends and no plan was chosen | **The store falls to Básico mensal** (R$ 50,00 por mês + 1%). At the trial's end, Anúncios, Interessados and Campanhas turn off with the effects of C13: running ads are paused and scheduled campaigns are cancelled. The rate becomes 1% (100 basis points), and the first invoice is Básico mensal |
| Q2 | Yearly in up to 12x on the card: who pays the installment cost | **The Dono pays it.** The installments carry an "Acréscimo do cartão", computed by the backend from Asaas's card rates, as the clients' "Acréscimo do cartão" is. It is not "sem juros" |
| Q3 | Can the Dono cancel the subscription in the app | **Yes, in Configurações › Plano.** "Cancelar assinatura" takes effect at the end of the paid period, with no refund. The Asaas subscription stops renewing. Then the store becomes unpaid (C5), and its data is kept. Choosing a plan and paying reactivates it. During the trial, cancelling ends the trial at its end with no invoice, and the store becomes unpaid then |
| Q4 | One trial per store or per person | **One per store** |

### Claude's choices

| # | Choice | Why |
| --- | --- | --- |
| C1 | **A new bounded context, `billing`** (`domain/billing`, `app/billing`), in neither `tenancy` nor `charge` | Billing has its own aggregate and lifecycle, its own Asaas key (the parent's), webhook, inbox and worker loop. Its money flows the other way: the store pays Encomendo, while `charge` is a client paying a store through subaccount keys. `tenancy` stays about who and where |
| C2 | **The plan catalogue is data.** `billing_plans` is a global, read-only table (key, cycle, version, price in cents, fee in basis points, rank, features), seeded by migration. Subscriptions and invoices point to the exact (key, cycle, version) row | Same precedent as workflow presets and templates. SQL (the fee trigger, the staff guard, `store_plan()`) reads the rates without copying them. A price change is a migration that adds a version; stores keep their old price until their period ends |
| C3 | **The fee follows the plan, written by Postgres.** A trigger `billing_sync_tenant()` (`SECURITY DEFINER`, owned by a new `NOLOGIN` role `encomendo_billing_fn`) runs on every insert or update of the subscription's plan, cycle, version, state and trial end, and sets `tenants.fee_basis_points` from the `billing_plans` row. No scope can type a rate. During the trial the rate is Profissional mensal's (70 basis points). Each attempt keeps its own rate (ADR 0048), so only new attempts get a new rate | Avoids a tenancy↔billing cycle, and the rate can't drift from the plan. Every plan rate is at or below today's 1% |
| C4 | **A store suspended for billing has `tenants.status = 'unpaid'`.** The `CHECK` widens to `active` / `suspended` / `unpaid`. Only the same trigger writes it, from the subscription's state: `suspended` or `cancelled` give `unpaid`, every other state gives `active`. The trigger never touches a store the platform `suspended` | Every existing `status = 'active'` filter (worker lists, `ads_stores`, `shipping_stores` and the rest) skips the store with no change: fail closed |
| C5 | **What `unpaid` does:** section 8 | The Dono must be able to pay. Clients are never told about the store's bill. The store page stays up, for the reason ADR 0048 gave against unpublishing |
| C6 | **One calendar.** Every billing date is a day in America/Sao_Paulo (Asaas's zone). Trial 14 days, grace 7 days, the renewal issued 7 days before the period ends (section 2) | Testable with a fixed clock |
| C7 | **Q1: the trial ends on the plan chosen, else on Básico mensal** (version 1). Falling to Básico removes features exactly as a downgrade does (C13) | The user's answer. The trial's banners and e-mails say it from the first day (design document) |
| C8 | **Periods are dates; payment never moves them, except on reactivation** (section 3) | Fair, and the Asaas schedule changes only on reactivation |
| C9 | **Asaas objects on the parent account:** one customer per store, one subscription (`billingType: UNDEFINED`) for the renewals, and one-off payments for everything off the schedule (section 10) | Follows the user's "Asaas subscription". Every off-schedule call is one the fake already supports |
| C10 | **An upgrade takes effect at once, prorated by days; a downgrade or a cycle change takes effect at the end of the paid period** (section 4) | The simplest fair rule. Every amount comes from the backend's preview |
| C11 | **Q2: yearly invoices may be paid in up to 12x on the card, and the Dono pays the installment cost.** It is a one-off card payment in installments on the parent account. The surcharge is `charge.CardCost` with "o cliente paga", no anticipation, and Encomendo's own card rates (section 6) | The user's answer. Reusing the clients' formula makes the Dono's number the same kind of number the store's clients see. Asaas subscriptions take no installment count (to confirm in the sandbox) |
| C12 | **Feature gating in four layers**, the app layer authoritative (section 9) | One check per layer that could leak a feature |
| C13 | **When features go (downgrade, Básico at the trial's end, suspension, cancel):** ads are paused at Meta, queued and scheduled campaigns are cancelled; connections, templates, consents, Interessados and results are kept and hidden (section 9) | The store must not keep paying Meta for ads it can't see. Nothing is deleted |
| C14 | **`identity.PermBillingManage` (`billing:manage`), owner only.** `GET /admin/plan` needs only `settings:read`, so every role gets the plan's features and banners | Paying Encomendo is a different concern from `payment:account`, the store's own receiving account |
| C15 | **Dados de cobrança** are a name, a CPF or CNPJ and an e-mail for invoices. The document goes to Asaas, and Encomendo keeps it masked only (`billing_document_masked`), like the CPF of ADR 0039 answer 7 | Less personal data. A change means typing it again |
| C16 | **`BILLING_ENABLED`, off by default and in production.** Off: the billing routes answer 404 (after authn and the store checks), the worker skips billing, every feature is included and the fee stays the per-store value of ADR 0048. The subscription rows exist (backfilled), but no trial has started | Matches `ASAAS_ENABLED` and `META_ENABLED` |
| C17 | **API compatibility.** `TenantSummary.status` keeps its enum `[active, suspended]`. An unpaid store answers `status: active` plus a new optional `unpaid: true` | A new enum value would break the frozen KMP app and cached web bundles. Only new fields and codes are added |
| C18 | **Terms.** The payment terms get a version 2, and the store terms a plans section (section 14). The Dono accepts them in Plano on saving the Dados de cobrança, recorded on the subscription. A version 1 acceptance stays valid, because no plan rate exceeds 1%, so nothing is blocked | — |
| C19 | **The outbox relay also covers `unpaid` stores** (`status IN ('active', 'unpaid')`). Every other worker loop still skips them, but the billing loop and the Asaas jobs of C27 | The effects of a suspension or a cancel, and events already in flight, still run |
| C20 | **Q4: one trial per store.** A store's subscription row is made once, and a trial starts only from `trialing` with no trial end | The user's answer. A trial per person would need a read across stores |
| C21 | **Q3: a cancel is a pending fact on the subscription**, like a pending plan change, with its date, who asked and when. "Manter a assinatura" withdraws it until it takes effect. It takes effect at the end of the last paid period (the next period's end when its renewal is already paid), at the trial's end during the trial, and **at once when the current period is unpaid** (its invoice still open, on its due date or past due), because no paid period is left. It is refused while an upgrade's prorated invoice is open (section 5) | The user's answer, made exact for each state. "At once when unpaid" gives the Dono nothing the grace didn't already give, and refusing during an open proration stops a free upgrade |
| C22 | **A staff request writes the subscription and at most one new open invoice.** Voiding or re-issuing invoices, and every Asaas call except creating a payment for Pay, run in the worker as the system, from the outbox event `billing.subscription_changed` (`appbilling.System.Reconcile`) | `billing_invoices` `UPDATE` stays system-only, and Asaas is never called inside a staff transaction (the ADR 0039 rule). The relay runs every `OUTBOX_INTERVAL`, so the delay is seconds |
| C23 | **A paid invoice is never refunded for a cancel or a downgrade.** Only a duplicate payment, or a payment for an invoice voided before it confirmed, is refunded by the system | Q3 says no refund. A payment that arrives for nothing is not Encomendo's to keep |
| C24 | **Names:** `billing.PlanKey`, `billing.Cycle`, `billing.PlanPrice`, `billing.Catalogue`, `billing.Feature`, `billing.Subscription`, `billing.Invoice`, `billing.Payment`, `billing.Details`, `billing.Prorate`, `Subscription.ChangePlan` / `CancelChange` / `RequestCancel` / `WithdrawCancel`, `tenancy.StatusUnpaid`, `tenancy.ErrTenantUnpaid`, `identity.PermBillingManage`. pt-BR: "Plano", "Assinatura", "Teste grátis", "Fatura", "Dados de cobrança", "Cancelar assinatura", "Manter a assinatura", "Pagamento pendente" | Each is the word of the user's answers or of the glossary. "Fatura" is never "Cobrança", which is `charge.Charge` |
| C25 | **The rate never goes down for unpaid days.** Outside the trial, while the current period's invoice is not paid, `billing_sync_tenant` writes the higher of the store's current rate and the plan's. The period's invoice is one of any kind but a proration (a reissued one included) for the period's first and last day, in the subscription's cycle. The plan's own rate applies once it is paid: a second trigger on `billing_invoices` re-syncs the store when an invoice changes state or is re-dated, since paying touches no subscription. The sync locks the store's row first, so two syncs of one store take turns. An upgrade on a paid period still lowers the rate at once (C3). The old invoice of a period changed while unpaid, paid before Reconcile voids it, pays nothing: `ApplyPaid` refuses an invoice of the current period that no longer prices it (`fitsCurrent`), and its payment is refunded (C23) | A change on an unpaid period applies at once (section 3), so without this a store could move to Avançado (0,21%) on its due date, sell through the grace at the lower rate, move back and pay Básico, or pay the stale R$ 50,00 Básico invoice for a year of Avançado. Raising the rate at once is fine: it is never a gift |
| C26 | **New stores get their subscription row from the worker.** On `tenancy.TenantCreated` the worker inserts `billing.New`'s row in the store's system scope (PR 9); store sign-up runs with no user and no system mark, so it cannot. `0046` repeats the `0045` backfill idempotently (`WHERE NOT EXISTS`) for the stores created between the two releases | The row must exist for every store before billing is switched on, and neither `tenancy` nor the sign-up scope may write billing's tables |
| C27 | **The Asaas jobs keep the unpaid stores.** The charge inbox (`WithDueChargeEvents`) and the accounts' read-backs (`WithPaymentAccount`) list `status IN ('active', 'unpaid')`, and an unpaid store's expired checkouts stay with the Asaas jobs (`WithExpiredCheckouts`), which cancel their payments at Asaas first. Only the platform's `suspended` is left out (decided while building PR 9) | A client's Pix shown before the store stopped paying Encomendo, or a card already paid, may confirm after the store went unpaid. That money is the client's: it is still read back and credited to the order, a refund or a chargeback still reaches it, and an open Pix of an expired checkout is still cancelled. Nothing of the store's bill reaches the client, and an unpaid store still takes no new payment (0046) |
| C28 | **The Dono of an unpaid store creates no other store.** `POST /api/v1/admin/tenants` answers `409 owns_unpaid_store` ("Uma loja sua está suspensa por falta de pagamento. Reative-a em Configurações › Plano antes de criar outra.") while the caller is the owner of any store whose status is `unpaid`, whichever store the session has selected. `apptenancy.Service.CreateTenant` reads the caller's memberships in a scope of the user alone (the store picker's read, ADR 0010) before it creates anything; `tenancy.ErrOwnsUnpaidStore` matches `shared.ErrConflict`, not `ErrTenantUnpaid`. A member who owns nothing unpaid, and the Dono of a store the platform `suspended`, are not refused (decided in the security review of PRs 4 to 9, finding L1) | One trial per store (Q4) let a Dono who stopped paying open a new store and a new 14-day trial instead of paying. A cancelled store is unpaid too, so the Dono reactivates it (or asks support to close it for good, store terms 11.1) before opening another. A new person with a new e-mail can still open a store: that is one trial per store, as Q4 chose over one per person |
| C29 | **A client learns the status of only the stores of its own orders.** In `0046`, `online_fn_read` on `tenants` (the read of `store_takes_online` in a client account's scope) is bounded by `EXISTS` an order of that store linked to the client, as 0021's `store_fn_read` is; `encomendo_online_fn` gets `SELECT (tenant_id, client_account_id)` on `orders` and a policy of the client's own orders for that subquery (finding L2) | `store_takes_online` is callable by `encomendo_app` with any store's id. With approved accounts, a client scope could otherwise tell an active store from an unpaid one anywhere, which section 8 keeps from every client. Minhas encomendas asks only about the stores of the client's orders, so nothing it shows changes |
| C30 | **Payment terms version 2 is `TermsVersion` 2 for both contexts.** `app/charge.TermsVersion` and `app/billing.TermsVersion` are both 2, the label `2026-12-05` (version 1, `2026-12-02`, stays readable). The two packages may not import each other, so a test in `adapter/http/handler/dto`, which maps both, keeps them equal. The "terms changed" fact already exists: the payment account's `termsAccepted`, `termsCurrent`, `termsLabel` and `needsTerms`, and the billing view's `termsAccepted` and `termsVersion`; nothing new is added to the API. Saving the Dados de cobrança accepts the current version (built in PR 11) | Pagamento's "Ler e aceitar" (ADR 0039) already asks without blocking, which is what C18 needs, and the Dono accepts the same text in Plano |
| C31 | **A suspended store may choose a plan, as a cancelled one does.** The domain already allowed it: with the current period unpaid (due today, past due or suspended) a change applies at once and the worker voids the open invoice and issues it again at the chosen plan and cycle, with the same due date and grace (section 3). Plano now shows the plan cards to a suspended Dono, and the preview says so with `reissues: true`; paying the new invoice reactivates the store as any payment while suspended does. The dialog's text and the notice after it are in the design document (decided while closing the billing gaps) | A Dono who cannot pay Profissional may still pay Básico to come back, instead of cancelling first. Nothing new was needed in the domain, the database or the worker; only the web hid the cards |
| C32 | **Every day count, date and amount the billing screens show comes from the API** (CLAUDE.md: the backend calculates dates and prices). `StorePlan` gained `trialDaysLeft`, `cancelDaysLeft`, `firstInvoiceOn`, `suspendedOn`, `overdueOn` and `unpaid`; `PlanOffer` gained `yearlySavingCents` (yearly rows, 12 × the current monthly price less the yearly one, never below zero); `BillingInvoice` gained `overdue`, `paidOn` and, for an invoice paid in installments, `installments` and `surchargeCents` from its confirmed payment; `PlanChangePreview` gained `reissues`, and `daysLeft` and `until` for an upgrade's proration. Days are counted on the billing calendar (`billing.Today`, UTC−3). The web keeps only the windows of the banners (3 and 7 days), compared with the API's counts (decided while closing the billing gaps) | The web had been counting days between two dates, subtracting prices for "Economize" and slicing a UTC timestamp for "Paga em", which gave the wrong day after 21:00 in Brazil. One count, in Go, tested with a fixed clock |

### 1. The plan catalogue (version 1)

| Plan | Cycle | Price | Rate per sale | Rank | Features |
| --- | --- | --- | --- | --- | --- |
| `basico` | `monthly` | R$ 50,00 (5000) | 1% (100) | 1 | — |
| `basico` | `yearly` | R$ 500,00 (50000) | 0,85% (85) | 1 | — |
| `profissional` | `monthly` | R$ 110,00 (11000) | 0,7% (70) | 2 | `ads`, `leads`, `campaigns` |
| `profissional` | `yearly` | R$ 800,00 (80000) | 0,6% (60) | 2 | `ads`, `leads`, `campaigns` |
| `avancado` | `monthly` | R$ 220,00 (22000) | 0,25% (25) | 3 | `ads`, `leads`, `campaigns` |
| `avancado` | `yearly` | R$ 1.800,00 (180000) | 0,21% (21) | 3 | `ads`, `leads`, `campaigns` |

- Every plan includes orders, purchasing, stock, production, the store page, online payment and shipping.
- `billing.Catalogue` is checked on load: three plans, two cycles each, ranks strictly ordered, rates from 1 to 1000. The test catalogue (`testkit`) equals the seed, and a migration test compares them.

### 2. The subscription and its timings

**States:**
- `trialing`, `active`, `past_due`, `suspended`, `cancelled`.
- `active` means in good standing: no invoice is past its due date. An open invoice not yet due is still `active`.
- A subscription carries at most one pending fact: a plan change (`pending_*`, section 4) or a cancel (`cancel_*`, section 5). A cancel is pending only in `trialing` or `active`; elsewhere it takes effect at once or is refused.

**Timings (C6).** D is the due date of the invoice in question.

**Month ends.** A period ends on the same day one month or one year later, or on the month's last day when that month has no such day (31 January → 28 February; 29 February → 28 February a year later). The next period counts from that end, so a period that started on the 31st stays on the 28th after February and never returns to the 31st (`billing.Cycle.End`).

| Event | When (Brazil dates) | Effect |
| --- | --- | --- |
| Trial start | Billing is live: the later of the store's `created_at` and `BILLING_LIVE_SINCE` | `trial_ends_at` = start + 14 days. The rate becomes 70 basis points. The Dono gets an e-mail |
| Trial reminders | 3 days and 1 day before the end | Banner and e-mail. With no plan chosen they say the store falls to Básico mensal and what turns off |
| Trial end | `trial_ends_at` | With a cancel pending: state `cancelled`, no invoice, the store becomes `unpaid` (section 5). Otherwise the plan becomes the pending choice, or **Básico mensal** when nothing was chosen (C7). Falling to Básico publishes `billing.features_removed` (C13). A `first` invoice is issued, due that day. State `active` |
| Renewal issued | `period_end` − 7 days | A `renewal` invoice at the pending change's price if one exists, else the current price, due on `period_end`. Not issued while a cancel is pending |
| Period roll | `period_end` | The pending change applies (Básico publishes `billing.features_removed`). A pending cancel takes effect instead (section 5). Otherwise a new period starts whether or not its invoice is paid |
| Past due | D + 1 | `past_due`; `grace_ends_at` = D + 8. Banner and e-mail |
| Suspension warning | D + 6 | E-mail "Sua loja será suspensa em 2 dias" |
| Suspension | D + 8 | `suspended`. The trigger sets `tenants.status = 'unpaid'`. `billing.store_suspended` (reason `unpaid`) is published, the Asaas subscription is deleted, and the Dono gets an e-mail |
| Payment confirmed | When Asaas confirms it | Section 3 |

### 3. Periods and reactivation (C8)

- **First invoice paid:** the period is [D, D + cycle). The Asaas subscription is created with `nextDueDate` = the period's end.
- **Renewal paid on time or within grace:** the dates don't move.
- **Each period's end** comes from its start by `billing.Cycle.End`, clamped to the month's last day (section 2), so re-dated periods never return to the 31st either.
- **Paid while `suspended`:** the invoice is re-dated to [payment date, payment date + cycle), the state returns to `active`, and the trigger sets the store `active`. `billing.store_reactivated` is published and the Asaas subscription is created again.
- **Reactivation after a cancel (`cancelled`):** the Dono chooses a plan and cycle. That writes the choice as pending and inserts one open `reactivation` invoice, due that day. Paying it starts the period on the payment date, as above. An unpaid `reactivation` invoice never suspends anything: the store already is.
- **A plan change while overdue** (`past_due` or `suspended`): the worker voids the overdue invoice and issues it again at the chosen plan and cycle, with the same due date and grace. There is no proration.
- **Features come back** with the plan, at once; nothing that was paused or cancelled resumes by itself.

### 4. Plan changes and proration (C10)

**An upgrade (a higher rank, same cycle) takes effect at once.**
- The plan becomes the new one, the fee changes in the same transaction (C3), and the features turn on.
- A `proration` invoice is due that day:
  - the amount is ⌊(new price − old price) × days left ÷ days in the period⌋;
  - plus the whole price difference when the next period's renewal is already paid;
  - **waived below R$ 5,00** (Asaas's minimum).
- An unpaid renewal invoice already issued is voided and issued again at the new price (by the worker, C22).
- Refused while a `proration` invoice is still open (`409 billing_invoice_open`).
- Examples:
  - Básico mensal → Profissional mensal on day 10 of 30: 6000 × 20 ÷ 30 = **R$ 40,00**.
  - Básico anual → Avançado anual with 100 of 365 days left: 130000 × 100 ÷ 365 = **R$ 356,16**.

**A downgrade, or any cycle change, takes effect at the end of the paid period.**
- It is written as the pending change. If the next renewal is already paid, it applies at the end of that period.
- A renewal invoice issued but not paid is voided and issued again (by the worker).
- The Dono can withdraw it ("Manter o plano atual").

**During the trial,** any choice is written as pending and takes effect at the trial's end, whatever its direction. The trial stays Profissional.

**While a cancel is pending,** every change is refused (`409 billing_cancel_pending`): the Dono first taps "Manter a assinatura".

### 5. Cancelling the subscription (Q3, C21)

**Who:** the Dono (`billing:manage`), in Configurações › Plano, after a confirmation that names the date.

**When it takes effect (`Subscription.RequestCancel(today)`):**

| State | Takes effect | At the request |
| --- | --- | --- |
| `trialing` | At the trial's end | A pending plan choice is dropped. No invoice will be issued |
| `active`, the current period paid | At the end of the last paid period: `period_end`, or the next period's end when its renewal invoice is already paid | A pending plan change is dropped. A renewal invoice not yet paid is voided, and the Asaas subscription is deleted, so it stops renewing (both by the worker, C22). **Refused while a `proration` invoice is open** (`409 billing_invoice_open`) |
| `active` with the current period's invoice open (its due date), or `past_due` | **At once**: no paid period is left | State `cancelled` in the same transaction, so the store is `unpaid` at once. The worker voids the open invoice and deletes the Asaas subscription |
| `suspended`, `cancelled` | Refused (`409 billing_not_cancellable`) | The button is not shown |

**"Manter a assinatura"** (`Subscription.WithdrawCancel`) clears a pending cancel until the day it takes effect. In `active`, the worker creates the Asaas subscription again, with `nextDueDate` = `period_end`, and issues the renewal invoice if the period ends within 7 days. In `trialing`, the trial ends as if nothing had been asked: on the plan chosen afterwards, else on Básico mensal (Q1).

**When it takes effect** (the worker, on that day): state `cancelled`, the trigger sets the store `unpaid`, and `billing.store_suspended` (reason `cancelled`) runs the effects of C13. The Dono gets an e-mail.

**No refund** of a paid period (C23). During the trial nothing was charged, and nothing is.

**Afterwards:** the store behaves as any `unpaid` store (section 8), its data kept. Choosing a plan and paying reactivates it (section 3).

**Closing the store for good**, and asking for its data to be returned or erased, stays with support (store terms 8.8 and 11).

### 6. Paying an invoice

- **"Pagar"**: one Asaas payment with `billingType: UNDEFINED`. The Dono picks Pix, boleto or a card in full on Asaas's invoice page, opened in a new tab. A payment that is still pending for the same invoice and mode is reused.
- **"Pagar no cartão em até 12x"** (C11), only on an invoice of a yearly cycle (`first`, `renewal`, `proration` or `reactivation`). Each installment must be at least R$ 5,00.
  - **The lines** come from the backend (`GET /admin/billing/invoices/{invoiceId}/installments`): for n from 1 to 12, the installment, the total and the "Acréscimo do cartão".
  - **The surcharge** is `charge.CardCost(price, n, terms)` with `InstallmentCost` "o cliente paga", anticipation off, and Encomendo's own card rates. Those come from the parent account's `GET /myAccount/fees`, else the `ASAAS_CARD_RATES` table. So `gross = ⌈price × (10000 − r₁) ÷ (10000 − rₙ)⌉`, and Encomendo keeps what it would keep on a card in full. 1x has no surcharge.
  - **Encomendo pays** the card fee in full, any anticipation it chooses on its own account, and any gap between the rates and what Asaas takes. The Dono never sees those.
  - **Example** with the table rates (2,99% in 1x, 3,99% from 7x to 12x): Profissional anual R$ 800,00 in 12x is R$ 808,34, an "Acréscimo do cartão" of R$ 8,34.
  - **Pay re-prices from the rates on the server**; the client never sends an amount. The payment is one Asaas payment with `installmentCount` and `totalValue` = gross. `billing_payments.surcharge_cents` keeps the surcharge, which never counts towards the invoice.
- **Settling:** the first confirmed payment pays the invoice, and the worker cancels the other pending ones. Two more cases are refunded by the system, with an e-mail to the Dono (C23):
  - a second confirmed payment for the same invoice;
  - a payment confirmed for an invoice voided in the meantime, after a cancel or a change.
- **Chargeback:** once lost, the invoice reopens, due that day, with grace and then suspension.
  - If the plan was upgraded during that period, the reopened invoice still prices it at the plan it was paid at: the upgrade's proration, open or paid, prices the rest, so `Reconcile` keeps the invoice instead of issuing the period again at the new plan's whole price, which would charge the upgrade twice (decided while building PR 4).
  - A refund Asaas reports on a confirmed payment that the system did not ask for (one made in Asaas's panel) is read the same way: the money went back, so the invoice is unpaid again.

### 7. The fee follows the plan (C3)

- **Only the trigger writes `tenants.fee_basis_points`,** from the subscription's `billing_plans` row: 70 during the trial, then the plan's rate. It doesn't change after a cancel: an `unpaid` store takes no new payments.
- **Never lower while unpaid (C25):** outside the trial, while the current period's invoice is unpaid, the trigger keeps the higher of the store's rate and the plan's; the plan's rate applies when that invoice is paid. Suspended and cancelled stores keep that floor too: an unpaid store takes no new payments, and nothing paid lowered its rate.
- **The floor only stops a fall:** a paid invoice opened again by a lost chargeback raises nothing, so the plan's rate runs through the grace and the suspension that follow.
- ADR 0048 is unchanged in that every `charge_attempts` row keeps its own rate.
- **The race:** a plan change between pricing a store page attempt and inserting it makes `store_add_charge_attempt` refuse with 22023. By then the Asaas payment already exists, with the old split. `app/charge` cancels that Asaas payment on that refusal and prices the attempt once more (PR 7).
- **With billing off** (C16), the trigger does nothing for a trial not started, so the per-store value of ADR 0048 stays.

### 8. Unpaid stores (C4, C5)

- **The Dono** may still call the billing routes, `GET /admin/plan` and Minha conta. On every other admin route, the Dono gets `403 tenant_unpaid` too.
- **Everyone else** gets `403 tenant_unpaid` on every admin route, with "Esta loja está suspensa por falta de pagamento do Encomendo." The web shows a blocking screen with "Trocar de loja".
- **Sessions:** the store stays selectable on login, refresh and switch, and the picker marks it "Pagamento pendente". The `ActiveStore` middleware lets `ErrTenantUnpaid` through only on an allow-list of routes (`worksWhileUnpaid`).
- **Invitations:** previewing or accepting one is `403 tenant_unpaid`.
- **The store page** stays published and browsable. Finalizar is off with ADR 0048's sentence "Esta loja ainda não recebe pedidos pelo site.", so nothing reveals the store's bill. Place answers `409 store_not_taking_orders`, and the database refuses the insert (`store_takes_online` requires `tenants.status = 'active'`).
- **Tracking and Minhas encomendas** of orders already placed stay readable. New Pix or card attempts are refused, as for `suspended`.
- **Worker loops** skip the store, except the outbox relay (C19) and the Asaas jobs of its clients' payments (C27).

### 9. Feature gating (C12, C13)

**Four layers:**
1. **App layer (authoritative):** every staff use case of `app/ads`, `app/leads` and `app/campaigns` asks a `PlanFeatures` port right after `authz.Require`, and returns `billing.ErrFeatureNotInPlan` (matches `shared.ErrForbidden`). The system paths check it too: campaign sends and conversions. The store page paths (the consent box, the measuring notice) read `store_plan()`.
2. **Router:** `middleware.PlanFeature` on the ads, leads and campaigns route groups, after `ActiveStore`: `403 plan_feature_unavailable`.
3. **Web:** the menu and the screens hide what the plan doesn't include, and Configurações › Anúncios shows the upsell.
4. **Side effects** (C13), below.

**Exemptions:**
- `GET /admin/leads/today` answers no entry, as when leads are off.
- "Parar de enviar" (closing a consent) and the WhatsApp and Meta opt-out webhooks always work (LGPD). Reading an aceite does too; marking one is gated by its use case.
- A lead's "Apagar dados" (`POST /admin/leads/{leadId}/anonymize`) always works: a person's erasure (LGPD) never waits for the store to pay (decided while building PR 8).
- Disconnecting Meta (`DELETE /admin/ads/meta/connection`) and the WhatsApp (`DELETE /admin/campaigns/whatsapp/account`) always work, so a store that lost the feature can still take its business and its number back (decided while building PR 8).
- Meta's lead webhooks are still stored, so no lead is lost.
- The router's exempt routes are the list `planExempt` in `adapter/http/router.go`; each is also ungated in its use case.

**When features go** (a downgrade or the trial's end on Básico, `billing.features_removed`; a suspension or a cancel taking effect, `billing.store_suspended`), the worker calls `appads.System.PauseForPlan` and `appcampaigns.System.CancelForPlan`:
- ads that are active or in review are paused at Meta, "Pausado: o plano Básico não inclui anúncios" (or "Pausado: a loja está suspensa");
- queued and scheduled campaigns are cancelled, and a campaign that is sending stops at its next batch;
- Meta and WhatsApp connections, templates, consents, Interessados and results are kept and hidden;
- the Conversions API sends nothing, and the store page shows no consent box and no measuring notice.

An upgrade or a reactivation resumes nothing.

**Dependency directions:** `app/ads`, `app/leads` and `app/campaigns` → `app/billing`, through `PlanFeatures` (`adapter/inproc/plan_features.go`). Billing reaches them only through the outbox. `app/charge` reads the fee from `tenants` as before, with no port to billing. In the domain, `billing` imports `charge`'s card value types and `CardCost` (section 6), as catalog and order import shipping's; `charge` never imports `billing`. It also imports the domain value types `customer.Document` (the CPF or CNPJ of the Dados de cobrança, parsed and masked as on Clientes) and `identity.Email` (the e-mail for invoices).

### 10. Asaas on the parent account (C9)

- **Port:** `appbilling.Provider`, in `adapter/asaas/billing.go`, on `Client.do` with the parent key and no subaccount key.
- **Calls:**
  - customers: `POST /customers` (`externalReference` = the subscription id, `notificationDisabled: true`, because Encomendo sends its own e-mails) and `PUT /customers/{id}`;
  - subscriptions: `POST /subscriptions` (`billingType: UNDEFINED`, `cycle` `MONTHLY` or `YEARLY`, `value`, `nextDueDate`, `description` such as "Encomendo, plano Profissional (mensal)", `externalReference`), `PUT /subscriptions/{id}` (with `updatePendingPayments: true`), `DELETE /subscriptions/{id}` and `GET /subscriptions/{id}/payments`;
  - one-off payments: `POST /payments` (`UNDEFINED`, `externalReference` = our `billing_payments.id`), and with `installmentCount` and `totalValue` for 12x (`CREDIT_CARD`);
  - reading and undoing: `GET /payments/{id}`, `GET /payments?externalReference=`, `DELETE /payments/{id}`, `DELETE /installments/{id}`, `POST /payments/{id}/refund`, `POST /installments/{id}/refund`;
  - the parent's card rates: `GET /myAccount/fees` (C11);
  - the parent's webhook: `GET /webhooks` and `POST /webhooks`.
- **Unverified assumptions** live in one file, `adapter/asaas/billing_assumptions.go`, as `assumptions.go` does for ADR 0039 section 13. Each is a sandbox check before go-live:
  - `UNDEFINED` is accepted on subscriptions;
  - when a subscription's payments are generated;
  - what deleting a subscription does to its pending payments;
  - installments on parent payments, with `totalValue`;
  - `/myAccount/fees` on the parent answers card bands.
- **Pay** reads in one transaction, calls Asaas with no transaction open, and writes in another. It inserts a `creating` row with our id as `externalReference` before the call, and the worker reconciles any `creating` row by that reference. The admin call takes an `Idempotency-Key`.
- **A known gap in "Dados de cobrança"** (found in review, kept for now): `SetDetails` calls `POST /customers` with no transaction open, then saves the customer's id. If Asaas made the customer and that save fails, a retry finds no id and makes a second customer with the same `externalReference`; the first is left unused at Asaas, with `notificationDisabled`, and nothing is charged to it. The fix is a `FindCustomer` on the port (`GET /customers?externalReference=`), looked up before creating, as `FindSubscription` does for subscriptions; it needs the adapter, both fakes and a contract case, so it waits for its own change.
- **Webhook:** `POST /api/v1/webhooks/asaas-billing`. It is public, capped at 64 KB, and rate-limited per IP (`billing-webhook`).
  - The `asaas-access-token` header is compared in constant time with `ASAAS_BILLING_WEBHOOK_TOKEN`, with no database read.
  - Only the id, the event type and the customer are parsed. `asaas_billing_event(customer, event_id, type, body)`, a definer function owned by `encomendo_webhook_fn`, finds the store from `subscriptions.asaas_customer_id` and stores the event once per Asaas event id. An unknown customer is not stored and still gets 200.
  - Answers: 200, 401, 400, 413, 429.
  - The worker always reads the payment back with the parent key and never trusts the body.
- **fakeasaas:**
  - parent-key customers;
  - subscriptions, with their payments and the dev action "Gerar próxima fatura";
  - parent webhooks delivered with `authToken`;
  - `externalReference` filters and `/myAccount/fees` for the parent;
  - an `UNDEFINED` pay page with Pix, boleto and card, with installments when the payment has them;
  - dev actions to overdue, pay, refund and charge back.

### 11. The worker

The billing loop in `cmd/worker`:
- **Rounds:** each round has a deadline and skips stores the platform `suspended`. Its store lists come from `encomendo_platform` list policies.
- **Every `OUTBOX_INTERVAL`:**
  - `ApplyEvents`: the inbox, with ADR 0039's backoff;
  - `Reconcile`, from `billing.subscription_changed` through the relay (C22): void and re-issue invoices, delete or create the Asaas subscription, update its value or cycle.
- **Every 15 minutes:** `Advance` for stores whose `next_action_at` has passed. It starts and ends trials, issues renewals, rolls periods, applies pending changes and cancels, marks past due, suspends, reads back payments pending for more than 15 minutes, reconciles `creating` rows and cancels duplicate payments. Every step is idempotent on a replay.
- **When the worker comes back** (decided in the review of PR 9): `next_action_at` is the next dated step, or 15 minutes from now while a payment is unsettled. A pending payment brings it for 48 hours after it was made (a lost webhook); a `refund_due` or `creating` row brings it whatever its age, since only the worker finishes them. A refund that fails, from a webhook or a read-back, therefore comes back in 15 minutes, not on the next dated step. A refund Asaas refuses is read back first: a refund already made there (its answer lost) is recorded, not asked again. "Pagar" sets the next action in the store's system scope, since a staff scope may not set one from none (0045) and a suspended store has none. A trial that cannot start yet has its first day as its next action, so the store is not listed every round until `BILLING_LIVE_SINCE`.
- **Daily at 09:00:** `Remind` sends the e-mails, kept once each in `billing_notices`.
- **At start:** `EnsureWebhook`, tried again every 15 minutes until it succeeds.

Decided while building PR 9:
- **The schedule.** The loop runs on its own goroutine, beside the relay and the Asaas jobs, and only with `BILLING_ENABLED` on. Its lists come from `encomendo_platform` (`WithDueBillingEvents`, `WithBillingDue`, `WithBillingReminders`), which leave out the stores the platform suspended and keep the unpaid ones. The rounds' deadlines are 5 minutes (inbox), 10 (Advance) and 30 (Remind). 09:00 is in the domain's fixed UTC−3 (`billing.Zone`); a worker started after 09:00 runs Remind at once, which `billing_notices` keeps from sending anything twice.
- **The relay's billing consumers run whatever the switch says.** `tenancy.tenant_created` → `System.CreateSubscription` (C26), with a System that needs no Asaas while billing is off; `billing.subscription_changed` → `System.Reconcile`, which does nothing while off; and the e-mails, so an event in flight when billing goes off is still told.
- **The e-mails to the Dono** (the design document's "E-mails to the Dono") are `appbilling.Notices`, run by the relay from `billing.trial_started`, `billing.reminder_due`, `billing.invoice_issued`, `billing.invoice_paid`, `billing.payment_refund_due`, `billing.store_suspended` (both reasons) and `billing.cancel_requested`. They go to the store's owners (`apptenancy.Notices.OwnerAudience`), whatever their "Avisos por e-mail" says, since a bill is not a notice one may turn off. "Pagamento recebido" is the e-mail of `billing.invoice_paid`, also when the payment reactivated the store, so a reactivation sends one e-mail, not two; a cancel at once sends only the cancelled store's e-mail. They carry plans, amounts and dates, never the Dados de cobrança, and link to Configurações › Plano (`/configuracoes/plano`).
- **Once each.** Remind's notices are recorded before they are published. The e-mails of events are recorded in `billing_notices` after they went out (`NoticeSent` is read first), by kind and day: per invoice or payment for those about one (`invoice_issued_{id}` on its due date, `invoice_paid_{id}` on the day it was paid, `refund_{id}` on the day the payment was made; never the day the relay runs, so a retry the next day sends nothing again), per day for a suspension or an end, per effective date for a cancel marked. A send that reached no Dono fails and is retried by the relay; one that reached a Dono is done (ADR 0034's rule). An invoice voided, a payment taken back or a cancel withdrawn before its e-mail went out is owed none.
- **`billing.store_suspended`** has two consumers, the plan's effects (C13) and the e-mail: both run, and the event is retried whole when either fails.

### 12. Data, roles and migrations

- **Migrations:** `0045_billing.sql` (additive, PR 3), `0046_billing_store_access.sql` (the switch, PR 6) and `0047_plan_effects.sql` (PR 8: `ads.paused_for` and the campaigns' `plan` and `store_suspended` cancel reasons, the schema of C13's effects). 0044 is ADR 0048's `0044_drop_pix_key.sql`. If it has not landed first, the numbers follow landing order (ADR 0014).
- **Tables of 0045:**
  - `billing_plans`: global, seeded, read-only to every role.
  - `subscriptions`, one per store. Besides its plan, period, grace, Asaas ids, Dados de cobrança (document masked), terms acceptance and `next_action_at`, it holds `cancel_effective_on`, `cancel_requested_by` and `cancel_requested_at`, all or none.
  - `billing_invoices`: `first`, `renewal`, `proration` or `reactivation`; `open`, `paid` or `void`. Unique per subscription, kind and period start.
  - `billing_payments`, with `surcharge_cents`, zero unless paid in installments.
  - `billing_events` (the inbox) and `billing_notices`.
  - `tenants.status` widens to `unpaid`.
- **RLS:** `system_or_staff` plus the restrictive `not_store` on every tenant table (the 0029 pattern). The store page and client scopes read none of them.
- **Grants:**
  - Staff `UPDATE` on `subscriptions` covers only the pending change, the cancel columns, the Dados de cobrança, the Asaas customer id (set once), the terms, `version` and `updated_at`. The Asaas subscription id is the worker's (C22), and `next_action_at` only moves earlier from a staff scope, so a staff write never postpones the worker.
  - A guard trigger (`subscriptions_staff_guard`, outside the system scope) keeps the state, the trial, the period and the grace unchanged, with one exception: `active` or `past_due` → `cancelled` with `cancel_effective_on` = today (C21; the domain allows it only when the current period is unpaid). It lets `plan` only go up in rank, lets `cancel_effective_on` be set only to today or later, and lets it be cleared only before the state is `cancelled`.
  - Staff may `INSERT` an open invoice of kind `proration` (subscription `active`) or `reactivation` (subscription `cancelled`, at most one open). `UPDATE` of invoices is system only.
  - `billing_payments`: staff and system `INSERT`; `UPDATE` system only.
  - `billing_events` and `billing_notices`: system only.
- **Roles:** `encomendo_billing_fn`, `NOLOGIN`, owns `billing_sync_tenant()` and has `UPDATE (fee_basis_points, status)` on `tenants`. Like `encomendo_store_fn`, it is **created outside migrations**: `deploy/postgres/init.sql`, `deploy/postgres/init-prod.sh`, `deploy/README.md` and the testcontainers role setup.
- **Backfill:** one `trialing` / `profissional` / `monthly` / version 1 row per existing store, with no trial end, so nothing changes while billing is off.
- **0046:**
  - `store_tenant(slug)` returns `unpaid`.
  - `store_takes_online` requires an `active` store, so `store_order_checkout_check` and `client_orders.store_pays_online` follow it.
  - `store_add_charge_attempt` and `store_open_charge` refuse a store that is not active.
  - New `store_plan()` (`encomendo_store_fn`, store scope only) returns the plan key and its features.
  - New `asaas_billing_event(...)` (`encomendo_webhook_fn`).
- **Audit:** `subscriptions` and `billing_invoices` are audited. The masked document only reaches the audit log; the whole one is never stored.

### 13. Contract (`docs/api/openapi.yaml`)

| Operation | Route | Permission | Notes |
| --- | --- | --- | --- |
| `getStorePlan` | `GET /api/v1/admin/plan` | `settings:read` | `{plan, cycle, state, trialEndsAt, periodEnd, graceEndsAt, features[], pendingChange{plan, cycle, effectiveOn}, cancelOn, trialDaysLeft, cancelDaysLeft, firstInvoiceOn, suspendedOn, overdueOn, unpaid}` (C32). Allowed while unpaid. 404 while billing is off |
| `getBilling` | `GET /api/v1/admin/billing` | `billing:manage` | The subscription, its Dados de cobrança (document masked), the catalogue with prices and rates, the open invoices, the terms version, and `cancelOutcome{effectiveOn, atOnce}` for the confirmation |
| `setBillingDetails` | `PUT /api/v1/admin/billing/details` | `billing:manage` | `{name, document, email, acceptedTerms}`. Creates or updates the Asaas customer. `Idempotency-Key` |
| `previewPlanChange` | `POST /api/v1/admin/billing/plan-change/preview` | `billing:manage` | `{effective: now / period_end / trial_end, effectiveOn, chargeCents, waived, feeBasisPoints, removesFeatures[], reissues, daysLeft, until}` (C31, C32) |
| `changePlan` | `PUT /api/v1/admin/billing/plan` | `billing:manage` | `{plan, cycle, version}`. Also the reactivation choice when `cancelled`. `Idempotency-Key` |
| `cancelPlanChange` | `DELETE /api/v1/admin/billing/plan-change` | `billing:manage` | Takes `version` |
| `cancelSubscription` | `POST /api/v1/admin/billing/cancel` | `billing:manage` | `{version}`. Answers the billing view with the pending cancel, or the `cancelled` state when it took effect at once. A repeat while pending answers the same view |
| `keepSubscription` | `DELETE /api/v1/admin/billing/cancel` | `billing:manage` | Takes `version`. Withdraws a pending cancel; with none pending it answers the view unchanged |
| `listInvoices` | `GET /api/v1/admin/billing/invoices` | `billing:manage` | Cursor pages |
| `listInvoiceInstallments` | `GET /api/v1/admin/billing/invoices/{invoiceId}/installments` | `billing:manage` | Yearly-cycle invoices only: `[{installments, installmentCents, totalCents, surchargeCents}]` |
| `payInvoice` | `POST /api/v1/admin/billing/invoices/{invoiceId}/pay` | `billing:manage` | `{mode: any / card_installments, installments}` → `{invoiceUrl, totalCents, surchargeCents}`. `Idempotency-Key`. Rate rule `billing-pay` |
| Billing webhook | `POST /api/v1/webhooks/asaas-billing` | public, token | Section 10 |

- `cancelPlanChange` and `keepSubscription` take `version` as a query parameter, since a `DELETE` has no body (decided while building PR 8).
- Rate rules (decided while building PR 8): `billing-pay`, 20 per user in 10 minutes, after authn and the store check, besides the admin ceiling; `billing-webhook`, 3000 per address a minute, counted by the handler before the token or the body is read, high for the reason of ADR 0039's `asaas-webhook`.

- The session's `TenantSummary` gains the optional `unpaid` (C17).
- Problem codes:

| Status | Code | Title |
| --- | --- | --- |
| 403 | `tenant_unpaid` | "Esta loja está suspensa por falta de pagamento do Encomendo." |
| 403 | `plan_feature_unavailable` | "Disponível nos planos Profissional e Avançado." |
| 409 | `billing_details_required` | "Preencha os dados de cobrança antes." |
| 409 | `billing_invoice_open` | "Há uma fatura da mudança de plano em aberto. Pague-a antes." |
| 409 | `billing_cancel_pending` | "A assinatura está com o cancelamento marcado. Toque em Manter a assinatura para mudar de plano." |
| 409 | `billing_not_cancellable` | "A assinatura já está cancelada ou suspensa." |
| 409 | `plan_unchanged` | "Este já é o seu plano." |
| 409 | `invoice_not_open` | "Esta fatura não está mais em aberto. Recarregue para ver as faturas." |
| 409 | `plan_upgraded_today` | "O plano já mudou hoje. Tente de novo amanhã." (`billing.ErrUpgradedToday`: one proration per subscription and day; decided while building PR 8) |
| 400 | `invalid` (reused) | A field error on `installments`: out of 1 to 12, an installment below R$ 5,00, or a monthly invoice |
| 422 | `provider_refused` (reused) | Asaas refused the Dados de cobrança: its message |
| 503 | `provider_unavailable` (reused) | Asaas did not answer |

### 14. Terms (C18)

- **`docs/legal/termos-pagamento-asaas.md`, version 2:**
  - 3.1 names "a taxa do plano da loja", with the table of section 1, and says the rate in force shows in Configurações › Pagamento.
  - 3.5: a plan change changes the rate (an upgrade at once, a downgrade at the end of the period), and each payment keeps the rate it was made with.
  - `app/charge` `TermsVersion` becomes 2, and Pagamento shows the non-blocking "Os termos do pagamento online mudaram" (C30).
  - Decided while building PR 11: 3.5 also covers a cycle change (at the period's end, like a downgrade), and the old 3.5 (Encomendo changing the rate with 30 days' notice) became 3.6, now about a plan's rate. 3.1 says the trial's rate (Profissional mensal, 0,7%).
- **`docs/product/store-terms.md`:**
  - 6.1 becomes the plans: the table, the monthly or yearly cycle, the 14-day trial (new and existing stores, one per store), the fall to Básico mensal when no plan was chosen, and invoices through Asaas (Pix, boleto or card; yearly up to 12x with the "Acréscimo do cartão" paid by the Loja).
  - It also covers the due date, the 7 days of grace, suspension, an upgrade prorated at once, a downgrade at the end of the paid period, and no refund of a paid period.
  - 6.2: the rate per plan.
  - 8.1.2: the Dono's Dados de cobrança, sent to Asaas.
  - 10.1 gets the non-payment cause. 10.2 gets a billing bullet: the Dono still reaches Configurações › Plano, the store page stays up without taking orders, data is kept, and payment reactivates the store at once.
  - **11.1** reads: "A Loja pode cancelar a assinatura a qualquer momento, em Configurações › Plano (só o Dono). O cancelamento vale no fim do período já pago; até lá, tudo continua funcionando. Durante o teste grátis, vale no fim do teste, sem nenhuma cobrança. Com uma fatura vencida, vale na hora. Não há multa, e o período já pago não é devolvido, salvo cobrança indevida. Depois do cancelamento, a loja fica suspensa (10.2), com os dados guardados (8.8), e a Loja pode reativá-la escolhendo um plano e pagando a fatura. Para encerrar de vez e pedir a devolução ou a eliminação dos dados, a Loja fala com o suporte."
  - The version is bumped.
- **`docs/product/privacy-notice.md`:** the Dono's CPF or CNPJ goes to Asaas for billing.
  - Decided while building PR 11: the store's notice speaks to the store's clients, with the store as controller, so the Dono's billing data is not added to its approved text (which `/privacidade` renders word for word). It is a separate draft section of the file, for Encomendo's own privacy policy (store terms 8.1.2), pending the lawyer.
  - Also while building PR 11, the store terms: 10.2 said a suspended store's page "sai do ar", which it never did (ADR 0022, ADR 0048, C5); it now says the page stays up without orders. 8.1.2 names the Dados de cobrança sent to Asaas. The store terms' version is "2".
- **For the lawyer:**
  - the right of withdrawal (CDC art. 49) when the Dono is a person (CPF);
  - the fall to a paid Básico after a free trial nobody acted on;
  - the NFS-e for the plan's price.

### 15. The switch (`BILLING_ENABLED`, C16)

- **Off** (default, and production until the user turns it on): every billing route answers 404, the worker skips billing, `GET /admin/plan` is 404 (the web reads it as "everything included"), and the fee stays the per-store value of ADR 0048.
- **On:**
  - requires `ASAAS_BASE_URL` and `ASAAS_API_KEY` (the parent key) even with `ASAAS_ENABLED` off, plus `BILLING_LIVE_SINCE` (a date) and `ASAAS_BILLING_WEBHOOK_TOKEN` (at least 32 characters; the development value is refused outside development, and stands in when unset on a local stack);
  - requires `ASAAS_BILLING_WEBHOOK_EMAIL`, where Asaas warns when the parent webhook's queue pauses (`WebhookInput.Email`; decided while building PR 8);
  - the webhook URL is built from `ASAAS_WEBHOOK_BASE_URL`.
- **Ship order:** nothing writes `unpaid` or changes a fee until the worker runs with the flag on. Every reader (`tenancy.RestoreTenant` in PR 2, the web in PR 10) ships before the user turns it on.

## Consequences

- **Every store gets a subscription row,** and when billing is switched on every existing store starts its 14-day trial the same day. Expect a wave of first invoices 14 days later. Stores that chose nothing get **Básico mensal, R$ 50,00**, and lose Anúncios, Interessados and Campanhas that day (Q1), with their ads paused at Meta. The trial's banners and e-mails must say this plainly from the start.
- **A store that ignores everything is suspended 8 days after its trial ends** (the Básico invoice goes unpaid). Its data stays, and paying reactivates it at once.
- **The fee is never typed by the platform again.** A negotiated rate needs a new ADR (for example a plan version).
- **The Dono can stop paying in two clicks,** and the store keeps working until the paid period ends. Cancels are visible to the whole team (a banner) before they take effect.
- **The Dono pays the installment cost of a yearly plan** (Q2). Encomendo still pays the card fee itself and any gap from rounding or rates.
- **A suspended or cancelled store keeps its page up,** taking no orders, and its clients see nothing about the bill.
- **A new `NOLOGIN` role, `encomendo_billing_fn`, is created outside migrations** (section 12). A deploy that runs migration 0045 before the role exists fails.
- **The operator configures the parent webhook token** and checks the parent webhook in Asaas's panel.
- **Lawyer review of the terms is a prerequisite for go-live.**
- **Turning billing off after it went live** freezes `unpaid` stores until the operator runs SQL. `deploy/README.md` documents it.
- **During grace a store sells at its plan rate without having paid,** and the relay (C19) lets other events of unpaid stores run.
- **Leads that wait more than 90 days on a suspended store may expire at Meta.**

## Alternatives considered

- **Plans inside `tenancy`.** A provider port, a webhook and a worker would land in the identity context. Rejected (C1).
- **Plans inside `charge`.** Mixes the two directions of money and the two kinds of key. Rejected (C1).
- **A catalogue in code only.** SQL would have to copy the rates, and price versions would be implicit. Rejected (C2).
- **Billing writing `tenants` through a tenancy port.** Tenancy would need billing at store creation: a cycle. Rejected (C3).
- **Reusing `status = 'suspended'`.** The Dono couldn't pay, and support would unsuspend by SQL. Rejected (C4).
- **Making the store page 404 when unpaid.** The user asked that it take no orders, and clients' links would break. Rejected (C5).
- **Continuing on Profissional mensal after the trial** (the plan's default for Q1). Rejected by the user (Q1).
- **"Em até 12x sem juros", Encomendo absorbing the installments** (the plan's default for Q2). Rejected by the user (Q2).
- **Cancelling only through support** (the plan's default for Q3). Rejected by the user (Q3).
- **One trial per person.** Needs a read across stores. Rejected (Q4).
- **A cancel that takes effect at once in every state.** The Dono would lose days already paid. Rejected (C21).
- **Waiting for the end of a period nobody paid.** It would extend the grace, and a cancel would become a way to get more free days. Rejected (C21).
- **Refunding the unused days of a paid period on a cancel.** The user said no refund. Rejected (Q3, C23).
- **An Asaas subscription with `CREDIT_CARD` auto-charge.** The user wants Pix, boleto or card. Rejected.
- **Scheduling with no Asaas subscription.** The user chose an Asaas subscription. Rejected.
- **Prorating by the second.** Days are what a Dono can check by hand. Rejected.
- **Pausing nothing on a downgrade.** The store would keep paying Meta for ads it can't see. Rejected (C13).
- **Charging the grace days after a suspension.** The store wasn't served. Rejected (section 3).
- **Staff transactions voiding invoices and calling Asaas.** It would widen the invoice grants and hold a transaction open across a network call. Rejected (C22).
