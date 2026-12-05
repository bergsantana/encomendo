// Package campaigns is the WhatsApp marketing side of ADR 0043, which
// amends rule 8 of CLAUDE.md: the paid WhatsApp API is allowed for marketing
// campaigns only, through Meta's Marketing Messages API on the store's own
// WhatsApp account. Order notices, the supplier message and the tracking
// code stay wa.me links.
//
// It owns:
//
//   - Account, the store's WhatsApp Business account and number, with Meta's
//     review of the number and whether it may send (Ready, Issue);
//   - Consent, a person's aceite de novidades from one store, kept per
//     WhatsApp number, from the yes to its end;
//   - Template, the message the store wrote, with Meta's name made from it,
//     the fixed Footer and an optional button, and TemplateStatus, Meta's
//     review of it;
//   - Campaign, one send of a template to an Audience, and its recipients'
//     states (RecipientState), the audience split (Select) and the sending
//     window (SendingWindow).
//
// The rules it enforces:
//
//   - A consent that was closed stays closed: a new yes is a new Consent, so
//     the history of yes and stop is never rewritten. "Parar" replies are
//     recognised by IsStopWord; a number WhatsApp reports without the ninth
//     digit matches (PhoneVariants).
//   - A template body holds {{1}} for the first name at most once, never at
//     its start or end, and no other variable; pending moves to approved or
//     rejected, approved to paused or disabled, paused back to approved or
//     to disabled. Rejected and disabled are final.
//   - A campaign starts once, with at least one recipient and the price per
//     message of that moment; one person is reached at most once, skipped
//     within the 7-day rest or, with {{1}}, without a first name.
//   - Messages go from 9h to 20h in the store's time zone.
//
// The package imports domain/shared, domain/ads and domain/leads. It has no
// clock.
package campaigns
