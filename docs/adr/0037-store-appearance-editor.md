# 0037 — Store appearance editor: theme colours, header, banner, strip, catalog display, footer, and "Preço sob consulta"

- Status: accepted by the user on 2026-12-02 (answers under "The user's answers")
- Date: 2026-12-02
- Amends: ADR 0033 (the store page model: colour only from ten swatches), ADR 0036 (the hero button label fixed per target; "Padrão" untouched by new settings), `docs/architecture.md` 5.5 and 8.3, `web/CLAUDE.md`.

## Context

The owner of a store asked for an appearance editor that reaches a page like the IRON GARAGE concept (`docs/design/templates/concepts-iron-garage-template/`) without code: a black header with the logo, up to three section links and a cart, a photo banner with its own title, text and button, a strip of four short promises under it, a catalog whose price display the owner chooses, and a footer with social links, contact and a photo. The request also asks for colour control of the whole page (grounds, surfaces, text, buttons, links) with contrast checks, and for products whose price is "sob consulta".

IRON GARAGE is one configuration, never code: its name, colours and words are not in the implementation.

What must not change:

- A tenant never adds HTML, CSS or scripts to a store page: the client login cookie is shared across `*.encomendo.com.br` (ADR 0033).
- Prices, the sinal and dates are calculated by the backend only. Appearance settings never hold a price, a name, a photo or a commercial condition of a product.
- The store page never carries internal data (root rule 7).
- No existing store changes its look: every new setting is absent by default, and absent renders today's page.

## The user's answers

- **Parcelamento (user):** Encomendo has no card payment and no installment rule (ADR 0023). The editor gets the price priority and visibility controls; the installment controls are shown disabled with the reason, and no installment, interest or "sem juros" is ever shown. A real installment rule needs its own ADR.
- **Preço sob consulta (user):** built now, for items and kits (below).
- **Delivery (user):** one commit and one pull request, made only with the user's permission.

## Decision

### 1. Theme colours ("Cores da loja")

- `portal.Theme` is a **preset key** and **thirteen role colours**, each `#RRGGBB`:

  | Role (code) | pt-BR in the editor |
  | --- | --- |
  | `ground` | Fundo da loja |
  | `section` | Fundo das seções |
  | `surface` | Produtos e formulários |
  | `text` | Texto principal |
  | `muted` | Texto secundário |
  | `accent` | Destaque |
  | `button` | Fundo dos botões |
  | `buttonText` | Texto dos botões |
  | `link` | Ícones e links |
  | `header` | Fundo do cabeçalho |
  | `headerText` | Textos e ícones do cabeçalho |
  | `footer` | Fundo do rodapé |
  | `footerText` | Textos do rodapé |

- **No theme is "Automática"**: today's colours, from the style and the "Cor da loja" swatch. Every existing store stays there until its owner picks a combination.
- **Presets are web code** (`web/packages/storefront/src/theme.ts`): `claro`, `areia`, `oceano`, `noite` and `garagem` ("Garagem": black ground, graphite surfaces, light text, red accent and buttons). Picking one fills the thirteen colours; the owner may then change any of them. The server stores all thirteen and the preset key it started from, so the page never depends on the preset table, and Go knows only the list of keys (a web test keeps the lists equal).
- **The contrast rules are the same in Go and TypeScript**, and the server refuses a theme that breaks one (`400 invalid`, field `theme.colours.{role}`, with the pair and the ratio in the message):
  - `text`, `muted` and `link` on `ground`, `section` and `surface`: 4.5:1 (normal text).
  - `buttonText` on `button`, `headerText` on `header`, `footerText` on `footer`: 4.5:1.
  - `button` against `ground` and `surface`, and `accent` against `ground` and `surface`: 3:1 (controls and large text; `accent` is only used for large text, rules and indicators).
- The editor checks the same rules live, names the failing pair, and offers **"Ajustar contraste"**, which moves the foreground towards black or white until the pair passes. Changing a ground re-picks the text colours the owner has not set by hand.
- Colours reach the page only as CSS custom properties on the store frame, mapped onto the design tokens the shared components already read (`--enc-ink`, `--enc-surface`, `--enc-primary` …). A colour is validated as `^#[0-9A-F]{6}$` before it is stored, so nothing but a colour can reach a style attribute. The focus ring stays the design system's yellow, which reads on every allowed ground. Photos are never filtered.

