# Edge cases to review

Open cases found while planning or discussing features. Nothing here is decided or scheduled. When a case is resolved, record the decision in an ADR and remove it from this list.

Facts from provider documentation were read on 2026-12-05 and have not been tested unless the entry says so. Provider rules and prices change, so check them again before acting.

## Asaas: accounts

### E1. Closing a subaccount created by mistake

- **Case:** the owner opens the "Conta de recebimento" with a wrong CPF/CNPJ or email and wants to start over.
- **Today:** "Desvincular conta do Asaas" ([ADR 0047](adr/0047-unlink-asaas-account.md)) only forgets the key. The account stays at Asaas.
- **Known:** the parent account can close a non-BaaS subaccount with `DELETE /v3/accounts/{id}` ([guide](https://docs.asaas.com/docs/encerramento-de-subcontas-n%C3%A3o-baas), [reference](https://docs.asaas.com/reference/encerrar-subconta-nao-baas)). It must belong to the parent, be less than 48 hours old, never have been logged into and not be closed already. It is irreversible. No creation fee is charged.
- **Setup it needs:** the parent's IP whitelist (server and any development IP), and "Habilitar encerramento" under Integrações › Segurança, confirmed with a token. The [whitelist](https://docs.asaas.com/docs/whitelist-de-ips) answers 403 to API calls from any other address, and subaccounts inherit it, so every address Encomendo calls from (API and worker) must be listed before it is turned on.
- **Unknown:** rules about balance or pending charges; whether the API tells us if the owner has logged in; any way to close after 48 hours or after a login.
- **Possible change:** "Encerrar a conta no Asaas" for a new, unused account. Needs an ADR amending 0047.

### E2. Creating a new subaccount with the same email or CPF/CNPJ

- **After closing within 48 hours (E1):** the documentation says a new subaccount can later be created with the same or similar data. It states no waiting time. Not tested.
- **After the owner closes the account at Asaas themselves:** unknown.
- **After only unlinking:** the account still exists, so expect a refusal. The API answers `422 document_has_account` for a CPF/CNPJ already in use (ADR 0047, choice I; the match on Asaas's text is an assumption). A different `loginEmail` would not solve a repeated document.
- **To verify:** in the sandbox, create, close and create again with the same email and CNPJ.
- **To ask Asaas:** "Quando o titular encerra a própria conta, o e-mail e o CPF/CNPJ podem ser usados em uma nova subconta? Há prazo de espera?"

### E3. A store that already has its own Asaas account

- **Case:** the owner wants to receive on an existing account.
- **Today:** not supported. Encomendo only creates new subaccounts.
- **Known:** no OAuth or "connect account" flow and no way to adopt an account as a subaccount were found in the documentation read. The alternative is the owner pasting an API key, which can have limited permissions. Asaas tells users not to send their key to third parties.
- **Possible blocker:** a split to a wallet outside the parent's arrangement needs an allow-list ([split guide](https://docs.asaas.com/docs/split-de-pagamentos)). How to join it was not found. Without the split there is no automatic Taxa do Encomendo.
- **To ask Asaas:**
  1. "Podemos integrar contas próprias de clientes usando uma chave de API gerada por eles? Há restrição nos termos de uso?"
  2. "Essas contas podem fazer split para a nossa carteira, fora do nosso arranjo? Como se inclui a carteira na lista autorizada, e quem faz isso?"
  3. "Existe OAuth ou programa de parceiros, ou é possível vincular uma conta existente como subconta?"

## Asaas: costs and checkout

### E4. Taxa do Encomendo against a small net with anticipation

- **Context:** ADR 0048 settled who pays anticipation ("Taxa de antecipação: a loja paga / o cliente paga") and shows the owner its estimated cost.
- **Still to check:** the Taxa do Encomendo is a fixed split that must fit the value left after the card and anticipation fees, or Asaas blocks the split. Confirm in the sandbox with a small card payment in 12x and anticipation on.

### E5. Published rates disagree

- **Pix:** Asaas's blog shows R$ 0,99 for three months, then R$ 1,99. Its Pix page, read on 2026-12-05, shows R$ 1,08, then R$ 2,15.
- **Anticipation:** "from 1,25% a month" (1,70% in installments in other sources); automatic anticipation is published at 1,15%, without saying whether that includes installments.
- **Fallback in the code:** ADR 0048 estimates anticipation at 2,00% (1x) and 2,49% (installments) a month when Asaas reports none, above the published rates.
- **To do:** check the contract rates in the account's Taxas menu, and review the `ASAAS_CARD_RATES` fallback.

### E6. Card payment leaves Encomendo

- **Case:** Pix is paid inside Encomendo, but a card goes to Asaas's invoice page, because Asaas offers no client-side card tokenization (ADR 0039).
- **Possible change:** a provider with secure card fields (Mercado Pago, PagBank, Stripe, Pagar.me, Iugu). Each has limits for the current subaccount and split model; Iugu was not researched. A second or different provider needs a new ADR. Mercado Pago is being studied in [plans/mercado-pago-research.md](plans/mercado-pago-research.md).
