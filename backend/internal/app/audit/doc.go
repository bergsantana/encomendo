// Package audit holds the use cases of Atividade da loja: List reads the
// store's audit log as entries a person can read, and Purge removes what is
// older than the retention (ADR 0034). The database writes the log and
// domain/audit explains it; this package decides who may read it and what
// of it leaves the server.
//
// Rules it enforces:
//   - List needs identity.PermAuditRead (Dono and Admin). A viewer is built
//     from the principal on every call, so another store's rows and cost
//     fields for anyone but the owner never leave (identity.SeesCosts).
//   - Only opaque ids leave: an entry id is an HMAC of the store, the
//     transaction and its first row, and a page cursor is sealed. A
//     transaction id and a row id count for the whole cluster, so showing
//     them would let a store watch the other stores' activity.
//   - Only a staff member actor carries an id and a name; every other kind
//     carries its kind alone, so no client account id reaches a store.
//   - Pages hold whole transactions, never cut in the middle, and are never
//     cached.
//   - Subject labels and member names are read in the reader's own
//     transaction, through ports that keep their own permissions. What the
//     reader may not read shows its generic word (the label is left empty).
//   - Purge runs in a system scope only, for the store of that scope.
//   - Raw Old and New values are never logged.
package audit
