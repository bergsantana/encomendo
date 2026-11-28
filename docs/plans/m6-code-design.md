# Milestone 6 — code design

Written in step 6.1 on Opus, against `main` at `cb07a69`. It is the code-level design every later step of `docs/plans/m6-inventory-production.md` builds from: packages, types, signatures, SQL, endpoints, problem codes, web files and test names. ADR 0032 holds the decisions. The contract is in `docs/api/openapi.yaml` (tags `inventory` and `production`, plus the purchasing, settings, catalog and order changes), marked `x-unserved: "6.11"` until step 6.11 serves it. A step that finds this wrong stops and says so, then amends this file in its PR, rather than redesigning.

**The rule that shapes everything:** no two contexts have ports to each other (`backend/CLAUDE.md`).

```text
adapter/http ──► app/order ──StockReserver──► inproc/stock_reserver.go ──► app/inventory ──Catalog──► inproc ──► app/catalog
adapter/http ──► app/inventory ──Catalog──► inproc ──► app/catalog
adapter/http ──► app/production ──Orders (ForProduction)──► inproc/production_orders.go ──► app/order
                         └──Members──► inproc ──► app/tenancy
adapter/http ──► app/purchasing ──OrderItems──► inproc ──► app/order          (M5)
                         └──Stock──► inproc/purchasing_stock.go ──► app/inventory
cmd/worker ──► app/schedule ──Alerts (ForSchedule)──► inproc ──► app/order
app/order ──► (nothing of production, purchasing or schedule)
app/inventory ──► (nothing of order, purchasing or production)
```

The order context stays the only authority over item statuses and the order's guards. Purchasing moves bought items and production moves in-house items, both through `app/order` driving ports that join the caller's transaction (savepoint), as M5 did.

## 1. Domain

### 1.1 `domain/shared` additions (steps 6.2, 6.3)

- `id.go`: `StockItemID`, `MovementID`, `ReservationID`, `ProductionJobID`, `StageID`, built like `PaymentID`.
- `principal.go`: `AudienceSystem Audience = "system"` and

```go
// NewSystemPrincipal returns the principal of a job the platform runs in
// one store, such as the daily deadline check (cmd/worker). It has the
// store and no user and no role, so no permission check passes for it:
// only use cases that call authz.RequireSystem accept it. No token ever
// carries it (adapter/auth refuses aud "system").
func NewSystemPrincipal(tenant TenantID) (Principal, error) // a zero tenant is ErrInvalid
```

- **The system tier** (security review of 6.1, M1). The worker's scope must not look like the store page's, which is also "a tenant and no user".
  - `appshared.Scope` gains `System bool`. Only `authz.WithPrincipal` sets it, for an `AudienceSystem` principal. `Scope.Validate` refuses `System` together with a user or a client account.
  - The TxManager sets `app.system` on every transaction (`'on'` or `''`), and `0019` adds `current_is_system()` to the RLS helpers.
  - A `system_or_staff` policy reads `tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system())`.
  - So the worker reads and writes what it needs, and a store page scope still reads nothing from those tables.
  - The repository methods only the worker calls check `hasSystem(ctx)`, as staff-only ones check `hasStaff`.
- `appidentity.CheckAccessClaims` refuses any audience but backoffice and client, so `Issue` can never sign `aud: "system"` (L1).
- Tests:
  - `TestNewSystemPrincipal_ZeroTenant`
  - `TestScope_SystemValidate`
  - `TestCheckAccessClaims_RefusesSystem`
  - `TestVerify_RefusesSystemAudience`

### 1.2 `domain/identity` (step 6.4)

`PermProductionAssign Permission = "production:assign"`, granted to owner and admin. `TestGrantsOf_*` tables updated. Reading Estoque and Produção needs `order:read` (every staff role, the viewer included). Adjusting needs `inventory:adjust` (owner, admin). Moving production jobs and taking or dropping one needs `production:write` (owner, admin, staff).

`TestGrantsOf_WritersAlsoWriteOrders` pins an invariant: every role that holds `production:write`, `receiving:write` or `purchase:write` also holds `order:write`. Those writes save orders, and `stockSync` asks the reserver for `order:write` (L4).

### 1.3 `domain/catalog` (step 6.4)

- `CustomizationOption` gains `splitsStock bool`, `OptionInput.SplitsStock`, `SplitsStock()`.
- `validate.go`: an option with `SplitsStock` on an item whose mode is not `stock` is a field error `options[i].splitsStock`, "Separa o estoque só vale para itens de Estoque." (`msgSplitsStockNotStock`).
- An item that leaves `stock` keeps the flags in storage but `SplitsStock()` answers false. A later change back to `stock` asks again, because the form sends them.
- Tests: `TestNewOption_SplitsStock`, `TestItem_SplitsStockOnlyOnStockItems`.

### 1.4 `domain/inventory` (step 6.2)

```go
// ChoiceKey is the comparable key of the choices that split an item's
// stock: the choice ids sorted and joined. Two orders of the same choices
// give one key; an item with no splitting option has the empty key.
type ChoiceKey string
func KeyOf(choices []shared.ChoiceID) ChoiceKey

// StockItem is one count: a catalog item plus one choice of each of its
// options marked "Separa o estoque" (ADR 0032). Its quantities are never
// stored: on hand is the sum of its movements and reserved the sum of its
// active reservations, which the repository reads under a row lock.
type StockItem struct { /* tenant, id, item shared.ItemID, choices []shared.ChoiceID, key ChoiceKey, minimum *int, version int */ }
func NewStockItem(s StockItemSpec) (*StockItem, error) // tenant, id, item; choices deduplicated
func (s *StockItem) SetMinimum(min *int) error         // nil or 0..1_000_000, field "minQuantity"
func Restore(r StockItemRecord) (*StockItem, error)

// Level is a stock item's quantities at one moment.
type Level struct{ OnHand, Reserved int }
func (l Level) Available() int                 // OnHand − Reserved, never below 0
func (l Level) Low(minimum *int) bool          // Available < *minimum; nil is never low

// MovementKind says why a movement happened. Values are the contract's.
type MovementKind string
const (
    MoveEntry       MovementKind = "entry"       // Entrada, positive
    MoveReceipt     MovementKind = "receipt"     // a restock line or a leftover received, positive
    MoveAdjustment  MovementKind = "adjustment"  // + or −, with a reason
    MoveConsumption MovementKind = "consumption" // an item installed or handed over, negative
    MoveWriteOff    MovementKind = "write_off"   // a defective reserved unit, −1
)
// AdjustReason: "count" (Contagem), "loss" (Perda), "damage" (Avaria), "correction" (Correção).
type AdjustReason string

// Movement is one append-only change of a stock item's on-hand quantity.
type Movement struct { /* id, stockItem, kind, quantity (signed), reason, note, ref, order, orderItem, by, at */ }
// NewEntry, NewReceipt, NewAdjustment(level, newOnHand, reason, note), NewConsumption, NewWriteOff
// build movements and refuse:
//   - a quantity ≤ 0 for an entry or receipt (field "quantity", "Informe uma quantidade maior que zero."),
//     and above 9999 per movement;
//   - an adjustment to the same quantity ("A quantidade é a mesma de agora."), below what is
//     reserved ("A quantidade não pode ficar abaixo do reservado ({n})."), without a reason
//     ("Escolha o motivo."), or with a note over 500 characters;
//   - an exit beyond what is on hand: ErrNotEnoughStock.

// Reservation is an order item's hold on a stock item, whole, from release
// to install (ADR 0032).
type Reservation struct { /* id, stockItem, order, orderItem, quantity, state (active|consumed|released) */ }
func (r *Reservation) Release() error // ErrReservationClosed when not active
func (r *Reservation) Consume() (Movement spec…, error)

// Hold decides one request against a level: held when Available ≥ quantity.
func Hold(l Level, quantity int) bool

// CountLine is one counted row; Count returns the adjustments it makes,
// one per difference, and a field error per row below its reserved
// ("{item} tem {n} reservado para pedidos. Confira a contagem.").
func Count(lines []CountLine) ([]AdjustmentSpec, error)
```

**Errors:** `ErrNotEnoughStock`, `ErrReservationClosed`, `ErrStockItemNotFound`, `ErrNotStockItem` (the catalog item is not of origin Estoque, or archived), `ErrChoicesMismatch` (the choices are not one per splitting option, field "choices", "Escolha {opção}.").

