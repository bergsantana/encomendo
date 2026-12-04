// Package ads is what a store needs to advertise on Meta (Instagram and
// Facebook) from Encomendo: the kind of ad (Kind), the daily budget
// (Budget), the region (Area), the dates (Schedule), the Ad aggregate that
// walks draft, in review, active, paused, ended or rejected, and the daily
// numbers Meta reports back (Results), and the store's Meta Connection.
// ADR 0043 holds the decisions.
//
// The rules it enforces:
//
//   - An ad is one of three kinds: traffic to the store page, a WhatsApp
//     conversation, or a lead form. The kind never changes after creation.
//   - The budget is whole centavos of BRL per day, above zero and not below
//     the minimum the caller read from Meta. The minimum is an argument,
//     never a constant here, because Meta sets it per ad account.
//   - The area is a city key from Meta's own search with a radius of 1 to 80
//     km, and optionally the coordinates of its centre.
//   - The schedule starts on a civil date and may end on a later one, at
//     most 90 days after the start.
//   - An ad moves one step at a time: draft to in review, in review to
//     active or rejected, active and paused both ways, and active, paused or
//     in review to ended. Ended and rejected are final.
//   - A Connection holds the store's token only sealed. It is "choosing"
//     after the login, "connected" once the Dono picked a Page, an ad
//     account in BRL and a dataset, and "needs_reconnect" once Meta refused
//     the token or it expired; a new login forgets the picks.
//   - Meta lets an ad set's budget change 4 times per rolling hour, so the
//     Ad keeps the times of its changes and refuses the fifth, and says when
//     the next is allowed. A draft has not reached Meta yet, so its budget
//     changes are free.
//   - Each kind has its own texts: a headline (40) for a traffic ad only, a
//     welcome message (300) required for a WhatsApp ad only, a form for a
//     lead form ad only. The photo is the target item's or kit's, or the
//     store page's cover, the only one for "Monte o seu" and the page.
//   - A draft is sent to Meta by one send at a time (BeginSubmit, a lease of
//     SubmitLease); a send that stops keeps what Meta made (KeepProgress),
//     so the next makes only the rest. Only a draft is discarded.
//   - A paused ad past its last day is never resumed; an ended ad keeps
//     when it ended. Meta's rejection reason is kept as Meta wrote it, cut
//     to 1000 characters. An approved ad may carry Meta's delivery issue.
//   - Results are daily (reach of one day) and whole-life Totals (Meta's own
//     reach); days are summed without reach.
//
// The package imports only domain/shared. It has no clock: every method that
// stamps a time takes it as an argument. Restore rebuilds a stored Ad and
// checks that its status agrees with the rest.
package ads
