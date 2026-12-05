package campaigns

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// idempotencyTTL is how long an Idempotency-Key of "Novo modelo" or
// "Enviar campanha" replays its answer.
const idempotencyTTL = 24 * time.Hour

// Templates lists "Modelos de mensagem" (ads:read): the templates not
// deleted, newest first, with Meta's review as its webhook last said it.
// It works whatever the account's state.
func (s *Service) Templates(ctx context.Context) ([]TemplateView, error) {
	if _, err := s.require(ctx, identity.PermAdsRead); err != nil {
		return nil, err
	}
	var (
		list  []*campaigns.Template
		waba  string
		names map[shared.UserID]string
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if list, err = s.d.Templates.List(ctx); err != nil {
			return err
		}
		if waba, err = s.wabaNow(ctx); err != nil {
			return err
		}
		names, err = s.memberNames(ctx, creatorsOf(list))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list the templates: %w", err)
	}
	out := make([]TemplateView, 0, len(list))
	for _, t := range list {
		out = append(out, templateView(t, waba, names))
	}
	return out, nil
}

// wabaNow returns the store's WhatsApp account id now, "" with none.
func (s *Service) wabaNow(ctx context.Context) (string, error) {
	a, found, err := s.d.Accounts.Get(ctx)
	if err != nil || !found {
		return "", err
	}
	return a.WABAID(), nil
}

func creatorsOf(list []*campaigns.Template) []shared.UserID {
	ids := make([]shared.UserID, 0, len(list))
	for _, t := range list {
		ids = append(ids, t.CreatedBy())
	}
	return ids
}

// memberNames reads the names of ids, the zero ones left out.
func (s *Service) memberNames(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	var want []shared.UserID
	for _, id := range ids {
		if !id.IsZero() {
			want = append(want, id)
		}
	}
	if len(want) == 0 || s.d.Names == nil {
		return map[shared.UserID]string{}, nil
	}
	return s.d.Names.Members(ctx, want)
}

func actorOf(id shared.UserID, names map[shared.UserID]string) *Actor {
	name, ok := names[id]
	if id.IsZero() || !ok {
		return nil
	}
	return &Actor{ID: id, Name: name}
}

func templateView(t *campaigns.Template, waba string, names map[shared.UserID]string) TemplateView {
	return TemplateView{
		ID: t.ID(), Name: t.Name(), MetaName: t.MetaName(), Body: t.Body(), Footer: campaigns.Footer,
		Preview: t.Preview(campaigns.SampleName), UsesName: t.UsesName(), Button: t.Button(), Status: t.Status(),
		RejectionReason: t.RejectionReason(), OtherAccount: t.OtherAccount(waba), CreatedBy: actorOf(t.CreatedBy(), names),
		CreatedAt: t.CreatedAt(), UpdatedAt: t.UpdatedAt(),
	}
}

// CreateTemplate is "Novo modelo" (ads:manage), under an Idempotency-Key:
// it checks the template, keeps the key with the template's id, creates it
// at Meta in the store's account and keeps it, pending Meta's review. A
// replay answers the template as it is now; a retry after Meta did not
// answer first looks the template up at Meta by its name, so nothing is made
// twice. A creation Meta refuses keeps nothing (*ProviderRefusedError).
// A button needs the page published (ErrStoreNotPublished) and its item or
// kit on it.
func (s *Service) CreateTemplate(ctx context.Context, in NewTemplateInput) (TemplateView, error) {
	by, err := s.require(ctx, identity.PermAdsManage)
	if err != nil {
		return TemplateView{}, err
	}
	if in.Key.IsZero() {
		return TemplateView{}, ErrIdempotencyKeyRequired
	}
	id, stored, err := s.recallTemplate(ctx, in.Key)
	if err != nil || stored != nil {
		return s.viewTemplate(ctx, stored, err)
	}
	a, err := s.connectedAccount(ctx)
	if err != nil {
		return TemplateView{}, err
	}
	resumed := !id.IsZero()
	if !resumed {
		id = s.d.IDs.NewID()
	}
	t, err := s.newTemplate(ctx, by, a, in, id)
	if err != nil {
		return TemplateView{}, err
	}
	if !resumed {
		if err := s.remember(ctx, in.Key, id); err != nil {
			return TemplateView{}, err
		}
	}
	if err := s.createAtMeta(ctx, a, t, resumed); err != nil {
		return TemplateView{}, err
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.d.Templates.Insert(ctx, t) })
	return s.viewTemplate(ctx, t, err)
}

