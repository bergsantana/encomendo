package handler_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// membershipCases is a fake apptenancy.MyMembership answering a fixed view
// or err, and recording the input.
type membershipCases struct {
	view apptenancy.MyMembershipView
	err  error
	got  *apptenancy.SetNotificationsInput
}

func (u *membershipCases) Mine(context.Context) (apptenancy.MyMembershipView, error) {
	return u.view, u.err
}

func (u *membershipCases) SetNotifications(_ context.Context, in apptenancy.SetNotificationsInput) (apptenancy.MyMembershipView, error) {
	u.got = &in
	return u.view, u.err
}

func membershipHandler(t *testing.T, uc *membershipCases) *handler.Membership {
	t.Helper()
	return membershipHandlerWith(t, uc, false)
}

func membershipHandlerWith(t *testing.T, uc *membershipCases, leads bool) *handler.Membership {
	t.Helper()
	h, err := handler.NewMembership(handler.MembershipDeps{UseCases: uc, Log: slog.New(slog.DiscardHandler), Leads: leads})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func myMembership() apptenancy.MyMembershipView {
	return apptenancy.MyMembershipView{
		Store: shared.TenantID(mustID("01936d1e-8b5a-7c2e-9f3a-00000000a0c1")), StoreName: "Altar PM", Role: shared.RoleAdmin,
		NotifyStoreOrders: true, Version: 4,
	}
}

func TestMembership_Get(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/membership", nil)
	rec := httptest.NewRecorder()
	membershipHandler(t, &membershipCases{view: myMembership()}).Get(rec, r)
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || got["storeId"] != "01936d1e-8b5a-7c2e-9f3a-00000000a0c1" || got["storeName"] != "Altar PM" ||
		got["role"] != "admin" || got["notifyStoreOrders"] != true || got["version"] != float64(4) || len(got) != 5 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestMembership_NewLeadSwitchOnlyWithMetaOn(t *testing.T) {
	t.Parallel()

	for _, leads := range []bool{false, true} {
		v := myMembership()
		v.NotifyNewLeads = false
		uc := &membershipCases{view: v}
		r := httptest.NewRequest(http.MethodPut, "/api/v1/admin/membership/notifications",
			strings.NewReader(`{"storeOrders":true,"newLeads":true,"version":4}`))
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		membershipHandlerWith(t, uc, leads).SetNotifications(rec, r)
		checkContract(t, r, rec)
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		_, present := got["notifyNewLeads"]
		if rec.Code != http.StatusOK || present != leads || (leads && got["notifyNewLeads"] != false) {
			t.Errorf("leads %v: %d %s", leads, rec.Code, rec.Body.String())
		}
		if (uc.got.NewLeads != nil) != leads || (leads && !*uc.got.NewLeads) {
			t.Errorf("leads %v: input %+v", leads, uc.got)
		}
	}
}

func TestMembership_Get_Refusals(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		want int
		code string
	}{
		"no caller":           {shared.ErrUnauthenticated, http.StatusUnauthorized, "unauthenticated"},
		"a client token":      {shared.ErrForbidden, http.StatusForbidden, "forbidden"},
		"a membership gone":   {shared.ErrNotFound, http.StatusForbidden, "forbidden"},
		"a store that failed": {shared.ErrUnavailable, http.StatusServiceUnavailable, ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/membership", nil)
		rec := httptest.NewRecorder()
		membershipHandler(t, &membershipCases{err: c.err}).Get(rec, r)
		checkContract(t, r, rec)
		var p map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if rec.Code != c.want || (c.code != "" && p["code"] != c.code) {
			t.Errorf("%s: %d %v, want %d %s", name, rec.Code, p, c.want, c.code)
		}
	}
}

func TestMembership_SetNotifications(t *testing.T) {
	t.Parallel()

	put := func(uc *membershipCases, body string) (*http.Request, *httptest.ResponseRecorder) {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/admin/membership/notifications", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		membershipHandler(t, uc).SetNotifications(rec, r)
		return r, rec
	}

	uc := &membershipCases{view: myMembership()}
	r, rec := put(uc, `{"storeOrders":false,"version":4}`)
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	if rec.Code != http.StatusOK || uc.got == nil || uc.got.StoreOrders || uc.got.Version != 4 {
		t.Errorf("%d %s, input %+v", rec.Code, rec.Body.String(), uc.got)
	}

	for name, c := range map[string]struct {
		err  error
		body string
		want int
		code string
	}{
		"no version":        {nil, `{"storeOrders":true}`, http.StatusBadRequest, "invalid"},
		"no switch":         {nil, `{"version":4}`, http.StatusBadRequest, "invalid"},
		"a text switch":     {nil, `{"storeOrders":"sim","version":4}`, http.StatusBadRequest, "invalid"},
		"an unknown key":    {nil, `{"storeOrders":true,"version":4,"role":"owner"}`, http.StatusBadRequest, "invalid"},
		"a stale version":   {shared.ErrVersionConflict, `{"storeOrders":true,"version":1}`, http.StatusConflict, "version_conflict"},
		"no caller":         {shared.ErrUnauthenticated, `{"storeOrders":true,"version":4}`, http.StatusUnauthorized, "unauthenticated"},
		"a client token":    {shared.ErrForbidden, `{"storeOrders":true,"version":4}`, http.StatusForbidden, "forbidden"},
		"a membership gone": {shared.ErrNotFound, `{"storeOrders":true,"version":4}`, http.StatusForbidden, "forbidden"},
	} {
		uc := &membershipCases{err: c.err}
		r, rec := put(uc, c.body)
		checkContract(t, r, rec)
		var p map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if rec.Code != c.want || p["code"] != c.code {
			t.Errorf("%s: %d %v, want %d %s", name, rec.Code, p, c.want, c.code)
		}
		if c.want == http.StatusBadRequest && uc.got != nil {
			t.Errorf("%s: the use case was called with %+v", name, uc.got)
		}
	}
}

func TestMembership_NeedsItsParts(t *testing.T) {
	t.Parallel()

	if _, err := handler.NewMembership(handler.MembershipDeps{Log: slog.New(slog.DiscardHandler)}); err == nil {
		t.Error("no use case: want an error")
	}
	if _, err := handler.NewMembership(handler.MembershipDeps{UseCases: &membershipCases{}}); err == nil {
		t.Error("no logger: want an error")
	}
}
