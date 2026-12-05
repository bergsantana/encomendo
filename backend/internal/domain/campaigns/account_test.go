package campaigns

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func validAccount() AccountSpec {
	return AccountSpec{
		TenantID: testTenant, WABAID: testWABA, PhoneNumberID: testNumID, Token: testSealed, By: testUser, Now: testNow,
		Info: NumberInfo{
			Phone: testPhone, DisplayName: " Loja ", NameStatus: NameApproved, Quality: QualityHigh, MessagingLimit: 250,
			BillingReady: boolPtr(true),
		},
	}
}

func TestConnect(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		mod   func(*AccountSpec)
		field string
	}{
		{"valid", func(*AccountSpec) {}, ""},
		{"no tenant", func(s *AccountSpec) { s.TenantID = shared.TenantID{} }, "id"},
		{"no member", func(s *AccountSpec) { s.By = shared.UserID{} }, "id"},
		{"no token", func(s *AccountSpec) { s.Token = ads.Sealed{} }, "id"},
		{"no time", func(s *AccountSpec) { s.Now = time.Time{} }, "id"},
		{"bad account id", func(s *AccountSpec) { s.WABAID = "x" }, "phoneNumberId"},
		{"bad number id", func(s *AccountSpec) { s.PhoneNumberID = "" }, "phoneNumberId"},
		{"no Brazilian number", func(s *AccountSpec) { s.Info.Phone = "15551234567" }, "phoneNumberId"},
		{"negative limit", func(s *AccountSpec) { s.Info.MessagingLimit = -1 }, "phoneNumberId"},
	}
	for _, tt := range tests {
		a, err := Connect(func() AccountSpec { s := validAccount(); tt.mod(&s); return s }())
		if tt.field != "" {
			if !hasField(err, tt.field) {
				t.Errorf("%s: %v", tt.name, err)
			}
			continue
		}
		if err != nil || a.State() != AccountConnected || a.Info().DisplayName != "Loja" || a.Version() != 0 ||
			a.TenantID() != testTenant || a.WABAID() != testWABA || a.PhoneNumberID() != testNumID ||
			a.ConnectedBy() != testUser || a.ConnectedAt() != testNow || a.CheckedAt() != testNow || a.Coexistence() ||
			a.Token().KeyID != "k1" {
			t.Errorf("%s: %+v, %v", tt.name, a, err)
		}
	}
}

func TestNumberInfo_Normalized(t *testing.T) {
	t.Parallel()
	spec := validAccount()
	billing := true
	spec.Info.NameStatus, spec.Info.Quality, spec.Info.BillingReady = "weird", "great", &billing
	spec.Info.DisplayName = strings.Repeat("é", MaxDisplayName+3)
	a, err := Connect(spec)
	if err != nil {
		t.Fatal(err)
	}
	info := a.Info()
	if info.NameStatus != NamePending || info.Quality != QualityUnknown || len([]rune(info.DisplayName)) != MaxDisplayName {
		t.Errorf("info = %+v", info)
	}
	billing = false
	if !*a.Info().BillingReady {
		t.Error("the account kept the caller's pointer")
	}
}

