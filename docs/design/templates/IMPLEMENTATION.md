# Motorcycle storefront sub-template implementation plan

Status: implementation details proposed; design direction and initial editor scope confirmed by the user. **Motos has multiple visual sub-templates, Cruiser 2 follows the heritage direction in preview 2, and the first release includes the preview-first editor workspace inspired by preview 1.** No application code, database schema, product rules or global design tokens were changed for this review. The original previews remain intact.

Read alongside [REVIEW.md](REVIEW.md). Build a selectable family of authored storefronts, sharing commerce behaviour. Do not replace the whole family with a single winning preview or implement three independent storefront applications.

## Product and surface brief

The shop owner chooses Motos and then a visual sub-template, previews it with their catalog and saves it. An end client chooses compatible parts or a kit, sees the backend's amount, sinal and ready-by date, orders without mandatory login and tracks the order.

The storefront homepage combines Persuade with an immediate shopping task. Catalog, configuration, checkout and the admin editor are Operate surfaces. The photographs and display typography can differ substantially between sub-templates; transaction clarity remains consistent.

Launch family:

| Parent | Proposed sub-template key | Working display name | Composition authority |
| --- | --- | --- | --- |
| `motos` | `motos_cruiser_1` | Cruiser 1 / Custom | Preview 10; supporting 6 and 7 |
| `motos` | `motos_cruiser_2` | Cruiser 2 / Heritage | User-confirmed: preview 2 middle row; supporting 4 |
| `motos` | `motos_sport` | Esportivas | Preview 8; preview 2 bottom row |

The display names and keys are proposed, not existing DTO values. Cruiser 2's heritage direction is settled; it is not a second modern custom-cruiser treatment. An existing store retains its current appearance until the owner chooses a sub-template. Missing or unrecognised presentation data falls back safely to the current storefront.

Each sub-template has a developer-owned layout, not just a palette override. Share low-level components and a page data model; allow different homepage arrangement, category presentation, hero treatment, heading styles and catalog density. Checkout, quote rules and tracking do not depend on the selected appearance.

## Existing implementation and gaps

| Area | Evidence in this repository | Consequence |
| --- | --- | --- |
| Niche templates | `backend/internal/domain/portal/template.go`, `testdata/motos.json` | Motos currently defines words, starter categories, one Moto attribute and a suggested workflow. Keep that role separate from visual selection |
| Storefront settings | `portal/storefront.go`; OpenAPI `Storefront`, `StorePage`, `PortalLookRequest` | Colour, logo, cover, sections and info exist; no visual sub-template key, hero title or category artwork exists |
| Shared storefront UI | `web/packages/storefront/src/components/` | Reuse header, fit, item/kit cards, options, swaps, order summary, cart bar and payment components |
| Live storefront | `web/apps/store/src/App.vue`, `views/HomeView.vue`, `router.ts` | Preserve existing public routes and optional login; do not fork routing by sub-template |
| Compatibility | `stores/page.ts`, shared `FitsStep.vue` | Selection is stored per tenant in this tab and changes the public catalog. There is one configured attribute, not a brand/model/year hierarchy |
| Search and categories | `web/apps/store/src/sections/MonteOSeu.vue` | Category and accent-insensitive name search already exist; do not present these as backend work |
| Money, timing and ordering | `stores/cart.ts`; OpenAPI `StoreQuote`, order placement | Requote after edits, preserve the current conflict/idempotency handling; never calculate commerce totals in a theme |
| Public availability | OpenAPI `StoreItem`, `StoreQuote` | Catalog has public lead time; quote has quantity-specific `readyNow`. No public sourcing mode/count for the preview badges or sourcing filters |
| Admin editor | `features/portal/views/PortalView.vue`, `store.ts`, `form.ts` | Existing tabs, optimistic versions, unsaved form preview, immediate photo writes, per-tab saves and publish toggle can be extended |
| Shared preview | `features/portal/components/PortalPreview.vue` | It reuses components but assembles the page separately. Extract a shared homepage composition to prevent preview/live layout drift |
| Automated flows | `web/e2e/store-*.mock.spec.ts`, `portal.mock.spec.ts`, `phone-portal.mock.spec.ts` | Extend real interaction scenarios for the new family instead of creating a disconnected demo |

## Phase 1 — Model the family and its boundaries

