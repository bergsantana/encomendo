package meta_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestParseWhatsAppWebhook_ReadsStatusesStopsTemplatesAndQuality(t *testing.T) {
	t.Parallel()
	body := `{"object":"whatsapp_business_account","entry":[
		{"id":"105000001","changes":[
			{"field":"messages","value":{"messaging_product":"whatsapp","metadata":{"phone_number_id":"106000001"},
				"statuses":[
					{"id":"wamid.AAA=","status":"delivered","timestamp":"1764849600","recipient_id":"5511999990009"},
					{"id":"wamid.BBB=","status":"failed","timestamp":"1764849601","recipient_id":"5511999990009","errors":[{"code":131050,"title":"x"}]},
					{"id":"wamid.CCC=","status":"deleted","timestamp":"1764849602"},
					{"id":"bad id!","status":"read"}],
				"messages":[
					{"from":"551199998888","id":"wamid.STOP1","timestamp":"1764849603","type":"text","text":{"body":" Parar. "}},
					{"from":"5511999998888","id":"wamid.HI","timestamp":"1764849603","type":"text","text":{"body":"Oi, quero parar de receber?"}},
					{"from":"5511999998888","id":"wamid.STOP2","timestamp":"1764849604","type":"button","button":{"text":"PARE"}},
					{"from":"5511999998888","id":"wamid.STOP3","type":"interactive","interactive":{"button_reply":{"title":"Descadastrar"}}},
					{"from":"5511999998888","id":"wamid.IMG","type":"image","image":{"caption":"parar"}},
					{"from":"+55 11","id":"wamid.BADFROM","type":"text","text":{"body":"parar"}}]}},
			{"field":"message_template_status_update","value":{"event":"REJECTED","message_template_id":107000001,"message_template_name":"natal_ab12cd34","reason":"INVALID_FORMAT"}},
			{"field":"message_template_status_update","value":{"event":"APPROVED","message_template_id":"107000002","reason":"NONE"}},
			{"field":"phone_number_quality_update","value":{"display_phone_number":"+55 11 97000-0001","event":"UPGRADE","current_limit":"TIER_2K"}},
			{"field":"account_update","value":{"event":"VERIFIED"}}]},
		{"id":"not-a-waba","changes":[{"field":"message_template_status_update","value":{"event":"APPROVED","message_template_id":"1"}}]}]}`
	got, err := meta.ParseWhatsAppWebhook([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	at := func(s int64) time.Time { return time.Unix(s, 0).UTC() }
	const waba = "105000001"
	want := []appcampaigns.Change{
		{WABAID: waba, Kind: appcampaigns.EventMessageStatus, RefID: "wamid.AAA=", Status: "delivered", OccurredAt: at(1764849600)},
		{WABAID: waba, Kind: appcampaigns.EventMessageStatus, RefID: "wamid.BBB=", Status: "failed", ErrorCode: 131050, OccurredAt: at(1764849601)},
		{WABAID: waba, Kind: appcampaigns.EventStop, RefID: "wamid.STOP1", From: "551199998888", OccurredAt: at(1764849603)},
		{WABAID: waba, Kind: appcampaigns.EventStop, RefID: "wamid.STOP2", From: "5511999998888", OccurredAt: at(1764849604)},
		{WABAID: waba, Kind: appcampaigns.EventStop, RefID: "wamid.STOP3", From: "5511999998888"},
		{WABAID: waba, Kind: appcampaigns.EventTemplateStatus, RefID: "107000001", Status: "REJECTED", Reason: "INVALID_FORMAT"},
		{WABAID: waba, Kind: appcampaigns.EventTemplateStatus, RefID: "107000002", Status: "APPROVED"},
		{WABAID: waba, Kind: appcampaigns.EventQuality, RefID: "5511970000001"},
	}
	if len(got) != len(want) {
		t.Fatalf("changes = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("change %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseWhatsAppWebhook_NeverKeepsTheTextOrTheRecipient(t *testing.T) {
	t.Parallel()
	body := `{"object":"whatsapp_business_account","entry":[{"id":"105000001","changes":[{"field":"messages","value":{
		"statuses":[{"id":"wamid.A","status":"sent","recipient_id":"5511912345678"}],
		"messages":[{"from":"5511987654321","id":"wamid.B","type":"text","text":{"body":"Parar"}}]}}]}]}`
	got, err := meta.ParseWhatsAppWebhook([]byte(body))
	if err != nil || len(got) != 2 {
		t.Fatalf("changes = %+v, %v", got, err)
	}
	for _, c := range got {
		if strings.Contains(c.From+c.RefID+c.Status+c.Reason, "5511912345678") || strings.Contains(c.RefID+c.Status+c.Reason, "Parar") {
			t.Errorf("a change kept the recipient or the text: %+v", c)
		}
	}
}

func TestParseWhatsAppWebhook_LongReasonIsCut(t *testing.T) {
	t.Parallel()
	body := `{"object":"whatsapp_business_account","entry":[{"id":"105000001","changes":[{"field":"message_template_status_update",
		"value":{"event":"REJECTED","message_template_id":"7","reason":"` + strings.Repeat("é", 1200) + `"}}]}]}`
	got, err := meta.ParseWhatsAppWebhook([]byte(body))
	if err != nil || len(got) != 1 || len([]rune(got[0].Reason)) != 1000 {
		t.Fatalf("changes = %d, %v", len(got), err)
	}
}

func TestParseWhatsAppWebhook_OtherObjectsAndBadBodies(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"a Page":     `{"object":"page","entry":[{"id":"1","changes":[{"field":"leadgen","value":{"leadgen_id":"2"}}]}]}`,
		"no changes": `{"object":"whatsapp_business_account","entry":[]}`,
		"bad value":  `{"object":"whatsapp_business_account","entry":[{"id":"1","changes":[{"field":"messages","value":"x"}]}]}`,
	} {
		if got, err := meta.ParseWhatsAppWebhook([]byte(body)); err != nil || len(got) != 0 {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	for name, body := range map[string]string{
		"not JSON": `object=x`, "no object": `{"entry":[]}`, "no entry": `{"object":"whatsapp_business_account"}`, "empty": ``,
	} {
		if _, err := meta.ParseWhatsAppWebhook([]byte(body)); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}
