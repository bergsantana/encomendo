# ADR 0048: Asaas as the only way a client pays

Status: Accepted (2026-12-05).
- The table of answers is the user's (2026-12-05) and binds the design.
- Everything under "Claude's choices" is Claude's, made while writing this record. Each one keeps the answers, the dependency rule and tenant isolation; the user may still change any of them. The user confirmed choice D on 2026-12-05.

Amends:
- ADR 0023: "payments recorded by hand". They remain for staff orders only (Novo pedido).
- ADR 0030: a payment recorded by hand may go on any order. It may no longer go on a store page order.
- ADR 0033: the PIX key ("Chave PIX, nome de quem recebe", `portal.PixKey`) shown after a store page order, and "Encomendo never takes the payment". The PIX key is removed from the whole system; a store page order is paid only through Asaas.
- ADR 0037: Página da loja's "Pagamento" group (the PIX key) is removed.
- ADR 0039:
  - Answer 5: the manual PIX key is not hidden once the account is approved, it is gone.
  - Answer 6 and section 4: the Taxa do Encomendo is the store's rate (`tenants.fee_basis_points`, 1% by default), not a fixed 1%.
  - Answer 16 and section 8: anticipation stays the owner's choice, but the owner now also picks who pays its cost, and sees what it costs.
  - Section 1 ("until the account is approved, the store keeps today's flow: the PIX key and payments recorded by hand"), section 12 ("`ASAAS_ENABLED` off: the store page shows today's PIX key flow") and section 13's minimum amount ("below it, the store page shows the manual flow"): without online payment, the store page takes no orders.
  - Section 9 and choice E: a store page order with no sinal due is never released at placement, and "Pagar depois, direto com a loja" is removed.
- ADR 0046:
  - Answer 4, choices K and L, and section 1: "Pagar ao fazer o pedido" stops being a setting. Every new store page order is placed under the checkout term. `tenant_settings.pays_at_checkout` is dropped.
  - Choice F: the checkout amount also takes the total when the saldo left would be below the online minimum (choice D below).
  - Section 5, "Liberar sem o pagamento": the client pays later through the order's link, by Pix or card, not "direto com a loja".
- ADR 0047:
  - Answer 4: after an unlink the store page does not show the PIX key again; it stays published and takes no orders.
  - Section 1: a new open kind, `store_balances`, refuses the unlink while a store page order still has a saldo to receive.
- `docs/architecture.md`: 4.2 (charge, order, portal), 5.5 item 8, 7 (tables and migrations) and 12 (the payments question).

Plan: `docs/plans/asaas-only.md`.

## Context

Since ADR 0039 a client can pay through Asaas, and since ADR 0046 a store page order can be paid when it is placed. Two other ways stayed open:

- **The manual PIX key** (ADR 0033), shown after a store page order while the store's account is not approved, for an amount below Asaas's minimum, and after an unlink (ADR 0047). A payment to it carries no split, so it pays no Taxa do Encomendo, and staff must type it in.
- **"Registrar pagamento"** on every order, store page orders included. Staff can record by hand the saldo of an order the client placed on the page, so the money of an online sale can leave Encomendo's flow after the sinal.

The user wants one path for a client's money: Asaas. A store that cannot take money through Asaas keeps its page, but takes no orders on it. The Taxa do Encomendo becomes the rate of the store's plan (plans arrive in a later step), and the owner gets to see, and pass on, what card anticipation costs.

## Decision

