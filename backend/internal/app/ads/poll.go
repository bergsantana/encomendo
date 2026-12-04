package ads

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The worker's reading of ended ads (ADR 0043, phase 2): Meta still
// revises their last days, so they are read once a day for a week.
const (
	PollEndedFor   = 7 * 24 * time.Hour
	PollEndedEvery = 24 * time.Hour
	// DefaultBusyWait is how long a store is left alone when Meta says its ad
	// account is busy without saying for how long.
	DefaultBusyWait = 15 * time.Minute
	// noReason stands for a rejection Meta gave no feedback for.
	noReason = "A Meta não informou o motivo."
)

// Poll is the worker's hourly pass over one store, in its system scope
// (authz.RequireSystem). With no connection, or one that is choosing or
// needs a new login, it does nothing. For each ad ToPoll returns, it reads
// Meta: the ad of a schedule that is over is ended (its campaign archived);
// otherwise Meta's review, a pause, resume or delete made in Ads Manager and
// the ad account's issue are applied. Then the results of yesterday and
// today (and of an ended ad's last days) and the whole-life totals are
// saved. Meta answering busy stops the pass with RetryAfter set; a token
// Meta refuses marks the connection needs_reconnect. One ad failing
// otherwise does not stop the others: the first error is returned after
// the pass.
func (s *Service) Poll(ctx context.Context) (PollResult, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return PollResult{}, err
	}
	if s.d.Publisher == nil {
		return PollResult{}, ErrMetaOff
	}
	c, found, err := s.read(ctx)
	if err != nil || !found || !c.Usable(s.d.Clock.Now()) || c.State() != ads.ConnectionConnected {
		return PollResult{}, err
	}
	access, err := s.open(c.Tenant(), c.Token())
	if err != nil {
		return PollResult{}, err
	}
	loc, err := s.d.Store.Location(ctx)
	if err != nil {
		return PollResult{}, fmt.Errorf("read the store's time zone: %w", err)
	}
	var due []*ads.Ad
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		due, err = s.d.Ads.ToPoll(ctx, s.d.Clock.Now())
		return err
	})
	if err != nil {
		return PollResult{}, fmt.Errorf("list the ads to read: %w", err)
	}
	pc := pollRun{l: linked{conn: c, access: access}, loc: loc, today: shared.DateOf(s.d.Clock.Now(), loc)}
	return s.pollAll(ctx, pc, due)
}

// pollRun is one store's pass: its connection, its zone and its day.
type pollRun struct {
	l     linked
	loc   *time.Location
	today shared.CivilDate
}

func (s *Service) pollAll(ctx context.Context, pc pollRun, due []*ads.Ad) (PollResult, error) {
	var (
		res   PollResult
		first error
	)
	for _, a := range due {
		moved, err := s.pollAd(ctx, pc, a)
		switch {
		case errors.Is(err, ErrMetaBusy):
			res.RetryAfter = RetryAfter(err)
			if res.RetryAfter <= 0 {
				res.RetryAfter = DefaultBusyWait
			}
			return res, first
		case errors.Is(err, ErrMetaUnauthorized):
			return res, s.metaFailed(ctx, pc.l.conn, err)
		case err != nil && first == nil:
			first = fmt.Errorf("read ad %s: %w", a.ID(), err)
		case err == nil:
			res.Read++
		}
		res.Moved += moved.moved
		res.Ended += moved.ended
	}
	return res, first
}

// pollOutcome counts what one ad's poll did.
type pollOutcome struct{ moved, ended int }

// pollAd reads one ad from Meta, then applies it to the ad as stored now.
func (s *Service) pollAd(ctx context.Context, pc pollRun, a *ads.Ad) (pollOutcome, error) {
	change, err := s.readMeta(ctx, pc, a)
	if err != nil {
		return pollOutcome{}, err
	}
	days, totals, err := s.readResults(ctx, pc, a)
	if err != nil {
		return pollOutcome{}, err
	}
	var out pollOutcome
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		stored, err := s.d.Ads.ByID(ctx, a.ID())
		if err != nil {
			return err
		}
		before := stored.Status()
		if err := change(stored); err != nil {
			return err
		}
		if err := stored.RecordResults(totals, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Ads.SaveDays(ctx, a.ID(), days, s.d.Clock.Now()); err != nil {
			return err
		}
		out = outcome(before, stored.Status())
		return s.d.Ads.Update(ctx, stored)
	})
	return out, err
}

