package campaigns

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func validConsent() ConsentSpec {
	return ConsentSpec{TenantID: testTenant, ID: shared.ID{5}, Phone: testPhone, Source: ConsentStaff, GivenAt: testNow, GivenBy: testUser}
}

func TestNewConsent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mod     func(*ConsentSpec)
		wantErr error
	}{
		{"staff", func(*ConsentSpec) {}, nil},
		{"finalizar with its order", func(s *ConsentSpec) {
			s.Source, s.GivenBy, s.Order = ConsentFinalizar, shared.UserID{}, shared.OrderID{7}
		}, nil},
		{"lead form with its lead", func(s *ConsentSpec) {
			s.Source, s.GivenBy, s.Lead = ConsentLeadForm, shared.UserID{}, shared.ID{8}
		}, nil},
		{"unknown source", func(s *ConsentSpec) { s.Source = "import" }, ErrInvalidSource},
		{"typed phone", func(s *ConsentSpec) { s.Phone = "(19) 99999-8888" }, ErrInvalidPhone},
		{"no tenant", func(s *ConsentSpec) { s.TenantID = shared.TenantID{} }, shared.ErrInvalid},
		{"no id", func(s *ConsentSpec) { s.ID = shared.ID{} }, shared.ErrInvalid},
		{"no time", func(s *ConsentSpec) { s.GivenAt = time.Time{} }, shared.ErrInvalid},
		{"staff without member", func(s *ConsentSpec) { s.GivenBy = shared.UserID{} }, shared.ErrInvalid},
		{"staff with an order", func(s *ConsentSpec) { s.Order = shared.OrderID{7} }, shared.ErrInvalid},
		{"finalizar without order", func(s *ConsentSpec) { s.Source, s.GivenBy = ConsentFinalizar, shared.UserID{} }, shared.ErrInvalid},
		{"lead form without lead", func(s *ConsentSpec) { s.Source, s.GivenBy = ConsentLeadForm, shared.UserID{} }, shared.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := validConsent()
			tt.mod(&spec)
			c, err := NewConsent(spec)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if !c.IsOpen() || c.Phone() != testPhone || c.Source() != spec.Source || c.CloseSource() != "" ||
				c.ID() != spec.ID || c.TenantID() != testTenant || c.GivenAt() != testNow || c.GivenBy() != spec.GivenBy ||
				c.Order() != spec.Order || c.Lead() != spec.Lead || !c.ClosedAt().IsZero() || !c.ClosedBy().IsZero() {
				t.Errorf("consent = %+v", c.Record())
			}
		})
	}
}

func TestConsent_Close(t *testing.T) {
	t.Parallel()
	later := testNow.Add(48 * time.Hour)
	tests := []struct {
		name    string
		source  CloseSource
		by      shared.UserID
		at      time.Time
		wantErr error
	}{
		{"reply stop", CloseReplyStop, shared.UserID{}, later, nil},
		{"whatsapp stop", CloseWhatsAppStop, shared.UserID{}, later, nil},
		{"staff", CloseStaff, testUser, later, nil},
		{"erased by the job", CloseErased, shared.UserID{}, later, nil},
		{"erased by a member", CloseErased, testUser, later, nil},
		{"the same instant it was given", CloseStaff, testUser, testNow, nil},
		{"unknown source", "email", shared.UserID{}, later, ErrInvalidSource},
		{"before it was given", CloseStaff, testUser, testNow.Add(-time.Second), shared.ErrInvalid},
		{"staff without member", CloseStaff, shared.UserID{}, later, shared.ErrInvalid},
		{"reply stop with a member", CloseReplyStop, testUser, later, shared.ErrInvalid},
		{"whatsapp stop with a member", CloseWhatsAppStop, testUser, later, shared.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := NewConsent(validConsent())
			if err != nil {
				t.Fatal(err)
			}
			err = c.Close(tt.source, tt.by, tt.at)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if !c.IsOpen() {
					t.Error("a refused Close ended the consent")
				}
				return
			}
			if c.IsOpen() || c.ClosedAt() != tt.at || c.CloseSource() != tt.source || c.ClosedBy() != tt.by {
				t.Errorf("closed = %+v", c.Record())
			}
		})
	}
}

func TestConsent_StaysClosed(t *testing.T) {
	t.Parallel()
	c, _ := NewConsent(validConsent())
	first := testNow.Add(time.Hour)
	if err := c.Close(CloseReplyStop, shared.UserID{}, first); err != nil {
		t.Fatal(err)
	}
	err := c.Close(CloseStaff, testUser, first.Add(time.Hour))
	if !errors.Is(err, ErrConsentClosed) || !errors.Is(err, shared.ErrConflict) {
		t.Fatalf("second Close error = %v, want ErrConsentClosed", err)
	}
	if c.ClosedAt() != first || c.CloseSource() != CloseReplyStop {
		t.Errorf("the second Close rewrote the end: %v by %q", c.ClosedAt(), c.CloseSource())
	}
}

func TestConsent_OpenAt(t *testing.T) {
	t.Parallel()
	c, _ := NewConsent(validConsent())
	end := testNow.Add(time.Hour)
	if c.OpenAt(end.Add(time.Hour)) != true {
		t.Error("an open consent is not open later")
	}
	if err := c.Close(CloseReplyStop, shared.UserID{}, end); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"before it was given", testNow.Add(-time.Second), false},
		{"when it was given", testNow, true},
		{"while open", testNow.Add(30 * time.Minute), true},
		{"the instant it closed", end, false},
		{"after it closed", end.Add(time.Hour), false},
	}
	for _, tt := range tests {
		if got := c.OpenAt(tt.at); got != tt.want {
			t.Errorf("%s: OpenAt = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRestoreConsent(t *testing.T) {
	t.Parallel()
	c, _ := NewConsent(validConsent())
	if err := c.Close(CloseStaff, testUser, testNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	back, err := RestoreConsent(c.Record())
	if err != nil || back.Record() != c.Record() {
		t.Fatalf("restored = %+v, %v", back, err)
	}
	open, _ := NewConsent(validConsent())
	if back, err := RestoreConsent(open.Record()); err != nil || !back.IsOpen() {
		t.Fatalf("restored open = %v, %v", back, err)
	}
	bad := []func(*ConsentRecord){
		func(r *ConsentRecord) { r.Phone = "1" },
		func(r *ConsentRecord) { r.CloseSource = "" },
		func(r *ConsentRecord) { r.ClosedAt = time.Time{} },
		func(r *ConsentRecord) { r.CloseSource = "email" },
		func(r *ConsentRecord) { r.ClosedAt = testNow.Add(-time.Hour) },
		func(r *ConsentRecord) { r.ClosedAt, r.CloseSource = time.Time{}, "" },
	}
	for i, mod := range bad {
		r := c.Record()
		mod(&r)
		if i == len(bad)-1 {
			// Open, but still naming who closed it.
			r.ClosedBy = testUser
		}
		if _, err := RestoreConsent(r); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("bad record %d: error = %v", i, err)
		}
	}
}

func TestSources_Valid(t *testing.T) {
	t.Parallel()
	for _, s := range []ConsentSource{ConsentFinalizar, ConsentStaff, ConsentLeadForm} {
		if !s.Valid() {
			t.Errorf("%s invalid", s)
		}
	}
	for _, s := range []CloseSource{CloseReplyStop, CloseStaff, CloseWhatsAppStop, CloseErased} {
		if !s.Valid() {
			t.Errorf("%s invalid", s)
		}
	}
	if ConsentSource("x").Valid() || CloseSource("x").Valid() {
		t.Error("an unknown source is valid")
	}
}
