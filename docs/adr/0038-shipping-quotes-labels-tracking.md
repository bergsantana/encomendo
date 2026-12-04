# ADR 0038 — Shipping: quotes, labels and tracking codes through Melhor Envio

Status: Accepted (2026-12-03), for milestone 11. Every point below is the user's answer (2026-12-02 and 2026-12-03) unless marked "Claude's choice".

Number: 0037 is the store appearance editor and 0039 online payments (milestone 10); 0038 was kept for this record.

## Context

Today:
- A delivery order's **Frete** is typed by staff (ADR 0030).
- A store page order has no frete: "Frete a combinar com a loja", and staff add it before the sinal (ADR 0033).
- Nothing records how a package travels, either from a supplier to the store or from the store to the client.

The user asked for three things:
- a shipping calculator;
- tracking of supplier shipments ("supplies");
- tracking of client orders.

Research on 2026-12-02 found:

- **Correios.**
  - The Preço, Prazo and Rastro APIs need a commercial contract. That means a CNPJ, an e-CNPJ certificate and a monthly minimum, which most small shops don't have.
  - Since 2025, Rastro returns only objects posted under the caller's own contract. A supplier's parcel or a counter post cannot be tracked through any official API.
- **Jadlog and Loggi** have APIs for their contract clients only. **J&T and Total Express** publish none.
- **Melhor Envio:**
  - no monthly fee, no minimum and no contract; the store pays only for the labels it buys, from its Melhor Envio balance;
  - the quote API is free;
  - a third-party app connects each user's account by OAuth2: access tokens live 30 days, refresh tokens 45 days, and renewal is mandatory;
  - it quotes PAC and SEDEX without a Correios contract, plus the private carriers the account enables;
  - quotes take products with sizes in cm and weights in kg, and Melhor Envio packs them itself;
  - labels: cart → checkout (paid from the balance) → generate → print;
  - webhooks (`order.posted`, `order.delivered`, `order.undelivered` and others) are signed with HMAC-SHA256 under the app secret, and fire only for labels the same app created;
  - the tracking code can take up to one business day after posting;
  - an app is reviewed and approved by Melhor Envio before production;
  - the sandbox has only Correios and Jadlog.

## Decision

### The user's answers (2026-12-02)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Quote source | **Melhor Envio**, through each store's own account (OAuth) |
| 2 | Store page | The client types the CEP and picks an option; the chosen price goes into the order |
| 3 | Frete and the sinal | **The frete stays out of the sinal, on every order**: admin and store page (confirmed 2026-12-03) |
| 4 | Price lock | The quoted frete is saved on the order. Staff may adjust it: before any payment with `order:write`, as today; after a payment only through ADR 0030's paid-order change (`order:manage`) |
| 5 | Order phase when posted | **Posting counts as handed over** (`workflow.PhaseHandedOver`); no new phase |
| 6 | Labels | Stores buy Melhor Envio labels inside Encomendo in this milestone |
| 7 | Fallback | A **store table** ("Tabela de frete") as a second quote source; with neither source, "Frete a combinar com a loja" stays |
| 8 | Carrier days | A separate line per option ("Chega em até {n} dias úteis depois de enviado"); **the promise is not moved** |
| 9 | Names | "Código de rastreio" in the UI; a new `shipping` bounded context |
| 10 | Who buys labels | Owner and Admin (`shipping:buy`); connecting the account is owner only (`shipping:connect`) |
| 11 | Recipient CPF | Staff type it in "Comprar etiqueta" only when the carrier needs it; the store page never asks |
| 12 | Declared value | A store setting, "Declarar o valor dos produtos", on by default: on, each product declares its line price |
| 13 | Posted label | The system hands the order over, when a staff member could make that move then |
| 14 | Kit package | A kit may have its own "Peso e medidas" (one box), used instead of its items' when filled |
| 15 | "Grátis acima de" | Table rules only; Melhor Envio options always show their price |
| 16 | Where the client quotes | At checkout, and also in the cart and on the item and kit detail |
| 17 | Lines change after a quote | The frete stays; the order offers "Os itens mudaram. Recalcular frete?" |

### A new bounded context: `shipping`

