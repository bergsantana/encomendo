package meta

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	// ErrMissingFact means a body cannot be built because the caller left
	// out a fact it needs (the Page, the photo hash, the link, a parent
	// id). It matches shared.ErrInvalid; the text names the fact.
	ErrMissingFact = fmt.Errorf("meta: missing fact: %w", shared.ErrInvalid)
	// ErrBadInsights means a body of insights is not what Meta documents.
	ErrBadInsights = errors.New("meta: unreadable insights")
	// ErrStaleEvent means a conversion event is older than the 7 days
	// Meta accepts; one stale event would fail the whole batch.
	ErrStaleEvent = fmt.Errorf("meta: the event is older than 7 days: %w", shared.ErrInvalid)
	// ErrBadEvent means a conversion event lacks a field Meta requires or
	// holds a value Meta would refuse.
	ErrBadEvent = fmt.Errorf("meta: invalid conversion event: %w", shared.ErrInvalid)
	// ErrBatchSize means a batch of events is empty or has more than the
	// 1000 events Meta accepts.
	ErrBatchSize = fmt.Errorf("meta: a batch holds 1 to 1000 events: %w", shared.ErrInvalid)
)

func missing(fact string) error { return fmt.Errorf("%w: %s", ErrMissingFact, fact) }