**Tests (named):**

- `TestKeyOf_OrderInsensitive`
- `TestLevel_AvailableAndLow` (at the minimum is not low)
- `TestNewAdjustment_Refusals`
- `TestNewConsumption_NotEnough`
- `TestReservation_OnceOnly`
- `TestCount_OnlyDifferences`
- `TestCount_BelowReserved`
- `FuzzKeyOf`

### 1.5 `domain/production` (step 6.3)

```go
// Stage is one column of the store's production board.
type Stage struct{ ID shared.StageID; Name string }

// DefaultStageID is the id of "Em produção", the list every store has
// until its owner saves one. It is never stored: the first save gives every
// stage, the kept default included, a new id, and the app rewrites
// production_jobs.stage_id from DefaultStageID in the same transaction
// (security review of 6.1, H1). Stage rows are keyed (tenant_id, id).
var DefaultStageID shared.StageID
func DefaultStages() StageList

// StageList is the store's ordered stages: 1 to 10, names 1 to 40
// characters, unique ignoring case and accents. Field errors use the
// wording of "Changes to Configurações".
type StageList struct{ /* stages []Stage, version int */ }
func NewStageList(current StageList, in []StageInput, inUse map[shared.StageID]bool, ids IDSource) (StageList, error)
// An input id must be one of current's; anything else is a field error
// on stages[i].id ("Esta etapa não existe mais. Recarregue."). An id is
// never stored as the client sent it: kept stages keep current's id,
// except DefaultStageID, which gets a new one.
// NewStageList refuses removing a stage that holds a job: ErrStageInUse,
// field "stages", "A etapa {etapa} tem trabalhos. Mova-os antes de remover a etapa."
func (l StageList) First() Stage
func (l StageList) Next(id shared.StageID) (Stage, bool)     // false at the last
func (l StageList) Previous(id shared.StageID) (Stage, bool) // false at the first
func (l StageList) Find(id shared.StageID) (Stage, bool)     // unknown id → First(), as a lost stage

// JobState: "queued" (Na fila, a job row written by an assignment), "in_stage", "done" (Pronto).
// Job is the board's record of one in-house order item. The order item
// keeps the status (planned, in_production, ready); the job keeps the stage
// and the assignee. A job is written on its first write; an order item
// with no job is queued, or in the first stage when it is in_production.
type Job struct { /* tenant, id, order, orderItem, state, stage StageID, assignee UserID, version */ }
func NewJob(spec JobSpec) (*Job, error)
func (j *Job) Start(l StageList) (Stage, error)          // queued → first stage
func (j *Job) Next(l StageList) (Stage, error)           // ErrLastStage at the last
func (j *Job) Previous(l StageList) (Stage, bool, error) // false: back to Na fila
func (j *Job) Finish(l StageList, ok bool) (Stage, error)
// Finish needs the last stage (ErrNotLastStage). ok → done. Not ok → the
// first stage again; the note is the order's ("Com defeito" needs one, which
// the order domain checks).

// Assignment rules (ADR 0032): assign and unassign need production:assign;
// take needs production:write and a job without assignee
// (ErrAlreadyAssigned); drop needs to be the assignee (ErrNotAssignee).
func (j *Job) Assign(to shared.UserID, by shared.Principal) error
func (j *Job) Take(by shared.Principal) error
func (j *Job) Drop(by shared.Principal) error
// Assign needs a member who holds production:write: a viewer can't be the
// responsável (ErrAssigneeCannotProduce, L5).
```

**Tests (named):**

- `TestNewStageList_Limits`
- `TestNewStageList_InUseCannotGo`
- `TestJob_Moves`
- `TestJob_FinishDefectBackToFirst`
- `TestJob_Assignment` (each rule, each role)

### 1.6 `domain/schedule/capacity.go` (step 6.3)

```go
// Week returns the Monday that starts the week of d. Weeks run Monday to
// Sunday; d is already a day in the store's time zone (ADR 0032).
func Week(d shared.CivilDate) shared.CivilDate

// Queued is one in-house item waiting to start, in queue order (release
// date, then order number, then line position; the caller sorts).
type Queued struct{ Key string; Units int }

// Capacity is what the plan needs: the units the store starts per week
// (Limit ≤ 0 means no limit), today, and the units already started in
// today's week.
type Capacity struct{ Limit int; Today shared.CivilDate; StartedThisWeek int }

// PlanStarts returns each queued item's start day, by Key. Strictly first
// released, first made: an item never starts in a week before the item
// ahead of it. An item that fits the room left in a week starts there:
// today in this week, the Monday in a later one. An item larger than the
// limit starts in the first empty week, takes it whole and spends the rest
// in the next weeks. With no limit every item starts today.
func PlanStarts(c Capacity, queue []Queued) map[string]shared.CivilDate

// WeekLoad is one week of the plan, for the "Semanas" view.
type WeekLoad struct{ Start shared.CivilDate; Used int; Keys []string }
// Loads returns the next n weeks from today's: this week's started units
// plus the queued units that start or run in each week.
func Loads(c Capacity, queue []Queued, n int) []WeekLoad
```

**Tests (named):**

- `TestPlanStarts_NoLimitStartsToday`
- `TestPlanStarts_FitsToday`
- `TestPlanStarts_FullWeekNextMonday`
- `TestPlanStarts_LargerThanLimit`
- `TestPlanStarts_StrictOrder` (a small item behind a large one waits)
- `TestPlanStarts_CancelMovesLaterForward` (same plan without one item)
- `TestWeek_EveryZone` (Sunday 23:30 in Manaus vs Brasília, the caller passes the day)
- `TestLoads_SixWeeks`
- `FuzzPlanStarts` (no start before today; no week over its limit unless one item alone is larger; order kept)

### 1.7 `domain/order` changes (step 6.4)

**Item:**

- `ItemReserved ItemStatus = "reserved"`.
- `StockState` with values `""` (not decided), `StockReserved`, `StockOutOfStock` ("Sem estoque"), `StockNotUsed` (Estoque was off when the order was released).
- `Item` gains `stock StockState` and `startedOn shared.CivilDate` (in-house: the day production started).
- `ItemRecord` gains `Stock` and `StartedOn`. The repository keeps both in `order_item_progress`, not in `order_items`, because `order_items` has a client policy and these are staff data (security review of 6.1, M2).
- `ChosenOption` gains `SplitsStock bool`, copied at order time from the catalog by the existing `Catalog.OrderLines` port.
- `ItemSnapshot.StockChoices() []shared.ChoiceID` returns the choices of options that split stock.

**Lifecycles (`item_status.go`):**

- `stocked = {reserved: [installed]}`.
- `lifecycle(mode, stock)`:
  - `made` for in-house items;
  - `stocked` for a stock item with `stock == StockReserved`;
  - `bought` otherwise (to_order, and stock items not reserved: short, not used, or not decided).
- `isBought` becomes a method of the item: `Bought()` is true for `to_order`, and for `stock` unless `stock == StockReserved`. Purchasing's "A comprar" and every M5 path use `Bought()`, so a short stock item is bought exactly as before.
- `arrived` counts `reserved` (architecture 4.2: "received (or ready / reserved) and checked"). A reserved item needs no check.
- `timing(i)`: a reserved item has `LeadDays: 0`. An in-house item with `startedOn` counts from that day (see `redate`).

**Methods:**