func TestAccount_ReconnectRefusedRefresh(t *testing.T) {
	t.Parallel()
	a, _ := Connect(validAccount())
	r := a.Record()
	r.Version = 4
	stored, err := RestoreAccount(r)
	if err != nil {
		t.Fatal(err)
	}
	same, _ := Connect(validAccount())
	if stored.Reconnect(same) || stored.Version() != 4 {
		t.Error("the same account reads as another")
	}
	other := validAccount()
	other.WABAID, other.Token = "105000009", ads.Sealed{Ciphertext: []byte("new"), KeyID: "k2"}
	next, _ := Connect(other)
	if !stored.Reconnect(next) || stored.WABAID() != "105000009" || stored.Version() != 4 {
		t.Errorf("reconnect = %+v", stored.Record())
	}
	if stored.Refused(testSealed) || stored.State() != AccountConnected {
		t.Error("an old token marked the new signup")
	}
	if !stored.Refused(other.Token) || stored.State() != AccountNeedsReconnect || stored.Refused(other.Token) {
		t.Error("the refused token did not mark it once")
	}
	later := testNow.Add(time.Hour)
	info := validAccount().Info
	info.Quality, info.MessagingLimit = QualityLow, 2000
	if err := stored.Refresh(info, later); err != nil || stored.Info().Quality != QualityLow || stored.CheckedAt() != later {
		t.Errorf("refresh: %+v, %v", stored.Info(), err)
	}
	info.Phone = "1"
	if err := stored.Refresh(info, later.Add(time.Hour)); err == nil || stored.CheckedAt() != later {
		t.Error("a bad number refreshed the account")
	}
	info.Phone = "5511912345678"
	if err := stored.Refresh(info, later.Add(time.Hour)); err == nil || stored.CheckedAt() != later {
		t.Error("another number refreshed the account")
	}
}

func TestAccount_ReadyAndIssue(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		mod       func(*AccountRecord)
		title     string
		reconnect bool
		issue     Issue
	}{
		{"ready", func(*AccountRecord) {}, "", false, IssueNone},
		{"billing unknown", func(r *AccountRecord) { r.Info.BillingReady = nil }, "", false, IssueNone},
		{"name pending", func(r *AccountRecord) { r.Info.NameStatus = NamePending }, "", false, IssueNone},
		{"needs reconnect", func(r *AccountRecord) { r.State = AccountNeedsReconnect }, MsgReconnect, true, IssueWhatsAppReconnect},
		{"no billing", func(r *AccountRecord) { r.Info.BillingReady = boolPtr(false) }, MsgNoBilling, false, IssueBilling},
		{"name refused", func(r *AccountRecord) { r.Info.NameStatus = NameRejected }, MsgNameRefused, false, IssueNone},
	}
	for _, tt := range tests {
		a, _ := Connect(validAccount())
		r := a.Record()
		r.Version = 1
		tt.mod(&r)
		a, err := RestoreAccount(r)
		if err != nil {
			t.Fatal(err)
		}
		err = a.Ready()
		var refusal *AccountRefusal
		switch {
		case tt.title == "" && err != nil:
			t.Errorf("%s: %v", tt.name, err)
		case tt.title != "" && (!errors.As(err, &refusal) || refusal.Title != tt.title || refusal.Reconnect != tt.reconnect ||
			!errors.Is(err, shared.ErrConflict) || !strings.Contains(err.Error(), tt.title)):
			t.Errorf("%s: %v", tt.name, err)
		}
		if a.Issue() != tt.issue {
			t.Errorf("%s: issue = %q", tt.name, a.Issue())
		}
	}
}

func TestRestoreAccount(t *testing.T) {
	t.Parallel()
	a, _ := Connect(validAccount())
	r := a.Record()
	r.Version, r.CheckedAt = 2, testNow.Add(time.Hour)
	back, err := RestoreAccount(r)
	if err != nil || back.Version() != 2 || back.CheckedAt() != r.CheckedAt {
		t.Fatalf("restored = %+v, %v", back, err)
	}
	gone := r
	gone.By = shared.UserID{}
	if back, err := RestoreAccount(gone); err != nil || !back.ConnectedBy().IsZero() {
		t.Errorf("an account whose member is gone: %v", err)
	}
	for i, mod := range []func(*AccountRecord){
		func(r *AccountRecord) { r.Version = 0 },
		func(r *AccountRecord) { r.State = "x" },
		func(r *AccountRecord) { r.Token = ads.Sealed{} },
		func(r *AccountRecord) { r.Info.DisplayName = strings.Repeat("a", MaxDisplayName+1) },
	} {
		bad := r
		mod(&bad)
		if _, err := RestoreAccount(bad); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("bad record %d: %v", i, err)
		}
	}
}
