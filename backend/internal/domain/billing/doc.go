// Package billing is the store's plan and its subscription to Encomendo
// (ADR 0049): the versioned plan catalogue, the subscription's states and
// dates, Encomendo's invoices to the store and their payments on
// Encomendo's own Asaas account. Its money flows from the store to
// Encomendo; a client paying a store is the charge context.
//
// The rules it enforces:
//
//   - The plan catalogue is data (C2): three plans (Básico, Profissional,
//     Avançado), each monthly or yearly, each row versioned with a price, a
//     rate per sale (1 to 1000 basis points), a rank and its features.
//     Básico has none of the features ads, leads and campaigns. A
//     Catalogue is checked when it is built.
//   - Every billing date is a calendar day in Brazil's time (C6, calendar.go):
//     a 14-day trial, 7 days of grace, a renewal issued 7 days before the
//     period ends.
//   - A Subscription is trialing, active, past_due, suspended or cancelled,
//     and moves only through its methods (transitions.go, paid.go,
//     change.go, cancel.go, reconcile.go). One trial per store (Q4). At the
//     trial's end the plan chosen applies, else Básico mensal (Q1). An
//     invoice unpaid the day after its due date makes it past_due, and 7
//     days of grace later it is suspended. Periods are dates that payment
//     never moves, except when a suspended or cancelled subscription is
//     paid (re-dating, C8).
//   - An upgrade applies at once with a proration by days (Prorate: rounded
//     down, waived below R$ 5,00, plus the whole difference when the next
//     period is already paid); a downgrade or a cycle change applies at the
//     end of the paid period, as the pending change (C10). With the current
//     period unpaid there is no paid period left, so a change applies at
//     once and the period's invoice is issued again.
//   - A cancel is a pending fact (C21): at the trial's end during the trial,
//     at the end of the last paid period, at once when the current period
//     is unpaid; never refunded (C23).
//   - A subscription holds at most one pending fact: a plan change or a
//     cancel. A staff request writes the subscription and at most one new
//     open invoice; voiding and re-issuing invoices is Reconcile's, run by
//     the worker as the system (C22).
//   - An invoice is paid by at most one confirmed Payment. A yearly invoice
//     may be paid on the card in up to 12 installments of at least R$ 5,00,
//     with an "Acréscimo do cartão" the Dono pays, priced by
//     charge.CardCost with Encomendo's own card rates (C11, Q2); it never
//     counts towards the invoice.
//   - Dados de cobrança keep the CPF or CNPJ masked only (C15).
//
// Time always arrives as an argument; nothing here reads a clock.
package billing
