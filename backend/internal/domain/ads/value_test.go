package ads

import (
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestParseKind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in      string
		want    Kind
		wantErr error
	}{
		{"traffic", KindTraffic, nil},
		{"whatsapp", KindWhatsApp, nil},
		{"lead_form", KindLeadForm, nil},
		{"", "", ErrInvalidKind},
		{"Traffic", "", ErrInvalidKind},
		{" whatsapp", "", ErrInvalidKind},
		{"sales", "", ErrInvalidKind},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			got, err := ParseKind(tt.in)
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Errorf("ParseKind(%q) = %q, %v; want %q, %v", tt.in, got, err, tt.want, tt.wantErr)
			}
			if tt.wantErr != nil && !errors.Is(err, shared.ErrInvalid) {
				t.Errorf("error %v does not match shared.ErrInvalid", err)
			}
		})
	}
}

func TestNewBudget(t *testing.T) {
	t.Parallel()
	usd, _ := shared.NewMoney(1000, "USD")
	tests := []struct {
		name    string
		daily   shared.Money
		min     shared.Money
		wantErr error
		message string
	}{
		{"above the minimum", brl(t, 2000), brl(t, 600), nil, ""},
		{"exactly the minimum", brl(t, 600), brl(t, 600), nil, ""},
		{"below the minimum", brl(t, 599), brl(t, 600), shared.ErrInvalid, "O orçamento mínimo por dia é R$ 6,00."},
		{"zero", brl(t, 0), brl(t, 0), shared.ErrInvalid, "Informe o orçamento por dia."},
		{"negative", brl(t, -1), brl(t, 0), shared.ErrInvalid, "Informe o orçamento por dia."},
		{"not reais", usd, brl(t, 600), shared.ErrInvalid, "em reais"},
		{"minimum not reais", brl(t, 2000), usd, shared.ErrCurrencyMismatch, ""},
		{"unset money", shared.Money{}, brl(t, 600), shared.ErrInvalid, "em reais"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b, err := NewBudget(tt.daily, tt.min)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil {
				if b.Daily() != tt.daily || b.IsZero() {
					t.Errorf("Daily() = %v", b.Daily())
				}
				return
			}
			var ve *shared.ValidationError
			if errors.As(err, &ve) && !strings.Contains(ve.Fields[0].Message, tt.message) {
				t.Errorf("message = %q, want it to contain %q", ve.Fields[0].Message, tt.message)
			}
		})
	}
}

func TestBudget_Total(t *testing.T) {
	t.Parallel()
	got, err := budget(t, 2000).Total(15)
	if err != nil || got.Cents() != 30000 || got.Currency() != Currency {
		t.Errorf("Total(15) = %v, %v; want BRL 300.00", got, err)
	}
	if _, err := budget(t, 2000).Total(0); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("Total(0) error = %v, want ErrInvalid", err)
	}
	huge := Budget{daily: brl(t, 1<<62)}
	if _, err := huge.Total(90); !errors.Is(err, shared.ErrMoneyOverflow) {
		t.Errorf("Total of a huge budget error = %v, want ErrMoneyOverflow", err)
	}
}

func TestNewArea(t *testing.T) {
	t.Parallel()
	centre := Point{Lat: -22.9, Lng: -47.06}
	tests := []struct {
		name    string
		key     string
		city    string
		radius  int
		centre  *Point
		wantBad []string
	}{
		{"city only", "2673660", "Campinas", 15, nil, nil},
		{"with centre", "2673660", "Campinas", 80, &centre, nil},
		{"smallest radius", "2673660", "Campinas", 1, nil, nil},
		{"radius zero", "2673660", "Campinas", 0, nil, []string{"area.radiusKm"}},
		{"radius too big", "2673660", "Campinas", 81, nil, []string{"area.radiusKm"}},
		{"no key and no name", " ", "", 10, nil, []string{"area.cityKey", "area.name"}},
		{"long name", "k", strings.Repeat("a", 121), 10, nil, []string{"area.name"}},
		{"latitude out of range", "k", "n", 10, &Point{Lat: 91}, []string{"area.centre"}},
		{"longitude out of range", "k", "n", 10, &Point{Lng: -181}, []string{"area.centre"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a, err := NewArea(tt.key, tt.city, tt.radius, tt.centre)
			if len(tt.wantBad) == 0 {
				if err != nil {
					t.Fatalf("error = %v", err)
				}
				_, has := a.Centre()
				if a.CityKey() != strings.TrimSpace(tt.key) || a.RadiusKm() != tt.radius || has != (tt.centre != nil) || a.IsZero() {
					t.Errorf("area = %+v", a)
				}
				return
			}
			var ve *shared.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("error = %v, want a ValidationError", err)
			}
			var got []string
			for _, f := range ve.Fields {
				got = append(got, f.Field)
			}
			if strings.Join(got, ",") != strings.Join(tt.wantBad, ",") {
				t.Errorf("fields = %v, want %v", got, tt.wantBad)
			}
		})
	}
}

