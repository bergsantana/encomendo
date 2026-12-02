# 0036 — Store styles: a controlled layout per style, one shared commerce implementation

- Status: accepted by the user on 2026-12-01 (the answers are listed under "The user's answers"); the decisions for phases 2 to 4 (visual authority, fonts, colour, ready date, fit question, focal point and editor wording) were taken by the user on 2026-12-02 and are listed under "Phases 2 to 4: decisions of 2026-12-02"
- Date: 2026-12-01
- Amends: ADR 0033 (the store page model), and the "one fixed layout" rules of `docs/architecture.md` (sections 5.5 and 8.3, the store app tree) and `web/CLAUDE.md`.

## Context

`docs/design/templates/IMPLEMENTATION.md` plans the Motos storefront as a family of authored layouts, with the review in `docs/design/templates/REVIEW.md`. This ADR is its phase 1: it settles the model before any code, and the implementation follows it.

Today the rules say the opposite of what the family needs:

- `docs/product/design-document.md`, `docs/architecture.md` 8.3 and `web/CLAUDE.md` say the store page has **one fixed layout**, so there is one front end to support.
- The owner of a Motos store can pick a Modelo, a logo, a brand colour, a cover photo and sections. Nothing changes the arrangement of the page.
- ADR 0033 made `tenants.niche` the template key and `storefronts` the one row of look and information per store. The Modelo action (`useTemplate`) seeds words, categories, a "Serve em" field and a suggested workflow. Reusing it to switch between looks would mix an appearance change with catalog configuration.

What must not change:

- The client login cookie is shared across `*.encomendo.com.br` (ADR 0033), so a tenant can never add HTML, CSS or scripts to a store page.
- Prices, the sinal and dates are calculated by the backend only. A style never calculates a total.
- The public store page never carries internal data (root rule 7).

## Decision

### The user's answers

- **Launch family (user):** three styles under the parent niche `motos`.
  - `motos_cruiser_1`, shown as "Custom".
  - `motos_cruiser_2`, shown as "Clássica", the heritage direction.
  - `motos_sport`, shown as "Esportiva".
- **Names (user):** the owner-facing choice is **"Estilo da página"**. Today's layout is **"Padrão"**, stored as no key. "Aparência" stays the existing tab and "Modelo" stays the niche template. The word "Sub-modelo" is never used.
- **The rule (user):** the old "one fixed store page layout" becomes **one controlled layout per style (sub-template), one shared commerce implementation**.
- **The hero button (user):** its label is fixed per target. The owner picks only the target.
- **Brand colour (user):** it stays a separate choice, and a style never overwrites it.
- **Rollout (user):** no existing store changes its look. A store keeps "Padrão" until its owner picks a style.

### The rule

1. **One controlled layout per style, one shared commerce implementation.** Each style is a layout owned by code: it arranges the page, the categories, the cover and the catalog density, and nothing else. Fit choice, kit and Monte o seu flows, options, swaps, the quote, checkout, the sinal and tracking are the same components, routes and stores under every style. A style never calculates a price, a deposit or a date.
2. **Styles are code, never tenant content.** Tenants still cannot upload HTML, CSS or scripts, and the registry has no block JSON, no component names from the server and no dynamic imports from server strings. This is what keeps the shared login cookie safe (ADR 0033).
3. **Padrão stays.** The layout every store has today is the style with no key. Other niches have only Padrão until they get a family of their own.

### Registry and keys

- `portal.Presentation` is a code-owned value: a key, its pt-BR name and its `Parents` (the niches it belongs to). `portal.Presentations()` lists the registry; a lookup for a key and a niche returns the style or nothing.
- The launch registry holds `motos_cruiser_1` ("Custom"), `motos_cruiser_2` ("Clássica") and `motos_sport` ("Esportiva"), each with parent `motos`.
- The web registry (`web/packages/storefront/src/presentations/`) holds one composition per key. Its keys must equal the Go registry's. A web test guards that match.
- **Reading is lenient.** An unknown or retired key, and a key from another parent, reads as Padrão: the page still loads and the saved key stays in the row.
- **Writing is strict.** A save with an unknown key, or a key whose `Parents` does not list the store's niche, is refused as `invalid` ("Escolha um estilo do modelo em uso.").

### Data

