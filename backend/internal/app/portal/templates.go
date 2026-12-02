package portal

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// Templates lists the niche templates in their order (portal:write). A
// template whose suggested status list no longer exists is listed without
// the suggestion: the template still works.
func (s *Service) Templates(ctx context.Context) ([]TemplateView, error) {
	if _, err := writer(ctx); err != nil {
		return nil, err
	}
	var out []TemplateView
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		list, err := s.repo.Templates(ctx)
		if err != nil {
			return fmt.Errorf("list templates: %w", err)
		}
		out = make([]TemplateView, 0, len(list))
		for _, t := range list {
			v, err := s.templateView(ctx, t)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

func (s *Service) templateView(ctx context.Context, t portal.Template) (TemplateView, error) {
	suggested, err := s.suggestion(ctx, t)
	if err != nil {
		return TemplateView{}, err
	}
	return TemplateView{
		Key: t.Key, Name: t.Name, Words: t.Words, Categories: append([]string{}, t.Categories...),
		Field: t.Field, SuggestedWorkflow: suggested, Presentations: presentationViews(t.Key),
	}, nil
}

// presentationViews lists the styles of template key, without Padrão.
func presentationViews(key portal.TemplateKey) []PresentationView {
	styles := portal.PresentationsOf(key)
	out := make([]PresentationView, 0, len(styles))
	for _, p := range styles {
		out = append(out, PresentationView{Key: p.Key, Name: p.Name})
	}
	return out
}

// suggestion looks up the preset a template suggests; nil for none. A preset
// that was retired (shared.ErrNotFound) is no suggestion, and any other
// failure is the error.
func (s *Service) suggestion(ctx context.Context, t portal.Template) (*WorkflowRefView, error) {
	if t.SuggestedWorkflow == "" {
		return nil, nil
	}
	w, err := s.workflows.Preset(ctx, t.SuggestedWorkflow)
	if errors.Is(err, shared.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read preset %s: %w", t.SuggestedWorkflow, err)
	}
	return workflowView(w), nil
}

func workflowView(w workflow.Workflow) *WorkflowRefView {
	statuses := w.Statuses()
	v := &WorkflowRefView{ID: w.ID(), Version: w.Version(), Name: w.Name(), Statuses: make([]StatusView, 0, len(statuses))}
	for _, st := range statuses {
		v.Statuses = append(v.Statuses, StatusView{Key: st.Key, Label: st.Label, ClientLabel: st.ClientLabel, Phase: st.Phase})
	}
	return v
}

// UseTemplate is "Usar este modelo" (portal:write): it sets the store's
// words at once, and only adds to the catalog.
//
// Product rule: the template never changes what the store already has. Its
// categories and its "Serve em" field are added only where missing, matching
// by name ignoring case, and nothing is renamed or removed (ADR 0033). The
// filter becomes that field only when the page had none. The status list is
// only suggested: SuggestedWorkflow is set when the template's preset is not
// the one new orders already take.
//
// A change of niche that the style does not fit resets the page to Padrão in
// the same version bump, and the answer says so (PresentationReset); the hero
// is kept (ADR 0036).
//
// It also stores the template key as the store's niche, through tenancy
// (owner or admin). It returns portal.ErrTemplateNotFound and
// shared.ErrVersionConflict. A failure in any step undoes the others: the
// catalog's, tenancy's and the settings' writes share one transaction.
func (s *Service) UseTemplate(ctx context.Context, in UseTemplateInput) (TemplateApplied, error) {
	var suggested *WorkflowRefView
	var current WorkflowRef
	var reset bool
	view, err := s.change(ctx, in.Version, func(ctx context.Context, sf *portal.Storefront) error {
		t, err := s.repo.Template(ctx, in.Key)
		if err != nil {
			return fmt.Errorf("read template %s: %w", in.Key, err)
		}
		before, _ := sf.Presentation()
		if err := sf.UseTemplate(t); err != nil {
			return err
		}
		after, _ := sf.Presentation()
		reset = before != "" && after == ""
		if err := s.tenancy.SetNiche(ctx, t.Key); err != nil {
			return fmt.Errorf("set niche: %w", err)
		}
		if err := s.seedCatalog(ctx, sf, t); err != nil {
			return err
		}
		suggested, current, err = s.suggestIfDifferent(ctx, t)
		return err
	})
	if err != nil {
		return TemplateApplied{}, err
	}
	s.invalidateCatalog(ctx)
	return TemplateApplied{Storefront: view, SuggestedWorkflow: suggested, CurrentWorkflow: current, PresentationReset: reset}, nil
}

// seedCatalog adds the template's missing categories and field, and makes
// the field the filter when the page has none.
func (s *Service) seedCatalog(ctx context.Context, sf *portal.Storefront, t portal.Template) error {
	if err := s.catalog.EnsureCategories(ctx, t.Categories); err != nil {
		return fmt.Errorf("add the template's categories: %w", err)
	}
	if t.Field == nil {
		return nil
	}
	field, err := s.catalog.EnsureField(ctx, t.Field.Name, t.Field.Values)
	if err != nil {
		return fmt.Errorf("add the template's field: %w", err)
	}
	if _, has := sf.Filter(); has {
		return nil
	}
	return sf.SetSections(sf.Sections(), field)
}

// suggestIfDifferent returns the template's suggested status list when it is
// not the one the store's new orders take, and the store's own.
func (s *Service) suggestIfDifferent(ctx context.Context, t portal.Template) (*WorkflowRefView, WorkflowRef, error) {
	facts, err := s.tenancy.StoreFacts(ctx)
	if err != nil {
		return nil, WorkflowRef{}, fmt.Errorf("read store: %w", err)
	}
	cur := WorkflowRef{ID: facts.Workflow.ID, Version: facts.Workflow.Version, Name: facts.Workflow.Name}
	sug, err := s.suggestion(ctx, t)
	if err != nil || sug == nil || sug.ID == cur.ID {
		return nil, cur, err
	}
	return sug, cur, nil
}

// invalidateCatalog drops the store's cached store page catalog once the
// template's seeding has committed. The catalog dropped it itself, but inside
// this transaction, before the commit: a store page read in between would
// have cached the old categories and fields again (backend/CLAUDE.md, Redis).
func (s *Service) invalidateCatalog(ctx context.Context) {
	p, ok := authz.PrincipalFrom(ctx)
	if !ok {
		return
	}
	key, err := appshared.TenantKey(p.TenantID(), "catalog")
	if err != nil {
		return // the tenant comes from a verified principal; a bad key is unreachable
	}
	// A cache that is down must not fail a write that committed; the entry
	// expires in 5 minutes anyway.
	_ = s.cache.DeleteByPrefix(ctx, key)
}
