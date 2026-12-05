package campaignsports

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RecipientCases are the contract of appcampaigns.Recipients.
var RecipientCases = []suiteCase{
	{"the queue claims oldest first, once, and each claim ends once", recipientQueue},
	{"Meta's statuses move a recipient forward only", recipientStatuses},
	{"the counts, the daily window, stale claims and the cancel", recipientCounts},
	{"the last person sent, zero when nobody was", recipientLastSent},
	{"stops count within 7 days, and the erasure keeps the counts", recipientStopsAndErasure},
	{"another store sees no recipient", recipientIsolation},
}

func picks(n int) []campaigns.Pick {
	out := make([]campaigns.Pick, n)
	for i := range out {
		out[i] = campaigns.Pick{Phone: newPhone(), FirstName: "Maria"}
	}
	return out
}

func (h Harness) claim(t *testing.T, s Store, c shared.ID, n int, at time.Time) []appcampaigns.Claim {
	t.Helper()
	var out []appcampaigns.Claim
	h.must(t, s.system(), func(ctx context.Context) error {
		var err error
		out, err = h.Recipients.Claim(ctx, c, n, at)
		return err
	})
	return out
}

func (h Harness) tally(t *testing.T, s Store, c shared.ID) appcampaigns.Tally {
	t.Helper()
	var out map[shared.ID]appcampaigns.Tally
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		out, err = h.Recipients.Tallies(ctx, []shared.ID{c})
		return err
	})
	return out[c]
}

func recipientQueue(t *testing.T, h Harness) {
	s := h.NewStore(t)
	people := picks(4)
	people[3].FirstName = ""
	c := h.sending(t, s, people)
	now := h.Now()
	first := h.claim(t, s, c.ID(), 2, now)
	if len(first) != 2 || first[0].Phone != people[0].Phone || first[1].Phone != people[1].Phone || first[0].FirstName != "Maria" {
		t.Fatalf("first claim = %+v", first)
	}
	rest := h.claim(t, s, c.ID(), 10, now)
	if len(rest) != 2 || rest[0].Phone != people[2].Phone || rest[1].FirstName != "" {
		t.Fatalf("second claim = %+v", rest)
	}
	if again := h.claim(t, s, c.ID(), 10, now); len(again) != 0 {
		t.Errorf("a claim was claimed again: %+v", again)
	}
	msg := "wamid." + h.NewMetaID()
	h.must(t, s.system(), func(ctx context.Context) error {
		if err := h.Recipients.Sent(ctx, first[0].ID, msg, now); err != nil {
			return err
		}
		if err := h.Recipients.Fail(ctx, first[1].ID, campaigns.FailureNotOnWhatsApp, now); err != nil {
			return err
		}
		if err := h.Recipients.Skip(ctx, rest[0].ID, now); err != nil {
			return err
		}
		return h.Recipients.Release(ctx, rest[1].ID)
	})
	for name, f := range map[string]func(ctx context.Context) error{
		"Sent twice": func(ctx context.Context) error { return h.Recipients.Sent(ctx, first[0].ID, msg, now) },
		"Fail a sent one": func(ctx context.Context) error {
			return h.Recipients.Fail(ctx, first[0].ID, campaigns.FailureOther, now)
		},
		"Skip a failed one":    func(ctx context.Context) error { return h.Recipients.Skip(ctx, first[1].ID, now) },
		"Release a queued one": func(ctx context.Context) error { return h.Recipients.Release(ctx, rest[1].ID) },
	} {
		if err := h.in(s.system(), f); !errors.Is(err, campaigns.ErrInvalidTransition) {
			t.Errorf("%s: %v", name, err)
		}
	}
	back := h.claim(t, s, c.ID(), 10, now)
	if len(back) != 1 || back[0].ID != rest[1].ID {
		t.Errorf("the released one is queued again: %+v", back)
	}
	tl := h.tally(t, s, c.ID())
	if tl.Sent != 1 || tl.Failed != 1 || tl.NotSent != 1 || tl.Claimed != 1 || tl.Failures[campaigns.FailureNotOnWhatsApp] != 1 {
		t.Errorf("tally = %+v", tl)
	}
}