Migration `0026_store_presentations.sql` runs `ALTER TABLE storefronts` and adds, all nullable:

| Column | Rule |
| --- | --- |
| `presentation_key` | text, null means Padrão. **No SQL allow-list**: the registry is the one list, so a retired key still loads and falls back |
| `hero_title` | 1 to 60 characters |
| `hero_text` | 1 to 160 characters |
| `hero_cta` | `kits`, `build` or `fit` |
| `cover_focal_x`, `cover_focal_y` | integers 0 to 100, both set or both null |

- `CHECK` constraints enforce the lengths, the target and the focal pair, as for every other `storefronts` column.
- `encomendo_app` gets `UPDATE` on the new columns. `encomendo_store_fn` gets nothing new: the client views read the new fields only through the page facts (ADR 0033).
- The audit trigger already stores `storefronts` changes, but Atividade explains only the fields the catalogue lists (`domain/audit`, ADR 0034), so the catalogue gains "Estilo da página", "Título da capa", "Texto da capa" and "Botão da capa". The focal point is not listed: a save that changes only it leaves no line.

### The hero (Capa)

- `portal.Hero` holds `Title` (60), `Text` (160), `CTA` (`kits` / `build` / `fit`) and `Focal` (`portal.FocalPoint`, 0 to 100 % on each axis). Plain text only.
- **Defaults come from the store.** An empty title shows the store name, an empty text shows the store description. No generic claim about performance or shipping is ever inserted.
- **The button label is fixed per target.** `kits` reads "Ver kits prontos", `build` reads "Monte o seu", and `fit` reads the store's own fit question, the filter's question such as "Qual a sua moto?". The owner picks the target, never the words.
- **A target that is not available is not shown.** `kits` and `build` need their section on; `fit` needs a "Filtro da página". The owner may also choose no button.
- **The focal point belongs to one image.** A new cover photo, or removing the cover, clears it. The editor offers the point only when the store has a cover.

### How it is saved

- By the existing versioned `PUT /api/v1/admin/portal/look`. The request gains an optional `presentationKey` and an optional `hero`. **Absent keeps the stored value; `null` clears it.** An older client that sends neither changes nothing.
- A visual-only save **never calls `useTemplate`**. It seeds no categories, fields or workflows, and touches no catalog data, order, price or setting outside `storefronts`.
- It publishes **no event**. The audit trigger records the change.
- It needs `portal:write` and the row's `version`, like every other save of that endpoint. A stale version is the usual conflict.
- **A niche (Modelo) change keeps the presentation only if the registry lists the new niche as a parent.** Otherwise the style resets to Padrão in the same versioned operation, and the answer carries `presentationReset`. After a reset the saved hero is **kept but not shown**, so choosing a style again brings it back.
- Visual selection never affects an order already placed: orders hold their own lines, prices and dates.

### What the public page carries

- `StorePage` gains `presentationKey`, present when a key resolves for the store's niche, published or not. It also gains `hero {title, text, cta, focalPoint}`, present only when the page is published **and** a key resolves.
- "Loja em preparação" uses the chosen style, without the hero.
- A hero button whose target is unavailable is dropped from the answer, so the client never has to guess.
- Nothing else is added. The public page stays client-safe: no private setting, no supplier, no cost.
- The page facts are cached for 5 minutes (ADR 0033), as before.

### The admin

- **Estilo da página** is a section of the "Aparência" tab: one card per style of the Modelo in use, with "Padrão" always first and the one in use marked "Em uso". It is not part of "Modelo", so choosing a style is never mistaken for applying a template.
- **Capa** is the next section: title, text, button and the focal point of the cover photo.
- Choosing a card previews the style at once, with the owner's own catalog, and saves only with "Salvar". The preview and the live page render the same composition from the same registry.
- A Modelo change that resets the style says so in its confirmation. The exact wording is in `docs/product/design-document.md`.
- The brand colour swatches are unchanged. Each style defines its component roles so that every allowed swatch keeps AA contrast (ADR 0033).

## Phases 2 to 4: decisions of 2026-12-02

The user approved the six concepts in `docs/design/templates/concepts-v1/` as the visual authority for the three styles (Custom, Clássica, Esportiva), and answered as follows.

