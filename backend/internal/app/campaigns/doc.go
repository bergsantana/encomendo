// Package campaigns is the application layer of the campaigns context (ADR
// 0043, phase 5, which amends rule 8): WhatsApp marketing messages from the
// store's own WhatsApp account through Meta's Marketing Messages API, only to
// people with an open aceite de novidades.
//
// It holds the use cases of "Conectar o WhatsApp" (Embedded Signup), the
// modelos de mensagem, the Campanhas de WhatsApp and the aceites (UseCases),
// the store page's box and its order (ForStorefront), the Interessados' side
// (ForLeads), and the worker's applying of Meta's webhook events, sender,
// daily account read and erasure (ForSystem).
//
// Rules this package states for its adapters and callers:
//
//   - Campaigns are served only with META_ENABLED and META_WHATSAPP_CONFIG_ID
//     (Deps.WhatsApp set); otherwise UseCases answer ErrCampaignsOff (404) and
//     the store page never asks. The aceites the order and leads contexts
//     write, and the erasure, work either way.
//   - Marketing goes through POST /{phone_number_id}/marketing_messages, never
//     the plain Cloud API. Order notices, the supplier message and the
//     tracking code stay wa.me links and never pass through here.
//   - A message goes only to a number with an open aceite: the sender checks
//     it again just before each send, sends from 9h to 20h in the store's time
//     zone within Meta's limit, and sends each person at most once: a send
//     whose answer was lost is never retried.
//   - Answers carry counts, never who; recipients' numbers and first names
//     are erased 30 days after the campaign ends.
//   - Meta bills the store's WhatsApp account, never Encomendo. Tokens travel
//     as a Secret, sealed at rest, and are never logged.
package campaigns
