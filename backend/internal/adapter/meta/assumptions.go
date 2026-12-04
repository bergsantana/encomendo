package meta

// This file is the one place that holds what the build assumes about Meta's
// live API and has not checked (docs/plans/meta-ads.md, phase 6, step 25,
// runs each check with the user's own Page, ad account and WhatsApp test
// number in the app's Development mode). A check that changes an answer
// changes this file and the builders it feeds, and nothing else branches on
// these. The sources are docs/plans/meta-ads-research.md; "[U]" there marks
// what Meta's pages did not settle.

// Check 1: the insights action names.
//
// Assumed: the conversations an ad opened are the action
// onsite_conversion.messaging_conversation_started_7d and the form leads are
// the action "lead", both in the "actions" list of /insights. Confirm the
// names on a real ad of each kind, and that a day with no delivery has no
// row (ParseInsights treats a missing field as zero).
const (
	actionConversation = "onsite_conversion.messaging_conversation_started_7d"
	actionLead         = "lead"
)

// Check 2: the minimum budget.
//
// Assumed: GET /act_{id}/minimum_budgets answers the smallest daily budget
// in the account's currency minor unit. Confirm the field names, that the
// BRL value is in centavos, and whether the minimum differs by optimization
// goal (LINK_CLICKS, CONVERSATIONS, LEAD_GENERATION): if it does, the port
// MinimumBudget needs the Kind. The domain takes the minimum as an argument
// (ads.NewBudget) so nothing is hard-coded.

// Check 3: the city radius.
//
// Assumed: geo_locations.cities accepts {key, radius, distance_unit} with a
// radius in kilometres up to the domain's 80 km, and custom_locations accepts
// {latitude, longitude, radius, distance_unit}. The research marks both [U].
// Meta may limit a city's radius (documented in miles) below the domain's
// 1 to 80 km; if so, targetingOf must use custom_locations with the
// coordinates of the city, which the targeting search may not return.
const distanceUnit = "kilometer"

// Check 4: the template limits.
//
// Assumed, and unconfirmed in the research: a template name has at most 512
// characters (lower-case letters, digits, underscores), a MARKETING body at
// most 1024, a URL button label at most 25, and {{1}} may not start or end
// the body or stand without enough text around it. domain/campaigns holds the
// first three as constants; the placement rule is not enforced there, so the
// first Meta rejection of a template that starts with {{1}} shows it.

// Check 5: the campaign budget flag.
//
// Assumed: a campaign with its budget on the ad set (not on the campaign)
// can be created without is_adset_budget_sharing_enabled. Recent versions
// have asked for it to be sent explicitly as false; if Meta refuses the
// campaign for that, add it to CampaignRequest.

// Check 6: where the product extensions opt-out goes.
//
// Assumed: degrees_of_freedom_spec.creative_features_spec.product_extensions
// .enroll_status = OPT_OUT on the creative, as the v27 notes in the research
// read ("product_extensions.enroll_status=OPT_OUT"). Confirm the path, and
// that the device automation off (targeting_automation.individual_setting
// .device = 0 on the ad set) is accepted for traffic, engagement and leads
// ad sets, since the notes name it for sales ad sets.
const productExtensionsOptOut = "OPT_OUT"

// Check 7: the shape of the WhatsApp ad.
//
// Assumed: link_data.link is https://api.whatsapp.com/send, the button is
// WHATSAPP_MESSAGE with value.app_destination WHATSAPP, and
// page_welcome_message is a JSON document inside a string in the
// VISUAL_EDITOR format that welcomeMessage writes. The research confirms
// the link, the button and the field, not the document's shape. Also confirm
// the ad works whether the Page's number is on the WhatsApp Business app or
// on the Cloud API (the research could not tell).
const (
	whatsAppLink    = "https://api.whatsapp.com/send"
	ctaWhatsApp     = "WHATSAPP_MESSAGE"
	welcomeAutofill = "Olá! Vi o anúncio e quero saber mais."
)

// Check 8: the buttons of the other kinds.
//
// Assumed: SHOP_NOW with value.link for traffic (the research lists
// SIGN_UP, GET_QUOTE and LEARN_MORE for lead forms, and does not name the
// button for traffic), and LEARN_MORE with value.lead_gen_form_id and the
// link https://fb.me/ for a lead form. Confirm Meta accepts them; a policy
// rejection of the button shows as a refused ad.
const (
	ctaTraffic   = "SHOP_NOW"
	ctaLeadForm  = "LEARN_MORE"
	leadFormLink = "https://fb.me/"
)

// Check 9: the JSON bodies.
//
// Assumed: the Graph API accepts these bodies as application/json with the
// nested objects as JSON (not as form fields with JSON strings), and
// daily_budget as a number. Meta answers numbers as strings, which the
// insights parser reads; the requests may need strings instead.

// Check 10: the lead form.
//
// Assumed: POST /{page}/leadgen_forms needs a privacy policy URL, takes
// questions of type FULL_NAME, PHONE, EMAIL and CUSTOM (the opt-in), and the
// webhook leadgen change carries leadgen_id, page_id, form_id, ad_id and
// created_time. Confirm the retention of a lead (about 90 days, [U]).

// Check 11: the webhook signature.
//
// Assumed: X-Hub-Signature-256 is "sha256=" and the lower-case hex HMAC-SHA256
// of the raw body under the app secret, for the leadgen, WhatsApp status and
// template webhooks alike (one app, one secret). VerifySignature refuses
// anything else.

// Check 12: the Conversions API without the Pixel.
//
// Assumed: a dataset id is enough for server events (no Pixel script
// runs), action_source "website" is accepted with the visitor's user agent
// and IP, and the event_id deduplicates a retried event. Confirm in Meta's
// test events tool with a test_event_code that Purchase appears with the
// value in BRL and that the matching rate is useful with the hashed email
// and phone and fbc alone.
const (
	actionSourceWebsite = "website"
	eventMaxAgeDays     = 7
	maxBatchEvents      = 1000
)

// Check 13: what Graph's error codes mean.
//
// Assumed, from Meta's error-handling page and the research: code 190
// (invalid or expired token), 102 (session) and 10 or 200 to 299 (a
// permission the login did not give) mean the store must connect again
// (ErrMetaUnauthorized); 80000, 80003, 80004 and 80014 (the business-use-case
// limits of the Marketing API) and 4, 17, 32 and 613 (the app, user, Page and
// call-rate limits) mean "wait" (ErrMetaBusy); 1 and 2 (unknown and
// temporary errors), or is_transient, mean Meta failed on its side
// (ErrMetaUnavailable). Everything else is a refusal with Meta's own text.
// Confirm with a revoked token, a login without pages_manage_metadata and a
// burst of list calls; read X-Business-Use-Case-Usage's
// estimated_time_to_regain_access in phase 2, when the worker backs off.
const (
	codeInvalidToken    = 190
	codeSession         = 102
	codePermission      = 10
	codePermissionFirst = 200
	codePermissionLast  = 299
)

var (
	busyCodes      = []int{4, 17, 32, 613, 80000, 80003, 80004, 80014}
	transientCodes = []int{1, 2}
)

// Check 14: the login and its token.
//
// Assumed: Facebook Login for Business answers a code to the redirect_uri
// for a dialog with config_id, response_type=code and
// override_default_response_type=true; POST /oauth/access_token with the
// client id, secret, redirect_uri and code in a form body is accepted as the
// documented GET is; the token is a Business Integration System User token
// with no expires_in (it does not expire) or one of 60 days; and
// GET /me?fields=client_business_id names the store's business. The token
// travels as "Authorization: Bearer", with appsecret_proof in the query.
// Confirm all of it with the user's own business in Development mode.

// Check 15: the lists the Dono picks from.
//
// Assumed: with a system user token, /me/accounts lists the Pages the
// configuration's assets gave (id, name), /me/adaccounts the ad accounts
// (id with the act_ prefix, name, currency in ISO letters), and
// /act_{id}/adspixels each account's datasets. Lists page by cursors.after.
// If /me/adaccounts is empty for a system user, read
// /{client_business_id}/owned_ad_accounts instead.

// Check 16: the leadgen subscription.
//
// Assumed: GET /{page}?fields=access_token with the business token gives the
// Page's token, and POST /{page}/subscribed_apps with subscribed_fields
// =leadgen, made with that token, answers {"success": true}, also for a Page
// already subscribed. The app's own Webhooks product must list the "page"
// object with the leadgen field (phase 3).

// Check 17: revoking.
//
// Assumed: DELETE /me/permissions with the store's token drops the login,
// answering {"success": true}. A system user token may not be revocable this
// way; "Desconectar" forgets the token whatever Meta answers, so the check
// only says whether the Dono must also remove the app in Meta's Business
// settings (the screen already says running ads stay).
