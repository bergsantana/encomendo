package leads

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The worker's bounds.
const (
	// EventBatch is how many stored events one ApplyEvents reads.
	EventBatch = 50
	// EventKeptFor is how long an event waits for the store's connection:
	// Meta keeps a lead about 90 days (adapter/meta/assumptions.go, check
	// 10), so after that the lead is gone anyway.
	EventKeptFor = 90 * 24 * time.Hour
	// ErasureBatch is how many leads one AnonymizeDue erases.
	ErasureBatch = 500
)

// ApplyResult counts what one ApplyEvents did.
type ApplyResult struct {
	Applied int
	Failed  int
	// Waiting are the events left for later: the connection cannot read
	// leads now, or Meta did not answer.
	Waiting int
}

// errNoForms is ApplyEvents in a service built without Forms: a wiring bug.
var errNoForms = errors.New("leads: the service has no Forms port (Deps.Forms)")

// ApplyEvents applies the store's pending leadgen events in its system
// scope: each lead is read back from Meta at once, and then, in one
// transaction, joins the Interessado with its WhatsApp or makes one, and
// the event is marked applied. A form already stored marks the event applied
// without asking Meta (a retried delivery). An event waits while the store's
// connection cannot read leads or Meta does not answer, and stops for this
// round on the first such answer; it fails when Meta no longer has the lead,
// when the form's phone is no Brazilian WhatsApp, it has no name or the
// tables refuse it, and after EventKeptFor. The results hold counts only.
func (s *Service) ApplyEvents(ctx context.Context) (ApplyResult, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return ApplyResult{}, err
	}
	if s.d.Forms == nil {
		return ApplyResult{}, errNoForms
	}
	var pending []Event
	if err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		pending, err = s.d.Events.Pending(ctx, EventBatch)
		return err
	}); err != nil {
		return ApplyResult{}, fmt.Errorf("read the pending lead events: %w", err)
	}
	var res ApplyResult
	for i, e := range pending {
		outcome, err := s.applyOne(ctx, e)
		switch {
		case errors.Is(err, ErrNotConnected), errors.Is(err, ErrFormsUnavailable):
			res.Waiting += len(pending) - i
			return res, nil
		case err != nil:
			return res, fmt.Errorf("apply lead event %s: %w", e.ID, err)
		case outcome == EventApplied:
			res.Applied++
		default:
			res.Failed++
		}
	}
	return res, nil
}

// applyOne applies one event and records its outcome.
func (s *Service) applyOne(ctx context.Context, e Event) (EventOutcome, error) {
	now := s.d.Clock.Now()
	if now.Sub(e.ReceivedAt) > EventKeptFor {
		return EventFailed, s.done(ctx, e.ID, EventFailed)
	}
	stored, err := s.leadgenStored(ctx, e.LeadgenID)
	if err != nil || stored {
		return EventApplied, errors.Join(err, s.done(ctx, e.ID, EventApplied))
	}
	fl, err := s.d.Forms.Fetch(ctx, e.LeadgenID)
	if errors.Is(err, ErrFormGone) {
		return EventFailed, s.done(ctx, e.ID, EventFailed)
	}
	if err != nil {
		return "", err
	}
	outcome := EventApplied
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		// Its own savepoint: a refused write leaves the transaction usable
		// to record the outcome.
		err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.takeForm(ctx, formOf(e, fl)) })
		switch {
		case errors.Is(err, ErrLeadgenTaken):
			// Applied meanwhile by another worker: nothing more to do.
		case errors.Is(err, ErrPhoneTaken):
			// A lead with the WhatsApp was made meanwhile: the next round
			// joins the form to it.
			return err
		case errors.Is(err, shared.ErrInvalid), errors.Is(err, leads.ErrAnonymized):
			// A phone that is no Brazilian WhatsApp, no name, or a form the
			// tables refuse: trying again would fail the same way and hold
			// up the store's later forms.
			outcome = EventFailed
		case err != nil:
			return err
		}
		return s.d.Events.Done(ctx, e.ID, outcome, now)
	})
	return outcome, err
}

func (s *Service) leadgenStored(ctx context.Context, leadgenID string) (bool, error) {
	var stored bool
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		stored, err = s.d.Leads.HasLeadgen(ctx, leadgenID)
		return err
	})
	return stored, err
}

func (s *Service) done(ctx context.Context, id shared.ID, outcome EventOutcome) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		return s.d.Events.Done(ctx, id, outcome, s.d.Clock.Now())
	})
}

