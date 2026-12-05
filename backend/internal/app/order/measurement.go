package order

import (
	"context"
	"fmt"
	"slices"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MeasurementInput is the client's "Aceitar" on the store page's measuring
// notice with the arrival the page kept, and the placing request's client
// as the HTTP adapter read it (ADR 0043, phase 4). The user agent and IP go
// only into the queued Purchase. Place adds the typed WhatsApp itself.
type MeasurementInput struct {
	Arrival   order.Arrival
	UserAgent string
	IP        string
}

// Measurements keeps the orders' ad sources (order_ad_sources) and queues
// their conversions (ad_conversions), in the caller's transaction. In a
// store page scope only AddSource and Enqueue reach the tables, and only for
// the order the transaction is placing (0038).
type Measurements interface {
	// AddSource stores a new order's source.
	AddSource(ctx context.Context, s order.AdSource) error
	// Enqueue stores a conversion and reports whether it is new: an order
	// has at most one of each kind, and a second one is ignored.
	Enqueue(ctx context.Context, c order.Conversion) (bool, error)
	// Source returns the order's source with its ad's name as it is now
	// ("" when the source names no ad), or false when the order has none.
	Source(ctx context.Context, id shared.OrderID) (SourceRecord, bool, error)
	// Stop saves a stopped source and drops the order's conversions not yet
	// sent, erasing their user agent and IP.
	Stop(ctx context.Context, s order.AdSource) error
	// Drop drops the order's conversions not yet sent, at at, erasing their
	// user agent and IP, and leaves its source as it is: an order the system
	// cancelled unpaid sends nothing to Meta (ADR 0046 section 8).
	Drop(ctx context.Context, id shared.OrderID, at time.Time) error
}

// SourceRecord is a stored source and its ad's current name.
type SourceRecord struct {
	order.AdSource
	AdName string
}

// AdMeasuring answers, in the store page scope, whether the store measures
// its Meta ads now and whether an id is one of its ads: app/ads' Measuring,
// which cmd/api passes as it is, since it already has this shape (no
// type to map). Nil while META_ENABLED is off: nothing is measured.
type AdMeasuring interface {
	MeasuresNow(ctx context.Context) (bool, error)
	StoreAd(ctx context.Context, id shared.ID) (bool, error)
}

// FromAdView is "Veio do anúncio {nome}" / "Veio do formulário do anúncio
// {nome}". Staff data, never on the store page, tracking or Minhas
// encomendas (rule 7).
type FromAdView struct {
	ID   shared.ID
	Name string
	Via  order.AdVia
}

// MeasurementView is the consent record: "o cliente aceitou em {data}", and
// "Medição parada em {data}" once stopped. It holds no click id, user agent
// or IP.
type MeasurementView struct {
	AcceptedAt time.Time
	StoppedAt  time.Time
}

// placedOrder is a store page order just inserted, with its write context
// and the WhatsApp the client typed.
type placedOrder struct {
	order *order.Order
	w     writeCtx
	phone string
}

// measurePlaced keeps a store page order's measuring, in Place's transaction
// and before any claim (store_order_is_new): only with "Aceitar" and while
// the store measures now. The ad is kept when the campaign is one of the
// store's ads; the Purchase is queued with the request's client.
func (s *Service) measurePlaced(ctx context.Context, in *MeasurementInput, p placedOrder) error {
	if in == nil || s.d.Measuring == nil {
		return nil
	}
	measures, err := s.d.Measuring.MeasuresNow(ctx)
	if err != nil || !measures {
		return err
	}
	o, w := p.order, p.w
	src, campaign := order.NewStorePageSource(o.ID(), in.Arrival, p.phone, w.now)
	if ad, ok := order.AdOfCampaign(campaign); ok {
		known, err := s.d.Measuring.StoreAd(ctx, ad)
		if err != nil {
			return err
		}
		if known {
			src.Ad = ad
		}
	}
	if err := s.d.Measurements.AddSource(ctx, src); err != nil {
		return fmt.Errorf("keep the order's measuring: %w", err)
	}
	page, err := s.d.Tracking.PageURL(w.facts.Slug)
	if err != nil {
		return fmt.Errorf("store page url: %w", err)
	}
	c, ok := order.NewPurchase(order.PurchaseSpec{
		ID: s.d.IDs.NewID(), Source: src, Value: total(o), SourceURL: page, UserAgent: in.UserAgent, IP: in.IP, At: w.now,
	})
	if !ok {
		return nil
	}
	if _, err := s.d.Measurements.Enqueue(ctx, c); err != nil {
		return fmt.Errorf("queue the order's Purchase: %w", err)
	}
	return nil
}

// sourceFromLead keeps, for an order made with "Criar pedido", the
// Interessado's ad: "Veio do formulário do anúncio". Nothing is sent.
func (s *Service) sourceFromLead(ctx context.Context, id shared.OrderID, ad shared.ID) error {
	if ad.IsZero() {
		return nil
	}
	if err := s.d.Measurements.AddSource(ctx, order.NewLeadFormSource(id, ad)); err != nil {
		return fmt.Errorf("keep the order's ad: %w", err)
	}
	return nil
}

// measurePayment queues "Pagamento" when events record a payment of o at
// now: only for an order still measured, within 7 days of its placing, and
// once per order (the first payment that counts). Its value is the order's
// total now.
func (s *Service) measurePayment(ctx context.Context, o *order.Order, events []appshared.Event, now time.Time) error {
	if !slices.ContainsFunc(events, func(e appshared.Event) bool { _, ok := e.(order.PaymentRecorded); return ok }) {
		return nil
	}
	src, ok, err := s.d.Measurements.Source(ctx, o.ID())
	if err != nil || !ok {
		return err
	}
	c, ok := order.NewPayment(s.d.IDs.NewID(), src.AdSource, total(o), now)
	if !ok {
		return nil
	}
	if _, err := s.d.Measurements.Enqueue(ctx, c); err != nil {
		return fmt.Errorf("queue the order's Pagamento: %w", err)
	}
	return nil
}

// measurementViews reads o's source for the staff view: fromAd while the
// source names an ad that still exists, and the consent record of a store
// page order.
func (s *Service) measurementViews(ctx context.Context, id shared.OrderID) (*FromAdView, *MeasurementView, error) {
	src, ok, err := s.d.Measurements.Source(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("measuring of order %s: %w", id, err)
	}
	if !ok {
		return nil, nil, nil
	}
	var from *FromAdView
	if !src.Ad.IsZero() && src.AdName != "" {
		from = &FromAdView{ID: src.Ad, Name: src.AdName, Via: src.Via}
	}
	var m *MeasurementView
	if src.Via == order.AdViaStorePage {
		m = &MeasurementView{AcceptedAt: src.ConsentAt, StoppedAt: src.StoppedAt}
	}
	return from, m, nil
}

// StopMeasurement is "Parar a medição" (order:write; served whatever
// META_ENABLED says): in one transaction the order's conversions not yet
// sent are dropped, its click id and ad forgotten, the stop recorded with
// the consent kept, and "{Nome} parou a medição dos anúncios" written to
// the history. An order with no measuring, or one already stopped, is
// answered as it is. What Meta already has stays with Meta (ADR 0043).
func (s *Service) StopMeasurement(ctx context.Context, id shared.OrderID) (View, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return View{}, err
	}
	var out View
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		w, err := s.writeCtx(ctx, by)
		if err != nil {
			return err
		}
		o, err := s.loadForWrite(ctx, by.TenantID(), id)
		if err != nil {
			return err
		}
		stopped, err := s.stopSource(ctx, o, w)
		if err != nil || !stopped {
			if err == nil {
				out, err = s.view(ctx, o, w.read())
			}
			return err
		}
		if err := s.save(ctx, o, w, nil); err != nil {
			return err
		}
		out, err = s.savedView(ctx, o, w.read())
		return err
	})
	return out, err
}

// stopSource stops o's source, if it is measured, and notes it in o's
// history.
func (s *Service) stopSource(ctx context.Context, o *order.Order, w writeCtx) (bool, error) {
	src, ok, err := s.d.Measurements.Source(ctx, o.ID())
	if err != nil {
		return false, fmt.Errorf("measuring of order %s: %w", o.ID(), err)
	}
	if !ok || !src.Stop(w.by.UserID(), w.now) {
		return false, nil
	}
	if err := s.d.Measurements.Stop(ctx, src.AdSource); err != nil {
		return false, fmt.Errorf("stop the measuring of order %s: %w", o.ID(), err)
	}
	o.NoteMeasurementStopped(w.by.UserID(), w.now)
	return true, nil
}
