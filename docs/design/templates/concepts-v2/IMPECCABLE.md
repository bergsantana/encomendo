# Impeccable context for market concepts v2

## Request and scope

Create concept images for all additional market niches discussed with the user. This collection covers 32 market families. Each PNG is one comparison board containing a desktop storefront and its mobile interpretation; it is not an implemented app. The six motorcycle concepts remain in ../concepts-v1/.

The user corrected an attempted runnable-UI implementation: this task is image concepts under docs/design/templates/concepts-v2. Do not resume the mistaken storefront or editor implementation as a side effect.

## Sources of truth

Read ../../../../PRODUCT.md for product behaviour, ../../../../DESIGN.md for Encomendo's established management system, ../IMPLEMENTATION.md for the shared niche/sub-template separation, ROADMAP.md for coverage, and briefs/<market>.md for the target surface.

The existing application has Motos, Energia solar, Móveis planejados and Genérico presets. Including a market here commits it to concept exploration; it does not mean its specialised preset, technical rules or workflow is implemented.

## Design authority

The market briefs define candidate visual worlds and compositions. They are proposals awaiting review, not approved changes to DESIGN.md. A market family may have several sub-templates, and these boards show one initial direction per family. The listed alternate styles are a backlog, not additional generated concepts.

Use each market's physical products, buying task and decision order to define the composition. Do not make every board the same ecommerce homepage with a different colour. Preserve shared commerce truth while allowing authored visual differences.

## Product truth

All customer-facing wording is Brazilian Portuguese. Use the store's niche vocabulary when implemented. Show public price and lead-time information only. Calculated totals, sinal and dates must come from the backend in a real implementation. Customer pages never expose suppliers, costs, margins or “Pode atrasar”.

Technical sizing, measurement pricing, prescriptions, artwork proofing, date-specific capacity, uploads, appointments and installation planning appear only as explicitly proposed requirements in each brief. A concept must not imply that the current generic model already solves them.

For technically reviewed or measured projects, favour “Solicitar orçamento” and “Prazo após aprovação” over a fabricated automatic quote or delivery promise. Purchasable catalog packages may demonstrate the existing order/sinal/ready-by pattern using visibly illustrative data.

## Visual and responsive floor

Every board contains two coherent views of the same store: desktop at the logical 1440 × 960 viewport and mobile at the logical 390 × 844 viewport. The board's own raster dimensions are different from the represented viewport dimensions. Do not call a full comparison board an exact-size mobile export.

Use subject-appropriate generated product/interior photographs, readable utility type, complete product names, strong price alignment and large labelled phone controls. Mobile must reflow; a reduced desktop screenshot is insufficient. The primary customer task must be identifiable without the board caption.

Keep stock counts, sourcing badges, payment instalments, fake ratings, testimonials, savings guarantees and unsupported shipping claims out of the concept. Illustrative brand names and products are not real customer evidence.

## Provenance and approval

prompts.json stores the complete generation specification. Each PNG has a matching JSON sidecar with its prompt, represented viewport sizes, source and approved:false. Embed the exact prompt in the PNG when the helper is available. Original generated pixels remain in sources/.

Record explicit user selections before translating an image into application code. A style choice does not authorise specialised backend behaviour. Keep generated comparison boards as review artifacts; never ship rasterised UI as a live storefront.

## Review and next work

Inspect all generated boards once as a batch. Record missing or malformed desktop/mobile panels and material content problems; correct those together and confirm once. Do not enter an open-ended image polishing loop.

After visual review, choose which market families and sub-template directions to develop first, then define data contracts, domain gaps and validation with real businesses. Use the existing shared commerce core rather than separate applications per market.
