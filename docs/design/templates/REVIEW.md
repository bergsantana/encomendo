# Motorcycle storefront sub-template review

⚠️ DEGRADED: single-context (independent reviewer approval was not received; the user requested the review). This is a visual review of the ten supplied PNG sheets, supported by source and API inspection, not a functional accessibility or usability test.

## Recommendation

Ship **Motos as a parent template with several selectable visual sub-templates**. Start with Cruiser 1, Cruiser 2 and Esportivas. They need distinct compositions and typography, not just different accent colours. Share commerce components, client-safe data and order behaviour underneath them.

Use [10.png](10.png) as the primary reference for Cruiser 1, the middle row of [2.png](2.png) for Cruiser 2, and [8.png](8.png) plus the bottom row of [2.png](2.png) for Esportivas. [3.png](3.png) contributes phone behaviour; [5.png](5.png) contributes the desktop ordering workspace. The user confirmed Cruiser 2's heritage direction and included the preview-first editor workspace inspired by [1.png](1.png) in the first release; this does not require a general website designer.

The previews convincingly establish motorcycle culture. Their largest gap is purchase confidence: compatibility, the amount due now and the ready-by date should be as clear as the bike photography. A customer should understand **fits my bike → choose parts or a kit → see total, sinal and date → place the order**.

The heritage direction and editor scope are confirmed; detailed refinements remain proposed, not approved pixel specifications. Source PNGs are preserved. The implementation plan is [IMPLEMENTATION.md](IMPLEMENTATION.md).

## Assessment of every preview

| Preview | Keep | Refine or remove | Role |
| --- | --- | --- | --- |
| [1](1.png) | Large preview, selected-section feedback, visible device controls | Duplicate global navigation, lime actions, crowded four-column workspace, arbitrary section controls and unexplained draft/publish model | Editor reference; retain Encomendo's neutral management system |
| [2](2.png) | Three recognisable families; custom, heritage and sport have different composition | Do not turn every variation into a separate app. Sourcing badges are not usable public availability data; brand/model/year selectors need a real compatibility model | Strongest evidence for multiple sub-templates |
| [3](3.png) | Phone composition, large product image, kit selection, persistent order summary | Hero pushes the task down; condensed italic lettering spreads into utility text; project/order names differ; favourites, reviews and instalments lack backing features | Mobile interaction reference |
| [4](4.png) | Product customisation with visible selected finish, tip and length; light shopping ground | Too many decisions on the homepage; decorative trust stack; configurator belongs with the chosen item; no invented price/date updates | Options-sheet reference and secondary heritage inspiration |
| [5](5.png) | Browse/filter/order arrangement; total, sinal and balance are prominent | Hero and trust strip consume task space; three columns constrain products; tiny cart controls; generic delivery range; unsupported sourcing filters and best-seller sorting | Desktop catalog and order workspace reference |
| [6](6.png) | Clear categories, kit route and a considered phone counterpart | Hero takes most of the phone; eight categories compete at once; avoid abbreviated labels such as “Escap.”; generic trust claims | Secondary Cruiser 1 reference |
| [7](7.png) | Strong bike silhouette, legible title, category imagery | Decorative slashes, tyre marks and trust strip compete with the actual offer; no visible bike-fit decision | Secondary brand reference; simplify |
| [8](8.png) | A coherent sport identity, technical categories and a compact product grid | Manufacturer logos do not establish fit; red branding must stay distinct from error feedback; commercial claims need store evidence | Primary Esportivas reference |
| [9](9.png) | Builder copy links components, amount, sinal and date | Red cruiser identity overlaps the sport option; large photography still precedes fit; highlighted cards omit prices/days | Alternative Cruiser 1 campaign treatment, not a fourth launch sub-template |
| [10](10.png) | Best visual restraint; balanced hero; clean category strip; coherent photography | Add compatibility and shopping facts; reduce hero on phones; clarify whether a card is one item or a real kit; replace sourcing badges with supported client wording | Primary Cruiser 1 reference |

## Design specificity

The work belongs to the motorcycle category: chrome, leather, engine close-ups and assertive lettering establish it immediately. The repeated combination of a huge bike hero, trust strip, six photo tiles and another promotional band is less specific to **Encomendo's mechanism**. The strongest signature is a configured order whose amount and ready-by date stay visible as components change. Make that the functional centre of each sub-template.

Do not flatten the three families into the same hero and card grid with different colours. Equally, do not fork ordering logic three times to obtain different storefront compositions.

## Design health

