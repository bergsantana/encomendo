# Web (Vue 3 + TypeScript)

pnpm workspace with two apps that share `packages/api` and `packages/ui`. The full layout is in `docs/architecture.md` section 8.1.

- `apps/admin`: the management app for owners, admins and staff, on desktop and on phones. Every screen works at phone sizes too, because the Android app opens it (ADR 0029).
- `apps/android`: the Android shell, a Capacitor project that opens the hosted admin. It holds no UI of its own.
- `apps/store`: each tenant's store page at `{slug}.encomendo.com.br` (Kits prontos, Monte o seu, checkout, tracking), plus the client area (Minhas encomendas, also at `conta.encomendo.com.br`). Login is optional and never blocks ordering or tracking.

## Commands

```bash
pnpm install --frozen-lockfile
pnpm lint                    # eslint, whole workspace
pnpm -r typecheck            # vue-tsc --noEmit
pnpm -r test                 # vitest
pnpm --filter admin dev      # one app
pnpm api:types               # regenerate packages/api/src/types from docs/api/openapi.yaml
pnpm e2e                     # playwright against docker compose
```

The skeleton (milestone 1) defines these scripts in the root `package.json`. Keep these names so every session runs the same commands.

## Layers inside a feature

`features/<name>/views/*.vue` → `features/<name>/store.ts` (Pinia) → `packages/api/<context>.ts` → `packages/api/http.ts`

- **Views** compose components and read store state. No business logic and no API calls.
- **Components** take props and emit events. They never call `fetch` or the API package.
- **Stores** hold feature state and call the API package. Totals, deposits, ready-by dates and alerts come from the API; the client only displays them, so web and Android can never disagree.
- **`packages/api`** is the only code that talks HTTP. `http.ts` handles the base URL, JSON, problem+json → `ApiError`, and one refresh on a 401.
- DTO types come only from `packages/api/src/types/`, which is generated from the OpenAPI spec. Never edit it by hand; change the spec and regenerate.
- Feature folders follow the menu (`hoje`, `pedidos`, `compras`, `producao`, `estoque`, `catalogo`, `clientes`, `financeiro` …). Code inside them is English.

## TypeScript and Vue style

- `<script setup lang="ts">` and the Composition API only. No Options API, no mixins.
- `strict: true`. No `any`, no `@ts-ignore`. Use `unknown` and narrow it.
- `defineProps<{…}>()` and `defineEmits<{…}>()` with types. Give props defaults with `withDefaults`.
- Pinia setup stores (`defineStore('pedidos', () => { … })`). One store per feature; shared session state lives in `stores/session.ts`.
- Composables (`useX`) for reusable behavior: `usePermission`, `usePagination`, `useForm`. A composable returns refs and functions, never DOM.
- Names: components `PascalCase.vue`, composables `useCamelCase.ts`, stores `camelCase.ts`. Base UI components start with `Base` (`BaseButton`).
- Doc comments (`/** … */`) on exported functions, composables, stores and non-obvious props.

## Auth and permissions

- The access token lives in memory only (session store). The refresh token is an httpOnly cookie that JavaScript never reads. On load, call `/auth/refresh`.
- `usePermission('order:write')` and route `meta.permission` only hide UI. The backend is the authority, so never skip an API call because the UI decided.
- The store app talks to `/api/v1/store/*` (tenant from the Host) and, for logged-in clients, `/api/v1/me/*`. It never calls admin routes.

## Product and design rules

From `docs/product/` and the Repair Shop design system:

- All UI text is pt-BR, with the exact wording in the product docs. Niche words (Peças/Produtos, Moto/Ambiente, Montagem/Instalação) come from the tenant's template config, never from string literals in components.
- **Status labels come from the order's status workflow**: each store picks its own list. Show the label the API sends; on the store page, show the client label. Choose the badge color from the status's **phase**, never from its label or key, and never branch on a label.
- The store page and client area never show supplier, cost, margin or "Pode atrasar". Use the store types from the API; never reuse admin types there.
- Status is always **icon + word**, never color alone. Use the status tokens; never invent colors. Alerts ("Pode atrasar", "Atrasada") sit on top of the status with their own icon and word.
- Graphite does actions; color only means status. One primary button per screen.
- Safety yellow `#FFC800` only for the logo mark, selection and focus. Never for text, never for status.
- Money and quantities: ink color, bold, tabular figures. Format money from integer cents with `Intl.NumberFormat('pt-BR', { style: 'currency', currency })`. Never parse money into floats for arithmetic.
- Type: IBM Plex Sans (Condensed for dense tables), IBM Plex Mono for codes like P-0231. Icons: Tabler outline.
- Sizes: admin 14 px body, 13 px tables, 32 px controls. Store page: mobile-first, 16–17 px body, 48 px controls. Workshop sizes (Receber itens): 18 px text, 56 px targets, a 64 px main action, through the `enc-workshop` class (`tokens.css`), at phone and tablet widths (1023 px and narrower; ADR 0035).
- The store page has one controlled layout per style, from a code-owned registry (`packages/storefront/src/presentations/`, keys equal to the backend's, ADR 0036), and one shared commerce implementation under all of them. Tenants choose a style (Padrão is today's layout), logo, brand color, cover (with focal point and hero text) and which sections show, and (ADR 0037) the page colours from validated roles, header links and cart, the strip under the banner, the price display and the footer. Theme colours reach components only as the `--enc-*`/`--store-*` variables `themeVariables` sets on the store frame; never hard-code a colour in a store component. Never render tenant-supplied HTML or scripts: the client login cookie is shared across `*.encomendo.com.br`.
- WhatsApp is always a `wa.me` link the API returns. Open it; don't build it in the client.
- Avoid gradients, glass effects, emoji, stock photos and donut charts.

