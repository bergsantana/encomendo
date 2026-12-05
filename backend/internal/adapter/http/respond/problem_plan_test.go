package respond

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

// A plan without the feature has its own code, before the generic 403, so
// the web shows the upsell (ADR 0049 section 13).
func TestProblemFor_FeatureNotInPlan(t *testing.T) {
	t.Parallel()
	p := problemFor(fmt.Errorf("list the ads: %w", billing.ErrFeatureNotInPlan))
	if p.Status != http.StatusForbidden || p.Code != "plan_feature_unavailable" || p.Title != "Disponível nos planos Profissional e Avançado." {
		t.Errorf("problem = %+v", p)
	}
}
