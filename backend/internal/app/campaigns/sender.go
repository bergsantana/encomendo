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

// SendBatch is how many people one SendDue sends at most; the next round
// takes the rest.
const SendBatch = 50

// sendRun is one SendDue's state.
type sendRun struct {
	campaign *campaigns.Campaign
	template *campaigns.Template
	account  *campaigns.Account
	token    Secret
	loc      *time.Location
}

// SendDue sends the store's sending campaign as far as now allows, in its
// system scope (ADR 0043, phase 5):
//   - claims older than ClaimTimeout fail first: a send whose answer was
//     lost is never tried again;
//   - a plan without Campanhas cancels it (ADR 0049 section 9);
//   - a reconnect, a missing payment method or a paused template holds the
//     send (issue) until fixed; a disabled template or another account
//     cancels it;
//   - only from 9h to 20h in the store's time zone, and at most the
//     account's messaging limit of people per 24 hours (next_send_at);
//   - each person's aceite is checked again just before the send.
//
// The campaign is sent once nobody waits. With campaigns off it does
// nothing.
func (s *Service) SendDue(ctx context.Context) (SendResult, error) {
	if _, err := authz.RequireSystem(ctx); err != nil || s.d.WhatsApp == nil {
		return SendResult{}, err
	}
	run, held, err := s.prepare(ctx)
	if err != nil || run == nil {
		return SendResult{Held: held}, err
	}
	budget, held, err := s.budget(ctx, run)
	if err != nil || budget == 0 {
		return SendResult{Held: held}, err
	}
	res, err := s.sendBatch(ctx, run, budget)
	if err != nil {
		return res, err
	}
	return res, s.finishIfDone(ctx, run.campaign.ID())
}

// prepare fails the stale claims, reads the sending campaign, its account
// and template, and holds, cancels or waits as they say. A nil run sends
// nothing now; held names why.
func (s *Service) prepare(ctx context.Context) (*sendRun, string, error) {
	now := s.d.Clock.Now()
	run := &sendRun{}
	var held string
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.d.Recipients.FailStale(ctx, now.Add(-campaigns.ClaimTimeout), now); err != nil {
			return err
		}
		c, found, err := s.d.Campaigns.Sending(ctx)
		if err != nil || !found {
			run = nil
			return err
		}
		run.campaign = c
		if held, err = s.check(ctx, run); err != nil || held != "" {
			run = nil
			return err
		}
		return nil
	})
	if err != nil || run == nil {
		return nil, held, err
	}
	if run.token, err = s.open(run.account.TenantID(), run.account.Token()); err != nil {
		return nil, "", err
	}
	facts, err := s.d.Store.Facts(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("read the store's time zone: %w", err)
	}
	run.loc = facts.Location
	return run, "", nil
}

// check reads the account and template of run's campaign, in the caller's
// transaction, and holds or cancels the campaign as they say.
func (s *Service) check(ctx context.Context, run *sendRun) (string, error) {
	c := run.campaign
	held, err := s.planHolds(ctx, c)
	if err != nil {
		return "", err
	}
	if held {
		return "cancelled", nil
	}
	a, found, err := s.d.Accounts.Get(ctx)
	if err != nil {
		return "", err
	}
	t, err := s.d.Templates.ByID(ctx, c.TemplateID())
	if err != nil {
		return "", err
	}
	switch {
	case !found || t.OtherAccount(a.WABAID()):
		return "cancelled", s.cancel(ctx, c, campaigns.CancelWhatsAppDisconnected, shared.UserID{})
	case t.Status() == campaigns.TemplateDisabled:
		return "cancelled", s.cancel(ctx, c, campaigns.CancelTemplateDisabled, shared.UserID{})
	}
	issue := a.Issue()
	if issue == campaigns.IssueNone && t.Status() == campaigns.TemplatePaused {
		issue = campaigns.IssueTemplatePaused
	}
	if c.Hold(issue) {
		if err := s.d.Campaigns.Update(ctx, c); err != nil {
			return "", err
		}
		if c, err = s.d.Campaigns.ByID(ctx, c.ID()); err != nil {
			return "", err
		}
		run.campaign = c
	}
	if issue != campaigns.IssueNone {
		return string(issue), nil
	}
	if !c.NextSendAt().IsZero() && s.d.Clock.Now().Before(c.NextSendAt()) {
		return string(c.WaitReason()), nil
	}
	run.account, run.template = a, t
	return "", nil
}

