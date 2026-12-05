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

// TemplateCases are the contract of appcampaigns.TemplateStore.
var TemplateCases = []suiteCase{
	{"a template round-trips, lists newest first and leaves the deleted out", templateRoundTrip},
	{"Meta's id finds the template, once per store", templateMetaID},
	{"InUse names the drafts and sending campaigns", templateInUse},
	{"another store sees no template", templateIsolation},
}

func (h Harness) templateByID(ctx context.Context, id shared.ID) (*campaigns.Template, error) {
	return h.Templates.ByID(ctx, id)
}

func templateRoundTrip(t *testing.T, h Harness) {
	s := h.NewStore(t)
	waba := h.NewMetaID()
	first := h.template(t, s, "Natal", waba)
	second := h.template(t, s, "Promoção de Páscoa", waba)
	var got *campaigns.Template
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		got, err = h.templateByID(ctx, first.ID())
		return err
	})
	b := got.Button()
	if got.Name() != "Natal" || got.Body() != first.Body() || got.MetaName() != first.MetaName() || got.WABAID() != waba ||
		got.Status() != campaigns.TemplatePending || got.CreatedBy() != s.User || b == nil || b.URL != "https://loja.example/" ||
		b.Label != "Ver na loja" || !got.CreatedAt().Equal(first.CreatedAt()) {
		t.Fatalf("ByID = %+v", got.Record())
	}
	if err := got.LinkMeta(h.NewMetaID()); err != nil {
		t.Fatal(err)
	}
	if err := got.ApplyStatus(campaigns.TemplateRejected, "Texto fora da política.", h.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got.Delete(h.Now().Add(2 * time.Hour))
	h.must(t, s.system(), func(ctx context.Context) error { return h.Templates.Update(ctx, got) })
	var list []*campaigns.Template
	var names map[shared.ID]*campaigns.Template
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		if list, err = h.Templates.List(ctx); err != nil {
			return err
		}
		names, err = h.Templates.Names(ctx, []shared.ID{first.ID(), second.ID(), h.NewID()})
		return err
	})
	if len(list) != 1 || list[0].ID() != second.ID() {
		t.Errorf("List = %d templates", len(list))
	}
	deleted := names[first.ID()]
	if len(names) != 2 || deleted == nil || deleted.DeletedAt().IsZero() || deleted.Status() != campaigns.TemplateRejected ||
		deleted.RejectionReason() != "Texto fora da política." || deleted.MetaID() != got.MetaID() {
		t.Errorf("Names = %v", names)
	}
}

func templateMetaID(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	metaID := h.NewMetaID()
	if err := tpl.LinkMeta(metaID); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Templates.Update(ctx, tpl) })
	h.must(t, s.system(), func(ctx context.Context) error {
		got, found, err := h.Templates.ByMetaID(ctx, metaID)
		if err != nil || !found || got.ID() != tpl.ID() {
			t.Errorf("ByMetaID = %v, %v, %v", got, found, err)
		}
		return nil
	})
	h.must(t, other.system(), func(ctx context.Context) error {
		if _, found, err := h.Templates.ByMetaID(ctx, metaID); found || err != nil {
			t.Errorf("another store's ByMetaID = %v, %v", found, err)
		}
		return nil
	})
	twin := h.template(t, s, "Outro", tpl.WABAID())
	if err := twin.LinkMeta(metaID); err != nil {
		t.Fatal(err)
	}
	if err := h.in(s.staff(), func(ctx context.Context) error { return h.Templates.Update(ctx, twin) }); !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a second template with the Meta id: %v", err)
	}
}

func templateInUse(t *testing.T, h Harness) {
	s := h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	d := h.draft(t, s, tpl.ID(), "Rascunho")
	sending := h.start(t, s, h.draft(t, s, tpl.ID(), "Enviando"), 3)
	h.draft(t, s, h.template(t, s, "Outro", tpl.WABAID()).ID(), "Outra")
	var refs []appcampaigns.Ref
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		refs, err = h.Templates.InUse(ctx, tpl.ID())
		return err
	})
	if len(refs) != 2 || !hasRef(refs, d.ID(), "Rascunho") || !hasRef(refs, sending.ID(), "Enviando") {
		t.Errorf("InUse = %+v", refs)
	}
	if err := sending.Complete(h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, sending) })
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		refs, err = h.Templates.InUse(ctx, tpl.ID())
		return err
	})
	if len(refs) != 1 || refs[0].ID != d.ID() {
		t.Errorf("InUse after the send = %+v", refs)
	}
}

func hasRef(refs []appcampaigns.Ref, id shared.ID, name string) bool {
	for _, r := range refs {
		if r.ID == id && r.Name == name {
			return true
		}
	}
	return false
}

func templateIsolation(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	h.must(t, other.staff(), func(ctx context.Context) error {
		if _, err := h.Templates.ByID(ctx, tpl.ID()); !errors.Is(err, appcampaigns.ErrTemplateNotFound) {
			t.Errorf("another store's ByID: %v", err)
		}
		if list, err := h.Templates.List(ctx); err != nil || len(list) != 0 {
			t.Errorf("another store's List = %d, %v", len(list), err)
		}
		return nil
	})
	if err := h.in(other.staff(), func(ctx context.Context) error { return h.Templates.Update(ctx, tpl) }); err == nil {
		t.Error("another store updated the template")
	}
	if err := h.in(s.page(), func(ctx context.Context) error { _, err := h.Templates.List(ctx); return err }); err == nil {
		t.Error("the store page listed the templates")
	}
}