## Phone layouts (admin)

Two layouts, one breakpoint: desktop, and phone at 640 px wide or less (design size 390 × 844). Decide layout in CSS; use script only for behaviour.

- Write `@media (max-width: 640px)` in the component, after the desktop rules. The number is `phoneMaxWidth` in `packages/ui/src/responsive.ts`; a CSS custom property cannot sit in a media query, so it is repeated.
- `tokens.css` raises `--enc-control-height` to 48 px at phone width, so `BaseButton`, `BaseInput` and `BaseSelect` follow. Links and menu entries set `min-height: var(--enc-control-height)`.
- Tables become cards with the `enc-cards` class on the `<table>`: a `data-label` on each `<td>`, and `enc-cards__actions` on the actions cell. The header row stays for screen readers. Every button keeps its accessible name.
- A list the owner scans (Pedidos, Hoje's "Próximas entregas", Estoque) adds `enc-cards--rows` to the `enc-cards` table so each record is two or three lines instead of a tall card: the title cell takes `enc-cards__title`, the status cell `enc-cards__aside` (with `enc-cards--aside` on the table, so it shares the title's line), a line of text such as the customer `enc-cards__line`, and numbers or dates `enc-cards__meta` (their caption turns into an inline label). Catálogo, Financeiro and Clientes use it too, with their less important fields as `enc-cards__meta` cells that wrap onto later lines; keep the plain `enc-cards` only for a table whose record cannot be read in four lines. The caption of an actions cell is always hidden.
- `BaseDialog` (dialog and drawer) is a full-screen sheet at phone width. A phone has no Escape key and no backdrop to tap, so every dialog's slot carries its own "Fechar" or "Cancelar".
- `enc-sheet-actions` (`tokens.css`) puts a sheet's "Salvar", "Cancelar" or "Fechar" in a sticky footer at phone width, so a long form never hides them. Put it on a block that is a direct child of the dialog's slot (or of the form that fills it), never nested in another scroller or wrapper with its own padding: it cancels the sheet's 16 px padding and sticks to the sheet body, whose `scroll-padding-bottom` keeps a focused field clear of it.
- **Bottom navigation bar (ADR 0035):** at phone width the admin shows a bar of Hoje, Pedidos, Compras and "Mais" (which opens the drawer). A slot is drawn only when the role may open it and the store has it on; the current slot has a 3 px yellow bar on its top edge. The page keeps a bottom padding equal to the bar and the safe area. It is not drawn on Receber itens or Estoque "Contagem" (`meta.hideBottomNav` and `useHoldSheet`) and not while a sheet is open, so it never covers a sticky "Salvar". The top bar keeps its "Menu" button.
- `enc-workshop` (`tokens.css`) is the third size tier, for the screen used with dirty hands: put it on the screen's root and 18 px text, `--enc-control-height: 56px` and a 64 px primary `BaseButton` follow, at phone and tablet widths (`max-width: 1023px`, ADR 0035). From 1024 px up the screen uses the normal admin density; only the "Tudo certo" / "Com defeito" pair on Receber itens stays large (48 px, `enc-check-pair`). Receber itens, Estoque "Contagem" and Produção use it; do not add it to other screens without a product reason.
- `enc-check` (`tokens.css`) is a checkbox or radio with its words as one `<label>`. Its base style (flex row, 8 px gap) applies at every width; at phone width the label is also at least 48 px tall and the box 24 px. Put the `<input>` inside the label.
- `useIsPhone()` and `useMediaQuery()` follow a media query as a ref; `trapTab()` keeps Tab inside a container. They are for focus behaviour (the menu drawer, `BaseDialog`), never for choosing what to render. The one exception is the bottom navigation bar (ADR 0035), which is not drawn at all on desktop so that its absence is literal and testable; it also hides itself on routes with `meta.hideBottomNav` and while a sheet is open (`useSheetOpen()`, `useHoldSheet()` in `packages/ui`).
- Never set `inert` to `false`; set it or remove it (an older WebView reads the bare attribute as inert).
- Playwright: the `phone` project runs the `e2e/phone*.spec.ts` files at 390 × 844 and checks `scrollWidth <= innerWidth`. `openMenu(page)` in `e2e/support.ts` opens the drawer when there is one.

