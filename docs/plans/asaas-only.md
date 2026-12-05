# Plan: Asaas as the only way a client pays (ADR 0048)

Nine pull requests, in this order. Each ships its tests (rule 5); every bug found on the way starts with a failing test. Migrations 0042 to 0044 are taken here; plans and billing (the next step) start at 0045.

Model per PR: **O** = Opus (schema, RLS, money rules, cross-context), **S** = Sonnet (follows this plan and the ADR).

The design is ADR 0048; the screens and their pt-BR copy are in `docs/product/design-document.md`, "Asaas como única forma de pagamento (ADR 0048)", plus the edits it made to the milestone 7 and 10 sections. Choice D of the ADR (a saldo below R$ 5,00) is **to confirm with the user** before PR 3.

## Decision 3 in one paragraph

No grandfathering, and no new column: an order is Asaas only when `orders.origin = 'store'`. The domain (`Order.OnlineOnly()`), the API and RLS all key on it, so the store page orders open at deploy are covered without a backfill. They get no checkout term after the fact. Old payments by hand on them stay, count and can still be voided by the Dono.

## PRs

1. **O — docs (this PR).** ADR 0048; the design document; `docs/architecture.md` 4.2, 5.5, 7 and 12; the CLAUDE.md glossary; this plan.

2. **O — `domain/charge`.**
   - `FeeRate` (basis points, 1 to 1000, `ErrInvalidFeeRate`) and `Fee(paid, rate)`; `FeeRefund` unchanged (it reads the attempt's own fee). Remove the `feeBasisPoints` constant.
   - `AnticipationRates` (1x and parcelado, `Source` `asaas` / `table`, `Suspect`), `ResolveAnticipation(reported, fallback)` (missing, zero or above 400 → fallback; above 400 → suspect).
   - `AnticipationEstimate(amount, n, rates) = ⌈amount × r(n) × (n + 1) ÷ 20000⌉`. Table tests: R$ 1.000,00 1x at 200 → R$ 20,00; 3x at 249 → R$ 49,80; 12x; one cent.
   - `AnticipationPayer` (`store` / `client`, `Valid`), on `Account` with `SetAnticipationPayer`.
   - The gross-up: extend `CardCost` into a card-terms value (installment cost, anticipation on or off, payer, rates) with `gross = ⌈amount × (10000 − base) ÷ (10000 − r_n − a)⌉`, computed doubled in integers. "Sem juros" only when the store pays both. A 1x card may carry a surcharge. `OfferCard` and `InstallmentLines` take the same terms.
   - Tests: every combination of the two payers, 1x to 12x, rates where `r_n ≤ r_1`, overflow bounds; the fee on the gross.
   - `Account.Unlink`'s open kinds gain `store_balances`.

3. **O — `domain/order`.** (Needs choice D confirmed.)
   - `OnlineOnly()` is `origin == OriginStore`.
   - The payment by hand (`RecordPayment`) returns `ErrOnlineOnly` on such an order, checked right after the existing `AwaitsCheckout` guard. `RecordOnlinePayment` and `VoidPayment` are unchanged.
   - A new store page order requires the checkout term: `order.New` refuses a store page `NewSpec` without `Checkout`. Rehydrating an old row (no term) is unaffected.
   - `CheckoutDue()`: the total whenever `Total − due` is above zero and below `MinStoreOrderCents`.
   - Tests: an old store page order (no checkout term) refuses a payment by hand and accepts a void; a staff order is unchanged; the `CheckoutDue` table (R$ 8,00 with 50% → R$ 8,00).

4. **O — migration `0042_fee_rate_anticipation.sql` + adapters** (`/new-migration`).
   - `tenants.fee_basis_points`; `payment_accounts.anticipation_payer`; `charge_attempts.fee_basis_points` (backfill 100), `anticipation_cents`, `anticipation_source`; `store_payment_settings()` returns `anticipation` and `anticipation_payer`; `store_add_charge_attempt` takes and checks the rate, and takes the estimate. Grants as in ADR 0048 section 8. Down restores everything.
   - Repositories map the new columns; the audit catalogue labels `anticipation_payer` "Taxa de antecipação" (owner only, like "Juros do parcelamento").
   - `adapter/asaas` reads anticipation from `/myAccount/fees` into `Fees.AnticipationOneBP` / `AnticipationInstallmentBP`; `cmd/fakeasaas` answers `FAKEASAAS_ANTICIPATION_BP` (empty → none, to test the table).
   - Integration and RLS tests: `encomendo_app` can't update `fee_basis_points`; the store function refuses a wrong rate; attempts both-or-neither.

5. **S — `app/charge` + payments API.**
   - `StoreFacts.FeeRate`; `Deps.FallbackAnticipation` from `ASAAS_ANTICIPATION_RATES` (default `200,249`); every new attempt (staff and store page) stores its rate and, for a card with anticipation on, its estimate and source.
   - `SetAnticipationPayer` use case (`payment:account`), `PUT /api/v1/admin/payments/account/anticipation-payer` with `Idempotency-Key`.
   - `PaymentAccount` view: `feeBasisPoints`, `anticipationPayer`, `anticipationEstimate` (rates, source, suspect, examples 1x and 3x). `ChargeAttempt` (owner's answers only): `anticipationCents`, `anticipationEstimated`.
   - Unlink counts `store_balances` (`Accounts.OpenItems`), with the orders in `references`.
   - OpenAPI, DTO tests, the client visibility test (no fee, no anticipation in any store page answer), `pnpm api:types`.

6. **O — store page orders Asaas only: migration `0043_store_orders_asaas_only.sql` + app/order + e2e.** The switch: after it deploys, no store page takes an order without an approved account.
   - 0043: the `payments` staff `INSERT` policy refuses an order with `origin = 'store'`; `store_order_checkout_check()` requires `awaiting` and `store_takes_online` for every new store page order; revoke `pays_at_checkout` from `encomendo_store_fn`. RLS tests: old and new store page orders refuse a staff insert, accept a staff void of an old payment by hand, and accept the system scope's insert.
   - app/order: Place always sets the checkout term; `takesOrders` (ASAAS_ENABLED and an approved account, read live) else `ErrStoreNotTakingOrders`; the quote no longer reads `PaysAtCheckout`; `StoreFacts` drops it.
   - app/storefront: `PageView.TakesOrders`, from `OnlinePayments.Settings().Approved`, never cached.
   - HTTP: `409 online_payment_only`, `409 store_not_taking_orders` in `problem.go`; `Order.onlineOnly`; `takesOrders` on the page view. OpenAPI.
   - `backend/test/e2e/store_test.go`: the sinal recorded by hand on a store page order is paid through `fakeasaas` instead; a store without an account gets `409 store_not_taking_orders`.
   - CI: the backend e2e job runs with the `payments` compose profile and `ASAAS_ENABLED=true`. Pushing a `.github/workflows` change needs `gh auth refresh -s workflow` (the user's).

7. **S — web admin.**
   - Configurações › Pagamento (`AccountOptions.vue`): the cost note, the examples, "(estimado)", the suspect warning, "Taxa de antecipação" (only while anticipation is on), `{taxa}` in the terms step and the fee hint, "Até a conta ser aprovada…".
   - Prazos e sinal (`DefaultsForm`): remove the "Pagar ao fazer o pedido" switch, its paused text and the suggestion; the new hints and dialog.
   - Catálogo: the item hint.
   - Pedido: hide "Registrar pagamento" when `order.onlineOnly`, with its sentence; the no-account sentence; "Antecipação: cerca de R$ …" under card payments (Dono); the "Liberar sem o pagamento" text; the saldo-below-minimum sentence; map both problem codes.
   - Página da loja: remove the PIX group (`PixTab`); the "no ar, mas ainda não recebe pedidos" line and the Publicar addition.
   - Desvincular: the `store_balances` line and hint.
   - Vitest, Playwright desktop and phone (390 × 844).

8. **S — web store + the client's PIX removal.**
   - `takesOrders`: the notice under the header, Finalizar's sentence and the disabled "Fazer pedido e pagar"; map `409 store_not_taking_orders`.
   - Remove every PIX key block: Pedido feito (Confirmation), Acompanhar pedido (Tracking, PaymentPanel, PaymentBlock), Minhas encomendas; remove "Pagar depois, direto com a loja".
   - Card lines: "sem juros" only when the backend says so.
   - Vitest and Playwright. This PR must be deployed before PR 9, or cached bundles break.

9. **S — backend removal: migration `0044_drop_pix_key.sql`.**
   - `domain/portal/pix.go`, the portal PIX use case and route, the storefront PIX views and texts, the "Pedido feito" e-mail's PIX line, `tenancy` `PaysAtCheckout` and its suggestion.
   - 0044: `client_orders` without `store_pix_*`; revoke and drop `storefronts.pix_kind`, `pix_value`, `pix_receiver` and `tenant_settings.pays_at_checkout`. Down restores the columns empty.
   - Atividade keeps the labels for the dropped fields, so old entries still read.
   - OpenAPI removals (ADR 0048 section 7), `pnpm api:types`, the client visibility test.

## Before the production deploy (the user's)

- `ASAAS_ENABLED=true` in the production environment, with the parent account homologated and split turned on (ADR 0039 section 14). Without it, from PR 6 no store page takes an order.
- `ASAAS_ANTICIPATION_RATES` set (or left at the default `200,249`).
- The list of stores with a published page and no approved account (their pages stop taking orders), and of open store page orders with something due in those stores (they can't be paid by hand any more).
- The terms text (`docs/legal/termos-pagamento-asaas.md` §3.1, `docs/product/store-terms.md` 6.2) still names 1% and payments by hand on the PIX key; it is versioned with plans (next step).
