# ADR 0046: Pagar ao fazer o pedido

Status: Accepted (2026-12-05).
- Both tables of answers are the user's (2026-12-05) and bind the design.
- Everything under "Claude's choices" is Claude's proposal, **to confirm with the user** before the build.

Amends:
- ADR 0033: "store page orders always wait for the sinal", and the staff e-mail sent when a store page order is placed. Every store page order now has a minimum of R$ 5,00 (answer 6).
- ADR 0039:
  - Section 9: an order with no sinal due is no longer always released at once. Under this option it waits for its payment.
  - Section 7, "a cancelled order is never refunded automatically": not when the system cancelled an unpaid checkout order. A payment that arrives after that cancel is refunded by the system (answer 7).
- ADR 0043 phase 4: the `Purchase` event of an order paid at checkout is sent when it is paid, not when it is placed.

## Context

Today a store page order is placed before anything is paid (ADR 0033, ADR 0039):

- **With a sinal due**, the order waits in phase `awaiting_deposit`. The client may pay the sinal online, or by the manual PIX key, or not at all. Staff see it on Hoje ("Pedido da loja, aguardando o sinal") and chase it.
- **With no sinal due** ("Pedir sinal" off, or no item "Pede sinal"), the system releases the order at once. Purchases, stock reservations and production start before the client has paid anything. The page offers "Pagar o pedido agora" next to "Pagar depois, direto com a loja".

Stores that sell without a sinal asked for a third way: the client pays when they close the cart, and an order nobody paid costs the store nothing.

## Decision

