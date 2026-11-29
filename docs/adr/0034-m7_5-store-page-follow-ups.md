# 0034 — Milestone 7.5: the sinal moves the order on, the swap sheet's wording, the photo rate rule, ASCII staff emails

- Status: proposed (every point was answered by the user on 2026-11-29)
- Date: 2026-11-29

## Context

Milestone 7 closed with three product questions and four follow-ups (`docs/plans/m7-store-page.md`, Result). The user chose to settle them in a small milestone 7.5 (`docs/plans/m7_5-store-page-follow-ups.md`):

- **The sinal leaves the status alone.** `Order.RecordPayment` releases the order when the deposit is confirmed: dates count from that day, stock is reserved and purchase lines appear. But the status stays "Aguardando sinal" until staff move it. The client's tracking page and Minhas encomendas keep saying "Aguardando o sinal" after the client paid. The owner's "Liberar sem sinal" (`Order.Release`) does the same.
- **The swap sheet's sentence has a gender.** "Com esta troca o kit passa a custar a soma das {peças}" fits only a feminine word. Three of the four templates have a masculine one: Genérico "Itens", Energia solar "Módulos", Móveis planejados "Módulos". `portal.Words` carries no grammatical gender.
- **Photos share the store page's budget.** `GET /api/v1/store/photos/{photoId}` counts against `store-page`: 600 per 10 minutes per IP, shared with the page, the catalog and kits. A catalog of 60 photos spends 60 per visit. Brazilian mobile carriers put many phones behind one address (CGNAT).
- **Only client emails are ASCII.** ADR 0033 made `identity.ParseClientEmail` refuse non-ASCII addresses, because Unicode case folding maps some letters onto ASCII ones (the Kelvin sign onto "k"). Staff emails (sign-up, invitations, password reset, sign-in) share `Email.Key` and the same trap.

## Decision

### The sinal and the release move the order on (user)

- When a payment confirms the deposit on an order whose **phase** is `awaiting_deposit`, the order moves, in the same save, to the **next status of its own workflow**:
  - Compras (`encomenda_montagem`);
  - Aprovado (`orcamento_primeiro`);
  - Na fila (`producao_propria`);
  - Separando (`pronta_entrega`).
- The owner's release (`Order.Release`) does the same (user, 2026-11-29).
- **Recorded as the system's move:** a `status` history entry with no user. The admin shows "O sistema moveu para {status}", next to the person's "registrou o sinal" or "liberou o pedido sem o sinal" entry. The `order.Advanced` event is published as for a staff move.
- **Every order:** staff orders and store page orders alike. The code branches on the phase, never on a status key (rule 9).
- **Only from `awaiting_deposit`:**
  - A deposit recorded on a `draft` order releases it, as today, but does not move it. Staff still send the order.
  - An order already past `awaiting_deposit` is never moved by a payment. That includes a deposit paid again after a void.
- **A failed guard never fails the payment.** The move enters the phases between the current and the next status. If any guard of those phases does not hold, the order stays and the payment is still recorded. Every preset's next status is in `confirmed` or `sourcing`, where only the deposit guard applies, which holds. The check is there for a workflow whose next phase is `ready`.
- **Notices in the admin:** "Pagamento registrado. O pedido foi para {status}." and "Pedido liberado. O pedido foi para {status}." Without a move they stay "Pagamento registrado." and "Pedido liberado.".
- **No change to dates, purchases, reservations or the production queue.** They already hang on the release, not on the status.

### The swap sheet's sentence has no niche word (user)

- "Com esta troca o kit perde o desconto e passa a custar R$ {soma}." reads right with every template, so `portal.Words` gets no gender.
- The design document's sentence changes with it. No other phrase puts an article before a template word (checked across `web/` on 2026-11-29). Any new one must not, or it must come with a gender in the words and its own ADR.

### Photos get their own rule (user)

- `store-photo`, per IP, **3000 per 10 minutes**, on `GET /api/v1/store/photos/{photoId}` only.
- `store-page` keeps 600 for the page, the catalog, a kit and the head fragment.
- The photo route is a cheap redirect to a one-hour signed read, cached for 10 minutes (`Cache-Control: public, max-age=600`).
- Milestone 8's load test of store page reads checks both numbers.
- This amends the tables in ADR 0021 and ADR 0033.

### Every email is ASCII (user)

- `identity.ParseEmail` refuses an address with any non-ASCII byte, with the field error "Confira o e-mail." on `email`. `ParseClientEmail` is folded into it and removed, so one parser serves staff, clients and order contacts.
- **No lenient path for stored rows:** production is not live yet, so there are no stored non-ASCII addresses to keep loading (user, 2026-11-29).
- **No SQL check:** the domain is the only writer of emails, and a CHECK constraint would need a migration for a rule the parser already holds.
- This closes the follow-up in ADR 0033 ("Staff emails parse as before").

## Consequences

- The client sees "Pedido confirmado" (or the store's own next client label) as soon as staff record the sinal. Staff save a tap per order.
- Tests that recorded a deposit and then moved the order to the next status by hand change: the Go API e2e, the Playwright Pedidos and store flow specs, and the order service tests. The move itself is tested for every preset workflow, as `backend/CLAUDE.md` asks of phase rules.
- A store that wants to check the payment before the client sees "confirmed" can't wait any more; the payment itself is the check. A store that wants that later needs a setting, and a new ADR.
- An address like `joão@exemplo.com.br` can no longer sign up or be invited. The message matches the client sign-in's.