```go
// StockCandidates returns the items whose stock must be decided now: stock
// items not yet decided, in to_buy, of an order that is Purchasable.
// Closed orders have none.
func (o *Order) StockCandidates(beforeDeposit bool) []Item

// SettleStock records what the stock gave an item, on behalf of the store
// (the history entry has no user: "O sistema reservou …"):
//   - an undecided item held → reserved, expected on the release day plus its options' days;
//   - an undecided item not held → stays to_buy, Sem estoque, its lead time as before;
//   - a reserved item no longer held (a change asked more than is
//     available) → to_buy, Sem estoque, expected again from today.
// It returns ErrItemNotFound, ErrInvalidItemMove for an item that is not
// stock or not in one of those states, and ErrOrderClosed.
func (o *Order) SettleStock(item shared.OrderItemID, held bool, today shared.CivilDate, now time.Time) error

// SkipStock marks an undecided stock item as not using stock: Estoque was
// off when its order was released (ADR 0032). No history entry.
func (o *Order) SkipStock(item shared.OrderItemID) error

// WriteOffStock records a defective reserved unit, with a note of 1 to 500
// characters ("O que houve?"), on behalf of by. stillHeld says whether the
// reservation still holds whole after the unit left: then the item stays
// reserved; otherwise it goes to to_buy, Sem estoque, from today. It returns
// ErrInvalidItemMove for an item that is not reserved.
func (o *Order) WriteOffStock(item shared.OrderItemID, note string, stillHeld bool, today shared.CivilDate, now time.Time, by shared.Principal) error

// MadeMove is a move the production board makes on an in-house item:
//   - planned → in_production (start; sets startedOn);
//   - in_production → in_production (a stage move; only a history entry with Stage);
//   - in_production → planned (back to Na fila; clears startedOn);
//   - in_production → ready with a check (a defect lands on in_production and needs Note).
type MadeMove struct {
    Item  shared.OrderItemID
    To    ItemStatus
    Check *Check
    Note  string
    Stage string // the stage's name, for the history ("Ana moveu {item} para {etapa}")
}
func (o *Order) MoveMade(m MadeMove, today shared.CivilDate, now time.Time, by shared.Principal) error

// MovedByProduction reports whether the board drives the item: an in-house
// item while Produção is on, for every move but ready → installed.
func (i Item) MovedByProduction(boardOn bool, to ItemStatus) bool

// ApplyProductionStarts sets the forecast of queued in-house items (planned,
// not started) from the capacity plan: start + production days + options'
// days. It is read-time data (ADR 0032): nothing relies on the stored value.
func (o *Order) ApplyProductionStarts(starts map[shared.OrderItemID]shared.CivilDate)

// Cancel and Change are unchanged; the app layer releases stock after them.
```

- `ErrItemMovedByProduction = errors.New("order: in-house items move through the production board")`.
- `MoveItem` stays as is in the domain. The app layer refuses with `ErrItemMovedByProduction` before it, since the setting is the store's.
- **History** kinds: `stock_reserved`, `out_of_stock`, `stock_defect` (reason), `production_stage` (`Stage`), `alert` (`Alert schedule.Alert`; `By` zero). `HistoryEntry` gains `Stage string` and `Alert schedule.Alert`. A board start, a "Tudo certo" and a "Com defeito" are ordinary `item` moves with `Stage` set.
- The web's wording maps:
  - `stock_reserved` → "O sistema reservou {item} do estoque";
  - `out_of_stock` → "O sistema não achou estoque para {item}";
  - `alert` → "O sistema marcou {item} como Pode atrasar / Atrasada";
  - `production_stage` → "Ana moveu {item} para {etapa}" (or "voltou … para" when the stage is earlier).

**Tests (named):**

