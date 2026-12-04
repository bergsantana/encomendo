// Package campaigns is the application layer of the campaigns context (ADR
// 0043, which amends rule 8): WhatsApp marketing messages from the store's
// own WhatsApp account, only to people with an open consent.
//
// Phase 0 holds only the driven port of Meta's WhatsApp Business Platform
// (ports.go). The consent and template repositories, the sender in the
// worker and the use cases come with phase 5.
//
// Rules this package states for its adapters and callers:
//
//   - Marketing goes through POST /{phone_number_id}/marketing_messages (the
//     Marketing Messages API), never the plain Cloud API, which stops sending
//     marketing on 2027-10-13. Order notices, the supplier message and the
//     tracking code are wa.me links and never pass through here.
//   - A message goes only to a phone with an open Consent for the store. The
//     sender checks it again at send time, not only when the audience was
//     counted.
//   - Meta bills the store's WhatsApp account, never Encomendo.
//   - Tokens travel as a Secret and are never logged.
package campaigns
