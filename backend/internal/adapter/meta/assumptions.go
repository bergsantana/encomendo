package meta

import (
	"regexp"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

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
	actionSourceSystem  = "system_generated"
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

// Check 18: the image upload.
//
// Assumed: POST /act_{id}/adimages takes the photo as a form field "bytes"
// (base64 of the file) with a "name", and answers
// {"images": {"<name>": {"hash": "...", "url": "..."}}}. Meta names an image
// by its content, so the same bytes give the same hash: the upload is
// repeated once after an outage. JPEG and PNG go as they are; WebP, which
// the catalog accepts (ADR 0024), is re-encoded as JPEG because Meta's
// placements are not all documented to take it. Confirm the field, the
// answer, and that a 10 MB photo fits Meta's own limit.

// Check 19: the lead form's body and token.
//
// Assumed: POST /{page}/leadgen_forms needs the Page's own token (read with
// the business token, as check 16), takes a JSON body with name, locale,
// questions (FULL_NAME, PHONE, EMAIL), privacy_policy {url, link_text} and
// thank_you_page {title, body, button_type VIEW_WEBSITE, button_text,
// website_url}, carries X-Client-Idempotent-Key like the chain, and answers
// {"id"}. The opt-in is a custom_disclaimer with one checkbox,
// is_checked_by_default false and is_required false, so it is never
// pre-checked (ADR 0043, answer 5); if Meta refuses that shape, the opt-in
// becomes a CUSTOM question with "Sim" / "Não". The privacy link itself is
// an open point of the plan (phase 2).
const (
	codeInvalidParameter = 100
	// subcodeNoObject is "object does not exist": a delete of what is gone
	// is done, and a read of it means it was deleted in Ads Manager.
	subcodeNoObject = 33
)

// Check 20: the ad's review, its campaign and the account's delivery.
//
// Assumed: GET /{ad}?fields=effective_status,ad_review_feedback,
// campaign{status}&locale=pt_BR answers the review and its feedback in
// Portuguese, the feedback as {"global": {"POLICY": "reason"}, ...};
// effective_status PENDING_REVIEW and IN_PROCESS mean "Em análise",
// DISAPPROVED "Recusado" (the reasons joined as Meta wrote them), DELETED
// and ARCHIVED a campaign gone, PAUSED and ADSET_PAUSED a pause made in Ads
// Manager, PENDING_BILLING_INFO a billing issue, and anything else an
// approved ad. campaign.status is the store's switch (ACTIVE, PAUSED,
// ARCHIVED, DELETED); with none the state is unknown and the worker changes
// nothing. An ad Meta cannot load (code 100, subcode 33) is an error, never
// a deleted ad: Meta answers the same for an ad the token no longer reaches,
// such as one of another ad account after a new login. GET /act_{id}?fields=account_status
// gives 1 active, 2 disabled, 3 unsettled, 7 pending risk review, 8 pending
// settlement, 9 in grace period, 100 pending closure, 101 closed: 2 and 101
// are "conta desativada", 3, 8 and 9 a payment issue. Confirm with a
// rejected ad, an account with a failed card and one Meta disabled.
const reviewLocale = "pt_BR"

var (
	accountDisabledStatuses = []int{2, 101}
	accountBillingStatuses  = []int{3, 8, 9}
)

// Check 21: the city search.
//
// Assumed: GET /search?type=adgeolocation&location_types=["city"]
// &country_code=BR&q=...&limit=... answers data[] with key, name, type
// "city" and region (the state's name, "São Paulo"), best match first, and
// matches the start of the name ignoring case and accents. locale=pt_BR
// keeps the names in Portuguese.

// Check 22: the budget limit at Meta. UNCONFIRMED: 1885650 IS A GUESS.
//
// Assumed: Meta refuses a fifth change of an ad set's daily_budget within
// an hour with an error whose error_subcode is budgetLimitSubcode. The
// value 1885650 is a guess made for this build, not read from any Meta page
// or answer, and metafake answers the same guess, so no test can catch a
// wrong value: phase 6 must verify it against a live refusal and replace it.
// Until then a real refusal reads as provider_refused instead of
// budget_change_limit, which is still safe (nothing changes).
const budgetLimitSubcode = 1885650

// Check 23: the business-use-case header.
//
// Assumed: a busy answer (check 13) carries X-Business-Use-Case-Usage, a
// JSON object of ad account ids, each a list of limits with
// estimated_time_to_regain_access in minutes. The worker waits the longest
// of them (BusyError.RetryAfter); a wait above a day is read as none.
const (
	headerBusinessUsage = "X-Business-Use-Case-Usage"
	maxRegainMinutes    = 24 * 60
)

// Check 24: the minimum budget's fields.
//
// Assumed, refining check 2: minimum_budgets answers data[] with currency,
// min_daily_budget_imp, min_daily_budget_video_views,
// min_daily_budget_high_freq and min_daily_budget_low_freq as integers in
// the currency's minor unit. Encomendo's ad sets bill by impression and
// optimise for clicks, conversations or leads, so the minimum taken is the
// larger of _imp and _high_freq: a budget never below what Meta takes.

// Check 25: the insights reads.
//
// Assumed: GET /{ad}/insights with time_increment=1 and
// time_range={"since","until"} gives one row per day with delivery, at the
// ad account's time zone, in pages of up to 100 rows; with
// date_preset=maximum and no increment it gives one row for the whole life,
// whose reach is unique people, or none before any delivery.

// Check 26: reading a lead back, and the leadgen webhook.
//
// Assumed: GET /{leadgen_id}?fields=created_time,ad_id,form_id,field_data,
// custom_disclaimer_responses with the Page's own token (read with the
// business token, as check 16) answers created_time as
// "2006-01-02T15:04:05-0700", field_data[] of {name, values[]} with the
// fixed questions named full_name (or first_name and last_name),
// phone_number and email, and custom_disclaimer_responses[] of
// {checkbox_key, is_checked}, is_checked a boolean or "1". A lead Meta no
// longer holds answers code 100, subcode 33. Meta keeps a lead about 90
// days, so the worker reads it at once and gives up on an event older than
// that. The webhook posts {"object": "page", "entry": [{"id": page,
// "changes": [{"field": "leadgen", "value": {"leadgen_id", "page_id",
// "form_id", "ad_id", "adgroup_id", "created_time"}}]}]}, ids as strings or
// numbers and created_time in Unix seconds, signed as check 11. Confirm with
// a real form on the user's own Page, including a lead read from a Page the
// token no longer reaches.

// Check 27: Embedded Signup's code (ADR 0043, phase 5).
//
// Assumed: the code FB.login answers with Embedded Signup v4
// (config_id = META_WHATSAPP_CONFIG_ID, response_type code,
// override_default_response_type) is traded at POST /oauth/access_token
// with client_id, client_secret and code only, no redirect_uri, for the
// store's Business Integration System User token, which does not expire.
// Confirm with the user's own WhatsApp test number.

// Check 28: which WhatsApp accounts the token was granted.
//
// Assumed: GET /debug_token?input_token={token}, read with the app's own
// token (app id|app secret) in the Authorization header with its
// appsecret_proof, answers data{app_id, is_valid, granular_scopes[{scope,
// target_ids}]}, and the accounts the store picked are the target_ids of
// whatsapp_business_management. Confirm that the app token is taken in the
// header, and whether target_ids may be missing for a whole-business grant
// (then the popup's waba_id could not be confirmed and the signup is
// refused).
const scopeWhatsAppManagement = "whatsapp_business_management"

// Check 29: the number and the payment method.
//
// Assumed: GET /{phone_number_id}?fields=numberFields answers the display
// number (any punctuation), the verified name, name_status (APPROVED and
// AVAILABLE_WITHOUT_REVIEW are approved, DECLINED rejected, anything else
// pending), quality_rating (GREEN, YELLOW, RED, else unknown),
// whatsapp_business_manager_messaging_limit as a tier, platform_type
// (CLOUD_API once registered, NOT_APPLICABLE before) and is_on_biz_app
// (true for a number onboarded with the WhatsApp Business app,
// coexistence). Whether the account has a payment method is read as
// GET /{waba}?fields=primary_funding_id: present and not empty is yes,
// present and empty is no, absent is "Meta does not say" (nil). The
// research found no documented field for it: confirm, or drop the read.
const (
	numberFields = "display_phone_number,verified_name,name_status,quality_rating," +
		"whatsapp_business_manager_messaging_limit,platform_type,is_on_biz_app"
	platformCloudAPI = "CLOUD_API"
)

var (
	nameStatuses = map[string]campaigns.NameStatus{
		"APPROVED": campaigns.NameApproved, "AVAILABLE_WITHOUT_REVIEW": campaigns.NameApproved,
		"DECLINED": campaigns.NameRejected, "PENDING_REVIEW": campaigns.NamePending,
	}
	qualities = map[string]campaigns.Quality{
		"GREEN": campaigns.QualityHigh, "YELLOW": campaigns.QualityMedium, "RED": campaigns.QualityLow,
		"UNKNOWN": campaigns.QualityUnknown,
	}
)

// Check 30: the messaging limit's tiers.
//
// Assumed: the tier names below, people per 24 hours per business
// portfolio; TIER_UNLIMITED is no limit (0). An unknown tier reads as the
// lowest one Meta gives a new business (250), never as no limit.
var limitTiers = map[string]int{
	"TIER_50": 50, "TIER_250": 250, "TIER_1K": 1000, "TIER_2K": 2000, "TIER_10K": 10000,
	"TIER_100K": 100000, "TIER_UNLIMITED": 0,
}

// Check 31: the Marketing Messages API and its error codes.
//
// Assumed: POST /{phone_number_id}/marketing_messages takes the Cloud API's
// template message body (messaging_product, recipient_type, to, type
// template, template{name, language{code}, components}) and answers
// messages[0].id, the id the status webhook names. Meta's refusals: 131026
// the person cannot receive it (not on WhatsApp); 131050 the person stopped
// the business's marketing messages; 131049 Meta's per-person marketing
// limit; 131042 a payment problem on the account; 131048 the spam or daily
// limit of the number; 132015 and 132016 the template is paused or
// disabled. 80007, 130429 and 131056 are throughput limits: nothing was
// sent, the sender waits. Confirm each code with the test number.
var (
	whatsappBusyCodes = []int{80007, 130429, 131056}
	sendRefusals      = map[int]appcampaigns.SendRefusalKind{
		131026: appcampaigns.RefusedNotOnWhatsApp,
		131050: appcampaigns.RefusedStoppedOffers,
		131049: appcampaigns.RefusedPersonLimit,
		131042: appcampaigns.RefusedBilling,
		131048: appcampaigns.RefusedDailyLimit,
		132015: appcampaigns.RefusedTemplatePaused,
		132016: appcampaigns.RefusedTemplateDisabled,
	}
)

// Check 32: the template's body and statuses.
//
// Assumed: POST /{waba}/message_templates takes {name, language pt_BR,
// category MARKETING, components[BODY{text, example{body_text[[sample]]}},
// FOOTER{text}, BUTTONS{buttons[{type URL, text, url}]}]} and answers {id,
// status, category}; a name already used is refused (code 100, subcode
// 2388023); GET with ?name= may match more than the exact name; DELETE
// with ?name=&hsm_id= deletes one language of it, and one gone answers code
// 100, subcode 33. Statuses PENDING, APPROVED, REJECTED, PAUSED and
// DISABLED map to the domain's; IN_APPEAL, PENDING_DELETION and the others
// read as pending. rejected_reason "NONE" is no reason.
const noReason = "NONE"

var templateStatuses = map[string]campaigns.TemplateStatus{
	"PENDING": campaigns.TemplatePending, "APPROVED": campaigns.TemplateApproved,
	"REJECTED": campaigns.TemplateRejected, "PAUSED": campaigns.TemplatePaused,
	"DISABLED": campaigns.TemplateDisabled,
}

// Check 33: the WhatsApp webhook.
//
// Assumed: {"object": "whatsapp_business_account", "entry": [{"id": waba,
// "time"?, "changes": [{"field", "value"}]}]}, signed as check 11. Field
// "messages": value.statuses[] of {id, status (sent, delivered, read,
// failed), timestamp (Unix seconds as a string), recipient_id, errors[{code}]}
// and value.messages[] of {from (wa_id, digits, a Brazilian mobile maybe
// without its ninth digit), id, timestamp, type, text{body} | button{text}
// | interactive{button_reply{title}}}. Field
// "message_template_status_update": {event, message_template_id,
// message_template_name, reason}. Field "phone_number_quality_update":
// {display_phone_number, event, current_limit}. Message ids are "wamid."
// and base64-like text. Confirm with the test number, including a reply to
// a campaign from the WhatsApp Business app's own number (coexistence).
var messageIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:=+/-]{1,256}$`)
