package respond

import (
	"errors"
	"fmt"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Each error of the ads context keeps its meaning ahead of the shared
// sentinel it matches; Meta refusing the store's token is never a 401.
func TestProblemFor_Ads(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
		title  string
	}{
		"no connection":        {appads.ErrNotConnected, 409, CodeMetaNotConnected, "Conecte a Meta em Configurações › Anúncios."},
		"a refused token":      {fmt.Errorf("x: %w", ads.ErrReconnectNeeded), 409, CodeMetaNotConnected, ""},
		"Meta down":            {fmt.Errorf("x: %w", appads.ErrMetaUnavailable), 503, CodeProviderUnavailable, appads.MsgMetaUnavailable},
		"Meta busy":            {appads.ErrMetaBusy, 503, CodeProviderUnavailable, "Não foi possível falar com a Meta agora. Tente de novo em instantes."},
		"Meta off":             {appads.ErrMetaOff, 404, CodeNotFound, ""},
		"a refusal by Meta":    {fmt.Errorf("x: %w", &appads.RefusedError{Code: 100, Message: "bad"}), 422, CodeProviderRefused, appads.MsgMetaRefused},
		"a bare refused token": {fmt.Errorf("x: %w", appads.ErrMetaUnauthorized), 409, CodeMetaNotConnected, ""},
		"an ad account in $":   {shared.NewValidationError(shared.FieldError{Field: "adAccountId", Message: ads.MsgAdAccountNotBRL}), 400, CodeInvalid, ""},
		"a refused move":       {&appads.MoveRefusedError{Title: appads.MsgCannotPause}, 409, CodeInvalidTransition, appads.MsgCannotPause},
		"a send running":       {fmt.Errorf("x: %w", ads.ErrSubmitInProgress), 409, CodeConflict, msgAdSending},
		"still choosing":       {appads.ErrConnectionIncomplete, 409, CodeMetaNotConnected, appads.MsgConnectFinish},
		"page off the air":     {appads.ErrStoreNotPublished, 409, CodeStoreNotPublished, msgAdStoreNotOnAir},
		"no key":               {appads.ErrIdempotencyKeyRequired, 400, CodeIdempotencyKeyMissing, msgAdKeyMissing},
		"no such ad":           {appads.ErrAdNotFound, 404, CodeNotFound, ""},
		"a draft kept, broken": {&appads.DraftKeptError{Err: errors.New("disk")}, 500, CodeInternal, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := problemFor(tc.err)
			if p.Status != tc.status || p.Code != tc.code || (tc.title != "" && p.Title != tc.title) {
				t.Errorf("problem = %d %s %q, want %d %s %q", p.Status, p.Code, p.Title, tc.status, tc.code, tc.title)
			}
		})
	}
}

// A budget change past the limit carries when the next is allowed, and a
// draft kept after Meta failed is named, with the ad's own refusal title.
func TestProblemFor_AdsCarryTheirExtras(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 4, 13, 1, 0, 0, time.FixedZone("BRT", -3*3600))
	p := problemFor(&appads.BudgetLimitError{RetryAt: at, Title: "Tente de novo às 13:01."})
	if p.Status != 409 || p.Code != CodeBudgetChangeLimit || p.RetryAt == nil || !p.RetryAt.Equal(at) || p.RetryAt.Location() != time.UTC {
		t.Errorf("limit = %+v", p)
	}
	id := shared.ID{1}
	p = problemFor(fmt.Errorf("x: %w", &appads.DraftKeptError{Ad: id, Name: "Banco", Err: &appads.RefusedError{Code: 100}}))
	if p.Code != CodeProviderRefused || p.Title != appads.MsgAdRefused || len(p.References) != 1 || p.References[0].ID != id.String() {
		t.Errorf("refused draft = %+v", p)
	}
	p = problemFor(&appads.DraftKeptError{Ad: id, Name: "Banco", Err: appads.ErrMetaBusy})
	if p.Code != CodeProviderUnavailable || p.Title != appads.MsgMetaUnavailable || len(p.References) != 1 {
		t.Errorf("unavailable draft = %+v", p)
	}
	p = problemFor(&appads.DraftKeptError{Ad: id, Name: "Banco", Err: ads.ErrReconnectNeeded})
	if p.Code != CodeMetaNotConnected || p.References != nil {
		t.Errorf("refused token draft = %+v", p)
	}
}
