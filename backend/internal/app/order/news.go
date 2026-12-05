package order

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// NewsConsent is a checked "Quero receber novidades da loja pelo WhatsApp"
// at Finalizar: the order just placed, its number and the typed WhatsApp.
type NewsConsent struct {
	Order  shared.OrderID
	Number int
	Phone  string
	At     time.Time
}

// News opens the store's aceite de novidades for a store page order whose
// box was checked (app/campaigns' ForStorefront through adapter/inproc), in
// the order's transaction and store page scope, while the store asks for it
// now; it does nothing otherwise, nor when an aceite is already open. Nil
// while META_ENABLED is off (ADR 0043, phase 5).
type News interface {
	OpenFromOrder(ctx context.Context, in NewsConsent) error
}

// newsPlaced opens the aceite of a checked box. An unchecked box changes
// nothing: it is never a stop (ADR 0043, phase 5).
func (s *Service) newsPlaced(ctx context.Context, checked bool, p placedOrder) error {
	if !checked || s.d.News == nil {
		return nil
	}
	in := NewsConsent{Order: p.order.ID(), Number: int(p.order.Number()), Phone: p.phone, At: p.w.now}
	if err := s.d.News.OpenFromOrder(ctx, in); err != nil {
		return fmt.Errorf("open the aceite de novidades: %w", err)
	}
	return nil
}
