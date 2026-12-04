package respond

import (
	"fmt"
	"testing"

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
