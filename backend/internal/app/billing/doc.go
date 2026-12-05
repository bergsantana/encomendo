// Package billing holds the application layer of the store's plan and its
// subscription to Encomendo (ADR 0049): the use cases of Configurações ›
// Plano, the worker's billing steps, and the driven ports they need to keep
// subscriptions, invoices and payments and to talk to Encomendo's own Asaas
// account (the parent account, never a store's subaccount).
//
// Two driving sides over the same ports:
//   - Service, for staff: Plan (every role, settings:read) and, for the Dono
//     alone (billing:manage), Billing, SetDetails, PreviewChange,
//     ChangePlan, CancelChange, RequestCancel, WithdrawCancel,
//     ListInvoices, InstallmentLines and Pay. Features answers the other
//     contexts (through adapter/inproc) what the store's plan includes.
//   - System, for cmd/worker in a store's system scope: CreateSubscription
//     (C26), Advance (the dated steps and the payments' read-back),
//     Reconcile (C22, from billing.subscription_changed), ApplyEvents (the
//     webhook inbox), Remind (the dated e-mails) and EnsureWebhook. With
//     billing off it needs no Asaas, and only CreateSubscription acts.
//
// Notices, for the worker's outbox relay, e-mails the store's Donos from
// the events billing publishes (the design document's "E-mails to the
// Dono"), once each per store, kind and day (billing_notices), through the
// Mailer and OwnerRecipients ports; never with the Dados de cobrança.
//
// Rules this package keeps for its adapters and callers:
//   - a staff request writes the subscription and at most one new open
//     invoice, writing the subscription first: subscriptions_staff_guard
//     refuses a plan change while a proration is open (0045). Voiding and
//     re-issuing invoices, and every Asaas call but creating a customer or
//     a payment for Pay, are the worker's (C22);
//   - Asaas is never called inside a transaction: read in one, call with
//     none open, write in another (the ADR 0039 rule). Pay inserts its
//     payment as creating, with its id as Asaas's externalReference, before
//     the call, and records Asaas's answer in the store's system scope,
//     because only the system updates a payment (0045); the worker settles
//     any creating row by that reference;
//   - staff never write the Asaas subscription id, and staff writes of the
//     next action only move it earlier (the database keeps a later one);
//   - money crosses every port as integer cents of BRL, and amounts are
//     priced here, never sent by a client: a 12x payment is re-priced from
//     Encomendo's card rates on the server (Q2);
//   - the CPF or CNPJ of the Dados de cobrança only passes through to Asaas
//     (C15): the subscription keeps it masked, and no event carries it;
//   - every System step is idempotent on a replay: the worker and the
//     outbox deliver at least once.
package billing
