# Plan: Anúncios na Meta, Interessados e Campanhas de WhatsApp (ADR 0043)

Branch `feat/meta-ads`, worktree `../encomendo-meta`.
- It is big enough for **one PR per phase**, each green and reviewed before the next. The user allowed Claude to merge the 0042 and 0041 PRs, but not these yet: ask.
- The facts about Meta come from `docs/plans/meta-ads-research.md`.
- The code sketch on this branch (phase 0) is a starting point, not finished code.

Model per step: **O** = Opus (schema, RLS, auth/OAuth, tokens, webhooks, cross-context design), **S** = Sonnet (follows this plan).

## Phase 0: sketch (done on this branch, 2026-12-04)

- `backend/internal/domain/ads`: `Kind`, `Budget`, `Area`, `Schedule`, the `Ad` aggregate's states and moves, with tests.
- `backend/internal/domain/leads`: `Lead`, `Status` and its moves, with tests.
- `backend/internal/domain/campaigns`: `Consent` (open/closed, source), `Template` status, the `Campaign` states, with tests.
- `backend/internal/app/ads/ports.go`, `app/leads/ports.go`, `app/campaigns/ports.go`: the driven ports (Meta Graph, WhatsApp, Conversions), no use cases yet.
- `backend/internal/adapter/meta`:
  - the request builders for the campaign chain, from an `ads.Ad` to Meta's four create bodies, with golden tests;
  - the webhook signature check (`X-Hub-Signature-256`);
  - the Conversions API hashing (email, phone, BRL value).
- `docs/plans/meta-ads-schema.sql`: the draft schema, **not** a migration yet.

## Phase 1: foundations and connecting (O)