## Page structure and spacing (admin)

Every admin screen is built from the same few pieces in `packages/ui`, so titles, gaps and links look the same everywhere. `DESIGN.md` at the repo root describes the look; this is how to build it.

- **`PageHeader`** opens the screen: its one `<h1>`, an optional context line (a date, a count) in the default slot, and the screen's buttons in the `actions` slot. The one primary button of the screen goes there. Never write a bare `<h1>` in an admin screen.
- **`PageSection`** titles a block under it with an `<h2>` (`level="3"` inside another section). Headings never skip a level.
- **`PageToolbar`** is the filter row above a list: filters and search in the default slot, the add button in `end`. Controls line up on their bottom edge; on a phone it is one column.
- **`ActionMenu`** is the "Mais ações" disclosure: one button that opens a short list of the secondary actions of a screen, so a screen shows one primary button and not a row of equal ones. It closes on Escape, outside click and choice. Use it when a screen has three or more secondary actions; two stay as visible buttons.
- **One next step:** where a screen offers several moves, show the usual one as the primary button and put the rest behind a quiet disclosure ("Outros status" on the order screen). The API decides what is allowed; the screen only chooses which allowed move comes first.
- **Spacing** comes from `--enc-space-1` to `--enc-space-6` (4, 8, 12, 16, 24, 32 px). Use `gap` for the rhythm between siblings, the small steps inside a group and the large ones between groups. Do not write a new pixel value for a gap; if no step fits, say why in a comment.
- **Type** sizes for the page title, section title and stat are `--enc-text-page`, `--enc-text-section` and `--enc-text-stat`. The page title is 20 px on a phone.
- **Content width:** the page column stops at `--enc-content-max` (1200 px). Do not set a width on a whole screen. The one exception is `meta.wide` on the route (Página da loja, ADR 0036), which lifts the column to 1680 px for a three-zone workspace.
- **Links** need no CSS in the admin: `tokens.css` draws every `a` in ink, underlined, thicker on hover. Only a link that is really a card or a menu entry sets its own look, with `text-decoration: none` and a class.
- **Buttons** have three variants: `primary` (once per screen), `secondary`, and `quiet` for the low-weight action beside them ("Cancelar", "Ver todos"). A quiet button has no border, so one that stands alone in its block ("Abrir conversa no WhatsApp", a fix inside the delay banner) starts with an icon, or a chevron when it opens something, so it still reads as a control. A button may hold an icon beside its words; `BaseButton` keeps them centred and apart. Hover and pressed states are greys (`--enc-hover`, `--enc-pressed`), never a status colour. A state change may fade over `--enc-duration` with `--enc-ease`; both are 0 for people who ask for reduced motion.
- **Wide forms:** where the content column has room (from 1101 px up for Novo pedido, because the 220 px menu takes its share; 1024 px for the invite form in Equipe), a form with a summary or a side card puts it in a right column of about 320 px, sticky for the summary; the DOM order stays the reading order (groups, then the review column with the summary and the commit buttons), and below that width everything is one column. The groups of a long form are white sheets (`PageSection` with `surface`, or a fieldset whose legend is the sheet's title), never nested.
- **Whole row as the target:** a list whose row opens one thing (Pedidos, Hoje's "Próximas entregas", Clientes, Catálogo) puts `enc-rows-linked` on the `<table>` and `enc-row-link` on the row's main link or button, so a click anywhere on the row opens it. The link stays the one tab stop, with its focus ring drawn around the whole row; any other control in the row (a switch, a button) stays clickable above it. Do not use it on a table whose rows have several different actions (Estoque, Compras).
- A link or button inside a phone card is at least 44 px tall (`tokens.css` does it for `table.enc-cards td a`).

## Accessibility

- Every interactive element is reachable by keyboard and has a visible focus ring (yellow).
- Form fields have labels. Errors are announced next to the field, in pt-BR.
- Text contrast meets WCAG AA. The status tokens were chosen for it, so don't override them.

## Testing

- Vitest + Vue Test Utils for components, stores and composables. MSW mocks the API at the network level; never mock `packages/api` functions.
- Test what the user sees: query by role and label text, not by CSS class.
- Test status badges with at least two different workflows, so nothing depends on one preset's labels.
- Playwright for the main flows: admin login, order through the workflow to handover, receiving; store page Monte o seu, checkout without login, tracking by link.
- Every bug fix starts with a failing test.