Scores apply only to what the supplied drawings communicate. Missing loading, keyboard, screen-reader and error behaviour is unverified, not evidence that the existing application lacks it. The set scores **19/36, acceptable as a concept; significant UX refinement remains**. Error recovery is not scored because no recovery state is pictured.

| Heuristic | Score / 4 | Evidence |
| --- | --- | --- |
| Visibility of system status | 2 | Selection and cart counts are visible; recalculation and save feedback are unspecified |
| Match with the real world | 3 | Familiar parts and bike language; “projeto”, “kit” and “pedido” overlap |
| User control and freedom | 2 | Back and remove affordances exist; filter reset and editor discard are not clear |
| Consistency and standards | 2 | Several unrelated type, badge and navigation systems; intended sub-template variation needs explicit boundaries |
| Error prevention | 1 | Most heroes and add actions appear before a visible compatibility decision |
| Recognition rather than recall | 2 | Strong category imagery; exact fit and item-versus-kit meaning remain ambiguous |
| Flexibility and efficiency | 2 | Search and desktop cart are promising; phone catalog controls are less developed |
| Aesthetic and minimalist design | 3 | Preview 10 is focused; other variants add repeated promotions and decoration |
| Error recovery | n/a | No error-state drawing; cannot judge from PNGs |
| Help and documentation | 2 | Support claims are visible; contextual fit, sinal and date explanations are limited |

## Priority issues

### P1 — Fit is subordinate to promotion

Most storefronts sell the modification before explaining what fits. The public application already has a first-step filter, a selected value and a skip path. Preserve them in every sub-template. Put the configured question, such as “Qual a sua moto?”, before the shopping choices and product results. Show the selected bike throughout browsing, with a way to change it and “Ver tudo”. With no configured filter, omit the control rather than presenting an empty selector.

Do not substitute manufacturer logos for compatibility, infer fit from a product photo or invent a brand/model/year hierarchy from today's one attribute. A universal component remains governed by the existing catalog rules. Suggested follow-through: `$impeccable shape`, then `$impeccable clarify`.

### P1 — Pictured promises exceed public data and payment behaviour

Preview 3 shows reviews and instalments. Previews 5, 6, 8 and 9 advertise payment, shipping or sourcing claims not supported by the inspected storefront contracts. `StoreItem` exposes price, public lead time, photos, fit IDs and options; it does not expose sourcing mode or stock count. Only a current quote provides quantity-specific `readyNow`.

Use “Pronto em até …” for an item or kit, “Pronta entrega” only when the quote establishes it, and “Pronto até …” for a configured order. Show total and “Sinal para confirmar” from the backend. Explain that the date depends on paying the sinal and is confirmed when the store receives it. Delivery retains “Frete a combinar com a loja”. A ready date is not a carrier arrival guarantee. Remove unsupported reviews, instalments, generic dispatch dates and trust claims from the launch layouts. Suggested follow-through: `$impeccable clarify`, then `$impeccable harden`.

### P1 — Template selection and editor behaviour need a real model

The current Motos template seeds words, categories and a fit field. Reusing that action to switch Cruiser 1 to Cruiser 2 would mix an appearance change with catalog configuration. Introduce a separate sub-template selection under the same parent. Switching it must preserve catalog IDs, prices, options, fit settings, workflows and orders.

Preview 1 also suggests undo, section reordering, arbitrary banner controls and a staged draft. Current per-tab saves and photo changes write settings directly; “Publicar” changes whether the store is online. Do not imply a separate unpublished revision without implementing one. Launch with existing save semantics, a reversible unsaved appearance preview and explicit save feedback. Suggested follow-through: `$impeccable shape`, then `$impeccable harden`.

### P2 — Promotional repetition increases cognitive load

Preview 5 simultaneously asks the customer to read a hero, evaluate five trust claims, filter, sort, browse products and manage the order. Preview 6 offers eight equally weighted category destinations. The editor adds two layers of global navigation around an already complex task.

Keep one primary action for the current task. Group categories under a clear heading; six or eight categories are valid when the store has them, but do not give every route equal promotional weight. Use the hero on the homepage; use a compact header on the catalog. Put detailed options after the customer chooses an item. On desktop collapse the order to a compact summary until it is useful. On phones use one order bar without a competing bottom navigation bar. Suggested follow-through: `$impeccable distill`, then `$impeccable adapt`.

### P2 — Brand expression spreads into transactional information

The display lettering works for motorcycle headlines. Repeating italics, capitals, image overlays and accent borders around prices, delivery facts and controls reduces scanning clarity. Screenshot pixels cannot prove actual font size or contrast.

