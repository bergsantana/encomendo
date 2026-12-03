# Milestone 10 — Online payments with Asaas, and the optional sinal: build plan

Status: **built (steps 10.0–10.11) on feat/m10-online-payments; step 10.12 waits for the sandbox key.** ADR 0039 was accepted on 2026-12-02 with two rounds of answers. Step 10.0 is done, except the sandbox checks: they wait for a sandbox key, and the build uses the fallbacks in ADR 0039 section 13. The session runbook below lets one session build the milestone without stopping to ask.

Milestone 10 is built **before** milestone 9 (shipping, ADR 0038). The sinal base stays the full total, and this milestone builds `adapter/secretbox`, which shipping reuses.

This plan adds online payments through Asaas, with the optional sinal built in the same work:

- **Accounts:** each store gets its own Asaas account (a subaccount) under Encomendo's Asaas account.
- **Store page:** the client pays the sinal or the whole order online.
- **Admin:** staff can send a charge for any amount due.
- **Recording:** the payment is recorded on the order by the system.
- **Fee:** Encomendo keeps 1% of every payment through Asaas's split.
- **Optional sinal:** the owner can stop asking for a sinal, for the whole store or per item.

It reverses or amends four decisions; ADR 0039 says so:

- **ADR 0023:** "payments recorded by hand, no payment provider and no PIX code in v1". This is reversed.
- **ADR 0030:** the deposit is always the order total × the deposit percent, and a payment is only what counts towards the order. This is amended for the optional sinal and for a card cost the client pays.
- **ADR 0033:** "Encomendo never takes the payment", and "store page orders always wait for the sinal". Both are reversed.
- **ADR 0037:** "Parcelamento no cartão" stays disabled until installments exist. Card installments now turn it on.

## User decisions (2026-12-02)

| Question | Answer |
| --- | --- |
| Account type | Standard subaccount. The owner also gets an Asaas login for balance, withdrawals and statements. Not white label. |
| Cards | Pix is paid inside Encomendo (QR code and copia e cola). A card is paid on Asaas's invoice page (`invoiceUrl`), so no card number ever reaches Encomendo's servers. |
| Installments | Up to 12x. |
| Who pays the installment cost | The owner chooses per store: the store pays ("sem juros") or the client pays. |
| What can be paid online | The sinal of a store page order, the whole order when no sinal is due, and any amount due (sinal or saldo) through a charge staff create on the order and send by WhatsApp. |
| The manual PIX key | Hidden on the store page once the store's Asaas account is approved, so every online Pix carries the fee. Staff can still record cash and other payments by hand. |
| Encomendo's fee | "Taxa do Encomendo": 1% of what the client pays, split to Encomendo's Asaas wallet from the first version. |
| Fee details | It is on the amount the client pays, card cost included. It is returned when a payment is refunded. It is charged on staff-created charges too. It is shown to the owner only. |
| Client CPF | If Asaas requires the payer's CPF, the payment step asks for it, sends it to Asaas and doesn't store it in Encomendo. |
| Optional sinal | Built with this work. The owner switches it on or off for the whole store, and while it is on, each item has its own switch. |
| A cart that mixes both | All or nothing: if any item asks for a sinal, the order waits for a sinal at the deposit percent of its full total. |
| Orders with no sinal due | Released at once when placed. The store page offers to pay the whole order online, as an option. |
| Permissions | Only the owner opens the Asaas account, changes the installment setting and turns on early payment. |
| Second round | Payments before shipping; one branch and one PR at the end, which the user merges; no sandbox yet (fallbacks); `ASAAS_ENABLED` switch, off in production; the card cost leaves anticipation out; partial refunds; staff links payable 3 days; terms drafted by Claude, versioned; the store pays the Pix fee; the rates fallback in server config; the card page returns to tracking when Asaas allows it, else a new tab (ADR 0039, answers 12 to 22). |

Claude's choices on the open questions (ADR 0039, choices A to E), accepted by the user: the names below; a kit asks for a sinal when any of its items does; staff orders follow the same switches; open orders keep their sinal when the switch goes off; the page offers "Pagar depois, direto com a loja".