`domain/shipping` imports no other context. Catalog and order import its value types, the way catalog holds `supplier.SupplierItem`.

- **`shipping.Package`**: weight in grams, and height, width and length in whole cm. It is held by `catalog.Item` and `catalog.Kit`, optional on both. A kit with its own package ships as that one box; without one, it is quoted as its items. A line whose item (or kit and items) has no package can't be quoted by Melhor Envio.
- **`shipping.Carrier`**: a fixed list (Correios, Jadlog, Loggi, J&T Express, Total Express, Outra). Each carrier has a display name and a URL for its public tracking page. The Correios site takes no code in the URL, so the UI offers "Copiar código" and "Abrir site da transportadora".
- **`shipping.Origin`**: the store's sender details. That is the name, CPF or CNPJ, phone, email and the address fields of Clientes, CEP included. It is separate from `portal.Info.PickupAddress`, which is free text.
- **`shipping.Connection`**: the store's Melhor Envio account link. It holds the encrypted access and refresh tokens, their expiry, who connected it and when, and a state of `connected` or `needs_reconnect`.
- **`shipping.Table`**: the store's "Tabela de frete". It is a list of `Rule`s, each with:
  - a label ("Entrega local", "Sudeste");
  - a region: a set of UFs, one or more CEP ranges, or all of Brazil;
  - a price, the delivery days, and optionally "Grátis acima de R$ X".
- **`shipping.Option`**: one quoted way to ship, with:
  - the source (`melhor_envio` or `table`) and the service or rule id;
  - the carrier and service names, the price, and the business days.
- **`shipping.Choice`**: the option an order took, snapshotted on the order with the time it was quoted.
- **`shipping.Shipment`**: one package of an order on its way, with:
  - the carrier, the tracking code, and the Melhor Envio order id when we bought the label;
  - the label's cost (owner only);
  - the posting time, and the `TrackingEvent`s received.

  An order has zero or more shipments: Melhor Envio may split a cart into several volumes, and Correios takes one volume per label.

### Quoting

- One port, `Quoter`, with two sources:
  - the store table, always available when the store has rules;
  - Melhor Envio, when the store is connected, its Origin has a CEP and every line's items carry a Package.
- The two lists are merged and sorted by price.
- A kit is quoted as its own package when it has one, otherwise as its items.
- **Declared value:** with the store's "Declarar o valor dos produtos" on (the default), each product declares its line price; off, none is declared.
- **Where:** the store page quotes at checkout, in the cart and on the item and kit detail. All three use the same route, cache and rate limit.
- **Lines changed after a quote:** the frete stays, and the order offers "Os itens mudaram. Recalcular frete?". A new frete follows the price-lock rules below.
- **The backend prices everything.**
  - A quote is cached in Redis for 10 minutes, keyed by the store, the destination CEP and a fingerprint of the cart.
  - Place and the admin save read the chosen option from that cache. If it has expired, they quote again.
  - If the price changed, the existing `409 store_quote_changed` answers with the new quote.
  - The client never sends a price.
- If Melhor Envio fails or is slow (a 3 s timeout), the table options and "Retirar na loja" are still offered, with "Não foi possível calcular o frete por transportadora agora."
- The store page's quote route gets its own rate limit rule (`store-quote`). Each call spends the store's Melhor Envio budget, and Melhor Envio publishes no limits.

### The order

