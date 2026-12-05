package campaigns

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// EventBatch is how many stored WhatsApp events one ApplyEvents reads.
const EventBatch = 200

// Meta's error codes on a failed message status that name the person
// (adapter/meta/assumptions.go, check 31): the rest count as "other".
const (
	codeNotOnWhatsApp = 131026
	codeStoppedOffers = 131050
	codePersonLimit   = 131049
)

// failureOf maps a failed status's error code to its kind.
func failureOf(code int) campaigns.FailureKind {
	switch code {
	case codeNotOnWhatsApp:
		return campaigns.FailureNotOnWhatsApp
	case codeStoppedOffers:
		return campaigns.FailureStoppedOffers
	case codePersonLimit:
		return campaigns.FailureMetaLimit
	}
	return campaigns.FailureOther
}

// ApplyEvents applies the store's stored WhatsApp events in its system
// scope, each in its own transaction (ADR 0043, phase 5):
//   - a message status moves its recipient (a late or repeated one changes
//     nothing); a failure because the person stopped the store's offers in
//     WhatsApp closes the aceite as whatsapp_stop;
//   - a template review moves the template; a disabled one cancels the
//     campaigns sending it;
//   - a stop closes the number's open aceite as reply_stop, the ninth digit
//     aside, and counts in the campaigns that reached the number within
//     campaigns.StopWindow;
//   - a quality update reads the account from Meta again.
//
// An event the tables refuse is marked failed; the counts hold no number.
func (s *Service) ApplyEvents(ctx context.Context) (ApplyResult, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return ApplyResult{}, err
	}
	if s.d.Events == nil {
		return ApplyResult{}, errors.New("campaigns: the service has no Events port (Deps.Events)")
	}
	var pending []Event
	if err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		pending, err = s.d.Events.Pending(ctx, EventBatch)
		return err
	}); err != nil {
		return ApplyResult{}, fmt.Errorf("read the pending WhatsApp events: %w", err)
	}
	var res ApplyResult
	refresh := false
	for _, e := range pending {
		outcome, err := s.applyOne(ctx, e)
		if err != nil {
			return res, fmt.Errorf("apply WhatsApp event %s: %w", e.ID, err)
		}
		if outcome == EventApplied {
			res.Applied++
		} else {
			res.Failed++
		}
		refresh = refresh || e.Change.Kind == EventQuality
	}
	if refresh {
		// The daily read tries again if Meta does not answer now.
		_ = s.RefreshAccount(ctx)
	}
	return res, nil
}

// applyOne applies e and records its outcome in one transaction; a change
// the domain or the tables refuse is failed in a savepoint of its own.
func (s *Service) applyOne(ctx context.Context, e Event) (EventOutcome, error) {
	outcome := EventApplied
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.apply(ctx, e) })
		if errors.Is(err, shared.ErrInvalid) {
			outcome = EventFailed
		} else if err != nil {
			return err
		}
		return s.d.Events.Done(ctx, e.ID, outcome, s.d.Clock.Now())
	})
	return outcome, err
}

func (s *Service) apply(ctx context.Context, e Event) error {
	at := e.Change.OccurredAt
	if at.IsZero() || at.After(e.ReceivedAt) {
		at = e.ReceivedAt
	}
	switch e.Change.Kind {
	case EventMessageStatus:
		return s.applyStatus(ctx, e.Change, at)
	case EventTemplateStatus:
		return s.applyReview(ctx, e.Change)
	case EventStop:
		return s.applyStop(ctx, e.Change.From, campaigns.CloseReplyStop, at)
	}
	return nil
}

// statusStates maps Meta's message statuses to the recipient's state.
var statusStates = map[string]campaigns.RecipientState{
	"sent": campaigns.RecipientSent, "delivered": campaigns.RecipientDelivered,
	"read": campaigns.RecipientRead, "failed": campaigns.RecipientFailed,
}

func (s *Service) applyStatus(ctx context.Context, c Change, at time.Time) error {
	to, ok := statusStates[c.Status]
	if !ok || to == campaigns.RecipientSent {
		// "sent" is already the recipient's state from the send's answer.
		return nil
	}
	u := StatusUpdate{MessageID: c.RefID, To: to, At: at}
	if to == campaigns.RecipientFailed {
		u.Failure = failureOf(c.ErrorCode)
	}
	phone, moved, err := s.d.Recipients.ApplyStatus(ctx, u)
	if err != nil || !moved || u.Failure != campaigns.FailureStoppedOffers {
		return err
	}
	return s.closeOpen(ctx, phone, campaigns.CloseWhatsAppStop, at)
}

// applyStop closes the open aceite of the number from and marks the stop in
// the campaigns that reached it within StopWindow.
func (s *Service) applyStop(ctx context.Context, from string, how campaigns.CloseSource, at time.Time) error {
	if err := s.closeOpen(ctx, from, how, at); err != nil {
		return err
	}
	_, err := s.d.Recipients.MarkStops(ctx, campaigns.PhoneVariants(from), at)
	return err
}

// closeOpen closes the open aceite of the number, the ninth digit aside.
func (s *Service) closeOpen(ctx context.Context, phone string, how campaigns.CloseSource, at time.Time) error {
	variants := campaigns.PhoneVariants(phone)
	if len(variants) == 0 {
		return fmt.Errorf("a stop from a number that is no WhatsApp: %w", shared.ErrInvalid)
	}
	open, found, err := s.d.Consents.Open(ctx, variants)
	if err != nil || !found {
		return err
	}
	if at.Before(open.GivenAt()) {
		// A stop from before this yes: the person said yes again since.
		return nil
	}
	if err := open.Close(how, shared.UserID{}, at); err != nil {
		return err
	}
	return s.d.Consents.Close(ctx, open)
}

// templateEvents maps Meta's template events to statuses; other events
// (FLAGGED, PENDING_DELETION, …) change nothing.
var templateEvents = map[string]campaigns.TemplateStatus{
	"APPROVED": campaigns.TemplateApproved, "REJECTED": campaigns.TemplateRejected,
	"PAUSED": campaigns.TemplatePaused, "DISABLED": campaigns.TemplateDisabled,
}

func (s *Service) applyReview(ctx context.Context, c Change) error {
	to, ok := templateEvents[c.Status]
	if !ok {
		return nil
	}
	t, found, err := s.d.Templates.ByMetaID(ctx, c.RefID)
	if err != nil || !found {
		return err
	}
	if err := t.ApplyStatus(to, c.Reason, s.d.Clock.Now()); err != nil {
		if errors.Is(err, campaigns.ErrInvalidTransition) {
			// A repeated or late review: Meta's order wins nothing here.
			return nil
		}
		return err
	}
	if err := s.d.Templates.Update(ctx, t); err != nil {
		return err
	}
	if to != campaigns.TemplateDisabled {
		return nil
	}
	sending, err := s.d.Campaigns.SendingWith(ctx, t.ID())
	if err != nil {
		return err
	}
	for _, c := range sending {
		if err := s.cancel(ctx, c, campaigns.CancelTemplateDisabled, shared.UserID{}); err != nil {
			return err
		}
	}
	return nil
}
