# ADR 0040 — Remuneração por postagem: the store's fee on top of the Melhor Envio frete

Status: Accepted (2026-12-03). Every point in the decision table is the user's answer (2026-12-03), answer 7 included, given after the first build. The amendments are Claude's choices, made while building it.

## Context

ADR 0038 shows the client Melhor Envio's own price for each carrier option. Posting a package takes the store's time: printing the label, packing, going to the agency. Small stores asked to be paid for it inside the frete, without a separate line the client has to understand.

## Decision

### The user's answers (2026-12-03)

| # | Question | Answer |
| --- | --- | --- |
| 1 | What is it | A surcharge on top of the Melhor Envio frete shown to the client: the store's pay for posting the package, "Remuneração por postagem" |
| 2 | Its shape | A percentage **plus** a fixed amount, both optional (e.g. 10% + R$ 2,00) |
| 3 | Where it applies | **Only to Melhor Envio options.** Never to the store's Tabela de frete (whose prices the store sets itself), so never to a free table option either |
| 4 | Who configures it | The Dono and the Admin |
| 5 | What the client sees | Only the final frete |
| 6 | What the owner sees | On the order, how much he earned. It is internal like costs and margins (rule 7) |
| 7 | How the Admin sets it (A1, 2026-12-03) | A **new permission just for the fee**, `shipping:fee`, for the Dono and the Admin, with **its own save**. The Admin edits the fee and still cannot change the sender's CPF or CNPJ or anything else in Configurações |

### The model

- `shipping.PostingFee` is a value: the percent in basis points (0 to 10000, 0% to 100% with two decimals) and a fixed amount in BRL (R$ 0,00 to R$ 100,00). The zero value is no fee.
- `Apply(price)` returns the price the client sees and the fee inside it. The fee is price × basis points / 10000, rounded half up to the cent, plus the fixed amount, in integer arithmetic only.
- `shipping.Settings` holds the fee, under its single version, shared with the origin and the table.

### Who sets it

- `identity.PermShippingFee` (`shipping:fee`), granted to the owner and the admin.
- `app/shipping.PostingFee` reads the fee and the settings' version; `SavePostingFee` sets it with the version lock. Both need `shipping:fee`. They give nothing else of the settings: the sender's document stays behind `settings:write`.
- Routes `GET` and `PUT /api/v1/admin/shipping/posting-fee`, answering `ShippingPostingFee` (the fee and the version). `saveShippingSettings` no longer takes the fee and keeps it as it was.
- A fee save keeps the cached quotes: they hold Melhor Envio's own prices, and the fee is added on every quote.
- The web admin opens Configurações with `settings:write` or `shipping:fee`. The Dono sees every section, with the fee as its own form in Envio; the Admin sees only the fee form.
- `shipping.Option.Fee` is the fee inside `Price`: zero for a table option. `shipping.Choice` keeps it; `NewChoice` refuses a fee below zero, above the price, in another currency or on a table option.

### Quoting

- `app/shipping.Quote` adds the fee to every Melhor Envio option **after** the cache, then sorts the list again. The cache keeps Melhor Envio's own prices, so a fee change shows on the next quote and the cache key does not carry the fee.
- Table options are never touched.
- `Option(...)`, which order placement and the admin save use, returns the option as `Quote` gives it. The order's frete and its choice therefore carry the fee, and the existing price check ("the price the screen saw") compares the final price.
- The store page reads the fee through `store_shipping_source()`; staff read it from `shipping_settings`.

### The owner's figures

- `OrderShipmentsView` gains, for the owner only:
  - `PostingFee`: the fee of the order's Melhor Envio choice, nil when there is none or it is zero;
  - `FreightEarned` ("Ganho no frete"): the order's frete less the cost of its labels not cancelled, only once a label reached Melhor Envio. It may be negative.
- The backend computes both; the screens only show them.

### Schema (migration 0031)

- `shipping_settings.posting_fee_basis_points` (0–10000) and `posting_fee_fixed_cents` (0–10000), both `NOT NULL DEFAULT 0`.
- `orders.shipping_fee_cents`:
  - at least zero and at most `shipping_price_cents`;
  - null without a choice;
  - zero (or null) unless the choice is from Melhor Envio.
- `store_shipping_source()` also returns the two fee columns, zero for a store without settings. It is dropped and made again as `encomendo_store_fn`, with the same `SECURITY DEFINER`, `search_path`, store-scope guard and grants as 0030.
- Audit (ADR 0034): the two settings columns are in the catalogue for the owner and the admin. `orders.shipping_fee_cents` is flagged as a cost: the owner's only.

