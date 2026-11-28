package portal

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func TestNewStorefront_Defaults(t *testing.T) {
	t.Parallel()

	s := NewStorefront(tenantID)
	if s.Tenant() != tenantID || s.Template() != GenericKey || s.Colour() != Grafite || s.Version() != 1 {
		t.Errorf("got %v %q %q v%d", s.Tenant(), s.Template(), s.Colour(), s.Version())
	}
	if want := (Sections{Kits: true, Build: true, Tracking: true}); s.Sections() != want {
		t.Errorf("sections = %+v, want %+v", s.Sections(), want)
	}
	if s.Published() || !s.Pix().Zero() {
		t.Error("a new storefront is unpublished with no PIX key")
	}
	if _, ok := s.PublishedAt(); ok {
		t.Error("PublishedAt reports a time while unpublished")
	}
	if _, ok := s.Filter(); ok {
		t.Error("a new storefront has a filter")
	}
	for _, slot := range []PhotoSlot{SlotLogo, SlotCover, "other"} {
		if _, ok := s.PhotoKey(slot); ok {
			t.Errorf("a new storefront has a %s", slot)
		}
	}
}

func TestStorefront_PublishNeedsSomethingPublished(t *testing.T) {
	t.Parallel()

	t.Run("nothing published is refused", func(t *testing.T) {
		t.Parallel()

		s := NewStorefront(tenantID)
		err := s.Publish(now, false)
		if !errors.Is(err, ErrNothingPublished) || !errors.Is(err, shared.ErrConflict) {
			t.Fatalf("err = %v, want ErrNothingPublished (a conflict)", err)
		}
		if s.Published() {
			t.Error("published despite the error")
		}
	})
	t.Run("something published opens the page", func(t *testing.T) {
		t.Parallel()

		s := NewStorefront(tenantID)
		if err := s.Publish(now, true); err != nil {
			t.Fatalf("Publish: %v", err)
		}
		if at, ok := s.PublishedAt(); !s.Published() || !ok || !at.Equal(now) {
			t.Errorf("published = %v at %v, %v", s.Published(), at, ok)
		}
	})
	t.Run("publishing again keeps the first time", func(t *testing.T) {
		t.Parallel()

		s := NewStorefront(tenantID)
		_ = s.Publish(now, true)
		if err := s.Publish(now.Add(time.Hour), true); err != nil {
			t.Fatal(err)
		}
		if at, _ := s.PublishedAt(); !at.Equal(now) {
			t.Errorf("published at %v, want %v", at, now)
		}
	})
	t.Run("unpublish takes it offline and it can open again", func(t *testing.T) {
		t.Parallel()

		s := NewStorefront(tenantID)
		_ = s.Publish(now, true)
		s.Unpublish()
		if s.Published() {
			t.Fatal("still published")
		}
		if err := s.Publish(now, false); !errors.Is(err, ErrNothingPublished) {
			t.Errorf("err = %v, want ErrNothingPublished", err)
		}
	})
}