- `order.Terms` gains `Shipping *shipping.Choice` next to `Freight`.
- A store page order may now carry a frete, but only one taken from a quote. Nothing typed is accepted from the client.
- **The sinal leaves the frete out, on every order:** the deposit base becomes total − frete, so `DepositDue = (total − frete) × percent`.
  - This is the base ADR 0039 section 9 anticipated ("the total less the frete if ADR 0038 lands first"). It changes ADR 0030, which counted the frete in the total.
  - The percent still comes from `order.DepositPercentFor` (ADR 0039's optional sinal); only the base changes.
  - A sinal that is already frozen stays frozen.
  - The Taxa do Encomendo still counts the frete, as it counts everything the client pays (ADR 0039 section 5). Changing the frete cancels open charges through ADR 0039's existing outbox event.
- Changing the frete after a payment goes through the paid-order change of ADR 0030, with its reason in the Histórico.
- **Handing over by carrier:**
  - "Marcar como entregue" on a delivery order gains optional "Transportadora" and "Código de rastreio" fields, and makes a typed-in `Shipment`.
  - When Melhor Envio reports `order.posted` for a label we bought, the system moves the order to its handed-over status, recorded as "O sistema". It does so only when a staff member could make that move then. Otherwise it records the event, and Hoje shows "Pedido P-0231 postado, mas ainda em {status}" for staff to resolve.
- **"Entrega prevista" is never moved by a carrier.** A carrier's days appear only as their own line.

### Labels ("Comprar etiqueta")

- On a delivery order in its ready phase, with a Melhor Envio choice and the store connected.
- It needs the Origin's sender details and the recipient's name, phone and address.
- When a carrier requires the recipient's CPF, staff type it in the label dialog. It is sent to Melhor Envio and not stored. The store page never asks for it.
- The content document is the **declaração de conteúdo** by default. When the store issues one, the NF-e key goes in "Chave da nota fiscal". (Claude's choice.)
- The flow is: cart → checkout from the store's Melhor Envio balance → generate → a print link.
  - Each step is idempotent per shipment, so a retry never pays twice.
  - If the balance is too low, the answer is "Saldo insuficiente no Melhor Envio. Adicione saldo e tente de novo."
- **The label's cost and the store's balance are internal.** Only the owner sees them, like costs and margins (rule 7).

### Tracking

- **Supplier shipments:**
  - "Marcar como em trânsito" on a pedido de compra (C-0012) gains optional "Transportadora" and "Código de rastreio" fields.
  - Compras and Receber itens show them with "Copiar código" and "Abrir site da transportadora".
  - No API can track them, and **a supplier's code never fills the forecast**: "Informar prazo" stays the only source (ADR 0031).
  - Supplier codes never reach a client.
- **Client shipments:**
  - "Acompanhar pedido" and Minhas encomendas show the carrier, the code, "Copiar código", the carrier link and, for labels we bought, the events ("Postado", "Saiu para entrega", "Entregue", "Não entregue").
  - The `wa.me` message for a handed-over order carries the code.
- **Events:** webhooks first. The worker polls `shipment/tracking` every 6 hours for our labels without a final event, in case a webhook was lost. Typed-in codes get no events.

### Connecting the account, tokens and webhooks

- **`shipping:connect`**, a new permission for the **owner only**: the connection lets Encomendo spend the store's balance. It covers "Conectar Melhor Envio" and "Desconectar".
- **`shipping:buy`**, a new permission for the **owner and admin**. It covers "Comprar etiqueta" and "Cancelar etiqueta".
- "Tabela de frete" and the Origin use `settings:write`. Quoting in the admin uses `order:write`. Typing a code uses `order:write` on orders and `purchase:write` on pedidos de compra.
- **OAuth:**
  - One Encomendo app; the redirect URI is `/api/v1/shipping/melhor-envio/callback` on the admin's origin, so a `__Host-` cookie binds the callback to the browser that started it (amendment A6).
  - The `state` is a random value held in Redis for 10 minutes, bound to the store, the user and the permission check made when it was issued.
  - The callback trusts only that state, never a store id in the URL.
  - It exchanges the code, stores the tokens and redirects to the admin's Configurações › Envio.
- **Tokens at rest:**
  - AES-256-GCM through the existing `adapter/secretbox`, with the key ring `SHIPPING_TOKEN_KEYS` / `SHIPPING_TOKEN_KEY_ID` and a `key_id` column for rotation (amendment A8). No new dependency.
  - Tokens never appear in an API response, a log line or an audit row.
- **Refresh:**
  - `cmd/worker` refreshes daily every connection that expires within 7 days.
  - A refused refresh sets `needs_reconnect`, and Hoje tells the owner "Reconecte o Melhor Envio para calcular fretes."
- **Webhook route:** `/v1/webhooks/melhor-envio`.
  - It checks `X-ME-Signature` (HMAC-SHA256 of the raw body under the app secret, compared in constant time) before reading anything.
  - It finds the store through a `SECURITY DEFINER` function that maps a Melhor Envio order id to its tenant and shipment, then applies the event in that tenant's scope.
  - Events are idempotent per shipment, kind and time.
  - It has its own rate limit rule.
- The store page scope reads the store's table rules, Origin CEP and item packages through the fence's allow-list or store functions. It never reads `shipping_connections`. The Melhor Envio call is made by the server with the token read by a definer function that returns only to the server.

### What clients never see (rule 7)

- the label's cost and the frete margin;
- the store's Melhor Envio account and balance;
- supplier tracking codes;
- the Origin's document.

Clients see the carrier, the service, the frete charged, the carrier days, their own tracking code and its events.

## Consequences

- One new bounded context, one external HTTP adapter (standard library), one migration with RLS, new permissions, a worker job, a public webhook, and changes in catalog, order, purchasing, storefront and client area.
- **The user has to:**
  - register the Encomendo app at Melhor Envio, in the sandbox and in production;
  - set `MELHOR_ENVIO_CONTACT`, the technical contact email the required `User-Agent` carries;
  - submit the app for Melhor Envio's review before stores use it in production;
  - set `MELHOR_ENVIO_CLIENT_ID`, `MELHOR_ENVIO_CLIENT_SECRET`, `MELHOR_ENVIO_ENABLED`, `SHIPPING_TOKEN_KEYS` and `SHIPPING_TOKEN_KEY_ID`.
- **Until the app is approved:** production stores have the store table and typed-in codes, and the Melhor Envio part stays behind a per-environment switch.
- **ADR 0030 changes:** the frete leaves the sinal's base. **ADR 0033 changes:** store page orders may carry a quoted frete (the check in `order/origin.go` that refuses any frete on a store order is replaced). **ADR 0039:** its deposit base follows this ADR; nothing else in payments changes.
- **Open orders on deploy:** the sinal is computed, not stored, so an order still waiting for its sinal asks for (total − frete) × percent from the release on. A sinal already paid is frozen and doesn't change. An open Asaas Cobrança keeps its amount and still records when paid, since it never exceeds the balance due. This follows the user's answer "all orders" (2026-12-03).
- **Amendments A1–A20** are in `docs/plans/m11-code-design.md` section 10 and are part of this decision. A18 to A20: a multi-volume order is handed over when every live label is posted; a post confirmed later hands over then; the UF check applies to a new or changed address or choice.
- Melhor Envio publishes no rate limits or partner terms we could read. The sandbox step checks behaviour; the terms are read before production.

## Glossary additions (CLAUDE.md)

| UI (pt-BR) | Code |
| --- | --- |
| Envio, Configurações › Envio | the `shipping` context |
| Calcular frete, opção de frete | `shipping.Quoter`, `shipping.Option`; the order keeps a `shipping.Choice` |
| Tabela de frete, regra | `shipping.Table`, `shipping.Rule` |
| Conectar Melhor Envio | `shipping.Connection` (`shipping:connect`, owner only) |
| Endereço de envio (remetente) | `shipping.Origin` |
| Peso e medidas (do item) | `shipping.Package`, held by `catalog.Item` |
| Etiqueta, Comprar etiqueta | a Melhor Envio label behind a `shipping.Shipment` (`shipping:buy`, owner and admin) |
| Código de rastreio, Transportadora | `shipping.Shipment` tracking code and `shipping.Carrier`; never "tracking", which is the client's order link |
| Postado, Saiu para entrega, Entregue, Não entregue | `shipping.TrackingEvent` kinds |

## Amended by ADR 0042 (2026-12-04)

Answer 11 changes: the client gives a CPF or CNPJ at Finalizar, in Novo pedido and in Clientes, and the order keeps its own sealed copy. A label sends that copy as the recipient's document, with every label and in the declaração de conteúdo. "Comprar etiqueta" asks for a CPF only for an order made before ADR 0042, when the carrier needs it.

## Amended by ADR 0041 (2026-12-04)

Answer 13 changes: a posted label moves a carrier order to the new phase `shipped` ("Enviado"), not to `handed_over`. The order is handed over when Melhor Envio confirms the delivery (`shipping.shipment_delivered`), or by hand by an owner or admin. A typed code moves a carrier order in Pronto to Enviado.