### 2. Header ("Cabeçalho")

- `brand`: `logo_name` (today), `logo` or `name`. `logo` with no logo uploaded shows the name.
- `links`: 0 to 3, each a `label` (1 to 24 characters) and a **section target** (below). No ids or anchors are typed by the owner.
- `cart`: `""` (today: no cart in the header, the cart bar stays), `icon`, `icon_text` or `text`, with `cartLabel` (1 to 20, default "Carrinho"). An icon-only cart keeps its words as its accessible name and shows the count.
- On a phone the links move to a scrollable row under the band, so the logo, the links and the cart never overlap; `icon_text` becomes `icon` only when there is no room, its words staying its name.

### 3. Section targets

A **section target** is one of `kits` (Kits prontos), `build` (Monte o seu), `tracking` (Acompanhar pedido), `about` (Sobre a loja) and `footer` (Rodapé). The hero button also keeps `fit` (the store's fit question).

- A target is **available** when its section is on: `kits` and `build` by "Seções", `tracking` by "Acompanhar pedido", `about` when "Sobre a loja" has something to show, `footer` when the footer is shown, `fit` when the page has a filter.
- **The server drops what is not available** from the public page, as it already does for the hero button (ADR 0036): a header link is left out, a hero button is left out, and a clickable strip item becomes plain text. The editor marks the same links "Destino oculto: este link não aparece na loja".
- Kits and Monte o seu are routes of the store app; the others are anchors on the home page (`#acompanhar`, `#sobre`, `#rodape`), reached by the router's hash scroll from any page.

### 4. Banner ("Banner principal", the hero of ADR 0036)

- **The button label becomes the owner's** (`hero.label`, 1 to 30). Empty keeps ADR 0036's label for the target, so every stored hero reads as before. This replaces ADR 0036's "the label is fixed per target".
- The button's target is any section target (above) or `fit`; no target is "Sem botão".
- Legibility: `hero.shade` (0 to 80, the percent of black laid over the photo; absent is the style's own) and `hero.panel` (a solid area behind the text). The editor proposes them when the text sits on a photo.
- The banner with text and button stays a feature of the styles (Custom, Clássica, Esportiva). On Padrão the cover keeps its place under the header, as ADR 0036 decided; the editor says so.

### 5. Strip ("Faixa abaixo do banner")

- 0 to 4 items, and a `visible` switch that hides the strip without losing it. Each item has `text` (1 to 40), an optional `icon` from a fixed list of Tabler icons (`video`, `headset`, `users`, `calendar`, `truck`, `shield`, `tool`, `clock`, `star`, `whatsapp`, `package`, `heart`; Go and TypeScript hold the same list) and a `kind`:
  - `info`: plain text, never styled as a link, no target.
  - `link` or `button`: needs a target, either a section target or an external `https` URL.
- **External URLs**: `https` only, at most 200 characters, a host with a dot, no user or password, no spaces. They open in a new tab with `rel="noopener noreferrer nofollow"`. A link is not HTML: the page renders it as an `<a href>` from a parsed URL, so no script can come with it.
- The strip sits under the banner on styled pages and under the header on Padrão.

### 6. Catalog price display ("Catálogo")

- `catalogDisplay`: `priority` (`cash` or `installments`), `showCash`, `showInstallments`, `showInstallmentTotal`. Absent is `cash`, all on.
- Today there are no installments, so only the price ("à vista / Pix", the item's price) can show; the installment choices are stored but the editor shows them disabled with the reason. When the priority is not available, the next enabled and available condition is shown. Nothing is invented.
- The settings only change the product cards and the kit page. The cart bar, the order summary, checkout and confirmation always show every value the client confirms.
- `showCash` off hides the price on the cards only ("Preço na revisão do pedido"); the product stays for sale. Hiding a price never makes a product "sob consulta".
- "Catálogo" saves the sections, the filter and the display in one write (`PUT /admin/portal/sections` gains an optional `catalogDisplay`).

### 7. Footer ("Rodapé")

- A `visible` switch (off by default) and a switch per part: `showBrand`, `showAbout`, `showContact`, `showSocial`, `showImage`.
- `about` (1 to 300, line breaks kept), `email` (one address, at most 120), `phone` (a Brazilian phone, 10 or 11 digits, stored as digits). WhatsApp is the store's own number from Configurações (the `wa.me` link the page already carries) and the address is "Endereço de retirada" from Informações: the footer only decides whether to show them, so nothing is typed twice.
- `social`: up to 6, one per network (`instagram`, `facebook`, `tiktok`, `youtube`, `x`, `linkedin`, `pinterest`, `site`), each an `https` URL whose host belongs to the network (`site` takes any host). Each link carries an accessible name ("Instagram da loja").
- A footer photo is a third portal photo slot, `footer`, uploaded like the logo and cover, with `imageMode` (`banner`: a strip above the footer; `background`: behind it, with `imageShade` 30 to 80 so the text stays legible) and a focal point. A new footer photo clears its focal point, like the cover.
- Empty parts are never drawn. Encomendo has no policy or terms pages yet, so the footer has none to preserve; the closing line "Loja feita com Encomendo" is not added.

**Words over the photo and "Destaque do rodapé"** (added after the owner's review on 2026-12-02). The footer gains, all optional and stored in the same `footer` jsonb (no migration): `bannerTitle` (at most 80, one line) and `bannerText` (at most 240, line breaks kept), the words over the footer photo; and the highlight, a band under the photo: `showHighlight`, `highlightTitle` (at most 40), `highlightText` (at most 160) and `highlightNote` (at most 200), each one line. The words show only when `imageMode` is `banner` (a background photo has no room for them). They sit on the right half of the photo from 768 px, over a left-to-right scrim already full where they start, and across the whole photo below that. The scrim is black at the owner's shade but never below 60 %: white text on 30 % black over a white photo is 2.2:1, on 60 % it is 5.7:1, so the words never sit on the bare photo. The highlight needs no photo and takes the footer colours (`footer`, `footerText`); it shows only when the footer is on, `showHighlight` is on and the title or the text is not empty (a note alone is not drawn). The note uses the footer ink at a smaller size, never at a reduced opacity. `showHighlight` is optional in the request (absent is off) so older clients keep working. The public page carries `image.title`, `image.text` and `highlight.{title,text,fineprint}`: client-facing views may not carry a field named "note" (the internal-fields test). The order is: banner (photo and words), highlight band, then the columns.

### 8. "Preço sob consulta"

- An item or a kit may be marked `priceOnRequest`. It then **has no price**: the database stores `price_cents` null, the API leaves `priceCents` out, and the editor hides the price field. Turning it off asks for a price.
- **It is never sold through Encomendo**: it cannot be put in a cart, a quote, a store order or a staff order (`400 invalid`, "Este item está com preço sob consulta. Defina um preço para vendê-lo."). It cannot be a kit item or a swap alternative, whose prices a kit adds up (ADR 0023).
- The store page shows "Preço sob consulta", never R$ 0,00 and never installments, and a **"Consultar produto"** link: a `wa.me` link the API builds with the store's WhatsApp and "Olá! Quero consultar o preço de {nome}." (root rule 8). A store with no WhatsApp number shows the words without a button, so no button ever does nothing.
- Three states stay distinct on the page: **sob consulta** (the product's own flag), **preço oculto** (`showCash` off), and **preço indisponível** (a product with no price and no flag, which the schema does not allow; the page shows it without a buy button instead of R$ 0,00).
- Costs, margins and suppliers are unchanged; an item on request has no margin.

### 9. Photo size and the builder's preview photos

Added after the owner's review on 2026-12-02 ("no editor não exibe imagem no preview", "adicione algum tratamento de resize de imagens").

- **Resize before upload.** The admin shrinks a photo in the browser before every catalog and portal upload (`packages/api/src/photoResize.ts`, called by `uploadPhoto` and `uploadPortalPhoto`). It decodes with `createImageBitmap(..., { imageOrientation: 'from-image' })` so EXIF rotation applies, only shrinks, keeps the aspect ratio, and caps the longest edge per slot: logo 512 px, cover and footer 2400 px, item and kit photos 1600 px. It re-encodes as WebP at 0.85 (a logo keeps its transparency), or JPEG at 0.85 on white where the browser cannot encode WebP. A photo already within its edge and at most 1 MB, one the browser cannot decode or re-encode, and one whose re-encode would not be smaller go up untouched. The upload is requested with the final blob's type, since the signed `PUT` pins `Content-Type`. The server's confirmation (first bytes JPEG, PNG or WebP, size cap; ADR 0028) is unchanged and stays the guard. Receiving photos are not resized: shrinking an invoice could hurt its legibility. No server-side resizing and no variants (`srcset`) yet; the store page loads catalog photos lazily.
- **Preview photos.** The store page's photo paths (`/api/v1/store/photos/{id}`) resolve the store from the Host, so they never worked on the admin host and the builder dropped catalog photos. `GET /api/v1/admin/portal/preview` now returns item and kit photos as signed read URLs from `catalog.Service.PreviewPhotoURLs` (`catalog:read`; published, non-archived photos of this store only, keys rebuilt from tenant, owner and id, signed for 10 minutes). The store page keeps its stable paths.
- **http in development.** The object store signs `http://localhost:9000/...` URLs in the dev stack, so `safeUrl` accepts an absolute `http:` photo URL only when the page itself is served over `http:`. Production pages are https, so they stay https-only; `safeWhatsappUrl` and `safeExternalUrl` are https-only everywhere.

### 10. Style file ("Importar estilo" / "Exportar estilo")

Added after the owner's request on 2026-12-02 ("adicione a opção de ler um json com a estilização, o primeiro caso é a estilização do iron garage"). A store's look can be written to a JSON file and read back, in the admin only: no new endpoint, no migration, no change to `docs/api/openapi.yaml`.

- **Client-only (decision).** The file is read in the browser, checked, and put in the editor's **draft**. Nothing is saved by the import: the dirty markers and each group's "Salvar" do the saving, and the server judges every value again, as for typing. A server endpoint would add a second path that writes a page without the owner seeing the preview, a second place for the rules to live, and a place where a stored file could drift from the API. The file never leaves the browser and is not stored.
- **The format is the request bodies.** `{ "format": "encomendo/store-style", "version": 1, "presentationKey", "colour", "theme", "header", "hero", "strip", "catalogDisplay", "footer" }`, where each group has the shape and limits of `PortalLookRequest` (`theme`, `header`, `hero`, `strip`, `footer`) and `PortalSectionsRequest.catalogDisplay`, field for field. So the format needs no mapping and follows the API: a field added to a request is a field of the file's next version (the `version` is the only break the app handles; any other version is refused). `presentationKey` is a style key of the store's Modelo, `null` for Padrão; `colour` is the "Cor da loja" swatch.
- **Every group is optional**, and the request's rule for `null` applies: a group present and `null` returns to its default (Padrão, Automática, today's header, no banner text, no strip, price display defaults, no footer); a group absent is left as it is. The theme's thirteen colours are left alone when the theme is set to `null`, since they are only where "Personalizar cores" starts from.
- **Not in the file:** photos (the logo, the cover and the footer photo are uploaded; the focal points stay), which sections are on, the page filter, Informações, the PIX key, the Modelo and whether the page is published. A file never holds a price, a product, HTML, CSS or code, and no field can carry one: every value only fills a field of the form.
- **All or nothing.** The checks are the editor's own (`checkHero`, `checkTheme` with the contrast rules, `checkHeader`, `checkStrip`, `checkFooter`, and the URL and social-network rules), plus the types, lists and ranges of the request. A file with one unknown field, wrong type, value outside its list or failing check applies nothing, says why in pt-BR, and lists the problems under the name of the group they belong to. Unknown fields are listed by path (five at most). Colours must be `#RRGGBB`. A link to a section that is off is **not** an error: it imports, and the editor's "Destino oculto" mark and the server's `withAvailableTargets` treat it as for any link.
- **Limits.** 64 KB, refused before the file is read (and again on the text, by bytes). A `.json` file only (`accept` and parsing; the browser's file type is not trusted).
- **Where.** `Importar estilo` and `Exportar estilo` are secondary buttons beside "Abrir" and "Copiar" on the page bar (admin v2 moved them into "Identidade e cores", in the group "Arquivo de estilo" under "Estilo da página", so the page bar keeps the address and publication). The import is a dialog (a full-screen sheet on a phone) with a labelled file input, then a question that names the groups the file replaces. The export is the draft as typed, written by the same request functions the saves use, and downloaded as `{slug}-estilo.json`. A round trip (export, then import) makes the same requests.
- **Examples** live in `docs/examples/store-style/` as data. The first is IRON GARAGE (`iron-garage.json`); the app does not know its name, and a test reads the file so the example cannot drift from the format. This keeps this ADR's rule that no configuration is code.
- **Not done.** No server-side storage or sharing of styles, no style gallery, no partial import by group choice (a file's groups can be removed from the file), and no import of photos.

### Storage

Migration `0027_store_appearance.sql` adds to `storefronts`, all nullable: `theme`, `header`, `strip`, `catalog_display` and `footer` (`jsonb`, `CHECK jsonb_typeof = 'object'`, like `info` and `sections`), `footer_key` (the same `CHECK` shape as `cover_key`; the footer photo's focal point lives in `footer`), `hero_label` (1 to 30, one line), `hero_shade` (0 to 80) and `hero_panel` (boolean); `hero_cta` accepts the new targets. `encomendo_app` gets `UPDATE` on the new columns; `encomendo_store_fn` gets nothing.

ADR 0036 kept the hero in columns so `CHECK` constraints could hold it. The new settings are lists of small records (links, strip items, social links) and a colour set, as `info.extra` already is; they follow `info`: `jsonb` checked to be an object, with the rules in `domain/portal`, where `RestoreStorefront` refuses a stored value that is not in normal form.

Migration `0028_price_on_request.sql` adds `price_on_request boolean NOT NULL DEFAULT false` to `items` and `kits`, makes `price_cents` nullable, and adds `CHECK ((price_cents IS NULL) = price_on_request)`. Every existing row has a price and `false`.

The audit catalogue (`domain/audit`, ADR 0034) gains "Cores da loja", "Cabeçalho", "Faixa", "Exibição de preços", "Rodapé", "Foto do rodapé", "Texto do botão da capa" and "Preço sob consulta". Focal points, shade and panel are not listed.

### API

- `PUT /admin/portal/look` gains optional `theme`, `header`, `strip` and `footer` with ADR 0036's rule: **absent keeps, `null` clears**. Its `hero` gains `label`, `shade` and `panel`, and `cta` the new targets.
- `PUT /admin/portal/sections` gains optional `catalogDisplay` (absent keeps, `null` clears).
- `PortalPhotoSlot` gains `footer`.
- `StorePage` gains `theme`, `header` (both also while unpublished, without links), and, when published, `strip`, `catalogDisplay` and `footer` with only what is available and non-empty. The footer image comes as a store photo URL like the cover.
- Admin `Item`/`Kit` and their inputs gain `priceOnRequest`; `priceCents` is absent when it is true. `StoreItem`/`StoreKit` gain `priceOnRequest` and `inquiryUrl`; `price` (and a kit's `discount`) is absent when on request. A kit's `singleItemsTotal` stays, the sum of its items' own prices (each item of an on-request kit still has one, since an on-request item never enters a kit); the store page does not show it, nor any "Economize", for a kit on request.

## Options considered

- **Free CSS or a colour per component (rejected).** The shared login cookie forbids tenant CSS, and per-component colours cannot be checked for contrast as a whole.
- **Only presets, no custom colours (rejected).** The owner asked to adjust a combination; thirteen validated roles keep it safe.
- **Presets stored by key only (rejected).** Changing a preset in code would repaint every store that uses it without its owner's action.
- **New tables for links, strip items and social links (rejected).** They are owned by one row, read and written whole, and never queried; `info.extra` already set the `jsonb` precedent.
- **A price of zero for "sob consulta" (rejected).** Every total and swap would read zero as a real price.
- **Installment display from a guessed rate (rejected by the user's rule).** No condition is shown that the store has not configured.

## Consequences

- Every store keeps its look: all new settings are absent, and absent renders today's page.
- The store page grows by the fields above; the tenancy security reviewer reads the projection and the grants.
- The frozen Kotlin app (`mobile/`) decodes `priceCents` as required: an item on request does not load there. It is accepted because that app is frozen and leaves with the Play Store release (ADR 0029).
- The Padrão layout gets the header, strip, footer, theme and price display, but not the banner text and button.
- Installments remain a gap until a store-level installment rule exists.
