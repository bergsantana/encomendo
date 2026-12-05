---
name: Encomendo
description: A well-kept workshop for made-to-order shops. Graphite does actions, colour only means status.
colors:
  bench-ground: "#f5f4f0"
  clean-sheet: "#ffffff"
  hover-grey: "#eceae4"
  graphite-lift: "#34373c"
  chalk-line: "#e3e1da"
  graphite-ink: "#1b1d20"
  slate-text: "#545860"
  worn-steel: "#7d796f"
  pressed-grey: "#e3e1da"
  safety-yellow: "#ffc800"
  planned-fill: "#e5e9ee"
  planned-text: "#36414d"
  waiting-fill: "#fde9d6"
  waiting-text: "#7a3300"
  assembly-fill: "#e1edf9"
  assembly-text: "#0a4478"
  ready-fill: "#dff1e3"
  ready-text: "#145226"
  alert-fill: "#fbe3e3"
  alert-text: "#981418"
  delivered-fill: "#e5ebe7"
  delivered-text: "#36423a"
typography:
  stat:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "28px"
    fontWeight: 600
    lineHeight: "32px"
    fontFeature: "tnum"
  display:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "36px"
    fontWeight: 600
    fontFeature: "tnum"
  headline:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "32px"
    fontWeight: 600
  title:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "18px"
    fontWeight: 600
  section:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "19px"
    fontWeight: 600
  body:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "14px"
    fontWeight: 400
  body-store:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 400
  table:
    fontFamily: "IBM Plex Sans Condensed, IBM Plex Sans, system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 400
  label:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "12px"
    fontWeight: 600
    lineHeight: "16px"
  code:
    fontFamily: "IBM Plex Mono, ui-monospace, monospace"
    fontSize: "14px"
    fontWeight: 400
rounded:
  badge: "4px"
  card: "8px"
  mark: "6px"
spacing:
  xs: "4px"
  sm: "8px"
  md: "12px"
  lg: "16px"
  xl: "24px"
  page: "32px"
components:
  button-primary:
    backgroundColor: "{colors.graphite-ink}"
    textColor: "{colors.clean-sheet}"
    rounded: "{rounded.card}"
    height: "38px"
    padding: "0 14px"
  button-secondary:
    backgroundColor: "{colors.clean-sheet}"
    textColor: "{colors.graphite-ink}"
    rounded: "{rounded.card}"
    height: "38px"
    padding: "0 14px"
  input-field:
    backgroundColor: "{colors.clean-sheet}"
    textColor: "{colors.graphite-ink}"
    rounded: "{rounded.card}"
    height: "38px"
    padding: "0 10px"
  card:
    backgroundColor: "{colors.clean-sheet}"
    textColor: "{colors.graphite-ink}"
    rounded: "{rounded.card}"
    padding: "12px 16px"
  status-badge-planned:
    backgroundColor: "{colors.planned-fill}"
    textColor: "{colors.planned-text}"
    typography: "{typography.label}"
    rounded: "{rounded.badge}"
    padding: "2px 6px"
  status-badge-waiting:
    backgroundColor: "{colors.waiting-fill}"
    textColor: "{colors.waiting-text}"
    typography: "{typography.label}"
    rounded: "{rounded.badge}"
    padding: "2px 6px"
  status-badge-assembly:
    backgroundColor: "{colors.assembly-fill}"
    textColor: "{colors.assembly-text}"
    typography: "{typography.label}"
    rounded: "{rounded.badge}"
    padding: "2px 6px"
  status-badge-ready:
    backgroundColor: "{colors.ready-fill}"
    textColor: "{colors.ready-text}"
    typography: "{typography.label}"
    rounded: "{rounded.badge}"
    padding: "2px 6px"
  status-badge-delivered:
    backgroundColor: "{colors.delivered-fill}"
    textColor: "{colors.delivered-text}"
    typography: "{typography.label}"
    rounded: "{rounded.badge}"
    padding: "2px 6px"
  alert-badge:
    backgroundColor: "{colors.alert-fill}"
    textColor: "{colors.alert-text}"
    typography: "{typography.label}"
    rounded: "{rounded.badge}"
    padding: "2px 6px"
  menu-link-active:
    backgroundColor: "{colors.bench-ground}"
    textColor: "{colors.graphite-ink}"
    rounded: "{rounded.card}"
    padding: "8px 10px"
---

