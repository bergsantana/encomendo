# ADR 0043: Anúncios na Meta, Interessados e Campanhas de WhatsApp

Status: Accepted (2026-12-04).
- The table of answers is the user's (2026-12-04).
- On 2026-12-04 the user also approved the names below, one PR per phase, and Claude merging each phase once CI and the reviews pass.
- The facts about Meta come from `docs/plans/meta-ads-research.md` (read 2026-12-04, with links).

This ADR amends **rule 8** of `CLAUDE.md` ("WhatsApp through `wa.me` links only"), for marketing campaigns only.

## Context

Small stores sell on Instagram and Facebook. Systems for other niches (dental clinics, for one) offer four kinds of Meta advertising:
1. paid ads shown to a chosen audience;
2. ads that open a WhatsApp conversation;
3. ads with a Meta form whose contacts flow into the system;
4. WhatsApp message campaigns to contacts the business already has.

In Encomendo the thing advertised is the store page and its catalog: an item, a kit, or "Monte o seu".

## Decision

### The user's answers (2026-12-04)

| # | Question | Answer |
| --- | --- | --- |
| 1 | Which kinds in the first version | **All four**: paid targeted ad, ad that opens WhatsApp, ad with a form (Lead Ads), WhatsApp message campaign |
| 2 | How deep | **Encomendo creates and tracks** ads. The store picks the item or kit, photo, text, daily budget, region and duration in Encomendo; it can pause and resume; it sees spend, reach, clicks, conversations and contacts |
| 3 | Who | **The Dono connects** the store's Meta account. **The Dono and the Admin** create, pause and change budgets. The other roles read the results |
| 4 | Rule 8 | **The paid WhatsApp API is allowed for marketing campaigns only.** Order notices, the supplier message and the tracking code stay `wa.me` links |
| 5 | Opt-in | "Quero receber novidades da loja pelo WhatsApp", **unchecked**, at the store page's Finalizar; staff may also mark it in Clientes when the client asks. We keep when and where it was given; every message lets the person stop |
| 6 | Form contacts | A new list, **"Interessados"**, not Clientes (a customer needs a CPF or CNPJ since ADR 0042) |
| 7 | Measuring orders | **Conversions API only, no Pixel script** on the store page. The Pixel would run Meta's code beside the Finalizar CPF field and the login shared across `*.encomendo.com.br` |
| 8 | Consent for measuring | A notice ("Aceitar" / "Recusar") **only in stores connected to Meta**; nothing goes to Meta without "Aceitar" |
| 9 | Who pays Meta | **The store, directly**: its own ad account and its own WhatsApp account. Encomendo takes no fee |
| 10 | Meta app | Encomendo's Meta Business is **verified**. The app, App Review and WhatsApp Tech Provider status are still to do |

### Names (approved 2026-12-04)

| UI (pt-BR) | Code |
| --- | --- |
| Anúncios (menu); anúncio | the `ads` context; `ads.Ad`: one Encomendo ad backed by Meta's campaign, ad set, creative and ad |
| Tipo do anúncio: Visitar a página / Conversar no WhatsApp / Formulário | `ads.Kind`: `traffic` / `whatsapp` / `lead_form` |
| Orçamento por dia, Duração, Região (cidade e raio) | `ads.Budget` (cents per day), `ads.Schedule`, `ads.Area` |
| Conectar a Meta | `ads.Connection`: the Meta business, Page, ad account and dataset chosen by the Dono |
| Resultados: Gasto, Alcance, Cliques, Conversas, Contatos | `ads.Results` (daily insights) |
| Interessados; interessado; Novo / Em conversa / Virou pedido / Perdido | the `leads` context; `leads.Lead` and `leads.Status` (`new` / `talking` / `converted` / `lost`) |
| Campanhas de WhatsApp; campanha; modelo de mensagem | the `campaigns` context; `campaigns.Campaign`, `campaigns.Template` |
| Conectar o WhatsApp | `campaigns.WhatsAppAccount`, set up through Meta's Embedded Signup |
| Aceite de novidades (opt-in), "Parar" | `campaigns.Consent`, kept per store and phone, with its source and time; an opt-out closes it |
| Aviso de medição (Aceitar / Recusar) | `ads.MeasurementConsent` on a store page order; a `ads.Conversion` is sent only with it |

### What each kind is in Meta's terms

| Kind | Campaign objective | Ad set | Creative |
| --- | --- | --- | --- |
| `traffic`: Visitar a página | `OUTCOME_TRAFFIC` | `optimization_goal=LINK_CLICKS`, `billing_event=IMPRESSIONS` | `link_data.link` = the item's or kit's store page URL, with `utm_*` and Meta's `fbclid` |
| `whatsapp`: Conversar no WhatsApp | `OUTCOME_ENGAGEMENT` | `destination_type=WHATSAPP`, `optimization_goal=CONVERSATIONS`, `promoted_object.page_id` | `call_to_action.type=WHATSAPP_MESSAGE`, `page_welcome_message` |
| `lead_form`: Formulário | `OUTCOME_LEADS` | `destination_type=ON_AD`, `optimization_goal=LEAD_GENERATION` | `call_to_action.value.lead_gen_form_id`, form made with `POST /{page}/leadgen_forms` |

- **Every object is created PAUSED, then the ad is switched on.** Each create carries `X-Client-Idempotent-Key` from our own row id, so a retry never makes a second campaign.
- **Every campaign carries `special_ad_categories=[]`.** It also turns Meta's v27 automatic expansions off: device (`targeting_automation.individual_setting.device=0`) and product extensions (`OPT_OUT`). The store asked for one item to a chosen region, and it gets exactly that.
- **The budget** is in centavos, which is Meta's minor unit for BRL. The minimum is read from `GET /act_{id}/minimum_budgets`, never hard-coded. A budget may change 4 times per hour.
- **The area** is a city with a radius in kilometres (`geo_locations.custom_locations` or `cities` with a radius). The city key comes from Meta's targeting search. The store's own city is the default.
- **The photo** comes from the item's or kit's photos (storage) and is uploaded once per ad (`adimages`, `image_hash`). The text is the store's, checked for length. Meta reviews every ad: it shows "Em análise" until Meta approves it.
- **Results** are polled by the worker (`/insights`, daily rows for the ad):
  - Gasto = `spend`;
  - Alcance = `reach`;
  - Cliques = `clicks`;
  - Conversas = `onsite_conversion.messaging_conversation_started_7d`;
  - Contatos = `lead`.
  - The action names are checked against live answers during the sandbox step.
- The Graph API version is pinned in config (`META_API_VERSION`, v27.0 today) and bumped yearly.

### Connecting

- **Login:** Facebook Login for Business with a configuration (`config_id`) that asks for:
  - `ads_management`, `ads_read`, `business_management`;
  - `pages_show_list`, `pages_read_engagement`, `pages_manage_ads`, `pages_manage_metadata`;
  - `leads_retrieval`.
- **Token:** Meta answers a Business Integration System User token, bound to the store's own business, not to a person.
  - It is sealed like the Melhor Envio tokens: `adapter/secretbox`, a new key ring `META_TOKEN_KEYS`, bound to the store.
  - It never reaches a response, a log or the audit log.
  - The OAuth callback reuses the Melhor Envio pattern: a single-use `state`, a `__Host-` binding cookie, and the Dono's role read again.
- **What the Dono picks:** the Page, the ad account (in BRL) and the dataset (Meta still needs a dataset id for the Conversions API without the Pixel). The store's WhatsApp number is linked to the Page in Meta, for the WhatsApp ads.
- **Lead webhook:** on connect, Encomendo subscribes the Page to `leadgen` (`POST /{page}/subscribed_apps`).
- **In the Android shell (rule 6):** Facebook refuses its login inside an embedded WebView, so the shell gets no exception like Melhor Envio's (ADR 0038, A21). The Dono connects Meta once from a browser; in the shell, "Conectar a Meta" is replaced by "Para conectar a Meta, abra o Encomendo no navegador." Everything else in Anúncios works in the shell.
- **Disconnect:** "Desconectar" revokes and forgets the token. Running ads stay in Meta, and the screen says so.

### Interessados (the leads context)

- **The webhook:** `POST /api/v1/webhooks/meta`.
  - The `X-Hub-Signature-256` signature is checked with the app secret, and Meta's GET challenge is answered.
  - The leadgen change (`leadgen_id`, `page_id`, `form_id`, `ad_id`) is stored as an event, as the Melhor Envio webhook does: a definer function owned by a new role `encomendo_meta_fn` finds the store from the `page_id`.
  - The worker reads the lead (`GET /{leadgen_id}`) at once, because Meta keeps leads for a limited time, and makes an `Interessado`.
- **The Interessado:** name, WhatsApp phone, optional email and the form's answers, with the ad it came from. The form asks name and phone, plus the optional opt-in question of answer 5.
- **Statuses:** Novo, Em conversa, Virou pedido, Perdido.
- **Actions:**
  - "Chamar no WhatsApp" is a `wa.me` link, under rule 8 as it stands.
  - "Criar pedido" opens Novo pedido with the name and phone. The CPF or CNPJ is asked there (ADR 0042), and the order marks the Interessado "Virou pedido".
- **Who may change them:** staff with `order:write`. Viewers read.
- **Never on the store page.** Interessados are staff data, behind RLS like customers.

### Campanhas de WhatsApp (amends rule 8)

- **Rule 8 now reads:** "WhatsApp through `wa.me` links only, except marketing campaigns (ADR 0043), which use Meta's Marketing Messages API on the store's own WhatsApp account. No other message is sent through a paid API."
- **Connecting:**
  - Meta's Embedded Signup (v4) for a Tech Provider: the store connects its own WhatsApp Business account and adds its own payment method in Meta.
  - Where Meta offers "coexistence" (Brazil to be confirmed), the store keeps using the WhatsApp Business app on the same number.
  - The business token is sealed with `META_TOKEN_KEYS`.
- **Sending:** `POST /{phone_number_id}/marketing_messages` (the Marketing Messages API). The plain Cloud API stops sending marketing messages on 2027-10-13, so it is not used for this.
- **Modelos:** the store writes the text with `{{1}}` for the first name and optionally a button to the store page. Encomendo creates it as a MARKETING template and shows Meta's review ("Em análise", "Aprovado", "Recusado") from the template-status webhook.
- **Who receives:** only people with an open `campaigns.Consent` for this store, whether customers or Interessados.
  - Consent comes from the Finalizar checkbox, from staff in Clientes, or from the lead form's opt-in question, each with its source and time.
  - An opt-out closes it: a "Parar" reply seen on the messages webhook, or staff in Clientes.
- **Sending a campaign:**
  - the Dono or the Admin picks a template and an audience: all consented, customers with an order in the last N days, or Interessados by status;
  - Encomendo shows the count and the estimated cost, R$ per delivered message from Meta's rate card in config;
  - the worker sends at Meta's limits (250 people per 24 h until the store's business is verified).
- **Results:** sent, delivered, read and failed per campaign, from the status webhook.
- **The cost** is charged by Meta to the store's WhatsApp account, never to Encomendo.

### Measuring orders (Conversions API, no Pixel)

- **The notice:** a store connected to Meta shows, on the first visit, "Usamos dados da sua visita e do seu pedido para medir os anúncios desta loja na Meta." with "Aceitar" and "Recusar". The answer is kept in the browser for that store; there is no Meta script.
- **What is kept with an order:** with "Aceitar", the store page keeps the `fbclid` of the arrival (as `fbc`) and the ad's `utm_*`, and sends them with "Fazer pedido". The order stores them with the consent.
- **What is sent:** the worker sends `Purchase` (order placed, `value` = total in BRL) and, when paid, a second event.
  - Each event carries `event_id` = the order's id plus the event, `action_source=website` and the client's user agent and IP.
  - The email and phone are hashed (SHA-256 of the normalised value), and `fbc` goes as is.
  - Without consent nothing is sent.
