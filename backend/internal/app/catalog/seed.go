package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The three methods below back the portal's "Usar este modelo" (app/portal,
// through adapter/inproc, in the caller's staff scope): a template seeds the
// store's catalog with its categories and its "Serve em" field, and a store
// publishes its page only when something is on it (ADR 0033).

// HasPublished reports whether the store has a published item or kit that is
// not archived: what "Publicar" needs (portal.ErrNothingPublished
// otherwise). It needs catalog:read.
func (s *Service) HasPublished(ctx context.Context) (bool, error) {
	by, err := reader(ctx)
	if err != nil {
		return false, err
	}
	var found bool
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		items, err := s.items.Published(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("list published items: %w", err)
		}
		if found = len(items) > 0; found {
			return nil
		}
		kits, err := s.kits.Published(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("list published kits: %w", err)
		}
		found = len(kits) > 0
		return nil
	})
	return found, err
}

// EnsureCategories adds the categories in names that the store does not have
// yet, at the end of its list, in order. A name matches an existing category
// ignoring case and surrounding spaces, and an existing category is never
// renamed or moved (ADR 0033). A name given twice is added once. It needs
// catalog:write and returns the ValidationError of a bad name; nothing is
// added then.
func (s *Service) EnsureCategories(ctx context.Context, names []string) error {
	by, err := writer(ctx, false)
	if err != nil {
		return err
	}
	var added bool
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		list, err := s.categories.List(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("list categories: %w", err)
		}
		have := make(map[string]bool, len(list))
		position := 0
		for _, c := range list {
			have[foldName(c.Name())] = true
			position = max(position, c.Position()+1)
		}
		for _, name := range names {
			if have[foldName(name)] {
				continue
			}
			c, err := catalog.NewCategory(by.TenantID(), shared.CategoryID(s.ids.NewID()), name, position)
			if err != nil {
				return err
			}
			if err := s.categories.Insert(ctx, c); err != nil {
				return fmt.Errorf("insert category: %w", err)
			}
			have[foldName(name)] = true
			position++
			added = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	if added {
		s.invalidate(ctx, by.TenantID())
	}
	return nil
}

// EnsureField returns the id of the store's item field called name. When the
// store has none (matching ignoring case and surrounding spaces) it adds the
// field at the end with values in order; when it has one, it is returned as
// it is: its name and its values are never touched, not even to add the
// template's missing values (ADR 0033). It needs catalog:write and returns
// the ValidationError of a bad name or value; nothing is added then.
func (s *Service) EnsureField(ctx context.Context, name string, values []string) (shared.AttributeID, error) {
	by, err := writer(ctx, false)
	if err != nil {
		return shared.AttributeID{}, err
	}
	var id shared.AttributeID
	var added bool
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		list, err := s.attributes.List(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("list attributes: %w", err)
		}
		position := 0
		for _, p := range list {
			if foldName(p.Attribute.Name()) == foldName(name) {
				id = p.Attribute.ID()
				return nil
			}
			position = max(position, p.Position+1)
		}
		in := catalog.AttributeInput{Name: name, Values: make([]catalog.ValueInput, 0, len(values))}
		for _, v := range values {
			in.Values = append(in.Values, catalog.ValueInput{ID: shared.AttributeValueID(s.ids.NewID()), Label: v})
		}
		a, err := catalog.NewAttribute(by.TenantID(), shared.AttributeID(s.ids.NewID()), in)
		if err != nil {
			return err
		}
		if err := s.attributes.Insert(ctx, a, position); err != nil {
			return fmt.Errorf("insert attribute: %w", err)
		}
		id, added = a.ID(), true
		return nil
	})
	if err != nil {
		return shared.AttributeID{}, err
	}
	if added {
		s.invalidate(ctx, by.TenantID())
	}
	return id, nil
}

// foldName is the key names match by: lower case, trimmed.
func foldName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }
