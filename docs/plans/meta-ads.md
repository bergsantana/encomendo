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

The contract is written: `docs/api/openapi.yaml`, tag `ads` (`listAds`, `createAd`, `getAd`, `submitAd`, `discardAdDraft`, `pauseAd`, `resumeAd`, `endAd`, `changeAdBudget`, `getAdMinimumBudget`, `searchMetaCities`), and the screens and texts in `docs/product/design-document.md`, "Anúncios (phase 2)". The decisions are in ADR 0043, "Decided during the build › Phase 2".

9. **O, migration 0035 (`/new-migration`) and domain `ads.Ad`:**
   - tables `ads` and `ad_results` from `meta-ads-schema.sql`, plus what the contract added:
     - on `ads`: `headline`, `welcome_message`, `lead_form_asks_email`, `lead_form_asks_opt_in`, `photo_source` (`catalog` / `store_cover`, with `photo_id` only for `catalog`), `area_region`, `issue` (`billing` / `account_disabled`), `ended_at`, `results_fetched_at`, and the whole-life totals (`total_spend_cents`, `total_reach`, …) the worker writes;
     - RLS `system_or_staff` plus `not_store`, as `meta_connections`, with the five cases per table and the store-page case;
     - the target trigger: an item or kit of the same store (composite keys can't follow `target_kind`).
   - domain:
     - draft, then "Em análise" (Meta's review), then "Ativo", "Pausado", "Recusado", "Encerrado";
     - `Discard` (draft only) and an end by the worker after the end date or a delete in Meta's Ads Manager (`ended_at`);
     - budget changes limited to 4 per hour, with `NextBudgetChangeAt`;
     - the kind's own fields: headline for `traffic` (40), welcome message for `whatsapp` (300), lead form for `lead_form`;
     - the area's region, and the schedule's start not before the store's today (use case);
     - the budget message becomes "O orçamento mínimo por dia é R$ {valor}."; `Budget.Total` gives `AdBudgetPlan`.
10. **S, app/ads:**
    - create: keep the draft, then the photo upload (WebP sent as JPEG), the lead form (`lead_form`), the chain PAUSED, then the campaign, the ad set and the ad switched on; a refusal or no answer keeps the draft and names it;
    - submit (resume a draft, same per-step keys), discard (delete the PAUSED objects at Meta, best effort);
    - pause and resume switch the **campaign**; end **archives** it; change the budget sets the ad set's `daily_budget`; Meta is called first, the row saved after;
    - the minimum budget read from Meta, kept 10 minutes per ad account, with the plan when the dates are given;
    - the city search, and the store's own city from `shipping_settings`' Endereço de envio (city and UF matched in Meta's answer);
    - permission checks: `ads:read` for list and get, `ads:manage` for the rest; contract suites on `metafake` and the real adapter.
11. **S, the worker:**
    - every hour, for each connected store's ads in review, active or paused: the review and delivery status (approved, rejected with Meta's feedback asked in pt-BR, paused or deleted in Ads Manager, a billing or disabled account), and the insights of today and yesterday (Meta revises the last day);
    - ended ads are read once a day for 7 more days, then never;
    - the whole-life totals (with Meta's own reach) in the same pass;
    - end an ad the day after its end date;
    - back off on the BUC header (`estimated_time_to_regain_access`), skip a store whose connection is `needs_reconnect`, and publish nothing to the client.
12. **S, HTTP + web admin:**
    - the routes above, the problem code `budget_change_limit` with `retryAt`, and `AdConflict` / `AdRefused`;
    - the "Anúncios" menu, with the list, its filter and its results;
    - "Novo anúncio" in three steps:
      1. what (item, kit, Monte o seu or the page; the photo; the text);
      2. how (Visitar a página / Conversar no WhatsApp / Formulário);
      3. budget, region and duration, with the server's total;
    - the ad's page: results by day, Pausar / Retomar / Encerrar, "Mudar orçamento", "Em análise pela Meta" or "Recusado pela Meta: {motivo}", and a draft's "Enviar para a Meta" / "Excluir rascunho";
    - desktop and phone (390 × 844), and the Android shell.

## Phase 3: Interessados

The contract is written: `docs/api/openapi.yaml`, tag `leads` (`verifyMetaWebhook`, `receiveMetaWebhook`, `listLeads`, `createLead`, `getLeadsToday`, `getLead`, `updateLead`, `moveLead`, `addLeadNote`, `anonymizeLead`), plus `getAdsSettings` / `saveAdsSettings` (tag `ads`), `getStorePrivacy` (tag `store`), `leadId` on `CreateOrderRequest`, `notifyNewLeads` / `newLeads` on the membership, and the problem code `lead_anonymized`. Each new operation is marked `x-unserved` with the step below that serves it; the step removes the mark. The screens and texts are in `docs/product/design-document.md`, "Interessados (phase 3)" and "Página de privacidade (phase 3)"; the decisions in ADR 0043, "Phase 3, decided while writing the contract". The privacy text is `docs/product/privacy-notice.md`, approved: render it word for word.

13. **The privacy notice and the store's own link** (user, 2026-12-04). Required before any Formulário ad goes to the real Meta.
    - **O, migration 0036 (`/new-migration`):**
      - table `ads_settings` (one row per store: `privacy_url` `https://` up to 200, `version` from 0), RLS `system_or_staff` plus `not_store`, the five cases and the store-page case;
      - the store function `store_privacy()` (definer, `encomendo_store_fn`): the store's name, WhatsApp, the footer's e-mail and the "Endereço de envio" document **only when `origin_document_kind = 'cnpj'`**; never a CPF, the connection or anything internal. Tests: a CPF store answers no document; another store's data never comes back.
    - **S, app:** `getStorePrivacy` (`retentionMonths` and `updatedOn` are constants in `app/leads`, next to the anonymising job's 12 months, so the text and the job never disagree); `getAdsSettings` (`ads:read`) / `saveAdsSettings` (`ads:connect`); `createAd` and `submitAd` give the lead form `privacy_policy.url` = the store's link or `https://{slug}.encomendo.com.br/privacidade`, and refuse `lead_form` on `leadForm` when the store has neither its own link nor a WhatsApp number. The fake Meta keeps the form's privacy URL so the e2e checks it.
    - **S, store app:** the `/privacidade` route: the approved text with the placeholders, the store's top from `getStorePage`, no cookie, no cart; works unpublished. Unit test that the rendered text equals the approved file with the placeholders filled (a text change fails the test).
    - **S, web admin:** Configurações › Anúncios, group "Privacidade"; Novo anúncio's "Formulário" line and refusal. Desktop and phone.
13b. **O, migration 0037, the webhook and the worker:**
    - **Migration (`/new-migration`):**
      - `meta_events` and the role `encomendo_meta_fn` with `meta_webhook_event()`, as drafted in `meta-ads-schema.sql`: it finds the store from `page_id` in `meta_connections` (unique), stores `(tenant, kind 'leadgen', leadgen_id)` once, ids only, and reads no token;
      - `leads` replaces the draft's one-row-per-leadgen shape (user, 2026-12-04: one per phone): `phone` unique per store **among rows not anonymised** (partial unique index), `name`, `email`, `status`, `source_kind` (`meta_form` / `staff`), `source_ad_id`, `order_id`, `last_activity_at`, `anonymized_at`, `created_by`, `version`; personal columns nullable only with `anonymized_at` set (CHECK);
      - `lead_entries` (append-only, one row per form, creation, status change, note, correction, erasure): `kind`, `at`, `actor_id`, `leadgen_id` (unique per store, so a retried event makes one entry), `meta_form_id`, `meta_ad_id`, `ad_id`, `answers` jsonb (≤ 20), `opt_in`, `from_status` / `to_status`, `order_id`, `text`; UPDATE only of `answers`, `opt_in` and `text` to null (the erasure);
      - `memberships.notifies_new_leads`, set from `notifies_store_orders` for existing rows;
      - RLS `system_or_staff` plus `not_store` on `leads` and `lead_entries`, five cases each plus the store-page case. **Audit:** `audit_row()` on `leads` with `name`, `phone`, `email` dropped, and none on `lead_entries`, so the audit log never keeps what the erasure removes (the field catalogue gains the status).
    - **O, HTTP:** `verifyMetaWebhook` (`META_WEBHOOK_VERIFY_TOKEN` in config, refused empty outside development) and `receiveMetaWebhook` (`X-Hub-Signature-256` over the raw body, 1 MB, rate rule `meta-webhook`, 3000 a minute per address); answer before any Meta call.
    - **O, the worker:** for each pending `leadgen` event, in the store's system scope: `GET /{leadgen_id}` with the store's token; normalise the phone (`leads.NormalizePhone`); then, in one transaction, find the Interessado by phone or make one, add the `form` entry (idempotent by `leadgen_id`), set name and e-mail from the form (the e-mail only when given), move a `lost` back to `new`, and enqueue the staff e-mail (outbox) when it is new or came back to Novo. A connection `needs_reconnect` keeps the event pending (Meta keeps a lead 90 days); a lead Meta no longer has, or a phone that is not Brazilian, marks the event failed with a log line holding ids only. The `ad_id` is matched to `ads.meta_ad_id`; an ad made outside Encomendo leaves `source_ad_id` empty.
    - **Domain changes:** `leads.Lead` becomes one per phone with entries; `lost → new` by a form (the system only), `lost → converted` by an order made with "Criar pedido", staff moves as in `moveLead`; `Anonymize(now)`; the phase 0 error texts become the contract's ("Confira o e-mail.").
    - **Fake Meta:** leadgen forms and leads, and a signed `leadgen` webhook fired from `/dev`.
14. **S, app/leads + HTTP + web admin:**
    - **Use cases:** list (status, search by name or WhatsApp digits, `adId`; anonymised left out; latest activity first), get (with the customer matched by phone and the newest 100 entries), create (`order:write`, `409 phone_taken` with the reference), correct, move, note, anonymise (`order:manage`); `order:read` to read. `404` when `META_ENABLED` is off.
    - **"Criar pedido":** `apporder` takes `leadId` and calls a small port the leads app implements, in the order's transaction: the Interessado moves to `converted` with the order (an already converted one is left alone); `400` on `leadId` for none or an erased one.
    - **The daily anonymising job** in `cmd/worker`: Interessados not `converted` whose `last_activity_at` is 12 months old; erases the personal columns, the entries' answers, opt-in and notes; adds the `anonymized` entry; Atividade records how many, with no data.
    - **Staff e-mail** `appleads.StaffNotices.LeadArrived` through the outbox relay, to members with `notifies_new_leads`; never the person's data.
    - **Hoje:** `getLeadsToday` (`order:write`), one entry "{n} novos interessados esperando contato.", after the orders and before "Estoque baixo".
    - **Minha conta:** the second switch.
    - **Web admin:** the "Interessados" menu, list, "Novo interessado", the Interessado's page with its actions, Novo pedido opened from it, "Ver interessados" on a Formulário ad; desktop and phone (390 × 844), and the Android shell.
    - **e2e:** a signed fake leadgen makes an Interessado, a second form from the same phone joins it, "Criar pedido" marks it, another store never sees it; the privacy page serves the store's data and no CPF.

## Phase 4: measuring orders (Conversions API)

The contract is written: `docs/api/openapi.yaml` (`measuresAds` and `privacyNotice` on `StorePage`, `measurement` on `StoreOrderRequest` with `StoreMeasurementInput` / `StoreUtmInput`, `fromAd` / `measurement` on `Order` with `OrderFromAd` / `OrderMeasurement`, the operation `stopOrderMeasurement` marked `x-unserved: "meta-ads 17"`, and `orders` / `ordersValue` on `AdTotals` and `AdSummary`). The fields of served operations are listed as not served yet in the contract's "Operations not served yet"; each step below serves its own and takes it off that list. The screens and texts are in `docs/product/design-document.md`, "Medição de pedidos (phase 4)"; the decisions in ADR 0043, "Phase 4, decided while writing the contract".

**Legal gate (user, 2026-12-04):** build now; the measuring notice's text (design document) and the draft section "Medição dos anúncios" of `docs/product/privacy-notice.md` go to the user's lawyer before Meta is turned on in production. `/privacidade` renders the section only after approval; the notice ships with the reviewed words.

15. **O, store page (web only; no new route):**
    - **Server (S):** `getStorePage` answers `privacyNotice` (published and `META_ENABLED`) and `measuresAds` (published, `META_ENABLED`, connection `connected` or `needs_reconnect`); every connection change (complete, choose, refused token, disconnect) drops the page cache. A port from `app/storefront` to `app/ads` answers "measures?" with a boolean only, never the dataset.
    - **The arrival, read once at app start** (`main.ts`, before the router's first navigation and before any redirect): `fbclid` and `utm_*` from `window.location`, kept in memory. With a remembered "Aceitar" they are stored at once (`localStorage`, the last arrival only, 7 days, values that break the contract's limits dropped); otherwise they wait in memory for the answer, and "Recusar" or leaving drops them. After reading, `history.replaceState` takes them off the address.
    - **The notice and "Preferências de privacidade"**, with the texts of the design document: answer and text version in `localStorage` for 6 months; never on `/privacidade`, `/p/*`, `/pedido-feito`, `/entrar`, Minhas encomendas or the `conta` host. Unit tests: no storage write before "Aceitar"; "Recusar" erases the arrival; an expired answer asks again; the notice never shows without `measuresAds`.
    - **The foot:** "Privacidade" with `privacyNotice`, "Preferências de privacidade" with `measuresAds`, under every style (in the Rodapé's last row, or a line of its own when the footer is hidden).
    - **The `?item=` fix (phase 2's open point):** `MontePage`'s `needsFits` redirect sends `/monte?item={id}` to `/?item={id}` instead of `/`; once "{Serve em}" is answered (or "Ver tudo"), the page opens Monte o seu with `?item=` when the item serves the answer, else without it. Tests: an item's ad link on a store with the filter ends in Monte o seu with the item, and the arrival is kept through both redirects.
    - The storefront composition in `web/packages/storefront` gets the foot links so Página da loja's preview shows them (no notice in the preview).
16. **O, orders (migration `/new-migration`, domain, app, HTTP):**
    - **Table `order_ad_sources`** (one row per order at most): `tenant_id`, `order_id` (composite FK), `via` (`store_page` / `lead_form`), `ad_id` (composite FK to `ads`, nullable), `consent_at` (`store_page` only; CHECK), `fbc` (nullable, ≤ 600), `fbc_expires_at`, `stopped_at`, `stopped_by`. RLS `system_or_staff` plus `not_store`, the five cases and the store-page case; the store page writes it only through the place-order store function, which gains the measurement arguments. `audit_row()` with `fbc` dropped (the audit log never keeps a click id). The raw `utm_*` are not stored.
    - **Placing:** `apporder.ForStorefront.Place` takes an optional `order.Measurement` input (consent, fbclid, the ad id parsed from `utm.campaign`, `landedAt`) only when the storefront port says the store measures; `fbc = fb.1.{landedAt ms}.{fbclid}`, `landedAt` older than 7 days drops the click and the ad, a future one is now; the ad must be one of the store's ads (a lookup through a small port to `app/ads`, any status). In the same transaction it enqueues the `Purchase` conversion (outbox) with the request's user agent (≤ 512) and IP (the rate limiter's client IP), which live only in that outbox payload.
    - **"Criar pedido" from an Interessado** with a source ad writes a `lead_form` row with the ad and nothing else (no consent, no fbc, nothing sent).
    - **Reading:** `Order.fromAd` (the ad's current name, through the ads port) and `Order.measurement`, for every role with `order:read`; never in `ClientOrder`, `StoreTracking` or `StorePlacedOrder` (a test reads each client shape and fails on any ad field).
    - **Tests:** the domain's measurement input (fbc format, 7-day drop, future clamp); the store function writes nothing without consent and nothing when the store does not measure; another store's ad id names no ad; RLS cases; handler contract checks.
17. **S, worker and "Parar a medição":**
    - **`ads.Conversion`** built from an input type with no field for a document, a name, an address or items (the compiler keeps the CPF out). `adapter/meta`: `POST /{dataset id}/events` with the store's token, `event_id` = `{order id}:purchase` / `{order id}:payment`, `action_source` `website` (Purchase: `client_user_agent`, `client_ip_address`, `event_source_url` = `https://{slug}.encomendo.com.br/`) or `system_generated` (Pagamento), `em` / `ph` SHA-256 of Meta's normalisation (phase 0's hashing; `ph` with 55), `fbc` as is, `custom_data` `{value, currency: "BRL"}` from cents without floats, `test_event_code` from `META_TEST_EVENT_CODE` (refused outside development).
    - **Events:** `Purchase` enqueued at placing; `Pagamento` enqueued in the transaction that records the order's first payment that counts (staff's "Registrar pagamento" or a paid Asaas attempt), only within 7 days of placing and only while the measurement is not stopped; value = the order's total at that moment. A void later recalls nothing.
    - **The relay:** in the store's system scope; `connected` sends; `needs_reconnect` keeps the message until `event_time` + 7 days (Meta refuses older); `none` (disconnected) or older than 7 days drops it. A sent or dropped `Purchase` clears its payload's user agent and IP. Log lines hold ids only, never a hash, an IP or a click id.
    - **Daily job:** clear `fbc` past `fbc_expires_at` (7 days), or once the order is cancelled or its `Pagamento` was sent.
    - **`stopOrderMeasurement`** (`order:write`; served with `META_ENABLED` off too): drops pending conversions of the order, clears `fbc` and `ad_id`, sets `stopped_at`; history line; removes the `x-unserved` mark. Rate rules as the other order actions.
    - **Fake Meta:** `/events` keeps what it received, so the e2e can check that no CPF, name or address was sent, that `ph` / `em` are hashes, and that a refused consent sends nothing.
18. **S, results and web admin:**
    - **`AdTotals` / `AdSummary`:** `orders` and `ordersValue` counted from `order_ad_sources` joined to orders, cancelled left out, current totals, a period by the order's day in the store's time zone; then make both required in the contract and take them off the "not served yet" list.
    - **Web admin:** the list's "{n} pedidos · R$ {valor}", the ad's "Pedidos" / "Valor dos pedidos" and "No período", the order screen's "Veio do anúncio {nome}" / "Veio do formulário do anúncio {nome}" and "Medição dos anúncios" with "Parar a medição", Configurações › Anúncios' measuring line; desktop and phone (390 × 844), and the Android shell.
    - **e2e:** an ad link with `fbclid` on a store with the filter → "Aceitar" → order → fake Meta got `Purchase` with the hashes and `fbc` and no CPF; "Recusar" → nothing; "Registrar pagamento" → `Pagamento`; "Parar a medição" → nothing more; the ad shows 1 pedido; tracking and Minhas encomendas carry no ad field.
    - **Reviews:** `tenancy-security-reviewer` (store function, RLS, the client shapes, logs), `go-reviewer`, `web-reviewer`.

## Phase 5: Campanhas de WhatsApp (amends rule 8)

The contract is written: `docs/api/openapi.yaml`, tag `campaigns`:
- the WhatsApp account: `startWhatsAppSignup`, `completeWhatsAppSignup`, `getWhatsAppAccount`, `disconnectWhatsApp`;
- templates: `listMessageTemplates`, `createMessageTemplate`, `deleteMessageTemplate`;
- campaigns: `listCampaigns`, `createCampaign`, `previewCampaignAudience`, `getCampaign`, `updateCampaign`, `deleteCampaignDraft`, `sendCampaign`, `cancelCampaign`;
- the aceites: `getCustomerNewsConsent`, `setCustomerNewsConsent`, `getLeadNewsConsent`, `setLeadNewsConsent`.

It also adds `asksWhatsappNews` on `StorePage`, `whatsappNews` on `StoreOrderRequest`, the WhatsApp changes of `receiveMetaWebhook` and six problem codes. Each new operation is marked `x-unserved` with the step below that serves it; the new fields of served operations are listed as not served yet in the contract's "Operations not served yet". Each step removes its marks and its entries there. The screens and texts are in `docs/product/design-document.md`, "Campanhas de WhatsApp (phase 5)"; the decisions in ADR 0043, "Phase 5, decided while writing the contract".

**Gate (before production):** the four open points at the end of that ADR section go to the user and the lawyer. Until they answer, `META_WHATSAPP_CONFIG_ID` stays empty in production, so nothing of phase 5 is served there.

19. **O, rule 8, schema and domain:**
    - **Docs:** `CLAUDE.md` rule 8 is amended with the contract (done). `docs/architecture.md` rule 9 and its notify section say the same: `wa.me` everywhere, except campaigns through the Marketing Messages API.
    - **Config:** `META_WHATSAPP_COEXISTENCE` (offer coexistence in Embedded Signup) and `WHATSAPP_MARKETING_RATE_CENTS` (32; refused when not positive). Campaigns are served only with `META_ENABLED` and `META_WHATSAPP_CONFIG_ID`.
    - **Migration 0039 (`/new-migration`), from `meta-ads-schema.sql` plus what the contract added:**
      - **`whatsapp_accounts`:** one row per store. `waba_id` and `phone_number_id` are unique across stores, and the token is sealed (`token_ciphertext` / `token_key_id`). It keeps `display_name`, `name_status`, `quality`, `messaging_limit` (null = none), `billing_ready` (null = unknown), `coexistence`, `checked_at`, `connected_by`, `version`, and the state `connected` / `needs_reconnect` (a disconnect deletes the row).
      - **`consents`:**
        - append-only, with `given_by` (staff), `order_id` (finalizar) and `lead_id` (lead_form) matching the source (CHECK), and `closed_by`;
        - close sources `reply_stop`, `staff`, `whatsapp_stop`, `erased`;
        - a trigger allows only the close columns to be written, once; at most one open aceite per number (partial unique index);
        - the store page inserts its `finalizar` row through an insert policy tied to its new order (`store_order_is_new`, as `order_ad_sources` in 0038), and reads nothing;
        - backfill: one `lead_form` aceite per phone from the newest non-erased `lead_entries` row with `opt_in = true`.
      - **`message_templates`:**
        - `name` (60) and `meta_name` (unique per store);
        - the button: `button_label`, `button_target_kind` / `button_target_id` and `button_url`; the target trigger checks it is an item or kit of the same store, as `ads`;
        - `waba_id` (the account it was made in), status with `disabled`, `rejection_reason`, `meta_id`, `created_by`, `deleted_at`.
      - **`campaigns`:** `rate_cents` (fixed at the send), `issue`, `next_send_at`, `cancel_reason`, `started_by`, `cancelled_by`. A partial unique index allows one `sending` per store.
      - **`campaign_recipients`:**
        - states `queued` / `claimed` / `sent` / `delivered` / `read` / `failed` / `not_sent`, with `failure_kind` (`not_on_whatsapp`, `stopped_offers`, `meta_limit`, `other`), `claimed_at`, `sent_at` and `message_id` (unique per store);
        - `phone` and `first_name` are nullable only with `erased_at` set (CHECK), for the erasure 30 days after the end.
      - **`meta_events`:** the kinds `message_status`, `template_status`, `stop` and `quality`, and `meta_webhook_event()` finding the store from `waba_id` in `whatsapp_accounts`. A `stop` holds the sender's number and the message id; the others hold ids only.
      - **RLS** `system_or_staff` plus `not_store` on every new table, the five cases each, and the store-page case (plus the `consents` insert case).
      - **Audit:** `audit_row()` on `whatsapp_accounts` (token dropped), `consents` (phone dropped), `message_templates` and `campaigns`; none on `campaign_recipients`.
    - **Domain (`domain/campaigns`; the phase 0 sketch changes):**
      - `TemplateStatus` gains `disabled` (final; reached from `approved` or `paused`).
      - `Template`: a display name, `MetaName(id)` built from it, the start/end rule for `{{1}}`, the fixed footer `Footer`, and a button with a target.
      - `Consent`: the new close sources and given-by / order / lead.
      - `Campaign`: cancel reasons, `issue`, the rate.
      - Recipient states and their moves.
      - `FirstName(name)`, `IsStopWord(text)` (trim, case, accents) and `PhoneMatches(stored, waID)`, which handles the ninth digit.
      - Every pt-BR message comes from the contract.
20. **O, connecting the WhatsApp, the webhook and the worker's events:**
    - **`adapter/meta` (WhatsApp):**
      - exchange the code; check `debug_token`'s granular scopes for the WhatsApp account; read the number (display number, verified name, name status, quality, limit) and what Meta says of billing;
      - register the number when Meta asks (a random PIN, sealed with `META_TOKEN_KEYS`), and subscribe the app (`subscribed_apps`);
      - create, find by name and delete templates; send through `POST /{phone_number_id}/marketing_messages`;
      - map Meta's errors to "not on WhatsApp", "stopped offers", "per-person limit", "daily limit", "reconnect", "billing" and "busy";
      - log ids only.
    - **`metafake`:**
      - an Embedded Signup page that posts `WA_EMBEDDED_SIGNUP` to its opener; WhatsApp accounts and numbers (one with coexistence, one without, one without billing);
      - templates with a review fired from `/dev`, and the send recording what it got;
      - signed status, template, quality and inbound stop webhooks from `/dev`.
    - **App and HTTP:**
      - `startWhatsAppSignup`, `completeWhatsAppSignup`, `getWhatsAppAccount` and `disconnectWhatsApp`, with `ads:connect` read again on complete;
      - the token refused by Meta turns the account `needs_reconnect` only if it is still the token refused;
      - disconnect cancels a `sending` campaign;
      - rate rule `whatsapp-signup` (as `meta-callback`).
    - **Web admin:**
      - load Meta's SDK only on the Dono's click; the admin's CSP allows `connect.facebook.net` (script) and `*.facebook.com` (frame, popup) — nothing on the store app;
      - Configurações › Anúncios, "WhatsApp para campanhas", with every text of the design document; the shell shows the browser line.
    - **Webhook:** `receiveMetaWebhook` reads `object: whatsapp_business_account`. A stop is decided in the handler (`IsStopWord` on text and button replies), and nothing else of an incoming message is stored.
    - **The worker applies the events** in the store's system scope:
      - template status (approved, rejected with the reason, paused, disabled → cancel the campaigns using it);
      - message status (recipient state, failure kind; `stopped_offers` closes the aceite as `whatsapp_stop`);
      - stop (close the open aceite as `reply_stop`, matching the ninth digit);
      - quality (read the account again).
    - A daily read of every connected account.
21. **S, the aceites:**
    - **App:** read and change by customer or Interessado (by its phone), `order:read` / `order:write`; idempotent; history newest 50.
    - **Store page:**
      - `getStorePage` answers `asksWhatsappNews`, and the page cache is dropped on connect and disconnect;
      - `placeStoreOrder` takes `whatsappNews` and opens the aceite in the order's transaction, ignored when the store does not ask;
      - the store app's Finalizar shows the unchecked box and its hint;
      - unit tests: the box only with `asksWhatsappNews`; never checked by default.
    - **Lead forms:** the worker's lead transaction opens a `lead_form` aceite when the entry's opt-in is yes.
    - **Erasure:** `anonymizeLead` and the 12-month job close the open aceite of the number as `erased`; "Apagar dados" gains its confirmation line.
    - **Web admin:** the "Novidades pelo WhatsApp" section in the customer drawer and on the Interessado's page, with "Ver histórico"; desktop and phone (390 × 844), and the shell.
    - **e2e:**
      - checked box → aceite with the order;
      - unchecked → none, and an open one stays open;
      - a signed fake stop closes it, also for a 12-digit `wa_id`;
      - staff mark and stop;
      - another store never sees it;
      - `ClientOrder`, tracking and `StorePlacedOrder` carry nothing of it.
22. **S, modelos de mensagem:**
    - **App and HTTP:**
      - list, create and delete; create takes an `Idempotency-Key`, and a retry looks the template up by name first;
      - the button URL comes from the ads link builder, without `utm_*`, and needs the page and the target published;
      - delete is best effort at Meta, refused with `template_in_use`;
      - `otherAccount` compares the template's `waba_id` with the account now;
      - `ads:manage` writes, `ads:read` reads.
    - **Web admin:** the "Modelos de mensagem" section, the "Novo modelo" drawer with "Inserir primeiro nome", "Como a pessoa vê" and the statuses; desktop and phone, and the shell.
23. **S, campaigns:**
    - **Audience query** (one place, used by the preview and the send): open aceites joined to customers (with orders placed in N days, not cancelled) and to Interessados (status, not erased) by phone; one row per number; the first name; minus the numbers with a recipient `sent` / `delivered` / `read` in the last 7 days.
    - **Use cases:** preview, create, update, delete draft. Send runs in one transaction: recount, compare to `expectedRecipients`, one sending per store, the template approved and of the current account, the account `connected` and not missing billing or name, then the recipients rows and the rate. Then cancel.
    - **The worker's sender:**
      - every `OUTBOX_INTERVAL`, per store with a `sending` campaign, between 9h and 20h in the store's time zone, up to the messaging limit in the last 24 hours;
      - claims a recipient (`claimed`, never claimed twice), checks its aceite (`not_sent` if closed), sends, and saves `sent` with Meta's id. A claim with no answer becomes `failed` / `other` and is never retried;
      - reconnect, billing and paused template set `issue` and wait; the daily limit and the hours set `next_send_at`;
      - the campaign is `sent` when nothing is queued;
      - erases recipients' phones and names 30 days after the end.
    - **Results:** counts from the recipients; `stops` = aceites closed `reply_stop` within 7 days after the recipient's `sent_at`.
    - **Web admin:** the "Campanhas de WhatsApp" tab, the list, "Nova campanha" with the live count and cost, the confirmation, and the campaign's page with results; desktop and phone (390 × 844), and the shell.
    - **e2e:**
      - template approved by the fake → campaign → send → fake statuses → results;
      - a stop after the send counts in "Pediram para parar";
      - a second campaign within 7 days skips the first one's people;
      - `audience_changed` when an aceite closes between the preview and the send;
      - cancel leaves `notSent`;
      - another store sees nothing; no answer lists a number.
    - **Reviews:** `tenancy-security-reviewer` (the store page's aceite insert, the WhatsApp webhook and definer function, RLS, tokens, the SDK and CSP, logs), `go-reviewer`, `web-reviewer`.

## Phase 6: hardening and the real Meta

24. **O, reviews:** `tenancy-security-reviewer` on every phase (tokens, webhooks, RLS, consent, hashing), plus `go-reviewer` and `web-reviewer`.
25. **O, the real Meta in Development mode** with the user's own Page, ad account and WhatsApp test number:
    - confirm the action names, the minimum budgets, the city search, the leads and the template flow;
    - record the answers in `adapter/meta/assumptions.go`, as `melhorenvio` does.
26. **S, docs:** the design document's screens and texts, `docs/architecture.md`, the glossary, and the App Review script (one recording per permission).

## Open points for the user

- ~~**The lead form's privacy link (phase 2).**~~ Answered 2026-12-04: Encomendo serves `{slug}.encomendo.com.br/privacidade` with the approved text, and the store may use its own link (phase 3, step 13).

- Confirm the names: "Anúncios", "Interessados", "Campanhas de WhatsApp", and the three kinds "Visitar a página", "Conversar no WhatsApp", "Formulário".
- One PR per phase, and whether Claude may merge them.
- Which phases first. Recommended: 1 → 2 → 3 → 4 → 5. WhatsApp campaigns are last because they need Tech Provider status at Meta.