- **Display fonts (B).** Each style has one display face, OFL licensed, self-hosted with Fontsource, Latin subset only, and loaded only when its style is in use. IBM Plex stays the body and utility face.
  - Custom: Barlow Condensed, bold italic, for short headings only.
  - Clássica: Libre Baskerville, upright serif.
  - Esportiva: Saira Condensed, sharp and technical.
  - Utility text, prices and controls stay IBM Plex, with tabular money.
- **Colour (C).** Every style uses the owner's chosen swatch from the existing ten. There is no new swatch and no palette change.
  - Choosing Esportiva in the editor suggests "Vinho" but never changes the colour by itself.
  - Custom and Esportiva draw a graphite header with the owner's colour as the accent. Clássica uses the owner's colour for its header.
  - Each style defines its component roles so that every swatch keeps WCAG AA.
- **Ready date (D).** The cart bar and the order summary show "Pronto até {data}" with "Se o sinal for pago hoje." from the backend quote, for every style, Padrão included. This changes Padrão slightly, on purpose: it is the product's main promise. When the quote has no date yet nothing is shown.
- **Fit question (E).** In Esportiva the store's own question sits in the hero as a labelled select, with the existing fit logic, "Alterar" and "Ver tudo". The other styles show the fit decision as the concepts do: a "{Serve em}: {valor} · Alterar · Ver tudo" bar after a choice (the store's own word for the field, never a gendered "Sua moto"), and the existing first step before one.
- **Focal point (F).** The owner taps or clicks the cover photo to mark the point, the arrow keys nudge it, "Centralizar" resets it, and the preview follows it live.
- **Editor wording (Phase 4).** The exact pt-BR strings (device controls, unsaved, saving, saved and conflict states, store state, focal point hint, style card hint) are in `docs/product/design-document.md`, section "Página da loja (portal builder, admin)".
- **Concept content.** The live store uses the owner's cover photo for the hero and real item photos for category tiles, with a text fallback. It never uses the concepts' illustrative photographs or drawn category icons. IRON ROAD, prices, dates and models in the images are demonstration content.

## Options considered

- **New rows in `templates` for each style (rejected).** It would mix seeding (words, categories, workflow) with visuals, so changing a look would run the seeding code, and a style would need its own words and categories.
- **A `jsonb` column for the style and hero (rejected).** It has no `CHECK` constraints, so lengths, targets and the focal pair would be checked only in code, against the way every other `storefronts` column is built.
- **An SQL list of allowed keys (rejected).** It breaks the fallback, because a retired key could not be loaded. It also needs a migration for each new style.
- **A separate `PUT /api/v1/admin/portal/presentation` endpoint (rejected).** The owner presses one "Salvar" for the style, the hero, the colour and the photos of the tab, and two writes for one save can half-succeed.
- **One generic layout with themeable tokens (rejected).** The review (`REVIEW.md`) found that the three identities differ in structure and typography, and a palette override would not give that.
- **Tenant-authored layouts or CSS (rejected).** Unsafe on a shared login cookie, and it makes the page hard to support.

## Consequences

- Adding a style is a code change in Go and in the web registry. The keys must match, and a web test guards it. There is no migration for it.
- The page facts are cached for 5 minutes. A style change can show late if Redis was down during the write, as every other store page change can.
- A hero kept after a reset persists in the row and comes back when the owner picks a style again. Removing it is the owner's choice.
- Retiring a style is safe: stores that hold its key read as Padrão and keep the key, until the owner changes the Modelo (a change of niche clears a key that does not fit the new one; applying the Modelo already in use changes nothing).
- There are now several layouts to test. Each style needs desktop and phone checks (390 × 844 and 320 px), and a single set of commerce flow tests runs under all of them.
- The public `StorePage` grows by two fields. The tenancy security reviewer reads the projection and the `storefronts` grants, since the page is the one surface open to the internet (ADR 0033).
- `docs/architecture.md`, `docs/product/design-document.md`, `docs/product/product-overview.md`, `web/CLAUDE.md` and the glossary are updated with this ADR. The OpenAPI contract, the migration and the code follow in later steps.
- The focal point is chosen by sight (tap or click) or nudged with the arrow keys; a screen reader user can centre it but not place it by position, accepted because the point only matters visually.
- The shared cart bar and order summary now show the ready date for Padrão too, so no store keeps the old bar without it. Padrão stores see this small change without picking a style.