## Before any code: what the user must do outside the repo

These are not tasks for an agent:

1. **Encomendo's Asaas account** on Encomendo's CNPJ. Asaas only lets accounts with a CNPJ create subaccounts through the API. Until Asaas homologates it, a new parent may create at most 10 subaccounts, each issuing at most R$ 2.000, for 60 days, so homologation must finish before launch. Split is turned on by hand in the Asaas web app (Integrações › Segurança, with an SMS code).
2. **A sandbox account** with its API key, for development and CI.
3. **Legal review.** Encomendo now creates payment accounts for stores and takes a share of each payment. Check whether the volume and the contract bring Banco Central rules, and write the store's terms of use for the fee.
4. **Accountant.** The 1% is Encomendo's revenue. Decide how the service invoices (NFS-e) to stores are issued: monthly by hand at first, or through an invoicing service later.
5. **Privacy (LGPD).** The privacy notice must say that the client's name, email and CPF go to Asaas to process the payment.

## How it works

### 1. The store opens its Asaas account (owner only)

1. In Configurações, Pagamento, the owner chooses "Receber pelo Asaas" and accepts the terms, which state the Taxa do Encomendo.
2. The owner fills in the form Asaas needs:
   - name, email, CPF or CNPJ;
   - birth date for a CPF, company type for a CNPJ;
   - phone, address, monthly income.
3. Encomendo creates the subaccount. Asaas returns the account's API key **only once**, and its wallet id. Encomendo stores the key encrypted at once.
4. Encomendo then:
   - registers a webhook on that account pointing to Encomendo, with a token made for this store;
   - shows Asaas's document links, so the owner sends their documents to Asaas, never to Encomendo.
5. The settings screen shows the account's state, read from Asaas: "Envie os documentos", "Em análise", "Aprovada" or "Recusada".
6. Until the account is approved, the store keeps today's flow: the PIX key and recording by hand.

The owner does not sign up on Asaas's site. They need Asaas only to see the balance and move money to their bank, with the access Asaas sends to the email they gave.

### 2. The client pays on the store page

Once the order is placed, the confirmation shows what is due:

- **A sinal is due:** "Pague o sinal para confirmar", R$ {sinal}.
- **No sinal is due:** the order is already confirmed. The confirmation offers "Pagar o pedido agora", R$ {total}, as an option, next to "Pagar depois, direto com a loja".

The client then picks a way to pay.

**"Pagar com Pix":**
1. If Asaas requires the payer's CPF, the client types it. It goes to Asaas and is not stored in Encomendo.
2. Encomendo creates a Pix charge on the store's account, with the Taxa do Encomendo as a fixed-amount split.
3. The page shows the QR code, "Copiar código Pix" and when the code expires.
4. It checks the order's state every few seconds and shows "Sinal recebido" or "Pagamento recebido".

**"Pagar com cartão":**
1. The client picks the number of installments on Encomendo's page, from 1x to 12x. Each line shows the installment and the total, computed by the backend from the store's setting:
   - "3x de R$ 100,00 sem juros" when the store pays;
   - "3x de R$ 100,52 (total R$ 301,56)" when the client pays.
2. Encomendo creates a card charge with that number of installments and sends the client to Asaas's invoice page. The card is typed there.
3. Asaas returns the client to the tracking page.

The same block shows on the tracking page and in Minhas encomendas while something is due.

**Rules for the store page charge:**
- It is created only when the client taps "Pagar". If Asaas is down, the order is still placed and the page says "Não foi possível abrir o pagamento agora. Tente de novo em instantes.". The manual PIX key is not offered as a fallback once Asaas is approved.
- Tapping again reuses the open charge for the same order, kind, method, installments and amount.

### 3. Staff send a charge from the admin

1. On an order with an amount due, "Cobrar pelo Asaas" offers the Sinal (what is still owed of the deposit) or the Saldo.
2. Encomendo creates a Cobrança for that amount, open for 3 days. The client pays it on the order's tracking page, with the same Pix and card choices as the store page (ADR 0039 section 14: Asaas's links carry no split).
3. Staff get "Enviar pelo WhatsApp", a `wa.me` message with the order number, the amount and the tracking link.
4. The order shows every charge with its state:
   - "Aberta", "Paga", "Expirada", "Cancelada", "Devolvida", "Contestada";
   - "A devolver": paid after the amount due changed, see below.
