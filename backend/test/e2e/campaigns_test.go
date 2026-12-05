//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// campaignsOn reports whether the stack serves Campanhas de WhatsApp
// (META_ENABLED and META_WHATSAPP_CONFIG_ID; ADR 0043, phase 5).
func campaignsOn(t *testing.T, owner *session) bool {
	t.Helper()
	return call(t, "GET", "/api/v1/admin/campaigns/whatsapp/account", nil, owner.access).Status == 200
}

// fakeLever posts form values to one of the fake Meta's /dev levers and
// decodes its JSON answer into dst (nil to drop it).
func fakeLever(t *testing.T, path string, form url.Values, dst any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, fakeMetaURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("fake Meta %s answered %d %s", path, res.StatusCode, raw)
	}
	if dst != nil {
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatalf("fake Meta %s: %v", path, err)
		}
	}
}

// connectWhatsApp runs "Conectar o WhatsApp" as the admin does after Meta's
// popup: the fake issues a signup, and the API checks its ids with Meta.
func connectWhatsApp(t *testing.T, owner *session) {
	t.Helper()
	start := must(t, call(t, "POST", "/api/v1/admin/campaigns/whatsapp/signup", map[string]any{}, owner.access), 200, "start the signup")
	var signup struct {
		Code          string `json:"code"`
		WABAID        string `json:"wabaId"`
		PhoneNumberID string `json:"phoneNumberId"`
	}
	fakeLever(t, "/dev/whatsapp/signup", url.Values{"kind": {"cloud"}}, &signup)
	acc := must(t, call(t, "POST", "/api/v1/admin/campaigns/whatsapp/account", map[string]any{
		"state": start.str("state"), "code": signup.Code, "wabaId": signup.WABAID, "phoneNumberId": signup.PhoneNumberID,
	}, owner.access), 200, "complete the signup")
	if acc.str("state") != "connected" {
		t.Fatalf("account = %v", acc.Body)
	}
	again := call(t, "POST", "/api/v1/admin/campaigns/whatsapp/account", map[string]any{
		"state": start.str("state"), "code": signup.Code, "wabaId": signup.WABAID, "phoneNumberId": signup.PhoneNumberID,
	}, owner.access)
	if again.Status != 400 || !hasFieldError(again, "state") {
		t.Errorf("a spent state answered %d %v", again.Status, again.Body)
	}
}

// approveTemplate approves the store's template with metaName at the fake
// Meta, which posts the review webhook.
func approveTemplate(t *testing.T, metaName string) {
	t.Helper()
	var state struct {
		Templates []struct{ ID, Name string } `json:"templates"`
	}
	getJSON(t, fakeMetaURL+"/dev/whatsapp", &state)
	for _, tpl := range state.Templates {
		if tpl.Name == metaName {
			fakeLever(t, "/dev/whatsapp/templates/review", url.Values{"id": {tpl.ID}, "event": {"APPROVED"}}, nil)
			return
		}
	}
	t.Fatalf("the fake Meta has no template %s", metaName)
}

