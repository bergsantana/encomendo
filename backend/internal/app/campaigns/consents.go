package campaigns

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// HistoryLimit is how many aceites "Ver histórico" shows.
const HistoryLimit = 50

// AsksTTL is how long Asks is cached, under the store page's own key.
const AsksTTL = 5 * time.Minute

// CustomerNews reads the customer's "Novidades pelo WhatsApp" (order:read):
// the aceite belongs to the store and the WhatsApp number, whoever gave it.
// It reads whatever the plan, so "Parar de enviar" can always be offered
// (ADR 0049 section 9).
func (s *Service) CustomerNews(ctx context.Context, id shared.CustomerID) (NewsView, error) {
	if _, err := s.requireUngated(ctx, identity.PermOrderRead); err != nil {
		return NewsView{}, err
	}
	phone, err := s.customerPhone(ctx, id)
	if err != nil {
		return NewsView{}, err
	}
	return s.news(ctx, phone)
}

// SetCustomerNews marks that the customer asked for news, or stops them
// (order:write). Either is a no-op when it already holds. Stopping works
// whatever the plan; marking needs Campanhas in it (ADR 0049 section 9).
func (s *Service) SetCustomerNews(ctx context.Context, id shared.CustomerID, subscribed bool) (NewsView, error) {
	by, err := s.requireUngated(ctx, identity.PermOrderWrite)
	if err != nil {
		return NewsView{}, err
	}
	phone, err := s.customerPhone(ctx, id)
	if err != nil {
		return NewsView{}, err
	}
	return s.setNews(ctx, by, phone, subscribed)
}

// LeadNews reads the Interessado's aceite (order:read); an erased one
// answers not subscribed and no history.
func (s *Service) LeadNews(ctx context.Context, id shared.ID) (NewsView, error) {
	if _, err := s.requireUngated(ctx, identity.PermOrderRead); err != nil {
		return NewsView{}, err
	}
	l, err := s.lead(ctx, id)
	if err != nil {
		return NewsView{}, err
	}
	if l.Erased {
		return NewsView{History: []ConsentView{}}, nil
	}
	return s.news(ctx, l.Phone)
}

// SetLeadNews marks or stops the Interessado's aceite (order:write), as
// SetCustomerNews does with the plan; an erased one is ErrLeadErased.
func (s *Service) SetLeadNews(ctx context.Context, id shared.ID, subscribed bool) (NewsView, error) {
	by, err := s.requireUngated(ctx, identity.PermOrderWrite)
	if err != nil {
		return NewsView{}, err
	}
	l, err := s.lead(ctx, id)
	if err != nil {
		return NewsView{}, err
	}
	if l.Erased {
		return NewsView{}, ErrLeadErased
	}
	return s.setNews(ctx, by, l.Phone, subscribed)
}

// customerPhone reads the customer's WhatsApp in its own transaction.
func (s *Service) customerPhone(ctx context.Context, id shared.CustomerID) (string, error) {
	var phone string
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		phone, err = s.d.People.CustomerPhone(ctx, id)
		return err
	})
	return phone, err
}

// lead reads the Interessado's WhatsApp in its own transaction.
func (s *Service) lead(ctx context.Context, id shared.ID) (LeadContact, error) {
	var l LeadContact
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		l, err = s.d.People.Lead(ctx, id)
		return err
	})
	return l, err
}

// setNews opens a staff aceite when none is open, or closes the open one by
// staff, and answers the number's state. Marking one needs Campanhas in the
// store's plan (billing.ErrFeatureNotInPlan); "Parar de enviar" does not.
func (s *Service) setNews(ctx context.Context, by shared.Principal, phone string, subscribed bool) (NewsView, error) {
	if subscribed {
		if err := s.inPlan(ctx, by.TenantID()); err != nil {
			return NewsView{}, err
		}
	}
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		open, found, err := s.d.Consents.Open(ctx, campaigns.PhoneVariants(phone))
		switch {
		case err != nil:
			return err
		case subscribed && !found:
			c, err := campaigns.NewConsent(campaigns.ConsentSpec{
				TenantID: by.TenantID(), ID: s.d.IDs.NewID(), Phone: phone, Source: campaigns.ConsentStaff,
				GivenAt: s.d.Clock.Now(), GivenBy: by.UserID(),
			})
			if err != nil {
				return err
			}
			// Two "Marcar" at once: the second finds it open, a no-op.
			return s.insertOnce(ctx, c, 0)
		case !subscribed && found:
			if err := open.Close(campaigns.CloseStaff, by.UserID(), s.d.Clock.Now()); err != nil {
				return err
			}
			return s.d.Consents.Close(ctx, open)
		}
		return nil
	})
	if err != nil {
		return NewsView{}, fmt.Errorf("change the aceite: %w", err)
	}
	return s.news(ctx, phone)
}

// news reads the number's aceites, newest first.
func (s *Service) news(ctx context.Context, phone string) (NewsView, error) {
	var out NewsView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		lines, err := s.d.Consents.History(ctx, campaigns.PhoneVariants(phone), HistoryLimit)
		if err != nil {
			return err
		}
		var people []shared.UserID
		for _, l := range lines {
			people = append(people, l.GivenBy(), l.ClosedBy())
		}
		names, err := s.memberNames(ctx, people)
		if err != nil {
			return err
		}
		out.History = make([]ConsentView, 0, len(lines))
		for _, l := range lines {
			out.Subscribed = out.Subscribed || l.IsOpen()
			out.History = append(out.History, consentView(l, names))
		}
		return nil
	})
	return out, err
}

