# 0032 — Milestone 6 inventory and production model: when stock is reserved, variants, restock, the production board, capacity, the daily check

- Status: accepted (the points marked "(user)" were answered on 2026-11-28; the rest was settled while planning milestone 6)
- Date: 2026-11-28

## Context

Milestone 6 builds Estoque and Produção (`docs/plans/m6-inventory-production.md`). `docs/architecture.md` 4.2 gives the rules in outline:

- a `stock` item is ready today when enough is on hand and reserved, otherwise it takes the supplier's lead time with an `out_of_stock` warning;
- an `in_house` item is ready after its production days plus the wait for free weekly capacity;
- `cancelled` releases reservations;
- the worker runs an outbox relay and the daily Pode atrasar / Atrasada check.

Milestones 4 and 5 left these open (ADR 0030, ADR 0031):

- **Stock items.** They take the bought path, and the decision on their sent lines once Estoque is on was left to this milestone.
- **Restock lines.** A restock purchase line needs its own column: in M5, a null `order_item_id` means "removed".
- **In-house items** keep their manual moves until a production board exists.
- **The worker** does not exist, and nothing reads the outbox.
- **`backend/CLAUDE.md` forbids two contexts with ports to each other.** Orders must reserve stock. Production and purchasing must move order items.

## Decision

### Which context depends on which

There is no cycle, and no event handler is needed:

- **order → inventory**, through `order.StockReserver` (`adapter/inproc/stock_reserver.go`), the port architecture section 4.3 already names:
  - `Available` for a quote;
  - `Reserve` at release;
  - `Release` on cancel, change or removal;
  - `Consume` when the item is installed;
  - `WriteOff` for a defective reserved unit.
  Each call runs in the order's own transaction.
- **purchasing → inventory**, for restock lines and for receiving into stock. Purchasing already depends on order (ADR 0031).
- **production → order**, as purchasing does: "Na fila" is read from `app/order`, and the board moves order items through `app/order` use cases that join production's transaction.
- **inventory → catalog**, for item names and options. Catalog never reads stock.
- **Order never reads production.** The capacity number lives in tenant settings, which `app/order` already reads. The queue is order data. So `app/order` computes the in-house forecast itself, with a pure `schedule` function.

### Estoque

- **When stock is reserved (user).** Stock is reserved at the moment Compras starts. That is when the order becomes purchasable as ADR 0031 defines it:
  - the deposit is confirmed;
  - or the owner releases the order;
  - or, with "Liberar compras antes do sinal" on, the order leaves `draft`.
  A quote, a draft and an unpaid order hold no stock. The quote reads `Available` to give "pronto hoje", so stock can run out between the quote and the deposit. The item then takes the bought path, and its forecast may pass the promise and show "Pode atrasar". That is the accepted trade-off.
- **Not enough on hand (user).** The whole order item takes the bought path:
  - it stays `to_buy` with `OutOfStock` set ("sem estoque");
  - it shows in "A comprar", with the supplier's lead time.
  An item is never split. Stock that arrives later does not move an item already on the bought path.
- **Stock per item and choice (user).**
  - A customization option gets a "Separa o estoque" flag in Catálogo. Tamanho or Cor would have it; Gravação would not.
  - A **stock item** (`inventory.StockItem`) is one catalog item plus one choice for each of its flagged options.
  - A stock item exists only once something was stocked for it, never as a matrix of every combination.
  - The order item's snapshot records, at order time, which of its choices split stock. Reserving matches that set exactly.
  - When the flags change, counts whose choice set no longer matches show under "Revise o estoque" in Estoque. They can be adjusted to zero. Nothing is moved by itself.
- **Quantities are whole units**, as order quantities are.
- **Movements are append-only:**
  - `entry` (Entrada);
  - `receipt` (a restock line received, or "Guardar no estoque");
  - `adjustment` (+ or −, with a reason: Contagem, Perda, Avaria, Correção);
  - `consumption` (the item was installed);
  - `write_off` (a defective reserved unit).
  "Em estoque" is the sum of movements. Active reservations are rows apart, and "Disponível" is "Em estoque" less what is reserved.