// budget returns how many people may be sent now: none outside 9h to 20h
// or past the account's limit in the last 24 hours (the campaign then waits,
// with its reason), at most SendBatch.
func (s *Service) budget(ctx context.Context, run *sendRun) (int, string, error) {
	now := s.d.Clock.Now()
	if open, next := campaigns.SendingWindow(now, run.loc); !open {
		return 0, string(campaigns.WaitWindow), s.wait(ctx, run.campaign.ID(), next, campaigns.WaitWindow)
	}
	limit := run.account.Info().MessagingLimit
	if limit <= 0 {
		return SendBatch, "", s.wait(ctx, run.campaign.ID(), time.Time{}, campaigns.WaitNone)
	}
	var (
		sent   int
		oldest time.Time
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		// A message sent exactly 24 hours ago is out of the window (a
		// microsecond, Postgres's precision), so the campaign goes on at
		// the NextSendAt it was told.
		sent, oldest, err = s.d.Recipients.SentSince(ctx, now.Add(-campaigns.LimitWindow).Add(time.Microsecond))
		return err
	})
	if err != nil {
		return 0, "", err
	}
	if sent >= limit {
		next := oldest.Add(campaigns.LimitWindow)
		return 0, string(campaigns.WaitDailyLimit), s.wait(ctx, run.campaign.ID(), next, campaigns.WaitDailyLimit)
	}
	return min(limit-sent, SendBatch), "", s.wait(ctx, run.campaign.ID(), time.Time{}, campaigns.WaitNone)
}

// wait records when the campaign goes on and why, or clears it.
func (s *Service) wait(ctx context.Context, id shared.ID, next time.Time, why campaigns.WaitReason) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Campaigns.ByID(ctx, id)
		if err != nil {
			return err
		}
		if !c.WaitUntil(next, why) {
			return nil
		}
		return s.d.Campaigns.Update(ctx, c)
	})
}

// sendBatch claims up to n people and sends each once. A round that stops
// early (an issue, a limit, a cancel, the round's deadline or an error)
// puts back the claims it did not reach, and a campaign cancelled meanwhile
// has them marked not sent.
func (s *Service) sendBatch(ctx context.Context, run *sendRun, n int) (SendResult, error) {
	var claims []Claim
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		claims, err = s.d.Recipients.Claim(ctx, run.campaign.ID(), n, s.d.Clock.Now())
		return err
	})
	if err != nil {
		return SendResult{}, err
	}
	var res SendResult
	for i, cl := range claims {
		var stop string
		if err = ctx.Err(); err == nil {
			stop, err = s.sendOne(ctx, run, cl, &res)
		}
		if err != nil || stop != "" {
			res.Held = stop
			// claims[i] may be settled already: release skips it.
			err = errors.Join(err, s.release(ctx, claims[i:]))
			break
		}
	}
	return res, errors.Join(err, s.settleCancelled(ctx, run.campaign.ID()))
}

// release puts back the claims a round could not reach; one already
// settled is left as it is. It runs even after the round's deadline, so no
// person is left claimed and later failed unsent.
func (s *Service) release(ctx context.Context, claims []Claim) error {
	if len(claims) == 0 {
		return nil
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		for _, cl := range claims {
			err := s.d.Recipients.Release(ctx, cl.ID)
			if err != nil && !errors.Is(err, campaigns.ErrInvalidTransition) {
				return err
			}
		}
		return nil
	})
}

// settleCancelled marks not sent the people a campaign cancelled during the
// round still queues: claims put back after the cancel.
func (s *Service) settleCancelled(ctx context.Context, id shared.ID) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Campaigns.ByID(ctx, id)
		if err != nil || c.Status() != campaigns.CampaignCancelled {
			return err
		}
		_, err = s.d.Recipients.CancelQueued(ctx, id, s.d.Clock.Now())
		return err
	})
}

