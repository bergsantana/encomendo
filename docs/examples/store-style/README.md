# Store style files

A style file is a JSON document that holds the look of a store page: its style, colours, header, banner, strip, price display and footer. The admin's "Página da loja" reads it with **Importar estilo** and writes it with **Exportar estilo** (ADR 0037, section 10). It is data, not code: no part of the app knows any example by name.

- `iron-garage.json`: a dark and red motorcycle garage store (style Custom, colour combination Garagem, four promises under the banner, a footer with a photo banner and a highlight).

## Format

```jsonc
{
  "format": "encomendo/store-style",   // required, exactly this
  "version": 1,                         // required, the only version so far
  "presentationKey": "motos_cruiser_1", // a page style of the store's Modelo, or null for Padrão
  "colour": "grafite",                  // one of the ten "Cor da loja" swatches
  "theme": { "preset": "garagem", "colours": { /* thirteen #RRGGBB roles */ } }, // or null: Automática
  "header": { "brand": "name", "links": [], "cart": "icon" },   // or null: today's header
  "hero": { "title": "", "text": "", "cta": "kits", "label": "", "focalPoint": { "x": 50, "y": 50 }, "shade": 40, "panel": false },
  "strip": { "visible": true, "items": [] },                      // or null: no strip
  "catalogDisplay": { "priority": "cash", "showCash": true, "showInstallments": true, "showInstallmentTotal": true },
  "footer": { /* as the footer request */ }                      // or null: no footer
}
```

Every group is a body the API already takes, with the same field names and limits (`docs/api/openapi.yaml`): `theme` is `StoreTheme`, `header` is `StoreHeaderRequest`, `hero` is `StoreHeroRequest`, `strip` is `StoreStripRequest`, `catalogDisplay` is `CatalogDisplay` and `footer` is `StoreFooterRequest`. So a file is what a "Salvar" would send.

- Every top-level group is optional. Only the groups a file has are applied. A group set to `null` returns to its default, as `null` does in the requests.
- Colours are `#RRGGBB`. The theme must pass the same contrast rules as in the editor.
- Unknown fields, a wrong `format` or `version`, and any invalid value refuse the **whole** file: nothing is applied.

## What is not in a file

Photos (logo, cover and footer photo: they are uploaded, only the focal point stays), which sections are on, the page filter, Informações, the PIX key, the Modelo and whether the page is published. A file never holds HTML, CSS or code.

## How to import

1. Open "Página da loja" and click **Importar estilo**.
2. Pick the `.json` file (up to 64 KB). The app checks it; if something is wrong it says what and where, and changes nothing.
3. Confirm. The groups of the file replace the form's values, and the preview updates at once. **Nothing is saved yet**: review the preview and click "Salvar" (the look groups share one "Salvar"; Catálogo has its own). The server checks everything again.

**Exportar estilo** downloads the form as it is now, as `{slug}-estilo.json`, so another store (or the same one later) can import it.

A header link or strip item whose section is off in the importing store is kept and marked "Destino oculto" in the editor; the public page leaves it out.
