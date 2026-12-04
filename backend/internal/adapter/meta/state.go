package meta

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

// adStateResponse is GET /{ad}?fields=effective_status,ad_review_feedback,
// campaign{status}.
type adStateResponse struct {
	EffectiveStatus string `json:"effective_status"`
	// ReviewFeedback is {"global": {"POLICY": "reason"}, ...}: Meta's
	// reasons by policy, per placement or for the whole ad.
	ReviewFeedback map[string]map[string]string `json:"ad_review_feedback"`
	Campaign       struct {
		Status string `json:"status"`
	} `json:"campaign"`
}

// accountResponse is GET /{act_id}?fields=account_status,disable_reason.
type accountResponse struct {
	AccountStatus int `json:"account_status"`
}

// AdState reads the ad's review and its campaign's status (rejection
// reasons asked in Portuguese, locale=pt_BR) and the ad account's status,
// then maps them as assumptions.go, check 20, says. An ad Meta cannot load
// is an error, never a deleted ad: Meta answers the same for an object the
// token no longer reaches (another ad account after a new login), and the
// worker must not end an ad that may still spend.
func (cl *Client) AdState(ctx context.Context, access appads.Secret, adAccountID string, refs ads.MetaRefs) (appads.AdState, error) {
	if refs.AdID == "" || adAccountID == "" {
		return appads.AdState{}, missing("ad id or ad account id")
	}
	var ad adStateResponse
	err := cl.do(ctx, call{method: http.MethodGet, path: "/" + url.PathEscape(refs.AdID), token: access, out: &ad, read: true,
		query: url.Values{"fields": {"effective_status,ad_review_feedback,campaign{status}"}, "locale": {reviewLocale}}})
	if err != nil {
		return appads.AdState{}, err
	}
	var acct accountResponse
	err = cl.do(ctx, call{method: http.MethodGet, path: "/" + url.PathEscape(adAccountID), token: access, out: &acct, read: true,
		query: url.Values{"fields": {"account_status,disable_reason"}}})
	if err != nil {
		return appads.AdState{}, err
	}
	return stateOf(ad, acct), nil
}

// stateOf maps Meta's answers to an AdState (check 20).
func stateOf(ad adStateResponse, acct accountResponse) appads.AdState {
	st := appads.AdState{Review: appads.ReviewApproved, Campaign: runStateOf(ad), Issue: issueOf(ad, acct)}
	switch ad.EffectiveStatus {
	case "PENDING_REVIEW", "IN_PROCESS":
		st.Review = appads.ReviewPending
	case "DISAPPROVED":
		st.Review, st.Reason = appads.ReviewRejected, reviewReason(ad.ReviewFeedback)
	}
	return st
}

// runStateOf is the state the store sees: deleted or archived when the ad
// is, paused when the ad or its ad set was paused in Ads Manager, else the
// campaign's. A campaign Meta did not name is unknown (""), and the worker
// changes nothing on it.
func runStateOf(ad adStateResponse) appads.RunState {
	switch ad.EffectiveStatus {
	case "DELETED", "ARCHIVED":
		return appads.RunDeleted
	case "PAUSED", "ADSET_PAUSED":
		return appads.RunPaused
	}
	switch s := appads.RunState(ad.Campaign.Status); s {
	case appads.RunActive, appads.RunPaused, appads.RunArchived, appads.RunDeleted:
		return s
	}
	return ""
}

func issueOf(ad adStateResponse, acct accountResponse) ads.Issue {
	switch {
	case slices.Contains(accountDisabledStatuses, acct.AccountStatus):
		return ads.IssueAccountDisabled
	case slices.Contains(accountBillingStatuses, acct.AccountStatus), ad.EffectiveStatus == "PENDING_BILLING_INFO":
		return ads.IssueBilling
	}
	return ads.IssueNone
}

// reviewReason joins Meta's reasons as Meta wrote them: the whole ad's
// first, then each placement's, every group in policy order, each reason
// once.
func reviewReason(feedback map[string]map[string]string) string {
	groups := make([]string, 0, len(feedback))
	for g := range feedback {
		groups = append(groups, g)
	}
	slices.SortFunc(groups, func(a, b string) int {
		switch {
		case a == "global":
			return -1
		case b == "global":
			return 1
		}
		return strings.Compare(a, b)
	})
	var reasons []string
	for _, g := range groups {
		policies := make([]string, 0, len(feedback[g]))
		for p := range feedback[g] {
			policies = append(policies, p)
		}
		slices.Sort(policies)
		for _, p := range policies {
			if r := strings.TrimSpace(feedback[g][p]); r != "" && !slices.Contains(reasons, r) {
				reasons = append(reasons, r)
			}
		}
	}
	return strings.Join(reasons, " ")
}