// sendOne checks the campaign and the person's aceite again, sends, and
// records the answer. A non-empty stop ends the round: the campaign was
// cancelled, or the account, the template or Meta's limits refused before
// sending.
func (s *Service) sendOne(ctx context.Context, run *sendRun, cl Claim, res *SendResult) (string, error) {
	check, err := s.stillOpen(ctx, run.campaign.ID(), cl)
	switch {
	case err != nil:
		return "", err
	case check == checkCancelled:
		return "cancelled", nil
	case check == checkClosed:
		res.Skipped++
		return "", nil
	}
	msg := MarketingMessage{To: cl.Phone, TemplateName: run.template.MetaName()}
	if run.template.UsesName() {
		msg.FirstName = cl.FirstName
	}
	id, err := s.d.WhatsApp.SendMarketing(ctx, run.token, run.account.PhoneNumberID(), msg)
	if err == nil {
		res.Sent++
		return "", s.inTx(ctx, func(ctx context.Context) error {
			return s.d.Recipients.Sent(ctx, cl.ID, id, s.d.Clock.Now())
		})
	}
	return s.sendFailed(ctx, run, cl, err, res)
}

// bookkeepingTimeout bounds the writes that record what Meta answered: they
// run past the round's deadline, so an accepted send is never recorded
// failed for want of time.
const bookkeepingTimeout = 30 * time.Second

// inTx runs fn in a transaction that outlives the round's deadline, for the
// writes that record a send or put a claim back.
func (s *Service) inTx(ctx context.Context, fn func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
	defer cancel()
	return s.d.Tx.WithinTx(ctx, fn)
}

// sendCheck is what stillOpen found.
type sendCheck int

const (
	checkOpen sendCheck = iota
	// checkClosed is an aceite closed meanwhile: the person is not sent.
	checkClosed
	// checkCancelled is a campaign cancelled meanwhile ("Cancelar envio",
	// "Desconectar", a disabled template): nobody more is sent.
	checkCancelled
)

// stillOpen reads the campaign and the person's aceite just before the
// send; a closed aceite marks the person not sent.
func (s *Service) stillOpen(ctx context.Context, campaign shared.ID, cl Claim) (sendCheck, error) {
	check := checkOpen
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Campaigns.ByID(ctx, campaign)
		if err != nil {
			return err
		}
		if c.Status() != campaigns.CampaignSending {
			check = checkCancelled
			return nil
		}
		_, found, err := s.d.Consents.Open(ctx, campaigns.PhoneVariants(cl.Phone))
		if err != nil || found {
			return err
		}
		check = checkClosed
		return s.d.Recipients.Skip(ctx, cl.ID, s.d.Clock.Now())
	})
	return check, err
}

// sendFailed records a send Meta refused or did not answer.
func (s *Service) sendFailed(ctx context.Context, run *sendRun, cl Claim, err error, res *SendResult) (string, error) {
	var refusal *SendRefusal
	switch {
	case errors.Is(err, ErrWhatsAppUnauthorized):
		return string(campaigns.IssueWhatsAppReconnect), errors.Join(s.release(ctx, []Claim{cl}), s.refused(ctx, run.account.Token()))
	case errors.Is(err, ErrWhatsAppBusy):
		return "busy", s.release(ctx, []Claim{cl})
	case errors.Is(err, ErrWhatsAppUnavailable):
		// The answer was lost: the message may have gone, so it is never
		// sent again (a repeated marketing message is worse than a missing
		// one).
		res.Failed++
		return "", s.failClaim(ctx, cl, campaigns.FailureOther)
	case errors.As(err, &refusal):
		if kind, person := refusal.failure(); person {
			res.Failed++
			return "", s.failPerson(ctx, cl, kind)
		}
		return s.accountRefused(ctx, run, cl, refusal.Kind)
	}
	res.Failed++
	return "", s.failClaim(ctx, cl, campaigns.FailureOther)
}

func (s *Service) failClaim(ctx context.Context, cl Claim, kind campaigns.FailureKind) error {
	return s.inTx(ctx, func(ctx context.Context) error { return s.d.Recipients.Fail(ctx, cl.ID, kind, s.d.Clock.Now()) })
}