- **The CPF or CNPJ never goes to Meta.** No Meta script ever runs on the store page.
- **What the store sees:** in Anúncios, "Pedidos" and "Valor dos pedidos" per ad, from our own orders (`utm` and `fbc`), not from Meta.

### Permissions

| Permission | Roles | Allows |
| --- | --- | --- |
| `ads:connect` | owner | Conectar / Desconectar a Meta and the WhatsApp account |
| `ads:manage` | owner, admin | Create, pause, resume and change ads; create templates; send campaigns |
| `ads:read` | owner, admin, staff, viewer | Anúncios and campaign results |
| `order:write` | (as today) | Change an Interessado's status, "Criar pedido" |

### Security

- **Rule 7:** no ad spend or results on the store page; the store page carries only the consent notice.
- **Tokens:** `META_TOKEN_KEYS` is its own key ring, the development key is refused outside development, and the sealed columns are named `*_ciphertext` / `*_key_id` (dropped from the audit log).
- **Webhooks:** signatures checked against the raw body; events stored by a definer function that finds the store from the Page or WhatsApp account id, in an empty scope; the worker applies them in the store's own scope.
- **RLS on every new table**, staff-only (the ADR 0024 sixth case: the store page reads none), with the five cases per table.
- **Hashing for Meta** uses Meta's normalisation, and the raw values never leave the server unhashed.

### Feature switch and fakes

- `META_ENABLED` is off by default, like `MELHOR_ENVIO_ENABLED`.
- A local fake, `cmd/fakemeta` (`adapter/meta/metafake`), answers the Graph calls, the OAuth dialog, Embedded Signup, insights and webhooks. Dev and e2e run against it, as with `mefake` and `fakeasaas`.
- Until App Review passes, the user can test the real Meta in the app's Development mode with their own Page and ad account: Meta allows an app's own roles to use it before review.

## What the user must do at Meta (lead times)

1. Create the Meta app under Encomendo's verified business portfolio, separate from any store's portfolio.
2. Configure Facebook Login for Business (one configuration for ads and leads, one for WhatsApp).
3. Apply for App Review and Advanced access for the permissions above, with one screen recording per permission and a public privacy policy. Plan for 2 to 4 weeks. The Marketing API access tier also needs 500 or more real calls.
4. Become a WhatsApp Tech Provider (access verification, App Review, then "Yes, I'm a Tech Provider"); plan for 1 to 3 weeks. Accept the Marketing Messages API terms.
5. Check the Brazil marketing rate on Meta's rate card (about R$ 0,32 per message, from a third party).

## Consequences

- A store can run its Instagram and Facebook ads from Encomendo and see what they brought, without a marketing agency.
- Form contacts become a work list, and a store can send campaigns to clients who asked for them.
- Encomendo now sends WhatsApp messages through a paid API, but only campaigns, only to consented people, and paid by the store.
- New personal data (Interessados, consents, hashed events) and new secrets (Meta tokens) to protect.
- Meta's approval is outside our control and gates the launch, not the build.

## Alternatives considered

- **Only read results; create ads in Meta's Ads Manager:** less to build, but the user chose to create in Encomendo (answer 2).
- **The Meta Pixel on the store page:** more precise, but it runs third-party code beside the CPF field and the shared login (answer 7).
- **Campaigns by `wa.me` one by one:** no cost and no rule change, but the user chose the paid API for campaigns (answer 4).
- **The plain Cloud API for campaigns:** it stops sending marketing messages on 2027-10-13, so the Marketing Messages API is used.

## Decided during the build

### Phase 1 (2026-12-04)

- **`meta_connections` uses `system_or_staff` RLS**, plus a restrictive `not_store` policy. From phase 2 the worker reads the token in the store's own system scope. The store page and a scope with no user still read nothing (tested).
- **One Page per store.** A unique index on `page_id` makes phase 3's lookup from a lead's `page_id` safe: no store can receive another store's leads. A second store picking the same Page gets "Esta página já está conectada a outra loja do Encomendo." on `pageId`.
- **A new login forgets the earlier picks**, and the connection goes back to `choosing`.
- **A token Meta refuses or that expired reads as `needs_reconnect`.** The connection is marked only if it still holds the token that was refused, so a newer login is never undone. The API answers `409 meta_not_connected`, never a 401, which would sign the staff member out.
- **Meta refusing a request it understood** is `422 provider_refused`: "A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo."
- **A connection row starts at version 0 and is only inserted there.** A "Salvar" racing "Desconectar" gets a conflict and can never bring the token back.
- **Datasets are listed for every ad account, once each.** The Conversions API does not need a dataset to belong to the chosen account.
- **Rate limit:** the OAuth callback has the rule `meta-callback`, 30 per 10 minutes per IP, like `shipping-callback`.
- **Graph client:**
  - the token goes in the `Authorization` header with `appsecret_proof`;
  - redirects are never followed;
  - reads, and creates that carry `X-Client-Idempotent-Key`, are retried once;
  - Meta's error codes map to "reconnect" (190, 102, 10, 200–299), "busy" (80000, 80003, 80004, 80014, 4, 17, 32, 613) and "unavailable" (1, 2, transient, 5xx).
- **The fake Meta** (`cmd/fakemeta`, compose profile `ads`) checks `appsecret_proof` on every call. Each new business there gets one BRL and one USD ad account, so the "not in reais" path can be tried.
- **`META_WHATSAPP_CONFIG_ID`** is read from phase 5, not before.


### Phase 2 (2026-12-04, contract)

