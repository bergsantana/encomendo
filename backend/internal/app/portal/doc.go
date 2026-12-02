// Package portal is the application layer of the store's page settings
// ("Página da loja"): the portal builder the owner and admins use, and the
// reads the store page and Minhas encomendas make of it.
//
// It owns the use cases of domain/portal and its driven ports: the settings
// repository, and the small ports to the catalog (to seed a template and to
// know whether anything is published), to tenancy (the niche, the store's
// name and slug), to the status workflow presets (a template's suggested
// list) and to the object store (the logo and the cover). It never reads or
// writes another context's tables: the catalog is seeded through its own
// use cases, behind adapter/inproc (ADR 0033).
//
// Rules it enforces:
//   - Every builder use case needs portal:write (owner and admin);
//     StoreWords needs order:read, so every staff role gets the store's
//     niche words.
//   - Every write is optimistic: it carries the version it read, and a
//     stale one is shared.ErrVersionConflict.
//   - "Usar este modelo" only adds: it creates the template's missing
//     categories and its "Serve em" field, matching by name ignoring case,
//     and never renames, removes or edits what the store has. It sets the
//     filter only when none was set, and only suggests the status list.
//   - Publishing needs at least one published item or kit in the catalog.
//   - The page's settings are cached for 5 minutes under
//     t:{tenant}:portal:page and dropped by every write. The PIX key is
//     never cached, and the filter's field and values are read from the
//     catalog (itself cached) on every read, so a new value shows at once.
//   - Photos go through the same signed upload and checked confirmation as
//     the catalog's (ADR 0028), under t/{tenant}/portal/{logo|cover|footer}/{id}.
//   - The store page's reads (ForStorefront) carry nothing internal: no
//     PIX key in the page, no supplier, no cost.
package portal
