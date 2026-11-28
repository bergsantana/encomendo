// Package production is the workshop's board: the store's ordered stages
// ("Etapas da produção") and the job that follows one in-house order item
// through them, with the person in charge of it.
//
// The rules it enforces (ADR 0032, Produção; docs/plans/m6-code-design.md
// section 1.5):
//
//   - A store has 1 to 10 stages. Names are 1 to 40 characters and unique
//     ignoring case and accents. Until the owner saves a list, the store has
//     DefaultStages: one stage, "Em produção". A stage that holds jobs
//     cannot be removed; renaming one is allowed.
//   - The board is "Na fila", then each stage, then "Pronto". A job moves
//     one step at a time: start (Na fila to the first stage), next, previous
//     (the first stage goes back to Na fila) and finish at the last stage.
//     Finish with "Tudo certo" makes the job done; "Com defeito" sends it to
//     the first stage again.
//   - A job has at most one assignee, the "responsável". Whoever may assign
//     (production:assign) assigns and unassigns anyone who may produce
//     (production:write), so a viewer is never responsible. Anyone who may
//     produce takes an unassigned job and drops their own.
//
// The domain decides from facts the caller passes in (may this caller
// assign, may this member produce), never from roles, so it does not import
// identity: the app layer asks identity.Allows and passes the answer.
// Statuses of the order item stay in the order context; a job keeps only the
// stage and the assignee.
//
// It imports only the standard library and other domain packages. There is
// no clock and no I/O.
package production