Record an ADR and update the relevant product wording before application implementation. The user's new multi-sub-template requirement supersedes the old universal fixed-layout rule for this scope. Define the revised rule as **one controlled layout per sub-template, one shared commerce implementation**. Tenants still cannot upload HTML, CSS or scripts.

Proposed contract changes:

1. Keep `tenants.niche = motos`. Add an optional storefront `presentationKey`, separate from the niche template key. The backend validates keys against a code-owned, parent-scoped registry. Add future niches by registering their visual family without renaming Motos or creating extra tenant types.
2. Return available sub-template metadata with the admin template listing, grouped beneath the parent; return the selected key in the admin settings, admin preview and public `StorePage`. Include a public-safe identifier of the active parent if needed to resolve the registry; never return private settings.
3. Extend the versioned appearance save contract for the selected sub-template. Preserve omitted fields for older clients. Unknown keys, keys from a different parent and invalid versions are rejected by the server.
4. Define what happens when the parent niche changes: retain an explicitly compatible presentation, otherwise reset to the legacy/default presentation in the same versioned operation. A visual-only change does not invoke `useTemplate`, seed categories, suggest another workflow or modify product data.
5. Add a bounded, optional hero configuration only for the content the launch needs: plain-text title, supporting text, an allow-listed internal CTA target and constrained cover focal point. Set explicit maximum lengths in the ADR and OpenAPI. Defaults use the real store name/description; do not insert generic performance or shipping claims.
6. Keep brand colour selection separate from the sub-template. Suggested burnt orange, burgundy and sport accents are design defaults; an owner's existing colour is not silently overwritten. Define accessible component roles so every allowed swatch remains usable in each composition.

Use the existing logo, cover and product-photo pipeline. Launch category tiles can use an actual published representative item photo with a text fallback; curated category artwork and mobile-specific cover uploads are optional later work requiring their own data contracts. Do not treat existing photos as evidence for invented products.

Update OpenAPI by hand and regenerate the web DTOs; never edit generated types. Follow the existing Go adapter → app → domain dependency rule, constructor injection, RLS and migration conventions. Backend endpoint/schema work has the ownership boundaries documented in root `CLAUDE.md`.

**Acceptance:** the server persists a valid visual key; old settings and stores work; a visual switch preserves all catalog IDs and settings; invalid parent/key combinations fail; the public response remains client-safe. The ADR states that visual selection does not affect an order already placed.

## Phase 2 — Prove all three visual sub-templates

Create one desktop and one 390 × 844 concept for **each** family using the same realistic catalog and brand assets. This is six views, not three unrelated sites or one theme with three colours. Use the supplied PNGs as the visual authority, with the refinements in the review. Review these together before implementing the new UI.

The proof must include a compatible-bike choice, enabled shopping routes, real product or kit facts, and a current order summary. Use clearly labelled fixture data until real store assets are supplied; do not ship the composite PNGs as backgrounds or pass their illustrated prices, reviews and brand marks off as live catalog content.

- **Cruiser 1:** balanced photographic hero, bold condensed headings, clean warm shopping surface, photo-category grid and kits/build choice.
- **Cruiser 2:** editorial split cover and category rail, restrained serif headings, ivory content and curated collections. On a phone the rail becomes a labelled disclosure, not a reduced desktop sidebar.
- **Esportivas:** shorter performance hero, prominent configured-bike selector, technical category strip and efficient product grid. Manufacturer branding cannot replace actual compatibility filtering.

Use the current readable body font and tabular money. Select and bundle the actual display font assets, with licensing/provenance, as part of this proof. Keep the admin in the existing Encomendo system.

Also prove the included preview-first editor at desktop and phone sizes. The desktop concept must show sub-template selection, the active settings group, preview device controls and distinct unsaved/saved and online/offline states. The phone concept must show the edit-to-preview transition and an always-visible way back to editing.

**Acceptance:** the three identities differ in structure, survive the same long content and missing images, and expose the same purchase path. Capture the approved references and a small surface brief for later implementation. New storefront-scoped visual tokens are documented when built; this plan does not rewrite `DESIGN.md`.

## Phase 3 — Build the shared rendering system and complete the family

Suggested boundaries, to fit the existing Vue package structure:

