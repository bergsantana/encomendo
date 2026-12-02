# 0035 — Phone bottom navigation and where the workshop sizes apply

- Status: **accepted** by the user on 2026-12-01, with the answers below.
- Date: 2026-12-01
- Amends: `web/CLAUDE.md` "Phone layouts (admin)" (the `enc-workshop` tier) and ADR 0029 (the Android shell shows this same hosted admin, so a phone layout change is a web admin change).

## Context

A design review of the admin, run against the real screens at 1440 × 900 and 390 × 844, found two problems that no earlier decision covers:

- **Navigation on a phone is one hamburger and a 12-entry drawer.** The owner at the counter reaches Hoje, Pedidos, Compras and Estoque through a button at the top left every time. The architecture names the drawer (ADR 0029) but not how often-used screens are reached.
- **The workshop sizes look wrong on a desktop monitor.** The `enc-workshop` tier (18 px text, 56 px controls, a 64 px main action) was written for receiving and production "with dirty hands" on a phone (design document, Visual identity: "workshop phone"), but `web/CLAUDE.md` applied it "at every width". On a 1440 px monitor Receber itens, Estoque "Contagem" and Produção look like another product, with two 550 px buttons stretched across the page.

## Decision

1. **A bottom navigation bar on phones** (640 px and narrower, the one phone breakpoint of the admin):
   - Four slots: **Hoje, Pedidos, Compras, Mais.** "Mais" opens the existing menu drawer; the drawer keeps all its entries.
   - A slot appears only when the role may open it and the store has it on, by the same rules as the drawer. A Visualizador or a store without Compras gets a shorter bar; "Mais" is always there.
   - It is a flat bar with a hairline top edge and no shadow, because it is not a floating layer. Each slot is at least 48 px tall, an icon over a word. The current slot has a 3 px Safety Yellow bar on its top edge and bold text, and `aria-current="page"`.
   - It respects the bottom safe area (`viewport-fit=cover`, `env(safe-area-inset-bottom)`), and no page content ends under it.
   - It is not drawn on screens with their own sticky bottom bar (Receber itens, on its own route and as the Compras tab, and Estoque "Contagem") and not while a sheet or dialog is open, so it never covers a "Salvar".
   - The top bar keeps the store name and its "Menu" button. Nothing changes at 641 px and wider.
   - The bar is rendered with a script check of the phone width (`useIsPhone()`), not only hidden by CSS, so that "not drawn" is literal and testable. This is the one exception to the rule that width composables are for focus behaviour only (`web/CLAUDE.md`).
   - A role that receives items but cannot buy (no `purchase:write`) gets no Compras slot; Receber itens stays in the drawer.
2. **The workshop tier applies at phone and tablet widths only (1023 px and narrower).** From 1024 px up those screens use the normal admin density. The "Tudo certo" and "Com defeito" pair on Receber itens stays large (48 px) at every width, because pressing the wrong one is costly.
3. **The Compras notice ("Avisar o fornecedor") shows on "A comprar" and "Enviadas" only,** where the supplier message is acted on, under the tab row so the row stays in one place, and not on all four tabs.

## Options considered

- **Bottom bar with five slots** (adding Estoque): tighter thumb targets at 390 px, and Estoque is optional per store. Rejected: four slots keep each target comfortable.
- **No bottom bar, a shorter drawer:** keeps the two taps from the top left. Rejected: the daily screens are the ones the owner opens most.
- **Keep the workshop tier at every width and cap the content at 720 px on desktop:** kept the rule but still looked like a different product. Rejected.
- **Leave the Compras notice above every tab:** the notice took about a third of a phone's first screen, including on Receber itens, which has nothing to do with it. Rejected.

## Consequences

- The phone e2e specs that look for a link such as "Hoje" now see it in two places (the bar and the drawer), so they scope to the drawer's "Menu principal" navigation.
- The workshop sizes are asserted at phone width. A desktop spec asserts the admin sizes and the 48 px pair instead.
- `web/CLAUDE.md`, `DESIGN.md` and the design document (Compras, Visual identity) are updated with the new rules.
- The bar is not offline-aware and adds no new API call.
