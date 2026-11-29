package clientarea

import (
	"context"
	"fmt"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Service implements UseCases.
type Service struct {
	orders Orders
}

var _ UseCases = (*Service)(nil)

// NewService returns Minhas encomendas over orders.
func NewService(orders Orders) *Service { return &Service{orders: orders} }

// Orders implements UseCases. It checks the caller itself, before orders
// does, so a staff token never reaches a read.
func (s *Service) Orders(ctx context.Context, page shared.PageRequest) (shared.Page[apporder.ClientOrderSummary], error) {
	if _, err := authz.RequireClient(ctx); err != nil {
		return shared.Page[apporder.ClientOrderSummary]{}, err
	}
	out, err := s.orders.MyOrders(ctx, page)
	if err != nil {
		return shared.Page[apporder.ClientOrderSummary]{}, fmt.Errorf("list client orders: %w", err)
	}
	return out, nil
}

// Order implements UseCases.
func (s *Service) Order(ctx context.Context, id shared.OrderID) (apporder.ClientOrderView, error) {
	if _, err := authz.RequireClient(ctx); err != nil {
		return apporder.ClientOrderView{}, err
	}
	out, err := s.orders.MyOrder(ctx, id)
	if err != nil {
		return apporder.ClientOrderView{}, fmt.Errorf("read client order %s: %w", id, err)
	}
	return out, nil
}