func consentView(l ConsentLine, names map[shared.UserID]string) ConsentView {
	v := ConsentView{
		Source: l.Source(), GivenAt: l.GivenAt(), GivenBy: actorOf(l.GivenBy(), names), Lead: l.Lead(),
		ClosedAt: l.ClosedAt(), CloseSource: l.CloseSource(), ClosedBy: actorOf(l.ClosedBy(), names),
	}
	if l.OrderNumber > 0 {
		v.Order = &OrderRef{ID: l.Order(), Number: l.OrderNumber}
	}
	return v
}

// asksKey is the cached Asks, under the store page's cached page, so
// dropping the page drops it too.
func asksKey(tenant shared.TenantID) (appshared.Key, error) {
	return appshared.TenantKey(tenant, "portal", "page", "asks-whatsapp-news")
}

// Asks reports, in a store page scope, whether Finalizar shows the box
// "Quero receber novidades da loja pelo WhatsApp": campaigns are served and
// the store's account is connected or needs_reconnect. The caller checks
// the page is published. Cached for AsksTTL; a failing cache falls back to
// Postgres.
func (s *Service) Asks(ctx context.Context) (bool, error) {
	caller, err := authz.RequireStore(ctx)
	if err != nil || s.d.WhatsApp == nil {
		return false, err
	}
	key, err := asksKey(caller.Tenant)
	if err != nil {
		return false, err
	}
	var cached bool
	if hit, err := s.d.Cache.Get(ctx, key, &cached); err == nil && hit {
		return cached, nil
	}
	asks, err := s.AsksNow(ctx)
	if err != nil {
		return false, err
	}
	_ = s.d.Cache.Set(ctx, key, asks, AsksTTL) // a cache that fails only costs a read
	return asks, nil
}

// AsksNow is Asks read from Postgres, never the cache: placing an order
// decides on what is true now. A store whose plan does not include
// Campanhas asks nothing, so no aceite opens at Finalizar (ADR 0049 section
// 9).
func (s *Service) AsksNow(ctx context.Context) (bool, error) {
	if _, err := authz.RequireStore(ctx); err != nil || s.d.WhatsApp == nil || s.d.Asking == nil {
		return false, err
	}
	var asks bool
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		in, err := s.d.StorePlan.StoreIncludes(ctx, billing.FeatureCampaigns)
		if err != nil || !in {
			return err
		}
		asks, err = s.d.Asking.StoreAsks(ctx)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("read whether the store asks for news: %w", err)
	}
	return asks, nil
}

// OpenFromOrder opens the finalizar aceite of a new store page order whose
// box was checked, in the caller's transaction and store page scope, while
// the store asks now; nothing when it does not, or an aceite is already open
// for the number (ADR 0043, phase 5).
func (s *Service) OpenFromOrder(ctx context.Context, in OrderConsent) error {
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return err
	}
	asks, err := s.AsksNow(ctx)
	if err != nil || !asks {
		return err
	}
	c, err := campaigns.NewConsent(campaigns.ConsentSpec{
		TenantID: caller.Tenant, ID: s.d.IDs.NewID(), Phone: in.Phone, Source: campaigns.ConsentFinalizar,
		GivenAt: in.At, Order: in.Order,
	})
	if err != nil {
		return err
	}
	return s.insertOnce(ctx, c, in.Number)
}

// insertOnce inserts c in its own savepoint: an aceite already open for the
// number is no error, and leaves the caller's transaction usable.
func (s *Service) insertOnce(ctx context.Context, c *campaigns.Consent, orderNumber int) error {
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.d.Consents.Insert(ctx, c, orderNumber) })
	if errors.Is(err, ErrConsentOpen) {
		return nil
	}
	return err
}

// OpenFromLeadForm opens the lead_form aceite of a form whose opt-in was
// yes, at the form's time, in the caller's transaction and staff or system
// scope; nothing when one is already open. It runs whether or not campaigns
// are served: the person said yes on the form.
func (s *Service) OpenFromLeadForm(ctx context.Context, phone string, lead shared.ID, at time.Time) error {
	tenant := appshared.ScopeFrom(ctx).TenantID
	if tenant.IsZero() {
		return shared.ErrForbidden
	}
	if _, found, err := s.d.Consents.Open(ctx, campaigns.PhoneVariants(phone)); err != nil || found {
		return err
	}
	c, err := campaigns.NewConsent(campaigns.ConsentSpec{
		TenantID: tenant, ID: s.d.IDs.NewID(), Phone: phone, Source: campaigns.ConsentLeadForm, GivenAt: at, Lead: lead,
	})
	if err != nil {
		return err
	}
	return s.insertOnce(ctx, c, 0)
}

// CloseErased closes the open aceite of an erased Interessado's number as
// erased, by the member for "Apagar dados" (zero for the 12-month job), in
// the caller's transaction: the approved notice promises the contact is gone.
//
// The 12-month job (by zero) closes only an aceite the Interessado's own
// form gave: the same person may have said yes since as a customer, at
// Finalizar or to staff, and that aceite is not the lead's to erase.
func (s *Service) CloseErased(ctx context.Context, phone string, by shared.UserID, at time.Time) error {
	open, found, err := s.d.Consents.Open(ctx, campaigns.PhoneVariants(phone))
	if err != nil || !found || (by.IsZero() && open.Source() != campaigns.ConsentLeadForm) {
		return err
	}
	if at.Before(open.GivenAt()) {
		at = open.GivenAt()
	}
	if err := open.Close(campaigns.CloseErased, by, at); err != nil {
		return err
	}
	return s.d.Consents.Close(ctx, open)
}
