package ads

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// adAt reads the ad in its own transaction and checks the version the
// screen read: shared.ErrVersionConflict when it moved on.
func (s *Service) adAt(ctx context.Context, id shared.ID, version int) (*ads.Ad, error) {
	var a *ads.Ad
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		a, err = s.adIn(ctx, id, version)
		return err
	})
	return a, err
}

// adIn reads the ad at version inside the caller's transaction.
func (s *Service) adIn(ctx context.Context, id shared.ID, version int) (*ads.Ad, error) {
	a, err := s.d.Ads.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Version() != version {
		return nil, shared.ErrVersionConflict
	}
	return a, nil
}

// refused gives ads.ErrInvalidTransition the title of the action.
func refused(err error, title string) error {
	if errors.Is(err, ads.ErrInvalidTransition) {
		return &MoveRefusedError{Title: title}
	}
	return err
}

// Submit is "Enviar para a Meta" (ads:manage): it makes the steps of the
// draft's chain still missing, with the same keys, and answers the ad in
// review. The budget, the target, the photo and the store page are checked
// again as Create checks them. It returns a *MoveRefusedError (MsgAlreadySent)
// past draft, ads.ErrSubmitInProgress while another send runs,
// shared.ErrVersionConflict, the connection's errors, and Meta's, which keep
// the draft.
func (s *Service) Submit(ctx context.Context, in ActionInput) (AdView, error) {
	if _, err := s.manager(ctx); err != nil {
		return AdView{}, err
	}
	l, err := s.connected(ctx)
	if err != nil {
		return AdView{}, err
	}
	a, err := s.adAt(ctx, in.ID, in.Version)
	if err != nil {
		return AdView{}, err
	}
	if a.Status() != ads.StatusDraft {
		return AdView{}, &MoveRefusedError{Title: MsgAlreadySent}
	}
	facts, err := s.checkResend(ctx, l, a)
	if err != nil {
		return AdView{}, err
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if a, err = s.adIn(ctx, in.ID, in.Version); err != nil {
			return err
		}
		if err := a.BeginSubmit(s.d.Clock.Now()); err != nil {
			return refused(err, MsgAlreadySent)
		}
		return s.d.Ads.Update(ctx, a)
	})
	if err != nil {
		return AdView{}, err
	}
	return s.send(ctx, sendRun{ad: a, l: l, facts: facts})
}

// checkResend checks a draft again before a send: its budget against Meta's
// minimum of now, then checkSend.
func (s *Service) checkResend(ctx context.Context, l linked, a *ads.Ad) (sendFacts, error) {
	minimum, err := s.minimum(ctx, l)
	if err != nil {
		return sendFacts{}, err
	}
	if _, err := ads.NewBudget(a.Budget().Daily(), minimum); err != nil {
		return sendFacts{}, err
	}
	return s.checkSend(ctx, a.Kind(), a.Target(), a.Photo())
}

// Discard is "Excluir rascunho" (ads:manage): it deletes a draft, then, best
// effort, the PAUSED objects a failed send made at Meta, which never spend
// either way. It returns a *MoveRefusedError (MsgOnlyDrafts) past draft,
// ads.ErrSubmitInProgress while a send runs, ErrAdNotFound and
// shared.ErrVersionConflict.
func (s *Service) Discard(ctx context.Context, in ActionInput) error {
	if _, err := s.manager(ctx); err != nil {
		return err
	}
	var gone *ads.Ad
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.adIn(ctx, in.ID, in.Version)
		if err != nil {
			return err
		}
		if err := a.CheckDiscard(s.d.Clock.Now()); err != nil {
			return refused(err, MsgOnlyDrafts)
		}
		gone = a
		return s.d.Ads.Delete(ctx, a)
	})
	if err != nil {
		return err
	}
	s.forgetAtMeta(ctx, gone.Meta())
	return nil
}

// forgetAtMeta deletes what a draft's sends made at Meta, the ad first. It
// is best effort: the objects are PAUSED, so a failure leaves nothing that
// spends.
func (s *Service) forgetAtMeta(ctx context.Context, refs ads.MetaRefs) {
	ids := []string{refs.AdID, refs.CreativeID, refs.AdSetID, refs.CampaignID}
	l, err := s.connected(ctx)
	if err != nil {
		return
	}
	for _, id := range ids {
		if id != "" {
			_ = s.d.Publisher.Delete(ctx, l.access, id) // best effort, see above
		}
	}
}