// Phase 5 of ADR 0043 against the stack and the fake Meta: a form with the
// opt-in opens an aceite, a "Parar" from the 12-digit wa_id closes it, staff
// mark it again, a template approved by the fake goes into a campaign whose
// count and cost come from the server, and another store sees none of it.
func TestCampaigns_FromAnAceiteToASend(t *testing.T) {
	t.Parallel()
	s := newOrdersStore(t)
	if !metaOn(t, s.owner) || !campaignsOn(t, s.owner) {
		t.Skip("campaigns are off on this stack: start it with COMPOSE_PROFILES=ads, META_ENABLED=true and META_WHATSAPP_CONFIG_ID")
	}
	page := connectMeta(t, s.owner)
	connectWhatsApp(t, s.owner)
	phone := fmt.Sprintf("929%08d", 60_000_000+time.Now().UnixNano()%10_000_000)
	sendForm(t, page, "Maria Souza", phone)
	var lead map[string]any
	waitFor(t, "the Interessado of the form", func() bool { lead = leadByPhone(t, s.owner, phone); return lead != nil })
	news := "/api/v1/admin/leads/" + lead["id"].(string) + "/whatsapp-news"
	waitFor(t, "the form's aceite", func() bool {
		return call(t, "GET", news, nil, s.owner.access).Body["subscribed"] == true
	})

	// WhatsApp reports the mobile without its ninth digit: 55 + DDD + 8.
	fakeLever(t, "/dev/whatsapp/messages/inbound", url.Values{"from": {"55" + phone[:2] + phone[3:]}, "text": {"PARAR"}}, nil)
	waitFor(t, "the stop", func() bool { return call(t, "GET", news, nil, s.owner.access).Body["subscribed"] == false })
	marked := must(t, call(t, "PUT", news, map[string]any{"subscribed": true}, s.owner.access), 200, "staff mark the aceite")
	if marked.Body["subscribed"] != true || len(marked.Body["history"].([]any)) != 2 {
		t.Fatalf("aceite = %v", marked.Body)
	}

	key := map[string]string{"Idempotency-Key": unique("tpl")}
	tpl := must(t, callWith(t, "POST", "/api/v1/admin/message-templates", map[string]any{
		"name": "Novidades de dezembro", "body": "Oi, {{1}}! Chegaram as novidades de dezembro.",
	}, s.owner.access, key), 201, "create the template")
	approveTemplate(t, tpl.str("metaName"))
	waitFor(t, "the template's approval", func() bool {
		for _, it := range must(t, call(t, "GET", "/api/v1/admin/message-templates", nil, s.owner.access), 200, "templates").Body["items"].([]any) {
			if m := it.(map[string]any); m["id"] == tpl.str("id") {
				return m["status"] == "approved"
			}
		}
		return false
	})

	audience := map[string]any{"kind": "leads", "leadStatus": "new"}
	draft := must(t, call(t, "POST", "/api/v1/admin/campaigns", map[string]any{
		"name": "Dezembro", "templateId": tpl.str("id"), "audience": audience,
	}, s.owner.access), 201, "create the campaign")
	preview := draft.Body["preview"].(map[string]any)
	if preview["recipients"].(float64) < 1 || preview["costPerMessage"] == nil {
		t.Fatalf("preview = %v", preview)
	}
	id := draft.str("id")
	stale := callWith(t, "POST", "/api/v1/admin/campaigns/"+id+"/send", map[string]any{
		"version": draft.Body["version"], "expectedRecipients": preview["recipients"].(float64) + 1,
	}, s.owner.access, map[string]string{"Idempotency-Key": unique("send")})
	if stale.Status != 409 || stale.str("code") != "audience_changed" {
		t.Fatalf("a stale count answered %d %v", stale.Status, stale.Body)
	}
	sent := must(t, callWith(t, "POST", "/api/v1/admin/campaigns/"+id+"/send", map[string]any{
		"version": draft.Body["version"], "expectedRecipients": preview["recipients"],
	}, s.owner.access, map[string]string{"Idempotency-Key": unique("send")}), 200, "send the campaign")
	if sent.str("status") != "sending" {
		t.Fatalf("campaign = %v", sent.Body)
	}
	assertNoPhone(t, sent, phone)

	other := newOrdersStore(t)
	if got := call(t, "GET", "/api/v1/admin/campaigns/"+id, nil, other.owner.access); got.Status != 404 {
		t.Errorf("another store read the campaign: %d", got.Status)
	}
	if got := call(t, "GET", news, nil, other.owner.access); got.Status != 404 {
		t.Errorf("another store read the aceite: %d", got.Status)
	}
	cancelled := must(t, call(t, "POST", "/api/v1/admin/campaigns/"+id+"/cancel", map[string]any{
		"version": must(t, call(t, "GET", "/api/v1/admin/campaigns/"+id, nil, s.owner.access), 200, "campaign").Body["version"],
	}, s.owner.access), 200, "cancel the campaign")
	if cancelled.str("status") != "cancelled" {
		t.Errorf("cancelled = %v", cancelled.Body)
	}
	assertNoPhone(t, cancelled, phone)
}

// assertNoPhone fails when an answer carries the person's number.
func assertNoPhone(t *testing.T, a answer, digits string) {
	t.Helper()
	raw, err := json.Marshal(a.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), digits[len(digits)-8:]) {
		t.Errorf("an answer lists the number: %s", raw)
	}
}
