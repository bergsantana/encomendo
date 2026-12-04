// Package campaigns is the WhatsApp marketing side of ADR 0043, which
// amends rule 8 of CLAUDE.md: the paid WhatsApp API is allowed for marketing
// campaigns only, on the store's own WhatsApp account. Order notices, the
// supplier message and the tracking code stay wa.me links.
//
// It owns:
//
//   - Consent, a person's "yes" to news from one store, with when and where
//     it was given and, once it ends, when and how;
//   - Template, the message the store wrote, and TemplateStatus, Meta's
//     review of it;
//   - Campaign, one send of a template to an Audience, which moves draft,
//     sending and sent, or cancelled.
//
// The rules it enforces:
//
//   - Only a person with an open Consent for this store receives a
//     campaign. A consent that was closed stays closed: closing never
//     reopens, and a new "yes" is a new Consent, so the history of when
//     someone said yes and stop is never rewritten.
//   - A template name is lower-case letters, digits and underscores, and its
//     body holds {{1}} for the person's first name and no other variable.
//   - A template moves pending to approved or rejected, and approved to
//     paused and back. Rejected is final.
//   - A campaign needs at least one recipient to start, and starts once.
//
// The package imports domain/shared and domain/leads. It has no clock.
package campaigns