func recipientStatuses(t *testing.T, h Harness) {
	s := h.NewStore(t)
	people := picks(2)
	c := h.sending(t, s, people)
	now := h.Now()
	claims := h.claim(t, s, c.ID(), 2, now)
	msgs := []string{"wamid." + h.NewMetaID(), "wamid." + h.NewMetaID()}
	h.must(t, s.system(), func(ctx context.Context) error {
		for i, cl := range claims {
			if err := h.Recipients.Sent(ctx, cl.ID, msgs[i], now); err != nil {
				return err
			}
		}
		return nil
	})
	apply := func(msg string, to campaigns.RecipientState, failure campaigns.FailureKind) (string, bool) {
		t.Helper()
		var (
			phone string
			ok    bool
		)
		h.must(t, s.system(), func(ctx context.Context) error {
			var err error
			phone, ok, err = h.Recipients.ApplyStatus(ctx, appcampaigns.StatusUpdate{MessageID: msg, To: to, Failure: failure, At: now})
			return err
		})
		return phone, ok
	}
	if phone, ok := apply(msgs[0], campaigns.RecipientDelivered, ""); !ok || phone != claims[0].Phone {
		t.Errorf("delivered = %q, %v", phone, ok)
	}
	if _, ok := apply(msgs[0], campaigns.RecipientDelivered, ""); ok {
		t.Error("a repeated delivered moved it")
	}
	if _, ok := apply(msgs[0], campaigns.RecipientRead, ""); !ok {
		t.Error("read after delivered was refused")
	}
	if _, ok := apply(msgs[0], campaigns.RecipientDelivered, ""); ok {
		t.Error("a late delivered after read moved it back")
	}
	if phone, ok := apply(msgs[1], campaigns.RecipientFailed, campaigns.FailureStoppedOffers); !ok || phone != claims[1].Phone {
		t.Errorf("failed = %q, %v", phone, ok)
	}
	if _, ok := apply("wamid.unknown", campaigns.RecipientDelivered, ""); ok {
		t.Error("an unknown message moved something")
	}
	if _, ok := apply("", campaigns.RecipientDelivered, ""); ok {
		t.Error("an empty message id moved something")
	}
	tl := h.tally(t, s, c.ID())
	if tl.Read != 1 || tl.Failed != 1 || tl.Failures[campaigns.FailureStoppedOffers] != 1 || tl.UpdatedAt.IsZero() {
		t.Errorf("tally = %+v", tl)
	}
}

func recipientCounts(t *testing.T, h Harness) {
	s := h.NewStore(t)
	c := h.sending(t, s, picks(5))
	waiting := func() int {
		t.Helper()
		var n int
		h.must(t, s.system(), func(ctx context.Context) error {
			var err error
			n, err = h.Recipients.Waiting(ctx, c.ID())
			return err
		})
		return n
	}
	if waiting() != 5 {
		t.Fatalf("Waiting = %d", waiting())
	}
	start := h.Now()
	claims := h.claim(t, s, c.ID(), 3, start)
	h.must(t, s.system(), func(ctx context.Context) error {
		if err := h.Recipients.Sent(ctx, claims[0].ID, "wamid."+h.NewMetaID(), start); err != nil {
			return err
		}
		return h.Recipients.Sent(ctx, claims[1].ID, "wamid."+h.NewMetaID(), start.Add(time.Hour))
	})
	h.must(t, s.system(), func(ctx context.Context) error {
		n, oldest, err := h.Recipients.SentSince(ctx, start)
		if err != nil || n != 2 || !oldest.Equal(start) {
			t.Errorf("SentSince(start) = %d, %v, %v", n, oldest, err)
		}
		n, oldest, err = h.Recipients.SentSince(ctx, start.Add(time.Minute))
		if err != nil || n != 1 || !oldest.Equal(start.Add(time.Hour)) {
			t.Errorf("SentSince(start+1m) = %d, %v, %v", n, oldest, err)
		}
		stale, err := h.Recipients.FailStale(ctx, start.Add(time.Second), start.Add(time.Hour))
		if err != nil || stale != 1 {
			t.Errorf("FailStale = %d, %v", stale, err)
		}
		cancelled, err := h.Recipients.CancelQueued(ctx, c.ID(), start)
		if err != nil || cancelled != 2 {
			t.Errorf("CancelQueued = %d, %v", cancelled, err)
		}
		return nil
	})
	if waiting() != 0 {
		t.Errorf("Waiting after the cancel = %d", waiting())
	}
	tl := h.tally(t, s, c.ID())
	if tl.Sent != 2 || tl.Failed != 1 || tl.Failures[campaigns.FailureOther] != 1 || tl.NotSent != 2 {
		t.Errorf("tally = %+v", tl)
	}
}

