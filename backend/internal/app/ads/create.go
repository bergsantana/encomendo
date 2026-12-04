package ads

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// idempotencyTTL is how long an Idempotency-Key of "Novo anúncio" replays
// its ad.
const idempotencyTTL = 24 * time.Hour

// Create is "Novo anúncio" (ads:manage, META_ENABLED or ErrMetaOff). It
// checks the form (ValidationErrors with createAd's texts, Meta's minimum
// read live), the target and photo (checkSend), keeps the ad as a draft with
// the Idempotency-Key, then makes Meta's chain outside any transaction and
// answers the ad in review. A replay of the key answers the ad as it is now.
//
// It returns ErrIdempotencyKeyRequired, the connection's errors,
// ErrStoreNotPublished, appshared.ErrIdempotencyKeyReused or
// ErrIdempotencyKeyInFlight, and, when Meta refuses or does not answer, a
// *DraftKeptError naming the draft kept, which "Enviar para a Meta"
// resumes.
func (s *Service) Create(ctx context.Context, in NewAdInput) (AdView, error) {
	by, err := s.manager(ctx)
	if err != nil {
		return AdView{}, err
	}
	if in.Key.IsZero() {
		return AdView{}, ErrIdempotencyKeyRequired
	}
	if a, ok, err := s.replay(ctx, in.Key); err != nil || ok {
		if err != nil {
			return AdView{}, err
		}
		if a.Submitting(s.d.Clock.Now()) {
			// The key's first call is still sending (createAd: 409 conflict).
			return AdView{}, appshared.ErrIdempotencyKeyInFlight
		}
		return s.viewOf(ctx, a, Period{})
	}
	l, err := s.connected(ctx)
	if err != nil {
		return AdView{}, err
	}
	a, err := s.newDraft(ctx, by, l, in)
	if err != nil {
		return AdView{}, err
	}
	facts, err := s.checkSend(ctx, a.Kind(), a.Target(), a.Photo())
	if err != nil {
		return AdView{}, err
	}
	if err := s.insertDraft(ctx, a, in.Key); err != nil {
		return AdView{}, err
	}
	return s.send(ctx, sendRun{ad: a, l: l, facts: facts, created: true})
}

// replay returns the ad an Idempotency-Key already made, with true.
func (s *Service) replay(ctx context.Context, key appshared.IdempotencyKey) (*ads.Ad, bool, error) {
	var (
		a     *ads.Ad
		found bool
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		resource, ok, err := s.d.Idempotency.Recall(ctx, key)
		if err != nil || !ok {
			return err
		}
		id, err := shared.ParseID(resource)
		if err != nil {
			return fmt.Errorf("the idempotency key names a bad ad id: %w", err)
		}
		a, err = s.d.Ads.ByID(ctx, id)
		found = err == nil
		if errors.Is(err, ErrAdNotFound) {
			// The draft was discarded since: the key replays nothing, and is
			// spent until it expires (Remember refuses it).
			return nil
		}
		return err
	})
	return a, found, err
}

// newDraft builds the draft of in: every field's problem in one
// ValidationError.
func (s *Service) newDraft(ctx context.Context, by shared.Principal, l linked, in NewAdInput) (*ads.Ad, error) {
	loc, err := s.d.Store.Location(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the store's time zone: %w", err)
	}
	minimum, err := s.minimum(ctx, l)
	if err != nil {
		return nil, err
	}
	b, budgetErr := ads.NewBudget(in.DailyBudget, minimum)
	area, areaErr := areaOf(in.Area)
	sched, schedErr := schedule(in.Start, in.End, shared.DateOf(s.d.Clock.Now(), loc))
	if err := shared.MergeValidation(budgetErr, areaErr, schedErr); err != nil {
		return nil, err
	}
	return ads.New(ads.Spec{
		TenantID: by.TenantID(), ID: s.d.IDs.NewID(), Kind: in.Kind, Name: in.Name, Text: in.Text, Target: in.Target,
		Photo: in.Photo, Creative: in.Creative, Budget: b, Area: area, Schedule: sched, CreatedBy: by.UserID(),
	}, s.d.Clock.Now())
}

func areaOf(in AreaInput) (ads.Area, error) {
	a, err := ads.NewArea(in.CityKey, in.CityName, in.RadiusKm, nil)
	if err != nil {
		return ads.Area{}, err
	}
	return a.WithRegion(in.Region)
}

// insertDraft keeps the new draft, taken for its first send, with the key
// that made it.
func (s *Service) insertDraft(ctx context.Context, a *ads.Ad, key appshared.IdempotencyKey) error {
	if err := a.BeginSubmit(s.d.Clock.Now()); err != nil {
		return err
	}
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.d.Ads.Insert(ctx, a); err != nil {
			return fmt.Errorf("save the ad: %w", err)
		}
		return s.d.Idempotency.Remember(ctx, key, a.ID().String(), idempotencyTTL)
	})
}

// send makes Meta's chain for a draft taken by BeginSubmit, then saves what
// it made: the ad in review, or the draft with its progress. A Meta failure
// of a new ad (created) comes back as a *DraftKeptError. The saves run even
// when the caller has gone: what Meta made must never be lost.
func (s *Service) send(ctx context.Context, run sendRun) (AdView, error) {
	keep := context.WithoutCancel(ctx)
	progress, chainErr := s.runChain(ctx, run, func(p ads.Progress) error { return s.noteProgress(keep, run.ad.ID(), p) })
	saved, err := s.finishSend(keep, run.ad.ID(), progress, chainErr == nil)
	if chainErr != nil {
		chainErr = errors.Join(s.metaFailed(ctx, run.l.conn, chainErr), err)
		if run.created {
			return AdView{}, &DraftKeptError{Ad: run.ad.ID(), Name: run.ad.Name(), Err: chainErr}
		}
		return AdView{}, chainErr
	}
	if err != nil {
		return AdView{}, err
	}
	return s.viewOf(ctx, saved, Period{})
}

// sendRun is one send: the draft taken for it, the connection, the facts,
// and whether the ad was just created ("Novo anúncio").
type sendRun struct {
	ad      *ads.Ad
	l       linked
	facts   sendFacts
	created bool
}

// noteProgress keeps what a running send made, the draft still taken.
func (s *Service) noteProgress(ctx context.Context, id shared.ID, p ads.Progress) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.d.Ads.ByID(ctx, id)
		if err != nil {
			return err
		}
		if err := a.NoteProgress(p, s.d.Clock.Now()); err != nil {
			return err
		}
		return s.d.Ads.Update(ctx, a)
	})
}

// finishSend saves the end of a send on the stored draft.
func (s *Service) finishSend(ctx context.Context, id shared.ID, p ads.Progress, whole bool) (*ads.Ad, error) {
	var saved *ads.Ad
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.d.Ads.ByID(ctx, id)
		if err != nil {
			return err
		}
		now := s.d.Clock.Now()
		if whole {
			err = a.Submit(p, now)
		} else {
			err = a.KeepProgress(p, now)
		}
		if err != nil {
			return err
		}
		if err := s.d.Ads.Update(ctx, a); err != nil {
			return fmt.Errorf("save the ad: %w", err)
		}
		saved, err = s.d.Ads.ByID(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("keep what Meta made for ad %s: %w", id, err)
	}
	return saved, nil
}
