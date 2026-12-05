package billing

import "github.com/bergsantana/encomendo/backend/internal/domain/shared"

// ledger is what a subscription's decisions read from its invoices. The
// callers pass the subscription's invoices that are open, or that pay its
// current or next period; invoices of another subscription are ignored.
type ledger struct {
	invoices []*Invoice
}

func (s *Subscription) ledger(invoices []*Invoice) ledger {
	var l ledger
	for _, inv := range invoices {
		if inv != nil && inv.subscription == s.id {
			l.invoices = append(l.invoices, inv)
		}
	}
	return l
}

// with returns the ledger with inv in place of any copy of it the caller
// read before inv changed.
func (l ledger) with(inv *Invoice) ledger {
	out := ledger{invoices: []*Invoice{inv}}
	for _, other := range l.invoices {
		if other.id != inv.id {
			out.invoices = append(out.invoices, other)
		}
	}
	return out
}

// period returns the invoice, open or paid, that pays the period starting
// on start; nil for none.
func (l ledger) period(start shared.CivilDate) *Invoice {
	for _, inv := range l.invoices {
		if inv.state != InvoiceStateVoid && inv.kind.paysPeriod() && inv.periodStart == start {
			return inv
		}
	}
	return nil
}

// paid reports whether the period starting on start is paid.
func (l ledger) paid(start shared.CivilDate) bool {
	inv := l.period(start)
	return inv != nil && inv.state == InvoiceStatePaid
}

// openProration reports whether an upgrade's invoice is still open.
func (l ledger) openProration() bool {
	for _, inv := range l.invoices {
		if inv.state == InvoiceStateOpen && inv.kind == InvoiceProration {
			return true
		}
	}
	return false
}

// prorationOn reports whether an upgrade's invoice, open or paid, starts on
// day.
func (l ledger) prorationOn(day shared.CivilDate) bool {
	for _, inv := range l.invoices {
		if inv.state != InvoiceStateVoid && inv.kind == InvoiceProration && inv.periodStart == day {
			return true
		}
	}
	return false
}

// open returns the open invoices.
func (l ledger) open() []*Invoice {
	var out []*Invoice
	for _, inv := range l.invoices {
		if inv.state == InvoiceStateOpen {
			out = append(out, inv)
		}
	}
	return out
}

// earliestOpen returns the open invoice due first; nil for none.
func (l ledger) earliestOpen() *Invoice {
	var out *Invoice
	for _, inv := range l.open() {
		if out == nil || inv.due.Before(out.due) {
			out = inv
		}
	}
	return out
}

// earliestOverdue returns the open invoice due first among those overdue
// on today; nil for none.
func (l ledger) earliestOverdue(today shared.CivilDate) *Invoice {
	if inv := l.earliestOpen(); inv != nil && inv.overdue(today) {
		return inv
	}
	return nil
}

// openReactivation returns the open reactivation invoice; nil for none.
func (l ledger) openReactivation() *Invoice {
	for _, inv := range l.open() {
		if inv.kind == InvoiceReactivation {
			return inv
		}
	}
	return nil
}

// upgradedTo reports whether an upgrade's invoice, open or paid, moved the
// subscription to plan during the period [start, end).
func (l ledger) upgradedTo(plan PlanRef, start, end shared.CivilDate) bool {
	for _, inv := range l.invoices {
		if inv.state != InvoiceStateVoid && inv.kind == InvoiceProration && inv.plan == plan &&
			!inv.periodStart.Before(start) && inv.periodStart.Before(end) {
			return true
		}
	}
	return false
}