// failPerson fails the claim; a person who stopped the store's offers in
// WhatsApp also loses the aceite (whatsapp_stop).
func (s *Service) failPerson(ctx context.Context, cl Claim, kind campaigns.FailureKind) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		now := s.d.Clock.Now()
		if err := s.d.Recipients.Fail(ctx, cl.ID, kind, now); err != nil {
			return err
		}
		if kind != campaigns.FailureStoppedOffers {
			return nil
		}
		return s.closeOpen(ctx, cl.Phone, campaigns.CloseWhatsAppStop, now)
	})
}

// accountRefused releases the claim and holds, waits or cancels the
// campaign as Meta's refusal says.
func (s *Service) accountRefused(ctx context.Context, run *sendRun, cl Claim, kind SendRefusalKind) (string, error) {
	if err := s.release(ctx, []Claim{cl}); err != nil {
		return "", err
	}
	id, now := run.campaign.ID(), s.d.Clock.Now()
	switch kind {
	case RefusedDailyLimit:
		return string(kind), s.wait(ctx, id, now.Add(campaigns.LimitWindow), campaigns.WaitDailyLimit)
	case RefusedTemplateDisabled:
		return string(kind), s.inTx(ctx, func(ctx context.Context) error {
			c, err := s.d.Campaigns.ByID(ctx, id)
			if err != nil {
				return err
			}
			return s.cancel(ctx, c, campaigns.CancelTemplateDisabled, shared.UserID{})
		})
	}
	issue := campaigns.IssueBilling
	if kind == RefusedTemplatePaused {
		issue = campaigns.IssueTemplatePaused
	}
	return string(issue), s.inTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Campaigns.ByID(ctx, id)
		if err != nil || !c.Hold(issue) {
			return err
		}
		return s.d.Campaigns.Update(ctx, c)
	})
}

// finishIfDone marks the campaign sent once nobody waits.
func (s *Service) finishIfDone(ctx context.Context, id shared.ID) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		waiting, err := s.d.Recipients.Waiting(ctx, id)
		if err != nil || waiting > 0 {
			return err
		}
		c, err := s.d.Campaigns.ByID(ctx, id)
		if err != nil || c.Status() != campaigns.CampaignSending {
			return err
		}
		if err := c.Complete(s.d.Clock.Now()); err != nil {
			return err
		}
		return s.d.Campaigns.Update(ctx, c)
	})
}

// EraseRecipients erases, in the store's system scope, the numbers, first
// names and message ids of the people of campaigns that ended
// RecipientsKeptFor ago; the counts stay. It runs whatever the switches
// say.
func (s *Service) EraseRecipients(ctx context.Context) (int64, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return 0, err
	}
	var n int64
	err := s.inTx(ctx, func(ctx context.Context) error {
		now := s.d.Clock.Now()
		var err error
		n, err = s.d.Recipients.EraseEnded(ctx, now.Add(-campaigns.RecipientsKeptFor), now)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("erase the campaigns' people: %w", err)
	}
	return n, nil
}

// CancelStalled cancels, in the store's system scope, the sending campaign
// that made no progress for campaigns.StalledAfter, and reports whether it
// did. People not reached become not sent and the end time starts their
// 30-day erasure. It runs whatever the switches and the store's state say,
// so a campaign held by an issue, or by a suspended store, still ends
// (ADR 0043, phase 5).
func (s *Service) CancelStalled(ctx context.Context) (bool, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return false, err
	}
	var cancelled bool
	err := s.inTx(ctx, func(ctx context.Context) error {
		c, found, err := s.d.Campaigns.Sending(ctx)
		if err != nil || !found {
			return err
		}
		last, err := s.d.Recipients.LastSent(ctx, c.ID())
		if err != nil || !c.Stalled(last, s.d.Clock.Now()) {
			return err
		}
		cancelled = true
		return s.cancel(ctx, c, campaigns.CancelStalled, shared.UserID{})
	})
	if err != nil {
		return false, fmt.Errorf("cancel the stalled campaign: %w", err)
	}
	return cancelled, nil
}