### The user's answers (2026-12-05)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Ways a client pays | **Asaas is the only way a client pays through Encomendo.** The manual PIX key is removed from the whole system |
| 2 | Store page orders | **Paid online only.** The checkout term of ADR 0046 is always on for them, and "Pagar ao fazer o pedido" stops being a setting. The saldo is paid only through an Asaas Cobrança. Staff can never record a payment by hand ("Registrar pagamento") on a store page order: hidden in the screen, refused by the API and by RLS |
| 3 | Store page orders already open when this ships | **Asaas only too, no grandfathering.** A payment by hand is refused on every store page order, old ones included; their saldo goes through a Cobrança |
| 4 | A store that can't take online payments | Account not approved, unlinked (ADR 0047), or `ASAAS_ENABLED` off: the store page **stays published and browsable**, and Finalizar is disabled with **"Esta loja ainda não recebe pedidos pelo site."** The user accepts that production store pages take no orders until `ASAAS_ENABLED` is on, and will turn it on before deploying |
| 5 | Payments by hand | Cash, a direct PIX and the other forms stay **only for orders staff create in Novo pedido** (origin `admin`), with **no Taxa do Encomendo** on them |
| 6 | Taxa do Encomendo | **The plan's rate on each Asaas payment**: the sinal and the saldo each pay it. Plans come in a later step; for now the rate is a **per-store value, 1% by default** (`tenants.fee_basis_points`), set only by the platform |
| 7 | Anticipation's cost | A note by "Antecipação automática do cartão": receiving earlier has a cost, Asaas's rate, and a worked example. On each card payment of an order, its **estimated anticipation cost, Dono only**. Rates come from Asaas's `/myAccount/fees`; when missing, a **safety table: 2,00% ao mês (1x) and 2,49% ao mês (parcelado)**, marked "estimado". A rate **above 4% ao mês is suspect**: the table is used, and the owner is warned |
| 8 | Who pays anticipation | A new owner setting **"Taxa de antecipação: a loja paga / o cliente paga"**, card only, only while anticipation is on. When the client pays, it is grossed up into the existing **"Acréscimo do cartão"** (one line). The store absorbs any gap. The Taxa do Encomendo is computed on everything the client pays |
| 9 | "Liberar sem o pagamento" | Stays, owner only. The client then pays later through the order's link, by Pix or card |
| 10 | Unlinking (ADR 0047) | Also refused while store page orders still have a saldo open |

### Claude's choices

