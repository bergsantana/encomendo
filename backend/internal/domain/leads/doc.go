// Package leads is the list of "Interessados" (ADR 0043, phase 3): people
// who filled in one of the store's Meta lead forms, or whom staff added by
// hand. It owns the Lead, its Status and its history of Entries.
//
// The rules it enforces:
//
//   - One Interessado per WhatsApp number in a store, among those whose
//     data were not erased. A new form from the same number joins the same
//     Lead's history (JoinForm): it sets the name, and the e-mail when one
//     was given, to what the person typed, and only a "Perdido" goes back
//     to "Novo".
//   - A lead is not a customer. A customer needs a CPF or CNPJ (ADR 0042);
//     a lead becomes one only through "Criar pedido" (Convert).
//   - The phone is digits with the country code (NormalizePhone), the shape
//     shared.ValidWhatsAppPhone accepts, so every lead works in a wa.me link.
//     It is the lead's identity and never changes.
//   - Staff moves (Move): "Novo" to "Em conversa", "Virou pedido" or
//     "Perdido"; "Em conversa" to "Virou pedido" or "Perdido"; "Perdido" to
//     "Em conversa". Staff never choose "Novo". "Virou pedido" is final.
//   - Erasure (Anonymize) removes the name, the phone, the e-mail, the
//     forms' answers and opt-in and the notes' text; the status, the dates,
//     the source ad and the order link stay, for counting. Nothing changes an
//     erased lead again. The daily job erases a lead RetentionMonths after
//     its last activity unless it is "Virou pedido" (DueForErasure).
//   - The history is append-only: each change adds an Entry, and an Entry is
//     never changed except by the erasure.
//
// The package imports only domain/shared. A lead is staff data and never
// reaches the store page, tracking or Minhas encomendas (rule 7).
package leads