func TestNewSchedule(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		start     string
		end       string
		wantField string
		wantDays  int
	}{
		{"with end", "2026-12-10", "2026-12-24", "", 15},
		{"no end", "2026-12-10", "", "", 0},
		{"ninety days after the start", "2026-12-10", "2027-03-10", "", 91},
		{"ninety-one days", "2026-12-10", "2027-03-11", "schedule.end", 0},
		{"same day", "2026-12-10", "2026-12-10", "schedule.end", 0},
		{"end before start", "2026-12-10", "2026-12-09", "schedule.end", 0},
		{"no start", "", "2026-12-24", "schedule.start", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var start, end shared.CivilDate
			if tt.start != "" {
				start = date(t, tt.start)
			}
			if tt.end != "" {
				end = date(t, tt.end)
			}
			s, err := NewSchedule(start, end)
			if tt.wantField == "" {
				if err != nil || s.Days() != tt.wantDays || s.HasEnd() != (tt.end != "") || s.IsZero() {
					t.Fatalf("schedule = %+v (days %d), %v", s, s.Days(), err)
				}
				return
			}
			var ve *shared.ValidationError
			if !errors.As(err, &ve) || ve.Fields[0].Field != tt.wantField {
				t.Errorf("error = %v, want a ValidationError on %s", err, tt.wantField)
			}
		})
	}
}

func TestTarget_Validate(t *testing.T) {
	t.Parallel()
	id := shared.ID{9}
	tests := []struct {
		name string
		t    Target
		ok   bool
	}{
		{"item with id", Target{TargetItem, id}, true},
		{"kit with id", Target{TargetKit, id}, true},
		{"build", Target{Kind: TargetBuild}, true},
		{"page", Target{Kind: TargetPage}, true},
		{"item without id", Target{Kind: TargetItem}, false},
		{"page with id", Target{TargetPage, id}, false},
		{"unknown kind", Target{Kind: "category"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.t.Validate()
			if (err == nil) != tt.ok || (err != nil && !errors.Is(err, ErrInvalidTarget)) {
				t.Errorf("Validate() = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}

func TestNewResults(t *testing.T) {
	t.Parallel()
	day := date(t, "2026-12-10")
	usd, _ := shared.NewMoney(1, "USD")
	tests := []struct {
		name string
		r    Results
		ok   bool
	}{
		{"good", Results{Day: day, Spend: brl(t, 1234), Reach: 10, Impressions: 20, Clicks: 3, Conversations: 1, Leads: 0}, true},
		{"no day", Results{Spend: brl(t, 0)}, false},
		{"negative spend", Results{Day: day, Spend: brl(t, -1)}, false},
		{"not reais", Results{Day: day, Spend: usd}, false},
		{"unset spend", Results{Day: day}, false},
		{"negative reach", Results{Day: day, Spend: brl(t, 0), Reach: -1}, false},
		{"negative leads", Results{Day: day, Spend: brl(t, 0), Leads: -1}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := NewResults(tt.r)
			if (err == nil) != tt.ok || (err != nil && !errors.Is(err, ErrInvalidResults)) {
				t.Fatalf("NewResults() error = %v, want ok=%v", err, tt.ok)
			}
			if tt.ok && got != tt.r {
				t.Errorf("NewResults() = %+v, want %+v", got, tt.r)
			}
		})
	}
}