| # | Question | Choice | Why |
| --- | --- | --- | --- |
| A | How an order is known to be Asaas only (answer 3) | **By its origin, with no new column.** `Order.OnlineOnly()` is true exactly when the order's origin is `order.OriginStore`. The API, the domain and RLS all key on `orders.origin = 'store'` | Answer 3 makes "placed on the store page" and "paid only through Asaas" the same set of orders, old and new. `origin` exists on every row since 0021, is written once at insert (`encomendo_app` has no `UPDATE` on it), and RLS can read it in one `EXISTS`. An `online_only` column (the planning draft) would either be a copy of `origin` or need a backfill that makes it one, and two columns that must agree are two places to get wrong |
| B | What changes for store page orders already open | **Only the way they are paid.** They get no checkout term after the fact: an order placed before this ships is not cancelled after 24 hours. Their sinal is paid on the order's link (the payment block of ADR 0039), their saldo through a staff Cobrança. Payments recorded by hand before stay, count, and can still be voided by the Dono ("Anular pagamento"), which only corrects the record. "Liberar sem sinal" stays for them | A term the client never saw can't be added to their order (ADR 0030: terms are frozen). Refusing new payments by hand is enough to meet answer 3. Voiding an old wrong entry adds no money outside Asaas, and refusing it would leave a wrong "Pago" on the order for good |
| C | Where the refusal lives | Three times: the domain (`order.ErrOnlineOnly` from the payment by hand), the API (`409 online_payment_only`) and RLS (the staff `INSERT` policy on `payments` refuses a row whose order has origin `store`; 0043). The system scope, which records Asaas payments, is not touched. Voids (`UPDATE` of the void columns) stay allowed, per choice B | Answer 2 asks for RLS. Keying the policy on the order's origin needs no column on `payments` |
| D | A saldo below Asaas's online minimum (R$ 5,00) | **Confirmed by the user (2026-12-05).** `Order.CheckoutDue()` takes the **total** when what would be left after the checkout amount is above zero and below the minimum. A saldo below the minimum that appears later (a frete agreed after the order, a changed order, or an order placed before ADR 0046) can't be charged online: "Cobrar pelo Asaas" says so, and staff close it with a discount in "Alterar pedido" (`order:manage`), the existing tool | Without it, a R$ 8,00 order with a 50% sinal (raised to R$ 5,00 by ADR 0046 choice F) would leave a R$ 3,00 saldo nobody can pay: no payment by hand, and no Cobrança below the minimum. The discount already exists, is audited, and is the owner's or the admin's |
| E | Where the rate lives | `tenants.fee_basis_points` (`smallint`, default 100, `CHECK` 1 to 1000), with **no API and no grant to `encomendo_app` to change it**: the platform changes it by SQL as `encomendo_owner` until plans exist. Each attempt keeps the rate it was made with (`charge_attempts.fee_basis_points`), so a new rate never changes a fee already split, and a refund returns the fee at the rate it was taken | The rate belongs to the store's plan (answer 6), and plans are the next step. A column on `tenants` is where the plan's rate will be copied from, and a store can't set its own fee |
| F | The anticipation rates | `charge.AnticipationRates`, two monthly rates in basis points (1x and parcelado) and their source: `asaas` (read from `GET /myAccount/fees`, cached with the card fees) or `table` (`ASAAS_ANTICIPATION_RATES`, default `200,249`, a deploy changes it). A rate missing, zero or **above 400 basis points** is replaced by the table; above 400 also sets `suspect`, which warns the owner. Values from the table are always shown with "(estimado)" | Answer 7. One threshold, one fallback, one place in the adapter. A rate Asaas reports that is clearly wrong never prices a client's card |
| G | The estimate | `charge.AnticipationEstimate(amount, n) = ⌈amount × r(n) × (n + 1) ÷ 20000⌉`, with `r(1)` the 1x rate and `r(n)` the parcelado rate, in basis points per month. A card in full waits about one month; n installments wait on average (n + 1) ÷ 2 months. R$ 1.000,00 in 1x at 2,00% ao mês: R$ 20,00. R$ 1.000,00 in 3x at 2,49% ao mês: R$ 49,80 | A plain, stated rule the owner can check by hand. It is an estimate: Asaas counts days, not months, and the screen says "cerca de" |
| H | The client paying anticipation | `charge.AnticipationPayer` (`store` / `client`, default `store`) on the account, column `payment_accounts.anticipation_payer`, `payment:account` (Dono). It applies to card payments only, and only while anticipation is on; Pix is never touched. The card amount is grossed up with ADR 0039's card cost rule, extended (section 5) | Answer 8. One line for the client, "Acréscimo do cartão", whatever its parts |
| I | Taking orders | `storefront.PageView.TakesOrders`, read live on every page request (never cached): `ASAAS_ENABLED` on and the store's account `approved`. Place re-checks it and answers `409 store_not_taking_orders`. In the database, the deferred check of a new store page order (`store_order_checkout_check`, under the account's shared lock of ADR 0047) requires `checkout_state = 'awaiting'` and an approved account (`store_takes_online`) | The page must say it before the client fills the form; the server must refuse whatever the page showed; and the database holds the rule a third time, as ADR 0046 did |
| J | Unlink (answer 10) | A new open kind, **`store_balances`**: store page orders not cancelled, not awaiting their checkout payment (that is `awaiting_checkout` already), with something still to pay. "{n} pedido(s) da loja com saldo a receber" | Unlinking would leave those saldos with no way to be paid at all |
| K | Names | `Order.OnlineOnly()`, `order.ErrOnlineOnly`, `charge.FeeRate`, `charge.AnticipationPayer`, `charge.AnticipationRates`, `charge.AnticipationEstimate`, `storefront.PageView.TakesOrders`. Problem codes `online_payment_only`, `store_not_taking_orders`. pt-BR: "Taxa de antecipação", "Custo da antecipação (estimado)" | Each is the word already in the glossary or in the user's answer |
| L | The PIX key's data | Removed everywhere: `portal/pix.go`, `storefronts.pix_kind`, `pix_value` and `pix_receiver`, the `client_orders` view's `store_pix_*` columns, the API fields, Página da loja's group, the store page blocks and the "Pedido feito" e-mail line. The audit log keeps its old entries (append-only), and Atividade's catalogue keeps the labels to read them | Answer 1. History is never rewritten |

### 1. Who pays how