1. **O, migration 0034 (`/new-migration`):** table `meta_connections` (one row per store: state, the sealed token as `token_ciphertext` / `token_key_id`, `business_id` (Meta's `client_business_id`), the chosen Page, ad account and its currency, and dataset with their names, `connected_at`, `version`); RLS staff-only with the five cases plus the store-page case. The ads tables come in phase 2 and the webhook inbox (`meta_events`, `encomendo_meta_fn`) in phase 3.
2. **O, identity:** `ads:connect` (owner), `ads:manage` (owner, admin), `ads:read` (all staff), with role table tests.
3. **O, config:**
   - `META_ENABLED`, `META_APP_ID`, `META_APP_SECRET`, `META_LOGIN_CONFIG_ID`, `META_WHATSAPP_CONFIG_ID`, `META_API_VERSION` (v27.0), `META_TOKEN_KEYS` / `META_TOKEN_KEY_ID`, `META_REDIRECT_URL`;
   - the development key is refused outside development.
4. **O, `adapter/meta`:**
   - the Graph client: timeouts, retries only for reads and idempotent creates, `X-Client-Idempotent-Key`, the BUC error codes mapped to "busy", and a log that never holds a token;
   - OAuth code exchange (Facebook Login for Business), with the `client_business_id`.
5. **S, `adapter/meta/metafake` + `cmd/fakemeta`:**
   - the OAuth dialog, Page, ad account and dataset lists, the create chain, statuses, insights, leadgen forms and leads;
   - signed webhooks and a `/dev` page to fire them, like `mefake`.
6. **O, app/ads connect:**
   - the "Conectar a Meta" use cases: the start, the callback (single-use `state` plus a `__Host-` cookie, the Dono's role read again) and "Desconectar";
   - the Dono picks the Page, the ad account and the dataset; the Page is subscribed to `leadgen`;
   - contract suites on the fake and the real adapter.
7. **S, HTTP:** the five routes already in `docs/api/openapi.yaml` (`startMetaConnection`, `completeMetaConnection`, `getMetaConnection`, `chooseMetaAssets`, `disconnectMeta`, `listMetaAssets`), the problem code `meta_not_connected`, and `provider_unavailable` ("Não foi possível falar com a Meta agora.").
8. **S, web admin:** Configurações › Anúncios: "Conectar a Meta", the three pickers and "Desconectar"; desktop and phone.

## Phase 2: Anúncios (create, run, results)

9. **O, domain `ads.Ad`:**
   - draft, then "Em análise" (Meta's review), then "Ativo", "Pausado", "Recusado", "Encerrado";
   - budget changes limited to 4 per hour;
   - the area and schedule checks.
10. **S, app/ads:**
    - create (photo upload, the chain PAUSED, then the ad ACTIVE);
    - pause, resume, change the budget, end;
    - the minimum budget read live from Meta.
11. **S, the worker:** poll statuses and results (daily rows) within Meta's limits, back off on the BUC header, and publish nothing to the client.
12. **S, HTTP + OpenAPI + web admin:**
    - the "Anúncios" menu, with a list and its results;
    - "Novo anúncio" in three steps:
      1. what (item, kit, Monte o seu or the page; the photo; the text);
      2. how (Visitar a página / Conversar no WhatsApp / Formulário);
      3. budget, region and duration, with the total.
    - the ad's page: results by day, Pausar / Retomar / Encerrar, and "Em análise" or "Recusado: {motivo}".

## Phase 3: Interessados

13. **O, migration and webhook:**
    - `leads`; the leadgen event goes through `meta_webhook_event()` (store from `page_id`);
    - the worker fetches the lead at once and makes the Interessado (idempotent by `leadgen_id`).
14. **S, app/leads + HTTP + web admin:**
    - the "Interessados" list (status filter, search, origin ad);
    - "Chamar no WhatsApp" (`wa.me`), the status moves, and "Criar pedido" (Novo pedido prefilled; the order marks "Virou pedido").
    - Hoje: "Novos interessados: {n}".

## Phase 4: measuring orders (Conversions API)

15. **O, store page:**
    - the consent notice, only when the store is connected (`portal` tells the page), kept per store in the browser;
    - capture `fbclid` and `utm_*` on arrival (with "Aceitar" only), sent with "Fazer pedido".
16. **O, orders:** the order stores `ads_consent`, `fbc` and `utm_*` (staff-only columns); the store-function and RLS updates.
17. **S, worker:**
    - `ads.Conversion` events from the outbox: placed, and paid;
    - Meta's normalisation and hashing; a `test_event_code` in dev;
    - nothing without consent; the CPF never sent.
18. **S, web admin:** "Pedidos" and "Valor dos pedidos" per ad, from our own orders.

## Phase 5: Campanhas de WhatsApp (amends rule 8)

19. **O, CLAUDE.md rule 8 amendment** (ADR 0043).
    - Migration: `whatsapp_accounts`, `consents`, `message_templates`, `campaigns`, `campaign_recipients`, with RLS.
    - Consent columns are append-only with their source.
20. **O, connecting WhatsApp:** Embedded Signup v4 for a Tech Provider (coexistence when available); the token sealed; webhooks for message statuses, template statuses and "Parar".
21. **S, consent:**
    - the Finalizar checkbox "Quero receber novidades da loja pelo WhatsApp" (unchecked; store page);
    - the same in Clientes for staff;
    - the lead form's opt-in question.
22. **S, templates:** the editor (`{{1}}` = first name, optional button to the store page), creation at Meta, and the review states.
23. **S, campaigns:**
    - audience pickers, the count and the estimated cost, then send through the worker at Meta's limits (`POST /{phone_number_id}/marketing_messages`);
    - results from the status webhook;
    - opt-outs close the consent at once.

## Phase 6: hardening and the real Meta

24. **O, reviews:** `tenancy-security-reviewer` on every phase (tokens, webhooks, RLS, consent, hashing), plus `go-reviewer` and `web-reviewer`.
25. **O, the real Meta in Development mode** with the user's own Page, ad account and WhatsApp test number:
    - confirm the action names, the minimum budgets, the city search, the leads and the template flow;
    - record the answers in `adapter/meta/assumptions.go`, as `melhorenvio` does.
26. **S, docs:** the design document's screens and texts, `docs/architecture.md`, the glossary, and the App Review script (one recording per permission).

## Open points for the user

- Confirm the names: "Anúncios", "Interessados", "Campanhas de WhatsApp", and the three kinds "Visitar a página", "Conversar no WhatsApp", "Formulário".
- One PR per phase, and whether Claude may merge them.
- Which phases first. Recommended: 1 → 2 → 3 → 4 → 5. WhatsApp campaigns are last because they need Tech Provider status at Meta.