- **A create Meta refuses or does not answer keeps a draft** ("Rascunho"), named in the problem's `references`. `submitAd` ("Enviar para a Meta") resumes the chain with the same per-step `X-Client-Idempotent-Key`s, so nothing is made twice at Meta; `discardAdDraft` ("Excluir rascunho") deletes the PAUSED objects at Meta, best effort. Both are POST actions with `version` in the body, like pause, resume and end.
- **Pausar and Retomar switch the campaign; Encerrar archives it** (`ARCHIVED`), so an ended ad can never spend again and its results stay readable. Meta is changed first and the ad saved only once Meta answered.
- **The worker also moves an ad:** an approval, a rejection, a pause or delete made in Meta's Ads Manager, and the end the day after `schedule.end`. It flags an approved ad Meta does not deliver because of the ad account (`issue`: `billing`, `account_disabled`).
- **The planned total comes from the server** ("Até R$ {total} em {n} dias", `AdBudgetPlan`), because prices are the backend's: `getAdMinimumBudget` answers it with the minimum when the form gives the dates. Meta's minimum is kept at most 10 minutes per ad account, so the form may ask as the store types.
- **The budget limit is `409 budget_change_limit`** with `retryAt` ("A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às {hora}."). Meta refusing for the same limit, after a change made in Ads Manager, answers the same. A conflict and not a 429: the store's own state refuses it, not a rate of calls.
- **`meta_not_connected` also covers a connection still `choosing`** ("Termine de conectar a Meta em Configurações › Anúncios."). Listing and reading ads work in any connection state.
- **The photo** is one of the target item's or kit's own photos, or the store page's cover; "Monte o seu" and the page use the cover only. A WebP photo goes to Meta as JPEG.
- **The area's default** is the store's city from Configurações › Envio › Endereço de envio, matched in Meta's search (`searchMetaCities` without `q`), with a 10 km radius. The city's name and region are kept as the picker showed them; only the key goes to Meta. The centre point the domain allows is not in the API yet.
- **The texts** are Encomendo's limits, under Meta's: text 500, headline 40 (`traffic` only, optional), welcome message 300 (`whatsapp` only, required). Meta's real limits are checked in phase 6.
- **Results:**
  - days are the ad account's days at Meta, shown as Meta gives them;
  - a period is at most 90 days, the last 30 by default;
  - reach is never summed: a period's totals carry none, and the ad's whole-life reach is Meta's own count, read with the days;
  - the list shows the kind's key result (Cliques, Conversas or Contatos).
- **Meta's rejection reason is shown as Meta wrote it** (asked in pt-BR), as "Recusado pela Meta: {motivo}": the store needs it to fix the next ad. Every other Meta refusal still hides Meta's text (`provider_refused`).
- **A `traffic` ad needs the store page published** (`409 store_not_published`) and its item or kit published there; WhatsApp and form ads link nowhere, so they don't.

### The privacy page (the user's answer, 2026-12-04)

- Meta requires a privacy policy link on every lead form, and stores rarely have one. **Encomendo serves one per store at `{slug}.encomendo.com.br/privacidade`**: a standard text written by Encomendo and reviewed by the user, saying what the form collects, what for, and how to ask for deletion. A store may put its own link in its place.
- It ships in phase 3, with Interessados, before any Formulário ad goes to the real Meta. Until then, `META_ENABLED` stays off in production, and the Meta app has not passed App Review.

### Phase 2, decided while building

- **The ad's link:**
  - an item's ad links to `/monte?item={id}`, because the store page has no item route, and Monte o seu opens with the item chosen;
  - a kit's ad links to `/kits/{id}`, "Monte o seu" to `/monte` and the page to `/`;
  - every link carries `utm_source=meta&utm_medium=paid&utm_campaign={ad id}`.