## Amendments (Claude's choices)

- **A1. Superseded by answer 7.** The first build used `settings:write`, the Dono's alone, because Configurações › Envio holds the sender's CPF or CNPJ. The user then chose a permission of its own (answer 7).
- **A1b. The fee route answers the fee, not the settings view.** The settings view carries the sender's document, which the Admin must not read. So `getPostingFee` and `savePostingFee` answer `ShippingPostingFee`, the fee and the shared version, and the Dono's screen updates the one version it holds after either save.
- **A2. Where the owner's figures live.** They are on the order's shipments view (`GET /orders/{id}/shipments`), not on the order view, so "Ganho no frete" follows a label purchase or a cancellation when the shipments are read again.
  - `app/shipping` reads the order's frete and fee through a new port, `OrderFreights`. It is implemented in `adapter/postgres` over `orders`, in the staff scope, under RLS.
  - It is not an `adapter/inproc` port over `app/order`: `app/order` already calls `app/shipping`, so that port would make a cycle in `main.go`.
  - It is read only for the owner.
- **A3. "Live label" for Ganho no frete.** A label shipment that is not cancelled and has a cost, so it reached the Melhor Envio cart. The same labels make `LabelCostTotal`. A draft has no cost yet and does not count. A frete in another currency than the labels' is an error of the view, never a missing figure: no order with a Melhor Envio label has one.
- **A4. The frete, not the quoted price.** "Ganho no frete" subtracts from the order's frete, which staff may adjust away from the quoted price (ADR 0038, answer 4). The posting fee shown stays the one quoted.
- **A5. Existing orders.** `shipping_fee_cents` is added without a backfill. A choice made before 0031 has a null fee, read as zero. Every new choice writes the fee: zero for a table option.
- **A6. `store_shipping_choice_ok` is unchanged.** For a Melhor Envio choice it already trusts the price, which only the server computes (0030, code design section 9). The fee is part of that price, so RLS has nothing new to check. The CHECKs on `orders` keep a fee off a table choice and below the price.
- **A7. A new audit field kind, `percent`.** It holds basis points ("12,5%" in Atividade), so the percent setting does not read as "1.250". `AuditChange.kind` gains `percent` in the contract.
- **A8. Messages.** "Use uma porcentagem de 0 a 100, com até duas casas decimais." and "Use um valor de R$ 0,00 a R$ 100,00.", on `postingFee.basisPoints` and `postingFee.fixedCents`. `savePostingFee` needs `postingFee`; zero in both fields is no fee.
- **A9. A price that cannot carry the fee** (not BRL, negative, or so large the sum would overflow) is quoted as it was, with no fee. A quote never fails over the fee.
- **A10. Narrow writes (security review M1).** Each form writes only its own columns, under the settings' one version lock:
  - `SettingsRepo.SavePostingFee` writes the two fee columns; `SaveOrigin` writes the sender's columns and the switch; `Save` (the Tabela de frete) writes the row and replaces the rules.
  - So an Admin's fee save never deletes and re-inserts the rules, and Atividade shows the fee change once, as the Admin.
  - The Dono's sender save gets its own narrow write too, so it no longer rewrites (and audits) a table it did not change.
- **A11. Concurrent first saves (review L2).** A store's first save inserts with `ON CONFLICT (tenant_id) DO NOTHING`; the loser of two first saves at once is `409 version_conflict`, never a primary key error.
- **A12. What `shipping:fee` grants.** It reads and sets the fee only. An Admin with `audit:read` still sees the sender's past changes in Atividade, the document masked (ADR 0034). That comes from `audit:read`; the catalogue's visibility is a separate question for the user.

## Consequences

- One migration, one new permission, one new port with its Postgres adapter, and no new dependency.
- The contract changes:
  - `ShippingSettings.postingFee` is new;
  - `getPostingFee` and `savePostingFee` are new, with `ShippingPostingFee` and `SavePostingFeeRequest`;
  - the `Permission` enum gains `shipping:fee`;
  - `OrderShipments` gains `postingFee` and `freightEarned`, both the Dono's;
  - `AuditChange.kind` gains `percent`.
- Store page, tracking and client area schemas never carry a fee.
- The Melhor Envio price a client sees is now the carrier's price plus the store's fee. A label is still bought at the carrier's price, and "Ganho no frete" shows the difference.
