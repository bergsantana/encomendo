// Package leads is the application layer of the leads context (ADR 0043,
// phase 3): "Interessados", fed by the store's Meta lead forms and by staff,
// and the data of the store's privacy notice.
//
// Who may do what (docs/api/openapi.yaml, tag leads):
//
//   - order:read (every role) reads the list and one Interessado;
//   - order:write adds, corrects, moves and notes them, reads Hoje's count,
//     and makes "Criar pedido" (ConvertForOrder, called by app/order in the
//     order's own transaction);
//   - order:manage (Dono, Admin) erases one at the person's request;
//   - the worker's system scope applies the stored webhook events
//     (ApplyEvents) and erases the leads past RetentionMonths
//     (AnonymizeDue); StaffNotices sends the new Interessado e-mail;
//   - the store page reads the privacy notice's data (Privacy).
//
// The rules it states for its adapters and callers:
//
//   - The webhook only says a lead exists (its ids). The worker reads the
//     lead back from Meta at once, through Forms, and trusts nothing else
//     in the webhook body. An event is applied once per leadgen id.
//   - No Meta token reaches this context: Forms is implemented by the ads
//     context, which keeps the store's token.
//   - Interessados are staff data and never reach the store page; the
//     privacy notice carries the store's own public data only (rule 7). The
//     staff e-mail never carries the person's data.
//   - Erasure removes the person's data from the lead and its entries; the
//     audit log never held them (0037).
package leads
