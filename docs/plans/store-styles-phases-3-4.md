# Store styles: Phases 3 and 4 build plan

Implements ADR 0036 (`docs/adr/0036-store-presentations.md`) and `docs/design/templates/IMPLEMENTATION.md` Phases 3 and 4, against the approved concepts in `docs/design/templates/concepts-v1/`. Phase 1 (backend, contract) and Phase 2 (approved concepts, decisions) are done. `$W` is `web/`.

## Facts that shape the build

- `mergePreview` (`$W/apps/admin/src/features/portal/form.ts`) drops catalog photos in the admin preview (their URLs belong to the store host). In the preview, item photos and category tiles show their text fallback; logo and cover show.
- `MonteOSeu.vue` and `KitsProntos.vue` use `@media (min-width: 641px)`. The admin preview is a 390 px frame in a desktop window, so everything the preview renders uses **container queries** (`@container store`), not media queries.
- `CartBar.vue` and `BaseDialog.vue` are `position: fixed` and not teleported. **No `container-type` on any ancestor of CartBar, OptionsSheet, SwapSheet or the Filtrar sheet**, or they clip.
- `StoreQuote.readyBy` exists; `OrderSummary.vue` already shows "Pronto até {formatWeekdayDate}" with its hint. `CartBar` takes `count`, `total`, `words` only.
- `$W/packages/api/src/{portal,store,index}.ts` do not yet export `PresentationKey`, `StoreHero`, `StoreHeroRequest`, `HeroCta`, `CoverFocalPoint`, `TemplatePresentation`.
- The design document now says "No ar" / "Em preparação" and "Outra pessoa alterou esta página. Recarregue para ver a versão atual."; the code and tests still use the old words.
- The public page carries `hero` whenever the page is published and a key resolves, possibly with empty fields; the server drops a button whose target is off.
- Store CSP (`deploy/web/nginx.conf.template`): `default-src 'self'`, no inline `<style>`. Vue `:style` bindings and Vite CSS chunks pass; runtime `<style>` tags and `v-html` do not.

## A. Rendering system (Phase 3)

**Registry** (`$W/packages/storefront/src/presentations/`)
- `keys.ts`: `presentationKeys = ['motos_cruiser_1', 'motos_cruiser_2', 'motos_sport'] as const`, `type StyleKey`.
- `registry.ts`: a `ReadonlyMap<string, StyleEntry>` and `presentationFor(key: string | undefined): StyleEntry | undefined`. Lookup is `Map.get` only: `'constructor'`, `'__proto__'`, unknown and `undefined` read as Padrão. `StyleEntry = { key; home: Component; header: 'brand' | 'graphite'; loadFont: () => Promise<unknown>; suggestedColour?: PaletteColour }` (Esportiva suggests `'vinho'`). `loadFont` is a static arrow such as `() => import('@fontsource/saira-condensed/latin-700.css')`: no server string reaches an import. No pt-BR names in the web registry (they come from `Template.presentations`).
- One folder per style: `custom/`, `classica/`, `esportiva/`, each with `Home.vue`, `style.css` (custom properties under `.enc-store[data-presentation='motos_…']`) and `index.ts`; `registry.ts` imports each `index.ts`.
- `registry.test.ts` reads `backend/internal/domain/portal/presentation.go` (like `packages/ui/src/tokens.test.ts`), extracts the `PresentationKey = "…"` constants and asserts the set equals `presentationKeys`, every key has an entry, and prototype keys return undefined.

**StoreFrame** (new, exported): the storefront root `<div class="enc-store enc-density-store" :data-presentation="entry?.key" :style="brandStyle(colour)">`. `data-presentation` comes from the registry entry, never the raw string. Calls `entry.loadFont()` once. Not a size container. Variables live below it only (`--store-display-font`, `--store-header-bg`, `--store-header-ink`, `--store-ground`, `--store-surface`, `--store-accent`, `--store-heading-case`); `--enc-brand` / `--enc-primary` as today. The `conta` host never renders a StoreFrame.