- `TestSettleStock_HeldReservesOnReleaseDay`
- `TestSettleStock_ShortStaysBought`
- `TestSettleStock_LostAfterChange`
- `TestSkipStock`
- `TestWriteOffStock_StillHeldAndLost`
- `TestAdvance_ReservedItemsPassAssembly` (every preset)
- `TestAdvance_ShortItemBlocksAssembly`
- `TestMoveMade_Lifecycle`
- `TestMoveMade_DefectNeedsNote`
- `TestMoveMade_RefusesBoughtAndStockItems` (the board can't bypass Compras)
- `TestApplyProductionStarts_OnlyQueued`
- `TestBought_StockByState`
- The existing `TestAdvance_*` and M5 tables still pass.

### 1.8 `domain/purchasing` changes (step 6.9)

- `Item` gains `StockItem shared.StockItemID`. `validate` needs an order or a stock item, never both. A restock line's quantity is 1 to 9999; an order line's stays 1 to 99.
- `LinePending LineStatus = "pending"`: a restock line in "A comprar". `Open()` stays sent or in transit.
- `NewRestockLine(spec)` builds a pending line: no supplier order, a supplier, an item with `StockItem`, and the unit cost the repository copies.
- `SendSpec.Lines` may hold pending restock lines by id (`LineSpec.Pending shared.PurchaseLineID`); `Send` moves them to `sent` on the new supplier order.
- `Receive` of a restock line returns it with its check. The app turns `ok` into stock and `defective` into a replacement pending line, or more quantity on the pending one.
- `CounterLine` accepts a pending restock line received at the counter.
- `RemovePending(line)` cancels a pending line with `CancelRemoved` ("removed"); there is no DELETE grant on `purchase_lines`. Any other status is `ErrLineClosed`.
- A defect on a restock line adds its quantity to the pending line of the same stock item, or writes a new one. The quantity of a pending line is the only line quantity that ever changes.
- Tests:
  - `TestNewRestockLine`
  - `TestSend_WithRestockLines`
  - `TestRemovePending`
  - `TestOrderMessage_RestockLinesNeverCarryClientData` (the M5 fuzz, with restock lines).

### 1.9 `domain/tenancy` (step 6.4)

`Editable.WeeklyCapacity int`: 0 for no limit (the API's `null`), else 1 to 100000; an int keeps `Editable` comparable (field "weeklyCapacity", "Use de 1 a 100000 unidades."). The update keeps the stored value when the request leaves the field out (`UpdateSettingsRequest`).

### 1.10 As built in 6.2–6.4

Where the code differs from 1.4–1.9 above, the code holds:

- **inventory:**
  - `Reservation.Release(now)` takes the time for `closed_at`.
  - `Reservation.WriteOff(level, spec) (Movement, held bool, error)`: another unit takes the defective one's place, so the reservation keeps its quantity while what is on hand still covers every reservation, and is released otherwise (ADR 0032).
  - `Consume(onHand, spec)` builds the consumption itself.
  - `SplitChoices(options, chosen)` keeps the choices of splitting options and gives `ErrChoicesMismatch` its use.
  - The Contagem id is an untyped `shared.ID` on movements.
- **production:**
  - `DefaultStageID()` is a function returning a constant (no package state).
  - `NewStageList(current, in, inUse, ids)` takes a `production.IDSource` (the shape of `appshared.IDGenerator`).
  - Assignment takes facts the app computes with `identity.Allows`: `Assign(to, AssignFacts{CallerMayAssign, TargetMayProduce})`, `Unassign(callerMayAssign)`, `Take(by, mayProduce)`, `Drop(by)`.
  - A new job is version 0; a stored one is 1 or more.
- **schedule:** `Week` counts from a known Monday, since `CivilDate` has no weekday. `PlanStarts` and `Loads` share one planner.
- **order:**
  - `lifecycle(mode, from)`: `reserved` belongs to the stocked lifecycle alone, so `CanMoveItem` and `NextItemMoves` keep their signatures.
  - `MoveMade` refuses any item that is not in-house.
  - A defect on the board restarts the item today.
  - Back in Na fila it counts from the release day.
  - The defect note's message is "Conte o que houve com {item}.".
- **catalog:** `Item.StockSplitting()` gives the splitting option ids of a stock item, and nothing otherwise. `ReplaceSourcing` away from Estoque clears the flags, so a form that echoes the options back is never refused on a hidden one. `RestoreItem` still accepts a stored flag on a non-stock item; only writes check it.
- **order, after review of PR B:**
  - a reserved item whose quantity or stock-splitting choices change comes back undecided, and is reserved again or bought whole when its stock is decided next;
  - `Change` counts a started item from its start day;
  - `MoveMade` never installs;
  - `Restore` refuses `stock_state = reserved` outside reserved or installed, and a start day on a queued item.
- **tenancy:** `WeeklyCapacity int`, where 0 means no limit.

## 2. Migrations (step 6.5)

### 2.1 `0017_inventory.sql`

```sql
CREATE TABLE stock_items (
    tenant_id       uuid NOT NULL REFERENCES tenants,
    id              uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    choice_key      text NOT NULL,              -- domain inventory.KeyOf; '' for no split
    choice_ids      uuid[] NOT NULL DEFAULT '{}',
    min_quantity    int CHECK (min_quantity BETWEEN 0 AND 1000000),
    version         int NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at, updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id), UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, catalog_item_id, choice_key),
    FOREIGN KEY (tenant_id, catalog_item_id) REFERENCES items (tenant_id, id)
);
CREATE TABLE stock_movements (
    tenant_id, id, stock_item_id (composite FK),
    kind       text NOT NULL CHECK (kind IN ('entry','receipt','adjustment','consumption','write_off')),
    quantity   int  NOT NULL CHECK (quantity <> 0 AND quantity BETWEEN -1000000 AND 1000000),
    reason     text CHECK (reason IN ('count','loss','damage','correction')),
    note       text CHECK (char_length(note) <= 500),
    ref        text CHECK (char_length(ref) <= 20),     -- "C-0012" or "P-0231"
    order_id uuid, order_item_id uuid,                  -- order_item_id has no FK: a movement outlives a removed item
    count_id uuid,                                      -- the Contagem that wrote it; the replay's resource (M5)
    by_user uuid, at timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id),
    CHECK ((kind = 'adjustment') = (reason IS NOT NULL)),
    CHECK (kind IN ('entry','receipt') = (quantity > 0) OR kind = 'adjustment')
);
CREATE INDEX stock_movements_tenant_item_idx ON stock_movements (tenant_id, stock_item_id, at DESC, id);
CREATE TABLE stock_reservations (
    tenant_id, id, stock_item_id (composite FK),
    order_id uuid NOT NULL, order_item_id uuid NOT NULL,
    quantity int NOT NULL CHECK (quantity BETWEEN 1 AND 99),
    state text NOT NULL CHECK (state IN ('active','consumed','released')),
    created_at, closed_at timestamptz,
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id)
);
CREATE UNIQUE INDEX stock_reservations_one_active ON stock_reservations (tenant_id, order_item_id) WHERE state = 'active';
CREATE INDEX stock_reservations_tenant_item_idx ON stock_reservations (tenant_id, stock_item_id) WHERE state = 'active';

ALTER TABLE customization_options ADD COLUMN splits_stock boolean NOT NULL DEFAULT false;
GRANT UPDATE (splits_stock) ON customization_options TO encomendo_app;

ALTER TABLE order_items
    DROP CONSTRAINT order_items_status_check, ADD CONSTRAINT … ('reserved' added),
    DROP the mode/status CHECK, ADD it with: stock items may also be 'reserved';
-- Staff and worker data about an item's progress, kept out of order_items,
-- which has a client policy (security review of 6.1, M2). 0018 adds started_on.
CREATE TABLE order_item_progress (
    tenant_id uuid NOT NULL, order_item_id uuid NOT NULL,
    stock_state text CHECK (stock_state IN ('reserved','out_of_stock','not_used')),
    PRIMARY KEY (tenant_id, order_item_id),
    FOREIGN KEY (tenant_id, order_item_id) REFERENCES order_items (tenant_id, id) ON DELETE CASCADE
);
-- system_or_staff (0019 creates the helper; 0017 uses staff_only and 0019 widens it);
-- no client policy. Grants: SELECT, INSERT, UPDATE (stock_state, started_on, updated_at).
-- The domain keeps "reserved only with stock_state reserved", since a CHECK can't span the two tables.
-- The snapshot jsonb gains splitsStock per option: no DDL.

ALTER TABLE purchase_lines
    ADD COLUMN stock_item_id uuid,
    FOREIGN KEY (tenant_id, stock_item_id) REFERENCES stock_items (tenant_id, id),
    status CHECK gains 'pending',
    -- exactly one of: an order (order_id; order_item_id may be null once removed, ADR 0031) or a stock item
    CHECK ((order_id IS NULL) <> (stock_item_id IS NULL)),
    CHECK (status <> 'pending' OR (stock_item_id IS NOT NULL AND supplier_order_id IS NULL)),
    quantity CHECK widened to 1..9999 for restock lines only;
CREATE UNIQUE INDEX purchase_lines_one_pending_restock ON purchase_lines (tenant_id, stock_item_id) WHERE status = 'pending';
GRANT UPDATE (quantity) ON purchase_lines TO encomendo_app;
-- A trigger refuses a quantity change unless OLD.status = 'pending' (L6):
-- a sent line's quantity is what the supplier was asked for.
-- cancel_reason CHECK gains 'removed'.

-- history kinds: stock_reserved, out_of_stock, stock_defect.
```

- **RLS:** `stock_items`, `stock_movements` and `stock_reservations` get `ENABLE` and `FORCE`, and the `staff_only` policy (tenant and a user set, ADR 0024). No client policy and no audit trigger.
- **Grants:**
  - `stock_items`: `SELECT, INSERT`, plus `UPDATE (min_quantity, version, updated_at)`;
  - `stock_movements`: `SELECT, INSERT` only, so it is append-only by grants;
  - `stock_reservations`: `SELECT, INSERT`, plus `UPDATE (state, closed_at)`. No `DELETE` anywhere.
- **The repository's purchase-line cost:** a restock line copies `cost_cents` from `supplier_items` for (item, supplier) in SQL, as M5 copies from the order's sourcing, so an admin never sends a cost.

### 2.2 `0018_production.sql`

```sql
CREATE TABLE production_stages (            -- the store's list; no rows = DefaultStages()
    tenant_id, id uuid, position int NOT NULL CHECK (position BETWEEN 1 AND 10),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    PRIMARY KEY (tenant_id, id), UNIQUE (tenant_id, position) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE production_stage_lists (tenant_id uuid PRIMARY KEY REFERENCES tenants, version int NOT NULL);
CREATE TABLE production_jobs (
    tenant_id, id, order_id, order_item_id uuid NOT NULL,
    state text NOT NULL CHECK (state IN ('queued','in_stage','done')),
    stage_id uuid,                            -- no FK: DefaultStageID has no row
    assignee uuid,                            -- a member; checked in the app (Members port)
    version int NOT NULL DEFAULT 1,
    UNIQUE (tenant_id, order_item_id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id),
    FOREIGN KEY (tenant_id, order_item_id) REFERENCES order_items (tenant_id, id) ON DELETE CASCADE,
    CHECK ((state = 'in_stage') = (stage_id IS NOT NULL))
);
ALTER TABLE tenant_settings ADD COLUMN weekly_capacity int CHECK (weekly_capacity BETWEEN 1 AND 100000);
GRANT UPDATE (weekly_capacity) ON tenant_settings TO encomendo_app;
ALTER TABLE order_item_progress ADD COLUMN started_on date;
-- history kinds: production_stage.
```

- **RLS:** `production_stages`, `production_stage_lists` and `production_jobs` are staff-only (an assignee is a staff member). `weekly_capacity` is a tenant setting under `tenant_isolation`, because the order context reads it, in M7 for the store page too.
- **Grants:**
  - stages: `SELECT, INSERT, DELETE` (a list is replaced whole);
  - `production_stage_lists`: `SELECT, INSERT, UPDATE (version, updated_at)`;
  - jobs: `SELECT, INSERT`, plus `UPDATE (state, stage_id, assignee, version, updated_at)`.
  - A unique violation on `production_jobs (tenant_id, order_item_id)`, two first writes racing with `version: 0`, is `version_conflict`, and so is `version: 0` when a row exists (L8).

### 2.3 `0019_worker.sql`

The role is created outside migrations: by `deploy/postgres/init.sql` for new databases, and by hand in an existing production database (`deploy/README.md`). The migration fails when the role is missing, which is the point: the worker can't run without it.

```sql
-- The daily check's state, written in each store's own scope by encomendo_app.
CREATE TABLE daily_checks (tenant_id uuid PRIMARY KEY REFERENCES tenants, checked_on date NOT NULL, updated_at …);
CREATE TABLE order_alert_marks (               -- an alert noted in the history and still on
    tenant_id, order_item_id uuid, kind text CHECK (kind IN ('at_risk','late')), since date NOT NULL,
    PRIMARY KEY (tenant_id, order_item_id, kind),
    FOREIGN KEY (tenant_id, order_item_id) REFERENCES order_items (tenant_id, id) ON DELETE CASCADE
);
-- current_is_system() joins the RLS helpers; see 1.1.
-- Both tables use system_or_staff, not tenant_isolation, so a store page scope
-- reads and writes neither (security review of 6.1, M1). order_item_progress
-- moves from staff_only to system_or_staff here. No client policy anywhere.
GRANT SELECT, INSERT, UPDATE (checked_on, updated_at) ON daily_checks TO encomendo_app;
GRANT SELECT, INSERT, DELETE ON order_alert_marks TO encomendo_app;

-- The platform role lists stores and nothing else.
GRANT USAGE ON SCHEMA public TO encomendo_platform;
GRANT SELECT (id, status) ON tenants TO encomendo_platform;
GRANT SELECT (tenant_id, time_zone) ON tenant_settings TO encomendo_platform;
GRANT SELECT (tenant_id, checked_on) ON daily_checks TO encomendo_platform;
CREATE POLICY platform_list ON tenants         FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON tenant_settings FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON daily_checks    FOR SELECT TO encomendo_platform USING (true);
ALTER ROLE encomendo_platform SET default_transaction_read_only = on;   -- L7
-- history kinds: alert.
```

`order_alert_marks` holds "Pode atrasar" state, so it never gets a client policy. M7's client views never read it (hand-off).

**As built in 6.5:**
- `current_is_system()` is in 0017, with `order_item_progress`, since that table already needs it. 0019 holds the worker's own tables.
- The TxManager sets `app.system` (`'on'` or `''`) on every transaction, and `appshared.Scope.System` exists from 6.5, as Validate requires. `authz.WithPrincipal` and `RequireSystem` come in 6.12.
- `ALTER ROLE encomendo_platform SET default_transaction_read_only` sits with the role's creation (`deploy/postgres`), because `encomendo_owner` cannot alter roles.
- `order_items`: the stock lifecycle check is `order_items_mode_status_check`.
- `purchase_lines`:
  - `purchase_lines_check1` becomes `purchase_lines_counter_check`, which also allows pending and cancelled lines without a pedido de compra;
  - the quantity bound is 9999 for restock lines only;
  - `cancel_reason` gains `removed`;
  - the pending-only trigger guards the quantity, the pedido de compra and the position.

**RLS and integration tests (named):**

- `TestRLS_<table>` for every new table, with the staff-only sixth case for the stock and production tables;
- `TestStockMovements_AppendOnly`;
- `TestPurchaseLines_OrderXorStock`;
- `TestStockReservations_OneActive`;
- `TestPlatformRole_ListsStoresOnly` (it can't read `orders`, `order_items`, `stock_items` or `customers`, and can't write anywhere);
- `TestSystemOrStaff_StorePageScopeSeesNothing`: a store page scope reads and writes zero rows of `order_alert_marks`, `daily_checks` and `order_item_progress`, while the system scope can;
- `TestSystemScope_ReadsNoStaffOnlyTable`;
- `TestPlatformPolicies` (M4): exactly three `platform_list` policies, each `roles = {encomendo_platform}`, `cmd = SELECT`, `qual = true`, and no other policy names that role. `TestPolicies_OnlyTheListedExtrasWidenReads` leaves these three out by name and role only, and the new `system_or_staff` policies by their exact qual.

## 3. Application layer

### 3.1 `app/order` (step 6.6)

**`StoreFacts` gains** `StockEnabled`, `ProductionEnabled` and `WeeklyCapacity int` (0 = no limit), all from tenancy settings through the existing `Store` port.

**The new driven port, in `ports.go`** (architecture 4.3 names it):

```go
// StockReserver holds stock for order items (adapter/inproc/stock_reserver.go
// over app/inventory; ADR 0032). Every method joins the caller's
// transaction. Hold, Consume and WriteOff lock the stock items they touch,
// so two orders never hold the same unit; Available takes no lock, so a
// quote never makes a real reservation wait. It acts for an order write: it needs the caller's
// order:write, never inventory:adjust.
type StockReserver interface {
    // Available reports, per request in order, whether its whole quantity
    // is available now; requests of the same stock item count together.
    // Nothing is held (the quote's "pronto hoje").
    Available(ctx context.Context, reqs []StockRequest) ([]bool, error)
    // Hold makes the order's active reservations exactly holds: a
    // reservation of an item not in holds is released; one with the same
    // stock item and quantity is kept; any other is made again, whole or
    // not at all. It answers per hold, in order, whether it is held.
    Hold(ctx context.Context, order shared.OrderID, holds []StockRequest) ([]bool, error)
    // Consume turns the active reservations of items into consumption
    // movements, with ref the order number. An item with none is skipped.
    Consume(ctx context.Context, order shared.OrderID, items []shared.OrderItemID, ref string) error
    // WriteOff writes one unit of the item's reservation off (note, ref)
    // and reports whether the reservation still holds whole; when it does
    // not, it was released.
    WriteOff(ctx context.Context, order shared.OrderID, item shared.OrderItemID, note, ref string) (bool, error)
}

// StockRequest is one order item's ask: its catalog item, the choices that
// split its stock (from the order's snapshot) and its quantity.
type StockRequest struct {
    Item        shared.OrderItemID
    CatalogItem shared.ItemID
    Choices     []shared.ChoiceID
    Quantity    int
}
```

`Deps` gains `Stock StockReserver`, which is required. Tests use `fake.StockReserver`, with counts per key and the same contract.

**`stockSync`, in `stock.go`.** It is called by `save` (every write, the `eachOrder` writes of `ForPurchasing` and `ForProduction` included) and after `Insert`, before the order is stored, when the order holds a stock item now or held one before the write:

1. **A cancelled order:** `Hold(order, nil)` releases everything.
2. **An order moving into `handed_over`:** `Consume` every item still `reserved`.
3. **Otherwise:**
   - holds = every `reserved` item, plus the `StockCandidates`;
   - with Estoque off, the candidates get `SkipStock` and are not asked;
   - `Hold(order, holds)`, then `SettleStock` for each answer that changes something.
4. `MoveItem` of a `reserved` item to `installed` calls `Consume` for it.

`WriteOffStock` is a new use case, `RecordStockDefect(ctx, ItemNoteInput)`, which needs `order:manage` ("Com defeito" on a reserved item, Dono and Admin). It calls `WriteOff` first, then the domain.

**`ForProduction`, in `production.go`.** A second driving port, like `ForPurchasing`, called by app/production through `adapter/inproc/production_orders.go`:

```go
type ForProduction interface {
    // Production is the board as orders know it (order:read): every
    // in-house item planned, in_production or ready of an open purchasable
    // order, with its order number, name, quantity, options, arrival limit,
    // forecast, alerts, status, startedOn and release date, in queue order;
    // plus the capacity, today, the week start and the units started this
    // week. Truncated past 500 active orders, as Hoje.
    Production(ctx context.Context) (ProductionView, error)
    // MoveMade applies board moves (production:write), each order loaded
    // once at its current version; a concurrent write is a version
    // conflict for the whole call. It publishes order.item_moved.
    MoveMade(ctx context.Context, moves []MadeMoveInput) error
}
```

**`MoveItem` with Produção on:** a move of an in-house item other than `ready → installed` is `order.ErrItemMovedByProduction`. `NextMoves` in the view follows: only `installed` once ready.

**The in-house forecast, in `plan.go`.** `s.plan(ctx, w) (map[shared.OrderItemID]shared.CivilDate, error)` returns nothing while Produção is off or the capacity is unset (the M4 dates stand). Otherwise it reads:

- `Repository.InHouseQueue(ctx, tenant, beforeDeposit)`: planned in-house items of open, purchasable orders, sorted by the day the order became purchasable (`release_date`, else its creation day for a store that buys before the deposit), then number, then line and item position;
- `Repository.StartedUnits(ctx, tenant, from, to)`: the units of in-house items with `started_on` in this week, closed orders included.

It then calls `schedule.PlanStarts`. `Get`, `List` (alert filter), `Today`, `Quote`, `ForPurchasing`, `ForProduction` and the writes' answers apply it with `o.ApplyProductionStarts` before mapping. `Quote` appends the new order's in-house items at the end of the queue.

**`ForSchedule`, in `alerts.go`.** The worker's use case through app/schedule:

```go
type ForSchedule interface {
    // MarkAlerts compares the store's alerts today with the marks the
    // history already has, in one transaction: an alert that is new gets a
    // mark and an "alert" history entry with no user; a mark whose alert
    // cleared goes. It touches no order's version. Only the system
    // principal may call it (authz.RequireSystem).
    MarkAlerts(ctx context.Context) (MarkResult, error)
}
```

The `Repository` gains:

- `InHouseQueue` and `StartedUnits`;
- `ActiveAll(ctx, tenant)`: every open order, paged inside the repository, with no 500 cap, for the worker;
- `AlertMarks(ctx, tenant)`;
- `PutAlertMarks(ctx, tenant, add, remove []AlertMark)`;
- `AddHistory(ctx, tenant, entries []OrderHistory)`, which writes history without an order update.

`ActiveAll`, `AlertMarks`, `PutAlertMarks` and `AddHistory` check `hasSystem(ctx)`. `ActiveAll` is its own query, which reads the item's `promised_date` and progress through the system tier rather than `ByID`, whose sourcing comes back empty without a user. `TestMarkAlerts_SameAsStaffAlerts` checks that the marks equal staff `Alerts` on a fixture with a promised date, a started in-house item and a reserved item (L3).

**Tests (named), with fakes:**

- `TestStock_ReservesOnEveryReleasePath` (deposit, owner release, leaving draft with the setting on)
- `TestStock_NothingForDraftOrQuote`
- `TestStock_VoidThenPayAgainHoldsOnce`
- `TestStock_ShortItemGoesToBuy`
- `TestStock_EstoqueOffSkips`
- `TestStock_CancelReleases`
- `TestStock_ChangeReholds`
- `TestStock_InstallConsumes`
- `TestStock_HandoverConsumesTheRest`
- `TestStock_RollsBackWithTheOrder`
- `TestRecordStockDefect`
- `TestMoveItem_InHouseRefusedWhileProductionOn`
- `TestForProduction_RequiresPermission`
- `TestForProduction_MoveMadeJoinsTx`
- `TestPlan_NoCapacityKeepsM4Dates`
- `TestPlan_CancelMovesLaterForward`
- `TestQuote_NewOrderQueuesLast`
- `TestQuote_StockAvailableIsToday`
- `TestMarkAlerts_EntryOnce`
- `TestMarkAlerts_ClearsAndComesBack`
- `TestMarkAlerts_SystemOnly`

### 3.2 `app/inventory` (step 6.7)

```go
type UseCases interface {
    Stock(ctx, f StockFilter) (StockView, error)                 // order:read; "Revise o estoque" included
    Movements(ctx, id shared.StockItemID, p shared.PageRequest) (shared.Page[MovementView], error) // order:read
    Entry(ctx, in EntryInput) (StockItemView, error)             // inventory:adjust, Idempotency-Key
    Adjust(ctx, in AdjustInput) (StockItemView, error)           // inventory:adjust, version
    Count(ctx, in CountInput) (CountView, error)                 // inventory:adjust, Idempotency-Key, versions
    SetMinimum(ctx, in MinimumInput) (StockItemView, error)      // inventory:adjust, version
    Today(ctx) (TodayView, error)                                // inventory:adjust; low stock
}
// ForOrders is the surface stock_reserver.go wraps: Available (order:read,
// since every role's order reads ask it; review of milestone 6), and Hold,
// Consume, WriteOff (order:write). ForPurchasing is the one purchasing_stock.go
// wraps (purchase:write or receiving:write): Item (facts and main supplier),
// Suggest (minimum − available, at least 1), Accepts (a catalog item and
// choices that may go into stock), Receive (a receipt movement, creating
// the stock item when it is new).
```

- **Ports:**
  - `Repository`: stock items, levels under `FOR UPDATE`, movements, reservations, staff names;
  - `Catalog`: items by id, with name, mode, archived, options with their flags and labels, and main supplier, over app/catalog;
  - `Store` (`StockEnabled`, the day);
  - `appshared.Idempotency`, `TxManager`, `Clock`, `IDs`.
- **Idempotency:** every use case calls `authz.Require` before `Recall`, so a replay by someone who lost `inventory:adjust` is 403 (`TestEntry_ReplayAfterLosingPermission`). `Count` gives every movement it writes one `count_id`, which the key remembers; a replay answers the items de estoque that count adjusted, as they are now (M5). `Adjust` has no key: it sets an absolute quantity at a version, so a retry is a `version_conflict`, never a double adjustment.
- **Estoque off:** every `UseCases` method answers `ErrStockDisabled`, and `ForPurchasing` refuses `Receive`. `ForOrders` works in every state, because app/order decides what to ask and existing reservations must end normally.
- **Tests (named):**
  - `TestInventory_Permissions` (each role, each method)
  - `TestInventory_DisabledRefuses`
  - `TestEntry_CreatesStockItemOnce`
  - `TestEntry_Replay`
  - `TestAdjust_BelowReserved`
  - `TestCount_ConflictWhenMoved`
  - `TestHold_ExactKeyOnly`
  - `TestHold_KeepsSameReleasesGone`
  - `TestWriteOff_LastUnitReleases`
  - `TestStock_ReviseWhenFlagsChanged`
  - `TestToday_LowStock`

### 3.3 `app/production` (step 6.8)

```go
type UseCases interface {
    Board(ctx, mine bool) (BoardView, error)                    // order:read
    Weeks(ctx) (WeeksView, error)                               // order:read; 6 weeks
    Start, Next, Previous(ctx, in JobInput) (JobView, error)    // production:write; JobInput{OrderItem, Version (0 when no job)}
    Finish(ctx, in FinishInput) (JobView, error)                // production:write; check, note
    Assign(ctx, in AssignInput) (JobView, error)                // production:assign; nil to unassign
    Take, Drop(ctx, in JobInput) (JobView, error)               // production:write
    Stages(ctx) (StageListView, error)                          // order:read
    SetStages(ctx, in StagesInput) (StageListView, error)       // settings:write, version
    Today(ctx) (TodayView, error)                               // order:read; units used of the capacity
    OrderJobs(ctx, order shared.OrderID) ([]JobView, error)     // order:read; the order screen's stages
}
```

The order screen reads its in-house items' stages from `OrderJobs` (`GET /admin/production/orders/{orderId}/jobs`), beside the order, as it reads purchasing's lines. The order view never carries a stage, because orders never read production (L9).

- **Ports:**
  - `Orders` (`ForProduction` through inproc);
  - `Repository` (stage list, jobs by order item, jobs in a stage);
  - `Members` (names, and "is a member of this store", over app/tenancy);
  - `Store` (`ProductionEnabled`);
  - `TxManager`, `Clock`, `IDs`.
- **Every move** loads or makes the job, applies the domain move, calls `Orders.MoveMade` in the same transaction, and saves the job.
- **Produção off:** every method answers `ErrProductionDisabled`.
- **Tests (named):**
  - `TestProduction_Permissions`
  - `TestProduction_DisabledRefuses`
  - `TestStart_WritesJobAndMovesItem`
  - `TestFinish_DefectNeedsNote`
  - `TestPrevious_FromFirstBackToQueue`
  - `TestSetStages_InUseRefused`
  - `TestWeeks_MatchesOrderForecast`
  - `TestTake_AlreadyAssigned`
  - `TestJob_VersionConflict`

### 3.4 `app/purchasing` changes (step 6.9)

- `Stock` port: `Item`, `Suggest`, `Accepts`, `Receive`.
- `AddRestockLine(ctx, in RestockInput) (RestockLineView, error)` (purchase:write, Idempotency-Key). It refuses:
  - with no main supplier: `ErrNoMainSupplier` (`409 no_main_supplier`);
  - when one is already pending for the stock item: `ErrRestockPending` (`409 restock_pending`).
- `RemoveRestockLine(ctx, id)` cancels the line (`removed`).
- A replay of `AddRestockLine` answers the line as it is now while it is pending, and `409 line_closed` once it was removed or sent.
- `ToBuy`, `Preview`, `Send`, `ToReceive` and `Receive` take restock lines.
- A receipt entry's `KeepInStock` is allowed only for a line with a notice and an item `Stock.Accepts` takes, else `ErrCannotKeepInStock` (`409 cannot_keep_in_stock`). It writes the receipt movement, and for `item_changed` moves the order item back to `to_buy` as "Marcar como resolvido" does.
- Tests:
  - `TestAddRestockLine_*`
  - `TestSend_MixesRestockAndOrderLines`
  - `TestReceive_RestockOkAddsStock`
  - `TestReceive_RestockDefectReplaces`
  - `TestReceive_KeepInStock`
  - the M5 message tests through the use case with restock lines.

### 3.5 `app/schedule` and `authz` (step 6.12)

- `authz.RequireSystem(ctx) (shared.Principal, error)` accepts only an `AudienceSystem` principal whose scope is exactly `{TenantID: p.TenantID(), System: true}`, the principal's own tenant compared (`TestRequireSystem_ScopeOfAnotherTenant`, L2). `WithPrincipal` gives a system principal that scope. `Require` and `RequireUser` already refuse it (audience).
- `app/schedule.CheckStore(ctx) (CheckResult, error)`:
  - it calls `RequireSystem`;
  - in one transaction it reads the store's day and hour, and skips before 06:00 local or when `daily_checks.checked_on` is today;
  - otherwise it calls `Alerts.MarkAlerts` (the `ForSchedule` port through inproc) and stores today.
- Tests: `TestCheckStore_OncePerLocalDay`, `TestCheckStore_Before6Skips`, `TestCheckStore_RequiresSystem`, `TestRequireSystem_*`.

### 3.6 As built in 6.12

- **`ForSchedule` became `apporder.AlertChecker`**, a small type apart from `Service`. It runs only for the system principal. Its ports are an `AlertStore` (the order repository's `Active`, the queue reads, and the marks and history, which need the system scope), the workflow versions and the store's facts.
  - The worker cannot build the whole order service: the service needs the photo store, mail and token keys, and its other contexts' reads ask for a staff caller.
  - The capacity plan and the restore are shared functions (`applyPlanWith`, `restoreWith`), so the check dates in-house items as staff see them.
- **`app/schedule.Checker.CheckStore`** runs once per local day from `CheckHour` (06:00). It records the day in the same transaction as the marks, so a failed check runs again on the next wake.
- **`apptenancy.Defaults`** answers `StoreDefaults` alone, over the stores repository. The worker uses it instead of the whole tenancy service.
- **`authz.WithPrincipal`** gives a system principal `{TenantID, System: true}`. **`authz.RequireSystem`** checks the audience, the store and the exact scope.
- **`cmd/worker`:**
  - two pools (`DATABASE_URL`, `PLATFORM_DATABASE_URL`) and Redis for the workflow cache;
  - `WORKER_INTERVAL` (1h by default, at least 1m);
  - `postgres.PlatformStores` lists the active stores;
  - each due store is checked in its own system scope, and a failure or a panic in one store is logged without stopping the others;
  - at startup it refuses a pool that is not connected as its own role (`encomendo_app`, `encomendo_platform`), and it logs how many stores each round listed.
- **Stock the worker cannot read** (security review of 6.12, N3). With Estoque on, the check passes over a stock item whose stock is not decided yet, which only a released order from before Estoque was wired has. Staff date such an item from the shelf through the stock's reads, which ask for a staff caller. The item's date settles when it is decided, and the next check marks it then.
- **Accepted from the same review:**
  - Only `authz.WithPrincipal` sets `Scope.System`. This is held by review and grep, not by a guard test (N1).
  - A store suspended between the list and its check is still checked once. The check writes only marks and staff-only history (N4).
- **Deploy:** the `/worker` binary is in the API image, with a `worker` service in `docker-compose.yml` (and so in the dev stack) and in `docker-compose.prod.yml`.

## 4. Adapters

### 4.1 `adapter/postgres` (step 6.10)

- `inventory_repo.go`:
  - levels with `Raw` (`SUM(quantity)` and `SUM` of active reservations) after `SELECT … FOR UPDATE` on `stock_items`;
  - `stock_items.version` bumps on every movement;
  - the reservation's unique index becomes a conflict.
- `production_repo.go`.
- `purchasing_repo.go`: restock lines, with the pending unique index mapped to `ErrRestockPending`.
- `order_repo.go` / `order_queries.go`: `stock_state`, `started_on`, `InHouseQueue`, `StartedUnits`, `ActiveAll`, the alert marks and `AddHistory`.
- `tenancy_repo.go`: `weekly_capacity`.
- `catalog_repo.go`: `splits_stock`.
- `platform_stores.go`: a repository over a second `*gorm.DB` (the platform DSN) with one query, the active stores with their time zone and last check.
- **Contract suites:**
  - `test/contract/inventory_repo_test.go`, `stock_reserver_test.go` (fake and inproc over a real app/inventory with fakes, then Postgres) and `production_repo_test.go`;
  - the order repository suite gains the queue order and the marks;
  - the purchasing suite gains restock lines.
- **Integration:** `TestHold_ConcurrentLastUnit` runs two transactions: one holds and the other falls short.

### 4.2 `adapter/inproc` (steps 6.6, 6.11)

- `stock_reserver.go`: `apporder.StockReserver` over `appinventory.ForOrders`.
- `production_orders.go`: `appproduction.Orders` over `apporder.ForProduction`.
- `purchasing_stock.go`: `apppurchasing.Stock` over `appinventory.ForPurchasing`.
- `inventory_catalog.go`: `appinventory.Catalog` over app/catalog's queries.
- `production_members.go`: `appproduction.Members` over tenancy.
- `schedule_alerts.go`: `appschedule.Alerts` over `apporder.ForSchedule`.
- `store_defaults.go` gains the three settings.

Every adapter only translates. The caller's context goes through unchanged.

### 4.3 Wiring

- **`cmd/api/main.go` (6.11)** builds app/inventory before app/order, so the order service gets the reserver, then production and purchasing over the order service.
- **`cmd/worker/main.go` (6.12):**
  - two pools: `DATABASE_URL` (`encomendo_app`) and `PLATFORM_DATABASE_URL` (`encomendo_platform`);
  - the same app/order (with the reserver) and app/schedule;
  - an hourly loop with context cancellation on SIGTERM;
  - per due store: `authz.WithPrincipal(ctx, system(tenant))` then `CheckStore`;
  - slog, one line per store checked, with tenant id only;
  - a failure in one store is logged and the next store goes on.

### 4.4 Deploy (step 6.12)

- `deploy/api.Dockerfile` builds `/app/api` and `/app/worker`.
- A `worker` service (`command: ["/app/worker"]`) in `docker-compose.yml`, `docker-compose.dev.yml` (air or `go run`) and `docker-compose.prod.yml`, with `PLATFORM_DATABASE_URL`, depending on `migrate`.
- `deploy/postgres/init.sql` creates `encomendo_platform LOGIN PASSWORD 'encomendo_platform_dev' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT`, and `init-prod.sh` takes `ENCOMENDO_PLATFORM_PASSWORD` and fails when it is unset, never falling back to the dev password (L7).
- `deploy/README.md` gives the one-time command for an existing database:

  ```sql
  CREATE ROLE encomendo_platform LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
  GRANT CONNECT ON DATABASE encomendo TO encomendo_platform;
  ```

  It is run before the release with `0019`.
- `prod.env.example` gains the password.

## 5. HTTP (steps 6.1, 6.11)

| Operation | Route | Permission | Notes |
| --- | --- | --- | --- |
| `listStock` | `GET /admin/inventory/stock?q=&low=` | `order:read` | with `review` |
| `listStockMovements` | `GET /admin/inventory/stock/{stockItemId}/movements` | `order:read` | paged, newest first |
| `recordStockEntry` | `POST /admin/inventory/entries` | `inventory:adjust` | `Idempotency-Key`, 201 |
| `adjustStock` | `POST /admin/inventory/stock/{stockItemId}/adjustments` | `inventory:adjust` | version |
| `setStockMinimum` | `PUT /admin/inventory/stock/{stockItemId}/minimum` | `inventory:adjust` | version |
| `recordStockCount` | `POST /admin/inventory/counts` | `inventory:adjust` | `Idempotency-Key`, versions |
| `getInventoryToday` | `GET /admin/inventory/today` | `inventory:adjust` | |
| `getProductionBoard` | `GET /admin/production/board?mine=` | `order:read` | |
| `getProductionWeeks` | `GET /admin/production/weeks` | `order:read` | |
| `startProductionJob` | `POST /admin/production/jobs/{orderItemId}/start` | `production:write` | version (0 = no job yet) |
| `nextProductionStage` | `POST …/{orderItemId}/next-stage` | `production:write` | |
| `previousProductionStage` | `POST …/{orderItemId}/previous-stage` | `production:write` | |
| `finishProductionJob` | `POST …/{orderItemId}/finish` | `production:write` | check, note |
| `assignProductionJob` | `PUT …/{orderItemId}/assignee` | `production:assign` | `userId` or null |
| `takeProductionJob` | `POST …/{orderItemId}/take` | `production:write` | |
| `dropProductionJob` | `POST …/{orderItemId}/drop` | `production:write` | |
| `getProductionStages` | `GET /admin/production/stages` | `order:read` | |
| `setProductionStages` | `PUT /admin/production/stages` | `settings:write` | version |
| `getProductionToday` | `GET /admin/production/today` | `order:read` | |
| `getOrderProductionJobs` | `GET /admin/production/orders/{orderId}/jobs` | `order:read` | the order screen's stages |
| `addRestockLine` | `POST /admin/purchasing/restock-lines` | `purchase:write` | `Idempotency-Key`, 201 |
| `removeRestockLine` | `DELETE /admin/purchasing/restock-lines/{lineId}` | `purchase:write` | 204 |
| `recordStockDefect` | `POST /admin/orders/{orderId}/items/{itemId}/stock-defect` | `order:manage` | note, version |

Changed operations:

- `getToBuy`: `restockLines` per supplier.
- `send` and `preview`: `restockLineIds`.
- `getToReceive`: `restockLines` per group and `restockToBuy`, with `ToReceiveRestockLine`; a notice line carries `notice` and `keepInStockAllowed`.
- `getSupplierOrder`: `restockLines` (`PurchaseRestockLine`).
- `recordReceipt`: `keepInStock`; the answer has `restockEntries` and `toStock`.

Restock lines always have schemas of their own, so no order field of an existing schema became optional and the M5 screens' types are unchanged.
- `getSettings` and `updateSettings`: `weeklyCapacity`.
- Item `options[].splitsStock`.
- Order item: `reserved` and `stockState`. Stages come from `getOrderProductionJobs`.
- History kinds.
- `moveOrderItem`: `409 item_moved_by_production`.

**Problem codes added:**

- `stock_disabled` and `production_disabled` (409; the store has the feature off);
- `not_enough_stock` (409; an exit beyond what is on hand);
- `stock_moved` (409; Contagem, with `references` to the moved stock items);
- `stage_in_use` (409);
- `already_assigned`, `not_assignee`, `last_stage`, `not_last_stage` (409);
- `item_moved_by_production` (409);
- `restock_pending`, `no_main_supplier`, `cannot_keep_in_stock` (409).

Validation stays `400 invalid` with field errors in the design document's wording.

**Visibility tests (6.11):** `TestTrackingView_NoStockOrProductionFields`, with `stockState`, a stage, an assignee or a reservation; `TestRestockLine_CostOwnerOnly`, on `getToBuy` and on `getSupplierOrder` lines; `TestHistory_AlertKindStaffOnly` (staff read only, as all history).

**API e2e (6.11):**

- `TestInventory_DepositReservesAndInstallConsumes`
- `TestInventory_ShortItemGoesToCompras`
- `TestInventory_RestockReceivedIntoStock`
- `TestProduction_BoardToMontagem`
- `TestMixedOrder_DeliveryFromSlowestItem` (the "Done when" order).

## 6. Web (steps 6.14–6.18)

### 6.1 `packages/api`

- `inventory.ts`: `listStock`, `stockMovements`, `recordEntry`, `adjustStock`, `setMinimum`, `recordCount`, `inventoryToday`.
- `production.ts`: `productionBoard`, `productionWeeks`, `startJob`, `nextStage`, `previousStage`, `finishJob`, `assignJob`, `takeJob`, `dropJob`, `productionStages`, `setProductionStages`, `productionToday`, `orderProductionJobs`.
- `purchasing.ts`: `addRestockLine`, `removeRestockLine`, and the new fields.
- `orders.ts`: `recordStockDefect`.
- `settings`: `weeklyCapacity`.
- The problem codes above map to the wording.
- MSW handlers from the contract.

### 6.2 Admin

- `features/estoque/`:
  - `EstoquePage.vue` (tabs Itens, Contagem);
  - `StockList.vue`, `EntrySheet.vue`, `AdjustStockSheet.vue`, `MovementsSheet.vue`, `MinimumSheet.vue`, `RestockSheet.vue`;
  - `CountPage.vue` (workshop sizes).
- `features/producao/`:
  - `ProducaoPage.vue` (tabs Quadro, Semanas);
  - `ProductionBoard.vue` (columns on desktop; one column with tabs at ≤ 600 px);
  - `JobCard.vue`, `DefectSheet.vue`, `AssigneeSheet.vue`, `WeeksView.vue`.
- `features/settings/`: `WeeklyCapacityField.vue`, `StagesEditor.vue`.
- The menu shows Produção and Estoque by setting, Produção for every role and Estoque for every role, read-only without `inventory:adjust`.
- Changes in `catalogo` (`splitsStock`), `compras` (restock lines, `keepInStock`), `pedidos` (reserved, Sem estoque, stage, "Com defeito" on a reserved item, the history kinds) and `hoje` (the two entries).

### 6.3 Web tests

- Unit tests for each component and each error mapping.
- Playwright on MSW: `estoque.mock.spec.ts`, `producao.mock.spec.ts`, at desktop and 390 × 844.
- Real stack (6.18): `estoque.spec.ts`, `producao.spec.ts`, `phone-estoque-producao.spec.ts`, and `mixed-order.spec.ts` for the "Done when" order.

## 7. Hand-offs

- **M7, stock dates on the store page.**
  - Every stock table is staff-only, so a store page scope reads no level.
  - The Monte o seu preview needs an availability read that answers yes or no for the cart's own quantity only, never a count, with a rate limit, because a yes/no answer over quantities is a count oracle up to 99.
  - It must take no lock (`Available` takes none).
  - It is built as a `SECURITY DEFINER` function or a narrow `ForStorefront` read in app/inventory, under a reviewed scope.
- **M7, placing an order on the store page with "Liberar compras antes do sinal" on.** If the order starts past draft, `stockSync` runs. That can't work in a store page scope: the stock tables are staff-only, `Insert` needs a staff user, and the reserver needs `order:write`. M7 decides how a store page order reserves: at the deposit recorded by staff, or through a system-scoped step.
- **M7, client projections:**
  - **never read `order_status_history`.** Every kind there is staff wording; `alert`, `stock_*`, stage moves, `promised_date` and `backup_supplier` are internal;
  - never read `order_item_progress`, `order_alert_marks` or `production_jobs`;
  - store page settings and catalog DTOs leave out `weekly_capacity`, `stock_enabled`, `production_enabled`, `splitsStock`, and the snapshot's `ChosenOption.SplitsStock`.
- **M7, product question for the tracking page.** `reserved` counts as arrived, so a stock item shows as ready from the release day, and goes back to "on its way" after a write-off. M7 confirms the client wording.
- **M7, a store page quote plans with no units started this week.** In a store page scope `StartedUnits` reads no progress (system_or_staff) and returns 0, so the Monte o seu preview could promise earlier than staff see. Run the plan's reads in a scope that sees progress, or accept the gap on purpose (security review of PR D, N3).
- **M7, client and store page reads of orders** come back with `Record.ProgressUnread`: a reserved item restores as reserved from its status, and every other stock state and start day is empty. Such an order is for reading, never for a staff write.
- **The start day moves.** `started_on` is cleared when an item goes back to Na fila and moves to today on a restart, so a week's started units can go down or move. That is the board's rule ("Voltar etapa" undoes a start). It is not tamper-proof capacity accounting, and 0017's comment about no DELETE only guards against losing it by accident.
- **M7, the reserver refuses a store page scope.** `Available` and `Hold` need `order:write`, and the inventory repository needs a staff user. A store page Preview or order that reaches the reserver fails closed: it is refused, and nothing leaks. M7 picks the read above before the store page quotes stock items (security review of PR E).
- **M7, `appcatalog.StockFacts` carries the main supplier's name** to every role with `catalog:read`. Today only staff purchasing and Estoque surfaces read it. A store page or client view must never use it, and builds its own view type instead (security review of PR E).
- **A replay of "Guardar no estoque" omits the kept line from `toStock` and `backToBuy`.** Nothing stored says a line was kept, and storing it would need a migration. The entry and its check are in the replay, and the movement was written once (review of PR E).
- **Smaller follow-ups from the review of PR E:**
  - Estoque names who made a movement through its own `StaffNames` join, while Produção asks `apptenancy.Team` through a port. Move Estoque to the port.
  - `StockFacts` reads one item per query.
  - Every board move reads the whole board (up to 500 orders). An item of an order past the cap answers 404.
  - The purchasing `Stock` fake and the production `Orders` and `Members` fakes have no contract suite.
- **M8, the outbox relay** (ADR 0032), built with its first handler.
