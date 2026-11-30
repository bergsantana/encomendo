// Package audit explains the store's audit log to the people who manage the
// store: Atividade da loja (ADR 0034).
//
// The database writes the log: an audit_row() trigger copies each changed
// row of an audited table, before and after, with who acted and in which
// transaction. Nothing in Go writes it. This package only reads those rows
// and turns the rows of one transaction into entries a person can read.
//
// Rules it enforces:
//   - Only what the catalogue lists is ever shown. A table missing from the
//     catalogue, and a column it does not list, never leave this package, so
//     a column added later stays hidden until someone labels it. Ids, tenant
//     ids, versions, timestamps of the row itself and *_hash columns are
//     never listed.
//   - Cost and price-paid columns are flagged. A reader who does not see
//     costs (anyone but the owner, identity.SeesCosts) never gets them, and a
//     row or an entry left with nothing to show is dropped (docs/product/
//     design-document.md, "Atividade").
//   - Labels and parts are pt-BR and use no niche word. "{Montagem}" in a
//     label is the store's own assembly word, which the reader's screen
//     fills in, as Configurações does. No label or part is ever built from
//     a cost column.
//   - Values are plain data for the screen: codes become their pt-BR names,
//     money stays integer cents.
package audit
