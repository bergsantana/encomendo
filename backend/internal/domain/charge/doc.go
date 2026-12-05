// Package charge is online payment through the store's own account with the
// payment provider, Asaas (ADR 0039): the store's account ("Conta de
// recebimento"), the Cobranças the client pays on Encomendo's pages, each
// Pix code or card try made for one, and the money rules around them.
//
// The rules it enforces:
//
//   - An Account holds the provider's account and wallet ids, its state as
//     the provider reports it, the installment cost setting, automatic
//     anticipation and who pays it, and who accepted which version of the
//     terms. It never holds key material: the account's API key lives
//     encrypted in the adapter (ADR 0039 section 11). Only an approved
//     account charges.
//   - A Charge (a Cobrança) asks for one amount of one order, the sinal or
//     the saldo, at least MinOnlineCents. A staff charge is open for three
//     days (the user's answer 18). Each Attempt is one provider payment
//     made for it, by Pix or by card in 1 to 12 installments; paying one
//     cancels the others, so at most one is paid. A payment that no longer
//     fits what the order still owes is never lost: the charge becomes "A
//     devolver" until the owner refunds it (section 6).
//   - Charge and attempt states move only along the tables in states.go.
//   - Money is integer cents. The Taxa do Encomendo is the store's rate
//     (FeeRate, 1% by default; ADR 0048 choice E) of what the client pays,
//     card cost included, rounded half up (Fee); each attempt keeps its
//     rate, and a refund returns its fee in proportion (FeeRefund, ADR
//     0039 section 14). When the client pays the card cost, it is grossed
//     up so the store keeps what it would keep on the same amount paid at
//     once (CardCost, ADR 0039 section 3); when the client also pays
//     anticipation, its estimated share joins the same surcharge (ADR 0048
//     section 5). A card is "sem juros" only when the store pays both.
//   - Anticipation rates come from the provider, else from the server's
//     table, and a rate above 4% ao mês is suspect (ResolveAnticipation);
//     each card attempt made while anticipation is on keeps its estimated
//     cost for the owner (AnticipationEstimate, ADR 0048 choices F and G).
//
// The package imports only shared and order (for PaymentKind). Who may call
// what (payment:account, order:write, order:override) is checked in the app
// layer; the domain records who did it.
package charge