func recipientLastSent(t *testing.T, h Harness) {
	s := h.NewStore(t)
	c := h.sending(t, s, picks(2))
	lastSent := func() time.Time {
		t.Helper()
		var last time.Time
		h.must(t, s.system(), func(ctx context.Context) error {
			var err error
			last, err = h.Recipients.LastSent(ctx, c.ID())
			return err
		})
		return last
	}
	if last := lastSent(); !last.IsZero() {
		t.Errorf("LastSent with nobody sent = %v", last)
	}
	start := h.Now()
	claims := h.claim(t, s, c.ID(), 2, start)
	h.must(t, s.system(), func(ctx context.Context) error {
		if err := h.Recipients.Sent(ctx, claims[1].ID, "wamid."+h.NewMetaID(), start.Add(time.Hour)); err != nil {
			return err
		}
		return h.Recipients.Sent(ctx, claims[0].ID, "wamid."+h.NewMetaID(), start)
	})
	if last := lastSent(); !last.Equal(start.Add(time.Hour)) {
		t.Errorf("LastSent = %v, want %v", last, start.Add(time.Hour))
	}
}

func recipientStopsAndErasure(t *testing.T, h Harness) {
	s := h.NewStore(t)
	people := picks(3)
	c := h.sending(t, s, people)
	sentAt := h.Now()
	claims := h.claim(t, s, c.ID(), 3, sentAt)
	h.must(t, s.system(), func(ctx context.Context) error {
		for _, cl := range claims[:2] {
			if err := h.Recipients.Sent(ctx, cl.ID, "wamid."+h.NewMetaID(), sentAt); err != nil {
				return err
			}
		}
		return nil
	})
	mark := func(phone string, at time.Time) int64 {
		t.Helper()
		var n int64
		h.must(t, s.system(), func(ctx context.Context) error {
			var err error
			n, err = h.Recipients.MarkStops(ctx, []string{phone}, at)
			return err
		})
		return n
	}
	if n := mark(people[0].Phone, sentAt.Add(campaigns.StopWindow+time.Hour)); n != 0 {
		t.Errorf("a stop after 7 days marked %d", n)
	}
	if n := mark(people[0].Phone, sentAt.Add(time.Hour)); n != 1 {
		t.Errorf("a stop within 7 days marked %d", n)
	}
	if n := mark(people[0].Phone, sentAt.Add(2*time.Hour)); n != 0 {
		t.Errorf("a second stop marked %d", n)
	}
	if n := mark(people[2].Phone, sentAt.Add(time.Hour)); n != 0 {
		t.Errorf("a stop of a number never sent marked %d", n)
	}
	h.eraseAfterEnd(t, s, c, sentAt)
	if n := mark(people[1].Phone, sentAt.Add(time.Hour)); n != 0 {
		t.Errorf("a stop found an erased number: %d", n)
	}
}

// eraseAfterEnd ends the campaign at end and erases its recipients only
// once it ended, keeping the counts.
func (h Harness) eraseAfterEnd(t *testing.T, s Store, c *campaigns.Campaign, end time.Time) {
	t.Helper()
	sentAt := end
	if err := c.Complete(end); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.system(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, c) })
	erase := func(before time.Time) int64 {
		t.Helper()
		var n int64
		h.must(t, s.system(), func(ctx context.Context) error {
			var err error
			n, err = h.Recipients.EraseEnded(ctx, before, before)
			return err
		})
		return n
	}
	if n := erase(sentAt); n != 0 {
		t.Errorf("erased %d before the end", n)
	}
	if n := erase(sentAt.Add(time.Second)); n != 3 {
		t.Errorf("erased %d, want 3", n)
	}
	if n := erase(sentAt.Add(time.Hour)); n != 0 {
		t.Errorf("erased %d again", n)
	}
	tl := h.tally(t, s, c.ID())
	if tl.Sent != 2 || tl.Stops != 1 || tl.Claimed != 1 {
		t.Errorf("tally after the erasure = %+v", tl)
	}
}

func recipientIsolation(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	c := h.sending(t, s, picks(2))
	if got := h.claim(t, other, c.ID(), 10, h.Now()); len(got) != 0 {
		t.Errorf("another store claimed %d", len(got))
	}
	if tl := h.tally(t, other, c.ID()); tl.Queued != 0 {
		t.Errorf("another store's tally = %+v", tl)
	}
	if err := h.in(s.page(), func(ctx context.Context) error { _, err := h.Recipients.Waiting(ctx, c.ID()); return err }); err == nil {
		t.Error("the store page counted recipients")
	}
}
