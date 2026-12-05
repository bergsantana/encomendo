package ads

import "time"

// PauseCause is why the system, not the store, paused an ad: the store's
// plan no longer includes Anúncios, or the store became unpaid (ADR 0049
// section 9, C13). The screen words it as "Pausado: o plano Básico não
// inclui anúncios" or "Pausado: a loja está suspensa". The zero value is an
// ad paused by the store, or not paused.
type PauseCause string

// The causes. The strings are stored and sent in the API.
const (
	PauseNone PauseCause = ""
	// PausePlan is a downgrade, or the trial's end on Básico
	// (billing.features_removed).
	PausePlan PauseCause = "plan"
	// PauseStoreSuspended is a suspension, or a cancel taking effect
	// (billing.store_suspended).
	PauseStoreSuspended PauseCause = "store_suspended"
)

// Valid reports whether c is a known cause, PauseNone included.
func (c PauseCause) Valid() bool {
	return c == PauseNone || c == PausePlan || c == PauseStoreSuspended
}

// PausedFor returns why the system paused the ad, or PauseNone.
func (a *Ad) PausedFor() PauseCause { return a.pausedFor }

// PauseFor stops an ad for cause, at now, once Meta switched its campaign
// to PAUSED (ADR 0049 section 9). An active ad becomes paused. An ad in
// review keeps its status, because Meta's review goes on; the cause is kept,
// and the poll pauses it once Meta approves it, since its campaign is
// PAUSED. It reports whether the ad changed: an ad in review already held
// for a cause, or in any other status, changes nothing, so the event that
// asks may be replayed. A paused ad the store paused itself keeps no cause:
// it was not running anyway. An unknown or empty cause is
// ErrInvalidTransition.
func (a *Ad) PauseFor(cause PauseCause, now time.Time) (bool, error) {
	if cause == PauseNone || !cause.Valid() {
		return false, ErrInvalidTransition
	}
	switch {
	case a.status == StatusActive:
		if err := a.step(StatusPaused, now); err != nil {
			return false, err
		}
	case a.status != StatusInReview || a.pausedFor != PauseNone:
		return false, nil
	}
	a.pausedFor, a.updatedAt = cause, now
	return true, nil
}