// takeForm joins the form to the lead with its WhatsApp, or makes a lead,
// inside the caller's transaction, and asks for the staff e-mail when the
// lead is new or came back to new.
func (s *Service) takeForm(ctx context.Context, f leads.Form) error {
	if f.MetaAdID != "" {
		ad, found, err := s.d.Refs.AdByMetaID(ctx, f.MetaAdID)
		if err != nil {
			return fmt.Errorf("find the form's ad: %w", err)
		}
		if found {
			f.AdID = ad
		}
	}
	phone, err := leads.NormalizePhone(f.Phone)
	if err != nil {
		return err
	}
	now := s.d.Clock.Now()
	l, found, err := s.d.Leads.ByPhone(ctx, phone)
	if err != nil {
		return fmt.Errorf("find the lead with the WhatsApp: %w", err)
	}
	if !found {
		if l, err = leads.FromForm(appTenant(ctx), s.d.IDs.NewID(), f, now); err != nil {
			return err
		}
		if err := s.d.Leads.Insert(ctx, l); err != nil {
			return err
		}
		if err := s.openNews(ctx, f, phone, l.ID()); err != nil {
			return err
		}
		return s.d.Publisher.Publish(ctx, LeadArrived{Lead: l.ID(), Ad: f.AdID})
	}
	back, err := l.JoinForm(f, now)
	if err != nil {
		return err
	}
	if err := s.d.Leads.Update(ctx, l); err != nil {
		return err
	}
	if err := s.openNews(ctx, f, phone, l.ID()); err != nil {
		return err
	}
	if !back {
		return nil
	}
	return s.d.Publisher.Publish(ctx, LeadArrived{Lead: l.ID(), Ad: f.AdID, CameBack: true})
}

// openNews opens the lead_form aceite de novidades of a form whose opt-in
// answer was yes, at Meta's time of the form (ADR 0043, phase 5), when the
// campaigns context is wired. A no, or no question, changes nothing.
func (s *Service) openNews(ctx context.Context, f leads.Form, phone string, lead shared.ID) error {
	if s.d.News == nil || f.OptIn == nil || !*f.OptIn {
		return nil
	}
	at := f.At
	if at.IsZero() || at.After(s.d.Clock.Now()) {
		at = s.d.Clock.Now()
	}
	if err := s.d.News.OpenFromLeadForm(ctx, phone, lead, at); err != nil {
		return fmt.Errorf("open the aceite de novidades: %w", err)
	}
	return nil
}

// appTenant is the store of the system scope; RequireSystem checked it.
func appTenant(ctx context.Context) shared.TenantID {
	p, _ := authz.PrincipalFrom(ctx)
	return p.TenantID()
}

// formOf reads the person's answers out of Meta's field_data: the name
// (full_name, or first_name and last_name), the phone and the e-mail, and
// every answer in the form's order.
func formOf(e Event, fl FormLead) leads.Form {
	f := leads.Form{
		LeadgenID: e.LeadgenID, FormID: firstOf(fl.FormID, e.FormID), MetaAdID: firstOf(fl.MetaAdID, e.MetaAdID),
		At: fl.CreatedAt, OptIn: fl.OptIn,
	}
	var first, last string
	for _, field := range fl.Fields {
		v := strings.Join(field.Values, ", ")
		f.Answers = append(f.Answers, leads.Answer{Key: field.Name, Value: v})
		switch field.Name {
		case "full_name":
			f.Name = v
		case "first_name":
			first = v
		case "last_name":
			last = v
		case "phone_number", "phone":
			f.Phone = v
		case "email":
			f.Email = v
		}
	}
	if f.Name == "" {
		f.Name = strings.TrimSpace(first + " " + last)
	}
	return f
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// LeadArrived is the outbox event of a lead that arrived by a form, or that
// a form brought back from "Perdido" to "Novo": the worker e-mails the
// members who asked (StaffNotices.LeadArrived). Ids only.
type LeadArrived struct {
	Lead     shared.ID `json:"lead"`
	Ad       shared.ID `json:"ad"`
	CameBack bool      `json:"cameBack"`
}

// EventName implements appshared.Event.
func (LeadArrived) EventName() string { return "leads.arrived" }

// AnonymizeDue erases, in the store's system scope, the leads not converted
// whose last activity is RetentionMonths old: the person's data, and their
// entries' answers, opt-in and notes. Atividade keeps one entry per lead
// erased, by "O sistema", with no personal data (0037). It returns how many
// were erased; a batch at a time, the next run takes the rest.
func (s *Service) AnonymizeDue(ctx context.Context) (int64, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return 0, err
	}
	var n int64
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		now := s.d.Clock.Now()
		due, err := s.d.Leads.DueForErasure(ctx, now.AddDate(0, -RetentionMonths, 0), ErasureBatch)
		if err != nil {
			return fmt.Errorf("list the leads to erase: %w", err)
		}
		for _, l := range due {
			phone := l.Phone()
			if !l.DueForErasure(now) || !l.Anonymize(shared.UserID{}, now) {
				continue
			}
			if err := s.d.Leads.Update(ctx, l); err != nil {
				return fmt.Errorf("erase lead %s: %w", l.ID(), err)
			}
			if err := s.closeNews(ctx, phone, shared.UserID{}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