5. "Cancelar cobrança" closes an open one.

### 4. A payment arrives

1. Asaas calls Encomendo's webhook. The handler checks the store's token, stores the event once (keyed by Asaas's event id), and answers 200 at once.
2. The worker processes the event:
   - It **reads the payment back from Asaas** with the store's key. It never trusts the webhook body.
   - When the payment is confirmed, it records an order payment as the system: Sinal or Saldo, method Pix or Cartão de crédito, linked to the charge.
3. The history reads "O sistema registrou o sinal de R$ 300,00 (Pix, Asaas)".
4. The sinal releases the order exactly as a payment recorded by hand does (`Order.RecordPayment`).
5. A card in installments is recorded once, for the whole amount, when the card is confirmed. The installments are only about when the store gets the money; step 10.12 confirms how Asaas reports them.

### 5. When the client pays the card cost

When the owner chooses "O cliente paga os juros", a card payment has two parts:

- **The amount that counts towards the order:** the sinal or the saldo. The order's price, sinal and "Falta pagar" never grow.
- **The card cost** ("Acréscimo do cartão"): what Asaas charges the store for that number of installments, grossed up so the store keeps the same as it would à vista.

The payment records both parts, and reports show them separately. The Taxa do Encomendo is 1% of the total the client paid, both parts.

The rates used for the card cost must be the store's own. Step 10.12 checks whether Asaas's API gives an account's card fees. If not, the plan falls back to a rates table in Encomendo's configuration, and the owner is warned that negotiated rates are not reflected.

### 6. When the amount due changed after a charge was sent

- Changing an order's lines, frete or discount cancels its open charges, through an outbox event handled by the worker.
- If a payment still arrives and no longer fits the balance due, the money is never lost:
  - the charge becomes "A devolver";
  - the order shows "Pagamento online acima do que falta: devolva pelo Asaas";
  - Hoje lists it until the owner refunds or records it.
- The domain's rule that a payment never exceeds the balance due stays as it is.

### 7. Refunds, voids and chargebacks

- A payment that came through Asaas cannot be voided by hand. Money that really arrived must go back.
- The owner taps "Devolver pelo Asaas" (`order:override`). When Asaas confirms the refund, the system voids the payment with the reason "Devolvido pelo Asaas".
- The Taxa do Encomendo is returned with it. The sandbox check in step 10.12 confirms that Asaas reverses the split, and the fee record is marked returned.
- Chargebacks (Asaas's `PAYMENT_CHARGEBACK_*` events) mark the charge "Contestada" and show on Hoje. If the store loses, the system voids the payment. The store is liable for the chargeback, not Encomendo.

### 8. When the store gets its money

- **Pix:** available at once in the store's Asaas account.
- **Card à vista:** in 32 days.
- **Card in installments:** one installment a month.
- **"Antecipação automática do cartão":** the owner can turn it on in Pagamento. Encomendo sets it on the store's Asaas account through the API, and the screen shows the cost from Asaas. This is the payout speed setting.
- **Withdrawal to the store's bank:** in Asaas, by the owner.

### 9. The Taxa do Encomendo

- Every charge carries a split of a **fixed amount**: 1% of what the client pays, in cents, rounded half up, computed by Encomendo. So the amount is known before payment and doesn't depend on Asaas's net amount. For installments, the split is the total fee across them; step 10.12 checks how Asaas takes a fixed split on an installment charge.
- Each charge stores its fee. Paid, returned and contested fees are kept as fee records.
- The owner, and only the owner, sees the Taxa do Encomendo per payment and per month. The month total is what the NFS-e is issued from.

### 10. The optional sinal

- **Store switch "Pedir sinal"** in Configurações, next to the deposit percent. On by default, so today's stores don't change.
- **Item switch "Pede sinal"** on each catalog item, shown only while the store switch is on. On by default.
- **A kit** asks for a sinal when any of its items does (ADR 0039, choice B).
- **The order's sinal is all or nothing:** if any line asks for one, the order's deposit percent is the store's, over the deposit base (the full total, or the total less the frete once ADR 0038 lands). Otherwise the percent is 0%. No new order column: "no sinal due" is the 0% term ADR 0030 already allows.
- **An order with no sinal due is released by the system when it reaches awaiting_deposit**: a store page order at creation, a staff order when it leaves its draft ("Enviar ao cliente" or a move), and an order whose percent an owner or admin changes to 0% while it waits. The release date is that day, and the promise, purchases, stock reservation and production queue follow as they do after a sinal today; `moveOnFromDeposit` then moves it on.
  - For a store page order this reverses ADR 0033's "store page orders always wait for the sinal" for that order only.
  - The tracking page reads "Pedido confirmado" with the date.
- **Staff orders follow the same rule**, from the same quote code (choice C). The owner or an admin can still change the deposit percent of one order, as today.
- **Open orders keep their sinal** when the owner switches "Pedir sinal" off: the percent is a term frozen on the order (choice D).
- **Hoje's "Aguardando o sinal" need** never lists an order with no sinal due.
- **The quote** (the store page Preview and the staff order) tells whether a sinal is due and how much, so the store page shows "Sinal R$ {x}" or "Sem sinal".

## Design

### A new bounded context: `charge`

The names are Claude's choice in ADR 0039 (choice A), unless the user changes them:

| UI (pt-BR) | Code | State |
| --- | --- | --- |
| Taxa do Encomendo | `charge.Fee` | confirmed |
| Conta de recebimento (Asaas) | `charge.Account` | ADR 0039 |
| Cobrança, link de pagamento | `charge.Charge` | ADR 0039 |
| Juros do parcelamento: a loja paga / o cliente paga | `charge.InstallmentCost` (`store` / `client`) | ADR 0039 |
| Acréscimo do cartão | `order.Payment` card cost part | ADR 0039 |
| Antecipação automática do cartão | `charge.Account` anticipation | ADR 0039 |
| Pedir sinal (loja) / Pede sinal (item) | tenant setting / `catalog.Item.AsksDeposit` | ADR 0039 |

**`domain/charge`:**
- `Account`: the store's Asaas account id, wallet id, state (`awaiting_documents`, `under_review`, `approved`, `rejected`), anticipation on or off, the installment cost setting, terms accepted by and when, version. Its key stays in the adapter, never in the domain.
- `Charge` (a Cobrança): order id, `order.PaymentKind`, the amount that counts towards the order, origin (`store_page` or `staff`), expiry (3 days for a staff Cobrança), state, who created it, and its attempts.
- `Attempt`: one Asaas payment made for a Charge: method (`pix` or `card`), installments (1–12), card cost, fee, Asaas payment and installment ids, Pix code expiry or invoice URL, state, the fee refunded, and the order payment it produced. At most one attempt of a Charge is paid; paying one cancels the others.
- `Fee(paid shared.Money) shared.Money`: 1%, half up, in cents.
- `CardCost(amount shared.Money, installments int, rates Rates, who InstallmentCost) shared.Money`: zero when the store pays.
- State moves with tests for every pair; the money rules are table-tested and fuzzed.

**`app/charge` use cases:**
- `OpenAccount`, `RefreshAccount`, `SetAnticipation` and `SetInstallmentCost` (owner, new permission `identity.PermPaymentAccount`, `payment:account`);
- `Quote` (installment lines for an amount);
- `PayDeposit` and `PayOrder` (store page scope, by tracking token);
- `CreateCharge` and `CancelCharge` (`order:write`);
- `Refund` (`order:override`);
- `HandleEvent` (worker, system principal);
- `MonthFees` (owner).

**Driven ports:**
- `Provider`: account, documents, webhook, customer, charge, Pix code, payment read, cancel, refund, anticipation, account fees;
- `Accounts`, `Charges` and `Events`, the repositories;
- `KeyVault`: encrypts and decrypts the account key;
- `OrderPayments`, in `adapter/inproc`, on top of `app/order`: what is due, record an online payment as the system, void on refund, flag "A devolver";
- `Clock`, `IDs`, `TxManager`, `EventPublisher`.

No other context calls `app/charge`. The order screens read charges through the charge context's own endpoints.

### Changes to existing contexts

- **`order`:**
  - **`Payment`:** gains the charge that produced it (zero for one recorded by hand) and a card cost part, zero by default. The balance and deposit rules count only the part towards the order. A payment with a charge can't be voided by hand, only through a refund.
  - **The deposit:** "no sinal due" is a 0% deposit percent. Reaching awaiting_deposit with a zero deposit due releases the order as the system, with its own history line, "Pedido sem sinal: liberado pelo sistema". `RecordPayment` accepts the system principal for a payment that carries a charge.
  - **New outbox event:** fires when a change moves the amount due before payment, so the worker can cancel open charges.
  - **`PaymentMethod` stays as it is.** Asaas Pix maps to `pix` and Asaas card to `cartao_credito`, and the history says "Asaas".
- **`catalog`:** `Item.AsksDeposit` (default true). The kit's value is derived from its items, and the order line facts carry it.
- **`tenancy`:** the store setting "Pedir sinal" (default true).
- **`storefront` and `portal`:**
  - The confirmation, tracking and Minhas encomendas answers carry what is due and which ways to pay are on.
  - The manual PIX key is left out once the store's Asaas account is approved.
  - `CatalogDisplay` installments become available when the store has an approved account, computed by the backend.
- **`schedule`:** no change. It dates from the release, which now can be the order's creation day.

### Adapters

- **`adapter/asaas`**: a hand-written client on `net/http`, with no generated code and no SDK.
  - Base URL and parent key come from configuration; there is a sandbox URL.
  - Timeouts on every call; retries only on reads.
  - Errors map to the context's sentinels.
  - Contract tests run against recorded sandbox answers served by `httptest`.
- **`adapter/secretbox`**: AES-256-GCM from the standard library, shared with milestone 9's Melhor Envio tokens (whichever lands first builds it). The key comes from `PAYMENT_ACCOUNT_KEY` (32 bytes, base64), and each ciphertext carries its key id so the key can be rotated. Keys are never logged.
- **`adapter/postgres`**: the repositories, plus the webhook lookup. The webhook URL carries an opaque account reference, and a `SECURITY DEFINER` function maps it to the tenant (as the store functions do), so the handler can enter that store's scope.
- **`adapter/http`**:
  - admin routes for the account, its settings, charges, refund and the month's fees;
  - store page routes for the installment lines, "Pagar com Pix" and "Pagar com cartão", by tracking token;
  - `POST /api/v1/webhooks/asaas/{accountRef}`: public, rate-limited, with a body size limit; it checks the token hash in constant time and answers `200` or `401` with no detail.
- **`cmd/worker`**: processes stored webhook events and the "amount due changed" event; periodically refreshes accounts still under review.

### Schema (single migration owner, numbered when it lands)

| Change | Holds | RLS |
| --- | --- | --- |
| `payment_accounts` | one row per store: provider, Asaas account id, wallet id, the key's ciphertext and key id, the webhook token's hash, the opaque reference, state, anticipation, installment cost setting, terms accepted, version | staff only; owner-only use enforced in the app layer; the store page scope reads nothing |
| `charges` | tenant, order (composite FK), kind, amount towards the order, card cost, fee, how to pay, installments, Asaas payment id, invoice URL, expiry, state, payment id, created by, timestamps | staff; the store page scope reads one order's open charge only through a store function given a valid tracking token |
| `charge_attempts` | tenant, charge (composite FK), Asaas payment id and installment id, method, installments, amount towards the order, card cost, fee, Pix code expiry or invoice URL, state, fee refunded, timestamps | staff; read by the store page only through the same store function as its charge |
| `charge_events` | the webhook inbox: tenant, Asaas event id (unique per tenant), type, received at, processed at, attempts, last error. The body is kept only until processed | staff only; written by the webhook function |
| `payments` | gains `charge_id` (nullable) and `card_cost_cents` (default 0) | as today |
| `catalog_items` | gains `asks_deposit boolean NOT NULL DEFAULT true` | as today |
| `tenant_settings` | gains `asks_deposit boolean NOT NULL DEFAULT true` | as today |

Every new table follows the `new-migration` skill and gets the five RLS cases, plus the sixth (store page scope reads zero rows), because these are staff-only tables.

### Security points for review (`tenancy-security-reviewer`, Opus)

- The account key is encrypted at rest, decrypted only inside `adapter/asaas` calls, and never in logs, errors, events or the audit log.
- The webhook token is per store, stored hashed and compared in constant time.
- The webhook body is never trusted: the payment is read back from Asaas with that store's own key.
- A webhook for store A can never record a payment on store B: the reference resolves the tenant, and the Asaas payment must belong to that account and match a charge of that tenant.
- The client's CPF only passes through to Asaas: it is never stored, logged or put in an event.
- Store page answers never carry the fee, the account's data or anything staff-only. The Pix code and invoice URL are the client's own.
- Rate limits on the store page "Pagar" routes and on the webhook.
- The audit log shows account changes, settings and refunds, never the key.

## Steps

The files with one owner (`main.go`, `router.go`, `openapi.yaml`, the migrations) belong to the step that names them. Every step runs the narrowest tests while iterating and `make lint test` at the end.

| Step | Model | What | Tests and review |
| --- | --- | --- | --- |
| 10.0 | Opus, with the user | **Done:** ADR 0039 accepted, glossary terms in CLAUDE.md, the design document's milestone 10 screens, architecture 4.2 and 12, the build plan, the terms draft (`docs/legal/termos-pagamento-asaas.md`), the Asaas API notes (section "Asaas API notes" below). **Deferred to 10.12:** the sandbox checks | ADR accepted |
| 10.1 | Opus (`/new-migration`) | The migration and the webhook lookup function | Migration up, down, up; RLS cases; integration tests |
| 10.2 | Opus | Optional sinal in the domain: `catalog.Item.AsksDeposit` (a kit asks when any item does), the store setting `AsksDeposit`, the quote's 0% when nothing asks (all or nothing over the lines), and the system release when an order with zero deposit due reaches awaiting_deposit (created there, sent from its draft, or set to 0% while waiting) | Domain tables for every preset workflow, with and without a draft status; store page and staff orders, with and without a sinal; a kit with one item asking; an open order keeps its percent when the switch goes off |
| 10.3 | Opus | `domain/charge`; the `order` payment changes (charge link, card cost part, no hand void, the "amount due changed" event) | Domain tables: states, fee and card cost rounding (fuzzed), refund void, balance never counts the card cost |
| 10.4 | Sonnet | `adapter/asaas` (every assumption of ADR 0039 section 13 in one file, `assumptions.go`), `adapter/secretbox`, `cmd/fakeasaas` (dev compose and Playwright only, with its dev pay and refund page firing webhooks), the `Provider` and `KeyVault` port contracts, configuration (`ASAAS_ENABLED`, `ASAAS_BASE_URL`, `ASAAS_API_KEY`, `ASAAS_WALLET_ID`, `PAYMENT_ACCOUNT_KEY`, the rates table) | Contract suites against fakes and the real adapters (recorded answers); no secret in any error string |
| 10.5 | Sonnet | `app/charge` use cases and fakes; `adapter/inproc` order payments; app changes for the optional sinal (quote, store page place, settings, catalog) | Use case tests: authorization denied per role, happy paths, events, idempotency, Asaas down |
| 10.6 | Opus | Webhook handler, inbox, worker processing, account refresh; wiring in `main.go` and `router.go` | HTTP tests (bad token, unknown reference, replayed event, cross-tenant payment); worker tests; `tenancy-security-reviewer` |
| 10.7 | Sonnet (`/new-endpoint`) | Admin and store page endpoints, DTOs, `openapi.yaml`, `pnpm api:types` | Contract tests against OpenAPI; store page visibility tests (no fee, no account data, no CPF) |
| 10.8 | Sonnet | Web admin: Pagamento (open account, state, documents, installment cost, anticipation, terms, fees per month), the "Pedir sinal" setting, "Pede sinal" on items, the order charges panel (create, WhatsApp, cancel, refund), Hoje needs ("A devolver", "Contestada") | Vitest with MSW; 390 × 844 and desktop; `web-reviewer` |
| 10.9 | Sonnet | Store page: sinal or "Sem sinal" in the quote and cart; "Pagar com Pix" (CPF if needed, QR, copy, expiry, live state); "Pagar com cartão" (installment lines, redirect and return); "Pagar o pedido agora" for orders with no sinal; the manual key hidden once Asaas is approved; installments in `ProductPrice`; tracking and Minhas encomendas | Vitest; Playwright with a fake Asaas; `web-reviewer` |
| 10.10 | Sonnet | Audit catalogue lines; reports split into amount and card cost; the owner's monthly fee report | Audit and report tests |
| 10.11 | Main session | End to end on the real stack against `cmd/fakeasaas`, desktop and 390 × 844: open an account; pay Pix and card (1x and 12x, both installment settings); a partial and a full refund; change an order after a charge; a late payment becoming "A devolver"; an order with no sinal; `ASAAS_ENABLED` off shows today's flow. `make lint test`, `make test-integration`, the Android shell still builds. Then the one PR | Results shown, not summarised |
| 10.12 | Main session, later | **Needs the user's sandbox key.** The nine sandbox checks; any assumption that came out differently is changed in `assumptions.go` and ADR 0039 section 13; the same end to end against the Asaas sandbox (a tunnel for the webhook, or the polling fallback) | Results shown |

### Sandbox checks (step 10.12)

1. Whether the payer's CPF or CNPJ is required to create a Pix or card charge.
2. Webhooks registered per subaccount, and their events, including account status.
3. A fixed-value split on a single charge and on an installment charge, and what a refund does to it.
4. The invoice page for a card charge with installments and for "any" method, and its return URL.
5. How a card in installments is reported: one confirmation or one per installment.
6. Whether the API gives an account's own card fees per number of installments.
7. The automatic anticipation endpoints, and the cost they report.
8. The Pix code's expiry.
9. Whether a CPF or CNPJ that already has its own Asaas account can get a subaccount under Encomendo.

## Session runbook

Everything a session needs to build steps 10.1 to 10.11 without asking. If something comes up that this plan and ADR 0039 don't answer, pick the option that keeps the dependency rule, tenant isolation and testability, write it into ADR 0039 under a new "Decided during the build" list, and go on. Stop and ask only when a root rule of CLAUDE.md would have to bend.

- **Where:** worktree `../encomendo-payments`, branch `feat/m10-online-payments`. Rebase on `origin/main` before the PR. `COMPOSE_PROJECT_NAME=encomendo-payments` for `make dev-up`.
- **Delivery:** commits on the branch as each step passes (Conventional Commits, scoped by context: `feat(charge): …`, `feat(order): …`, `feat(web/configuracoes): …`), pushed with the gh credential helper. **One PR at the end** with the template, for the user to review and merge. Claude never merges it.
- **Agents:** subagents may build a step in their own worktree branched from this branch, on the model the step names. The main session reviews, then merges their branch into this one locally, never into `main`. Steps 10.1 to 10.3 go in order; 10.4 may run beside 10.3; 10.5 after 10.3 and 10.4; 10.6 and 10.7 after 10.5; 10.8 and 10.9 beside each other after 10.7; 10.10 after 10.7.
- **One owner of the shared files:** the main session alone edits `main.go`, `router.go`, `openapi.yaml` and the migration, as steps 10.1, 10.6 and 10.7 name.
- **Reviews:** `go-reviewer` after each backend step, `tenancy-security-reviewer` (Opus) after 10.1, 10.6 and 10.7, and `web-reviewer` after 10.8 and 10.9. Every finding is fixed or answered in the PR description.
- **Gates for each step:** the narrowest tests while iterating, then `make lint test`, plus `make test-integration` when adapters changed. At the end, the real-stack check of 10.11 with screenshots at desktop and 390 × 844, and the Android shell build.
- **Tooling:** Go is not on PATH (see the local toolchain note: `GOTOOLCHAIN=go1.27.0`, golangci-lint v2.15). No new Go dependency. QR codes come from Asaas as an image, so the web needs no QR library.
- **Asaas API:** written against the notes below and Asaas's documentation, never a live call. Each assumption that a sandbox check could change lives in `adapter/asaas/assumptions.go`, with a comment naming its check.
- **Outside this session (the user's):** Encomendo's Asaas account and enablement, the sandbox key (step 10.12), the production secrets, turning `ASAAS_ENABLED` on, the legal review of the terms, the accountant, the privacy notice.

## Asaas API notes

Asaas's documentation was read on 2026-12-02. The full notes, with the endpoints, fields, example answers and sources, are in `docs/plans/m10-asaas-api-notes.md`. Fixtures in `adapter/asaas/testdata` copy those shapes, and anything marked `[UNCONFIRMED]` there is an assumption in `assumptions.go`.

The calls Encomendo makes, all with the header `access_token`:

| What | Call | Key |
| --- | --- | --- |
| Open the account, with its webhook and site | `POST /v3/accounts` (key at `accessToken.apiKey` or `apiKey`; `walletId`) | Encomendo's |
| Account state, daily | `GET /v3/myAccount/status` (`general`: `APPROVED`, `PENDING`, `AWAITING_APPROVAL`, `REJECTED`) | the store's |
| Card fees and anticipation cost | `GET /v3/myAccount/fees` | the store's |
| Automatic anticipation | `GET` / `PUT /v3/anticipations/configurations` (`creditCardAutomaticEnabled`) | the store's |
| The payer | `POST /v3/customers` (`name`, `cpfCnpj` required) | the store's |
| Pix or card payment, with the fee | `POST /v3/payments` (`billingType` `PIX` or `CREDIT_CARD`, `installmentCount` and `totalValue` for installments, `split[{walletId, fixedValue | totalFixedValue}]`, `callback.successUrl`, `externalReference`) | the store's |
| Pix code | `GET /v3/payments/{id}/pixQrCode` (`encodedImage`, `payload`, `expirationDate`) | the store's |
| Read back | `GET /v3/payments/{id}`; `GET /v3/payments?installment={id}` | the store's |
| Cancel an attempt | `DELETE /v3/payments/{id}`; `DELETE /v3/installments/{id}/payments` | the store's |
| Refund | `POST /v3/payments/{id}/refund` (`value`, `splitRefunds`); `POST /v3/installments/{id}/refund` | the store's |

Webhook events handled: `PAYMENT_CONFIRMED`, `PAYMENT_RECEIVED`, `PAYMENT_OVERDUE`, `PAYMENT_DELETED`, `PAYMENT_REFUNDED`, `PAYMENT_PARTIALLY_REFUNDED`, `PAYMENT_REFUND_IN_PROGRESS`, `PAYMENT_CHARGEBACK_REQUESTED`, `PAYMENT_CHARGEBACK_DISPUTE`, `PAYMENT_AWAITING_CHARGEBACK_REVERSAL`, `ACCOUNT_STATUS_*`. Any other is stored and ignored. Never used: payment links and Checkout (no split, or no variable card cost).

## Sources

- [Asaas: creating subaccounts](https://docs.asaas.com/docs/criacao-de-subcontas), [approval flow](https://docs.asaas.com/docs/detalhamento-do-fluxo-de-aprovação-de-subcontas)
- [Asaas: credit card charges and the invoice page](https://docs.asaas.com/docs/cobrancas-via-cartao-de-credito)
- [Asaas: Pix QR code](https://docs.asaas.com/reference/obter-qr-code-para-pagamentos-via-pix)
- [Asaas: webhooks](https://docs.asaas.com/docs/receba-eventos-do-asaas-no-seu-endpoint-de-webhook), [payment events](https://docs.asaas.com/docs/eventos-de-webhooks)
- [Asaas: automatic anticipation](https://docs.asaas.com/changelog/endpoint-para-configurar-antecipação-automática-de-cobranças-de-cartão-de-crédito)
- [Asaas: split](https://blog.asaas.com/split-de-pagamento/)
