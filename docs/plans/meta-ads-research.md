# Meta research (subagent, read 2026-12-04) — condensed for the Meta ads plan

Docs moved to developers.facebook.com/documentation/ads-commerce/... and /documentation/business-messaging/whatsapp/... (append .md for clean text). [U] = unconfirmed.

## Marketing API
- Graph/Marketing API v27.0 (2026-11-04); v26 2026-07-29; v25 2026-02-18; new version every 3–5 months, ~2 years life (v21 removed 2027-01-21). Pin a version, bump yearly.
- Chain: POST /act_{id}/campaigns → adsets → adcreatives → ads. `X-Client-Idempotent-Key` header for retries.
  - Campaign: name, objective, status=PAUSED, special_ad_categories=[] (always send).
  - Ad set: name, campaign_id, daily_budget, targeting (+ billing_event, optimization_goal, bid_strategy, start_time [U]).
  - Creative: object_story_spec{page_id, link_data{link, message, image_hash, call_to_action}}; creatives immutable.
  - Ad: name, adset_id, creative{creative_id}, status → PENDING_REVIEW.
- Objectives: OUTCOME_TRAFFIC, OUTCOME_ENGAGEMENT, OUTCOME_LEADS, OUTCOME_SALES (AWARENESS, APP_PROMOTION [U]).
- Geo: geo_locations.countries confirmed; cities+radius / custom_locations [U]; city keys via /search?type=adgeolocation.
- Budgets in minor units (BRL centavos). Daily may overspend 25%/day. Lifetime needs end_time. Minimum: read GET /act_{id}/minimum_budgets (don't hard-code).
- Images POST /act_{id}/adimages → image_hash; video advideos [U].
- Pause/resume: status PAUSED/ACTIVE. Ad set budget changes max 4/hour.
- Insights GET /{obj}/insights: spend, reach, impressions, clicks; actions: onsite_conversion.messaging_conversation_started_7d, lead. breakdown dma → comscore_market (2026-06-22).
- Rate limits (BUC per ad account/hour): ads_management 300+40×active ads at Dev tier (100k+ at full); insights 600+400×active at Dev. Full tier needs 500+ calls/15 days and <15% errors. Errors 80000/80003/80004/80014; header X-Business-Use-Case (estimated_time_to_regain_access).

## Access
- Permissions: ads_management, ads_read, business_management, pages_read_engagement, pages_show_list, public_profile; leads: leads_retrieval, pages_manage_ads, pages_manage_metadata (webhook subscribe); WhatsApp: whatsapp_business_management, whatsapp_business_messaging.
- App Review + Advanced access + app Live for other businesses' data. "Ads Management Standard Access" renamed "Marketing API Access Tier" (2026-05-04).
- Tech Provider: business verification → access verification → App Review → "Yes, I'm a Tech Provider"; app linked to our own portfolio (separate from clients).
- Facebook Login for Business with config_id (not scope); Business Integration System User token tied to the client's portfolio; auth-code grant; non-expiring by default or 60 days (refresh fb_exchange_token); store client_business_id (GET /me?fields=client_business_id).
- App Review: one screen recording per permission, justification, test users; WhatsApp review ~24h; ads/leads review time [U] (budget 2–4 weeks).

## Click-to-WhatsApp
- Page with linked WhatsApp number; Page token with ADVERTISE task; perms ads_management, pages_manage_ads, pages_read_engagement, pages_show_list.
- Ad set: destination_type=WHATSAPP, billing_event=IMPRESSIONS, promoted_object.page_id (whatsapp_phone_number optional), optimization_goal CONVERSATIONS.
- Creative: call_to_action.type=WHATSAPP_MESSAGE, app_destination=WHATSAPP, link=https://api.whatsapp.com/send, page_welcome_message.
- Works with business-app number vs Cloud number: not distinguished [U].

## Lead Ads
- POST /{PAGE_ID}/leadgen_forms (name, questions[type,key,label]); privacy policy URL [U, likely required].
- Ad set optimization_goal=LEAD_GENERATION (or QUALITY_LEAD), destination_type=ON_AD; creative link=https://fb.me/ + call_to_action.value.lead_gen_form_id (SIGN_UP, GET_QUOTE, LEARN_MORE).
- Webhook: app subscribed to Page `leadgen`; per Page POST /{page}/subscribed_apps?subscribed_fields=leadgen. Payload: leadgen_id, page_id, form_id, adgroup_id, ad_id, created_time; then GET /{leadgen_id} → field_data. Fetch immediately (retention ~90 days [U]).

## WhatsApp marketing
- Embedded Signup v4+ (v2/v3 deprecated 2026-10-15). Tech Provider: each store adds its own payment method; customers own assets. Onboarding limit 10 WABAs/7 days by default; 200 with verification + review.
- Coexistence (business app + Cloud API on same number): app ≥2.24.17, Tech Provider, ES featureType=whatsapp_business_app_onboarding, 20 mps, history sync within 24h. Brazil support only per third parties [U].
- **Marketing Messages API (MM API)**, GA 2025-11-19: POST /{PHONE_NUMBER_ID}/marketing_messages (same template payload). **Cloud API stops sending marketing on 2027-10-13; new WABAs from 2027-04-13 cannot send marketing via Cloud API → build on MM API.** Accept MM API terms; max price per message option.
- Pricing per delivered message; Brazil billed in BRL from 2026-07-01; marketing ≈ R$0.3217/msg from 2026-10-01 (third-party, verify rate card). Billed to the store's own WABA.
- Templates: review up to 24h; webhook message_template_status_update; POST /{WABA}/message_templates [U].
- Opt-in must name the business and agree to be contacted; we store the record; honor opt-outs.
- Limits per business portfolio, unique users/24h: 250 → 2,000 → 10K → 100K → unlimited (2,000 after business verification or 2,000 quality messages/30 days).

## Conversions API
- POST /{VERSION}/{PIXEL_ID}/events, data[] ≤1000, test_event_code; event_time ≤7 days old (one stale event fails the batch).
- Fields: event_name, event_time, action_source (website/system_generated/chat [U]), event_id (dedupe with event_name), user_data, custom_data{value, currency BRL}, event_source_url; client_user_agent required for website events.
- Hash SHA-256 after normalizing: em (trim, lowercase), ph (digits with 55), fn, ln, ct, country, zp. Do NOT hash client_ip_address, client_user_agent, fbc, fbp, ctwa_clid, lead_id. fbc = fb.1.{creation_ms}.{fbclid}.
- Server-only allowed, but a Pixel/dataset ID per store is still required. Consent: same as Pixel; no LGPD guidance (ours).
- Token: dataset token or system-user token with the dataset.

## Changes to watch
- v27: device automation default on for sales ad sets (targeting_automation.individual_setting.device=0); product showcase auto (product_extensions.enroll_status=OPT_OUT).
- v25/v26: no create/edit of Advantage+ shopping/app campaigns via API.
- Carousel ≤10 cards; always special_ad_categories=[].

## Blockers / lead times
1. Business verification (done). 2. Tech Provider (1–3 weeks, estimate). 3. App Review advanced access ads/pages/leads/WhatsApp (2–4 weeks; 500+ calls for Marketing API tier). 4. FLfB configurations + own portfolio. 5. Embedded Signup v4 + webhooks (WhatsApp, leadgen, template status). 6. MM API terms; verify BR rate card. 7. Per store: Page, BRL ad account with payment, dataset, verified business to leave 250/day, consent records.
