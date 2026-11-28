// Package fake holds hand-written in-memory fakes of the ports of
// internal/app/portal, for use case tests:
//   - Repo is the storefront repository: rows visible only in their store's
//     scope, a first save that creates the row, optimistic versions, writes
//     refused outside a staff scope, and the global templates. Like the
//     Postgres adapter it refuses calls outside a fake transaction, and a
//     failed transaction undoes its writes.
//   - Catalog, Tenancy and Workflows fake the ports to the catalog, tenancy
//     and the status workflow presets, with the authorization their real
//     use cases ask of the caller, and undo their writes when the
//     transaction fails (the real ones join the portal's transaction).
//   - Storage fakes the object store of the logo and the cover, with a
//     staging area for uploads, and logs every call so a test can prove a
//     refused key never reached storage.
package fake