| Order | Sinal | Saldo | By hand | Taxa do Encomendo |
| --- | --- | --- | --- | --- |
| Store page order (origin `store`), new | Paid when placed (ADR 0046 checkout term), or the total when no sinal is due | A staff Cobrança ("Cobrar pelo Asaas") | Refused | On each Asaas payment |
| Store page order already open | On the order's link, or a staff Cobrança | A staff Cobrança | Refused (voiding an old one stays) | On each Asaas payment |
| Staff order (origin `admin`) | By hand, or a staff Cobrança | By hand, or a staff Cobrança | Allowed | Only on a Cobrança |

### 2. Store page orders

- **Every new store page order is placed under the checkout term** (`order.Checkout`, state `awaiting`, 24 hours). ADR 0046's rules hold unchanged otherwise: what is paid, the 24-hour cancel, the late payment refunded by the system, nothing started before the payment.
- **The amount** (`Order.CheckoutDue()`):
  - a sinal due: the sinal, raised to R$ 5,00, capped at the total (ADR 0046 choice F);
  - no sinal due: the total, frete included;
  - and, by choice D, the total whenever the saldo left would be above zero and below R$ 5,00.
- **"Pedir sinal"** alone decides between the sinal and the total. There is no other switch.
- **The saldo** of a store page order is paid only through a Cobrança, which staff create and send by WhatsApp (ADR 0039 section 2).
- **"Liberar sem o pagamento"** (`order:override`, Dono) stays. The order goes on, and its checkout amount stays payable on the order's link, by Pix or card. The owner can also send a Cobrança.
- **Payments by hand are refused** (choice C). The order screen hides "Registrar pagamento" and says why.
- **Old store page orders** follow choice B.

### 3. A store that does not take orders

- **When:** `ASAAS_ENABLED` off, no account, an account not `approved` (sent documents, in review, refused), or an account unlinked.
- **The store page** stays published and browsable: catalog, kits, Monte o seu, the cart and "Calcular frete" work. Finalizar's "Fazer pedido e pagar" is off, with "Esta loja ainda não recebe pedidos pelo site." and "Falar com a loja" (`wa.me`). The same sentence sits under the header.
- **Place** answers `409 store_not_taking_orders` and saves nothing, whatever the page showed. The database refuses the insert at commit (choice I).
- **Tracking and Minhas encomendas** of orders already placed keep working. An order awaiting its checkout payment can't be paid while the account is gone; the worker cancels it after 24 hours (ADR 0046 section 4).
- **The admin** says it on Página da loja and on Configurações › Pagamento (design document).

### 4. The Taxa do Encomendo

- **The rate** is `charge.FeeRate`, read from `tenants.fee_basis_points` by `appcharge.StoreFacts.FeeRate`. Default 100 (1%), from 1 to 1000. Only the platform sets it (choice E).
- **The fee** of an attempt is `Fee(paid, rate)`: the rate of everything the client pays through Asaas (the amount, the frete, the card surcharge with its anticipation part), in cents, rounded half up, as ADR 0039 section 4. The sinal and the saldo each pay it.
- **Each attempt keeps its rate** (`charge_attempts.fee_basis_points`). Refunds return `fee × refunded ÷ paid` of that attempt, as before.
- **Payments by hand** (staff orders only) pay no fee.
- **The owner sees the rate** on Configurações › Pagamento ("{taxa} de cada pagamento online") and in the terms. The terms text (`docs/legal/termos-pagamento-asaas.md` §3.1) still names 1%; it is versioned with plans (next step), and the version accepted today stays valid at 1%.

### 5. Anticipation

