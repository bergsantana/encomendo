# ADR 0047: Desvincular conta do Asaas

Status: Accepted (2026-12-05).
- The table of answers is the user's (2026-12-05) and binds the design.
- Everything under "Claude's choices" is Claude's, made while writing this record and building it. Each one keeps the answers, the dependency rule and tenant isolation; the user may still change any of them.

Amends:
- ADR 0039, section 1: "One account per store. Closing or replacing one is out of scope for v1; the owner asks support." The owner may now unlink the store's account and open a new one. It is still one account per store at a time.
- ADR 0039, section 13, check 9: an Asaas refusal because the CPF or CNPJ already has an account is no longer shown as a generic "O Asaas recusou estes dados: {motivo}." It has its own code and sentence (choice I).
- ADR 0034 (Atividade): the rows of `payment_accounts` get their own subject, `payment_account`, instead of `settings` (choice H).

## Context

ADR 0039 gave each store one Asaas subaccount, created by Encomendo, with its key sealed in `payment_accounts`. Nothing let an owner leave it. Owners asked for a way out: a store that stopped selling online, an owner who wants the money to go to another CPF or CNPJ, or an account opened with the wrong data.

An Asaas subaccount is not Encomendo's to close. It belongs to the store, holds the store's balance, and the owner already reaches it through Asaas's own app (ADR 0039, answer 1). So "leaving" means Encomendo stops using the account, not that the account ends.

## Decision

### The user's answers (2026-12-05)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Who, and when | Only the **Dono** (owner) can unlink. It is **refused while the store has any open cobrança**: a Cobrança or attempt not paid, cancelled or expired, including cards in analysis, refunds still pending and "A devolver", and orders awaiting a "Pagar ao fazer o pedido" payment (ADR 0046). The owner cancels or waits first, and **the refusal names what is open** |
| 2 | What happens to the account | The store's account **keeps existing at Asaas, with its balance**. Encomendo only forgets it: the sealed key is erased, no more charges, no more Taxa do Encomendo. Old Cobranças, attempts and payments **stay as history** |
| 3 | Receiving again | "Receber pelo Asaas" creates a **new subaccount**. If Asaas refuses because the CPF or CNPJ already has an account, the screen **explains it and points to support** |
| 4 | Effects | Online payments **stop at once**: the store page shows the PIX key path again, "Pagar ao fazer o pedido" pauses (ADR 0046), webhooks for the old account are ignored or refused safely, the worker stops polling it, and caches are dropped. **Atividade** gets an entry "Conta do Asaas desvinculada" |

### Claude's choices

