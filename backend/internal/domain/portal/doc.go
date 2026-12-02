// Package portal owns a store's page settings: the template that sets the
// store's words, the brand colour, the logo, cover and footer photos, which
// sections the page shows, the "Serve em" filter, the information block, the
// PIX key and the appearance settings (theme colours, header, strip, price
// display and footer). It holds no catalog data and no order data.
//
// Rules it enforces:
//   - The brand colour is one of ten palette keys; the hex values live in the
//     web tokens and the backend stores only the key (ADR 0033).
//   - At least one of "Kits prontos" and "Monte o seu" stays on.
//   - The information block has a short description (160 characters), opening
//     hours (120), a pickup address (200) and up to five extra fields with a
//     title (30) and a text (300). Everything is trimmed and single-line,
//     except an extra field's text.
//   - A PIX key is stored in a normal form: digits for a CPF or CNPJ that pass
//     their check digits, a lower-case e-mail, "+55" and 10 or 11 digits for a
//     phone, a lower-case UUID for a random key. The Encomendo never receives
//     payments: the key is only shown to the client after the order
//     (docs/product/design-document.md, Pagamento).
//   - A store is published only when something is published in its catalog.
//     The aggregate cannot know that, so Publish takes it as an argument.
//   - A template is a global, read-only document (words, categories, the
//     "Serve em" field, a suggested status list). ParseTemplate validates it.
//   - Photo keys have one shape, t/{tenant}/portal/{logo|cover|footer}/{id},
//     and only the caller's own store may name one.
//   - A store page style ("Estilo da página") is a code-owned Presentation
//     with a key, a name and the niches it belongs to. A store holds no key
//     (Padrão) or one key whose parents list its template. Writing is strict:
//     an unknown key, or one of another niche, is refused. Reading is
//     lenient: a retired key reads as Padrão and stays stored. Changing the
//     template resets a style whose parents do not list the new one
//     (ADR 0036).
//   - The hero ("Capa") has a title (60 characters), a text (160), a button
//     target (a section target or fit) with the owner's words (30), a focal
//     point of the cover photo, 0 to 100 percent on each axis, a shade (0 to
//     80) and a solid panel. Empty means the store's own defaults. A new or
//     removed cover clears the focal point, because it belongs to one image
//     (ADR 0036, ADR 0037).
//   - The appearance settings (ADR 0037) never hold a price, a product or
//     any markup: a theme is a preset key and thirteen "#RRGGBB" colours
//     whose pairs keep WCAG contrast (4.5:1 for text, 3:1 for controls); the
//     header, strip and footer hold short single-line words, section targets
//     from a list and https links checked host by host. Each setting's zero
//     value is today's page, and a stored one is always in normal form.
//
// Field errors are shared.ValidationError values with the pt-BR wording of
// the "Página da loja (portal builder, admin)" section of
// docs/product/design-document.md. Nested fields are written as
// "info.extra[1].title".
//
// It imports only the standard library and other domain packages.
package portal