# Design System: Encomendo

## Overview

**Creative North Star: "The Well-Kept Workshop"**

The system is a tidy bench: graphite tools laid out on a warm grey ground, every one with a job. The words are the product's own (P-0231, C-0012, "Pode atrasar", "Tudo certo") and the surfaces stay out of their way. Calm, plain and trustworthy. Nothing decorates; a thing is on the bench because it is used. The name and the intent come from the shared tokens file, which describes the system as "calm, a well-kept workshop: graphite does actions, color only means status".

One system serves three situations. The **admin** is dense and quiet, for an owner at a desk or a counter (14 px body, 13 px tables, 38 px controls, 48 px on a phone). The **store page** is the same language at client-phone size (16 px body, 48 px controls), with one place for the shop's own colour. The **workshop tier** (Receber itens, Estoque "Contagem", Produção) enlarges everything for dirty hands on a phone or tablet (1023 px and narrower): 18 px text, 56 px controls, a 64 px primary button. On a desktop monitor those screens use the admin sizes, and only "Tudo certo" / "Com defeito" stays large.

The following rejections are confirmed by the project's own rules: gradients, glass effects, emoji, stock photos and donut charts.

**Key Characteristics:**
- Flat, hairline-bordered surfaces on a warm grey ground; depth only where a layer really floats.
- One graphite primary action per screen; everything else is an outlined secondary.
- Colour means status, always paired with an icon and a word, never alone.
- Safety yellow marks selection and focus, never text and never status.
- IBM Plex throughout: Sans for words, Condensed for dense tables, Mono for codes.
- Money and quantities in bold tabular figures; codes in mono.

## Colors

A warm, bench-grey ground with white sheets and graphite ink. One accent, reserved. Six status families that carry all the meaning.