// move is one of Pausar, Retomar and Encerrar: the campaign's state at Meta
// and the domain's move.
type move struct {
	title string
	state RunState
	apply func(a *ads.Ad, today shared.CivilDate, now time.Time) error
}

var (
	movePause  = move{MsgCannotPause, RunPaused, func(a *ads.Ad, _ shared.CivilDate, now time.Time) error { return a.Pause(now) }}
	moveResume = move{MsgCannotResume, RunActive, func(a *ads.Ad, today shared.CivilDate, now time.Time) error {
		return a.Resume(today, now)
	}}
	moveEnd = move{MsgCannotEnd, RunArchived, func(a *ads.Ad, _ shared.CivilDate, now time.Time) error { return a.End(now) }}
)

// Pause is "Pausar" (ads:manage): an active ad's campaign is switched to
// PAUSED at Meta, then the ad is saved paused. It returns a
// *MoveRefusedError (MsgCannotPause) from any other status, ErrAdNotFound,
// shared.ErrVersionConflict, the connection's errors and Meta's.
func (s *Service) Pause(ctx context.Context, in ActionInput) (AdView, error) {
	return s.runMove(ctx, in, movePause)
}

// Resume is "Retomar" (ads:manage): a paused ad's campaign is switched to
// ACTIVE at Meta, then the ad is saved active. A paused ad past its end date
// is refused as from any other status (MsgCannotResume); the worker ends it.
// Other errors as Pause.
func (s *Service) Resume(ctx context.Context, in ActionInput) (AdView, error) {
	return s.runMove(ctx, in, moveResume)
}

// End is "Encerrar" (ads:manage): the campaign of an ad in review, active
// or paused is archived at Meta, so it never spends again, then the ad is
// saved ended. A draft is refused (MsgCannotEnd): it is discarded instead.
// Other errors as Pause.
func (s *Service) End(ctx context.Context, in ActionInput) (AdView, error) {
	return s.runMove(ctx, in, moveEnd)
}

// runMove checks the move on the ad as read, changes Meta, then saves the
// move on the ad as it is then: Meta first, so the ad never says paused
// while it still spends.
func (s *Service) runMove(ctx context.Context, in ActionInput, m move) (AdView, error) {
	if _, err := s.manager(ctx); err != nil {
		return AdView{}, err
	}
	l, err := s.connected(ctx)
	if err != nil {
		return AdView{}, err
	}
	today, err := s.today(ctx)
	if err != nil {
		return AdView{}, err
	}
	a, err := s.adAt(ctx, in.ID, in.Version)
	if err != nil {
		return AdView{}, err
	}
	refs := a.Meta()
	if err := m.apply(a, today, s.d.Clock.Now()); err != nil {
		return AdView{}, refused(err, m.title)
	}
	// Retomar switches the ad and its ad set on too: either may have been
	// paused in Ads Manager, which the worker reads as a pause.
	ids := []string{refs.CampaignID}
	if m.state == RunActive {
		ids = []string{refs.AdID, refs.AdSetID, refs.CampaignID}
	}
	for _, id := range ids {
		if err := s.d.Publisher.SetStatus(ctx, l.access, id, m.state); err != nil {
			return AdView{}, s.metaFailed(ctx, l.conn, fmt.Errorf("switch the ad to %s: %w", m.state, err))
		}
	}
	saved, err := s.saveMove(ctx, in, func(a *ads.Ad) error { return refused(m.apply(a, today, s.d.Clock.Now()), m.title) })
	if err != nil {
		return AdView{}, err
	}
	return s.viewOf(ctx, saved, Period{})
}

// saveMove applies change to the ad at in.Version and saves it, in one
// transaction, and returns it as stored.
func (s *Service) saveMove(ctx context.Context, in ActionInput, change func(*ads.Ad) error) (*ads.Ad, error) {
	var saved *ads.Ad
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.adIn(ctx, in.ID, in.Version)
		if err != nil {
			return err
		}
		if err := change(a); err != nil {
			return err
		}
		if err := s.d.Ads.Update(ctx, a); err != nil {
			return fmt.Errorf("save the ad: %w", err)
		}
		saved, err = s.d.Ads.ByID(ctx, in.ID)
		return err
	})
	return saved, err
}

// today is the store's day now.
func (s *Service) today(ctx context.Context) (shared.CivilDate, error) {
	loc, err := s.d.Store.Location(ctx)
	if err != nil {
		return shared.CivilDate{}, fmt.Errorf("read the store's time zone: %w", err)
	}
	return shared.DateOf(s.d.Clock.Now(), loc), nil
}
