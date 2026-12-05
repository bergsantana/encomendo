# Mercado Pago support: research

Status: research for planning, not a decision and not a plan. Encomendo intends to add Mercado Pago support. Documentation was read on 2026-12-05 and **nothing was tested**. The Asaas side describes `origin/main` as of ADR 0048 and ADR 0049.

Rates, rules and documentation change. Check them again before building, and confirm real rates in a live account.

## Why

- Asaas support depends on subaccounts that Encomendo creates. Their rules may cause trouble later: [evaluation limits](https://docs.asaas.com/docs/criacao-de-subcontas) (up to 10 subaccounts, R$ 2.000,00 each, for 60 days, until homologation), no way found to link a store's existing account, and problems reusing an email or CPF/CNPJ (see `docs/edge-cases.md`, E1 to E3).
- With Mercado Pago, each store authorizes its own account. Encomendo creates none.

## Rules that apply before building

- A second payment provider, and letting each store pick one, **needs its own ADR** (ADR 0039, section 15).
- ADR 0048 says Asaas is the only way a client pays through Encomendo. The new ADR must amend it.

## Feature comparison

| What exists on Asaas | Mercado Pago | Notes |
| --- | --- | --- |
| Connect a store | Supported | [OAuth](https://www.mercadopago.com.br/developers/en/docs/security/oauth/creation) on the store's own account. Access token valid 180 days, renewable with a refresh token. The store can revoke it. The seller needs [KYC level 6](https://www.mercadopago.com.br/developers/en/docs/split-payments/split-1-1/prerequisites) |
| Taxa do Encomendo (the plan's rate), card | Supported | [`application_fee`](https://www.mercadopago.com.br/developers/en/docs/split-payments/split-1-1/integration-configuration/integrate-marketplace.md) on each payment. Mercado Pago's fee is deducted first |
| Taxa do Encomendo, Pix | **Unconfirmed** | Only a card example is documented |
| Pix QR code and "copia e cola" inside Encomendo | Supported | [Expiry from 30 minutes to 30 days](https://www.mercadopago.com.br/developers/en/docs/checkout-api-orders/payment-integration/websites/pix), 24 hours by default |
| Card up to 12x | Supported, inside our page | [Card Payment Brick](https://www.mercadopago.com.br/developers/en/docs/checkout-bricks/card-payment-brick/advanced-features/configure-installments). PCI scope not checked. 3DS is opt-in |
| "Juros do parcelamento: a loja paga / o cliente paga" | **Unconfirmed** | The seller can choose, but no per-payment or API control was found |
| Anticipation switch, "Taxa de antecipação", cost estimate | **Not available as built** | The seller picks the release time in their own account. No API was found |
| Full and partial refunds | Supported | [The marketplace fee is returned proportionally](https://www.mercadopago.com.br/developers/en/docs/split-payments/split-1-1/integration-configuration/integrate-marketplace.md). Encomendo can't refund in full if the seller lacks funds. 180-day window |
| Chargebacks | **Partly documented** | The seller's funds are withdrawn. Handling of the split was not found |
| Webhooks | Supported | [Configured once per application](https://www.mercadopago.com.br/developers/en/docs/checkout-api-orders/notifications), signed with `x-signature` |
| Store billing (ADR 0049) | **Partial** | [Subscriptions](https://www.mercadopago.com.br/developers/pt/docs/subscriptions/overview) are documented by card. Recurring Pix and boleto, and yearly plans in 12x, are not clearly documented |
| Minimum charge amount | Unknown | Matters for the R$ 5,00 rules of ADR 0046 and ADR 0048 |

**Split and API generation:** the split example uses the Payments API (`POST /v1/payments`), which the documentation labels "legacy". No split was found on the newer Orders API. It does not say split is deprecated. Settle this before choosing an API.

## Published rates

| | Mercado Pago | Asaas |
| --- | --- | --- |
| Pix | 0,99% | R$ 1,99 after 3 months (another Asaas page shows R$ 2,15) |
| Card, 1x | 4,98% instant, 4,48% in 14 days, 2,95% in 30 days | 2,99% + R$ 0,49, in 32 days |
| Installments | adds 2,53% (2x), 4,62% (3x), 9,96% (6x), 17,28% (12x) | 3,49% (2 to 6x) and 3,99% (7 to 12x) + R$ 0,49, paid out monthly |

Caveats: Mercado Pago's [rates page](https://www.mercadopago.com.br/ferramentas-para-vender/check-out) shows 2,95% for 30 days while its FAQ says 3,98% to 4,98%, and it does not say clearly who pays the installment column. Its help center could not be read.

## Receiving early

| | Asaas | Mercado Pago |
| --- | --- | --- |
| Pix | Instant | Instant |
| Card, early payout | [Up to 2 business days](https://www.asaas.com/antecipacao-de-recebiveis) after approval | [Instant](https://www.mercadopago.com.br/ferramentas-para-vender/check-out) ("na hora") |
| Card, otherwise | 32 days; installments monthly | 14 or 30 days |
| Who turns it on | The store; Encomendo can do it through the API | The store, in its own account |
| Conditions | Account approval, credit review and a limit; a selfie or a first bank transfer | None found |

Asaas does not promise the next business day.

### Estimated cost to the store on R$ 300,00, receiving early

The store pays the installment cost. The Taxa do Encomendo is left out.

| Card | Asaas | Mercado Pago |
| --- | --- | --- |
| 1x | R$ 13,09 (4,4%) | R$ 14,94 (5,0%) |
| 3x | R$ 21,11 (7,0%) | R$ 28,80 (9,6%) |
| 6x | R$ 28,98 (9,7%) | R$ 44,82 (14,9%) |
| 12x | R$ 46,03 (15,3%) | R$ 66,78 (22,3%) |

Assumptions, none confirmed:

- Asaas: anticipation at 1,25% a month (1x) and 1,70% (installments), pro rata by day for each installment, 32 days apart, less 2 days. At 2,49% a month, the installment fallback of ADR 0048, 12x would be about R$ 62.
- Mercado Pago: 4,98% plus the installment percentage, all paid by the seller and released at once.

## Test in the sandbox first

Needs a Mercado Pago developer application and test users (seller, buyer and the marketplace, all from Brazil).

1. Connect a test seller by OAuth, then renew and revoke the token.
2. Pix payment with `application_fee`: is the split applied?
3. Card in 12x with the store paying, then with the client paying: who controls it, and what do the client and the seller see?
4. Partial and full refund: is the fee returned in proportion? What happens when the seller has no balance?
5. Payment details afterwards: are the fees and the release date returned?
6. Webhooks: are all sellers' events delivered to one endpoint, and does `x-signature` verify?
7. Whether any call can read the installment options and rates before charging.

## Questions for Mercado Pago

1. Does `application_fee` work with Pix?
2. Is split supported on the Orders API? Is the Payments API being retired for split?
3. Can the platform set, per payment, who pays the installment interest?
4. Can the platform read or set a seller's release time through the API?
5. Is business approval needed for a SaaS marketplace, and is there any volume limit for new ones?
6. How is a chargeback split between the seller and the marketplace?
7. Can a CPF or MEI seller receive split payments?

## Questions for Encomendo to decide

1. **Add or replace:** may a store choose Asaas or Mercado Pago, or does Mercado Pago replace Asaas? Can one store use both?
2. **Anticipation on Mercado Pago:** hide the settings and tell the owner to set the release time in Mercado Pago?
3. **Installment interest:** if it can't be set per payment, is a store-level setting made in Mercado Pago acceptable?
4. **Store billing:** keep it on Asaas? Recommended: it runs on Encomendo's own account and involves no subaccounts.
5. **Switching provider:** what happens to open charges, old payments and refunds? ADR 0047's unlink rules are the starting point.

## Expected work

A first reading of the code, not an estimate:

- `app/charge` talks to Asaas through the `Provider` port, but the port carries Asaas ideas: creating an account, one secret key per account, a customer per payer, installments as separate payments and an anticipation switch. It will need reshaping.
- Schema: `payment_accounts.provider` is limited to `'asaas'` (migration 0029), with one account per store. OAuth tokens need sealed storage, expiry and renewal.
- A new `adapter/mercadopago`, hand-written (rule 1), and a fake server for development and e2e, like `fakeasaas`.
- Worker: token renewal, and the polling and webhook handling for the new provider.
- Web admin: "Conectar o Mercado Pago" and the settings that differ. Web store: card fields on our page.
- New terms for stores, design document wording, glossary rows, OpenAPI.
- Reviews: tenancy and security (new webhook, tokens, store page responses).

Check whether `ASAAS_ENABLED` is already on in production. While it is off, there are no live store accounts to migrate.

## Next steps

1. Create the developer application and test users.
2. Run the sandbox tests above and record the results here.
3. Send the questions to Mercado Pago, and ask Asaas what lifts its subaccount limits.
4. Answer Encomendo's questions, then write the ADR and the milestone plan.
