package melhorenvio

import (
	"strings"
	"time"
)

// This file is the one place that holds what the build assumes about Melhor
// Envio and has not checked against its sandbox (docs/plans/m11-code-design.md
// section 9; step 11.14 checks each). A check that changes an answer changes
// this file, and nothing else in the package branches on these.

// Check 1: the webhook signature's encoding.
//
// Assumed: X-ME-Signature is the standard base64 of the raw HMAC-SHA256 of
// the body under the app's client secret (Melhor Envio's documentation shows
// base64_encode(hash_hmac('sha256', $body, $secret, true))). If the sandbox
// shows lowercase hex, set signatureEncoding to encodingHex: VerifySignature
// and Sign follow it, and a signature in the other encoding is refused.
type signatureEnc int

const (
	encodingBase64 signatureEnc = iota
	encodingHex
)

const (
	// SignatureHeader is the header that carries the signature.
	SignatureHeader = "X-ME-Signature"
	// signatureEncoding is the encoding VerifySignature accepts.
	signatureEncoding = encodingBase64
)

// Check 2: times without a zone.
//
// Assumed: Melhor Envio writes "2026-12-04 09:00:00" (or with a T) in
// Brasília time, and an ISO 8601 time with an offset when it has one. A time
// without an offset is read in America/Sao_Paulo.
const zoneName = "America/Sao_Paulo"

// zone is Brasília time, where Melhor Envio dates its objects. Brazil has had
// no daylight saving time since 2019, so the fallback is exact.
var zone = func() *time.Location {
	if l, err := time.LoadLocation(zoneName); err == nil {
		return l
	}
	return time.FixedZone(zoneName, -3*3600)
}()

// Check 3: how a checkout the balance cannot pay is answered.
//
// Assumed: a 4xx (usually 422) on shipment/checkout whose message names the
// balance in Portuguese ("Saldo insuficiente ..."). A refusal on checkout
// that matches none of these words stays a *RefusedError.
var balanceWords = []string{"saldo", "insufficient"}

// isBalanceMessage reports whether text is a "not enough balance" refusal.
func isBalanceMessage(text string) bool {
	text = strings.ToLower(text)
	for _, w := range balanceWords {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// Check 4: OAuth.
//
// Assumed: /oauth/token takes a JSON body (Content-Type application/json, as
// every call here) with grant_type, client_id, client_secret and, for the
// code, redirect_uri and code; and answers {token_type, expires_in,
// access_token, refresh_token}. The access token lives 30 days (used only
// when expires_in is missing) and the refresh token 45 days
// (shipping.RefreshTokenLife, which the app applies). The scopes are the ones
// the calls below need.
const (
	defaultAccessLife = 30 * 24 * time.Hour
	oauthScopes       = "cart-read cart-write shipping-calculate shipping-checkout shipping-generate " +
		"shipping-print shipping-tracking shipping-cancel orders-read users-read"
)

// Check 5: the declared value in a quote.
//
// Assumed: shipment/calculate's products[].insurance_value is the value of
// one unit (Melhor Envio multiplies by quantity), so it is the parcel's value
// divided by its quantity, rounded down to the cent.
const insuranceIsPerUnit = true

// Check 6: the cart.
//
// Assumed: GET /api/v2/me/cart answers {data: [{id, protocol, price, status,
// tags: [{tag, url}]}], last_page}, and FindInCart pages through it up to
// maxCartPages looking for the tag; the cart holds only unpaid labels.
// shipment/cancel takes order.reason_id "2" (the shipment is not needed) and
// answers a map by order id with canceled true or false.
const (
	maxCartPages   = 5
	cancelReasonID = "2"
)

// Check 7: webhook events.
//
// Assumed: the events that matter are order.posted, order.delivered,
// order.undelivered and order.cancelled (order.canceled too), each with
// data.{id, status, tracking, posted_at, delivered_at, canceled_at,
// updated_at}. Any other event is ErrIgnoredEvent. An event whose own time
// field is absent falls back to data.updated_at. An event with neither (an
// undelivered label may carry none) is ErrIgnoredEvent too, answered 200 and
// stored nowhere: its time must come from the body so that a retry is the
// same event, and the poll supplies it (the app's Poll reads status
// "undelivered" and stores the event stamped with the posting time).
//
// Check 8: authorization failures.
//
// Assumed: 401 is a token Melhor Envio refuses, and 403 is a token without
// the scope the call needs: both ask the owner to connect again.