- **Rates** (choice F): read from Asaas, else the table, marked "estimado"; above 4% ao mês, the table plus a warning.
- **The note** by "Antecipação automática do cartão", always shown (on or off): the rates, and the cost of R$ 1.000,00 in 1x and in 3x (choice G).
- **Per card payment** (Dono only): each card attempt made while anticipation is on keeps its estimate (`charge_attempts.anticipation_cents`) and the rates' source (`anticipation_source`, `asaas` / `table`), both or neither, card only. The order screen shows "Antecipação: cerca de R$ {valor}" under the payment.
- **Who pays** (choice H). When the store pays, nothing changes for the client. When the client pays, the card's gross-up becomes:

  `gross = ⌈amount × (10000 − base) ÷ (10000 − r_n − a)⌉`, computed with both sides doubled so it stays in integers, where:
  - `r_n` is Asaas's card rate for n installments, `r_1` for 1x (ADR 0039);
  - `base` is `min(r_1, r_n)` when the client pays the installments ("Juros do parcelamento: o cliente paga"), else `r_n`. The minimum keeps ADR 0039's rule that a band cheaper than 1x gives no discount, and stops "o cliente paga" from charging less than "a loja paga" once anticipation is grossed up; it equals `r_1` in the normal case, `r_n > r_1` (amended in the `domain/charge` PR);
  - `a` is the anticipation rate for n times (n + 1) ÷ 2 when the client pays anticipation, else 0.

  The "Acréscimo do cartão" is `gross − amount`, one line. A card is "sem juros" only when the store pays both. A 1x card can now carry a surcharge (the anticipation alone). The Taxa do Encomendo is computed on `gross`; the store absorbs that fee on the surcharge, the rounding, and any difference between the estimate and what Asaas really takes.
- **The store page's price line** ("ou {n}x de R$ {parcela} sem juros", ADR 0037) shows "sem juros" only when the store pays both; otherwise "ou até {n}x no cartão".
- **The setting** is kept while anticipation is off, and has no effect then.

### 6. Unlinking (ADR 0047)

- `Accounts.OpenItems` gains `store_balances` (choice J), counted in the same transaction, under the exclusive lock. The orders behind it join `references`.
- After an unlink the store page takes no orders (section 3) instead of showing the PIX key.

### 7. Contract

