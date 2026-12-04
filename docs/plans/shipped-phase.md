# Plan: the "Enviado" phase (ADR 0041)

Branch `feat/shipped-phase`, worktree `../encomendo-shipped`: one commit and one PR, like M10 and M11. The user merges. Every step ships its tests (rule 5). Every bug found on the way starts with a failing test.

Model per step: **O** = Opus (schema, RLS, phases, cross-context), **S** = Sonnet (follows this plan).

## Steps

1. **O — `workflow`: the phase.**
   - `PhaseShipped` with rank 7, and handed_over at 8.
   - `ParsePhase`, and `validate.go` keeps it optional.
   - Preset tests: allowed and forbidden moves for every preset with Enviado (`presets_test.go`), plus the fuzz.
2. **O — migration `0033_shipped_phase.sql`** (`/new-migration`):
   - the phase CHECK gains `shipped`;
   - a new version of each of the four presets with "Enviado" before handed_over;
   - `tenant_settings` move to the new versions;
   - `orders.carrier_delivered_at`;
   - store functions and policies that list phases are checked;
   - Down restores everything. RLS tests for the new column ride on `orders`.
3. **O — `order` domain:**
   - `CarrierFacts{HasCode, Delivered}` and the `ByHand` right as arguments of `Advance`;
   - `PhasesEntered` skips `shipped` for a non-carrier order;
   - `ErrShippedNotApplicable`;
   - the guards of ADR 0041's table, with the same handed_over check on old workflow versions;
   - `ShipByCarrier` (the post → first shipped status);
   - `DeliverByCarrier` (delivered → first handed_over status, or `carrierDeliveredAt` and history);
   - the history words. Table-driven tests on every preset and on an old-version workflow.
4. **O — shipping events:**
   - app/shipping publishes `shipping.shipment_delivered` when every live label is delivered and confirmed (read back as the post, M4);
   - the replay and `mefake` answer delivered;
   - contract and app tests.
5. **S — app/order:**
   - the `CarrierFacts` port (in `ports.go`), implemented in `adapter/inproc` from shipping's read of the order's shipments;
   - `Advance` passes the facts, with `ByHand` from `order:manage`;
   - `System.HandOverByCarrier` becomes a ship-or-note on posted;
   - new `System.DeliverByCarrier`;
   - `stock.go` consumes on entering shipped;
   - `charge_orders.go` and `store_due.go` checked;
   - Hoje's `carrier_delivered`, `carrier_undelivered` and the long-in-Enviado need;
   - use case tests with fakes.
6. **S — worker:** the `shipping.shipment_delivered` handler (`cmd/worker/handlers.go`), and the relay tests.
7. **S — HTTP and OpenAPI:**
   - the phase enum gains `shipped`;
   - Hoje's need kinds;
   - `409 shipped_not_applicable` in `problem.go`;
   - the order view's allowed moves leave out a hand-over the caller may not make;
   - DTO tests, the client visibility test and `pnpm api:types`.
8. **S — web admin:**
   - `phase.ts` maps `shipped` to the `ready` tone with a truck icon;
   - OrderView's next step and the Envio panel's hint;
   - Hoje's new needs, and the Pedidos filter;
   - Vitest with two workflows; Playwright desktop and phone (390 × 844).
9. **S — web store:** tracking and Minhas encomendas show the client label of an Enviado order with its badge. Tests with two workflows.
10. **S — frozen mobile app:** check that an unknown phase renders, with a unit test only if it crashes today. No feature.
11. **O — docs:**
    - ADR 0041 Accepted;
    - amend ADR 0038 answer 13 and ADR 0004;
    - `docs/architecture.md` sections 4 and 5 (the phase list, the presets table and the shipping paragraph);
    - the design document's statuses, Hoje and Envio texts;
    - the CLAUDE.md glossary row "Enviado".
12. **O — review and finish:**
    - `go-reviewer`, `web-reviewer` and `tenancy-security-reviewer` (policies and store functions);
    - `make lint test` and `make test-integration`;
    - the e2e stack with `mefake` playing posted then delivered;
    - a sandbox check: buy a label, post and deliver it from the sandbox's panel, watch Pronto → Enviado → Entregue.

## Open points for the user before step 1

- The ADR's design choices are Claude's: the Funcionário's rights, the badge tone, Hoje's long-in-Enviado need and stock consumed on shipping. Each is marked in ADR 0041.
- Stores on a preset move to the new version at once. Their open orders keep the old version: they never show Enviado, and still follow the new "Entregue" rule.