### The user's answers (2026-12-05)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Amount | With the store's sinal **off**, the client pays the **total** (items + frete) at checkout. With the sinal **on** and this option on, the client pays the **sinal** at checkout; the balance stays for later, as today |
| 2 | Means | **Online through Asaas only** (Pix or card on Encomendo's page, confirmed automatically). The option can be turned on only while the store's Conta de recebimento is **approved**; otherwise it is unavailable, with the reason. Payments to the manual PIX key can't be enforced, so they don't count |
| 3 | Unpaid | The order is created as **"Aguardando pagamento"** and enters no flow: nothing is bought, reserved or produced, and staff have no work. **The system cancels it after 24 hours** if it is not paid. Until then the client can pay through the order's link |
| 4 | Default | When the store turns its sinal **off**, this option comes **on** (the store may turn it off). Stores already without a sinal are **not changed** automatically; they see a **suggestion** to turn it on |

### The user's answers to Claude's first proposal (2026-12-05)

| # | Question | Answer |
| --- | --- | --- |
| 5 | Name | **"Pagar ao fazer o pedido"**, code `PaysAtCheckout`. Confirmed |
| 6 | Minimum | "O pedido mínimo para o Encomendo é 5 reais." **Every store page order** has a minimum of **R$ 5,00**, whether the option is on or not. Finalizar refuses a cart below it: "O pedido mínimo é R$ 5,00.", and the quote tells the page. Staff orders (Novo pedido) are not affected |
| 7 | A payment after the 24-hour cancel | **Refunded automatically through Asaas**, with no decision by the owner |
| 8 | Pedidos | Unpaid orders are **hidden by default**, with their own filter **"Aguardando pagamento"**. Confirmed |

### Claude's choices (to confirm with the user)

| # | Question | Choice | Why |
| --- | --- | --- | --- |
| A | Code names | On the order: `order.Checkout` (state `awaiting` / `paid` / `released` / `expired`, and `ExpiresAt`), amount `Order.CheckoutDue()`. Situation word **"Aguardando pagamento"**. Owner's override **"Liberar sem o pagamento"** | "Checkout" is the store page's own moment, and the term does not clash with `charge.Charge` (the Cobrança) or `order.Payment` |
| B | How "Aguardando pagamento" exists without a status label (rule 9) | The order sits in phase `awaiting_deposit`, at the first status of that phase, as every store page order does. "Aguardando pagamento" is **not a status**. It is a fixed word for a situation, read from `order.Checkout`, and shown **in place of** the status word while the order awaits its payment, as "Cancelado" is shown for the implicit cancelled phase | No workflow, preset or status changes. Code branches on `Order.AwaitsCheckout()` (a term of the order) and on the phase, never on a status key or label |
| C | Which orders | **Store page orders only.** Staff orders (Novo pedido) keep today's flow. Staff can still send a Cobrança by WhatsApp | The user asked about the client closing the cart. Staff talk to the client and choose for each order |
| D | How the amount is decided | By **the order's** deposit due, not the store switch. A sinal due: the sinal. No sinal due (store switch off, or no item "Pede sinal"): the total, frete included. Kits follow ADR 0039 choice B | One rule, the same one the quote already applies (`DepositPercentFor`). A store that asks for a sinal but sells an item that doesn't is answer 1's "no sinal" case for that order |
| E | What the minimum of answer 6 measures | **The items' total**: the lines as priced, frete left out. The store page has no discount | The frete is not a sale, and it changes with the address. A cart's minimum should not appear or disappear with the CEP |
| F | A sinal below Asaas's online minimum (R$ 5,00 until checked), with the option on | The checkout amount is **raised to R$ 5,00, capped at the order's total**. It is paid as one `deposit` payment; what goes beyond the sinal counts towards the balance, and the rest stays as balance. With answer 6 the total is never below R$ 5,00, so every checkout amount can be paid online | The client can always pay, and the store gets slightly more up front. The domain already lets a payment go above the sinal while it stays within the balance (`payment_exceeds_due` is checked against the balance) |
| G | Who cancels after 24 hours | The system, in `cmd/worker`, within 15 minutes of the deadline. It first cancels the client's open Pix codes and card payments at Asaas. A payment Asaas says is paid, or is still analysing, holds the order until it settles | The last minute stays payable, and a payment in flight is not cancelled under the client |
| H | How the automatic refund of answer 7 runs | The worker refunds the whole paid attempt through ADR 0039's refund path, and the Taxa do Encomendo goes back in full with it. No order payment is recorded on the cancelled order. If Asaas refuses the refund for good, it falls back to "A devolver" for the owner. Detail in section 4 | It reuses the one refund path ADR 0039 built, and a refund that can't go through never vanishes |
| I | Staff | The order is out of Hoje, Compras, Produção, Estoque and the capacity plan. The staff e-mail "Novo pedido da loja" goes out **when the order is paid** | "No staff work" (answer 3) |
| J | Staff actions on an unpaid order | Only "Cancelar pedido" (`order:manage`), "Liberar sem o pagamento" (`order:override`, owner) and "Enviar link". Everything else answers `409 awaiting_checkout_payment` | Nothing is worked on before the payment. The owner keeps the override for a client who paid in person |
| K | Where the switch lives | Configurações › Prazos e sinal, under "Pedir sinal", with `settings:write` (owner), like "Pedir sinal" | The two switches decide the amount together, so they sit together |
| L | The suggestion | The stored setting is three-valued: null (never chosen), on, off. The suggestion shows only while it is null, the store asks for no sinal and the option is available. "Agora não" stores off, which ends the suggestion | A store that turned it off on purpose is never asked again, with no extra column |

### 1. The setting

- **`tenant_settings.pays_at_checkout`**, a nullable boolean. Null means the store never chose; every existing store starts null (answer 4: nothing changes automatically).
- **Active** only while the store's Conta de recebimento is `approved` and `ASAAS_ENABLED` is on. Otherwise the stored value is kept but no order takes it, and the screen says why. An account that leaves `approved` pauses the option without changing what is stored.
- **Turning it on** without an approved account is `409 account_not_approved` ("A conta no Asaas ainda não foi aprovada.").
- **The default (answer 4):** an update that turns "Pedir sinal" from on to off and leaves `paysAtCheckout` out stores it on, if the option is available. The web form does the same visibly: switching "Pedir sinal" off turns "Pagar ao fazer o pedido" on in the form, and the owner may turn it off before saving. If the option is not available, the stored value stays as it was, so the suggestion appears once the account is approved.
- **Leaving it out of an update** keeps the stored value, as with `asksDeposit`.
- **Turning it off or on** changes new orders only. An order placed under the option keeps its term (ADR 0039 choice D).

### 2. The minimum order (answer 6)

- **Every store page order:** its items' total (choice E) must be at least **R$ 5,00** (`order.MinStoreOrderCents`), whether or not the option is on.
- **The quote** answers `minimum` and `belowMinimum`. "O seu pedido" and Finalizar show "O pedido mínimo é R$ 5,00.", and "Continuar" and "Fazer pedido" are off while the cart is below it.
- **"Fazer pedido"** below it is `400 below_minimum` (the code of ADR 0039, here for a cart) with the quote, and nothing is saved. The server decides, whatever the page showed.
- **Staff orders** (Novo pedido, Alterar pedido) have no minimum.
- **The value** is one constant, the same as Asaas's online minimum until the sandbox checks it (ADR 0039 section 13). Changing either is a deploy.

### 3. The order's term (`order.Checkout`)

- A store page order placed while the option is active gets `order.Checkout{State: awaiting, ExpiresAt: placed + 24 h}`. Every other order has none.
- **`Order.CheckoutDue()`:**
  - With a sinal due, it is the larger of `DepositDue()` (frete outside, as ADR 0038 set) and the online minimum, never above `Total()` (choice F).
  - Otherwise it is `Total()`, frete included (answer 1). "Frete a combinar" adds nothing: the frete agreed later is part of the balance.
- **`PaymentKind`** of the checkout Cobrança: `deposit` for a sinal, `balance` for a total. The Cobrança is the store page's own (ADR 0039 section 2), made on demand when the client taps "Pagar com Pix" or "Pagar com cartão".
- **States:**
  - `awaiting`: placed, not paid.
  - `paid`: the payment covering `CheckoutDue` was recorded (only ever by the system, from Asaas).
  - `released`: the owner chose "Liberar sem o pagamento".
  - `expired`: the system cancelled it after 24 hours.

  The state is a term on the order, not a status, and moves only forward.
- **The phase guard (`transitions.go`):** to leave `awaiting_deposit`, an order whose checkout is `awaiting` needs it `paid` or `released`. For a sinal, this is the existing guard. For a total, it is new: a deposit due of zero no longer passes it alone.
- **No release at placement.** The store page does not publish `order.placed_without_deposit` for such an order, even with no sinal due. The payment releases it. `apporder.System.RecordOnlinePayment` releases an awaiting-checkout order once its payments cover `CheckoutDue`, sets the release date to that day and moves it on (`moveOnFromDeposit`), as a sinal does today. The history reads as for any online payment: "O sistema registrou o pagamento de R$ {valor} (Pix, Asaas)", then the system's move.
- **Nothing starts before the payment:**
  - no purchase line, even with "Liberar compras antes do sinal" on;
  - no stock reservation;
  - no production job, and no place in "Na fila" or the capacity plan;
  - no Hoje entry or count.

  Each read model that lists work leaves out `Order.AwaitsCheckout()`.
- **Database (for the migration owner):**
  - `orders.checkout_state` (null, or one of the four states, with a CHECK);
  - `orders.checkout_expires_at` (both or neither, store page orders only, `expires_at` written once);
  - a partial index on (`checkout_expires_at`) where the state is `awaiting`, for the worker.

  The store page's insert is held at commit like the sinal (ADR 0039, `store_order_deposit_check`). A deferred check holds that a store page order is placed `awaiting` exactly when the store's setting is on and its account approved (`store_takes_online`), and that its items' total reaches the minimum. The system scope already updates `orders` (0029). No new table, no new policy.

### 4. The 24-hour cancel and a payment after it

- **Who:** `charge.ForSystem.ExpireCheckouts`, in the Asaas loop of `cmd/worker` (every 15 minutes). For each order of an approved account whose checkout is `awaiting` and past `checkout_expires_at`:
  1. Cancel the order's open checkout attempts at Asaas, as `ExpireCharges` does for staff Cobranças.
  2. If Asaas says one was paid, leave the order to `ApplyPayment`, which records it and releases the order. If Asaas is still analysing a card, try again next round.
  3. Otherwise call `apporder.System.ExpireCheckout`, which cancels the order as the system.

  With `ASAAS_ENABLED` off, or an account no longer approved, the stores' loop calls `ExpireCheckout` directly: no attempt can be paid then.
- **The cancel:**
  - The phase is `cancelled`, and the reason is the fixed sentence **"Não foi pago em 24 horas."**
  - The history entry is `cancelled` with no `by`: "O sistema cancelou o pedido: não foi pago em 24 horas."
  - Nothing was bought, reserved or produced, so nothing is released or flagged.
  - The order's number stays used. No message goes to the client or the team.
- **The client's Pix code** never says it lasts past the order. `StorePix.expiresAt` is the earlier of Asaas's expiry and the order's deadline.
- **A payment after the cancel (answer 7, choice H):** a race with Asaas, such as a Pix paid in the seconds the cancel ran. `ApplyPayment` finds a paid attempt of an order whose checkout is `expired`:
  1. **No order payment is recorded.** The order stays cancelled and never reopens.
  2. **The worker asks Asaas to refund the whole attempt.** This is ADR 0039's refund path (`Refund`), run by the system:
     - The fee is named as the split refund for a Pix or a card in full, so the Taxa do Encomendo goes back in full, by ADR 0039's rule (fee × refunded ÷ paid).
     - An installment card goes back whole, and Asaas returns the fee with it.
     - Asaas's refund cost is the store's, as for every refund (ADR 0039 section 14).
     - The Cobrança's log gets `refund_requested` with no author, and the attempt waits for Asaas.
  3. **When Asaas confirms**, `ApplyPayment` marks the attempt refunded. The order's history gets `payment_refunded` with no author and `checkout: true`: "O sistema devolveu o pagamento de R$ {valor} (Pix, Asaas), feito depois do cancelamento." The client's page says "Pagamento devolvido."
  4. **If Asaas refuses for good** (a permanent failure, or the inbox's tenth try), the attempt falls back to ADR 0039's "A devolver". Hoje shows it to the owner, "Pago depois do cancelamento: a devolução automática falhou. Devolva pelo Asaas.", and the client's page says the store will give it back. Asaas being down is no refusal: the event waits and retries (ADR 0039 step 10.6).

  The refund is safe to repeat. A redelivered event finds the attempt already refunding or refunded and does nothing, and only the attempt's own money is refunded, never more.
- **A suspended store** can't take a payment (ADR 0039, step 10.7), so its unpaid orders expire.

### 5. Staff

- **Pedidos (answer 8):** the default `scope=active` leaves out orders awaiting their payment. The filter "Aguardando pagamento" (`scope=awaiting_payment`) lists them, and `scope=all` includes them. Their row shows "Aguardando pagamento" in place of the status badge, with a clock icon and the neutral colour.
- **Pedido (the order screen):**
  - The banner "Aguardando pagamento do cliente. O pedido entra na fila quando for pago, e é cancelado sozinho em {dia}, {hora}."
  - Actions: "Cancelar pedido", "Liberar sem o pagamento" (owner), and "Enviar link" (a new tracking link; the checkout Cobrança stays payable on it). No moves, no "Alterar pedido", no "Registrar pagamento", no "Cobrar pelo Asaas".
  - An expired order with a late payment shows its refund: "Pagamento feito depois do cancelamento: devolvendo pelo Asaas", then "devolvido", or "A devolver" when the fallback ran.
- **Hoje:**
  - nothing for an unpaid order, and "Aguardando sinal" does not count it;
  - a late payment shows only when its automatic refund failed;
  - once paid, the order is like any released store page order.
- **Staff e-mail** (ADR 0034, "Avisos por e-mail"): sent when the checkout payment is recorded, not at placement. An expired order sends none.
- **Permissions:** no new permission.
  - The setting: `settings:write` (owner).
  - "Liberar sem o pagamento": `order:override` (owner), the existing release route.
  - Cancelling: `order:manage`.
  - Reading: `order:read`.
  - The automatic refund is the system's and needs none.

### 6. The store page

- **The quote** carries:
  - the minimum (section 2);
  - whether the order would be paid at checkout, and how much (`StoreQuote.checkout`).

  "O seu pedido" and Finalizar say so before "Fazer pedido". `StoreOrderRequest.expected.checkout` carries what the client saw; a change is `409 store_quote_changed`, as for the total and the date.
- **"Fazer pedido e pagar"** places the order. The answer carries `checkout` (kind, amount, deadline), and the page goes straight to the payment step, with Pix and card. No PIX key is shown.
- **Tracking and Minhas encomendas:**
  - Until the order is paid, "Aguardando pagamento" takes the place of the steps and the date (`ClientOrder.checkout`). After that, the usual view.
  - An expired order shows "Cancelado" and why.
  - A late payment shows its refund (`latePayment`).
- **The "Pedido feito" e-mail** names the deadline and the order's link to pay.

### 7. Client-facing data

- `ClientOrder.checkout` carries the state (`awaiting` / `expired`), the kind, the amount and the deadline.
- `latePayment` (`refunding` / `refunded` / `store_refunds`) tells the client what happens to their own payment that came after the cancel.
- It carries no staff name, no fee and nothing internal (rule 7).

### 8. Measuring (ADR 0043 phase 4)

The `Purchase` event of an order placed under the option is queued when its checkout payment is recorded, with the user agent and IP kept from the placing request (at most 24 hours, inside the 7 days). An expired order sends nothing to Meta. `Pagamento` is unchanged. The ad's "Pedidos" already leaves cancelled orders out.

## Consequences

- **Stores without a sinal** get orders that are paid before any work starts. An order nobody pays disappears from the team's view and is cancelled by the system.
- **Every store page cart** must reach R$ 5,00 of items. Stores that sell cheaper single items lose those orders on the page, and the page says why.
- **A late payment costs the store Asaas's refund fee**, with no decision on its part. The Taxa do Encomendo is returned with it.
- **Order numbers** are spent on orders that expire. Pedidos' "Cancelados" lists them with the system's reason.
- **One new term on the order** (`order.Checkout`, two columns) and one new setting column. The guard for leaving `awaiting_deposit` gains one condition. No phase, status, preset, permission or table is added.
- **The work views** (Hoje, Compras, Produção, Estoque, capacity) each leave out `AwaitsCheckout()`. Each needs a test that an unpaid checkout order is invisible to it.
- **The worker** gains one Asaas job, one stores'-loop fallback, and the automatic refund inside `ApplyPayment`.
- **Contract:** new fields on settings, quote, placed order, client order, staff order and the order list scope, plus one problem code (`awaiting_checkout_payment`). `below_minimum` is now also used for a store page cart. The design document gains "Pagar ao fazer o pedido".
- **The client visibility test** covers `ClientOrder.checkout` and `StoreQuote.checkout` (amounts, dates and states only).

## Alternatives considered

- **A new phase `awaiting_payment` before `awaiting_deposit`.** Every workflow and preset would need a status for it, `validate.go` would change, and staff orders would carry a phase they never use. Rejected: the payment situation is a term of some store page orders, not a step of the store's list.
- **A status "Aguardando pagamento" added to each preset.** Rule 9 lets names come only from the store's list. A status can't differ between two orders of the same list (a sinal order and a total order). Rejected.
- **Deposit percent 100 % for "pay the total".** `DepositDue` leaves the frete out (ADR 0038), but the user asked for items + frete. It would also call the whole payment a "sinal" in every text. Rejected.
- **Creating the order only after the payment** (holding the cart). Asaas needs an order to charge, the client needs a link to pay by, and a lost webhook would lose the sale. Rejected.
- **Leaving a late payment to the owner ("A devolver").** Claude's first proposal; the user chose the automatic refund (answer 7). It remains only as the fallback when Asaas refuses.
- **Reopening the order when a late payment arrives.** The cancelled phase is final, and the client was told the order was cancelled. Rejected.
- **Skipping the option when the sinal is below Asaas's minimum.** Claude's first proposal; replaced by raising the amount to the minimum (choice F), since with answer 6 every checkout can then be paid online.
- **Counting a payment to the manual PIX key.** Rejected by the user (answer 2).
- **Applying the option, or the minimum, to staff orders.** Left out (choice C, answer 6). Staff already send a Cobrança when they want one.

## Decided while building (2026-12-05)

- **Where the late payment lives:** a third order column, `checkout_late_payment` (`refunding` / `refunded` / `to_refund`). The client's views read it without touching any charge table. `charge_log` gains `attempt_id`, so the system asks Asaas for one refund per attempt (unique index).
- **The commit-time check (`store_order_checkout_check`) works one way:**
  - `awaiting` needs the option on and an approved account;
  - the items add up to at least 500 cents;
  - the deadline is `created_at` + 24 hours.
  - It does not force `awaiting` when both hold, because the database cannot see `ASAAS_ENABLED`, under which the option pauses.
- **Meta's `Purchase` event (ADR 0043):**
  - It is queued at placement and held while the order awaits payment.
  - It is sent once the order is paid, or released by the owner ("Liberar sem o pagamento", which also lets the order go ahead).
  - It is dropped when the order expires.
- **Allowed on an order awaiting payment:**
  - Cancel, "Liberar sem o pagamento", "Enviar link de acompanhamento", "Parar a medição" and "Desvincular" (none of them starts work);
  - everything else answers `409 awaiting_checkout_payment`.
- **A staff-cancelled awaiting order** reads "Cancelado"; no view reports it as awaiting.
- **The staff email for a store page order** goes out once, when the order is paid (`StoreOrderPaid`), never at placement for a checkout order.
- **The platform role** reads four `orders` columns (`tenant_id`, `checkout_state`, `checkout_expires_at`, `cancelled_at`), so the worker can list stores with expired terms (the 0038 pattern).
- **Runbook:** turning `ASAAS_ENABLED` off while Pix codes are open lets the worker expire those orders without cancelling the codes at Asaas. A late payment is still refunded once Asaas reports it. Prefer turning it off when no checkout order is awaiting.