- New: `PUT /api/v1/admin/payments/account/anticipation-payer` (`payment:account`, body `{ "payer": "store" | "client" }`, `Idempotency-Key`), answering the account.
- `PaymentAccount` gains `feeBasisPoints`, `anticipationPayer` and `anticipationEstimate` (`rates` per 1x and parcelado, `source`, `suspect`, `examples` for R$ 1.000,00 in 1x and 3x). `anticipationEstimate` replaces `anticipationCost`, which is removed with PR 9.
- `ChargeAttempt` (owner's answers only) gains `anticipationCents` and `anticipationEstimated`.
- `Order` (staff) gains `onlineOnly`. The store page's page view gains `takesOrders`.
- Problem codes: `409 online_payment_only` ("Pedidos da página da loja são pagos só pelo Asaas. Use Cobrar pelo Asaas.") and `409 store_not_taking_orders` ("Esta loja ainda não recebe pedidos pelo site.").
- `store_balances` joins the `openItems` kinds of `account_in_use`.
- Removed (PR 9, after the web stops reading them): the route `PUT /api/v1/admin/portal/pix` (`PortalPixRequest`, `Pix`, `PixKind`); the PIX key (`pix`) of the portal settings, the store page's placed order, tracking and client order answers; `paysAtCheckout`, `paysAtCheckoutAvailable` and `paysAtCheckoutSuggested` in the settings; `anticipationCost`. `StorePix` (the Asaas Pix code of an attempt) and `/store/track/{token}/payment/pix` are Asaas's and stay.

### 8. Migrations

| Number | Lands with | What |
| --- | --- | --- |
| `0042_fee_rate_anticipation.sql` | PR 4 (additive) | `tenants.fee_basis_points` (`smallint NOT NULL DEFAULT 100`, `CHECK` 1 to 1000, no `UPDATE` grant to `encomendo_app`; `encomendo_store_fn` reads it). `payment_accounts.anticipation_payer` (`text NOT NULL DEFAULT 'store'`, `store` / `client`; `UPDATE` grant to `encomendo_app`; `encomendo_store_fn` reads it and `anticipation`). `charge_attempts.fee_basis_points` (backfilled 100, then `NOT NULL` with no default), `anticipation_cents` and `anticipation_source` (`asaas` / `table`), both or neither, card only. `store_payment_settings()` also returns `anticipation` and `anticipation_payer`. `store_add_charge_attempt` takes the rate and the anticipation estimate, and checks the rate equals the store's own. Audit: `anticipation_payer` is a field of the account |
| `0043_store_orders_asaas_only.sql` | PR 6 (the switch) | The `payments` staff `INSERT` policy is replaced by one that also requires `NOT EXISTS` an order of the same store with that id and `origin = 'store'`; the system scope's policy is unchanged. `store_order_checkout_check()` is replaced: a new store page order must be `awaiting`, with an approved account (`store_takes_online`, under the shared lock), and the checkout amount's minimum rules. `SELECT (pays_at_checkout)` is revoked from `encomendo_store_fn` |
| `0044_drop_pix_key.sql` | PR 9 (removal) | `client_orders` is recreated without `store_pix_*`. `storefronts.pix_kind`, `pix_value` and `pix_receiver` and `tenant_settings.pays_at_checkout` are revoked and dropped. Down restores the columns empty |

No new table, role or permission. Each migration has its RLS and integration tests (`/new-migration`); 0043's adds "staff can't insert a payment on a store page order, old or new; the system scope can; staff can still void an old one".

## Consequences

- **One path for a client's money on the store page.** Every store page payment carries the Taxa do Encomendo, and staff never type a store page payment in.
- **Stores without an approved account take no store page orders.** Their pages stay up and say so. Before, they took orders paid by PIX key.
- **Old store page orders** with a saldo open need a Cobrança to be closed, or a cancel. A store whose account is not approved (or was refused) can't collect them at all: the owner gets the account approved, gives the saldo as a discount, or cancels. A refused account leaves such saldos uncollectable through Encomendo.
- **A small saldo** (below R$ 5,00) is avoided at checkout and closed by a discount otherwise (choice D).
- **The fee becomes a per-store value**, ready for plans. Changing it is a platform SQL until then.
- **Owners see anticipation's cost** before turning it on, and can pass it to the client; the client sees one surcharge line, which may now appear on 1x.
- **The web** must stop reading the PIX fields and `paysAtCheckout` before the backend drops them (PR 8 before PR 9), or cached bundles break.
- **The e2e suite** places store page orders only with the payments profile (`fakeasaas`) and `ASAAS_ENABLED` on. `backend/test/e2e/store_test.go` records a sinal by hand on a store page order today; it pays through the fake instead. The CI workflow change needs the `workflow` token scope.

### Production risk

`ASAAS_ENABLED` is **off in production** today (ADR 0039 answer 15). From the deploy of PR 6, **no store page takes an order until it is on and the store's account is approved**. The user will turn `ASAAS_ENABLED` on before deploying (answer 4). Before that deploy, the operator also checks:

- Encomendo's parent account is homologated and split is on (ADR 0039 section 14);
- each store with a published page has an approved account, or knows its page will take no orders;
- the open store page orders with something due in stores without an approved account (they can no longer be paid by hand; Consequences).

## Alternatives considered

- **Grandfathering the store page orders open at deploy** (the planning draft: `online_only = false` for them, so they kept "Registrar pagamento"). Rejected by the user (answer 3).
- **An `orders.online_only` column.** With answer 3 it would equal `origin = 'store'` on every row. Rejected (choice A).
- **Keeping the PIX key as a fallback** while the account is not approved or below the minimum. It carries no fee, needs staff to type the payment, and is the second path the user asked to remove. Rejected (answer 1).
- **Unpublishing the page of a store that can't take orders.** The client's links and the store's catalog would vanish for something the owner fixes in Pagamento. Rejected (answer 4).
- **Retrofitting the 24-hour checkout term onto open store page orders.** The system would cancel orders the client placed under other terms. Rejected (choice B).
- **Refusing voids on old store page orders.** A wrong entry recorded before this ships would stay counted for good. Rejected (choice B).
- **A fixed 1% in code.** Plans need a rate per store. Rejected (answer 6).
- **Charging the client the anticipation as a separate line.** Two surcharge lines for one card. Rejected (answer 8).
- **Letting a saldo below R$ 5,00 be recorded by hand.** It reopens a manual path on store page orders. Rejected in favour of choice D.
