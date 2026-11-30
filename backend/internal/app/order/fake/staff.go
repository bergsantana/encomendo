package fake

import (
	"context"
	"sync"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
)

var (
	_ apporder.StaffRecipients = (*Recipients)(nil)
	_ apporder.StaffMailer     = (*StaffMail)(nil)
)

// Recipients is a StaffRecipients that answers a fixed audience.
type Recipients struct {
	mu       sync.Mutex
	audience apporder.Audience
	err      error
	asked    int
}

// NewRecipients returns Recipients that answer a.
func NewRecipients(a apporder.Audience) *Recipients { return &Recipients{audience: a} }

// Fail makes every later call return err; nil heals it.
func (r *Recipients) Fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

// Asked returns how many times the audience was asked for.
func (r *Recipients) Asked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked
}

// StoreOrderAudience implements apporder.StaffRecipients.
func (r *Recipients) StoreOrderAudience(context.Context) (apporder.Audience, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked++
	return r.audience, r.err
}

// StaffMail is a StaffMailer that keeps what it was asked to send.
type StaffMail struct {
	mu       sync.Mutex
	sent     []apporder.StoreOrderNotice
	failAt   int // the 1-based send that fails; 0 for none
	failWith error
	calls    int
}

// NewStaffMail returns a StaffMail that sends everything.
func NewStaffMail() *StaffMail { return &StaffMail{} }

// FailAt makes the n-th send (1-based, counting every call) return err.
func (m *StaffMail) FailAt(n int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failAt, m.failWith = n, err
}

// SendStoreOrderNotice implements apporder.StaffMailer.
func (m *StaffMail) SendStoreOrderNotice(_ context.Context, n apporder.StoreOrderNotice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.failAt == m.calls {
		return m.failWith
	}
	m.sent = append(m.sent, n)
	return nil
}

// Sent returns the notices that went out, in order.
func (m *StaffMail) Sent() []apporder.StoreOrderNotice {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]apporder.StoreOrderNotice(nil), m.sent...)
}