- **"Today"** ("Gasto hoje", the default period, the wizard's start date) is the store's day in its own time zone; the server checks the start again.
- **Retomar** turns the ad, the ad set and the campaign back on, because any of them may have been paused in Ads Manager.
- **WebP photos** are converted to JPEG with `golang.org/x/image`, because the standard library has no WebP decoder. The declared size is checked before decoding, so a small file cannot force a huge decode.
- **Ads for a "Preço sob consulta" item** are allowed: the ad leads to the page, where "Consultar produto" opens WhatsApp.
- **Statuses on screen:**
  - Rascunho: neutral;
  - Em análise: waiting;
  - Ativo: ready;
  - Pausado: planned;
  - Encerrado: delivered;
  - Recusado: alert.
  - Each always shows icon and word.
- **Open for phase 4:** a store with the "Qual a sua moto?" filter sends `/monte` to `/` first, so an item's ad lands without the item open. Phase 4 handles the ad's arrival (consent, `fbclid`, `utm_*`) and keeps the item through that redirect.
- **Open until phase 6:**
  - Meta's exact error subcode for the hourly budget limit;
  - reading old ads after the Dono switches to another ad account (the worker logs an error and changes nothing).

### Phase 3 and later: the user's answers (2026-12-04)

- **The privacy notice** (`docs/product/privacy-notice.md`) was approved by the user's lawyer as written.
- **Retention:** an Interessado that never became an order is **anonymised** 12 months after its last update, by a daily job. The name, phone, email and answers are erased; the source ad, the dates and the status stay for counting.
- **One Interessado per phone per store.** A new form from the same WhatsApp joins its history, and a Perdido goes back to Novo.
- **A new Interessado** shows in Hoje ("Precisa de você") and sends an email to the members with "Avisos por e-mail" on, as a store page order does.
- **"Novo interessado":** staff with `order:write` can add one by hand (a direct on Instagram, WhatsApp, the counter), with the source "Cadastrado pela equipe". The same retention applies.
- **WhatsApp campaigns** (phase 5): a person who received a campaign in the last 7 days is left out of the next one, and the screen says how many were skipped.
- **Terms of use for the stores**, with the LGPD operator clause, are drafted in parallel for the lawyer (`docs/product/store-terms.md`). They are not shown in the app until the user approves them.

### Phase 3, decided while writing the contract (2026-12-04)

- **Reading and changing:** `order:read` reads Interessados (every role); `order:write` adds, corrects, moves and notes them, and makes "Criar pedido". **"Apagar dados" needs `order:manage`** (Dono, Admin): it cannot be undone. The routes, like the rest of Meta, answer `404` while `META_ENABLED` is off, manual Interessados included.
- **"Apagar dados" exists** because the approved notice promises erasure on request (LGPD, art. 18). It does at once what the 12-month job does, for any status. **"Corrigir dados"** (name and e-mail) exists for the same reason; the WhatsApp is the Interessado's identity in the store and never changes.
- **What erasure removes:** the name, WhatsApp, e-mail, the forms' answers and opt-in, and the notes' text. The status, dates, source ad and order link stay. The audit log never holds the personal fields, so the erasure leaves no copy there. An erased number may come back later as a new Interessado.
- **"Virou pedido" is never erased by the job**, since the person is then a customer. Staff may still erase it on request.
- **A new form:** it joins the Interessado with that WhatsApp and sets the name, and the e-mail when given, to what the person typed. Only a "Perdido" goes back to "Novo" (the user's answer); "Novo", "Em conversa" and "Virou pedido" keep their status and come back to the top of the list, which is ordered by the latest activity.
- **Moves:** staff never choose "Novo". "Perdido" goes back to "Em conversa" by hand, or to "Virou pedido" through "Criar pedido". "Virou pedido" by hand is allowed (an order made without "Criar pedido"), is final, and links no order.
- **"Criar pedido"** is `leadId` on `CreateOrderRequest`: the order and the move to "Virou pedido" are one transaction. An Interessado already "Virou pedido" keeps its first order. An erased or unknown one is `400` on `leadId`. The customer still comes from `customerId` or `newCustomer`, with its CPF or CNPJ.
- **"Chamar no WhatsApp"** is a server-built `wa.me` link (rule 8) and never changes the status: the server cannot know a message was sent. The page offers "Marcar como Em conversa" after it.
- **Hoje** gets one entry with the count of "Novo", from its own `getLeadsToday` (`order:write`, like `getPurchasingToday`), not a `NeedKind`, because a need is an order's.
- **The staff e-mail** goes only when an Interessado arrives by a form or a form brings a "Perdido" back to "Novo", never for one staff added. It never carries the person's data, like the store order e-mail. **It has its own switch**, "Avisar quando chegar um novo interessado", so a store that runs a form ad does not flood a member who wanted only order e-mails; existing members start with the value of their store order switch.
- **A form of an ad made outside Encomendo** on the same Page still makes an Interessado, as "Formulário da Meta" with no source ad: the Page's `leadgen` subscription delivers every form of the Page.
- **The opt-in answer** is kept with the form's entry in phase 3; phase 5 opens `campaigns.Consent` from those entries.
- **One webhook route** for every Meta object, `/api/v1/webhooks/meta`; fields other than `leadgen` are answered `200` and dropped until phase 5. The body may be 1 MB, because Meta batches up to 1000 changes.
- **The privacy notice's data** come from a public store route, `getStorePrivacy`, served for unpublished stores too and for every store while `META_ENABLED` is on. The CNPJ is the "Endereço de envio" document only when its kind is CNPJ; a CPF is never shown. The e-mail is the one in Página da loja › Rodapé. The store page does not link to the notice until phase 4's measuring notice.
- **The store's own privacy link** lives in its own settings row (`ads_settings`), not on the Meta connection, so connecting and disconnecting never touch it. It is fixed in a Meta form when the form is made: a change applies to the next "Formulário" ads only. Without its own link, a store needs a WhatsApp number to make a "Formulário" ad, because the notice shows it.
- **The problem code `lead_anonymized`** refuses a change to an erased Interessado; a manual Interessado with a WhatsApp already taken is `409 phone_taken` with the existing one in `references`.

### Phase 3, decided while building

- **The schema:**
  - Migration 0036 adds `ads_settings` and `store_privacy()`. It also adds two generated columns, `shipping_settings.origin_cnpj` and `storefronts.footer_email`; the store-function role reads only these, so no store function can ever read a CPF or the whole footer.
  - Migration 0037 adds `meta_events`, `meta_webhook_event()` (owned by the new role `encomendo_meta_fn`, created outside migrations), `leads` (one per phone among leads not erased), `lead_entries` (erase-only trigger) and `memberships.notify_new_leads`.
  - `audit_row()` now leaves out the columns its trigger names, so leads are audited without name, phone or email.
- **Where `FetchLead` lives:** in `app/ads`, so no Meta token ever reaches `app/leads`.
- **The daily erasure** runs whether or not `META_ENABLED` is on. Atividade gets one entry per erased lead, by "O sistema", with no name.
- **Forms from Meta:**
  - the name falls back to the first name plus the last name;
  - an invalid email is dropped from the lead but kept in the answers;
  - an overlong name or answer is cut;
  - a form with no name, or a phone that is not a Brazilian WhatsApp, marks its event failed.
  - A refused read of a lead (other than "no longer exists") waits up to 90 days, like a connection problem.
- **The webhook:**
  - the challenge is echoed only when it is letters, digits, `-` or `_`;
  - `META_WEBHOOK_VERIFY_TOKEN` is required outside development, with at least 16 characters;
  - rate rule `meta-webhook`, 3000 a minute.
- **Order numbers on leads:** the lead and its entries keep the order number beside the order id, so "P-0231" shows without reading another context.
- **The privacy page:**
  - It is public for every store that isn't suspended, so a CNPJ entered for shipping labels shows there. The approved notice names the store's CNPJ, so this is intended.
  - It is not linked from the store page until phase 4.

### Phase 4, decided while writing the contract (2026-12-04)

- **The legal gate (user, 2026-12-04):** phase 4 is built now. The measuring notice's text (design document, "Medição de pedidos (phase 4)") and the draft section "Medição dos anúncios" of `docs/product/privacy-notice.md` are marked "pendente de revisão do advogado"; the user takes both to the lawyer before `META_ENABLED` goes on in production. `/privacidade` keeps the approved phase 3 text until then.
- **How the page knows:** `StorePage.measuresAds`, present and true only on a published page while `META_ENABLED` is on and the connection has its Page, ad account and dataset (`connected` or `needs_reconnect`). It is one boolean: never the dataset or anything of the connection. A connection change drops the page cache. `StorePage.privacyNotice` says `/privacidade` is served, so the page shows "Privacidade" at its foot for every store, connected or not.
- **The store page links to Encomendo's notice**, never to the store's own privacy link (`ads_settings`): only Encomendo's text is known to describe the measuring.
- **The notice:** a non-blocking bar; "Recusar" and "Aceitar" the same size and weight; no answer is a refusal. The answer is kept in `localStorage` on the store's own origin for **6 months** (a new text version asks again), not in a cookie; "Preferências de privacidade" at the foot changes it. Nothing is stored before "Aceitar": the arrival waits in memory. The page takes `fbclid` and `utm_*` off the address after reading them.
- **The arrival:** the last one from an ad, kept 7 days after "Aceitar" (Meta's 7-day click window and its 7-day limit on `event_time`). The page sends the raw `fbclid` and `landedAt`; the server builds `fbc` (`fb.1.{ms}.{fbclid}`). Measuring never refuses an order: an old arrival is dropped, a future `landedAt` is now, an unknown `utm.campaign` names no ad; only a body breaking the schema is `400`.
- **What the order keeps (refines "What is kept with an order"):** the consent record (`acceptedAt`), the ad when `utm.campaign` is one of the store's ad ids, and `fbc` for at most 7 days. The other `utm_*` values only find the ad and are **not stored** (data minimisation). The client's user agent and IP live only in the queued `Purchase` event and are cleared when it is sent or dropped (at most 7 days). The click id is dropped from the audit log.
- **The events:** `Purchase` at placing (`action_source=website`, with user agent and IP, `event_source_url` = the store page's root), and the custom event **`Pagamento`** when the order's first payment that counts is recorded within 7 days of placing (`action_source=system_generated`, no user agent or IP; `Pagamento` is the glossary's word for an `order.Payment`). Both carry value = the order's total in BRL at that moment, `event_id` = `{order id}:purchase` / `{order id}:payment`, `em` / `ph` hashed, `fbc` as is. A void later recalls nothing. Every consenting store page order is sent, from an ad or not, so Meta can attribute views as well as clicks.
- **Never sent:** the CPF or CNPJ, the name, the address, the items, the note. The conversion is built from an input type with no field for them.
- **Delivery:** through the outbox in `cmd/worker`; a `needs_reconnect` store's events wait until `event_time` + 7 days, a disconnected store's are dropped. `test_event_code` (`META_TEST_EVENT_CODE`) only in development.
- **"Parar a medição"** (`stopOrderMeasurement`, `order:write`, served even with `META_ENABLED` off): a "Recusar" in the browser can't reach orders already placed, so a client asks the store. It drops the pending events, erases `fbc` and the ad, and keeps `acceptedAt` with `stoppedAt` as the record. What Meta already has stays with Meta.
- **"Veio do anúncio" and "Pedidos" per ad** come from Encomendo's own orders (`Order.fromAd`, `AdTotals.orders` / `ordersValue`): a consenting store page order arrived by the ad's link, or an order made with "Criar pedido" from an Interessado of the ad's form ("Veio do formulário do anúncio {nome}"; nothing of it goes to Meta). Cancelled orders are left out; the value is the current total, frete included; a period counts orders by the store's day; the table by day has no order column, because Meta's days and the store's may differ. "Pedidos" counts only consenting clients, and the screen says so.
- **Rule 7:** `fromAd` and `measurement` are on the staff `Order` only, never on `ClientOrder`, `StoreTracking` or `StorePlacedOrder`; the contract's store-page section now lists the ad among what clients never receive.
- **The `?item=` redirect (phase 2's open point)** is web only: the "{Serve em}" filter's redirect keeps `?item=` and Monte o seu opens with the item once the question is answered, when the item serves the answer. The arrival is read at app start, before any redirect.

### Phase 4, decided while building (2026-12-04)

- **The queued events are their own table, `ad_conversions`, not outbox rows** (migration 0038). The relay gives up after 10 tries within hours, while a `needs_reconnect` store's events must wait up to 7 days; the user agent and IP must be erased in place once an event is sent or dropped (a CHECK makes a sent or dropped row hold neither); "Parar a medição" drops one order's events; and Meta takes up to 1000 events in one request. One Purchase and one Pagamento per order at most (a unique key), so "the first payment that counts" is the first one recorded while measured.
- **The WhatsApp the client typed is kept on the order's source (`order_ad_sources.contact_phone`) with the click id, for the same 7 days** (`match_expires_at`), and erased with it: at once by "Parar a medição", and by the worker's sweep at the 7 days' end, or, for a cancelled order or one whose Pagamento was sent, at the store's next daily purge (within a day). The worker sends in the store's system scope, which reads no customer (`customers` is staff-only), and the e-mail comes from the order's own placed contact. The audit log leaves out `fbc` and `contact_phone`.
- **The store page writes the source and the Purchase through insert policies tied to its new order** (`store_order_is_new`, as 0021's order tables), not a store function: the place path has no store function to extend. Two store functions answer it instead: `store_measures_ads()` and `store_ad_exists(id)`, owned by `encomendo_store_fn`, each a boolean. "Does the store measure" is the app's check (it depends on `META_ENABLED` too), read uncached when placing and cached 5 minutes under the store page's own cache key for `getStorePage`, which every connection change drops.
- **`event_source_url` is stored with the Purchase when it is queued** (the store page's root from `STORE_ORIGIN_TEMPLATE`), so the worker needs no slug.
- **`Order.fromAd` names the ad through the order's own read of the `ads` row** (as "Registrado por" reads users), so it shows whatever `META_ENABLED` says; a deleted draft names no ad.
- **A refused batch** (Meta answers it as invalid) **is dropped**, so one bad event never blocks a store's queue; a refused token marks the connection `needs_reconnect` and the batch waits; Meta down or busy retries on the next round (every `OUTBOX_INTERVAL`).
- **The worker's measuring loop runs whatever `META_ENABLED` says, and for suspended stores too**: with the switch off, or for a suspended store, it sends nothing and only drops what is past 7 days and clears the click ids and phones, so nothing personal outlives its week. Sending drops an event a minute before Meta's 7 days, so the adapter's own check never refuses a whole batch for one event on the edge.
- **The history kind `measurement_stopped`** (by the member) records "Parar a medição"; it was missing from the contract's `HistoryKind` and was added.
- **The admin preview** (`previewStorefront`) carries `privacyNotice` with `META_ENABLED` on, published or not, and never `measuresAds`.
- **A Purchase needs a user agent** (Meta requires one for a website event): a request with none queues no Purchase; the consent and the ad are still kept.

### Phase 5, decided while writing the contract (2026-12-04)

The contract is in `docs/api/openapi.yaml` (tag `campaigns`, every operation marked `x-unserved` with its step), the screens and texts in `docs/product/design-document.md`, "Campanhas de WhatsApp (phase 5)", and the steps in `docs/plans/meta-ads.md`, phase 5. `CLAUDE.md` rule 8 now reads as "Campanhas de WhatsApp (amends rule 8)" above says.

- **Its own switch.** Campaigns are served only with `META_ENABLED` on **and** `META_WHATSAPP_CONFIG_ID` set; otherwise every `campaigns` route answers `404` and the store page never asks. Ads and Interessados can go live before Meta grants the Tech Provider status.
- **Connecting (Embedded Signup v4):**
  - `startWhatsAppSignup` answers the app id, `META_WHATSAPP_CONFIG_ID`, the Graph version and a `state` (single use, 10 minutes, bound to the store and the user). The admin loads Meta's JavaScript SDK **only on the Dono's click, only in the admin** (its CSP allows `connect.facebook.net` and `facebook.com` there), never on the store page, and opens `FB.login`'s popup.
  - `completeWhatsAppSignup` takes the `code` and the `waba_id` / `phone_number_id` Meta posts to the page. No cookie is needed, since this is an authenticated call, not a redirect. The ids come from the browser, so they are trusted only after Meta confirms them: the account must be among the token's granted WhatsApp accounts (`debug_token` granular scopes) and the number one of its numbers.
  - **One WhatsApp account and number per store** (unique, as the Page in phase 1), so a webhook always names one store; another store's number is `400` on `phoneNumberId`.
  - Encomendo's app is subscribed to the account's webhooks, and the number is registered for the Cloud API when Meta asks (not with coexistence).
  - Android shell: "Para conectar o WhatsApp, abra o Encomendo no navegador.", as for the Meta login.
- **Coexistence** is offered through `featureType` while `META_WHATSAPP_COEXISTENCE` is on; Brazil is confirmed in phase 6. **Encomendo is not an inbox:** incoming messages are read only to find a stop. Their text is never stored, and nothing else is kept. Without coexistence the replies to a campaign reach no one, and Configurações says so (open point below).
- **The account on screen:** number, display name and Meta's review of it, quality, messaging limit, whether a payment method is set (absent when Meta does not say), coexistence. The worker reads it once a day and again on `phone_number_quality_update`. The price per message is config (`WHATSAPP_MARKETING_RATE_CENTS`, 32 today) and always shown as "estimado".
- **"Desconectar"** cancels a campaign in `sending` (`cancelReason: whatsapp_disconnected`). Templates, campaigns and aceites stay. A template belongs to the WhatsApp account it was made in: after another account is connected it shows "De outra conta do WhatsApp" and cannot be sent.
- **The aceite de novidades (`campaigns.Consent`):**
  - It is kept per store and WhatsApp number, append-only. A closed aceite never reopens; a new "yes" is a new row. At most one is open per number.
  - **Finalizar:** the box shows only when `StorePage.asksWhatsappNews` (published, campaigns served, WhatsApp `connected` or `needs_reconnect`), so a store that cannot send never collects aceites. Checked, it opens an aceite for the order's WhatsApp in the order's transaction (source `finalizar`, with the order). Unchecked, it is **never a stop**.
  - **The box's words stay "Quero receber novidades da loja pelo WhatsApp"**, word for word as the approved privacy notice quotes them. The hint under it names the store ("{loja} envia ofertas e novidades pelo WhatsApp. Para parar, é só responder Parar."), because Meta wants the opt-in to name the business.
  - **Staff** mark and stop it from Clientes and from the Interessado's page with **`order:write`**, not `ads:manage`: whoever serves the client records what the client asked, and a stop must never wait for a manager. The call is idempotent, so it takes no `version`. It is a sub-resource of the customer and of the Interessado, so **a phone number never appears in a URL**.
  - **The lead form:** a form entry whose opt-in answer is yes opens an aceite (source `lead_form`, at Meta's time of the form). The migration does the same for the phase 3 entries not erased, since the person saw the same words.
  - **Ends:** `reply_stop` ("parar", "pare", "sair", "stop", "cancelar", "descadastrar", the whole reply without case or accents); `staff`; **`whatsapp_stop`** (new: Meta refuses a send because the person turned off the store's marketing in WhatsApp itself); **`erased`** (new: "Apagar dados", or the 12-month erasure of an Interessado; the approved notice promises the contact is gone).
  - **The ninth digit:** WhatsApp may report a Brazilian mobile without its ninth digit (`wa_id` 55 + DDD + 8 digits). A stop matches the stored 13-digit number too.
- **Modelos de mensagem:**
  - The store types a plain name (60). The server makes Meta's name: lower case, no accents, `_`, and a suffix of the id, so nobody types Meta's rules (the phase 0 domain's name rule moves to that builder).
  - `MARKETING`, `pt_BR`; `{{1}}` once, with "Maria" as Meta's sample; not at the start or the end of the body (Meta's rule, to confirm in phase 6).
  - **A fixed footer on every template, "Para não receber mais, responda Parar."**: every message lets the person stop.
  - An optional URL button to a fixed store page address (`/`, `/kits/{id}`, `/monte?item={id}`, `/monte`, as the ads link, with no `utm_*`). It needs the page published, and the kit or item published there.
  - `createMessageTemplate` takes an `Idempotency-Key`; a retry after no answer first looks the template up at Meta by its name, so nothing is made twice. A creation Meta refuses keeps nothing (`provider_refused`, Meta's text hidden). Meta's review reason is shown as Meta wrote it, as for ads.
  - A fifth status, **`disabled`** ("Desativado", final), because Meta disables a template that stays paused.
  - "Excluir" deletes it at Meta and hides it here; sent campaigns keep it in their history. It is refused (`template_in_use`) while a draft or sending campaign uses it.
  - Templates live at `/api/v1/admin/message-templates`: under `/campaigns/` the path would be ambiguous with `/campaigns/{id}/send`.
- **Campaigns:**
  - **Audiences:** "Clientes com pedido nos últimos N dias" counts orders placed in those days, cancelled ones left out; "Interessados" by status leaves erased ones out.
  - **{{1}}** is the first word of the customer's name, else the Interessado's. Without either, the person is left out when the template uses `{{1}}` (`skippedNoName`, shown).
  - **The 7-day rest (user's answer):** a number to which Meta accepted a message of any campaign of the store in the last 7 days is left out (`skippedRecent`, shown).
  - **Count and cost come from the server** (`previewCampaignAudience`, `Campaign.preview`). `sendCampaign` takes an `Idempotency-Key` and the `expectedRecipients` the Dono or Admin confirmed. When the recount differs, nothing starts and the answer is `409 audience_changed` with the new count, so the cost agreed is the cost sent.
  - The send fixes the recipients (one per number) and the price per message at that moment.
  - **One campaign sending at a time per store** (`campaign_sending`): they share Meta's daily limit.
  - **The worker sends:**
    - only from 9h to 20h in the store's time zone;
    - at most the account's messaging limit of people per 24 hours;
    - after checking each aceite again just before its send;
    - **at most once per person**: a send whose answer was lost is never tried again and counts as failed. A repeated marketing message is worse than a missing one.
  - A reconnect, a missing payment method or a paused template stops the send (`issue`); it goes on by itself once fixed. A disabled template cancels the campaign (`template_disabled`).
  - **Results are counts only**, never who: sent, delivered, read, failed (by Meta's error, mapped in phase 6), not sent, and "Pediram para parar" (stops within 7 days after the campaign reached the person). The estimated cost is delivered × the price fixed at the send.
  - **Recipient numbers and first names are erased 30 days after the campaign ends**; the counts stay. The 7-day rest and the stops count need no more.
- **Permissions:** as in the table above. `ads:connect` connects and disconnects the WhatsApp; `ads:manage` writes templates, counts audiences and sends or cancels campaigns; `ads:read` reads them; `order:read` / `order:write` read and change the aceites.
- **Rule 7:** the store page receives only `asksWhatsappNews` and sends only `whatsappNews`. No client shape (`StorePlacedOrder`, tracking, Minhas encomendas) carries anything of campaigns.
- **New problem codes:** `whatsapp_not_connected`, `whatsapp_not_ready`, `template_not_approved`, `template_in_use`, `campaign_sending`, `audience_changed`.
- **Checked against the real Meta in phase 6:**
  - the Embedded Signup message and `debug_token` scopes;
  - registering the number;
  - whether Meta says if a payment method is set;
  - the template body rules;
  - the error codes for "not on WhatsApp", "stopped marketing" and "per-person marketing limit";
  - coexistence in Brazil;
  - the Brazil rate.

**Open for the user (and the lawyer) before WhatsApp campaigns go on in production:**
1. The approved privacy notice names Meta only as the form's owner. Campaign messages go through Meta's WhatsApp with the person's number and first name. Does "Com quem os dados são compartilhados" need a line for it?
2. How long a closed aceite is kept as the store's proof of consent and of the stop, and whether "Apagar dados" also erases that proof. Until answered, it is kept and shown only in the history.
3. Without coexistence, the replies to campaigns reach no one. Should Encomendo refuse a number that is not also in the WhatsApp Business app?
4. The Finalizar hint that names the store: confirm with the lawyer, with the box's words unchanged.

### Phase 5, decided while building

- **Webhook function:** WhatsApp events have their own webhook function, `meta_whatsapp_event()`. Like the lead one, it is owned by `encomendo_meta_fn`, runs in an empty scope only, and finds the store by `waba_id`.
- **When events are kept:**
  - WhatsApp events are stored and applied whenever `META_ENABLED` is on, whether campaigns are served or not, so a "Parar" is never lost.
  - Sending and the daily account read need campaigns to be served.
  - A stop's number is erased from the event once it is applied.
- **Erasure:**
  - The 30-day erasure of recipients runs for every store, suspended ones included.
  - The 12-month Interessado job closes only an aceite whose source is `lead_form`.
  - "Apagar dados" by a member closes the number's open aceite, whatever its source.
- **Template names at Meta** are the store's name plus 8 hex characters of the template id. `{{1}}` may not open or close the body.
- **Sending:**
  - The rate is fixed when "Enviar" is confirmed.
  - A send whose answer was lost counts as failed and is never retried.
  - The daily-limit window ends 24 hours after the oldest send.
  - The two forms of a number, with or without the ninth digit, count as one person.
- **A stop word** may carry punctuation around it ("Parar!", "PARE.").
- **The registration PIN** of a new number is random and never kept, because Encomendo registers a number only once.
- **A campaign that never ends** is cancelled by the system (the user's decision, 2026-12-04):
  - A campaign in `sending` whose last progress is more than 30 days old, the last person Meta accepted or, when nobody was sent, the start, is cancelled with `CancelReason` `stalled` ("Cancelada: a campanha ficou parada por mais de 30 dias."). Any person sent resets the clock.
  - It does not matter what holds it: a billing, quality or account issue, a paused template or a suspended store.
  - People not reached become `not_sent`, and the end time starts the 30-day erasure, so the recipients' numbers do not outlive a held campaign.
  - The worker checks every store, suspended ones included, in the store's system scope, as the erasure does (`PlatformStores.WithCampaignsToCancel`, then `ForSystem.CancelStalled`), whatever `META_ENABLED` and campaigns served say.

### Phase 5, open (gate production with `META_WHATSAPP_CONFIG_ID` empty)

- The four points for the user and the lawyer listed under "Phase 5, decided while writing the contract".
- **WhatsApp status rows** in `meta_events` have no retention purge yet.
- **The store page's insert of a `finalizar` aceite** does not check `order_number` in RLS. The app always writes the real number, so this would only be defence in depth.

