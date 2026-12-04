// Package meta is the adapter of Meta's APIs for ADR 0043: the Marketing
// API's create bodies, the check of the webhook signature, the Conversions
// API's hashing and the insights parser. It has no SDK and no generated code.
//
// Phase 0 holds the pure parts, with no network:
//
//   - the four create bodies of an ad (CampaignRequest, AdSetRequest,
//     CreativeRequest, AdRequest), written for each ads.Kind as the ADR's
//     table says: every object PAUSED, special_ad_categories empty, the
//     device automation off and the product extensions opted out;
//   - VerifySignature, which checks X-Hub-Signature-256 over the raw body in
//     constant time before anything reads the body;
//   - NewEventsRequest and the hashers (HashEmail, HashPhone) of the
//     Conversions API, with Meta's normalisation, so the raw email and
//     phone never leave the server unhashed and the CPF or CNPJ never
//     appears at all;
//   - ParseInsights, which reads a day of results into ads.Results with the
//     amounts as integer centavos, by string arithmetic and never a float.
//
// Phase 1 adds the Graph client (Client): one timeout per attempt, a retry
// only for reads after an outage, X-Client-Idempotent-Key on creates, the
// token in the Authorization header with appsecret_proof and never in an
// address, a log line that holds no query, body or header, and Graph's
// errors mapped to appads's (graph_errors.go). It implements
// appads.Connector: the Facebook Login for Business dialog and code
// exchange with the store's client_business_id, the Page, ad account and
// dataset lists, the Page token and its leadgen subscription, and the
// revoke. metafake is the fake Meta the dev stack and the tests run against.
// Everything a live Meta could answer differently lives in assumptions.go.
package meta
