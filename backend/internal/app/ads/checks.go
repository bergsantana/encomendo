package ads

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// sendFacts is what a send of an ad needs besides the ad: the store's facts
// and the key of the photo to upload.
type sendFacts struct {
	store    StoreFacts
	photoKey string
	// privacyURL is the privacy link a lead form ad's form carries.
	privacyURL string
}

// checkSend checks what createAd and submitAd check besides the form: the
// target is an item or kit of the store and not archived, and for a traffic
// ad it is on the store page; the photo is the target's own or the store
// page's cover; a lead form ad's form has a privacy link (formPrivacyURL).
// It returns a ValidationError on "target", "photo" or "leadForm",
// ErrStoreNotPublished for a traffic ad while the page is off the air, and
// the facts a send needs.
func (s *Service) checkSend(ctx context.Context, kind ads.Kind, t ads.Target, p ads.Photo) (sendFacts, error) {
	store, err := s.d.Store.Facts(ctx)
	if err != nil {
		return sendFacts{}, fmt.Errorf("read the store page: %w", err)
	}
	facts, err := s.targetFacts(ctx, t)
	if err != nil {
		return sendFacts{}, err
	}
	targetErr := checkTarget(kind, t, facts)
	key, photoErr := photoKey(p, facts, store)
	var privacy string
	var privacyErr error
	if kind == ads.KindLeadForm {
		privacy, privacyErr = s.formPrivacyURL(ctx, store)
	}
	if err := shared.MergeValidation(targetErr, photoErr, privacyErr); err != nil {
		return sendFacts{}, err
	}
	if kind == ads.KindTraffic && !store.Published {
		return sendFacts{}, ErrStoreNotPublished
	}
	return sendFacts{store: store, photoKey: key, privacyURL: privacy}, nil
}

// targetFacts reads an item or kit target, nil for "Monte o seu", the page
// or a target the store has no row for.
func (s *Service) targetFacts(ctx context.Context, t ads.Target) (*TargetFacts, error) {
	if t.Kind != ads.TargetItem && t.Kind != ads.TargetKit {
		return nil, nil
	}
	found, err := s.d.Catalog.Targets(ctx, []ads.Target{t})
	if err != nil {
		return nil, fmt.Errorf("read the ad's target: %w", err)
	}
	f, ok := found[t.ID]
	if !ok {
		return nil, nil
	}
	return &f, nil
}

// checkTarget words a target that cannot be advertised.
func checkTarget(kind ads.Kind, t ads.Target, f *TargetFacts) error {
	noun := map[ads.TargetKind]string{ads.TargetItem: "Este item", ads.TargetKit: "Este kit"}[t.Kind]
	switch {
	case noun == "":
		return nil
	case f == nil || f.Archived:
		return invalid("target", noun+" não está mais no catálogo.")
	case kind == ads.KindTraffic && !f.Published:
		return invalid("target", noun+" não aparece na página da loja. Publique-o antes de anunciar.")
	}
	return nil
}

// photoKey returns the storage key of the ad's photo: one of the target's
// own, or the store page's cover.
func photoKey(p ads.Photo, f *TargetFacts, store StoreFacts) (string, error) {
	if p.Source == ads.PhotoStoreCover {
		if store.Cover == nil {
			return "", invalid("photo", "A loja ainda não tem foto de capa. Adicione em Página da loja.")
		}
		return store.Cover.Key, nil
	}
	if f == nil {
		// The target itself is refused; the photo has nothing to belong to.
		return "", nil
	}
	i := slices.IndexFunc(f.Photos, func(ph PhotoFile) bool { return ph.ID == p.ID })
	if i < 0 {
		return "", invalid("photo", "Esta foto não é do item escolhido.")
	}
	return f.Photos[i].Key, nil
}

// linkURL is where a traffic ad leads: the store page's item (in "Monte o
// seu"), kit, "Monte o seu" or home, with the utm_* that name the ad, so
// the store's own orders can be counted per ad (phase 4). Meta adds fbclid.
func linkURL(template, slug string, a *ads.Ad) string {
	origin := strings.Replace(template, "{slug}", slug, 1)
	path, q := "/", url.Values{}
	switch t := a.Target(); t.Kind {
	case ads.TargetItem:
		path = "/monte"
		q.Set("item", t.ID.String())
	case ads.TargetKit:
		path = "/kits/" + t.ID.String()
	case ads.TargetBuild:
		path = "/monte"
	}
	q.Set("utm_source", "meta")
	q.Set("utm_medium", "paid")
	q.Set("utm_campaign", a.ID().String())
	return strings.TrimRight(origin, "/") + path + "?" + q.Encode()
}
