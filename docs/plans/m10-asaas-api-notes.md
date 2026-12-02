# Asaas API v3 reference for the Encomendo Go client (research, 2026-12-02)

Method: every endpoint page on docs.asaas.com serves its raw markdown at `<url>.md` and embeds the OpenAPI 3.0.1 definition.
Request and response field lists below are read from that OpenAPI (page `updatedAt` 2026-09-08 .. 2026-12-01). Guides are cited by URL.
Legend: **[schema]** = field list taken from the official OpenAPI. **[doc]** = copied from a docs example. **[reconstructed]** = JSON I assembled from schema example values (docs give no full example). **[UNCONFIRMED]** = not found in the docs.

Global facts for Go parsing:
- Money is a JSON **number with decimals** (`129.9`, `124.9`), not cents. Convert with rounding to cents, never float math. Send values with at most 2 decimals.
- Dates: `date` = `"2017-06-10"`; `date-time` = `"2024-06-12 16:45:03"` (space, no timezone, NOT RFC 3339). Use custom time parsing.
- Payment ids were `pay_080225913252`; from 2026-11-23..27 (production rollout) new ids look like `pay_1_a1B2c3D4e5F6g7` (underscore segment). Treat ids as opaque strings; store as text, no regexp on them. Source: https://docs.asaas.com/changelog/alteração-no-formato-dos-identificadores-de-cobranças
- Webhook event ids contain `&` (`evt_00000000000000000000000000000000&368604920`). Opaque.
- Production base `https://api.asaas.com/v3`, sandbox `https://api-sandbox.asaas.com/v3` (https://docs.asaas.com/docs/autenticação-1). Old `asaas.com/api` domain is retired (https://docs.asaas.com/changelog/ação-necessária-atualização-domínio-api-asaas-️).
- Lists: `{"object":"list","hasMore":false,"totalCount":2,"limit":10,"offset":0,"data":[...]}`; query `offset`, `limit` (max 100). https://docs.asaas.com/reference/listar-cobrancas

---------------------------------------------------------------------------------------------------

## 1. Authentication, User-Agent, rate limits, errors

Source: https://docs.asaas.com/docs/autenticação-1 , https://docs.asaas.com/reference/rate-e-quota-limit , https://docs.asaas.com/reference/codigos-http-das-respostas

- Header `access_token: <api key>` on every call. Keys: production `$aact_prod_...`, sandbox `$aact_hmlg_...`. Keys of one environment give 401 on the other.
- `Content-Type: application/json` on calls with a body. **GET requests must have no body** (a body gives 403).
- `User-Agent: <your app name>` is **mandatory for root accounts created on/after 2024-06-13**. Send e.g. `encomendo/1.0`.
- TLS 1.2 or 1.3.
- Key lifecycle (https://docs.asaas.com/docs/chaves-de-api): a key unused for 3 months is **disabled** (401 afterwards), expired permanently at 6 months; applies to parent and subaccounts; warnings by email and webhook (`ACCESS_TOKEN_EXPIRING_SOON` etc.). Relevant for rarely-used subaccount keys of dormant stores. A parent can have up to 10 keys.
- Limits: quota **25,000 requests / account / 12 h** (window starts at first request); **50 concurrent GET**; per-endpoint rate limits with headers `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset` (seconds). Exceeded -> `429`. `Retry-After` is NOT sent on 429, only on a temporary `403` block. 429 bodies: "Limite de requisições concorrentes atingido: N" / "Cota de requisições das últimas N horas excedida." / "Seu acesso foi temporariamente bloqueado..." (text varies; match loosely). Do not retry 429 immediately. Per-endpoint numeric limits are NOT published [UNCONFIRMED].
- Whether a subaccount's calls count against the subaccount's own quota or the parent's: "por conta" in the docs, so presumably per account [UNCONFIRMED].
- HTTP codes: 200, 204, 400 (validation), 401, 403 (authorisation/WAF/IP not whitelisted/GET with body), 404 (also when the id belongs to another account), 429, 500.
- Error body (all 4xx), **[doc]**:
```json
{"errors":[{"code":"invalid_value","description":"O campo value deve ser informado"},
           {"code":"invalid_dueDate","description":"A data de vencimento não pode ser inferior à hoje"}]}
```
  Seen codes: `invalid_customer`, `invalid_access_token`, `access_token_not_found`, `invalid_access_token_format`, `invalid_environment` (401), `invalid_object`, `invalid_action` (e.g. split not enabled), `invalid_value`, `invalid_dueDate`. Always parse `errors[]` (can hold several). Declined card on create-with-card returns 400 with a generic message and the payment is not persisted.
- Webhook calls from Asaas carry `User-Agent: Asaas_Prod/3.0` (sandbox `Asaas_Sandbox/3.0`) (search result summary of https://docs.asaas.com/docs/erro-403-forbidden; not verified on the page) and header `asaas-access-token` (see 4). Official IPs: https://docs.asaas.com/docs/ips-oficiais-do-asaas
- Webhook sending needs the endpoint to answer within the timeout; Asaas also has an optional parent IP whitelist for API calls (https://docs.asaas.com/docs/whitelist-de-ips) which affects calls made with the parent key (403 "Acesso negado. Code: ...").

---------------------------------------------------------------------------------------------------

## 2. Create subaccount: `POST /v3/accounts` (parent key)

Source: https://docs.asaas.com/reference/criar-subconta , guide https://docs.asaas.com/docs/criacao-de-subcontas

Rules (page text): parent must be **CNPJ** (a CPF account cannot create subaccounts). `apiKey` and `walletId` come in the creation response; **the apiKey is shown once and cannot be recovered**. `postalCode` must be a valid CEP or 400 (Asaas resolves the city from it). **Webhooks can be registered in the same call** via `webhooks[]`. Non-BaaS subaccount: Asaas emails the owner an activation link; owner sets a password and uploads documents in the Asaas web UI.

Request fields [schema]:

| field | type | req | notes |
|---|---|---|---|
| name | string | yes | |
| email | string | yes | |
| loginEmail | string | no | defaults to email |
| cpfCnpj | string | yes | CPF or CNPJ of the owner |
| birthDate | date | no | only natural person |
| companyType | enum `MEI` `LIMITED` `INDIVIDUAL` `ASSOCIATION` | no | only legal person |
| phone | string | no | |
| mobilePhone | string | **yes** | |
| incomeValue | number | **yes** | monthly revenue/income |
| address, addressNumber, province, postalCode | string | **yes** | |
| complement | string | no | |
| site | string (URL) | no | "URL of the subaccount website"; this feeds the business-data domain used by `callback.successUrl` (see 14) [link inferred, UNCONFIRMED] |
| taxRegime | enum `MEI` `NATIONAL_SIMPLE` `NORMAL_REGIME` `UNKNOWN` | no | legal person only |
| webhooks | array | no | items below |
| accessTokenConfig | object `{name, expirationDate(date-time), permissions[{name,scope}]}` | no | omit `permissions` = key with all assignable permissions; empty list = error. scope `READ`/`READ_WRITE`. Permission names include PAYMENT, CUSTOMER, INSTALLMENT, PAYMENT_LINK, CHECKOUT, ACCOUNT_INFO, ACCOUNT_DOCUMENT, PAYMENT_REFUND, PIX_QR_CODE, WEBHOOK, ANTICIPATION, ANTICIPATION_CONFIG, ... |

`webhooks[]` item [schema]: required `name`, `url`, `email`, `interrupted`(bool), `enabled`(bool), `events[]`, `sendType`; optional `authToken`, `apiVersion`(int, 3).

Example request **[reconstructed from doc guide example + schema]**:
```json
{
  "name": "Moto Peças do Zé",
  "email": "ze@motopecas.com.br",
  "cpfCnpj": "66625514000140",
  "companyType": "MEI",
  "taxRegime": "MEI",
  "mobilePhone": "11993367861",
  "incomeValue": 25000,
  "address": "Av. Rolf Wiest",
  "addressNumber": "277",
  "complement": "Sala 502",
  "province": "Bom Retiro",
  "postalCode": "89223005",
  "site": "https://motopecas.encomendo.com.br",
  "webhooks": [{
    "name": "Encomendo",
    "url": "https://api.encomendo.com.br/webhooks/asaas",
    "email": "ops@encomendo.com.br",
    "enabled": true,
    "interrupted": false,
    "apiVersion": 3,
    "sendType": "SEQUENTIALLY",
    "authToken": "<32-255 char secret>",
    "events": ["PAYMENT_CONFIRMED","PAYMENT_RECEIVED","ACCOUNT_STATUS_GENERAL_APPROVAL_APPROVED"]
  }]
}
```

Response 200 [schema; JSON reconstructed from schema example values]. **Note the key location**: the current schema nests the key at `accessToken.apiKey`; the guide text still says `apiKey`. Parse both (`accessToken.apiKey`, fallback root `apiKey`).
```json
{
  "object": "account",
  "id": "4f468235-cec3-482f-b3d0-348af4c7194",
  "name": "Moto Peças do Zé",
  "email": "ze@motopecas.com.br",
  "loginEmail": "ze@motopecas.com.br",
  "phone": null, "mobilePhone": "11993367861",
  "address": "Av. Rolf Wiest", "addressNumber": "277", "complement": "Sala 502",
  "province": "Bom Retiro", "postalCode": "89223-005",
  "cpfCnpj": "66625514000140", "birthDate": null,
  "personType": "JURIDICA", "companyType": "MEI",
  "city": 15478, "state": "SC", "country": "Brasil", "tradingName": null,
  "site": "https://motopecas.encomendo.com.br",
  "walletId": "c0c1688f-636b-42c0-b6ee-7339182276b7",
  "accountNumber": {"agency": "0001", "account": "3514", "accountDigit": "3"},
  "commercialInfoExpiration": {"isExpired": false, "scheduledDate": "2025-05-05 00:00:00"},
  "taxRegime": "MEI",
  "accessToken": {
    "id": "b6bff0c5-38c6-496a-a3a8-105b31d5bcfe", "name": "My API Access Token", "enabled": true,
    "disabledReason": null, "expirationDate": "2026-12-31 12:30:50", "dateCreated": "2026-01-01 08:00:00",
    "projectedExpirationDateByLackOfUse": "2026-06-01", "apiKey": "$aact_hmlg_xxxxx"
  }
}
```
`accountNumber` is an **object** `{agency, account, accountDigit}`, not a string.

Errors: 400 / 401 with the standard `errors[]`.

Limits and gotchas:
- **Evaluation period** (https://docs.asaas.com/docs/faq-periodo-de-avaliacao, https://docs.asaas.com/docs/criacao-de-subcontas): starts at the first subaccount created in production; **max 10 subaccounts, R$ 2.000,00 of charges per subaccount (individual limit; deleted-before-paid charges give the limit back, refunded ones do not), max 60 days**. At a limit: no new subaccounts, the subaccount cannot create charges, subscriptions are cancelled, payment links disabled; **a split/Pix/transfer to a blocked subaccount is rejected**; already-issued charges can still be paid. Lifted by completing Asaas regulatory homologation (can be requested any time). Sandbox has it on by default but it can be switched off in the sandbox account settings (https://docs.asaas.com/docs/como-configurar-sua-conta-no-sandbox). In every customer-facing touchpoint Asaas requires its brand/links/liability texts (a "Playbook de adequação" is sent by Asaas support).
- Sandbox: max 20 subaccounts/day; subaccount emails go to the root account email.
- Closing a non-BaaS subaccount within 48 h creates no creation fee; fees apply otherwise ("Configurações de Conta > Taxas").
- The apiKey of subaccounts remains readable at creation; later key management (list/create/rotate via `/v3/accounts/{id}/accessTokens`) only works for BaaS operations or same-CNPJ-prefix branch subaccounts after the evaluation period, needs web-UI enabling (2 h window) and parent IP whitelist (https://docs.asaas.com/docs/gerenciamento-de-chaves-de-api-de-subcontas). So **store the creation apiKey encrypted; losing it may be unrecoverable**.
- Whether Encomendo, as non-BaaS, can do this at all depends on the contract with Asaas [UNCONFIRMED for Encomendo's case; ask Asaas account manager: BaaS vs non-BaaS decides the documents flow (item 3) and key management].

Related: `GET /v3/accounts` (list), `GET /v3/accounts/{id}`, https://docs.asaas.com/reference/listar-subcontas.

---------------------------------------------------------------------------------------------------

## 3. Subaccount onboarding / approval

Sources: https://docs.asaas.com/docs/detalhamento-do-fluxo-de-aprovação-de-subcontas , https://docs.asaas.com/docs/onboarding-e-envio-de-documentos-via-link , https://docs.asaas.com/reference/consultar-situacao-cadastral-da-conta , https://docs.asaas.com/reference/verificar-documentos-pendentes , https://docs.asaas.com/docs/webhook-para-verificar-situacao-da-conta

Two flows:
- **Non-BaaS**: owner gets an activation email, sets a password, uploads documents inside the Asaas web UI. Nothing to build in our product beyond waiting/telling the store owner "check your email". No `onboardingUrl` flow.
- **BaaS**: our app drives it: wait **15 s** after account creation, then `GET /v3/myAccount/documents` with the **subaccount key**; documents carrying `onboardingUrl` must be sent by that link (never by API); others via `POST /v3/myAccount/documents/{groupId}` (multipart; one file per group, new file replaces). BaaS must be arranged with the Asaas account manager beforehand; in sandbox ask support to enable it.

### `GET /v3/myAccount/status` (subaccount key) [schema; JSON from doc guide]
```json
{"id":"afb621a5-9030-4b4d-88e8-5b80306d13350","commercialInfo":"AWAITING_APPROVAL","bankAccountInfo":"APPROVED","documentation":"APPROVED","general":"APPROVED"}
```
All four fields: enum `PENDING` | `APPROVED` | `REJECTED` | `AWAITING_APPROVAL`. Meaning: commercialInfo PENDING = not fully filled, AWAITING_APPROVAL = manual review; bankAccountInfo PENDING = bank data not sent; documentation PENDING = not sent, AWAITING_APPROVAL = sent but auto-approval failed, manual review; general PENDING = commercial/documentation still pending, in review or rejected; AWAITING_APPROVAL = other steps OK, manual review of general; **fully approved when `general == "APPROVED"`**. For annually-confirmed subaccounts `general` stays APPROVED even when commercial data expired (separate `commercialInfoExpiration` on the account, events below).
- Review takes up to 48 h (docs). Selfie "prova de vida": account is initially enabled to create charges and transfer; ~90 % approved within 5 min (BaaS link flow).
- **Can a not-yet-approved subaccount create charges?** The onboarding guide says the account is initially enabled to create charges/transfers pending liveness; a split to a wallet whose bank account is not approved is cancelled with `cancellationReason` `BANK_ACCOUNT_PENDING|BANK_ACCOUNT_AWAITING_AUTHORIZATION|BANK_ACCOUNT_REJECTED|CUSTOMER_DOCUMENTS_PENDING|CUSTOMER_DOCUMENTS_REJECTED` (from the payment `split[].cancellationReason` enum). That concerns the *receiver* of a split (here Encomendo's own parent wallet, already approved). Whether the subaccount can receive/settle Pix before `general == APPROVED` [UNCONFIRMED].

### `GET /v3/myAccount/documents` (subaccount key) [schema]
```json
{
  "rejectReasons": null,
  "data": [{
    "id": "172ed152-4fa4-43ad-9b69-39c323e9526c",
    "status": "NOT_SENT",
    "type": "IDENTIFICATION_SELFIE",
    "title": "Selfie",
    "description": "...",
    "responsible": {"name": "John Doe", "type": ["ASAAS_ACCOUNT_OWNER"]},
    "onboardingUrl": "https://example.com/cadastro.io/11111111111111111111111111111111",
    "onboardingUrlExpirationDate": "2025-03-04 00:00:00",
    "documents": [{"id": "8d257732-2220-11ec-b695-b6af4a64184d", "status": "PENDING"}]
  }]
}
```
group `status`: `NOT_SENT|PENDING|APPROVED|REJECTED|IGNORED`; `type` enum: `ALLOW_BANK_ACCOUNT_DEPOSIT_STATEMENT, CUSTOM, EMANCIPATION_OF_MINORS, ENTREPRENEUR_REQUIREMENT, IDENTIFICATION_SELFIE, IDENTIFICATION, INVOICE, MEI_CERTIFICATE, MINUTES_OF_CONSTITUTION, MINUTES_OF_ELECTION, POWER_OF_ATTORNEY, SOCIAL_CONTRACT`. `onboardingUrl` expires (`onboardingUrlExpirationDate`); a rejected doc generates a new link. (JSON above reconstructed from schema example values.)
Other: `POST /v3/myAccount/commercialInfo` to correct commercial data (all fields again; `incomeValue` required) https://docs.asaas.com/reference/atualizar-dados-comerciais (not fetched in detail).

### Webhook events for account status [doc]
`ACCOUNT_STATUS_BANK_ACCOUNT_INFO_{APPROVED|AWAITING_APPROVAL|PENDING|REJECTED}`, `ACCOUNT_STATUS_COMMERCIAL_INFO_{APPROVED|AWAITING_APPROVAL|PENDING|REJECTED|EXPIRING_SOON|EXPIRED}`, `ACCOUNT_STATUS_DOCUMENT_{APPROVED|AWAITING_APPROVAL|PENDING|REJECTED}`, `ACCOUNT_STATUS_GENERAL_APPROVAL_{APPROVED|AWAITING_APPROVAL|PENDING|REJECTED}`. Payload (doc):
```json
{"id":"evt_00000000000000000000000000000000&368604920","event":"ACCOUNT_STATUS_COMMERCIAL_INFO_APPROVED","dateCreated":"2024-06-12 16:45:03",
 "account":{"id":"47ed0d25-f9fb-4b35-b23a-d8895caf92b7","ownerId":null},
 "accountStatus":{"id":"175027c1-029c-41e5-8b9a-e289b9788c33","commercialInfo":"APPROVED","bankAccountInfo":"APPROVED","documentation":"APPROVED","general":"APPROVED"}}
```
`account.id` identifies the (sub)account (match against the `id` returned by `POST /v3/accounts`), unlike `accountStatus.id`. The subaccount webhook must be registered on the subaccount (item 2 `webhooks[]` or item 4 with the subaccount key).
Sandbox only: `POST /v3/sandbox/myAccount/approve` (subaccount key, body `{}`) returns the status object with all APPROVED (https://docs.asaas.com/reference/aprovar-conta). Sandbox token `000000` replaces SMS/email codes (https://docs.asaas.com/changelog/token-000000-para-validações-da-conta-no-sandbox).

---------------------------------------------------------------------------------------------------

## 4. Webhooks

Sources: https://docs.asaas.com/reference/criar-novo-webhook , https://docs.asaas.com/docs/criar-novo-webhook-pela-api , https://docs.asaas.com/docs/receba-eventos-do-asaas-no-seu-endpoint-de-webhook , https://docs.asaas.com/docs/webhook-para-cobrancas , https://docs.asaas.com/docs/fila-pausada , https://docs.asaas.com/docs/penalização-de-filas , https://docs.asaas.com/docs/tipos-de-envio , https://docs.asaas.com/docs/como-implementar-idempotencia-em-webhooks

### `POST /v3/webhooks` (use the key of the account that owns the events: subaccount key for a subaccount) [schema]
Max **10 webhooks per account**. Required: `name`, `url`, `email`, `interrupted`, `enabled`, `events`, `sendType`. Optional: `authToken`, `apiVersion` (3).
- `authToken`: you choose it; **32-255 chars, no whitespace, no simple sequences, must not be an Asaas API key**. If omitted Asaas generates one and returns it only in the creation response. Later GETs never return it (`hasAuthToken: true` only).
- `sendType`: `SEQUENTIALLY` (order preserved; one slow/failed event delays the following ones) or `NON_SEQUENTIALLY` (parallel, no order guarantee). Both are **at-least-once**.
Request (doc example):
```json
{"name":"Webhook de pagamentos","url":"https://www.suaaplicacao.com.br/webhooks/asaas","email":"integracoes@exemplo.com",
 "enabled":true,"interrupted":false,"apiVersion":3,"authToken":"token-seguro-com-mais-de-32-caracteres",
 "sendType":"SEQUENTIALLY","events":["PAYMENT_RECEIVED","PAYMENT_OVERDUE"]}
```
Response 200 [schema, reconstructed]:
```json
{"id":"bbf67496-1379-4b6d-a348-fd5fa229f1c","name":"Webhook de pagamentos","url":"https://www.suaaplicacao.com.br/webhooks/asaas",
 "email":"integracoes@exemplo.com","enabled":true,"interrupted":false,"apiVersion":3,"hasAuthToken":true,
 "sendType":"SEQUENTIALLY","penalizedRequestsCount":0,"events":["PAYMENT_RECEIVED","PAYMENT_OVERDUE"]}
```
Other: `GET /v3/webhooks`, `GET /v3/webhooks/{id}`, `PUT /v3/webhooks/{id}` (set `interrupted:false` to resume a paused queue, see https://docs.asaas.com/docs/como-reativar-fila-interrompida), `DELETE /v3/webhooks/{id}`, and "Remover penalização de webhook" (https://docs.asaas.com/reference/remover-penalizacao-webhook).

### What Asaas POSTs to us
- Header `asaas-access-token: <authToken>` (compare constant-time). Different from `access_token`.
- Body for payments [doc, trimmed]:
```json
{
  "id": "evt_00000000000000000000000000000000&368604920",
  "event": "PAYMENT_RECEIVED",
  "dateCreated": "2024-06-12 16:45:03",
  "account": {"id": "47ed0d25-f9fb-4b35-b23a-d8895caf92b7", "ownerId": null},
  "payment": {
    "object": "payment", "id": "pay_080225913252", "dateCreated": "2021-01-01",
    "customer": "cus_G7Dvo4iphUNk", "subscription": "sub_VXJBYgP2u0eO",
    "installment": "2765d086-c7c5-5cca-898a-4262d212587c", "paymentLink": "123517639363",
    "dueDate": "2021-01-01", "originalDueDate": "2021-01-01",
    "value": 100, "netValue": 94.51, "originalValue": null, "interestValue": null, "nossoNumero": null,
    "description": "Pedido 056984", "externalReference": "056984",
    "billingType": "CREDIT_CARD", "status": "RECEIVED", "pixTransaction": null,
    "confirmedDate": "2021-01-01", "paymentDate": "2021-01-01", "clientPaymentDate": "2021-01-01",
    "installmentNumber": null, "creditDate": "2021-02-01", "custody": null, "estimatedCreditDate": "2021-02-01",
    "invoiceUrl": "https://www.asaas.com/i/080225913252", "bankSlipUrl": null,
    "transactionReceiptUrl": "https://www.asaas.com/comprovantes/4937311816045162", "invoiceNumber": "00005101",
    "deleted": false, "anticipated": false, "anticipable": false,
    "lastInvoiceViewedDate": "2021-01-01 12:54:56", "lastBankSlipViewedDate": null, "postalService": false,
    "creditCard": {"creditCardNumber": "8829", "creditCardBrand": "MASTERCARD", "creditCardToken": "a75a1d98-..."},
    "discount": {"value": 0.00, "dueDateLimitDays": 0, "limitedDate": null, "type": "FIXED"},
    "fine": {"value": 0.00, "type": "FIXED"}, "interest": {"value": 0.00, "type": "PERCENTAGE"},
    "split": [
      {"id": "c788f2e1-0a5b-41b9-b0be-ff3641fb0cbe", "walletId": "48548710-9baa-4ec1-a11f-9010193527c6", "fixedValue": 20, "status": "PENDING", "refusalReason": null, "externalReference": null, "description": null}
    ],
    "chargeback": {"status": "REQUESTED", "reason": "PROCESS_ERROR"},
    "refunds": null
  }
}
```
  Optional/variable: `subscription`, `installment`, `paymentLink`, `originalValue`, `split` (only when a split exists), `additionalInfo` (e.g. `{"splitId": "..."}` on `PAYMENT_SPLIT_DONE`; `{"denialReason": "..."}` on `PAYMENT_REFUND_DENIED`). Asaas warns new fields are added over time: **ignore unknown fields** (no `DisallowUnknownFields`). The doc says full types/enums = the 200 response of `GET /v3/payments/{id}`. Delivery is one JSON object per request (no batching).
- Checkout events carry `checkout{}` instead of `payment{}` (https://docs.asaas.com/docs/eventos-para-checkout); account events carry `accountStatus{}`.

### Payment event names (exact, from the create-webhook enum and https://docs.asaas.com/docs/webhook-para-cobrancas)
Lifecycle: `PAYMENT_CREATED`, `PAYMENT_UPDATED`, `PAYMENT_CONFIRMED` (paid, balance not yet available), `PAYMENT_RECEIVED` (money available), `PAYMENT_OVERDUE`, `PAYMENT_DELETED`, `PAYMENT_RESTORED`, `PAYMENT_ANTICIPATED`, `PAYMENT_AUTHORIZED` (card pre-authorised), `PAYMENT_CREDIT_CARD_CAPTURE_REFUSED`, `PAYMENT_AWAITING_RISK_ANALYSIS`, `PAYMENT_APPROVED_BY_RISK_ANALYSIS`, `PAYMENT_REPROVED_BY_RISK_ANALYSIS`, `PAYMENT_CREDIT_CARD_INVALID` (in the enum; not described in the guide).
Refund/chargeback: `PAYMENT_REFUNDED`, `PAYMENT_PARTIALLY_REFUNDED`, `PAYMENT_REFUND_IN_PROGRESS`, `PAYMENT_REFUND_DENIED`, `PAYMENT_RECEIVED_IN_CASH_UNDONE`, `PAYMENT_CHARGEBACK_REQUESTED`, `PAYMENT_CHARGEBACK_DISPUTE`, `PAYMENT_AWAITING_CHARGEBACK_REVERSAL`.
Boleto/other: `PAYMENT_DUNNING_REQUESTED`, `PAYMENT_DUNNING_RECEIVED`, `PAYMENT_BANK_SLIP_CANCELLED`, `PAYMENT_BANK_SLIP_VIEWED`, `PAYMENT_CHECKOUT_VIEWED` (invoice page viewed).
Split: `PAYMENT_SPLIT_CANCELLED`, `PAYMENT_SPLIT_DIVERGENCE_BLOCK`, `PAYMENT_SPLIT_DIVERGENCE_BLOCK_FINISHED`, `PAYMENT_SPLIT_DONE`.
Checkout: `CHECKOUT_CREATED|CHECKOUT_PAID|CHECKOUT_CANCELED|CHECKOUT_EXPIRED`. Anticipation: `RECEIVABLE_ANTICIPATION_{CANCELLED|SCHEDULED|PENDING|CREDITED|DEBITED|DENIED|OVERDUE}`. Key events: `ACCESS_TOKEN_{CREATED|DELETED|DISABLED|ENABLED|EXPIRED|EXPIRING_SOON}`.
Typical flows (guide diagrams): Pix: CREATED -> RECEIVED (OVERDUE in between if late). Boleto: CREATED -> CONFIRMED -> RECEIVED. **Card: CREATED -> CONFIRMED -> (wait ~32 days for one-time card, text "Aguardar 32 dias") -> RECEIVED**; debit card: ~3 days. Refund: card CONFIRMED -> REFUNDED, or RECEIVED -> REFUNDED; Pix: RECEIVED -> REFUNDED. Chargeback: CONFIRMED/RECEIVED -> CHARGEBACK_REQUESTED -> (CHARGEBACK_DISPUTE -> AWAITING_CHARGEBACK_REVERSAL -> CONFIRMED/RECEIVED, or REFUNDED if lost / no dispute). For the product "paid" signal on a card: PAYMENT_CONFIRMED (money not yet in balance); on Pix PAYMENT_RECEIVED. Handle both as paid.

### Delivery, retries, queue pause
- Success: guide "Fila pausada" says **only HTTP 200** counts (201/204/3xx also failures); guide "Penalização" says any 2xx. Return **200** to be safe. Redirects are not followed.
- Retries with growing intervals: attempts 1:0, 2:30 s, 3:1 min, 4:3.5 min, 5:5 min (1st alert email), 6:15 min, 7:25 min, 8-12: 1 h (2nd email at 10), 13-14: 2 h, 15: 3 h (3rd email, queue paused).
- After **15 consecutive failures the queue of that webhook config is interrupted** (`interrupted: true`); new events keep being generated and stored; nothing is sent until reactivated; events stored >14 days are permanently deleted. Applies to both send types; per webhook config. In SEQUENTIALLY, a penalised event blocks the ones behind it.
- Reactivate: web UI or `PUT /v3/webhooks/{id}` with `interrupted:false` (https://docs.asaas.com/docs/como-reativar-fila-interrompida; page not read in full).
- Idempotency: dedupe on event `id` (stable across resends). Persist, answer 200, process async.
- No documented webhook request timeout in seconds [UNCONFIRMED].

---------------------------------------------------------------------------------------------------

## 5. Customers: `POST /v3/customers`

Source: https://docs.asaas.com/reference/criar-novo-cliente , https://docs.asaas.com/docs/criando-um-cliente

Required per schema: **`name` and `cpfCnpj`** (both). The API reference marks cpfCnpj required, so a customer cannot be created without CPF/CNPJ (the "can omit" claim of older integrations is not supported by current docs). Payment creation itself only takes the `customer` id, so the CPF/CNPJ requirement is enforced at customer creation. Hosted flows avoid it: **Asaas Checkout and Payment Links let the payer type their own data** (`customer`/`customerData` optional on `POST /v3/checkouts`; link creation "does not create a customer").
Optional: `email`, `phone`, `mobilePhone`, `address`, `addressNumber`, `complement`, `province`, `postalCode`, `externalReference`, `notificationDisabled`(bool), `additionalEmails`(comma string), `municipalInscription`, `stateInscription`, `observations`, `groupName`, `groupNames[]`, `company`, `foreignCustomer`(bool).
Request (doc guide):
```json
{"name":"Marcelo Almeida","cpfCnpj":"24971563792","mobilePhone":"4799376637"}
```
Response [schema, reconstructed from example values]:
```json
{"object":"customer","id":"cus_000005401844","dateCreated":"2024-07-12","name":"Marcelo Almeida","email":null,"phone":null,"mobilePhone":"4799376637",
 "address":null,"addressNumber":null,"complement":null,"province":null,"city":null,"cityName":null,"state":null,"country":"Brasil","postalCode":null,
 "cpfCnpj":"24971563792","personType":"FISICA","deleted":false,"additionalEmails":null,"externalReference":null,"notificationDisabled":false,"observations":null,"foreignCustomer":false}
```
Duplicates are allowed (no uniqueness on cpfCnpj): look up first (`GET /v3/customers?cpfCnpj=...` or `externalReference=`; filter params not verified here) or store ids. Customers belong to the account that created them (a customer of the subaccount cannot be used on another account). Notification note: by default Asaas emails/SMS the payer about the charge; set `notificationDisabled:true` if Encomendo notifies itself (guide recommends deciding this to avoid duplicates).

---------------------------------------------------------------------------------------------------

## 6. Create payment: `POST /v3/payments` (subaccount key)

Source: https://docs.asaas.com/reference/criar-nova-cobranca (also `POST /v3/lean/payments`: same body, summarised response; the Pix guide uses it) , guides https://docs.asaas.com/docs/guia-de-cobrancas , https://docs.asaas.com/docs/cobrancas-via-cartao-de-credito , https://docs.asaas.com/docs/criar-uma-cobranca-parcelada

Request [schema]: required `customer`, `billingType` (`UNDEFINED|BOLETO|CREDIT_CARD|PIX`), `value`, `dueDate`. Optional: `description` (max 500), `externalReference` (free search field), `installmentCount`, `installmentValue` XOR `totalValue`, `discount{value,dueDateLimitDays,type FIXED|PERCENTAGE}`, `interest{value}` (%/month), `fine{value,type}`, `postalService`, `daysAfterDueDateToRegistrationCancellation` (boleto), `split[]`, `callback{successUrl (required inside, max 255), autoRedirect (default true)}`, `pixAutomaticAuthorizationId`. The card-processing variant (`POST /v3/payments` with `creditCard`, `creditCardHolderInfo`/`creditCardToken`, `remoteIp`, `authorizeOnly`) is for our own card form; Encomendo plans the hosted Asaas page, so it is out of scope (PCI).
Split item [schema]: `walletId` (required), `fixedValue`, `percentualValue` (% of netValue, up to 4 decimals), `totalFixedValue` (**installments only**), `externalReference`, `description`. `fixedValue` max 2 decimals.
- **Installment charges via `POST /v3/payments`**: use `installmentCount` + (`installmentValue` or `totalValue`), never both, and not on single charges ("Cuidado: não utilize installmentCount/installmentValue/totalValue em cobranças avulsas"). `installmentCount` >= 2. Response returns the **first** payment; its `installment` field is the installment id, `installmentNumber` the number. Remainder from rounding goes to the last installment. Limits: **card up to 21 installments for Visa and Mastercard, up to 12 for other brands; boleto up to 180**. Distinct endpoint `POST /v3/installments` (item 8) where `value` = each installment.
- **When to use `totalFixedValue`**: for an installment charge with a split, `fixedValue` is applied to **every installment** (R$10 x 4 = R$40 total); `totalFixedValue` is the **total** across all installments, which Asaas spreads (R$100 over 3 -> 33.33, 33.33, 33.34, rounding on the last); `percentualValue` is applied to each installment's `netValue`. Source https://docs.asaas.com/docs/split-em-parcelamentos . For a fixed Encomendo fee of "X on the whole order" in an installment sale use `totalFixedValue`. In `POST /v3/installments`, `splits[]` may carry `installmentNumber` instead (mutually exclusive with `totalFixedValue`).
- Split rules (full in item 10). Split creation is blocked until the parent enables it (item 10).

Example request (Pix or card on the Asaas invoice, single payment, split of fixed fee) **[reconstructed from schema + docs snippets]**:
```json
{
  "customer": "cus_000005219613",
  "billingType": "UNDEFINED",
  "value": 189.90,
  "dueDate": "2026-12-09",
  "description": "Pedido P-0231",
  "externalReference": "order:3f2a...",
  "callback": {"successUrl": "https://motopecas.encomendo.com.br/minhas-encomendas/P-0231", "autoRedirect": true},
  "split": [{"walletId": "<Encomendo walletId>", "fixedValue": 1.90, "description": "Taxa do Encomendo"}]
}
```
Response 200 [schema; JSON reconstructed from example values; full field list in schema `PaymentGetResponseDTO`]:
```json
{
  "object": "payment", "id": "pay_080225913252", "dateCreated": "2026-12-02",
  "customer": "cus_000005219613", "subscription": null, "installment": null, "checkoutSession": null, "paymentLink": null,
  "value": 189.9, "netValue": 187.0, "originalValue": null, "interestValue": null,
  "description": "Pedido P-0231", "billingType": "UNDEFINED", "creditCard": null,
  "canBePaidAfterDueDate": true, "pixTransaction": null, "pixQrCodeId": null,
  "status": "PENDING", "dueDate": "2026-12-09", "originalDueDate": "2026-12-09",
  "paymentDate": null, "clientPaymentDate": null, "installmentNumber": null,
  "invoiceUrl": "https://www.asaas.com/i/080225913252", "invoiceNumber": "00005101",
  "externalReference": "order:3f2a...", "deleted": false, "anticipated": false, "anticipable": false,
  "creditDate": null, "estimatedCreditDate": null, "transactionReceiptUrl": null, "nossoNumero": null,
  "bankSlipUrl": null, "postalService": false, "daysAfterDueDateToRegistrationCancellation": null,
  "discount": {"value": 0, "dueDateLimitDays": 0, "type": "FIXED"}, "fine": {"value": 0}, "interest": {"value": 0},
  "split": [{"id": "fd41396a-7453-47d0-9411-c8543522591d", "walletId": "<Encomendo walletId>", "fixedValue": 1.9, "percentualValue": null,
             "totalValue": 1.9, "status": "PENDING", "cancellationReason": null, "externalReference": null, "description": "Taxa do Encomendo"}],
  "chargeback": null, "escrow": null, "refunds": null, "threeDSecureChallengeUrl": null
}
```
**Status enum** (payment, from `GET /v3/payments/{id}` / `/status`): `PENDING, RECEIVED, CONFIRMED, OVERDUE, REFUNDED, RECEIVED_IN_CASH, REFUND_REQUESTED, REFUND_IN_PROGRESS, CHARGEBACK_REQUESTED, CHARGEBACK_DISPUTE, AWAITING_CHARGEBACK_REVERSAL, DUNNING_REQUESTED, DUNNING_RECEIVED, AWAITING_RISK_ANALYSIS`. (`AUTHORIZED` appears for `authorizeOnly` card in the card-create doc text.) Response `billingType` enum is wider: `UNDEFINED|BOLETO|CREDIT_CARD|DEBIT_CARD|TRANSFER|DEPOSIT|PIX` - after the payer picks on the invoice, `billingType` presumably becomes the real method (not stated in the docs [UNCONFIRMED]). `netValue` = value minus Asaas fee, known when the fee is applied. Split `status` enum: `PENDING, PROCESSING, PROCESSING_REFUND, AWAITING_CREDIT, CANCELLED, DONE, REFUNDED, BLOCKED_BY_VALUE_DIVERGENCE` (guide also lists `REFUSED` with `refusalReason`). `cancellationReason` enum: `BANK_ACCOUNT_AWAITING_AUTHORIZATION, BANK_ACCOUNT_PENDING, BANK_ACCOUNT_REJECTED, CHECKOUT_VALIDATION_FAILED, CUSTOMER_DOCUMENTS_PENDING, CUSTOMER_DOCUMENTS_REJECTED, EXTERNAL_AUTHORIZATION_REFUSED, MANUAL_CANCELLATION, PAYMENT_DELETED, PAYMENT_OVERDUE, PAYMENT_RECEIVED_IN_CASH, PAYMENT_REFUNDED, VALUE_DIVERGENCE_BLOCK, WALLET_REMOVED_FROM_OUTSIDE_ARRANGEMENT_ALLOW_LIST, WALLET_UNABLE_TO_RECEIVE`.
`invoiceUrl`: the hosted invoice page the client is sent to (`https://www.asaas.com/i/<id>`; sandbox host differs).
Update: `PUT /v3/payments/{id}` (value, dueDate, split, callback; customer cannot change; update allowed while pending/overdue; passing `split: null` or `[]` **disables** the split, omit it to keep it). `GET /v3/payments/{id}/status` returns only `{"status": ...}`. List filters include `externalReference`, `installment`, `checkoutSession`, `status`, `billingType`, `customer`, `dateCreated[ge|le]`.
- **Minimum payment value: NOT stated anywhere in the docs I read** [UNCONFIRMED]. (Boleto/Pix/card minimums, commonly cited as around R$ 5 for boleto and R$ 5 for card, must be verified in sandbox; error would be a 400 `errors[]`.)
- Card on the hosted invoice: declined attempts happen on Asaas' page; no `creditCard` field needed. Debit card is available on the invoice when `billingType` is `CREDIT_CARD` or `UNDEFINED`.
- Timeout advice for card creation: >= 60 s (docs), and after a timeout GET before retrying to avoid duplicate charges. No idempotency-key header is documented [UNCONFIRMED]; use `externalReference` + `GET /v3/payments?externalReference=` for lookup-before-create.
- `dueDate` must not be in the past (`invalid_dueDate`).

---------------------------------------------------------------------------------------------------

## 7. Pix QR code: `GET /v3/payments/{id}/pixQrCode`

Source: https://docs.asaas.com/reference/obter-qr-code-para-pagamentos-via-pix , https://docs.asaas.com/docs/cobrancas-via-pix

Works for `PIX`, `BOLETO` and `UNDEFINED` charges when Pix is available. Response [schema; JSON reconstructed from example values, base64 truncated]:
```json
{"encodedImage":"iVBORw0KGgoAAAANSUhEUgAA...","payload":"00020101021226730014br.gov.bcb.pix2551pix-h.asaas.com/pixqrcode/cobv/pay_76575613967995145204000053039865802BR5905ASAAS6009Joinville61088922827162070503***63045E7A","expirationDate":"2022-06-24 23:59:59","description":"Churrasco"}
```
`encodedImage` is base64 PNG (no `data:` prefix; the doc's sample starts with `=iVBOR...` which looks like a typo). `expirationDate` is `date-time` `"YYYY-MM-DD HH:MM:SS"`.
Validity: the QR is **dynamic, expires 12 months after the charge `dueDate`, payable once**. With no Pix key registered on the account, the QR is bound to a partner institution and **valid only until 23:59 of the same day**, and must be re-fetched if the charge is updated; this fallback "will be discontinued with 30 days notice". So **each subaccount needs a registered Pix key** (`POST /v3/pix/addressKeys`, not researched) for the long validity [relevance for new, unapproved subaccounts UNCONFIRMED]. Pix is paid exactly once.
`dueDate` is therefore the due date of the charge and also anchors the QR expiry (12 months later); for a Pix order on Encomendo set `dueDate` = the "pay until" date.

---------------------------------------------------------------------------------------------------

## 8. Installments (parcelamento)

Sources: https://docs.asaas.com/reference/recuperar-um-unico-parcelamento , https://docs.asaas.com/reference/criar-parcelamento , https://docs.asaas.com/reference/estornar-parcelamento , https://docs.asaas.com/reference/cancelar-cobrancas-de-um-parcelamento , https://docs.asaas.com/reference/remover-parcelamento-1 , https://docs.asaas.com/docs/criar-uma-cobranca-parcelada

Representation: **one installment id (`installment` on every payment) + N payment objects**, each with own id, `installmentNumber`, due date, value, status and lifecycle ("Cada parcela possui seu próprio ciclo de vida"). `POST /v3/payments` with `installmentCount` returns the first payment; list all with `GET /v3/installments/{installmentId}/payments`. **Webhooks are per payment, not per installment** ("Os Webhooks são enviados para as cobranças do parcelamento, e não para o parcelamento em si"): N payments -> N `PAYMENT_*` events, and `PAYMENT_SPLIT_DONE` once per split per installment ("em um parcelamento de três cobranças com Split, podem ocorrer três eventos"). Whether a **card** purchase in N installments emits all N `PAYMENT_CONFIRMED` at once, and when each `PAYMENT_RECEIVED` fires (monthly as each installment settles) is not spelled out [UNCONFIRMED; the one-time card flow shows CONFIRMED then RECEIVED ~32 days later, so expect installment k RECEIVED about k months later]. Each webhook payment carries `installment` and `installmentNumber`, so group by `installment`.

`GET /v3/installments/{id}` response [schema; reconstructed from example values]:
```json
{"object":"installment","id":"2765d086-c7c5-5cca-898a-4262d212587c","value":360,"netValue":312.12,"paymentValue":30,"installmentCount":12,
 "billingType":"CREDIT_CARD","paymentDate":null,"description":"Pedido 056984","expirationDay":31,"dateCreated":"2021-01-19",
 "customer":"cus_000000001645","paymentLink":null,"checkoutSession":null,"transactionReceiptUrl":null,"chargeback":null,
 "creditCard":{"creditCardNumber":"8829","creditCardBrand":"VISA","creditCardToken":null},"deleted":false,"refunds":[],"threeDSecureChallengeUrl":null}
```
Use the installment id in the path (not a payment id).

Create directly: `POST /v3/installments` [schema]: required `installmentCount`, `customer`, `billingType`, `dueDate`; `value` = each installment, or `totalValue`; `splits[]`; `paymentExternalReference`. Not for single charges.

**Refund of an installment**: `POST /v3/installments/{id}/refund`, body `{"value": 5}` optional (omit = full), only for card installments CONFIRMED/RECEIVED; balance of the installment is debited, card cancelled on the payer's statement within **up to 10 business days**; splits are affected; response = installment object above; after a timeout GET the installment before retrying. Status via `PAYMENT_REFUNDED` webhooks per payment.
**Cancel**: `DELETE /v3/installments/{id}/payments` removes only pending/overdue payments (confirmed ones untouched); if all are removed the installment is deleted too and cannot be restored; recommended **60 s timeout**; response `{"deleted":true,"id":"...","deletedPayments":[{"id":"pay_...","installmentNumber":"1","deleted":true}]}` (doc example values). `DELETE /v3/installments/{id}` deletes the whole installment if its payments are pending/overdue, no anticipation in progress and no dunning; irreversible. Each removed payment fires `PAYMENT_DELETED`.
`PUT /v3/installments/{id}/splits` updates splits per installment (`splits[]` with `installmentNumber`).

---------------------------------------------------------------------------------------------------

## 9. Read, delete, refund a payment

- `GET /v3/payments/{id}`: response = payment object of item 6 (also what webhooks carry). https://docs.asaas.com/reference/recuperar-uma-unica-cobranca
- `DELETE /v3/payments/{id}`: response `{"deleted": true, "id": "pay_pCczZjBBr6RL"}` [schema]. Removal is not a refund; restore possible via the "Restaurar cobrança removida" endpoint (path not verified) with the same id, **but deleting removes the split configuration**: a restored charge that gets paid will NOT split unless re-configured (https://docs.asaas.com/docs/split-em-cobrancas-avulsas). Fires `PAYMENT_DELETED`. Charge from an installment/subscription: removing one does not end the parent. Deletion of an already-paid payment is not the way; refund.
- `POST /v3/payments/{id}/refund` [schema] https://docs.asaas.com/reference/estornar-cobranca
```json
{"value": 5, "description": "Valor a mais", "splitRefunds": [{"id": "6fba235c-3726-4e32-b4e6-85f46e10cc2e", "value": 2.5}]}
```
  All fields optional. `value` omitted + no `splitRefunds` = full refund. Only `splitRefunds` = total is the sum of those. `value` + `splitRefunds` = `value` is the total; the listed amounts are debited from the named split receivers and the **rest is debited from the main charge account**. Card: charges CONFIRMED or RECEIVED can be refunded, cancellation can take up to 10 business days to show on the payer's statement. Pix: full or several partial refunds, total <= charge value. **Fees are not returned** on refund (compensation/notification), so a full refund right after a Pix may fail with 400 for insufficient balance on the account. Response 200 = the payment object, with `refunds[]`:
```json
"refunds":[{"dateCreated":"2024-10-18 10:19:06","status":"DONE","value":40,"endToEndIdentifier":null,"description":null,"effectiveDate":"2024-10-19 10:19:06",
            "transactionReceiptUrl":null,"refundedSplits":[{"id":"cff860dd-148e-48ca-ac8e-849684175158","value":10,"done":true}]}]
```
  `refunds[].status`: `PENDING, AWAITING_CRITICAL_ACTION_AUTHORIZATION, AWAITING_CUSTOMER_EXTERNAL_AUTHORIZATION, CANCELLED, DONE`. Count a refund only when `DONE`; also check `refundedSplits[].done` (https://docs.asaas.com/docs/estornos). Payment status after: `REFUND_REQUESTED`/`REFUND_IN_PROGRESS`/`REFUNDED`; events `PAYMENT_REFUND_IN_PROGRESS`, `PAYMENT_REFUNDED`, `PAYMENT_PARTIALLY_REFUNDED`, `PAYMENT_REFUND_DENIED`.
- **Split on refund**: docs say "Quando uma cobrança com Split é estornada, os repasses relacionados também são estornados" (https://docs.asaas.com/docs/split-de-pagamentos , FAQ). For **partial** refunds the split reversal is explicit per `splitRefunds` (how much each receiver gives back); if you give only `value`, the proportional-vs-all-from-seller behaviour is **not documented** [UNCONFIRMED]; the doc text suggests the unlisted remainder comes from the charge's own account. To refund the client and also return Encomendo's fee, pass `splitRefunds` with Encomendo's split `id` (from `payment.split[].id`).
- Sandbox: `POST /v3/sandbox/payment/{id}/confirm` simulates payment; `POST /v3/sandbox/payment/{id}/refund/confirm|fail` for pending boleto/Pix refunds (https://docs.asaas.com/changelog/endpoints-para-simulação-do-fluxo-de-estorno-em-sandbox); overdue: https://docs.asaas.com/reference/forcar-vencimento ; card test numbers: https://docs.asaas.com/docs/testando-pagamento-com-cartão-de-crédito (approve Visa 4539 6560 4839 2220; refuse Visa 4916561358240741).

---------------------------------------------------------------------------------------------------

## 10. Split rules

Sources: https://docs.asaas.com/docs/split-de-pagamentos , .../split-em-cobrancas-avulsas , .../split-em-parcelamentos , .../faq-do-split , .../split-em-cobrancas-antecipadas , changelog https://docs.asaas.com/changelog/split-de-pagamento-habilitação-obrigatória-antes-da-primeira-criação

- **Enable first** (new rule): split creation is blocked by default on accounts/arrangements that never used split. The **parent** must enable it: web UI **Integrações > Segurança > "Habilitar Split de pagamento"**, confirmed by SMS or Token App code; applies to all subaccounts. Otherwise create returns 400 `invalid_action` ("A criação de Split de pagamento está desabilitada. ..."; the subaccount message asks the parent to enable). A manual one-time step in production AND sandbox.
- Receiver needs an Asaas account; use its `walletId`. **Never put the issuing account's own walletId in the split**; the net remainder stays with the issuer. (Parent wallet as receiver of a subaccount's charge is the intended model.) "Arranjo de contas" = parent + its subaccounts; split to a wallet outside it needs an allow-list (`WALLET_REMOVED_FROM_OUTSIDE_ARRANGEMENT_ALLOW_LIST`), irrelevant for parent<->subaccounts.
- Base: **`netValue`** (value after Asaas fees). `fixedValue` (2 decimals) and `percentualValue` (4 decimals, % of netValue) can be mixed; no priority; the sum of fixed + percentual-of-net must be **<= netValue** (their example: netValue 98 + fixed 50 + 50 % = 99 -> invalid); percent-only splits sum <= 100 %. No limit on number of receivers.
- When violated at receive time or anticipation: money and split are **blocked** (`PAYMENT_SPLIT_DIVERGENCE_BLOCK`); **2 business days** to correct (`PUT /v3/payments/{id}` with only `split`, allowed during the block even for CONFIRMED/RECEIVED); else splits are cancelled (`PAYMENT_SPLIT_DIVERGENCE_BLOCK_FINISHED`). Whether creation also rejects a fixed value larger than `value` up front: not documented; netValue is only known after fees (card fee depends on installments), so a small fixed fee well below the fee-reduced value is safe.
- Settlement: each split settles when the charge settles (not on a chosen date); event `PAYMENT_SPLIT_DONE` per split with `additionalInfo.splitId`. Card: split follows the payment's RECEIVED (card money arrives ~32 days after CONFIRMED) [inferred; the docs say "liquidado conforme o recebimento"].
- Installments: see item 6/8 (`fixedValue` per installment, `totalFixedValue` total, `percentualValue` of each installment net).
- Anticipation: split is validated/calculated on the **net after the Asaas fee AND the anticipation fee**; fixed values must fit that smaller net (otherwise divergence block). So with automatic anticipation ON, check Encomendo's fixed fee against net-after-anticipation.
- Split statuses: `PENDING, PROCESSING, PROCESSING_REFUND, AWAITING_CREDIT, CANCELLED, DONE, REFUNDED, BLOCKED_BY_VALUE_DIVERGENCE` (schema), guide adds `REFUSED` (+`refusalReason`). Cancel reasons: item 6.
- **Refund**: related transfers are reversed (item 9). **Chargeback**: how split is handled after a lost chargeback is NOT documented [UNCONFIRMED]; expect Asaas to debit the charge's own (sub)account, and the platform fee reversal is unknown. Treat as an operational risk.
- Delete+restore removes the split. Credit-guarantee charges cannot split. Changing split after card CONFIRMED: allowed without anticipation up to 1 business day before the expected payment date (https://docs.asaas.com/reference/atualizar-cobranca-existente).
- Query paid/received splits: "Listar splits pagos/recebidos" endpoints (paths not verified, probably `/v3/splits/paid` and `/v3/splits/received`), https://docs.asaas.com/reference/listar-splits-pagos . Split balance helper: https://docs.asaas.com/reference/recuperar-valores-de-split (statistics, not read).
- Max number of split entries: no limit stated.

---------------------------------------------------------------------------------------------------

## 11. Account fees: `GET /v3/myAccount/fees/` (call with the **subaccount key** to get that subaccount's own fees)

Source: https://docs.asaas.com/reference/recuperar-taxas-da-conta . Response [schema; reconstructed from example values, subset]:
```json
{
  "payment": {
    "bankSlip": {"defaultValue": 6.96, "discountValue": 3.99, "expirationDate": "2019-05-19 00:00:00", "daysToReceive": 1},
    "creditCard": {
      "operationValue": 0.49,
      "oneInstallmentPercentage": 2.99,
      "upToSixInstallmentsPercentage": 2.99,
      "upToTwelveInstallmentsPercentage": 2.99,
      "upToTwentyOneInstallmentsPercentage": 4.29,
      "discountOneInstallmentPercentage": 1.99,
      "discountUpToSixInstallmentsPercentage": 1.99,
      "discountUpToTwelveInstallmentsPercentage": 1.99,
      "discountUpToTwentyOneInstallmentsPercentage": 3.29,
      "discountExpiration": "2019-05-19 00:00:00",
      "daysToReceive": 32
    },
    "debitCard": {"operationValue": 0.35, "defaultPercentage": 1.89, "daysToReceive": 1},
    "pix": {"fixedFeeValue": null, "fixedFeeValueWithDiscount": null, "percentageFee": 0.99, "minimumFeeValue": 0.29, "maximumFeeValue": 1.99,
            "discountExpiration": null, "monthlyCreditsWithoutFee": 30, "creditsReceivedOfCurrentMonth": 10}
  },
  "transfer": {"monthlyTransfersWithoutFee": 30, "ted": {"feeValue": 5, "consideredInMonthlyTransfersWithoutFee": true}, "pix": {"feeValue": 5, "discountValue": null, "expirationDate": null, "consideredInMonthlyTransfersWithoutFee": true}},
  "notification": {"phoneCallFeeValue": 0.55, "whatsAppFeeValue": 0.55, "messagingFeeValue": 0.99},
  "creditBureauReport": {"naturalPersonFeeValue": 16.99, "legalPersonFeeValue": 16.99},
  "paymentDunning": {"feeValue": 9.9},
  "invoice": {"feeValue": 0.99},
  "anticipation": {"creditCard": {"detachedMonthlyFeeValue": 2.49, "installmentMonthlyFeeValue": 2}, "bankSlip": {"monthlyFeePercentage": 4.99}}
}
```
Card fee = `operationValue` (R$ fixed per charge) + percentage by band: 1x, 2-6x, 7-12x, 13-21x; the `discount*` variants apply until `discountExpiration`. Pix: either `fixedFeeValue` or `percentageFee` clamped by `minimumFeeValue`/`maximumFeeValue`; `monthlyCreditsWithoutFee` free credits. `daysToReceive` for card = 32. All percentages are numbers in percent (2.99 = 2.99 %). Used to compute/display "valor líquido" and to estimate `netValue`. The promo public rates (e.g. card 2.89% + R$0,29, Pix R$0,99) are marketing numbers from asaas.com, contract specific [not authoritative].
Is the fee charged to the subaccount (the charge issuer)? Yes: `netValue` is on the issuer's charge and the split comes out of it.

---------------------------------------------------------------------------------------------------

## 12. Automatic anticipation of card receivables

Sources: https://docs.asaas.com/reference/atualizar-status-da-antecipacao-automatica , https://docs.asaas.com/reference/recuperar-status-da-antecipacao-automatica , https://docs.asaas.com/docs/antecipacoes , https://docs.asaas.com/reference/simular-antecipação

- `PUT /v3/anticipations/configurations`, body `{"creditCardAutomaticEnabled": true}`; response `{"creditCardAutomaticEnabled": true}` [schema]. `GET /v3/anticipations/configurations` -> same shape. Use the **subaccount key** (per-account setting). API key permission name `ANTICIPATION_CONFIG`.
- Enabling does not guarantee every charge is anticipated: eligibility rules and an account-level available limit apply; when the limit is reached new charges stop being anticipated until limit is free (the "Recuperar limites de antecipações" endpoint (path not verified)). Disabling does not cancel anticipations in progress. Whether new/unapproved subaccounts can enable it: [UNCONFIRMED] (probably requires approval/limit).
- Cost: monthly fee from `GET /v3/myAccount/fees` -> `anticipation.creditCard.detachedMonthlyFeeValue` (one-time card, % per month) and `installmentMonthlyFeeValue` (installment, % per month). Exact cost of a given charge: `POST /v3/anticipations/simulate` `{"payment":"pay_..."}` (or `"installment":"..."`) -> `{"payment","installment","anticipationDate","dueDate","fee","anticipationDays","netValue","totalValue","value","isDocumentationRequired"}` (`fee` = anticipation fee in R$, `value` = amount credited after fee, `netValue` as net of anticipation fee). **Simulation is not available in sandbox.** After anticipation, `payment.anticipated: true`; events `PAYMENT_ANTICIPATED`, `RECEIVABLE_ANTICIPATION_CREDITED|DENIED|CANCELLED|...`. List/get: `GET /v3/anticipations`, `GET /v3/anticipations/{id}`.
- Split interplay: split uses net after anticipation fee (item 10).

---------------------------------------------------------------------------------------------------

## 13. Payment link vs payment vs Checkout (client picks Pix/card, installments, with split)

- **`billingType: UNDEFINED` on `POST /v3/payments`**: payer chooses among the account's enabled methods on the invoice (`invoiceUrl`); debit card also appears. **Installment choice by the payer on such a charge is NOT documented**: `maxInstallmentCount` does **not** exist on `POST /v3/payments` (only on payment links and checkouts), and `installmentCount` there creates a fixed N-payment installment plan decided by the seller, not the payer. So `UNDEFINED` supports a split but not a payer-chosen installment count [documented; the invoice page's own installment picker, if any, UNCONFIRMED].
- **Payment Link** `POST /v3/paymentLinks` (https://docs.asaas.com/reference/criar-um-link-de-pagamentos): fields `name`, `billingType` (`UNDEFINED|BOLETO|CREDIT_CARD|PIX`), `chargeType` (`DETACHED|RECURRENT|INSTALLMENT`) required; `maxInstallmentCount` (default 1; payer picks <= max when chargeType INSTALLMENT), `dueDateLimitDays`, `value`, `endDate`, `limit`, `callback`, `externalReference`, `notificationEnabled`, `isAddressRequired`. Response `{id, name, value, active, chargeType, url, billingType, ..., maxInstallmentCount, ...}` (`url` = `https://www.asaas.com/c/...`). **No `split` field in the request, and the official comparison table says "Utilizar Split de Pagamentos: Cobrança via API ✓, Link de Pagamento —"** (https://docs.asaas.com/docs/link-de-pagamentos). Payment links also create a customer on each fill (duplicates). So payment links cannot carry the Encomendo fee: **not suitable**. Also one link = many charges, no per-order id except `paymentLink` on the generated payment.
- **Asaas Checkout** `POST /v3/checkouts` (https://docs.asaas.com/reference/criar-novo-checkout) **is the hosted page where the payer picks Pix or card and the number of card installments, and it supports `splits`**. Fields: `billingTypes[]` (`PIX`,`CREDIT_CARD`), `chargeTypes[]` (`DETACHED`,`INSTALLMENT`,`RECURRENT`), `installment{maxInstallmentCount}` (1-21; with `["DETACHED","INSTALLMENT"]` payer can do cash or installments), `minutesToExpire` (10-1440), `externalReference` (<=200), `callback{successUrl, cancelUrl, expiredUrl}` (success+cancel required), `items[]` (`name`, `quantity`, `value` required; **schema also marks `imageBase64` required while the guide examples omit it: conflict, test**), optional `customer` XOR `customerData`, `splits[]` (`walletId`, `fixedValue`, `percentageValue` in schema [guide says `percentualValue`: conflict], `totalFixedValue` for installments).
  Response [schema, reconstructed]: `{"id":"131ca662-56c8-4479-b5b3-fd61a413fce7","link":"https://sandbox.asaas.com/checkoutSession/show/131ca662-...","status":"ACTIVE","billingTypes":["PIX","CREDIT_CARD"],"chargeTypes":["DETACHED","INSTALLMENT"],"minutesToExpire":60,"externalReference":"...","callback":{...},"items":[...],"installment":{"maxInstallmentCount":6},"split":[{"walletId":"...","fixedValue":1.9,"percentageValue":null,"totalFixedValue":null}]}`. Guides build the URL as `https://asaas.com/checkoutSession/show?id=<id>`. Status `ACTIVE|PAID|CANCELED|EXPIRED`; cancel with `POST /v3/checkouts/{id}/cancel`. Events `CHECKOUT_CREATED|PAID|CANCELED|EXPIRED` plus the normal `PAYMENT_*` for the charge(s) it generates (payment has `checkoutSession` id; list filter `checkoutSession`). No customer pre-registration or CPF needed (payer fills it). Webhook example in docs: `{"id":"evt_...","event":"CHECKOUT_CREATED","dateCreated":"...","account":{...},"checkout":{id,link,status,minutesToExpire,billingTypes,chargeTypes,callback,items,subscription,installment,split,customer,customerData}}`.
  Unknowns for Checkout: whether a Checkout is available by default on subaccounts or needs enabling [UNCONFIRMED]; whether the generated payment `split` honours `totalFixedValue` for installment checkouts (docs say totalFixedValue is for installments) [stated by schema only]; how card installments from a Checkout are represented (assume payments sharing `installment`); that Checkout works with the Pix-key requirement. Checkout page requires CPF/CNPJ from the payer only if not pre-filled (not stated).
- Recommendation for "client picks Pix or card up to 12x on Asaas page, with split": **`POST /v3/checkouts`** (not Payment Link, not UNDEFINED invoice). Alternative if Checkout rejects: create a `POST /v3/payments` per method ourselves (Pix: `billingType: PIX`, our own QR; card: `billingType: CREDIT_CARD` + `installmentCount`/`totalValue` + invoice page for card data, which fixes installments chosen in Encomendo's UI, not on Asaas' page).

---------------------------------------------------------------------------------------------------

## 14. `callback.successUrl` requirements

Source: https://docs.asaas.com/docs/redirecionamento-apos-o-pagamento
- "A URL deve pertencer ao mesmo domínio cadastrado nos dados comerciais da conta" (account settings -> Informações). Troubleshooting repeats: "`successUrl` pertence ao domínio cadastrado na conta". For a subaccount this is the commercial-data **website** (the `site` field in `POST /v3/accounts`; also editable via `POST /v3/myAccount/commercialInfo` [endpoint exists, field list not read]). So set `site` at subaccount creation to a URL on the same host the `successUrl` will use (e.g. `https://{slug}.encomendo.com.br`). Whether a **subdomain** counts as "the same domain" (site `encomendo.com.br` vs successUrl `{slug}.encomendo.com.br`), what error/code is returned on mismatch, and whether the check is enforced at create time or silently ignored: **not documented** [UNCONFIRMED; test in sandbox, or give each subaccount its own `site` = its store URL which makes the match literal].
- `successUrl` max 255 chars; `autoRedirect` default `true`; works for charges (`POST/PUT /v3/payments`), payment links, subscriptions; Checkout has its own `callback.successUrl/cancelUrl/expiredUrl` (no domain rule stated there).
- Auto redirect applies to methods with immediate confirmation (Pix, card, debit on the invoice); boleto shows no redirect. With `autoRedirect:false` the payer sees an "Ir para o site" button. After payment, reopening `invoiceUrl` shows only the paid invoice unless `?autoRedirect=true` is appended.
- The redirect is navigation only; never mark an order paid from it. Use webhooks (`PAYMENT_CONFIRMED`/`PAYMENT_RECEIVED`).
- Nothing else is required to be configured on the subaccount for the redirect itself (beyond the approved domain above) [as far as the docs state].

---------------------------------------------------------------------------------------------------

## Extra operational findings that affect the design

1. **Evaluation period**: 10 subaccounts, R$ 2.000 per subaccount, 60 days, until Asaas homologation (item 2). For a real launch Encomendo must be homologated, or stores stop being able to sell.
2. **Split must be enabled** manually on the parent (Integrações > Segurança) before the first split (item 10).
3. **Parent must be a CNPJ.**
4. **Store owner onboarding** (non-BaaS): the store owner receives an Asaas email, must set a password and upload documents in the Asaas UI; Encomendo can only poll `GET /v3/myAccount/status` (subaccount key) and listen to `ACCOUNT_STATUS_*` webhooks. BaaS gives an `onboardingUrl` flow but requires a prior agreement with Asaas.
5. **Subaccount api key**: returned once at creation (nested `accessToken.apiKey`), 3 months unused = disabled, 6 months = expired; management endpoints need BaaS/same-CNPJ-prefix. Keep it encrypted and make a periodic cheap call (e.g. fees or status) per active store to keep the key alive.
6. **Webhooks per subaccount**: events of a subaccount's charges go to the webhook configured on that subaccount (register it in `webhooks[]` at creation); `account.id` in the body identifies it. Our endpoint must verify `asaas-access-token` (can use one shared token for all subaccounts).
7. **Money as float** and **opaque ids** (item header).
8. Unresolved list to verify in sandbox before relying on it: minimum charge value; `UNDEFINED` invoice installment picker; subdomain match for `successUrl`; split reversal on partial refund without `splitRefunds`; split on chargeback; card installment event timing; Checkout `imageBase64` requirement, `percentageValue` vs `percentualValue`, availability on subaccounts; rate limits per endpoint; webhook timeout.