Reserve expressive type for short headings. Use the existing readable body face, tabular money and 48 px phone targets for the transaction. Keep textured imagery in the hero; product information sits on a clean surface. Use flat action fills and consistent status icon/word pairs. Scope each visual sub-template to the storefront; the admin retains graphite actions and yellow selection/focus. Suggested follow-through: `$impeccable typeset`, then `$impeccable polish`.

## Refined sub-template directions

| | Cruiser 1 | Cruiser 2 | Esportivas |
| --- | --- | --- | --- |
| Visual thesis | Modern custom workshop | Heritage parts catalog | Technical performance shop |
| Primary evidence | 10, supported by 6 and 7 | Middle row of 2, supported by 4 | 8 and bottom row of 2 |
| Composition | Cinematic split hero, fit decision, photo categories, kits/build route | Editorial split cover with category rail, fit decision, curated collections | Short performance hero, prominent fit decision, technical category strip and dense product grid |
| Material and colour | Graphite and warm light surfaces; burnt-orange brand option | Ivory, dark ink, burgundy/brown brand options; leather/chrome imagery | White technical content, dark header, controlled performance accent |
| Heading character | Condensed, assertive; italics used sparingly | Upright serif display, restrained scale; readable sans utility text | Condensed, sharp, short headings; sans utility text |
| Phone treatment | Short hero, full-width fit control, photo categories wrapping into two columns | Category rail becomes labelled disclosure; no miniature desktop sidebar | Fit control appears immediately; filters open as a sheet; concise item rows |
| Shared purchase experience | Item/kit facts, options, swaps, current quote, checkout and tracking | Same guarantees | Same guarantees |

No font files for these proposed display faces were verified. Choose and self-host the actual faces during visual proof; do not guess an exact font from an image. Existing IBM Plex remains the body and utility face. Do not create a new customer-facing brand identity for Encomendo from the illustrative “IRON ROAD” logo.

### Layout and interaction rules

- Desktop: aim for a 1200–1280 px content region. A 400–440 px homepage hero is a proposed ceiling, not a tenant slider. Catalog routes drop the hero. At widths that support it, use a 220–240 px filter column, a flexible product area and a 300–320 px order summary; reduce columns as soon as content becomes cramped.
- Phone: design at 390 × 844 and check 320 px too. Keep the header around 64 px and the hero image/text region around 260–320 px where copy allows. Fit and the next shopping action should arrive early; never clip text to enforce the target height.
- Product cards show a real product image, complete name, price and public lead time. A kit is identified as a kit, with its actual components. Missing photography gets a clean text treatment, never a fabricated photo.
- Keep “Kits prontos”, “Monte o seu”, “Seu pedido”, “Ver pedido” and “Finalizar” consistent with the product. “Monte seu projeto” may be campaign copy, but is not a parallel cart concept.
- While requoting, retain selections and announce the update. Do not display an old amount/date as current or permit submission against a stale quote. Show retry beside a failed quote.
- Every displayed section corresponds to enabled functionality and real data. The homepage adapts when Kits prontos or Monte o seu is off; at least one remains on. Tracking and store contact remain findable.

## Persona red flags

- **Casey, distracted phone customer:** in 3 and 6, a tall hero delays fit and products. Five bottom destinations in 3 compete with the persistent order bar. Shorten the first screen and provide one dependable order action.
- **Jordan, first-time buyer:** “Meu projeto”, “kit” and “pedido” appear to name different containers. “20 a 30 dias úteis” in 5 does not explain the signal/payment dependency. Use one order vocabulary and contextual date/deposit explanation.
- **Riley, edge-case customer:** the previews do not show a quote changing, an unavailable item, a missing cover, no matching parts or an editor save conflict. These are implementation acceptance cases, not failures proven in the current app.

The emotional high point is imagining the finished bike. The likely valley is uncertainty about fit, money and timing. The order summary should turn that valley into confidence; confirmation ends with the sinal, PIX instructions and tracking link, not another promotion.

## Smaller observations

Keep category and product imagery consistent within a family. Do not embed headings into uploaded cover images. Avoid auto-rotating hero slides. A product image may have a gallery, but the preview's “1 / 6” requires actual photos. Favourites, best-seller sorting, coupons, price sliders and a manufacturer-logo bar should appear only when their data and behaviour exist. None is necessary to launch the sub-template system.

## Decisions for implementation

The user confirmed the three-sub-template launch, Cruiser 2 following preview 2's heritage direction, and the preview-first editor workspace in the first release. The editor uses preview 1 as its structural reference while retaining Encomendo's management visual system and existing save/publish semantics. Family display names and persistence keys remain implementation proposals. These choices do not authorise replacing the original reference PNGs or imply that application implementation has already been completed.