func outcome(before, after ads.Status) pollOutcome {
	switch {
	case before == after:
		return pollOutcome{}
	case after == ads.StatusEnded:
		return pollOutcome{moved: 1, ended: 1}
	}
	return pollOutcome{moved: 1}
}

// readMeta reads what changed at Meta and returns it as a change of the
// stored ad. An ended or rejected ad only has its results read; an ad whose
// schedule is over has its campaign archived and is ended.
func (s *Service) readMeta(ctx context.Context, pc pollRun, a *ads.Ad) (func(*ads.Ad) error, error) {
	if a.Status().Final() {
		return func(*ads.Ad) error { return nil }, nil
	}
	if a.Schedule().Over(pc.today) {
		if err := s.d.Publisher.SetStatus(ctx, pc.l.access, a.Meta().CampaignID, RunArchived); err != nil {
			return nil, fmt.Errorf("archive the campaign of an ad past its end: %w", err)
		}
		return func(st *ads.Ad) error { return ignoreMove(st.End(s.d.Clock.Now())) }, nil
	}
	state, err := s.d.Publisher.AdState(ctx, pc.l.access, pc.l.conn.Choice().AdAccount.ID, a.Meta())
	if err != nil {
		return nil, fmt.Errorf("read the ad's state: %w", err)
	}
	return func(st *ads.Ad) error { return s.applyState(st, state, pc.today) }, nil
}

// applyState applies Meta's state to the stored ad: a deleted or archived
// campaign ends it, a rejection rejects it, an approval activates it, the
// campaign's switch pauses or resumes it, and the account's issue is kept.
// A move the ad's status no longer allows is skipped.
func (s *Service) applyState(a *ads.Ad, st AdState, today shared.CivilDate) error {
	now := s.d.Clock.Now()
	switch {
	case st.Campaign == RunDeleted || st.Campaign == RunArchived:
		return ignoreMove(a.End(now))
	case st.Review == ReviewRejected:
		reason := st.Reason
		if reason == "" {
			reason = noReason
		}
		if err := a.Reject(reason, now); err != nil {
			return ignoreMove(a.Reject(noReason, now))
		}
		return nil
	case st.Review == ReviewApproved && a.Status() == ads.StatusInReview:
		if err := ignoreMove(a.Approve(now)); err != nil {
			return err
		}
	}
	if err := s.applySwitch(a, st.Campaign, today); err != nil {
		return err
	}
	_, err := a.SetIssue(st.Issue, now)
	return err
}

// applySwitch follows a pause or resume made in Ads Manager.
func (s *Service) applySwitch(a *ads.Ad, campaign RunState, today shared.CivilDate) error {
	now := s.d.Clock.Now()
	switch {
	case campaign == RunPaused && a.Status() == ads.StatusActive:
		return a.Pause(now)
	case campaign == RunActive && a.Status() == ads.StatusPaused:
		return ignoreMove(a.Resume(today, now))
	}
	return nil
}

// ignoreMove drops ads.ErrInvalidTransition: Meta's news about a move the
// ad already made, or can no longer make, changes nothing.
func ignoreMove(err error) error {
	if errors.Is(err, ads.ErrInvalidTransition) {
		return nil
	}
	return err
}

// readResults reads the days Meta may still revise, yesterday and today,
// or an ended ad's last two, and the whole-life totals.
func (s *Service) readResults(ctx context.Context, pc pollRun, a *ads.Ad) ([]ads.Results, ads.Totals, error) {
	to := pc.today
	if ended := a.EndedAt(); !ended.IsZero() {
		to = shared.DateOf(ended, pc.loc)
	}
	days, err := s.d.Reporter.Insights(ctx, pc.l.access, a.Meta().AdID, to.AddDays(-1), to)
	if err != nil {
		return nil, ads.Totals{}, fmt.Errorf("read the ad's days: %w", err)
	}
	totals, err := s.d.Reporter.Lifetime(ctx, pc.l.access, a.Meta().AdID)
	if err != nil {
		return nil, ads.Totals{}, fmt.Errorf("read the ad's totals: %w", err)
	}
	return days, totals, nil
}
