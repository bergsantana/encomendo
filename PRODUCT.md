# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Priority order, confirmed by the owner: the shop's owner or attendant first, the end client second. When the two pull apart, the management app wins.

- **Owner or attendant** of a small Brazilian business that sells made-to-order products (motorcycle parts, solar, furniture, custom PCs, bakeries and more). Uses the admin app on a desktop and on a phone (design size 390 × 844), and the Android shell, which only opens the hosted admin. Some screens are used in the workshop with dirty hands: Receber itens, Estoque "Contagem" and Produção.
- **End client** of one store. Orders and follows the order on the store page at `{slug}.encomendo.com.br`, on a phone, with optional login. Never sees suppliers, costs, margins or "Pode atrasar".

Roles inside a store: Dono, Admin, Funcionário, Visualizador.

## Product Purpose

Multi-tenant SaaS: the client builds an order, the business buys or makes only what was sold, and everyone knows when it will be ready. Core promise: a delivery date calculated from the real lead time of every item, a warning before it slips, and a client page that answers "when is it ready?" on its own.

Success for the owner is fewer "when is it ready?" calls, less cash tied up in parts bought before the client commits, and dates kept.

## Positioning

Neighbouring tools are back-office ERPs (Odoo, MRPeasy, Katana, Bling, Omie) or e-commerce platforms that sell stock that already exists. Encomendo combines, at a price a small shop can pay and with no implementation project:

- a client-facing kit builder where price and ready-by date update live;
- niche templates ready on day one;
- "Pode atrasar" explained in plain words, with ways to fix it;
- supplier orders through free `wa.me` links.

## Operating Context

- Order flow: Cliente escolhe → Pedido e sinal → Compras, estoque e produção → Itens chegando (checked "Tudo certo" or "Com defeito") → Montagem → Entrega ou retirada.
- Conversations stay in WhatsApp. The app opens prefilled `wa.me` links and keeps them in the order history. No paid WhatsApp API.
- Payment is manual: the store page shows the store's PIX key after an order. Encomendo never takes the payment.
- The sourcing mode belongs to each catalog item, not to the business, so one order can mix all three: **Sob encomenda** (bought from a supplier), **Estoque** (kept on hand and reserved), **Produção própria** (made in the shop).
- Menu: Hoje, Pedidos, Compras, Produção, Estoque, Catálogo, Clientes, Financeiro. Produção and Estoque show only when the store turns them on.

## Capabilities and Constraints

Built (milestones 1 to 8): orders and deposit (sinal), delivery date and alerts, catalog with kits and swaps, supplier purchasing, stock with reservations, in-house production board with weekly capacity, store page and client area, audit log, staff email notices.

Constraints that bind every design: all user text in Brazilian Portuguese with the exact wording in `docs/product/`; niche words come from the tenant's template; status names come from the store's own workflow and rules hang on the status phase, never on a label; clients never see internal data; money is integer cents; prices, deposits and dates come from the backend only; every management screen works at desktop and phone sizes; the store page layout is fixed and tenants change only logo, brand color, cover photo and which sections show; tenant-supplied HTML or scripts are never rendered.

**Planned, not built: making an item from materials.** Today Produção própria has production days and one "Custo de produção" number. The owner wants it to extend the production feature (M6) so a shop that makes its own products can:

1. keep a **materials list per item** (a bill of materials);
2. **buy the materials for the order**: selling a made item creates purchase lines for its materials, grouped by supplier in Compras;
3. **use up stock**: materials already in Estoque are reserved and consumed, and only the shortfall is bought;
4. get a **real cost of making** from materials plus labor or time.

Ready date for a made item whose materials must be bought first: the slowest material's arrival, then production days, then the wait for free capacity. That feeds the existing delivery formula and the "Pode atrasar" alerts.

Undecided, to settle before anything is built: the pt-BR names for these terms (the glossary in `CLAUDE.md` has none; add them with an ADR), how labor or time is costed, how a made item that is also a kit component behaves, and which roles see material costs (costs are Dono only today). No schema, ADR or UI exists for this yet.

## Brand Commitments

- The product name is **Encomendo**. The slogan in the docs is "Venda primeiro. Compre o necessário. Entregue com confiança."
- The pt-BR wording in `docs/product/` is binding ("Precisa chegar até", "Pode atrasar", "Margem de segurança", "Marcar como enviada ao fornecedor"). A broader statement of tone has not been confirmed by the owner; do not invent one.
- The project docs refer to a "Repair Shop design system" and to a design canvas. Their authority over new visual work has not been confirmed in this session; `web/CLAUDE.md` holds the rules the web apps follow today.

## Evidence on Hand

- The product began as a spin-off of a repair-shop system for a custom motorcycle parts shop. The docs name `altarpm.encomendo.com.br` as the example store.
- A design canvas with ten drawn screens is linked from `docs/product/design-document.md`.
- Whether any real store is live, and whether real logos or photos exist, was not confirmed. Do not invent testimonials, customer counts, logos or case studies.

## Product Principles

- **Promise a date you can keep.** The date is calculated from real lead times, and the owner is warned before it slips. Design makes that visible first.
- **Buy or make only what was sold.** Cash is not tied up before the client commits, and the screens say so.
- **The owner decides, the client sees the result.** Internal data (suppliers, costs, margins, alerts) never reaches the client surfaces.
- **One implementation, every device.** The admin is the product; phone and desktop share it.
- **Plain words from the shop's world.** Niche terms and status names come from the store's data, in Brazilian Portuguese.

## Accessibility & Inclusion

Status is always an icon plus a word, never color alone. Workshop screens use larger text and targets (18 px text, 56 px controls, a 64 px main action). Phone controls are at least 48 px. No other standard (such as WCAG AA) was confirmed in this session.
