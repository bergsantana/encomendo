package meta_test

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestParseWebhook_ReadsTheLeadgenChanges(t *testing.T) {
	t.Parallel()
	body := `{"object":"page","entry":[
		{"id":"100200","time":1764849600,"changes":[
			{"field":"leadgen","value":{"leadgen_id":"444555","page_id":"100200","form_id":"611","ad_id":"9001","adgroup_id":"8","created_time":1764849600}},
			{"field":"feed","value":{"item":"post"}},
			{"field":"leadgen","value":{"leadgen_id":"../x","page_id":"100200"}},
			{"field":"leadgen","value":{"leadgen_id":777,"page_id":300400,"created_time":"1764849601"}}]},
		{"id":"300400","changes":[{"field":"leadgen","value":{"leadgen_id":"888","form_id":"bad id"}},
			{"field":"leadgen","value":{"leadgen_id":"889","full_name":"never read"}}]}]}`
	got, err := meta.ParseWebhook([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := []appleads.Change{
		{PageID: "100200", LeadgenID: "444555", FormID: "611", MetaAdID: "9001", CreatedAt: time.Unix(1764849600, 0).UTC()},
		{PageID: "300400", LeadgenID: "777", CreatedAt: time.Unix(1764849601, 0).UTC()},
		{PageID: "300400", LeadgenID: "889"},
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

func TestParseWebhook_OtherObjectsAndBadBodies(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"WhatsApp":   `{"object":"whatsapp_business_account","entry":[{"id":"1","changes":[{"field":"messages","value":{}}]}]}`,
		"no changes": `{"object":"page","entry":[]}`,
	} {
		if got, err := meta.ParseWebhook([]byte(body)); err != nil || len(got) != 0 {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	for name, body := range map[string]string{
		"not JSON": `object=page`, "no object": `{"entry":[]}`, "no entry": `{"object":"page"}`,
		"entry not a list": `{"object":"page","entry":{}}`, "empty": ``,
	} {
		if _, err := meta.ParseWebhook([]byte(body)); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}
