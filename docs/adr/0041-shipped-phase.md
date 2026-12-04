# ADR 0041 — "Enviado": a carrier order is delivered only when the tracking says so

Status: Accepted (2026-12-04). The table of answers is the user's (2026-12-04); answer 5 approved Claude's choices below as written.

Amends ADR 0004 (the phases), ADR 0038 answer 13 (a posted label hands the order over) and `docs/architecture.md` section 5.

## Context

ADR 0038 hands a delivery order over ("Entregue") as soon as Melhor Envio reports its label **posted**. The package is then in the mail, not with the client. The store and the client both see "Entregue" while it travels. A store can also mark a carrier order "Entregue" by hand, with or without a tracking code.

The user's rule (2026-12-04): an order goes "Entregue" only after a tracking code was registered **and** the tracking says it was delivered.

## Decision

### The user's answers (2026-12-04)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Which orders | **Orders with a carrier frete** (a Melhor Envio option, `shipping.SourceMelhorEnvio`). Orders with a frete from the store's Tabela (own delivery, motoboy) and pickups are handed over by staff as today, with no code |
| 2 | A code typed by hand ("Informar código de rastreio") | Melhor Envio sends no events for it, so the system cannot know it was delivered. **Staff confirm the delivery** after checking the carrier's site |
| 3 | Between posting and delivery | A **new phase, "Enviado"**, between Pronto and Entregue. The client sees "Enviado" |
| 4 | When the tracking never says "Entregue" | **The Dono and the Admin** may hand the order over anyway |
| 5 | Claude's five choices below (the Funcionário's rights, stock consumed on Enviado, the badge, Hoje's long-in-Enviado notice, no reason asked) | **Approved as written** |
| 6 | A code typed by hand on a carrier order in Pronto | **Moves the order to Enviado at once**, as the staff member who typed it, when the guards hold, as a posted label does |
| 7 | The tracking says delivered while the balance is open | **The order stays in Enviado** and Hoje shows "Entregue pela transportadora, mas ainda em {status}" until the balance is paid (the handed_over guard is unchanged) |

### The phase

- `workflow.PhaseShipped` (`shipped`) sits between `ready` and `handed_over`. The ranks become: ready 6, shipped 7, handed_over 8.
- It is **optional** in a workflow, like `confirmed`; `validate.go` still requires draft, awaiting_deposit, ready and handed_over.
- `CanMove` is unchanged: forward to any later status, back within a phase, cancelled before handed_over. A shipped order can still be cancelled (a package returned to the store).
- **The phase applies only to carrier orders:** a delivery order whose `shipping.Choice` has source `melhor_envio`.
  - For any other order (pickup, Tabela frete, no frete), `PhasesEntered` skips `shipped`. Pronto → Entregue stays one move.
  - A move of such an order **to** a shipped status is refused: `ErrShippedNotApplicable`, 409 `shipped_not_applicable`, "Só pedidos com frete por transportadora passam por {status}." The status name comes from the workflow.
  - The order reads this from its own terms, so the domain decides with no new port.

### The guards (rule 9: on phases, never on status keys)

| Move of a carrier order | Needs |
| --- | --- |
| Enter `shipped` | A tracking code: a label the carrier posted, or a code typed by staff (`order.CarrierFacts.HasCode`) |
| Enter `handed_over` | The tracking says **delivered** (`CarrierFacts.Delivered`), **or** the caller may confirm by hand (Dono and Admin, `order:manage`: answers 2 and 4). It always needs the balance paid (unchanged) |

- `order.CarrierFacts` is what the shipping context knows about the order's shipments: whether a live shipment has a code, and whether every live label was delivered.
  - app/order reads it through a port backed by the existing shipping read in `adapter/inproc`.
  - The domain receives it as an argument of `Advance`, as it receives today and now. It holds no shipment.
- **Old orders and the old guard:** a carrier order on a workflow version without a `shipped` status (every order made before this change, ADR 0004) checks the `handed_over` row above when it enters `handed_over`. "Entregue" means delivered on every carrier order, old or new.
- A Funcionário (`order:write`) may move a carrier order to Enviado once it has a code. A Funcionário may **not** hand a carrier order over by hand; the system does it on a delivered event.
- **Reason for a hand-over without the tracking:** none required, because the user asked for none.
  - The status history says "{Nome} marcou como entregue sem a confirmação do rastreio" when no delivered event exists.
  - The Atividade (ADR 0034) records it as every status move.

### What the system does (amends ADR 0038 answer 13)