- **A reservation lives from release to install.** "Marcar como instalada" on the order screen consumes it. Cancel, removal or a change of quantity or choices releases it, and a change reserves again (it may fall to the bought path). `arrived` now counts `reserved`, so the assembly guard holds for reserved items, as architecture 4.2 says.
- **A defective reserved unit.** "Com defeito" on a reserved item, with a note, writes the unit off. The item then reserves another unit when one is available; otherwise it goes to "A comprar" with `OutOfStock`.
- **Restock (user).**
  - Estoque's "Repor estoque" (and Hoje's low-stock entry) adds a **restock line** to Compras for the item's main supplier. The quantity is typed and suggested as the minimum less what is available, at least 1.
  - It is the one pending line that is a row: `pending`, with `stock_item_id` set. A CHECK keeps a line to one order item, one removed order item (`order_id` only, ADR 0031), or one stock item.
  - It is sent in a pedido de compra and received like any line. "Tudo certo" adds a `receipt` movement. "Com defeito" leaves a new pending restock line, as a replacement does.
  - There are no automatic lines.
- **Leftovers into stock (user).** A line flagged "Avisar o fornecedor" that arrives anyway is offered "Guardar no estoque" in Receber itens. This needs Estoque on and an item whose origin is now Estoque, and it writes a `receipt` movement with the line's choices.
- **Contagem (user).** One save of counted quantities. It writes one `adjustment` (reason Contagem) per difference. A stock item that moved since the count was read is a conflict.
- **The minimum** is set per stock item. Low stock means "Disponível" is below the minimum. It shows in Estoque and as Hoje's "Estoque baixo" entry (user).
- **Margins.** The order's margin keeps the catalog cost at order time for stock items. A restock's price paid does not flow into order margins.
- **Estoque off.**
  - Stock items take the bought path, as before M6.
  - Turning Estoque off keeps the existing reservations until their orders end.
  - Orders released before Estoque was turned on keep the path they took.
- **RLS.** Every stock table is staff-only (ADR 0024). Milestone 7's store page dates need an availability read that does not expose counts (hand-off).

### Produção

- **The board drives in-house items while Produção is on**, as Compras drives bought items (ADR 0031):
  - the order's move endpoint refuses in-house moves with `409 item_moved_by_production`, and keeps `ready → installed`;
  - with Produção off, the manual buttons and the plain production days stay, as before M6.
- **"Na fila" is read, not stored.** It holds the in-house items in `planned` of purchasable orders. A `production_jobs` row is written on the first write to a job, which is starting, assigning or taking it. One job per in-house order item (architecture section 7).
- **Stages (user).**
  - The store keeps its own ordered list of 1 to 10 stages, edited in Configurações by the Dono. The default is one stage, "Em produção".
  - The board is "Na fila", then each stage, then "Pronto". Every stage is the item's `in_production`, so phases and order statuses are untouched.
  - This is not a status list, so ADR 0023's "presets only" does not apply.
  - A stage that holds jobs cannot be removed. Renaming one is allowed.
