package meta

import (
	"bytes"
	"errors"
	"image/jpeg"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestForMeta_SendsWebPAsJPEG(t *testing.T) {
	t.Parallel()
	webpBytes, err := os.ReadFile("testdata/photo.webp")
	if err != nil {
		t.Fatal(err)
	}
	out, name, err := forMeta(appads.Image{Name: "capa", Data: webpBytes})
	if err != nil || name != "capa.jpg" || http.DetectContentType(out) != typeJPEG {
		t.Fatalf("forMeta(webp) = %s %q, %v", http.DetectContentType(out), name, err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() == 0 {
		t.Fatalf("the JPEG does not decode: %v", err)
	}
	same, name, err := forMeta(appads.Image{Data: out})
	if err != nil || name != "foto.jpg" || !bytes.Equal(same, out) {
		t.Errorf("a JPEG is sent as it is: %q, %v", name, err)
	}
	for label, data := range map[string][]byte{
		"empty": nil, "text": []byte("hello, not a photo"), "broken webp": append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), 1, 2, 3),
		"too large": append([]byte{0xff, 0xd8, 0xff}, make([]byte, maxImageBytes)...),
	} {
		if _, _, err := forMeta(appads.Image{Data: data}); !errors.Is(err, ErrBadImage) || !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: %v, want ErrBadImage", label, err)
		}
	}
}

func TestRegainAccess_ReadsTheLongestWait(t *testing.T) {
	t.Parallel()
	h := func(v string) http.Header { return http.Header{headerBusinessUsage: {v}} }
	tests := []struct {
		header http.Header
		want   time.Duration
	}{
		{h(`{"123":[{"type":"ads_management","estimated_time_to_regain_access":3},{"estimated_time_to_regain_access":12}],"9":[{"estimated_time_to_regain_access":5}]}`), 12 * time.Minute},
		{h(`{"123":[{"estimated_time_to_regain_access":0}]}`), 0},
		{h(`{"123":[{"estimated_time_to_regain_access":` + strconv.Itoa(maxRegainMinutes+1) + `}]}`), 0},
		{h(`not json`), 0},
		{http.Header{}, 0},
	}
	for _, tt := range tests {
		if got := regainAccess(tt.header); got != tt.want {
			t.Errorf("regainAccess(%v) = %s, want %s", tt.header, got, tt.want)
		}
	}
	busy := statusError(call{method: "GET", path: "/x"}, 400,
		h(`{"1":[{"estimated_time_to_regain_access":4}]}`), []byte(`{"error":{"code":80004}}`))
	if !errors.Is(busy, appads.ErrMetaBusy) || appads.RetryAfter(busy) != 4*time.Minute {
		t.Errorf("busy = %v, retry after %s", busy, appads.RetryAfter(busy))
	}
}

func TestStatusError_BudgetLimitComesBeforeBusy(t *testing.T) {
	t.Parallel()
	for _, code := range []int{17, 100} {
		raw := []byte(`{"error":{"code":` + strconv.Itoa(code) + `,"error_subcode":` + strconv.Itoa(budgetLimitSubcode) + `}}`)
		err := statusError(call{method: "POST", path: "/1"}, 400, nil, raw)
		if !errors.Is(err, appads.ErrBudgetLimitAtMeta) || errors.Is(err, appads.ErrMetaBusy) {
			t.Errorf("code %d: %v, want ErrBudgetLimitAtMeta", code, err)
		}
	}
}

func TestStateOf_MapsMetaToTheAdState(t *testing.T) {
	t.Parallel()
	ad := func(effective, campaign string) adStateResponse {
		var a adStateResponse
		a.EffectiveStatus, a.Campaign.Status = effective, campaign
		return a
	}
	tests := []struct {
		name    string
		ad      adStateResponse
		account int
		want    appads.AdState
	}{
		{"in review", ad("PENDING_REVIEW", "PAUSED"), 1, appads.AdState{Review: appads.ReviewPending, Campaign: appads.RunPaused}},
		{"in process", ad("IN_PROCESS", "ACTIVE"), 1, appads.AdState{Review: appads.ReviewPending, Campaign: appads.RunActive}},
		{"running", ad("ACTIVE", "ACTIVE"), 1, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunActive}},
		{"paused in Ads Manager", ad("CAMPAIGN_PAUSED", "PAUSED"), 1, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunPaused}},
		{"archived", ad("ARCHIVED", "ARCHIVED"), 1, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunDeleted}},
		{"campaign archived", ad("CAMPAIGN_PAUSED", "ARCHIVED"), 1, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunArchived}},
		{"no campaign", ad("ACTIVE", ""), 1, appads.AdState{Review: appads.ReviewApproved}},
		{"ad paused in Ads Manager", ad("PAUSED", "ACTIVE"), 1, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunPaused}},
		{"ad set paused", ad("ADSET_PAUSED", "ACTIVE"), 1, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunPaused}},
		{"billing info", ad("PENDING_BILLING_INFO", "ACTIVE"), 1, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunActive, Issue: ads.IssueBilling}},
		{"unsettled", ad("ACTIVE", "ACTIVE"), 3, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunActive, Issue: ads.IssueBilling}},
		{"grace period", ad("ACTIVE", "ACTIVE"), 9, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunActive, Issue: ads.IssueBilling}},
		{"disabled", ad("ACTIVE", "ACTIVE"), 2, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunActive, Issue: ads.IssueAccountDisabled}},
		{"closed", ad("ACTIVE", "ACTIVE"), 101, appads.AdState{Review: appads.ReviewApproved, Campaign: appads.RunActive, Issue: ads.IssueAccountDisabled}},
	}
	for _, tt := range tests {
		if got := stateOf(tt.ad, accountResponse{AccountStatus: tt.account}); got != tt.want {
			t.Errorf("%s: %+v, want %+v", tt.name, got, tt.want)
		}
	}
	rejected := ad("DISAPPROVED", "ACTIVE")
	rejected.ReviewFeedback = map[string]map[string]string{
		"placement_specific": {"b": "Texto demais na imagem.", "a": "O anúncio promete demais."},
		"global":             {"z": "O anúncio promete demais.", "y": "Produto não permitido."},
	}
	got := stateOf(rejected, accountResponse{AccountStatus: 1})
	want := "Produto não permitido. O anúncio promete demais. Texto demais na imagem."
	if got.Review != appads.ReviewRejected || got.Reason != want {
		t.Errorf("rejected = %+v, want the reason %q", got, want)
	}
}