| # | Question | Choice | Why |
| --- | --- | --- | --- |
| A | Name | **"Desvincular conta do Asaas"**, code `Unlink` (`appcharge.Service.UnlinkAccount`, `charge.Account.Unlink`). After it: "Conta do Asaas desvinculada." | "Desvincular" says what happens: the account stays at Asaas and only the link to Encomendo ends. "Excluir" or "Encerrar" would tell the owner the balance is gone. "Desvincular" is already the word for an order and a client account (ADR 0033) |
| B | How an unlinked account is kept | **The `payment_accounts` row is deleted.** The audit log keeps its last state (the trigger writes the delete, without the key, the token hash or the reference, as it does for every change). Cobranças, attempts, `charge_log` and `payments` never pointed to the account by key, so they stay untouched: a payment keeps its `charge_attempt_id`, and the `payments_online_only` rule still holds for it | The row is the account's whole link to Encomendo: the key, the webhook reference, the token hash, the Asaas ids. Deleting it forgets all of them in one statement, and every reader that asks "is there an approved account" (`store_payment_settings`, `store_payment_key`, `store_takes_online`, `asaas_webhook_account`, the worker's lists) answers "no" without one line changed. ADR 0039's `UNIQUE (tenant_id)` then lets a new account be created, so one account per store holds at all times. An `unlinked_at` state would keep a row whose key is gone, relax three checks and need a filter in every one of those readers, each a place to forget |
| C | What "open" means | Seven kinds, each counted in the transaction that deletes the row (below). Any count above zero refuses | They are everything that may still move money through the account, or that the worker still has to apply |
| D | No race with a new charge | A **transaction-scoped advisory lock per store** (`payment_account_lock_key`). Unlinking takes it exclusively before it counts; everything that creates a Cobrança, an attempt or an order awaiting its checkout payment takes it shared and then checks that the account is still there | Without it, a Pix code made in the same second could be counted before it commits and be left on an account nobody holds. A row lock can't do it: the store page's functions read the account through `encomendo_store_fn`, which has no right to lock it, and a lock on the account row would also queue every daily refresh behind a charge. The advisory lock follows `photo_repo.go` and `shipping_shipments.go` |
| E | Webhooks afterwards | The reference is forgotten with the row, so `asaas_webhook_account` finds nothing and the handler answers **`401` with no body**, at the same cost as a wrong token (a stand-in hash), exactly as for a reference that never existed. Nothing is stored and nothing is applied. Asaas pauses the old webhook's queue after 15 failures, and may email the owner's address about it; Pagamento's confirmation says so | ADR 0039 section 5's rules: `200` stored, `401` refused, and nothing tells an outsider whether a reference ever existed. Answering `200` would need the token hash kept after the key is gone |
| F | An event stored in the same moment | An event `asaas_webhook_event` stored just before the delete commits is already counted (kind `webhook_events`) and refuses the unlink. One that slips in between the count and the delete (the webhook function takes no lock) is closed by the worker as failed, "the store has no payment account", without calling Asaas. It is never applied | The worker already treats a missing account as a permanent failure (ADR 0039, step 10.6), so no code changes for it |
| G | Nothing is called at Asaas | Unlinking makes **no Asaas call**: it does not remove the webhook, close the subaccount or revoke the key at Asaas. It works while Asaas is down | Answer 2: the account is the store's, with its balance. A removal call that fails would leave the owner stuck, and Encomendo erasing the key is enough to stop every charge from its side |
| H | Atividade | `payment_accounts` rows get their own subject kind, **`payment_account`** ("a conta do Asaas"), in the `configuracoes` area. A deleted row reads **"Conta do Asaas desvinculada"** ("{nome} desvinculou a conta do Asaas"). The entry shows the account's last state as the change's "before" value. Who may read it does not change: Atividade's readers (Dono and Admin, `audit:read`), with "Juros do parcelamento" for the Dono only, as every account change since ADR 0039. Its key, reference and token hash never reached the log (ADR 0039), and from 0041 its Asaas ids (`provider_account_id`, `wallet_id`) don't either: the audit triggers name them for `audit_row` to drop | The `settings` subject would read "excluiu as configurações", which is wrong. A kind of its own also words the opening and the approval better ("criou a conta do Asaas"). Owner-only data stays the Dono's through the existing field flag, and nothing secret is in the row the log keeps |
| I | A CPF or CNPJ that already has an account | The adapter recognises Asaas's refusal (a reason that names the CPF or CNPJ and says it is already used) and the API answers **`422 document_has_account`**: "Este CPF ou CNPJ já tem uma conta no Asaas. O Asaas não abre outra conta para o mesmo documento. Fale com o suporte do Encomendo para receber por ela de novo." Any other refusal stays `422 provider_refused` | The text match is a sandbox assumption, kept in `adapter/asaas/assumptions.go` (check 9) with the others. A wrong guess only falls back to the generic sentence, never to a wrong action |
| J | The route | **`DELETE /api/v1/admin/payments/account`**, `payment:account` (Dono), `204` with no body. `409 account_in_use` carries `openItems` (kind and count, in a fixed order) and `references` (up to 20 orders behind them, newest first, as "P-0231"). `404 payment_account_not_found` when there is no account. Like every payment route, `404` while `ASAAS_ENABLED` is off | A delete of the one resource the store has under that path. No body to send, so no `Idempotency-Key`: a second call finds no account and answers `404`, which the screen treats as done |
| K | Refunds and chargebacks of old payments | After unlinking, "Devolver pelo Asaas" is not possible from Encomendo (no key): the API answers `404 payment_account_not_found`, and the order screen hides the button while the store has no approved account. The owner refunds in Asaas's app. A refund or chargeback made at Asaas after unlinking is **not seen by Encomendo**: the order keeps the payment as recorded | Answer 2: Encomendo forgets the account. The confirmation says so before the owner unlinks |
| L | Caches | The store's card fees (`t:{tenant}:charge:fees`) are deleted after the commit. Nothing else about the account is cached: the account state, `store_takes_online` and the store page's card lines are read on every request (ADR 0039, step 10.10) | Answer 4 |
| M | A new account | "Receber pelo Asaas" runs ADR 0039 section 1 again, terms included: a new row with a new id, key, wallet, webhook reference and token. Old Cobranças stay under the store, never under an account, so nothing is moved | The new account is unrelated to the old one at Asaas too |

