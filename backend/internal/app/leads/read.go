package leads

import (
	"context"
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// minSearchDigits is the fewest digits a search matches the WhatsApp with.
const minSearchDigits = 4

// List reads "Interessados" (order:read), latest activity first; leads whose
// data were erased are never listed. It returns a ValidationError on
// "status" for an unknown status.
func (s *Service) List(ctx context.Context, q ListQuery, page shared.PageRequest) (shared.Page[Summary], error) {
	if _, err := s.require(ctx, identity.PermOrderRead); err != nil {
		return shared.Page[Summary]{}, err
	}
	f, err := filterOf(q)
	if err != nil {
		return shared.Page[Summary]{}, err
	}
	var out shared.Page[Summary]
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		found, err := s.d.Leads.List(ctx, f, page)
		if err != nil {
			return fmt.Errorf("list the leads: %w", err)
		}
		v, err := s.newViewer(ctx, found.Items, nil)
		if err != nil {
			return err
		}
		out = shared.Page[Summary]{Items: make([]Summary, 0, len(found.Items)), NextCursor: found.NextCursor}
		for _, l := range found.Items {
			sum, err := v.summary(l)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, sum)
		}
		return nil
	})
	return out, err
}

// filterOf turns the screen's query into the repository's filter: the
// search matches the name, and the WhatsApp too when it has 4 digits.
func filterOf(q ListQuery) (ListFilter, error) {
	f := ListFilter{Ad: q.Ad}
	if q.Status != "" {
		st, err := leads.ParseStatus(string(q.Status))
		if err != nil {
			return ListFilter{}, invalid("status", "Escolha um status da lista.")
		}
		f.Status = st
	}
	f.Name = strings.TrimSpace(q.Search)
	if d := shared.Digits(q.Search); len(d) >= minSearchDigits {
		f.Digits = d
	}
	return f, nil
}

// Get reads one lead with its newest entries and the customer with the same
// WhatsApp (order:read). An erased lead answers without the person's data.
// It returns ErrLeadNotFound.
func (s *Service) Get(ctx context.Context, id shared.ID) (View, error) {
	if _, err := s.require(ctx, identity.PermOrderRead); err != nil {
		return View{}, err
	}
	var out View
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		l, err := s.d.Leads.ByID(ctx, id)
		if err != nil {
			return err
		}
		out, err = s.viewOf(ctx, l)
		return err
	})
	return out, err
}

// viewOf builds the page of a stored lead inside the caller's transaction.
func (s *Service) viewOf(ctx context.Context, l *leads.Lead) (View, error) {
	entries, err := s.d.Leads.Entries(ctx, l.ID(), MaxEntries+1)
	if err != nil {
		return View{}, fmt.Errorf("read the lead's history: %w", err)
	}
	var customer *Ref
	if !l.Anonymized() {
		c, found, err := s.d.Customers.ByPhone(ctx, l.Phone())
		if err != nil {
			return View{}, fmt.Errorf("find the customer with the lead's WhatsApp: %w", err)
		}
		if found {
			customer = &c
		}
	}
	v, err := s.newViewer(ctx, []*leads.Lead{l}, entries)
	if err != nil {
		return View{}, err
	}
	return v.view(l, entries, customer)
}

// Today counts the leads in "Novo" for Hoje (order:write, like the other
// Hoje entries a Visualizador cannot act on). A plan without Interessados
// answers no entry, as with META_ENABLED off, so Hoje can always ask (ADR
// 0049 section 9).
func (s *Service) Today(ctx context.Context) (TodayView, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return TodayView{}, err
	}
	var n int
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		in, err := s.inPlan(ctx, by.TenantID())
		if err != nil || !in {
			return err
		}
		n, err = s.d.Leads.CountNew(ctx)
		return err
	})
	return TodayView{NewCount: n}, err
}
