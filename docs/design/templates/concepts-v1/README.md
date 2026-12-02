# Motorcycle storefront visual concepts

Six raster concepts for the confirmed Motos sub-template family: Cruiser 1 / Custom, Cruiser 2 / Heritage and Esportivas. Each pair shows a desktop viewport at **1440 × 960** and a mobile viewport at **390 × 844**. Open an image to inspect it at its exported dimensions.

These concepts were approved on 2026-12-02 as the visual authority for the three styles; they are not implemented interfaces. IRON ROAD, motorcycle models, product photographs, prices, sinal and dates are demonstration content. A visible “Demonstração” label identifies the illustrative store. The original reference PNGs are unchanged.

| Style | Desktop 1440 × 960 | Mobile 390 × 844 |
| --- | --- | --- |
| Cruiser 1 / Custom | [Open desktop](cruiser-1-desktop.png) | [Open mobile](cruiser-1-mobile.png) |
| Cruiser 2 / Heritage | [Open desktop](cruiser-2-desktop.png) | [Open mobile](cruiser-2-mobile.png) |
| Esportivas | [Open desktop](sport-desktop.png) | [Open mobile](sport-mobile.png) |

## Cruiser 1 Custom

Graphite and burnt orange, workshop photography, condensed headings and a warm shopping surface. The phone layout brings the selected bike and purchase paths forward while retaining a compact order summary.

![Cruiser 1 Custom desktop concept](cruiser-1-desktop.png)

![Cruiser 1 Custom mobile concept at 390 by 844](cruiser-1-mobile.png)

## Cruiser 2 Heritage

The middle row of reference 2 defines this direction: burgundy and ivory, an editorial catalog, upright serif headings, leather and chrome. The desktop category rail becomes a compact catalog disclosure on mobile.

![Cruiser 2 Heritage desktop concept](cruiser-2-desktop.png)

![Cruiser 2 Heritage mobile concept at 390 by 844](cruiser-2-mobile.png)

## Esportivas

A shorter performance hero, prominent fit selector, technical category strip and product-focused catalog. The desktop uses a filter rail and order column; mobile uses compact item rows and one pinned order summary.

![Esportivas desktop concept](sport-desktop.png)

![Esportivas mobile concept at 390 by 844](sport-mobile.png)

## Common purchase experience

All three concepts show compatible-bike selection, Kits prontos, Monte o seu, product price and public lead time. The order summary shows the same illustrative R$ 1.490,00 total, R$ 447,00 sinal and ready-by date conditional on payment today. The implementation must obtain these amounts and dates from the backend. The concepts do not add reviews, favourites, instalment payments or sourcing data to the public contract.

Typography and generated details are visual references. Exact text, contrast, touch targets, keyboard operation, responsive behaviour and state transitions must be verified in implementation. Do not use these complete raster images as live page backgrounds or rasterised controls.

The included preview-first admin editor remains in the [implementation plan](../IMPLEMENTATION.md). This set contains the requested six storefront concepts; it does not add editor concepts beyond that count.

## Generation records

Generated with the built-in `image_gen` tool, using the supplied reference previews. [prompts.json](prompts.json) contains the original six prompt specifications. [generation.json](generation.json) contains the final selected prompts, source paths, references, native dimensions and correction history. Each final image has a matching JSON sidecar; all six carry `approved: true` and `approvedOn: 2026-12-02`.

High-resolution generated originals are retained in `sources/`. Two Heritage mobile format attempts are retained there as provenance, not additional proposed concepts. The selected Heritage phone source was corrected to the same tall aspect as the other mobile concepts before export.

[exports.json](exports.json) records the six exact-size exports. [export.mjs](export.mjs) uses Chromium canvas only for resolution conversion; it refuses mismatched aspect ratios rather than cropping or distorting a composition. No application code or production assets were changed.

## Implementation notes

- The live store uses the owner's cover photo for the hero and real item photos for category tiles, with a text fallback. It never uses the illustrative photographs or the drawn category icons of the concepts.
- IRON ROAD, prices, dates and models in the images are demonstration content. The implementation takes amounts and dates from the backend.
- The display names are Custom (Cruiser 1), Clássica (Cruiser 2, heritage) and Esportiva.