### 1. What counts as open (choice C)

Counted by `Accounts.OpenItems`, in the store's staff scope, inside the unlinking transaction, after the exclusive lock:

| Kind (`openItems[].kind`) | What | pt-BR line in the refusal |
| --- | --- | --- |
| `open_charges` | Cobranças in state `open`, from the store page or staff, including the checkout Cobrança of an order awaiting payment and a staff Cobrança past its 3 days that the worker has not closed yet | "{n} cobrança(s) aberta(s)" |
| `pending_payments` | Attempts in state `pending`: a Pix code not paid or expired yet, or a card still in Asaas's analysis | "{n} pagamento(s) em andamento (Pix gerado ou cartão em análise)" |
| `to_refund` | Attempts "A devolver" (`to_refund`), on any Cobrança | "{n} pagamento(s) a devolver" |
| `contested` | Attempts "Contestada" (`contested`): a chargeback still open | "{n} pagamento(s) contestado(s) no cartão" |
| `refunds_in_progress` | Cobranças with a refund asked through Encomendo ("Devolver pelo Asaas", or the system's refund of a late payment, ADR 0046) in the last 30 days, whose attempts still show less refunded than was asked | "{n} devolução(ões) em andamento no Asaas" |
| `awaiting_checkout` | Orders awaiting a "Pagar ao fazer o pedido" payment: `checkout_state = 'awaiting'` and not cancelled | "{n} pedido(s) aguardando pagamento" |
| `webhook_events` | Asaas webhook events still in the inbox (`charge_events` neither processed nor given up on) | "Avisos do Asaas ainda em processamento. Tente de novo em alguns minutos." |

- Paid, cancelled, expired and refunded Cobranças, and attempts `confirmed`, `received`, `partially_refunded`, `cancelled` and `refunded`, are history and never refuse.
- **The 30 days of `refunds_in_progress`:** Asaas returns a card refund within 10 business days, and a denied refund changes nothing Encomendo can read. Without a limit, one denied refund would refuse the unlink forever.
- **`webhook_events` is Claude's addition to answer 1.** An event still waiting may be a refund or a chargeback Asaas reported for an old payment; unlinking would make the worker drop it. Asaas being down keeps an event waiting for up to 7 days (ADR 0039, step 10.6), and then the refusal says to try again later.
- **The orders named** (`references`) are those behind every kind but `webhook_events`: the order of each open Cobrança, pending attempt, attempt to refund, contested attempt or refund in progress, and each order awaiting its checkout payment. Up to 20, by number, newest first.

### 2. The unlink (choice B)

`appcharge.Service.UnlinkAccount`, `payment:account`:

1. In one transaction, in the owner's staff scope:
   - take the store's advisory lock exclusively (`Accounts.LockExclusive`);
   - read the account (`404 payment_account_not_found` when there is none);
   - count the open items (`Accounts.OpenItems`);
   - `charge.Account.Unlink(open)`, the domain's rule: it refuses with `charge.ErrAccountInUse` when any count is above zero;
   - delete the row, at the version read (`Accounts.Delete`). The audit trigger writes the entry in the same transaction.
2. After the commit: delete the fees cache key.

The answer is `204`. A refusal is `409 account_in_use` with the counts and the orders.

The database holds the rule a second time: `encomendo_app` gains `DELETE` on `payment_accounts`, and a restrictive policy lets only a staff scope use it (`current_user_id() IS NOT NULL`). The worker's system scope and the store page can never delete an account. The owner-only rule stays the app layer's (`payment:account`), as for every account write.

### 3. Holding the lock (choice D)

- **Exclusive:** the unlinking transaction, before it reads anything.
- **Shared**, followed by a check that the store still has an approved account:
  - `store_open_charge` and `store_add_charge_attempt` (the store page's Cobrança and its Pix code or card payment). Without an account they return `false`, which the app already reads as "no online payment now" (`online_payment_off`), and the Asaas payment just made is cancelled quietly, as today.
  - `CreateCharge` (staff "Cobrar pelo Asaas"), through `Accounts.LockShared` before it reads the account.
  - `store_order_checkout_check`, the commit-time check of a store page order placed under "Pagar ao fazer o pedido". After an unlink it refuses the order (`23514`), and the page shows the generic error; placing again offers the manual flow.
  - "Devolver pelo Asaas" (`Refund`), while it reads the account and opens its key. One window stays open on purpose: the refund is asked of Asaas outside any transaction (ADR 0039, step 10.5b), and its `refund_requested` note is written after Asaas accepts it, so an unlink that lands between the two counts no refund in progress. Both are the Dono's own actions, made at the same instant in two sessions; the refund still happens at Asaas, and only its confirmation is not seen by Encomendo (Consequences). Writing the note before Asaas answers would leave a false "devolução pedida" whenever Asaas refuses, and `charge_log` is append-only.
- Whoever comes second waits for the first to commit, then reads what it committed. An unlink that comes second counts the new Cobrança and refuses; a charge that comes second finds no account and stops.

### 4. After the unlink (answer 4)

- **Store page:** `store_payment_settings` and `store_payment_key` find no account, so `approved` is false: the manual PIX key comes back after "Fazer pedido" and on the tracking page, and the card lines leave the catalog.
- **"Pagar ao fazer o pedido":** `store_takes_online` is false, so the option pauses. The stored setting is kept (ADR 0046 section 1), and it works again once a new account is approved.
- **Minhas encomendas:** `store_pays_online` is false.
- **Order screen:** `approved` is false, so "Cobrar pelo Asaas" and "Devolver pelo Asaas" are hidden. Old Cobranças keep their history.
- **Pagamento:** `exists: false`, as for a store that never had an account, with "Receber pelo Asaas". The Taxa do Encomendo report is read from the attempts, so the months before stay readable.
- **Worker:** the platform list of stores with an account no longer has the store, so it neither refreshes nor reads back anything for it.
- **Webhooks:** choice E.

### 5. Opening a new account (answer 3, choices I and M)

- The form of ADR 0039 section 1, the terms accepted again.
- Asaas refusing the CPF or CNPJ as already used: `422 document_has_account`, and the screen's sentence (choice I). Asaas does not open a second account for the same document, so the way back to the old account goes through support.
- `cmd/fakeasaas` refuses the CPF `390.533.447-05` with Asaas's assumed wording, so the dev stack and Playwright can show this path.

## Consequences

- **The owner can leave online payments** without support, and come back with a new account.
- **Money at Asaas is the store's,** before and after. Encomendo never moves or reads the old account's balance again.
- **Refunds and chargebacks made at Asaas after unlinking are invisible to Encomendo.** The order keeps the payment as recorded. The confirmation warns of it, and section 1 makes sure nothing is pending when the link ends.
- **Asaas may email the owner** that the old webhook's queue was paused, after 15 refused deliveries.
- **History:** Cobranças, attempts, their log and the payments stay. What the account was (its state, the terms accepted, who accepted them) is in the audit log's delete entry, without the key, the token hash, the reference or the Asaas ids.
- **New:** one route, two problem codes (`account_in_use`, `document_has_account`), one problem field (`openItems`), one audit subject kind (`payment_account`), one migration (the delete grant and policy, the lock key function, three store functions replaced, the audit triggers dropping the Asaas ids), four port methods on `Accounts` (`LockShared`, `LockExclusive`, `InUse`, `Delete`).
- **The audit entries written before 0041** (the opening and the changes since ADR 0039) still hold the Asaas ids; the log is append-only and they are never shown in Atividade.
- **No new dependency, permission, table or column.**

## Alternatives considered

- **An `unlinked_at` state with the key erased.** It keeps the Asaas ids and the terms in the table, but every reader of the account needs a new filter, `UNIQUE (tenant_id)` becomes a partial index, and three checks of 0029 are relaxed. The audit log already keeps that history. Rejected (choice B).
- **Closing the subaccount at Asaas.** Asaas's API offers no deletion of a subaccount we could rely on, and the account holds the store's money. Rejected by answer 2.
- **Removing the webhook at Asaas before forgetting the key.** It would spare the owner Asaas's email about the paused queue, but one more call that can fail would block the unlink, and the old key's permissions may not include webhooks. Rejected (choice G).
- **Cancelling the open Cobranças automatically.** It would cancel a client's Pix code while they pay. Rejected by answer 1: the owner cancels or waits.
- **Unlinking with pending webhook events.** The worker would drop a refund or a chargeback Asaas had already reported. Rejected (section 1).
- **Answering `200` to the old account's webhooks.** It needs the token hash kept after the key, and tells whoever holds the reference that it once existed. Rejected (choice E).