// recallTemplate returns the template id an Idempotency-Key already holds,
// and the template when it was kept.
func (s *Service) recallTemplate(ctx context.Context, key appshared.IdempotencyKey) (shared.ID, *campaigns.Template, error) {
	var (
		id shared.ID
		t  *campaigns.Template
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		resource, ok, err := s.d.Idempotency.Recall(ctx, key)
		if err != nil || !ok {
			return err
		}
		if id, err = shared.ParseID(resource); err != nil {
			return fmt.Errorf("the idempotency key names a bad template id: %w", err)
		}
		t, err = s.d.Templates.ByID(ctx, id)
		if errors.Is(err, ErrTemplateNotFound) {
			return nil
		}
		return err
	})
	return id, t, err
}

// remember keeps the key with id in its own transaction, before Meta is
// called, so a retry finds the template's name.
func (s *Service) remember(ctx context.Context, key appshared.IdempotencyKey, id shared.ID) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		return s.d.Idempotency.Remember(ctx, key, id.String(), idempotencyTTL)
	})
}

// viewTemplate answers t as a view, with its author's name.
func (s *Service) viewTemplate(ctx context.Context, t *campaigns.Template, err error) (TemplateView, error) {
	if err != nil {
		return TemplateView{}, err
	}
	var (
		waba  string
		names map[shared.UserID]string
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if waba, err = s.wabaNow(ctx); err != nil {
			return err
		}
		names, err = s.memberNames(ctx, []shared.UserID{t.CreatedBy()})
		return err
	})
	if err != nil {
		return TemplateView{}, err
	}
	return templateView(t, waba, names), nil
}

// connectedAccount returns the store's account while it can reach Meta:
// ErrNotConnected with none, an *AccountRefusal when Meta refused its token.
func (s *Service) connectedAccount(ctx context.Context) (*campaigns.Account, error) {
	a, found, err := s.account(ctx)
	switch {
	case err != nil:
		return nil, err
	case !found:
		return nil, ErrNotConnected
	case a.State() != campaigns.AccountConnected:
		return nil, &campaigns.AccountRefusal{Reconnect: true, Title: campaigns.MsgReconnect}
	}
	return a, nil
}

// newTemplate builds the template of in, with its button's fixed address.
func (s *Service) newTemplate(ctx context.Context, by shared.Principal, a *campaigns.Account, in NewTemplateInput, id shared.ID) (*campaigns.Template, error) {
	spec := campaigns.TemplateSpec{
		TenantID: by.TenantID(), ID: id, Name: in.Name, Body: in.Body, WABAID: a.WABAID(), CreatedBy: by.UserID(),
	}
	if in.Button != nil {
		link, err := s.buttonURL(ctx, in.Button.Target)
		if err != nil {
			return nil, err
		}
		spec.Button = &campaigns.Button{Label: in.Button.Label, Target: in.Button.Target, URL: link}
	}
	return campaigns.NewTemplate(spec, s.d.Clock.Now())
}

// buttonURL checks the button's target and returns its fixed address on the
// store page: "/", "/kits/{id}", "/monte?item={id}" or "/monte", as an ad's
// link and with no utm_* (ADR 0043, phase 5).
func (s *Service) buttonURL(ctx context.Context, t ads.Target) (string, error) {
	if t.Validate() != nil {
		return "", invalid("button.target", "Escolha para onde o botão leva.")
	}
	facts, err := s.d.Store.Facts(ctx)
	if err != nil {
		return "", fmt.Errorf("read the store page: %w", err)
	}
	if !facts.Published {
		return "", ErrStoreNotPublished
	}
	if err := s.checkTarget(ctx, t); err != nil {
		return "", err
	}
	origin := strings.TrimRight(strings.Replace(s.d.Config.StoreTemplate, "{slug}", facts.Slug, 1), "/")
	switch t.Kind {
	case ads.TargetItem:
		return origin + "/monte?" + url.Values{"item": {t.ID.String()}}.Encode(), nil
	case ads.TargetKit:
		return origin + "/kits/" + t.ID.String(), nil
	case ads.TargetBuild:
		return origin + "/monte", nil
	}
	return origin + "/", nil
}

// checkTarget refuses an item or kit that is not on the store page.
func (s *Service) checkTarget(ctx context.Context, t ads.Target) error {
	if t.Kind != ads.TargetItem && t.Kind != ads.TargetKit {
		return nil
	}
	found, err := s.d.Catalog.Targets(ctx, []ads.Target{t})
	if err != nil {
		return fmt.Errorf("read the button's target: %w", err)
	}
	if f, ok := found[t.ID]; ok && f.Published && !f.Archived {
		return nil
	}
	if t.Kind == ads.TargetKit {
		return invalid("button.target", MsgKitNotOnPage)
	}
	return invalid("button.target", MsgItemNotOnPage)
}

