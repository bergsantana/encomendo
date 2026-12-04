// Package ads is the application layer of the ads context (ADR 0043): the
// Dono connects the store's Meta account, the Dono and the Admin create,
// pause and resume ads and change their budgets, and every role reads the
// results.
//
// The driven ports (ports.go) are Meta's Graph API for the connection, the
// ad chain, the review state, the insights and the city search, the
// Conversions API for measuring orders, and the store's connection, vault,
// OAuth states and staff access. Phase 1 builds "Conectar a Meta"
// (connect.go): the login with a single-use state bound to the browser, the
// Dono's role read again on the callback, the token sealed and bound to the
// store, the live lists, the picks (an ad account in BRL only) with the Page
// subscribed to leadgen, and "Desconectar". Phase 2 builds Anúncios: the
// minimum budget (kept 10 minutes per ad account) and the plan, the city
// search, "Novo anúncio" (a draft kept first, then Meta's chain outside any
// transaction, every step with its own key), "Enviar para a Meta" and
// "Excluir rascunho", Pausar, Retomar and Encerrar on the campaign,
// "Mudar orçamento" within Meta's 4 changes per hour, the list and the ad's
// page from Encomendo only, and the worker's hourly Poll (ForSystem).
//
// Rules this package states for its adapters and callers:
//
//   - Tokens travel as a Secret, which prints as "[redacted]" everywhere. A
//     port method never returns one inside an error.
//   - Every create takes an IdempotencyKey made from the ad's own id and the
//     step, so a retry after a lost answer never makes a second campaign.
//   - Every object is created PAUSED; SetStatus switches the ad on after the
//     whole chain exists.
//   - Nothing here reaches the store page (rule 7): ad spend and results are
//     staff data.
package ads