| Target | Change |
| --- | --- |
| `web/packages/storefront/src/presentations/` (new) | Typed registry for known keys, allowed parent, homepage composition and scoped token values; static imports only |
| Shared `StoreHome` component (new) | Select a controlled composition from the registry and render common props/slots for fit, enabled sections, categories and catalog content |
| `StoreHeader.vue`, `HomeSections.vue`, `FitsStep.vue` | Refine styling and composition hooks; preserve safe URLs, niche words, labels, skip and selection behaviour |
| `ItemCard.vue`, `KitCard.vue`, `KitDetail.vue` | Presentation variants with consistent price, lead-time, kit identity and add/change semantics; clean image fallbacks |
| `OptionsSheet.vue`, `OptionChoices.vue`, `SwapSheet.vue` | Retain required choices, keyboard/focus behaviour and existing allowed kit swaps; do not put a full configurator on every homepage |
| `CartBar.vue`, `OrderSummary.vue` | Expose current quote state and ready-by information without duplicating totals or deposit arithmetic |
| Store app `App.vue`, `HomeView.vue`, catalog sections | Compose the shared UI around the existing stores and routes; keep API calls out of components |
| Admin `PortalPreview.vue` | Render the same selected homepage composition using merged draft data; preserve inert preview behaviour |

The registry controls a finite set of compositions; do not add arbitrary block JSON, tenant code, generated component names or dynamic imports from server strings. Scope presentation variables below the storefront root so dark hero styling cannot leak into admin forms or the shared client-account host.

Build one reference vertical slice to establish the interfaces, then implement both remaining compositions before calling the family complete. Switching a visual sub-template changes presentation, not cart entries, quantities, option IDs, backend calculation rules or tracking semantics.

The legacy layout continues to work for other niches. A store with only Kits prontos enabled still lists kits; a store with only Monte o seu enabled opens that route directly. Missing optional content collapses cleanly.

**Acceptance:** all three choices render through real store routes and the same public types. Preview and live use the same composition. Guest order placement, kit swaps, customisation, PIX confirmation and tracking continue to work.

## Phase 4 — Build the preview-first portal editor

Include the workspace inspired by preview 1 in the first release. Preserve the existing Modelo, Aparência, Seções, Informações and Pagamento forms and save operations, but arrange their entry points around a prominent live preview. Under the selected Motos parent show three preview cards and the current “Em uso” marker. Distinguish the existing parent-template action from a visual-only selection. Final pt-BR wording belongs in the ADR/product glossary, rather than being invented in implementation.

The desktop workspace has:

- A toolbar with the store address, current sub-template, device preview controls, save feedback and the existing publish/unpublish action. Unsaved form state and whether the store is online are separate indicators.
- A settings rail for the existing groups and supported section visibility controls. Keep the existing app navigation; omit the duplicate global navigation shown in preview 1.
- A dominant central preview, rendered by the shared storefront composition and updated from local form state.
- A contextual settings panel for the active group when width permits. Use the existing fields and validation; unsupported general page-builder controls do not appear.

Selecting a visual card previews it immediately with the owner's catalog but does not persist until the existing save action succeeds. Show unsaved, saving, saved and conflict states. Keep `portal:write` enforced in the backend. Avoid a confirmation dialog for every reversible preview choice.

Device controls must change the actual preview layout rather than scale a static picture. A 390 px phone preview must use the phone composition even inside a desktop admin window; use container-aware presentation layout so this does not depend on the outer viewport. Preserve the inert preview: storefront purchase/contact controls inside it do not navigate away from the editor.

At intermediate widths combine the settings rail and contextual panel so the preview has useful space. At phone width edit one panel and open a full-screen preview with a visible Fechar action that returns to the same group and preserves unsaved values. Do not squeeze the screenshot's four columns into a tablet. Retain 48 px phone controls, focus return and sticky form actions.

Keep immediate photo-save semantics explicit. The initial sub-template feature does not create server-side staged revisions, global undo/redo, arbitrary section order, banner-height sliders or general page building. Those controls require separate persistence and publishing decisions. Do not label the live store “Rascunho” simply because one local form field is unsaved.

**Acceptance:** changing Cruiser 1 → Cruiser 2 → Esportivas previews correctly, saves/reloads correctly and preserves catalog, compatibility configuration, payment settings and orders. Preview device controls produce the matching responsive composition inside a desktop workspace. Switching settings groups or opening/closing phone preview preserves unsaved values. A version conflict keeps a clear reload/recovery path. Phone editing and the hosted Android admin still work. The first release includes this workspace, rather than only adding sub-template cards to the old tab layout.

