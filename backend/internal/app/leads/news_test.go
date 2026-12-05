package leads_test

import (
	"context"
	"sync"
	"testing"
	"time"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// newsSpy records what the leads context asks of the campaigns context.
type newsSpy struct {
	mu     sync.Mutex
	opened []openedNews
	closed []closedNews
}

type openedNews struct {
	phone string
	lead  shared.ID
	at    time.Time
}

type closedNews struct {
	phone string
	by    shared.UserID
}

func (n *newsSpy) OpenFromLeadForm(_ context.Context, phone string, lead shared.ID, at time.Time) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.opened = append(n.opened, openedNews{phone, lead, at})
	return nil
}

func (n *newsSpy) CloseErased(_ context.Context, phone string, by shared.UserID, _ time.Time) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.closed = append(n.closed, closedNews{phone, by})
	return nil
}

// A form whose opt-in was yes opens a lead_form aceite for the WhatsApp; a
// no opens none (ADR 0043, phase 5).
func TestApplyEvents_OptInOpensTheAceite(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.form("501", "19999998888", "Maria Souza")
	w.apply()
	lead := w.only()
	if len(w.news.opened) != 1 || w.news.opened[0].phone != "5519999998888" || w.news.opened[0].lead != lead.ID ||
		!w.news.opened[0].at.Equal(start) {
		t.Fatalf("opened = %+v", w.news.opened)
	}
	no := false
	w.forms.Put(appleads.FormLead{
		LeadgenID: "502", FormID: "f1", CreatedAt: w.clock.Now(), OptIn: &no,
		Fields: []appleads.Field{{Name: "full_name", Values: []string{"Maria"}}, {Name: "phone_number", Values: []string{"19999998888"}}},
	})
	if _, err := w.events.Store(context.Background(), appleads.Change{PageID: "777", LeadgenID: "502"}); err != nil {
		t.Fatal(err)
	}
	w.apply()
	if len(w.news.opened) != 1 {
		t.Errorf("a no opened an aceite: %+v", w.news.opened)
	}
}

// Erasing an Interessado closes the number's aceite: by the member for
// "Apagar dados", by nobody for the 12-month job.
func TestAnonymize_ClosesTheAceite(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.Create(w.owner(), appleads.NewInput{Name: "Maria", Phone: "92991234567"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Anonymize(w.owner(), appleads.VersionInput{ID: v.ID, Version: v.Version}); err != nil {
		t.Fatal(err)
	}
	if len(w.news.closed) != 1 || w.news.closed[0].phone != "5592991234567" || w.news.closed[0].by != ana {
		t.Fatalf("closed = %+v", w.news.closed)
	}
	old, _ := w.svc.Create(w.owner(), appleads.NewInput{Name: "Velho", Phone: "92991234568"})
	w.clock.Advance(400 * 24 * time.Hour)
	if n, err := w.svc.AnonymizeDue(w.system(storeA)); err != nil || n != 1 {
		t.Fatalf("erased %d, %v", n, err)
	}
	if len(w.news.closed) != 2 || w.news.closed[1].phone != "5592991234568" || !w.news.closed[1].by.IsZero() || old.ID.IsZero() {
		t.Errorf("closed = %+v", w.news.closed)
	}
}
