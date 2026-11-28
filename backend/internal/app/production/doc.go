// Package production holds the use cases of Produção (docs/architecture.md
// section 4.2; ADR 0032): the board of the in-house items with its stages,
// the moves between them, who is in charge of a job, the store's list of
// stages, and the weekly plan ("Semanas") and Hoje's line.
//
// Production depends on orders and orders never know production
// (backend/CLAUDE.md: no two contexts with ports to each other). The board's
// items are read from the order context and every move of an item goes back
// to it through Orders, in the same transaction that saves the job, so the
// order's status and the job commit together.
//
// Rules this package enforces:
//   - while Produção is off every use case but the reads of Stages, Today and
//     OrderJobs answers ErrProductionDisabled (ADR 0032);
//   - an item is on the board only while the order context lists it; a job is
//     written on its first write, and an in_production item with no job is in
//     the first stage;
//   - the caller sends the version of the job it read, and 0 when there was
//     no job: two people moving the same job is a version conflict;
//   - a stage that holds a job cannot be removed, and the first save of a
//     list moves the jobs of the default stage to its new id in the same
//     transaction;
//   - the weekly plan is schedule.Loads over the same capacity and queue the
//     order context dates its forecast with, so Semanas and the order screen
//     never disagree.
package production
