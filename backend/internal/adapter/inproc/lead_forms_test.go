package inproc

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type leadReaderStub struct {
	lead appads.MetaLead
	err  error
}

func (s leadReaderStub) FetchLead(context.Context, string) (appads.MetaLead, error) {
	return s.lead, s.err
}

func TestLeadForms_MapsTheLead(t *testing.T) {
	t.Parallel()
	yes := true
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	got, err := NewLeadForms(leadReaderStub{lead: appads.MetaLead{FormID: "611", MetaAdID: "9001", CreatedAt: at, OptIn: &yes,
		Fields: []appads.LeadField{{Name: "full_name", Values: []string{"Maria"}}}}}).Fetch(context.Background(), "444")
	if err != nil || got.LeadgenID != "444" || got.FormID != "611" || got.MetaAdID != "9001" || !got.CreatedAt.Equal(at) ||
		got.OptIn == nil || len(got.Fields) != 1 || got.Fields[0].Values[0] != "Maria" {
		t.Errorf("lead = %+v, %v", got, err)
	}
}

func TestLeadForms_MapsTheErrors(t *testing.T) {
	t.Parallel()
	other := errors.New("db down")
	for in, want := range map[error]error{
		appads.ErrNotConnected:                          appleads.ErrNotConnected,
		appads.ErrConnectionIncomplete:                  appleads.ErrNotConnected,
		fmt.Errorf("x: %w", ads.ErrReconnectNeeded):     appleads.ErrNotConnected,
		appads.ErrMetaUnauthorized:                      appleads.ErrNotConnected,
		appads.ErrMetaUnavailable:                       appleads.ErrFormsUnavailable,
		&appads.BusyError{RetryAfter: time.Minute}:      appleads.ErrFormsUnavailable,
		fmt.Errorf("gone: %w", shared.ErrNotFound):      appleads.ErrFormGone,
		&appads.RefusedError{Code: 100, Message: "bad"}: appleads.ErrNotConnected,
		other: other,
	} {
		_, err := NewLeadForms(leadReaderStub{err: in}).Fetch(context.Background(), "1")
		if !errors.Is(err, want) {
			t.Errorf("%v → %v, want %v", in, err, want)
		}
	}
	_, err := NewLeadForms(leadReaderStub{err: appads.ErrMetaOff}).Fetch(context.Background(), "1")
	if errors.Is(err, appleads.ErrFormGone) {
		t.Errorf("Meta off read as a lead gone: %v", err)
	}
}