func invalid(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}

// createAtMeta creates t in the account at Meta and links Meta's id; a
// resumed creation first looks it up by name. A refused token marks the
// account needs_reconnect.
func (s *Service) createAtMeta(ctx context.Context, a *campaigns.Account, t *campaigns.Template, resumed bool) error {
	token, err := s.open(a.TenantID(), a.Token())
	if err != nil {
		return err
	}
	ref, err := s.findOrCreate(ctx, token, a.WABAID(), t, resumed)
	switch {
	case errors.Is(err, ErrWhatsAppUnauthorized):
		return errors.Join(err, s.refused(ctx, a.Token()))
	case err != nil:
		var r *Refusal
		if errors.As(err, &r) {
			return &ProviderRefusedError{Title: MsgTemplateRefused, Err: err}
		}
		return err
	}
	if err := t.LinkMeta(ref.MetaID); err != nil {
		return err
	}
	if ref.Status != campaigns.TemplatePending && t.Status().CanMoveTo(ref.Status) {
		return t.ApplyStatus(ref.Status, ref.Reason, s.d.Clock.Now())
	}
	return nil
}

func (s *Service) findOrCreate(ctx context.Context, token Secret, waba string, t *campaigns.Template, resumed bool) (MetaTemplate, error) {
	if resumed {
		ref, found, err := s.d.WhatsApp.FindTemplate(ctx, token, waba, t.MetaName())
		if err != nil || found {
			return ref, err
		}
	}
	in := TemplateInput{Name: t.MetaName(), Body: t.Body(), Footer: campaigns.Footer}
	if t.UsesName() {
		in.Sample = campaigns.SampleName
	}
	if b := t.Button(); b != nil {
		in.ButtonLabel, in.ButtonURL = b.Label, b.URL
	}
	ref, err := s.d.WhatsApp.CreateTemplate(ctx, token, waba, in)
	var refused *Refusal
	if resumed && errors.As(err, &refused) {
		// Another call with the same key made it meanwhile: Meta refuses
		// the name it already has, and the template is that one.
		if found, ok, ferr := s.d.WhatsApp.FindTemplate(ctx, token, waba, t.MetaName()); ferr == nil && ok {
			return found, nil
		}
	}
	return ref, err
}

// DeleteTemplate is "Excluir" (ads:manage): refused while a draft or
// sending campaign uses it (*TemplateInUseError), deleted at Meta when it is
// of the store's account (best effort: one Meta no longer has is only
// removed here; Meta not answering is an error), then taken off the list.
// Campaigns already sent keep its name. A template already deleted is no
// error.
func (s *Service) DeleteTemplate(ctx context.Context, id shared.ID) error {
	if _, err := s.require(ctx, identity.PermAdsManage); err != nil {
		return err
	}
	t, a, err := s.deletable(ctx, id)
	if err != nil || t == nil {
		return err
	}
	if a != nil && !t.OtherAccount(a.WABAID()) && t.MetaID() != "" && a.State() == campaigns.AccountConnected {
		token, err := s.open(a.TenantID(), a.Token())
		if err != nil {
			return err
		}
		err = s.d.WhatsApp.DeleteTemplate(ctx, token, a.WABAID(), t.MetaName(), t.MetaID())
		if errors.Is(err, shared.ErrUnavailable) {
			return err
		}
	}
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		t, err := s.d.Templates.ByID(ctx, id)
		if err != nil {
			return err
		}
		if err := s.notInUse(ctx, id); err != nil {
			return err
		}
		t.Delete(s.d.Clock.Now())
		return s.d.Templates.Update(ctx, t)
	})
}

// deletable reads the template and the account; a nil template is one
// already deleted.
func (s *Service) deletable(ctx context.Context, id shared.ID) (*campaigns.Template, *campaigns.Account, error) {
	var (
		t *campaigns.Template
		a *campaigns.Account
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if t, err = s.d.Templates.ByID(ctx, id); err != nil {
			return err
		}
		if !t.DeletedAt().IsZero() {
			t = nil
			return nil
		}
		if err := s.notInUse(ctx, id); err != nil {
			return err
		}
		stored, found, err := s.d.Accounts.Get(ctx)
		if found {
			a = stored
		}
		return err
	})
	return t, a, err
}

func (s *Service) notInUse(ctx context.Context, id shared.ID) error {
	refs, err := s.d.Templates.InUse(ctx, id)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		return &TemplateInUseError{Campaigns: refs}
	}
	return nil
}