func TestStorefront_Setters(t *testing.T) {
	t.Parallel()

	s := NewStorefront(tenantID)
	if err := s.UseTemplate(Template{Key: "motos"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLook(Vinho); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPix(PixKey{PixCPF, "52998224725", "Maria"}); err != nil {
		t.Fatal(err)
	}
	if s.Template() != "motos" || s.Colour() != Vinho || s.Pix().Value != "52998224725" {
		t.Errorf("template %q colour %q pix %+v", s.Template(), s.Colour(), s.Pix())
	}
	// A value no parser gives is refused, so the row never fails its next read.
	if err := s.UseTemplate(Template{}); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("UseTemplate(no key) = %v", err)
	}
	if err := s.SetLook("x"); err == nil {
		t.Error("SetLook(x) took a colour outside the palette")
	}
	if err := s.SetPix(PixKey{PixCPF, "529.982.247-25", ""}); !errors.Is(err, ErrInvalidStorefront) {
		t.Errorf("SetPix(not normalized) = %v", err)
	}
	if s.Template() != "motos" || s.Colour() != Vinho || s.Pix().Receiver != "Maria" {
		t.Error("a refused setter changed the storefront")
	}
	if err := s.SetPix(PixKey{}); err != nil || !s.Pix().Zero() {
		t.Errorf("the zero key did not remove the PIX key: %v", err)
	}
}

func TestStorefront_Sections(t *testing.T) {
	t.Parallel()

	s := NewStorefront(tenantID)
	if err := s.SetSections(Sections{Kits: true}, attributeID(3)); err != nil {
		t.Fatal(err)
	}
	if id, ok := s.Filter(); !ok || id != attributeID(3) || s.Sections() != (Sections{Kits: true}) {
		t.Errorf("filter %v %v, sections %+v", id, ok, s.Sections())
	}
	err := s.SetSections(Sections{Tracking: true}, shared.AttributeID{})
	wantField(t, err, "sections", "Deixe Kits prontos ou Monte o seu ligado.")
	if id, ok := s.Filter(); !ok || id != attributeID(3) || s.Sections() != (Sections{Kits: true}) {
		t.Error("a refused change moved something")
	}
	if err := s.SetSections(Sections{Build: true}, shared.AttributeID{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Filter(); ok {
		t.Error("a zero filter did not clear the filter")
	}
}

func TestStorefront_Info(t *testing.T) {
	t.Parallel()

	s := NewStorefront(tenantID)
	if err := s.SetInfo(Info{Description: " Peças ", Extra: []InfoField{{Title: "Frete", Text: "Grátis"}}}); err != nil {
		t.Fatal(err)
	}
	got := s.Info()
	if got.Description != "Peças" || len(got.Extra) != 1 {
		t.Fatalf("info = %+v", got)
	}
	got.Extra[0].Title = "Mudou"
	if s.Info().Extra[0].Title != "Frete" {
		t.Error("Info returned the aggregate's own slice")
	}
	err := s.SetInfo(Info{Hours: strings.Repeat("a", 121)})
	if err == nil {
		t.Fatal("no error for a bad info")
	}
	if s.Info().Description != "Peças" {
		t.Error("a refused SetInfo changed the info")
	}
}

func TestStorefront_Photos(t *testing.T) {
	t.Parallel()

	s := NewStorefront(tenantID)
	logo := PortalPhotoKey(tenantID, SlotLogo, photoID(1))
	cover := PortalPhotoKey(tenantID, SlotCover, photoID(2))
	if err := s.SetPhoto(SlotLogo, logo); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPhoto(SlotCover, cover); err != nil {
		t.Fatal(err)
	}
	if k, ok := s.PhotoKey(SlotLogo); !ok || k != logo {
		t.Errorf("logo = %q, %v", k, ok)
	}
	if k, ok := s.PhotoKey(SlotCover); !ok || k != cover {
		t.Errorf("cover = %q, %v", k, ok)
	}
	for _, bad := range []struct {
		slot PhotoSlot
		key  string
	}{
		{SlotLogo, cover},
		{SlotLogo, PortalPhotoKey(shared.TenantID(newID(9)), SlotLogo, photoID(1))},
		{"banner", logo},
		{SlotLogo, ""},
	} {
		if err := s.SetPhoto(bad.slot, bad.key); !errors.Is(err, ErrInvalidPhotoKey) {
			t.Errorf("SetPhoto(%q, %q) err = %v", bad.slot, bad.key, err)
		}
	}
	if k, _ := s.PhotoKey(SlotLogo); k != logo {
		t.Error("a refused SetPhoto changed the logo")
	}
	s.RemovePhoto(SlotLogo)
	s.RemovePhoto("banner")
	if _, ok := s.PhotoKey(SlotLogo); ok {
		t.Error("RemovePhoto left the logo")
	}
	if _, ok := s.PhotoKey(SlotCover); !ok {
		t.Error("RemovePhoto removed the cover")
	}
	s.RemovePhoto(SlotCover)
	if _, ok := s.PhotoKey(SlotCover); ok {
		t.Error("RemovePhoto left the cover")
	}
}

func TestStorefront_CheckVersion(t *testing.T) {
	t.Parallel()

	s := NewStorefront(tenantID)
	if err := s.CheckVersion(1); err != nil {
		t.Errorf("CheckVersion(1) = %v", err)
	}
	if err := s.CheckVersion(2); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("CheckVersion(2) = %v, want a version conflict", err)
	}
}

func validRecord() StorefrontRecord {
	return StorefrontRecord{
		Tenant: tenantID, Template: "motos", Colour: Azul,
		LogoKey:  PortalPhotoKey(tenantID, SlotLogo, photoID(1)),
		CoverKey: PortalPhotoKey(tenantID, SlotCover, photoID(2)),
		Sections: Sections{Kits: true, Tracking: true}, Filter: attributeID(3),
		Info:        Info{Description: "Peças", Extra: []InfoField{{Title: "Frete", Text: "a\nb"}}},
		Pix:         PixKey{PixCPF, "52998224725", "Maria"},
		PublishedAt: now, Version: 4,
	}
}

func TestRestoreStorefront(t *testing.T) {
	t.Parallel()

	s, err := RestoreStorefront(validRecord())
	if err != nil {
		t.Fatalf("RestoreStorefront: %v", err)
	}
	if s.Version() != 4 || !s.Published() || s.Colour() != Azul || s.Template() != "motos" || s.Pix().Receiver != "Maria" {
		t.Errorf("restored %+v", s)
	}
	if _, ok := s.Filter(); !ok {
		t.Error("filter lost")
	}

	empty := StorefrontRecord{Tenant: tenantID, Template: GenericKey, Colour: Grafite, Sections: Sections{Kits: true}, Version: 1}
	if _, err := RestoreStorefront(empty); err != nil {
		t.Errorf("a bare record: %v", err)
	}
}

func TestRestoreStorefront_RefusesBadRows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(*StorefrontRecord)
	}{
		{"no tenant", func(r *StorefrontRecord) { r.Tenant = shared.TenantID{} }},
		{"version 0", func(r *StorefrontRecord) { r.Version = 0 }},
		{"bad template", func(r *StorefrontRecord) { r.Template = "Motos" }},
		{"bad colour", func(r *StorefrontRecord) { r.Colour = "rosa" }},
		{"no sale section", func(r *StorefrontRecord) { r.Sections = Sections{Tracking: true} }},
		{"logo of another store", func(r *StorefrontRecord) {
			r.LogoKey = PortalPhotoKey(shared.TenantID(newID(9)), SlotLogo, photoID(1))
		}},
		{"cover in the logo folder", func(r *StorefrontRecord) { r.CoverKey = r.LogoKey }},
		{"untrimmed description", func(r *StorefrontRecord) { r.Info.Description = " x" }},
		{"description too long", func(r *StorefrontRecord) { r.Info.Description = strings.Repeat("a", 161) }},
		{"untrimmed hours", func(r *StorefrontRecord) { r.Info.Hours = "x " }},
		{"untrimmed address", func(r *StorefrontRecord) { r.Info.PickupAddress = " x" }},
		{"untrimmed extra", func(r *StorefrontRecord) { r.Info.Extra[0].Title = " Frete" }},
		{"unnormalized pix", func(r *StorefrontRecord) { r.Pix.Value = "529.982.247-25" }},
		{"receiver without a key", func(r *StorefrontRecord) { r.Pix = PixKey{Receiver: "Maria"} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := validRecord()
			r.Info.Extra = append([]InfoField(nil), r.Info.Extra...)
			tt.change(&r)
			_, err := RestoreStorefront(r)
			if !errors.Is(err, ErrInvalidStorefront) {
				t.Fatalf("err = %v, want ErrInvalidStorefront", err)
			}
			if errors.Is(err, shared.ErrInvalid) {
				t.Error("a bad stored row must not look like bad input (400)")
			}
		})
	}
}

func TestNotFoundErrors(t *testing.T) {
	t.Parallel()

	for _, err := range []error{ErrTemplateNotFound, ErrStorefrontNotFound} {
		if !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("%v does not match ErrNotFound", err)
		}
	}
}