**Colour roles** (`presentations/roles.ts` + test): Custom and Esportiva graphite header (#1B1D20) with white text; the owner's colour fills the primary button and is used on light grounds; on graphite it is decorative only (an underline bar), the active state also shows by weight/underline. Clássica: owner-colour header, white text, ivory ground. Test: at least 4.5:1 for every swatch against each style's ground (ivory included) and for white on each header.

**StoreHome** (new, exported; props in, events out, no router). Built in 3.2; the contract is `presentations/homeContract.ts` (`StoreHomeProps`, `StoreHomeEmits`), which every composition takes with `defineProps<StoreHomeProps>()` / `defineEmits<StoreHomeEmits>()`:
- Props: `page: StorePage`, `catalog: StoreCatalog | null`, `catalogState: CatalogState {loading: boolean, error: string | null}`, `fits: FitsState {selected: string | null, answered: boolean, nothingForSelected: boolean}`, `view: HomeView ('home' | 'kits')`, `cart: HomeCart {quantities: Record<id, number>, readyNow: Record<id, boolean>, quote: StoreQuote | null, quoting: boolean, count: number}`, `links: HomeLinks (Record<HomeTarget, string>: kits, build, order hrefs, so choices stay real `<a>` links)`, `trackingHost: string`, `preview?: boolean`. A composition derives `needsFits` (`page.filter && !fits.answered`) and the fit label from these.
- Emits: `selectFits(valueId: string | null)`, `openKit(kitId)`, `add(item: StoreItem)`, `change(item: StoreItem, quantity)`, `navigate(target: HomeTarget = 'kits' | 'build' | 'order')`, `track(token)`, `retryCatalog()`. A link emits `navigate` only on a plain click (`plainClick(event)`); a modifier or middle click follows the href.
- Root has `container: store / inline-size`; renders `presentationFor(page.presentationKey)?.home ?? PadraoHome` with the same props and re-emits every event. The app's HomeView owns the routes, the fits store, the catalog reload and the item picker (`useItemPicker`); `OptionsSheet` is HomeView's sibling of StoreHome. `/monte` (MonteOSeuView) wraps `CatalogBrowser` in its own `store` container, with OptionsSheet outside it.
- Container breakpoints: phone ≤ 640; intermediate 641–1099 (two catalog columns, no order column); wide ≥ 1100 (rail or filter column 220–240, flexible grid, order column 300–320).

**Shared parts** (`presentations/parts/`, all `@container store`):
- `KitsSection.vue` (from `apps/store/src/sections/KitsProntos.vue`), `CatalogBrowser.vue` (from `sections/MonteOSeu.vue`; gains a `category` model), `TrackingBox.vue` (from `sections/AcompanharPedido.vue`, with `trackingLink.ts` and its test).
- `StoreHero.vue`: only when `page.hero` is defined. Title defaults to `page.name`, text to `page.info?.description`; text interpolation only. Cover through `safeUrl`; `object-position` from `hero.focalPoint` clamped 0–100 via `:style`. No cover: a flat `--enc-brand` block with white text, no stock image. Button labels fixed: `kits` "Ver kits prontos", `build` "Monte o seu", `fit` `page.filter.question`; dropped again client-side when its section or filter is absent. `fit` focuses the fit control; `kits`/`build` emit `navigate`.
- `FitBar.vue`: after a choice "{words.fits}: {label}" with "Alterar" (shows FitsStep again) and "Ver tudo" (`selectFits(null)`); before a choice the existing `FitsStep`.
- `CategoryTiles.vue`: one tile per category with at least one item; photo = first item of that category with a `safeUrl` photo, else a text tile; click sets the CatalogBrowser category and scrolls to the grid; at most 8 tiles.
- `OrderAside.vue`: `OrderSummary` with `editable=false` (lines, total, sinal, "Pronto até", hint) and a primary "Ver pedido" link; empty state with no quote.

**Compositions**
- PadraoHome: today's `HomeView` content exactly (FitsStep, the two choices or the one section, kits or build, TrackingBox, AboutStore).
- Custom: graphite header, photo hero, FitBar, kits/build actions, photo category tiles (4 columns wide, 2 on a phone), product grid (`ItemCard variant="tile"`), OrderAside at wide, then TrackingBox and About.
- Clássica: owner-colour header, ivory ground, serif headings; wide: `CategoryRail` ("Catálogo de {peças}", categories plus "Kits prontos" when on) beside the hero, then a curated grid with OrderAside; phone: the rail is a native `<details>` with a 48 px `summary`, above the hero.
- Esportiva: graphite header, short hero with the fit as a labelled `BaseSelect` (label `filter.question`, options "Escolha" then values), "Alterar" focuses the select, "Ver tudo" separate; technical category strip (scrolls inside itself); wide: filter column (categories, search) + grid + OrderAside; phone: `ItemCard variant="row"` and a "Filtrar" button opening a `BaseDialog` sheet with the filters and "Ver resultados" / "Fechar".
- Cards: `ItemCard` gains `variant: 'list' | 'tile' | 'row'` (default `'list'` = today); `KitCard` gains `'tile' | 'row'`. Price, "Pronto em até", "Pronta entrega", stepper, aria-labels, kit count unchanged; no photo omits the photo area. `KitDetail`, `OptionsSheet`, `OptionChoices`, `SwapSheet`: behaviour unchanged, headings inherit `--store-display-font`.

**Store app** (`$W/apps/store/src/App.vue`): StoreFrame wraps StoreHeader, StoreMenu and main. `StoreHeader` gets `tone` and a display-font heading and is its own size container. Styled: cover not passed to the header (it is in the hero), description dropped (the hero carries it). Unpublished: styled header plus "Loja em preparação", no hero. CartBar stays outside every container, gets `readyBy?: string` and shows "Pronto até {formatWeekdayDate}" + "Se o sinal for pago hoje." only when set (every style, Padrão included); on styled home routes it is hidden at `min-width: 1100px`, where OrderAside shows the order. The OptionsSheet logic moves from `MonteOSeuView.vue` into `features/monte-o-seu/useItemPicker.ts`, used by MonteOSeuView and HomeView; HomeView renders `<StoreHome>` with `<OptionsSheet>` as a sibling.

**Admin preview parity**: `PortalPreview.vue` renders StoreFrame + StoreHeader + StoreHome with `preview` set, inside the `inert`, `role="img"` frame. `device: 'phone' | 'desktop'`: phone is a 390 px frame; desktop is a 1280 px logical frame scaled with CSS `zoom` (a ResizeObserver computes the factor), so container queries see 1280. `mergePreview` adds `presentationKey` (draft key or undefined), `hero` (the draft hero whenever a key is drafted, button dropped when the draft section or filter is off) and `fits` as "Ver tudo".

**Fonts** (OFL, latin subset, `font-display: swap`, minimum weights): `@fontsource/barlow-condensed` (700 italic, Custom), `@fontsource/libre-baskerville` (400, 700, Clássica), `@fontsource/saira-condensed` (600, 700, Esportiva). Add to the `catalog:` list in `$W/pnpm-workspace.yaml` and to `$W/packages/storefront/package.json`. Fallbacks `'IBM Plex Sans Condensed', sans-serif` (Georgia for Clássica). Check the exact CSS file names after install.

## B. Editor (Phase 4)

- **Draft** (`form.ts`): `Draft` gains `presentationKey: string` ('' = Padrão) and `hero: HeroDraft {title, text, cta: '' | HeroCta, focal: {x, y} | null}` with `heroDraft(sf)`. `lookRequest(draft, sf, version)` always sends `colour`, sends `presentationKey` only when changed (`null` for Padrão) and `hero` only when changed (`null` when all empty). `checkHero`: "Use um título de até 60 caracteres.", "Use um texto de até 160 caracteres."; server issues map through `issuesByField` (`hero.title`, `presentationKey`, …). `dirtyGroups` compares the request built from the draft with the one from the saved page.
- **Store** (`store.ts`): `saveLook` uses `lookRequest`; `saving` set only in save writes; `saveState: 'clean' | 'dirty' | 'saving' | 'saved' | 'conflict'` shown as "Alterações não salvas", "Salvando…", "Página da loja salva." or the conflict line with "Recarregar", separate from the "No ar" / "Em preparação" badge; cover upload/remove sets only `draft.hero.focal` from the answer; `useTemplate` sets `draft.presentationKey` from the answer when `presentationReset`, other unsaved values kept; `reload()` unchanged; `conflictMessage` gets the new wording.
- **Aparência** (`LookTab.vue` + new): `StyleCards.vue` (radio group: "Padrão" first, then the current Modelo's `presentations` the web registry knows; "Em uso" marks `storefront.presentationKey`; hint "Prévia com os seus itens. Salve para usar na loja."; drafting Esportiva with a colour other than vinho shows "Sugestão de cor para este estilo: Vinho." with a quiet "Usar Vinho", never changing the colour itself). `HeroFields.vue` ("Título da capa", "Texto da capa" with the design document's hints; "Botão da capa" options: "Ver kits prontos" when the draft kits section is on, "Monte o seu" when build is on, the filter question when a filter is drafted, "Sem botão"). `FocalPointPicker.vue` (only with a cover): a focusable image control; click/tap sets x/y; arrows move 1 % (Shift 10 %); "Centralizar" resets to 50/50; hint "Toque na foto para escolher o ponto principal."; accessible name "Ponto principal: {x}% na horizontal, {y}% na vertical"; the preview follows live. One "Salvar" for the tab.
- **Modelo** (`TemplateTab.vue`): new props for the current style key and name; when `!target.presentations?.some(p => p.key === currentKey)` the confirmation appends "O estilo {estilo} é só do modelo {modelo}; a página volta ao Padrão.".
- **Workspace** (`PortalView.vue`, new `PortalToolbar.vue`): toolbar with address (Abrir/Copiar), "No ar" / "Em preparação", "Estilo da página: {nome}", the "Computador" / "Celular" toggle buttons (`aria-pressed`, group "Tamanho da prévia"), the save state, Publicar or Tirar do ar. Layout by media query (admin rule): ≥ 1360 px rail | preview | panel; 901–1359 the groups as a horizontal tab list across the top, the panel | preview under it (all five tabs fit at 901 px); ≤ 900 one group, "Ver prévia" BaseDialog "Prévia da página" with "Fechar", no device toggle (preview forced to phone, as at every width below 1360). The draft lives in Pinia, so values survive; BaseDialog returns focus to "Ver prévia". `CatalogTabs.vue` gains ArrowUp/ArrowDown and `aria-orientation`. Phone toolbar: "Publicar" + "Ver prévia" in one row, "Abrir" + "Copiar" quiet in the next. Android shell: same phone layout, 48 px, `enc-sheet-actions`, no `window.open`.

## C. Steps

Every step adds Vitest/MSW tests next to its code and keeps the coverage gates; moved components move their tests.

| Step | Scope | Depends on |
| --- | --- | --- |
| 3.1 | API type exports; Fontsource deps; `keys.ts`, empty `registry.ts`, `roles.ts`, `StoreFrame.vue`; CartBar `readyBy` (Padrão included), App passes `cart.quote.readyBy`; tests (Go key match, prototype keys, contrast, CartBar date) | — |
| 3.2 | StoreHome + PadraoHome + moved parts with container queries; `useItemPicker`; HomeView and MonteOSeuView rewired; `app.test.ts`, `order.test.ts`, `e2e/store-order.mock.spec.ts` pass unchanged (Opus) | 3.1 |
| 3.3 | Custom, the reference slice: StoreHero, FitBar, CategoryTiles, OrderAside, ItemCard `tile`, StoreHeader `tone`, `custom/` + registry entry, App StoreFrame, unpublished styled page, CartBar hidden at wide (Opus) | 3.2 |
| 3.4 | Clássica: CategoryRail, `classica/`, registry line | 3.3 |
| 3.5 | Esportiva: hero fit select, category strip, filter column, FilterSheet, ItemCard/KitCard `row`, `esportiva/`, registry line | 3.3 |
| 4.1 | Draft, store, save: `form.ts`, `store.ts`, `testkit.ts`, `portal.test.ts`; wording updates | 3.1 |
| 3.6 | Admin preview through StoreHome: `PortalPreview.vue` (device, zoom, inert), `mergePreview` | 3.3, 4.1 |
| 4.2 | StyleCards, HeroFields, FocalPointPicker, LookTab, TemplateTab confirmation | 4.1 |
| 4.3 | Workspace: `PortalView.vue`, `PortalToolbar.vue`, CatalogTabs orientation | 3.6, 4.2 |
| 3.7 | Store e2e: `store-mock.ts` options; `e2e/store-styles.mock.spec.ts` (store + store-phone) for all three styles: landmarks, fit first + "Ver tudo", tiles/rail/Filtrar narrowing, anonymous order to "Pedido feito" with "Pronto até", missing cover/photos, no overflow at 390 and 320; CartBar sticks to the viewport, sheets cover it | 3.4, 3.5 |
| 4.4 | Portal e2e: `portal-mock.ts`; `portal-styles.mock.spec.ts` (switch Custom → Clássica → Esportiva, Salvar, PUT body, reload "Em uso", Computador/Celular, focal arrows, Modelo reset sentence, conflict + Recarregar); `phone-portal-styles.mock.spec.ts` (one group, Ver prévia → Fechar keeps an unsaved "Título da capa", 48 px, no overflow); update `portal.mock.spec.ts`, `phone-portal.mock.spec.ts` | 4.3 |
| 4.5 | Visual batch at 1440, 900, 390, 320 for all styles and the editor; one fix batch; DESIGN.md storefront tokens and font provenance (main session) | all |

Reviewers: web-reviewer after every step; tenancy-security-reviewer after 3.3 and after 3.7 (Map lookup, no server-string imports, `safeUrl`, text-only hero, focal clamp, CSP, `conta` untouched); an Opus parity review after 3.6.

Verification (from `$W`): `pnpm install --frozen-lockfile`; `pnpm lint`; `pnpm typecheck`; `pnpm -r test`; `pnpm --filter @encomendo/admin build`; `pnpm --filter @encomendo/store build`; `pnpm exec playwright test --project=store --project=store-phone`; `pnpm exec playwright test --project=chromium portal.mock.spec.ts portal-styles.mock.spec.ts`; `pnpm exec playwright test --project=phone phone-portal.mock.spec.ts phone-portal-styles.mock.spec.ts`; `pnpm --filter @encomendo/android test`; from the root `make lint test`.

## D. Decisions taken (defaults, 2026-12-02)

1. Wording added to the design document: fit bar "{Serve em}: {valor}" · "Alterar" · "Ver tudo"; Clássica "Catálogo de {peças}"; Esportiva "Filtrar" sheet with "Ver resultados" / "Fechar"; vinho suggestion "Sugestão de cor para este estilo: Vinho." with "Usar Vinho"; toolbar "Estilo da página: {nome}"; device group "Tamanho da prévia"; focal picker name "Ponto principal: {x}% na horizontal, {y}% na vertical". The add button stays "Adicionar". The bar's date uses `formatWeekdayDate`.
2. Preview photos: no catalog photos in the preview (text fallbacks); cover and logo show. Follow-up: signed item photos from `GET /portal/preview`.
3. Content width stays 1200 px; the three-zone editor appears at viewports of 1360 px and up.
4. "Computador" is a 1280 px logical frame scaled with `zoom`; the default device is "Celular". "Computador" and its toggle exist only from 1360 px (the three-zone layout); below it the preview is a phone, and the owner's choice is kept for when the window grows again.
5. Cart bar while requoting keeps the last total and date with "Atualizando o total…"; no date while `quote === null`.
6. On wide styled homes the cart bar is hidden where OrderAside shows the order; phones always get the bar.
7. Style cards offer only server styles the web registry knows.
8. A saved button whose target is later turned off stays saved and selected in the editor; preview and server drop it.
9. The preview shows the whole catalog, no sample cap; the "Prévia: mostra só o que está marcado No portal." hint stays.
10. CartBar and every sheet stay outside `container-type` elements; e2e checks they fix to the viewport.
11. Fonts: minimum weights, `font-display: swap`, Plex Condensed / Georgia fallbacks.
