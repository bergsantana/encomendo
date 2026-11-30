// Package relay hands the outbox's events to their handlers (ADR 0034).
//
// Every write that publishes an event stores it in outbox_events in the
// same transaction (appshared.EventPublisher), so an event exists exactly
// when its change committed. cmd/worker drains them here, one store at a
// time, in that store's system scope: RLS lets only that scope read, mark
// and purge the store's events.
//
// Rules it enforces:
//   - Delivery is at least once. An event is marked published only after
//     its handler succeeded; a crash in between hands it over again, so a
//     handler must tolerate a repeat (a staff email may go out twice).
//   - A failure retries with backoff: one minute, doubling, at most one
//     hour. After MaxAttempts the event is marked failed and left for a
//     person; it never blocks the events after it.
//   - An event with no handler is marked published at once, so the queue
//     never fills with events nothing reads.
//   - A batch is claimed with its rows locked (SKIP LOCKED), so two workers
//     never hand over the same event.
//   - The store is always the scope's: a handler gets the event's payload,
//     never a store named in it.
//   - What is stored about a failure is the handler's error kind, never the
//     payload or an address.
package relay
