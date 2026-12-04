# ADR 0039 — Online payments through Asaas, the Taxa do Encomendo, and the optional sinal

- Status: Accepted by the user on 2026-12-02 (both rounds of answers below; choices A to E accepted). The sandbox checks could not run yet: section 13 lists the fallbacks the build uses, and a later step confirms them against the sandbox.
- Date: 2026-12-02
- Number: 0038 is taken by the shipping draft (`docs/plans/m9-shipping.md`, not merged yet), so this record takes 0039 and the work is milestone 10.
- Amends:
  - ADR 0023: "payments recorded by hand, no payment provider and no PIX code in v1". This is reversed.
  - ADR 0030: the deposit is always the total × the deposit percent, and a payment is only what counts towards the order. Both are amended.
  - ADR 0033: "Encomendo never takes the payment" and "store page orders always wait for the sinal". Both are reversed.
  - ADR 0037: "Parcelamento no cartão" stays disabled. It is now turned on.
  - `docs/architecture.md`: 4.2 (a new context), 5.5 (new staff-only tables) and 12 (the payments answer).
- Plan: `docs/plans/m10-online-payments.md`
- Terms draft: `docs/legal/termos-pagamento-asaas.md` (pt-BR, for a lawyer's review)

## Context

Today a store records every payment by hand (ADR 0023, ADR 0030):

- The store page shows the store's PIX key after an order.
- The client sends the receipt by WhatsApp.
- Staff type the payment in.

Every order asks for a sinal, and a store page order waits for it (ADR 0033).

The user asked for four things:

- the client pays inside Encomendo;
- the owner chooses when the money arrives and who pays the card cost;
- Encomendo earns 1% of each sale;
- the sinal becomes optional.

Research on 2026-12-02 compared several providers. The rates, with sources, are in the published rates page and the plan.

| Provider | Finding |
| --- | --- |
| InfinitePay | A hosted checkout only, with no split. Its webhook is unsigned. |
| Mercado Pago | OAuth per store, with an `application_fee`. Higher card rates. |
| PagBank | OAuth per store. Higher card rates. |
| Stripe Connect | Pix in Brazil by invitation only. |
| Pagar.me | Split only for clients that are a payment institution (PSP). |
| Asaas | Subaccounts created through the API under a parent account with a CNPJ. Split by fixed value or percent to another wallet. Pix QR codes through the API. A hosted invoice page for cards, up to 12x. Automatic anticipation set through the API. Webhooks per account, carrying a token we choose. |

Two facts shaped the design:

- **Asaas offers no client-side card tokenization.** Taking card numbers on Encomendo's page would put Encomendo's servers in PCI scope.
- **A manual PIX key can't carry a split**, so a payment to it can't pay the fee.

## Decision

### The user's answers (2026-12-02)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Provider and model | Asaas. One standard subaccount per store under Encomendo's Asaas account. The owner also gets an Asaas login for balance, withdrawals and statements. Not white label. Owners don't sign up on Asaas's site: Encomendo creates the account. |
| 2 | Where the client pays | Pix inside Encomendo: QR code and "copia e cola". A card on Asaas's invoice page, so no card number reaches Encomendo. |
| 3 | Installments | Up to 12x. The owner chooses per store who pays the installment cost: the store ("sem juros") or the client. |
| 4 | What can be paid online | The sinal of a store page order; the whole order when no sinal is due; and any amount due, through a charge staff create on the order and send by WhatsApp. |
| 5 | The manual PIX key | Hidden on the store page once the store's Asaas account is approved, so every online Pix carries the fee. |
| 6 | Encomendo's fee | Called "Taxa do Encomendo". 1% of what the client pays, split to Encomendo's wallet from the first version. It is charged on staff charges too. It is returned when a payment is refunded. Only the owner sees it. |
| 7 | Client CPF | Asked on the payment step when Asaas needs it, passed to Asaas, never stored in Encomendo. |
| 8 | Optional sinal | Built with this work: a store switch, and a switch per item while the store's is on. |
| 9 | A cart that mixes both | All or nothing: if any line asks for a sinal, the whole order does. |
| 10 | Orders with no sinal due | Released at once. The store page may offer to pay the whole order online. |
| 11 | Permissions | Only the owner opens the account, changes the installment setting and turns on early payment. |

### Claude's choices on the plan's open questions (accepted by the user on 2026-12-02)

| # | Question | Choice | Why |
| --- | --- | --- | --- |
| A | Names | Code context `charge`. pt-BR words: "Conta de recebimento", "Cobrança", "Acréscimo do cartão", "Antecipação automática do cartão", "Pedir sinal" (store), "Pede sinal" (item). | Each is the plain word a shop owner already uses, and none clashes with the glossary. |
| B | Kits | A kit has no switch of its own. It asks for a sinal when any of its items does. | One source of truth. A kit holds the items whose cost the sinal protects. |
| C | Staff orders | They follow the same switches, through the same quote code. Owner and Admin may still set one order's deposit percent (`order:manage`), 0% included. | ADR 0030 keeps one implementation for the price, the deposit and the date. |
| D | Open orders when "Pedir sinal" is switched off | They keep their sinal. The switch applies to orders created after it. | The deposit percent is a term frozen on the order. ADR 0030 says changed terms keep their values. |
| E | No sinal due, not paying online | The page offers "Pagar depois, direto com a loja". It doesn't say "Pagar na retirada", because a delivery order is never picked up. | Fits pickup and delivery. |

### The user's second round of answers (2026-12-02)

| # | Question | Answer |
| --- | --- | --- |
| 12 | Order of milestones | Payments (milestone 10) before shipping (milestone 9). The sinal base stays the full total until shipping lands. |
| 13 | Delivery | One branch and one pull request at the end, which the user reviews and merges. Claude doesn't merge it. |
| 14 | Sandbox | No key yet. Build against fixtures written from Asaas's documentation and the fallbacks in section 13. The sandbox checks and the sandbox end to end come later. |
| 15 | Go-live | Behind a server switch, `ASAAS_ENABLED`, off in production until Encomendo's Asaas account is ready. The optional sinal needs no Asaas and is live at once. |
| 16 | Card cost and anticipation | The client's "Acréscimo do cartão" covers Asaas's card fee for the installments only. Anticipation is the store's choice and the store's cost. |
| 17 | Refunds | Partial refunds too, such as the "Valor a devolver" after a paid order shrinks, or the sinal of a cancelled order. The fee is returned in proportion. |
| 18 | Staff charge links | Payable for 3 days. Staff create a new one after it expires. |
| 19 | Terms | Claude drafts the pt-BR terms, marked as a draft for a lawyer's review. They are versioned, and owners accept again when the version changes. |
| 20 | Asaas's Pix fee | The store pays it. A Pix costs the client the same as a card in full. |
| 21 | Rates table fallback | Asaas's public rates in the server's configuration, changed by a deploy. The owner sees a note that negotiated rates are not reflected. |
| 22 | Return from the card page | Ask Asaas to return the client to the tracking page. If Asaas refuses the store's domain, the page opens Asaas in a new tab, and the tracking page keeps checking. |

### 1. Accounts ("Conta de recebimento")

- Configurações › Pagamento › "Receber pelo Asaas", owner only:
  1. The owner accepts the terms, which state the Taxa do Encomendo. The account keeps the terms version, who accepted them and when.
  2. The owner fills in what Asaas requires: name, email, CPF or CNPJ, birth date or company type, phone, address, monthly income.
  3. Encomendo creates the subaccount with Encomendo's key, in one call that also registers the account's webhook with a token made for this store, and sets the account's site to the store page's address (`https://{slug}.encomendo.com.br`, so Asaas accepts the return to the tracking page). Asaas returns the account's key once, and Encomendo stores it encrypted at once.
  4. Asaas emails the owner to set a password and send the documents in Asaas's own app. Documents go to Asaas, never to Encomendo: without a white-label agreement, Asaas gives no document links through the API. Pagamento says so, with the email it went to.
- The state is read from Asaas: `awaiting_documents`, `under_review`, `approved`, `rejected`. In pt-BR: "Envie os documentos", "Em análise", "Aprovada", "Recusada". Until the account is approved, the store keeps today's flow: the PIX key and payments recorded by hand.
- One account per store. Closing or replacing one is out of scope for v1; the owner asks support.
- **The key is kept alive.** Asaas disables a key unused for 3 months. The worker reads every account's state once a day with its own key, which both refreshes the state and uses the key.

### 2. Paying

- **Pix:**
  1. Encomendo creates a Pix charge on the store's account, with the fee as a fixed split.
  2. Encomendo reads the QR code and the "copia e cola" code, and the page shows them with the expiry.
  3. The page polls the order's state until the payment is seen.
- **Card:**
  1. The client picks 1x to 12x on Encomendo's page. Each line comes from the backend, by the store's setting:
     - "3x de R$ 100,00 sem juros" when the store pays;
     - "3x de R$ 100,52 (total R$ 301,56)" when the client pays.
  2. Encomendo creates a card charge with that number of installments and sends the client to Asaas's `invoiceUrl`.
  3. Asaas returns the client to the tracking page.
- **A staff charge ("Cobrança") is paid on Encomendo's own tracking page**, not on an Asaas page. Staff send the order's tracking link with a `wa.me` message (rule 8), and the tracking page shows the requested amount with the same Pix and card choices as the store page. Asaas's payment links carry no split, and its hosted checkout can't add the card cost when the client pays it, so neither can take the Taxa do Encomendo under both installment settings (section 14).
- **A Cobrança and its Asaas payments:** a Cobrança is the request for one amount (the store page's sinal or whole order, or a staff Cobrança, which expires in 3 days). Each Pix code or card attempt the client starts is an Asaas payment made for it, with its own split. At most one of them can be paid: paying one cancels the others.
- **Charges are made on demand.** A charge is created when the client taps a payment button or staff create one, never when the order is placed. An Asaas failure never stops an order from being placed.
- **Tapping again reuses the open charge** when the order, kind, method, installments and amount are the same.
- **Store page answers** carry only what the client needs: the amount due, the ways to pay, and their own open charge's QR code or link. Never the fee, the account or anything staff-only (rule 7).

### 3. The payment on the order

- **A confirmed charge becomes an `order.Payment` recorded by the system:**
  - Pix maps to `pix`, a card to `cartao_credito`. `PaymentMethod` doesn't change, and the history adds "(Asaas)".
  - The payment links to its charge, and nobody can void it by hand: real money must go back through a refund.
  - The sinal releases the order and moves it on exactly as a payment recorded by hand does.
- **A payment has two amounts:**
  - what counts towards the order: the sinal or the saldo;
  - the card cost, zero unless the client pays the card cost.

  The order's total, sinal, "Pago" and "Falta pagar" count only the first. Reports show the card cost on its own line.
- **The card cost ("Acréscimo do cartão")** is the store's Asaas fee for that number of installments, grossed up, so the store keeps what it would keep on a payment in full. It is computed by the backend from the store's own rates when Asaas's API gives them, else from a rates table in configuration, with a warning to the owner that negotiated rates are not reflected.
- **Installments are recorded once,** for the whole amount, when Asaas confirms the card. The installments only decide when the store gets the money.

### 4. The Taxa do Encomendo

- **Every charge carries a split of a fixed value:** 1% of what the client pays, card cost and frete included, in cents, rounded half up. Encomendo computes it, so the fee is known before the payment and never depends on Asaas's net amount.
- **The fee is kept on the charge,** with its state: due, paid, returned, contested.
- **Only the owner sees it,** per payment and per month. The month total is what Encomendo's service invoice (NFS-e) to the store is issued from, outside the product.
- **It is not a plan.** "Plans and billing" stays an open question (architecture 12). An unpaid fee can't exist, because the split takes it at the source. So the fee never suspends a store.

### 5. Webhooks and the worker

- **Route:** `POST /api/v1/webhooks/asaas/{accountRef}`. `accountRef` is an opaque random reference, never the tenant id or the slug.
- **The handler:**
  - resolves the tenant through a `SECURITY DEFINER` function, as the store functions do;
  - compares the token's hash in constant time;
  - stores the event once, keyed by Asaas's event id per store;
  - answers `200`, or `401` with no detail.

  It is public, rate-limited and capped in body size.
- **The worker (`cmd/worker`):**
  - processes the stored events;
  - reads each payment back from Asaas with that store's key, and never trusts the webhook body;
  - checks that the payment belongs to that account and matches a charge of that tenant.

  Then it records, refunds or flags.
- **A store can't affect another store:** a webhook for store A never touches store B's data, because the reference, the key and the charge must all belong to A.

### 6. When the amount due changes

- **Open charges are cancelled** when lines, frete or discount change the amount due before payment. An outbox event triggers it, and the worker cancels them.
- **A late payment is never lost.** If one still arrives and no longer fits the balance due:
  - the charge becomes "A devolver";
  - the order and Hoje show it until the owner refunds it.

  The domain rule that a payment never exceeds the balance due (`payment_exceeds_due`) stays as it is.

### 7. Refunds and chargebacks

- **"Devolver pelo Asaas"** (`order:override`, owner) asks Asaas to refund all or part of one online payment, never more than that payment less what was already refunded. The amount is filled with the "Valor a devolver" when the order has one.
  - When Asaas confirms a full refund, the system voids the payment with the reason "Devolvido pelo Asaas".
  - A partial refund records the amount refunded on the payment. What the payment counts towards the order drops by that amount.
  - The fee returned is whatever Asaas reverses: proportional, as answer 17 says.
- **A cancelled order is never refunded automatically.** The cancel dialog offers "Devolver pelo Asaas" for each online payment.
- **Chargebacks** mark the charge "Contestada" and show on Hoje. If the store loses, the system voids the payment. The store is liable, not Encomendo.

### 8. When the store gets its money

- **Pix:** at once, in the store's Asaas account.
- **Card:** 32 days for a payment in full, or one installment a month.
- **"Antecipação automática do cartão"** (owner): Encomendo turns it on through Asaas's API and shows the cost Asaas reports. This is the only payout setting in Encomendo.
- **Withdrawals** to the store's bank are made in Asaas.

### 9. The optional sinal

- **"Pedir sinal"** is a store setting next to "Sinal (%)", on by default. The setting is `settings:write`, like the percent.
- **"Pede sinal"** is a switch on each catalog item, on by default, shown only while "Pedir sinal" is on (`catalog:write`). A kit asks when any of its items does (choice B).
- **The quote decides the deposit percent of a new order** (store page and staff, choice C):
  - "Pedir sinal" is off, or no line asks: 0%;
  - otherwise: the store's percent of the deposit base.

  The base is the full total today. It becomes the total less the frete if ADR 0038 lands first. Existing stores and items default to asking, so nothing changes for them.
- **"No sinal due" means the deposit due is zero.** It is the existing 0% term (ADR 0030 allows 0 to 100), with no new order column.
- **An order with no sinal due is released by the system when it reaches awaiting_deposit:**
  - a store page order, at creation;
  - a staff order, when it leaves its draft.

  The release date is that day. The promise, purchases, stock reservation and the production queue follow as after a sinal. The order then moves to the first status after awaiting_deposit, as `moveOnFromDeposit` already does.
  - The history reads "Pedido sem sinal: liberado pelo sistema".
  - The same applies to a 0% that an owner or admin set by hand. Today such an order waits in awaiting_deposit until someone moves it. It now goes on by itself, since nothing is awaited.
- **Hoje's "Aguardando o sinal"** never lists an order with no sinal due.
- **For a store page order,** "Pedido confirmado" replaces "Aguardando o sinal". This is the only case where a store page order doesn't wait (ADR 0033 amended).
- **Orders already open** keep their percent (choice D).

### 10. Permissions

- **New `identity.PermPaymentAccount` (`payment:account`), owner only:**
  - open and refresh the account;
  - the installment setting;
  - automatic anticipation;
  - the Taxa do Encomendo report.
- **Charges:**
  - create and cancel: `order:write`;
  - refund: `order:override`;
  - read: with the order, `order:read`.

  The fee on a charge is in the owner's answers only.

### 11. Data and secrets

- **The account key** is encrypted with AES-256-GCM from Go's standard library, in an adapter named `adapter/secretbox`.
  - The encryption key comes from `PAYMENT_ACCOUNT_KEY` (32 bytes, base64).
  - Each ciphertext carries a key id, for rotation.
  - The account key is decrypted only inside an Asaas call, and never appears in logs, errors, events or the audit log.
  - ADR 0038 needs the same encryption for its Melhor Envio tokens. Whichever milestone lands first builds `adapter/secretbox`, and the other reuses it with its own key.
- **The webhook token** is stored as a SHA-256 hash.
- **The client's CPF** only passes through to Asaas. It is not stored, logged, put in an event or audited.
- **New staff-only tables** (RLS, the five cases plus "the store page scope reads nothing"):
  - `payment_accounts`;
  - `charges` (the Cobranças);
  - `charge_attempts` (each Asaas payment made for a Cobrança, with its Asaas ids, method, installments, amounts, fee and state);
  - `charge_events`, the webhook inbox, whose body is dropped once processed.
- **Columns:**
  - `payments` gains `charge_id` (nullable) and `card_cost_cents` (default 0);
  - `catalog_items` gains `asks_deposit` (default true);
  - `tenant_settings` gains `asks_deposit` (default true).
- **The store page reads its open charge** only through a store function, by tracking token.

### 12. Go-live switch

- **`ASAAS_ENABLED` off (the production default until the user turns it on):**
  - the admin's Pagamento section and every charge route answer `404` to a signed-in caller of an active store; they stay behind authn and the suspended-store check, so no token is still `401` and a suspended store `403`;
  - the store page shows today's PIX key flow;
  - the worker skips the Asaas jobs.
- **The optional sinal** (section 9) doesn't depend on the switch.

### 13. Without a sandbox: the fallbacks the build uses

The sandbox checks of the plan's step 10.0 are deferred (answer 14). Until they run, the code assumes the following, and the adapter keeps each assumption in one place, so a check that comes out differently changes one file:

| Check | Assumed until checked |
| --- | --- |
| 1. CPF | Always asked on the payment step. Asaas needs `cpfCnpj` on the customer to create a charge. |
| 2. Webhooks | Registered on each subaccount with its own key. The worker also re-reads, every 15 minutes, any charge open for over 15 minutes, and the store page's "check" asks for a read-back of its own charge (rate-limited), so a lost webhook only delays a payment. |
| 3. Split | A fixed value (`fixedValue`) on a single charge, and the total across installments (`totalFixedValue`) on an installment charge. On a refund or chargeback, the fee follows what Asaas reports. |
| 4. Return URL | As answer 22. |
| 5. Installments | Both possible shapes are handled: one confirmation for the whole card, or one per installment under an installment id. The order payment is recorded once, when the card is confirmed. |
| 6. Account fees | Read from the account when the endpoint exists, else the configuration table (answer 21). |
| 7. Anticipation | The switch shows only when the account answers the anticipation endpoint. Otherwise Pagamento says "Indisponível no momento". |
| 8. Pix expiry | Taken from Asaas's answer (`expirationDate`). Every Asaas payment is due on the day it is made, in the store's time zone. Without a Pix key on the account, the code lasts until 23:59 that day. The page offers "Gerar outro código" once it expires. A staff Cobrança stays open for 3 days, and its attempts are made on the day the client taps. |
| 9. A CPF or CNPJ already on Asaas | Asaas's refusal is shown with "O Asaas recusou estes dados: {motivo}.", plus a hint to use another e-mail or talk to support. |
| Minimum amount | No online payment below Asaas's minimum (R$ 5,00 until checked). Below it, the store page shows the manual flow, and "Cobrar pelo Asaas" is disabled with the reason. |

**A fake Asaas for development.** `cmd/fakeasaas` is a small in-memory server speaking the subset of Asaas's API that Encomendo uses.
- It runs in the dev compose stack and in Playwright only, never in a production image.
- It has a dev-only "pay" and "refund" page that fires the webhooks, so the whole flow can be checked on the real stack without a sandbox.
- The adapter's contract tests run against it and against fixtures copied from Asaas's documentation.

### 14. Decided while preparing, from Asaas's documentation (2026-12-02)

The documentation review is in `docs/plans/m10-asaas-api-notes.md`.

- **Staff charges on Encomendo's tracking page** (section 2): Asaas's payment links have no split, and its Checkout takes items at a fixed value, so the card cost the client pays can't vary with the installments chosen there. The user had asked for the charge to be sent by WhatsApp, which still holds.
- **Installments:** a card in N installments is one Asaas installment id with N payments, and events come per payment. The worker reads the installment's payments back and records the order payment once, when all of them are confirmed. The fee uses `totalFixedValue`.
- **Refunds:** a refund names the fee to give back (`splitRefunds`), computed by Encomendo as the fee × the amount refunded ÷ the amount paid, rounded half up. Asaas's refund cost is the store's. Partial refunds are allowed on Pix and on a card in full. A card in installments is refunded whole, until the sandbox shows how Asaas spreads a partial refund across installments.
- **Parsing:** Asaas sends money as a decimal JSON number, which is parsed as text into cents, never through a float. Dates come as `2024-06-12 16:45:03`, in Asaas's time zone. Every id is opaque text, including event ids that contain `&`.
- **Webhooks:** deduplicated on the event id, and answered with `200` only. Asaas pauses a webhook's queue after 15 failures, so the worker's re-read (section 13, check 2) also covers a paused queue.
- **Before launch (the user's):**
  - Asaas homologates Encomendo's parent account. Until then a new parent may create at most 10 subaccounts, each issuing at most R$ 2.000, for 60 days.
  - Split is turned on by hand in the parent's Asaas web app (Integrações › Segurança, confirmed by SMS).

### 15. One provider in v1

- `app/charge` talks to Asaas through a `Provider` port, and `adapter/asaas` is a hand-written `net/http` client, with no SDK and no generated code (rule 1).
- A second provider, and letting each store pick one, needs its own ADR.

## Options considered

- **The manual PIX key plus a monthly invoice for the 1%.** No provider is needed. But the fee becomes a debt that stores can leave unpaid, the payment is still recorded by hand, and the user wanted online payment. Rejected.
- **Card numbers on Encomendo's own page.** This needs PCI scope, which a small team can't carry. Rejected by the user.
- **A provider per store, each with its own OAuth** (Mercado Pago, PagBank). Encomendo couldn't set payout speed or take its fee the same way everywhere, and each provider would be a separate integration. Deferred (section 15).
- **A white-label account (Asaas BaaS).** Owners would never see Asaas, but Encomendo would carry the onboarding and support. Rejected by the user for v1.
- **A per-order "sinal due" flag.** It duplicates the 0% term ADR 0030 already allows. Rejected in favour of section 9.

## Consequences

- **Outside the repo, for the user:**
  - Encomendo's Asaas account on its CNPJ, with subaccounts and split through the API enabled;
  - a sandbox key;
  - a legal review of the terms and of any Banco Central exposure;
  - an accountant for the fee's NFS-e;
  - the privacy notice naming Asaas (LGPD).
- **New:** one bounded context, one external adapter, one secret encryption adapter (shared with ADR 0038), one public webhook, worker jobs, one migration and one permission. No new Go dependency.
- **CI never calls Asaas.** Adapter contract tests run against documented answers through `httptest` and the dev fake (section 13). The sandbox checks and a sandbox end to end run later, by hand, with the key the user provides.
- **A payment no longer always has a person behind it.** The history and Atividade read "O sistema", as they do for the system's status moves (ADR 0034).
- **"Parcelamento no cartão" (ADR 0037) turns on** for stores with an approved account, computed by the backend.
- **The design document** gains the milestone 10 screens. The glossary gains the terms below.

## Glossary additions (CLAUDE.md)

| UI (pt-BR) | Code |
| --- | --- |
| Receber pelo Asaas, Conta de recebimento | `charge.Account`: the store's Asaas subaccount, states `awaiting_documents` / `under_review` / `approved` / `rejected`; owner only, `identity.PermPaymentAccount` (`payment:account`) (ADR 0039) |
| Cobrança; Cobrar pelo Asaas | `charge.Charge`: one online request for an amount of an order, paid on Encomendo's page by Pix or card; each Pix code or card try is a `charge.Attempt` (one Asaas payment); never called "pagamento", which is the `order.Payment` a paid attempt produces (ADR 0039) |
| Taxa do Encomendo | `charge.Fee`: 1% of what the client pays, split to Encomendo's wallet, owner only (ADR 0039) |
| Juros do parcelamento: a loja paga / o cliente paga; Acréscimo do cartão | `charge.InstallmentCost` (`store` / `client`); the card cost part of an `order.Payment`, never counted towards the order (ADR 0039) |
| Antecipação automática do cartão | anticipation on `charge.Account`, set on Asaas by the owner (ADR 0039) |
| A devolver, Devolver pelo Asaas, Contestada | a charge paid after its amount stopped fitting the balance; the refund (`order:override`); a chargeback (ADR 0039) |
| Pedir sinal (loja) / Pede sinal (item), Pedido sem sinal | `tenancy` setting `AsksDeposit` / `catalog.Item.AsksDeposit`; an order whose deposit due is zero, released by the system when it reaches awaiting_deposit (ADR 0039) |

### Decided during the build

- **Step 10.1, the store page's access to its charges (migration 0029).** The store page reaches charges only through `SECURITY DEFINER` store functions keyed by the plain tracking token, never through policies:
  - `store_order_charges(token)` reads the order's open or paid Cobranças and their attempts that are not cancelled (QR code, Pix code, expiry, invoice URL, amount, state), never the fee or the author;
  - `store_open_charge(token, id, kind, amount)` makes a store page Cobrança, bounded by what the order still owes;
  - `store_add_charge_attempt(token, charge, …)` records the Asaas payment made for an open, unexpired Cobrança of that order;
  - `store_payment_account()` hands the app the approved account's encrypted key and installment setting, or nothing.

  Why: a policy can't see the token, so a store page policy could only be bounded by the store, and any store page request (anyone on the internet, for any store) would then read every charge of that store. Each function hashes the token itself, as `store_claim_order` does, so knowing an order id is not enough. The payment tables stay off the store page's fence allow-list.
- **Step 10.1, the webhook writes without a tenant scope.** `asaas_webhook_account(ref)` gives the handler the store and its token hash for the constant-time check, and `asaas_webhook_event(ref, token, event id, type, body)` stores the event only when the token's hash matches again. Both run in an empty scope. Why: the alternative was a system scope opened by the API for an unauthenticated request, which would also open the worker's tables to it. The handler never holds a tenant scope.
- **Step 10.1, the worker's tier.** The four tables use `system_or_staff`, not `staff_only`: the worker processes the inbox, reads the key and refreshes accounts in a store's system scope. A store page scope still reads none of them. The system scope may also insert and update a `payments` row, but only one that carries a `charge_attempt_id`, and only with no author.
- **Step 10.1, audit.** `payment_accounts` and `charges` get the audit trigger, `charge_attempts` and `charge_events` don't. `audit_row` now drops `*_ciphertext` columns as it drops `*_hash`, so neither the key nor the token hash reaches the log. An update that changes only `last_refreshed_at`, `version` and `updated_at` (the worker's daily refresh) writes no entry.
- **Releases by the system run in the worker (main session, step 10.1 follow-up).** Every release the system makes runs in `cmd/worker`, in the store's system scope:
  - it records an online payment from a confirmed Asaas attempt, which may release the order and move it on (`moveOnFromDeposit`), and voids or partly refunds it;
  - it releases a store page order placed with no sinal due. The store page only inserts that order at awaiting_deposit, at 0%, with its outbox event, and the worker releases it seconds later.

  The store page scope gets no new write rights for what a release writes, and releases by staff stay as they are. Migration 0029 gives the system scope, for its own store only, the commands that path needs and nothing more:
  - UPDATE on `orders`, `order_lines` and `order_items`. On lines and items, the INSERT side of the repository's upsert passes only for a row already stored with the same order or line (`order_line_stored`, `order_item_stored`). No DELETE: the system never adds, moves or removes a line or an item, and the repository refuses a system save that would.
  - SELECT, INSERT and UPDATE on `order_item_sourcing`. The repository now reads the sourcing in the system scope too, so a system save writes it back as stored.
  - SELECT on `item_costs`, `supplier_items` and `suppliers`, where a store page order's sourcing comes from.
  - On the stock tables: SELECT on `stock_items` and `stock_movements`; on `stock_items`, a lock-only UPDATE policy whose WITH CHECK is false; SELECT, INSERT and UPDATE on `stock_reservations`.
  - INSERT and UPDATE on `payments`, only for a row with a `charge_attempt_id`.

  History gains `released_no_deposit` and `payment_refunded`, both without an author (a CHECK). The entry's online flag and installments live in its `detail` jsonb, so no column is added. `payments` gets no `installments` or `charge_id` column: they are read through `charge_attempt_id`.
- **Step 10.1, after the tenancy security review of 0029.** These changes close what the app alone protected:
  - **Paying stops at once.** A cancelled order shows no Cobrança on the store page. An attempt is refused on a cancelled order, or on a Cobrança that asks more than the order still owes. "Still owes" is one expression, `order_amount_open`.
  - **One open store page Cobrança per order and kind** (a partial unique index). `store_open_charge` returns false when one is open, and the app reuses it.
  - **The sinal is held at commit.** A store page order's percent is checked by deferred constraint triggers on `orders` and `order_items` (`store_order_deposit_check`, mirroring `order.DepositPercentFor`). An item that names no catalog item of the store counts as asking.
  - **Staff never write an online payment.** Their payment policies require `charge_attempt_id IS NULL`. A trigger holds an online payment's attempt to a Cobrança of the same order.
  - **The key leaves only for an order that owes.** `store_payment_account()` became `store_payment_settings()` (installment cost and approved) and `store_payment_key(token)`. The key comes out only for a non-cancelled order of the store that still owes money.
  - **The webhook functions have their own role.** They belong to the `NOLOGIN` role `encomendo_webhook_fn`, which reads an account's reference and token hash only. It is created outside migrations, as `encomendo_store_fn` is. `encomendo_store_fn` no longer reads either column.
  - **The system's line and item updates are pinned** to the stored order and line.
  - **An oversized webhook body** is a 22023.
- **Step 10.5a, the order side of the system's writes.** `app/order.System` holds the writes the worker makes as the system: `DueFor`, `RecordOnlinePayment`, `RefundOnlinePayment` and `ReleaseWithoutDeposit`.
  - **Who may call them.** As in `app/relay`, the caller puts the store's system principal in ctx (`authz.WithPrincipal`, which sets the system scope). Each method calls `authz.RequireSystem` and refuses a tenant other than the principal's. It runs in `TxManager.WithinTx`, which opens a transaction in that scope or joins the caller's. The charge worker calls them inside its own transaction, so an attempt's state and the order's payment or refund commit together, and a redelivered event finds both.
  - **Why a grant.** These writes run the staff path: the store page order's sourcing from the catalog (with its supplier names), the capacity plan, and the stock asked and held. The ports on that path authorize their callers with `authz.Require`, which refused every system principal. `authz.GrantSystem` lets `Require` pass a system principal only for the permissions it names (`order:read`, `order:write`, `catalog:read`), in the principal's own store's system scope, and only within the context the System builds. The staff use cases are never reached with it and still refuse the system principal. The other options were system copies of each port, in three contexts and their adapters, which would duplicate the path the release must share with staff.
  - **The stock repository** answers the store's own system scope on the hold path only: the stock item lookup, the levels, the lock, and the reservations. This is what 0029's policies open. Every other method still refuses that scope.
  - **Redeliveries.** A payment is recorded once per attempt: an attempt the order already has a payment for answers that payment. A refund of a payment already void answers `true`. A release of an order already released, closed, or that asks for a sinal again does nothing. A partial refund has no id of its own, so its idempotency rests on the caller's transaction.
  - **The switches as input.** The settings and item inputs take "Pedir sinal" and "Pede sinal" as pointers. A nil pointer keeps the stored switch, so a client that doesn't send one never stops a store or an item asking for a sinal.
- **Step 10.5b, how the charge use cases are built (`app/charge`).**
  - **No Asaas call inside a database transaction.** A use case reads in one transaction, calls Asaas with none open, and writes in another, and every step is safe to repeat (a replayed event, a retried tap). The account key is opened from the vault right before the call and let go.
  - **The sealed key is bound to its store.** `KeyVault.Seal` and `Open` take a bind, the tenant id bytes followed by the payment account id bytes (`AccountBind`). It is authenticated by GCM with the key id, so a ciphertext copied into another store's row fails to open. Milestone 9 binds its Melhor Envio tokens to its own owner. The webhook reference and token are 256 random bits each (the `SecretGenerator`, `crypto/rand`), written in URL-safe base64.
  - **Terms are an int in the domain and a date in the database.** `TermsVersion = 1` is `docs/legal/termos-pagamento-asaas.md`, "Versão: 2026-12-02"; `TermsLabel` and `TermsVersionOf` translate both ways, and a new text of the terms adds a row to that table.
  - **A key Asaas stops accepting marks the account rejected,** with the reason "O Asaas deixou de aceitar a chave de acesso da conta." The account then can't charge. Nothing retries the key at once, but the worker's daily round reads every account again with its key, so a key Asaas accepts again brings the account back to the state Asaas gives; a key Asaas really disabled stays rejected until support fixes it. The owner's calls and the worker's reads mark it when Asaas refuses the key in that call. A store page call can't write the account, so it publishes `charge.key_rejected`, and the worker reads the account back from Asaas (`RefreshStore`), which marks it only if Asaas refuses the key again: one 403 on a store page call is no proof the key is gone (security review of step 10.11).
  - **The store page never records a payment.** "Verificar" (`Check`) reads the client's own pending attempts back (at most 3, each through a limiter) and, when Asaas says one was paid, publishes `charge.payment_seen`. The worker turns that event into `ApplyPayment`, the one path the webhook uses too, so recording is written once.
  - **`ApplyPayment` is the one place a payment changes the order.** It reads the payment and its installment from Asaas, checks the reference and the total against the attempt, and moves the attempt: records the payment (`OrderPayments.RecordOnlinePayment` in a nested transaction, so a refusal leaves nothing half written), flags "A devolver" on `order.ErrPaymentExceedsDue`, a closed order or a second paid attempt, applies a refund by what Asaas reports beyond what the attempt already counts (the fee follows `charge.FeeRefund`), and handles a chargeback. A payment that is no attempt of the store is ignored. A card in installments waits until every payment of its installment is paid.
  - **A refund asked is only a request.** `Refund` calls Asaas (with the fee named as the split refund for a Pix or a card in full; an installment card goes back whole and Asaas gives the fee back with it) and publishes `charge.refund_requested`. The order payment changes when Asaas confirms, through `ApplyPayment`. Its default amount is everything the payment still holds; the order screen fills "Valor a devolver" itself, because `OrderDue` has no field for it.
  - **The reports count the month an attempt was made,** in the store's zone, for the attempts whose money Asaas accepted (confirmed, received, partly or wholly refunded, contested, "A devolver"). "Recebido pela loja" is what the clients paid, card cost included, less the Taxa do Encomendo.
  - **The store page reaches charges through the store functions only.** `store_payment_settings()` and `store_payment_key(token)` (the amended migration) replace `store_payment_account()`; `store_open_charge` leaves an open store page charge of the same kind as it is, and the app reads it back; the store functions' refusals (22023) run inside a savepoint so they don't abort the use case's transaction.
- **Step 10.6, the webhook and the worker.**
  - **The webhook stores every event it is sent, even a type nobody acts on.** The handler checks the reference's shape (no database for a malformed one), the token (one `asaas_webhook_account` lookup and a constant-time comparison against the stored hash, or a stand-in when the reference names no store, so both refusals cost the same), parses only the event's id and type, and stores the body through `asaas_webhook_event`. It answers with no body: `200` stored or duplicate, `401` refused, `400` no event (or a body Postgres can't keep as jsonb), `413` over 64 KB, `429` past a limit. The worker closes an event it has nothing to do for (`WebhookOther`), so an unknown type costs a row until processed and never a retry. Which events ask for work is the adapter's (`asaas.ParseWebhook` sets `WebhookKind`), so the worker never branches on Asaas's names.
  - **Two rate limits, high on purpose, and never one a genuine delivery can be made to meet:** `asaas-webhook` per IP, 3000 a minute, counted on every request before the body is read, and `asaas-webhook-ref` per account reference (a pseudonym in Redis), 600 a minute, counted **only on refusals** (a wrong token or an unknown reference), so whoever learns a reference cannot make Asaas's own deliveries fail (security review, M1). Every store's events come from Asaas's few addresses, and Asaas pauses a queue after 15 failed deliveries, a `429` included. The route sits outside authn, the store page's middleware and the API's per-IP ceiling, behind a deadline only, so Asaas's addresses never collect other routes' refusals (L5). The problem's `instance` never repeats the reference.
  - **The inbox retries with backoff and gives up.** `charge_events` gains `next_attempt_at` and `failed_at` (0029 amended in place). Asaas unavailable counts no try: the event waits 2 minutes and the rest of the store's batch is left for later, for up to 7 days from the event's arrival, after which an outage counts like any failure (security review, M2). Another failure a retry may cure waits 1 minute, doubling to 1 hour; a permanent one (the payment is not its attempt's, Asaas refuses the key or the request, no account, an unreadable body) or the tenth failure closes the event as failed, its body dropped and only the failure's kind kept, never the error's text. The read-back of lost webhooks still settles a pending attempt whose event was given up on. `app/charge.InboxProcessor` holds this; the worker only loops.
  - **The worker's store lists.** `encomendo_platform` reads `charge_events` (`tenant_id`, `processed_at`, `failed_at`, `next_attempt_at`) and `payment_accounts` (`tenant_id`, `state`), each through a `platform_list` policy, as 0019 and 0023 do: never a type, a body, a key, a reference, a token hash or an Asaas id.
  - **The schedule.** The Asaas jobs run on a loop of their own, beside the stores' loop (daily check and outbox relay), each round with a deadline, so an outage never holds up a release or a staff email (M2). The inbox runs every `OUTBOX_INTERVAL`. Every 15 minutes, for each approved account: the attempts pending for over 15 minutes are read back (`Unsettled`, then `ApplyPayment`, 50 a store), and the staff Cobranças past their 3 days are closed (`ExpireCharges`, a new `ForSystem` use case: their pending attempts are cancelled at Asaas first, and a Cobrança Asaas says was paid meanwhile is left to `ApplyPayment`). Once a day every account is refreshed, so each key is used, and for each approved account the payments that still hold money (confirmed, received, partly refunded, contested, "A devolver") made in the last 60 days, 200 charges a store, newest first, are read back, so a refund or a chargeback whose webhook was lost or sat in a paused queue is still applied (`ForSystem.Holding`, M2). A payment is matched to its attempt only when its `externalReference` names that attempt; every payment Encomendo makes sets one (L2). `audit_row` also drops `account_ref` (L3). Only `app/order` may call `authz.GrantSystem`, which a test pins (L1). The worker logs a failure by its kind, never its text (L4).
  - **The outbox's consumers.** `charge.payment_seen` → `ApplyPayment`; `charge.key_rejected` → `RefreshStore` (amended in step 10.11, above); `order.amount_due_changed` and `order.cancelled` → `CancelOpenCharges`, only with `ASAAS_ENABLED` on. `order.placed_without_deposit` → `apporder.System.ReleaseWithoutDeposit` always, since the optional sinal needs no Asaas (section 12).
- **Step 10.7, the endpoints.**
  - **Routes and the switch.** The admin's `/api/v1/admin/payments/*`, the order's `/api/v1/admin/orders/{orderId}/charges*` and the store page's `/api/v1/store/track/{token}/payment*` are registered only when `ASAAS_ENABLED` is on: `Handlers.Payments` and `Handlers.StorePayments` are nil otherwise, `cmd/api` builds neither the Asaas client nor the charge service, and every one of those paths answers `404`. The store page then keeps the PIX key flow and everything else about it.
  - **The payment block lives under the tracking token,** next to the tracking page, not under a `/p/` path of its own: `/p/{token}` is the web page's route, and the API routes of the store page are all `/api/v1/store/...`. Reading the block and the check work for a suspended store, like tracking; opening a Pix code or a card payment does not. The three writes check their origin as a client write does.
  - **No `Idempotency-Key` on the store page.** The page has no way to keep one across a reload, and tapping again already reuses the open Pix code or card payment of the same amount (section 2), so the key would add nothing. Staff create and refund keep it, as the rest of the admin does.
  - **"Acréscimo do cartão" is `cardSurcharge` in the API.** The client answers of the store page may name no field with "cost" (the visibility test of step 7.13), and the client does pay this one, so the JSON says surcharge; the code keeps `CardCost`.
  - **What an order owes is read in the scope of the call.** A transaction keeps the scope it opened with, and a store page scope reads no order table. `inproc.ChargeOrders.DueFor` therefore asks `app/order.System` in the worker's system scope, `Service.Get` for staff, and the new `Storefront.DueFor` (the client read model, by id) for the store page. The worker's writes go through `System`.
  - **Rate limits (ADR 0021 amended).** `store-payment` (a Pix code or card payment, 20 per 10 minutes per IP), `store-payment-read` (the block and the check, 300 per 10 minutes) and `store-charge-check` (one read-back of one attempt at Asaas, 10 a minute per attempt, counted in the use case and failing closed).
  - **The manual PIX key is hidden by a port.** `app/storefront` asks `OnlinePayments.Approved` (`inproc.StorefrontPayments`, over `store_payment_settings()`) before it reads the key for "Pedido feito" and the tracking page, and never reads it for an approved store. Minhas encomendas (the client area) still showed the key of an approved store: a client account scope cannot call a store page function, and an order of the client area has no tracking token to pay by. Step 10.10 settles it, below.
  - **Hoje.** "A devolver" and "Contestada" are `GET /api/v1/admin/payments/attention` (`order:write`), a use case of `app/charge`: the order context cannot call it, and the web joins it with Hoje.
  - **A no-sinal order awaits nothing.** The client views no longer say "Aguardando o sinal" for an order whose deposit percent is 0, even in the moments before the worker releases it, so the page says "Pedido confirmado!" at once.
- **Step 10.10, Financeiro, Atividade, the email, Minhas encomendas and the price display.**
  - **Financeiro.** "Recebido no período" counts each payment's amount less what was refunded (a voided one is left out), so a partly refunded Pix counts what it still holds. `byMethod` entries gain `online` (true for a payment with a charge attempt), and the list puts the hand-recorded forms before the online ones, so the screen can write "Pix (Asaas)" and "Cartão (Asaas)" apart. `received.cardSurcharge` ("Acréscimo do cartão") is the sum of the card cost of the payments not voided, outside every total: it is not revenue towards any order. The name is `cardSurcharge`, as in the store page answers; the report is the owner's, as the rest of Financeiro.
  - **Atividade.** The catalogue already held `payment_accounts` and `charges` (0029). What is new is that a payment made through Asaas is named "Pagamento de R$ 300,00 (Pix, Asaas)", from the row's attempt id, which is never shown. A refund request writes no row (the order payment changes only when Asaas confirms), so Atividade shows it as the payment's "Devolvido" change by "O sistema"; the request itself is in Histórico. "Juros do parcelamento" and "Acréscimo do cartão" stay flagged for the owner.
  - **The PIX key below the minimum.** `app/storefront` reads the key and the account state together, and hides the key only for an approved store whose amount reaches `charge.MinOnlineCents`: after an order (the sinal, or the whole order when none is due) and on the tracking page (the sinal still due). Below the minimum the key stays, as section 13 says. A store page order with no sinal due carries no key, since there is nothing for it to pay.
  - **The email "Pedido feito"** learns it through the same path: `ConfirmationFacts` gains `PayOnline` (the line "Pague o sinal pelo link do pedido: {link}" in place of the key, the link being the order's tracking page, where the payment block is) and `NoDepositDue` ("Seu pedido está confirmado.", no sinal line, no key, "Pronto até {data}.").
  - **Minhas encomendas stays read-only.** A route of its own for paying would need client-scope store functions keyed by account and order, plus the Pix and card writes, which is more surface in the scope that crosses stores. `client_orders` (0029) gains `store_pays_online`, whether the order's store has an approved account, read through `store_takes_online(tenant)`, a `SECURITY DEFINER` function owned by a third `NOLOGIN` role, `encomendo_online_fn` (created outside migrations like `encomendo_store_fn` and `encomendo_webhook_fn`: `deploy/postgres/init.sql`, `init-prod.sh`, `deploy/README.md`). That role reads an account's `tenant_id` and `state` only, through one policy for a client account's scope and the store page's own store, so no policy opens an account's row (its sealed key included) to `encomendo_store_fn`, which holds the key's column grant for the store page functions (security review of 10.10, M1). The fact is public (the store page shows the Asaas Pix or not), so the function takes any tenant. `encomendo_app` holds EXECUTE on it because a view's functions are checked against whoever reads the view. The answer (`StoreTracking`) gains `payViaLink`: true when the store takes online payment and what is due (the sinal, else the balance) reaches the minimum. Then the key is left out and the page says "Pague pelo link do pedido que a loja enviou." The staff's Cobrança link is the tracking link, which the store sent by WhatsApp.
  - **Price display.** `app/storefront` adds the card line to each item and kit with a price, after the catalog's cache like the "Consultar produto" link, from `store_payment_settings()` (one read of the store's own account row). It is computed on every read and cached nowhere, so nothing needs invalidating when the account or "Juros do parcelamento" changes. `charge.OfferCard` gives it: `count` is `charge.MaxInstallmentsFor(price)` (up to 12, an installment never under `charge.MinInstallmentCents`, R$ 5,00 until the sandbox checks it), and a price that doesn't split in two has none. When the store pays, the line has the installment ("ou 12x de R$ 83,33 sem juros"); when the client pays it has the count only ("ou até 12x no cartão"), because the value needs the store's rates, which the page never shows. A failed read of the settings gives no line and never fails the catalog. The checkout lines (`PaymentOptions`) use the same `MaxInstallmentsFor`, so the page never promises a count the checkout doesn't offer. The admin's preview (`GET /admin/portal/preview`) carries no card line: its staff scope can't read the store page's settings.
- **Step 10.10, what the admin screens asked of the contract.**
  - **"Enviar pelo WhatsApp" of a Cobrança is its own route**, `POST /admin/orders/{orderId}/charges/{chargeId}/tracking-link` (`sendChargeLink`), not an option of `sendTrackingLink`: it exists only with `ASAAS_ENABLED` on, and a Cobrança that is not open or not the order's is refused by it. The handler reads the Cobrança's own kind and amount from `app/charge` (`ChargeToSend`, `order:write`) and gives them to `app/order` (`SendChargeLink`), which rotates the tracking link as `sendTrackingLink` does and builds the message (`order.ChargeMessage`). The client of the API never sends an amount, so the text can't say a value the Cobrança doesn't hold. The Cobrança stays payable on the new link, since the store page finds it by the order's current token.
  - **What was done to a Cobrança is on the charges list, not in Histórico.** Making one, cancelling one and asking for a refund are not changes of the order, so `listOrderCharges` carries them as `events` of each Cobrança (`created` by a staff member, `cancelled` by a staff member or by the system when the order changed, `refund_requested` with its amount), written to a new append-only table, `charge_log` (0029, `system_or_staff`, no update). Names come from the team (`Actors`). The order's Histórico keeps only what changes the order: `payment` and `payment_voided` with `online` and `installments`, and the new kinds `payment_refunded` and `released_no_deposit`, which were already stored.
  - **The order screen's gate.** `OrderChargeList` carries `approved` and `minimum` (`app/charge.Status`, `order:read`, nothing else about the account), and `Storefront` (the page builder's settings, every answer) carries `onlinePaymentApproved` through the same use case, so Página da loja can say "Com a conta do Asaas aprovada, a página da loja mostra o Pix do Asaas e não esta chave." Both read false when payments are off or the status can't be read.
  - **A refund's ceiling is served.** Each attempt carries `refundable`, what `amountCents` of a refund may be now (what it counts less what was refunded, zero while it holds no money), and `refundWholeOnly` for a card in installments. It is the number the use case itself checks, so the dialog's "Até R$ {máximo}" and the server's refusal never differ. It does not include the card surcharge: the surcharge goes back with a whole refund by Asaas, and is not a part a partial refund names.
  - **Hoje names the customer** (`customerName` on `listPaymentAttention`, read with the order in the staff's scope).
  - **Anticipation's cost** is what `GET /myAccount/fees` reports (`anticipation.creditCard`: a monthly percent for a card in 1x and one for installments), kept with the account's own fees and cached with them. `PaymentAccount.anticipationCost` is null when the account's fees don't say, which is also the case of the configured table.

- **Step 10.11, the end to end on the real stack.**
  - **The store page's events (0029 amended in place).** 0021's `store_order_created` let the store page scope publish `order.created` only, so the three events milestone 10 publishes from that scope were refused, and a store page order with no sinal failed with a 500. 0029 replaces it with `store_own_events`: in a store page scope, `order.created` as before, `order.placed_without_deposit` for the new order this transaction inserted (`store_order_is_new`), `charge.payment_seen` for an attempt of the store with that Cobrança and Asaas payment id (`store_attempt_is`), `charge.key_rejected` for the store's own account (`store_account_is`), and nothing else. The two helpers are `SECURITY DEFINER`, owned by `encomendo_store_fn`, which reads those columns of its own store only. A database that already ran 0029 needs it run again (down to 0028, then up), or a new volume.
  - **The fake's invoice pages are https.** `charge_attempts.invoice_url` takes `https://` only, as Asaas's are, so the fake's `http://` invoice URLs made every card payment against it fail. `cmd/fakeasaas` also serves over TLS (`FAKEASAAS_TLS_ADDR`), with a certificate it makes at start, and its public URL names that address; the schema stays strict.
  - **The fake Asaas in the e2e stack.** `deploy/docker-compose.yml` has the `fakeasaas` service under the compose profile `payments`, and the api and worker take the `ASAAS_*` settings from it, off unless `ASAAS_ENABLED=true` (`deploy/README.md`). `docker-compose.prod.yml` has none of it.

## Amended by ADR 0042 (2026-12-04)

Section 11 and answer 7 change: the order now keeps the client's CPF or CNPJ, sealed (ADR 0042). The payment step offers "Usar o CPF/CNPJ informado no pedido", checked by default, which sends the order's copy to Asaas (`useOrderDocument`). A CPF typed on the payment step instead still only passes through to Asaas and is never kept.