- **A confirmed post** (`shipping.shipment_posted`, `Confirmed` true) moves the order to the **first status of phase `shipped`**, as "O sistema", when a staff member could make that move now.
  - Otherwise the post is only noted, as today: `carrier_posted_at` is set, and Hoje shows "Postado, mas ainda em {status}".
  - Two cases where it is only noted:
    - an old workflow version, with no shipped status;
    - an order not yet in Pronto, whose item guards fail.
- **A confirmed delivery** is a new outbox event, `shipping.shipment_delivered`, published when every live label of the order is delivered and Melhor Envio confirms it (read back, as the post is). It moves the order to the **first status of phase `handed_over`**, as "O sistema", with `HandoverDelivery`, when the guards hold.
  - When they do not (usually the balance), it sets `carrier_delivered_at`, and Hoje shows "Entregue pela transportadora, mas ainda em {status}".
  - An unconfirmed delivery never moves the order (the M4 rule of ADR 0038).
- **"Não entregue"** (`EventUndelivered`) moves nothing. Hoje shows "Não entregue pela transportadora" until staff act.
- A redelivered event changes nothing, as today.

### Stock

The stock reserved for an order is consumed when it **leaves the shelf**: when it enters `shipped`, or `handed_over` for an order that skips `shipped` (`app/order/stock.go`). Cancelling a shipped order does not put the units back; a returned package is an "Entrada" by hand. A shipped order no longer holds reservations.

### What people see

- **Badge:** phase `shipped` takes the `ready` tone with a truck icon (Tabler `truck`) and the status's own word. Its tone is the same as Pronto, but the icon and the word tell them apart. No new colour (`web/CLAUDE.md`: never invent colours).
- **Order screen (admin):** the "one next step" is Enviado for a carrier order in Pronto with a code, and the delivery confirmation for a Dono or an Admin on an Enviado order whose code was typed. Without a code, the Envio panel says "Informe o código de rastreio ou compre a etiqueta para marcar como {status}."
- **Hoje:**
  - new needs `carrier_delivered` ("Entregue pela transportadora, mas ainda em {status}") and `carrier_undelivered` ("Não entregue pela transportadora");
  - `ready_not_handed_over` stays on phase ready only;
  - a typed-code order that stays in Enviado for more than {carrier days + 5} days shows "Enviado há {n} dias: confira a entrega".
- **Store page, tracking and Minhas encomendas:** Enviado is a step with the status's client label ("Enviado"), plus the Envio block of ADR 0038. The client answer carries no phase, so no truck badge is drawn there, and none was added to the client contract. Nothing internal (rule 7).
- **Pedidos filter:** "Em andamento" (active) includes Enviado; "Entregues" is phase handed_over only.
- **Frozen mobile app:** `WorkflowPhase.fromApi` answers null for an unknown phase. It must keep rendering an order without a badge colour, not crash. It gets no feature (ADR 0029).

### Data

- **Migration:**
  - the `workflow_statuses.phase` CHECK gains `shipped`;
  - each of the four presets gets a **new version** with "Enviado" (key `shipped`, client label "Enviado", phase `shipped`) right before its handed_over status;
  - every `tenant_settings` row moves to the new version of its preset;
  - orders keep the version they were made with (ADR 0004).
- **`orders.carrier_delivered_at`** (nullable, like `carrier_posted_at`).
- The store functions that read a phase list (`store_first_deposit_status` and its kin) are checked for a phase list that must include `shipped`.
- **Words:** the status word "Enviado" is data. The phase has no pt-BR word of its own in code (rule 9).

## Consequences

- "Entregue" means the client has the package, on every carrier order.
- Stores see the package's trip as a status, and so does the client.
- More moves are the system's. Each is idempotent and confirmed with Melhor Envio before it moves anything.
- An Admin can now hand over a carrier order that the tracking never confirmed. This is answer 4, and the history records it.
- Every place that branches on `handed_over` is checked for `shipped`: stock, the charge "closed" check, the store's dues, filters and Hoje.

## Alternatives considered

- **Keep "Pronto" while in transit (no phase):** less change, but the client sees "Pronto" for days after posting. The user chose the phase (answer 3).
- **A status, not a phase:** a status named "Enviado" in phase ready would need code that knows its key, which rule 9 forbids.
- **Only Encomendo's labels can be delivered:** rejected by answer 2; a store that posts at the counter types the code and confirms.

## Decided during the build (2026-12-04)

- **The history says what the carrier did.** A system status entry carries `carrierEvent` (`posted` or `delivered`), stored on the history row. An entry written before this ADR has a carrier and no stored event; it is answered `posted`, because then a post handed the order over. Without the field, those old entries would have read "entregue pela transportadora".
- **Hoje's long-in-Enviado line uses the store's word:** "{status} há {n} dias: confira a entrega." That is rule 9, and it is the same text for every preset.
- **The store page shows Enviado as a step**, with no badge (see "What people see").