### Primary
- **Graphite Ink** (#1b1d20): the one action colour. Fills the primary button, and is the text colour on every surface. It is also the store page's "Grafite" brand swatch.

### Accent
- **Safety Yellow** (#ffc800): the logo mark, the current selection (active menu entry, selected tab, selected card) and the keyboard focus ring. Never used for text, never for status.

### Neutral
- **Bench Ground** (#f5f4f0): the page background, and the active menu entry's fill.
- **Clean Sheet** (#ffffff): cards, tables, fields, menu, dialogs and drawers.
- **Chalk Line** (#e3e1da): hairlines between and around sheets, and table row dividers.
- **Slate Text** (#545860): secondary text, hints and the small labels above values.
- **Worn Steel** (#7d796f): the edge of secondary buttons, fields and chips, where a control must read as a control.
- **Hover Grey** (#eceae4) and **Pressed Grey** (#e3e1da): the fill of a secondary or quiet button under the pointer and while pressed. Greys only, never a status colour.
- **Graphite Lift** (#34373c): the primary button's fill on hover.
- **Tinted Sheet** (#fcfbf8, `--enc-surface-tint`): the half of a band that holds the next step, such as the order's "Envio" and "Próximo status" beside "Entrega prevista" (admin v2).
- **Selection** (#fff0a7, `--enc-selection`): selected text in the admin, Safety Yellow thinned so the ink stays readable.

### Status (fill and text pairs)
- **Planned**, cool grey (#e5e9ee / #36414d): rascunho, aguardando sinal, confirmado.
- **Waiting**, warm sand (#fde9d6 / #7a3300): buying, items on the way.
- **Assembly**, calm blue (#e1edf9 / #0a4478): montagem.
- **Ready**, green (#dff1e3 / #145226): pronto, tudo certo.
- **Alert**, soft red (#fbe3e3 / #981418): "Pode atrasar", "Atrasada", and field errors.
- **Delivered**, grey-green (#e5ebe7 / #36423a): entregue, retirado.
- **Neutral**: ground fill and Slate Text with a Worn Steel inner outline, for cancelled orders.

The status colour comes from the order's phase, never from its label or key.

### Store brand swatches
The store page header band and its main button take one of ten dark tenant colours (grafite, azul, verde, vinho, laranja, petroleo, roxo, marrom, oliva, indigo), each checked at 4.5:1 against white text. The brand colour is a ground for white text and, under a store style (ADR 0036), also text on that style's light ground and surface; every swatch is tested at 4.5:1 against each style's ground (`packages/storefront/src/presentations/roles.test.ts`).

### Named Rules
**The Colour-Means-Status Rule.** Outside the store's own brand swatch, a colour other than graphite, white and the greys appears only as a status, with an icon and a word. One exception: a warning to act on, such as the order's document that differs from the customer's record, borrows the Waiting pair as a callout, always with its sentence and its link.
**The One Yellow Rule.** Safety Yellow marks where you are or what you are on (selection, focus, the logo). It is never text, never a status and never a fill for a button.

## Typography

**Display and body font:** IBM Plex Sans (with system-ui, sans-serif), 400 and 600 only.
**Dense font:** IBM Plex Sans Condensed (400) for table cells.
**Mono font:** IBM Plex Mono (400) for order, purchase and other codes such as P-0231 and C-0012.

**Character:** A sturdy, slightly technical humanist sans with a mono for codes. It reads like labels on a shelf. Fonts are bundled, never loaded from a CDN. Latin subset, which covers pt-BR accents.

**Store style display fonts** (ADR 0036): only on the store page, only for headings (`--store-display-font`), and loaded only for the style in use; Plex stays the face for body, prices, fields and buttons.

| Style | Face | Weights | Source and licence |
| --- | --- | --- | --- |
| Custom | Barlow Condensed, italic, uppercase headings | 700 italic | `@fontsource/barlow-condensed` 5.3, SIL OFL 1.1, © 2017 The Barlow Project Authors |
| Clássica | Libre Baskerville, upright | 400, 700 | `@fontsource/libre-baskerville` 5.3, SIL OFL 1.1, © 2012 The Libre Baskerville Project Authors |
| Esportiva | Saira Condensed, upright, uppercase headings | 600, 700 | `@fontsource/saira-condensed` 5.3, SIL OFL 1.1, © 2016 The Saira Project Authors |

Style tokens live below the store page root (`.enc-store[data-presentation=…]`) and never reach the admin chrome or the client area: `--store-display-font`, `--store-header-bg`, `--store-header-ink`, `--store-ground`, `--store-surface`, `--store-accent`, `--store-heading-case`.

### Hierarchy
Line height is set only on badges (16 px) and the stat number (32 px); everything else uses the browser's normal line height.

- **Stat** (600, 28 px, 32 px line): the big number on a summary card (Hoje, Financeiro). A sentence such as "12 de 40 unidades" drops to 18 px.
- **Display** (600, 36 px, 30 px on a phone, tabular): the one figure an admin screen leads with, such as an order's "Entrega prevista" (`--enc-text-display`, admin v2).
- **Headline** (600, 32 px, 24 px on a phone, −0.025 em): the admin page title (`PageHeader`), with a record's status badge beside it, outside the h1. A store-page screen title stays 1.5 rem. Always the screen's one h1.
- **Title** (600, 18 px): a dialog title, store section titles at 1.25 rem, and the workshop body size.
- **Section** (600, 19 px, 17 px on a phone, −0.012 em): a block heading under the page title (`PageSection`, an h2). Some older panels still set 15 or 16 px; they move to the token as they are touched.
- **Body** (400, 14 px admin, 16 px store, 18 px workshop): running text and field values.
- **Table** (400, 13 px, Condensed): the cells of a table.
- **Label** (600, 12 px): badges and chips. The small caption above a value in a phone card is 12 px, 400, Slate Text.

### Named Rules
**The Tabular Money Rule.** Money and quantities are Graphite Ink, 600, with tabular figures (the `enc-number` class). Money is formatted from integer cents with `Intl.NumberFormat('pt-BR')`.
**The Code Rule.** An order or purchase code is set in Plex Mono (`enc-code`), never in the sans.

## Layout

A fixed 220 px left menu (an icon beside every entry, and a rule above the store's page and its administration) and a fluid content column on desktop; the content has 34 px of padding above, 64 px below and 32 px at the sides (48 px from 1440 px). Blocks that stand side by side are white sheets on the ground (`PageSection` with `surface`: hairline edge, 8 px corners, 19 × 21 px inside, 13 × 14 px on a phone); a sheet never holds another sheet (admin v2, `docs/design/admin-ui-v2/`). There is one breakpoint, **640 px**, below which the menu becomes a drawer behind a "Menu" button in a sticky top bar, content padding drops to 16 px and every control grows to 48 px. A 390 × 844 phone is the design size. Tables become stacked cards (the `enc-cards` class): each cell carries its column name above the value, and actions sit in a wrapping row.

Spacing is built from a 4 px base with six named steps, `--enc-space-1` to `--enc-space-6`: 4, 8, 12, 16, 24, 32. Small steps hold a group together, large ones separate groups. Older components still write their own pixel values; they move to the steps as they are touched. Every admin screen opens with `PageHeader` (title, context line, actions), titles its blocks with `PageSection` and puts its filters in `PageToolbar`. The content column stops at 1200 px (`--enc-content-max`).

Dialogs are 640 px wide and drawers 560 px; on a phone both become a full-screen sheet whose Save/Cancel buttons stay in a sticky footer (`enc-sheet-actions`). The store page is designed mobile-first, with one controlled layout per style (ADR 0036): Padrão (a single centred column), Custom, Clássica and Esportiva, each a code-owned composition over one shared commerce implementation. The shop chooses a style and changes logo, brand colour, cover photo, the "Capa" text and button target, the cover's focal point and which sections show; it never changes the layout itself. Style layouts follow the width of the page's own container (container queries: phone up to 640 px, intermediate to 1099 px, wide from 1100 px), so the admin preview draws the real phone composition inside a desktop window.

Three size tiers share the same components through CSS variables: `enc-density-admin`, `enc-density-store` and `enc-workshop`.

## Elevation & Depth

Flat by default. Surfaces are separated by a 1 px Chalk Line hairline and by the white-on-ground contrast, not by shadow. Only a layer that really floats gets a shadow: a dialog, a drawer and the phone menu (`box-shadow: 0 4px 24px rgb(27 29 32 / 20%)`) over a 40 % graphite scrim. On a phone, sheets drop their shadow and their rounding.

Selection is drawn as an inset line, not as a lift: a 3 px yellow bar on the left of the active menu entry (`inset 3px 0 0`), a 3 px yellow underline on the selected tab (`inset 0 -3px 0`), a 2 px yellow inset ring on a selected card (`inset 0 0 0 2px`). The neutral badge uses a 1 px Worn Steel inset outline.

### Named Rules
**The Flat-Until-It-Floats Rule.** Nothing casts a shadow at rest. A shadow means "this sits above the page".

## Shapes

Quiet and squared-off: 8 px corners on buttons, fields, cards and dialogs, 4 px on badges and chips, 6 px on the logo mark. Borders are always 1 px. The logo mark is a rounded Safety Yellow square. Corners at the phone's full-screen sheets are square. Icons are Tabler outline at 14 px (badges) to 24 px, stroke 2.

## Components

### Buttons
- **Shape:** 8 px corners, 600 weight, 38 px high (48 px on a phone, 56 px in the workshop tier), 14 px side padding.
- **Primary:** Graphite Ink fill, white text, graphite border. One per screen. In the workshop tier it is 64 px high.
- **Secondary:** Clean Sheet fill, Graphite Ink text, 1 px Worn Steel border. Every other action.
- **Disabled:** 50 % opacity, `not-allowed` cursor.
- **Quiet:** transparent, no visible border, graphite text, for the low-weight action beside a primary or secondary ("Cancelar", "Ver todos"). Alone in its block it starts with an icon (a chevron when it opens something), because without a border the icon is what shows it can be pressed.
- **States:** hover fills secondary and quiet buttons with Hover Grey (#eceae4) and lightens the primary to Graphite Lift; pressed uses Pressed Grey (#e3e1da). Fills change over 120 ms with an ease-out curve, and not at all for people who ask for reduced motion. Keyboard focus in the admin is a 2 px Graphite Ink outline 3 px out with a 5 px Safety Yellow halo, the same on every element, so it reads on the sheets and on the ground alike; the store page keeps the 2 px yellow outline.

### Fields
- **Style:** white, 1 px Worn Steel border, 8 px corners, 10 px side padding, 38 px high (48 px on a phone). A password field has a "Mostrar senha" / "Ocultar senha" button inside it, on the right, as tall as the field. The label is always visible above the field in 600 weight; the gap between them is 4 px.
- **Error:** the border turns Alert text red and a message with an alert icon sits under the field. **Hint:** Slate Text under the field.

### Status and alert badges
- **Style:** inline, 12 px 600 text, 4 px corners, 2 px by 6 px padding, a 14 px icon at the left. The fill and text come from the phase's status family; an alert ("Pode atrasar", "Atrasada") is a second, separate badge in the Alert family.

### Links
- Every admin link is Graphite Ink, underlined (1 px, 3 px offset), and 2 px thick on hover. The browser's blue never shows. A link that is really a card or a menu entry sets its own look instead. In a phone card a link is at least 44 px tall.

### Cards / Containers
- **Corner style:** 8 px. **Background:** Clean Sheet. **Border:** 1 px Chalk Line. **Padding:** 12 to 16 px. No shadow. The summary card is a link-shaped card: a Slate Text label above a 28 px stat.

### Tabs
- Plain text buttons in a row with a Chalk Line baseline, 8 px by 14 px padding. The selected tab is 600 weight with a 3 px Safety Yellow underline. The row scrolls sideways on a phone, never the page.

### Action menu
- A secondary button, "Mais ações", that opens a short list of the screen's other actions in a white panel (8 px corners, 1 px Chalk Line border, the floating-layer shadow) on desktop, and in the page flow on a phone. It closes with Escape, a click outside or a choice. One primary button per screen stays visible beside it; the rest of the actions live here.

### Rows
- A list row that opens one record is clickable all over: the pointer fills it with Hover Grey on desktop, and keyboard focus draws the yellow ring around the whole row. Its other controls keep their own targets. A verb shown in a row (such as "Resolver" on Hoje) is drawn as an outlined secondary button inside the row's link, so the most urgent thing on the screen reads as something to press.

### Chips
- 1 px Worn Steel border, 4 px corners, white fill, 600 text, control height.

### Navigation
- A white 220 px menu with a Chalk Line right edge: logo mark and name, the store name in Slate Text, the entries as text links (8 px by 10 px, 8 px corners), the account block at the bottom. The active entry has a Bench Ground fill, 600 weight and the 3 px yellow bar. On a phone it is a drawer from the left, 300 px at most, with a scrim.
- **Bottom bar (phone):** a flat bar of Hoje, Pedidos, Compras and "Mais" (the drawer), a hairline on its top edge and no shadow. Each slot is at least 48 px tall: a 24 px outline icon over a 12 px word. The current slot has a 3 px Safety Yellow bar on its top edge and bold text. Slots follow the role and the store's features. It is not drawn on screens with their own sticky bottom bar or while a sheet is open.

### Dialogs and drawers
- White, 8 px corners (drawers square), a header with a hairline, an 18 px title, scrolling body. Full-screen on a phone with the actions in a sticky footer.

### Tables
- Condensed 13 px. A table of records stands on a white sheet (`ListSheet`: hairline edge, 8 px corners, 19 px at the sides) on a desk; at phone width the sheet drops its chrome and the table becomes a stack of cards using the `enc-cards` class. Lists the owner scans (orders, upcoming deliveries, stock, catalogue, receivables, customers) become compact rows of two or three lines (`enc-cards--rows`): the code and status on the first line, the customer on the second, and the numbers inline with short labels. Their less important fields wrap onto later lines, so a record is about four lines at most.

## Do's and Don'ts

### Do:
- **Do** use one graphite primary button per screen and make every other action the outlined secondary.
- **Do** show every status as an icon plus a word, with the colour taken from the order's phase.
- **Do** format money from integer cents in bold tabular figures, and set codes in Plex Mono.
- **Do** open every admin screen with `PageHeader`, title its blocks with `PageSection` and build gaps from the `--enc-space-*` steps.
- **Do** keep controls at 38 px on desktop, 48 px on a phone, 56 px in workshop screens, and add the sheet footer to every dialog form.
- **Do** keep each store style's layout fixed in code; the shop picks a style and fills its words, photos and switches, never moves blocks.
- **Do** draw selection with Safety Yellow (an inset bar, underline or ring) and focus with the graphite outline and its yellow halo.

### Don't:
- **Don't** use gradients, glass effects, emoji, stock photos or donut charts.
- **Don't** use Safety Yellow for text, for a status or as a button fill.
- **Don't** use colour alone to mean status, or add a status colour outside the six families.
- **Don't** show suppliers, costs, margins or "Pode atrasar" on any client surface.
- **Don't** let a tenant colour reach the admin, or anything on the store page outside the roles its style defines (header band or accent, main button, text on the style's light grounds), and never render tenant-supplied HTML or scripts.
- **Don't** hard-code a status label or a niche word in a component. Labels come from the store's workflow and words from its template.