- **Moves:**
  - "Iniciar" (Na fila → first stage; the item goes `planned → in_production`);
  - "Mover para {próxima etapa}";
  - "Voltar para {etapa anterior}" (from the first stage back to Na fila, which returns the item to `planned`);
  - at the last stage, "Tudo certo" (→ Pronto: `ready` with check `ok`) or "Com defeito" (a note; back to the first stage, which is the domain's `in_production` landing).
  Each move is an order-history entry. "Marcar como instalado" stays on the order screen.
- **Assignment (user).** Optional. Dono and Admin assign or unassign anyone through a new permission, `production:assign`. A Funcionário may "Pegar" an unassigned job and "Largar" their own, with `production:write`. The board has a "Minhas" filter.
- **Capacity (user).**
  - "Capacidade por semana" counts **units**: an order item of 10 takes 10. It is one number per store, in tenant settings. Unset means no limit, which is the default, as before M6.
  - Weeks run Monday to Sunday in the store's time zone.
  - Capacity is spent by the units **started** in a week.
- **Queue order (user).** First released, first made: by release date, then order number, then line position. There is no manual reorder, so a new order never moves the dates of earlier ones.
- **The in-house forecast is computed when read**, like alerts (ADR 0030), by a pure `schedule` function. It takes the capacity, the units started this week and the queue.
  - A queued item starts today if its units fit in this week's room. Otherwise it starts on the Monday of the first week with room. An item larger than a week's capacity starts in the first empty week and runs into the next ones.
  - Its forecast is that start day plus its production days plus its options' days.
  - A started item counts from the day it started.
  Nothing is stored, so a cancel, a capacity change or a job finished early needs no redate. The quote places the new order's in-house items at the end of the queue as if released today. The 6-week view in Produção (user) uses the same function.
- **Hoje (user).** "Produção desta semana" shows the units started of the capacity, and "Estoque baixo" lists the low stock.

### The worker

- **The outbox relay is deferred (user).** With the directions above, no M6 feature reads an event. The relay box moves to milestone 8, to be built with its first handler. Events keep going to `outbox_events`.
- **The daily check writes history only (user):**
  - an entry when an item **enters** "Pode atrasar" or "Atrasada": "O sistema marcou {item} como Pode atrasar" or "… como Atrasada";
  - no entry while the alert stays;
  - a new entry if it clears and comes back;
  - no email.
- **How it runs:**
  - `cmd/worker` wakes every hour and checks each store once per local day, after 06:00 in the store's time zone. It records the day it last checked.
  - It lists the stores, with their time zones, as `encomendo_platform` (architecture 5.5). That role holds only `SELECT` on the columns it needs and touches no tenant data.
  - Each store's check runs as `encomendo_app` in that store's tenant scope, with a system principal, so every RLS policy still applies.
  - What the history entries are written through, and how a system scope reads the tables it needs without opening staff-only tables to the store page scope, is settled in the code design (step 6.1) and reviewed by `tenancy-security-reviewer`.
- **Deploy.**
  - The worker is a second binary in the API image, and a `worker` service in the dev, stack and production compose files.
  - `deploy/postgres` creates `encomendo_platform` for new databases.
  - An existing production database needs the role created once, by hand, before the migration that grants to it. `deploy/README.md` gives the command, and the user sets `ENCOMENDO_PLATFORM_PASSWORD` in the production env (user).

### Wording and session (user)

The pt-BR wording is drafted in "Milestone 6 screens" of `docs/product/design-document.md`, in the plan's PR. The session runs as milestone 5's did (`docs/plans/m6-inventory-production.md`, "How the session runs").

## Consequences

- No cycle and no handler: every M6 call is synchronous, in one transaction, and the worker is needed only for the daily check.
- Two contexts now move order items: purchasing moves bought items and production moves in-house ones, both through `app/order`. The order aggregate stays the only authority over item statuses and guards.
- The in-house forecast costs one read of the store's queue per order screen and per Hoje. It is never stale.
- Stock per variant adds a flag to catalog options, a field to the order snapshot, and the "Revise o estoque" case.
- Architecture section 7 lists `production_capacity` as a table. The capacity is a tenant setting instead, because order must read it and must not depend on production. Section 7 is amended in the plan's PR.
- Hand-offs:
  - **M7, store page dates for stock items.** They need a read of availability (a yes or no per item and choice) that never exposes counts to the store page scope.
  - **M8, the outbox relay**, built with its first handler.

## Amendments

### 2026-11-28, step 6.1 (security review of the contract)

- **A system tier for the worker.** The worker's scope, a store with no user, looked the same as the store page's to RLS.
  - `appshared.Scope` gains `System`, set only for the system principal, and the TxManager sets `app.system`.
  - The worker's tables (`order_alert_marks`, `daily_checks`) and `order_item_progress` use a `system_or_staff` policy, so a store page scope reads and writes none of them.
  - The repository methods only the worker calls check `hasSystem`.
  - The trust model is the one `app.user_id` already has.
- **Item progress leaves `order_items`.** `stock_state` and `started_on` are staff and worker data, and `order_items` has a client policy. They live in `order_item_progress`, as M5 kept the supplier's promised date in the staff-only `order_item_sourcing`.
- **Stage ids are the store's.**
  - Stage rows are keyed `(tenant_id, id)`.
  - `DefaultStageID` is never stored: a store's first save gives every stage a new id and moves its jobs to them.
  - An id the client sends must be one of the list it read.
- **The order screen reads stages from production** (`getOrderProductionJobs`), beside the order, since orders never read production.
- **`Available` takes no lock.** Only `Hold`, `Consume` and `WriteOff` lock stock items.
- **Smaller points:**
  - a Contagem records a `count_id`, which its `Idempotency-Key` remembers;
  - a removed restock line is cancelled, never deleted;
  - only a pending line's quantity can change, enforced by a trigger;
  - a viewer can't be a job's responsável;
  - the platform role defaults to read-only transactions.