## Responsive and state acceptance matrix

Test desktop around 1440 × 900, intermediate width around 900 px, phone at 390 × 844 and a 320 px stress width. At 900 px the three-column catalog becomes fewer columns; on phone filters and order detail use a sheet or normal route. Use one sticky order bar, safe-area padding and 48 px controls. Do not combine a bottom navigation and an order bar without reserving space and demonstrating why both are needed.

| Case | Required outcome for every sub-template |
| --- | --- |
| First visit, configured filter | Configured question precedes catalog choices; “Ver tudo” remains available |
| Chosen bike and route change | Selection persists within the existing per-store tab scope and can be changed |
| Missing filter, cover, logo or photos | Usable text and controls; no broken selector or invented imagery |
| Empty catalog or no fit matches | Existing pt-BR empty wording and a clear supported recovery action |
| Long names and many categories | No horizontal page overflow, clipped amounts or hidden actions; bounded preview samples are identified |
| Add an item with required options | Options are completed before addition; selections survive recoverable errors |
| Change quantity or kit swap | Quote updates from the backend; stale results do not overwrite the latest quote |
| Quote loading/failure | Visible status, retry and no submission against a stale quote |
| Price/date changed or item withdrawn | Existing conflict/unavailable handling remains visible and actionable |
| Delivery versus pickup | Real handover choice; frete wording stays truthful; no fabricated shipping arrival |
| Anonymous checkout and retry | Login stays optional; duplicate submissions retain existing idempotency behaviour |
| Editor save/upload conflict | Unsaved content and live/photo-save semantics are clear; recovery uses the server version |
| Editor device controls | Desktop and phone preview modes use the actual responsive composition independently of the admin window width |
| Editor settings and preview transitions | Active group, unsaved values and keyboard focus survive group changes and closing the full-screen phone preview |
| Unpublished page | Preparation state; existing tracking and allowed routes continue to function |
| Keyboard, zoom, reduced motion | Visible focus, labelled controls, logical focus return, readable reflow and no mandatory animation |

## Verification and release

Add meaningful tests for new parent/sub-template validation, migration compatibility, role enforcement, optimistic version handling and client-safe projection. Add a regression scenario proving a visual-only switch never calls the niche-template application/seed path. Use existing domain, application, HTTP and PostgreSQL test conventions; do not invent a parallel test harness.

Extend storefront/admin component and store tests for shared composition, fallbacks, draft preview, selected-key saves and quote states. Use Playwright for all three visual options at desktop/phone size, including an owner switch/save/reload and an anonymous customer order. Verify the preview-first workspace's device controls, settings navigation, inert storefront controls and full-screen phone preview with unsaved values preserved. Assert the important behaviours; avoid tests that merely repeat the registry mapping.

Implementation checks, run from the normal repository locations:

```sh
# web/
pnpm api:types
pnpm lint
pnpm typecheck
pnpm --filter @encomendo/storefront test
pnpm --filter @encomendo/store test
pnpm --filter @encomendo/admin test
pnpm build
pnpm exec playwright test --project=store --project=store-phone
pnpm exec playwright test portal.mock.spec.ts phone-portal.mock.spec.ts

# repository root, before implementation is declared complete
make lint test
make test-integration
```

The plan changes no application code, so these implementation checks were not run as part of this document review. Backend integration tests are required once persistence/adapters change. Existing `playwright.config.ts` starts the preview servers; use its host and fixture setup.

Inspect desktop and phone captures for all three sub-templates in one batch, fix material issues together and confirm in at most one further batch. Verify actual contrast, keyboard flow, touch targets, overflow, safe-area clearance and preview/live parity. Update the scoped visual documentation and token sidecar from the built result; preserve the management system. Review final photographs/fonts and their provenance before release.

Release behind explicit owner selection; do not automatically restyle existing Motos stores. Rollback is selecting the legacy presentation without modifying catalog or order data. A release is complete only when all three sub-templates are selectable, functional and verified, and the preview-first editor works at desktop and phone sizes.

## Deferred scope

Favourites, reviews, instalment payments, best-seller ranking, hierarchical vehicle fitment, sourcing filters, dedicated item-detail routes, arbitrary section reordering and staged publish revisions are separate features. None is required to deliver the confirmed multi-sub-template family. The product detail pictured in preview 3 is an interaction reference; the existing kit and option flows cover the launch task without inventing a new route.
