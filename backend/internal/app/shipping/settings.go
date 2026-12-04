package shipping

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Settings reads Configurações › Envio: the sender, the "Declarar o valor
// dos produtos" switch, the Tabela de frete and where the Melhor Envio link
// stands. It needs settings:write, because the sender's document is in it.
func (s *Service) Settings(ctx context.Context) (SettingsView, error) {
	if _, err := authz.Require(ctx, identity.PermSettingsWrite); err != nil {
		return SettingsView{}, err
	}
	var view SettingsView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		v, err := s.settingsView(ctx)
		view = v
		return err
	})
	return view, err
}

// SaveSettings saves the sender and the "Declarar" switch together, with the
// version lock. It needs settings:write and returns a ValidationError on
// "origin.<field>" for a bad sender, shared.ErrVersionConflict for a stale
// screen. Cached quotes are dropped after the commit: the origin CEP and the
// switch change a quote. The "Remuneração por postagem" is kept as it was:
// SavePostingFee sets it.
func (s *Service) SaveSettings(ctx context.Context, in SaveSettingsInput) (SettingsView, error) {
	by, err := authz.Require(ctx, identity.PermSettingsWrite)
	if err != nil {
		return SettingsView{}, err
	}
	var origin *shipping.Origin
	if in.Origin != nil {
		o, err := shipping.NewOrigin(*in.Origin)
		if err != nil {
			return SettingsView{}, err
		}
		origin = &o
	}
	view, err := s.saveSettings(ctx, in.Version, s.d.Settings.SaveOrigin, func(st *shipping.Settings) error {
		st.SetOrigin(origin)
		st.SetDeclareValue(in.DeclareValue)
		return nil
	})
	if err != nil {
		return SettingsView{}, err
	}
	s.dropQuotes(ctx, by.TenantID())
	return view, nil
}

// PostingFee reads the "Remuneração por postagem" and the settings' version
// (ADR 0040). It needs shipping:fee (Dono and Admin) and gives nothing else
// of the settings.
func (s *Service) PostingFee(ctx context.Context) (PostingFeeView, error) {
	if _, err := authz.Require(ctx, identity.PermShippingFee); err != nil {
		return PostingFeeView{}, err
	}
	var view PostingFeeView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.d.Settings.Get(ctx)
		if err != nil {
			return fmt.Errorf("read shipping settings: %w", err)
		}
		view = PostingFeeView{PostingFee: st.PostingFee(), Version: st.Version()}
		return nil
	})
	return view, err
}

// SavePostingFee sets the "Remuneração por postagem" with the settings'
// version lock (ADR 0040). It needs shipping:fee (Dono and Admin) and returns
// a ValidationError on "postingFee.<field>" for a bad fee,
// shared.ErrVersionConflict for a stale form. Cached quotes are kept: they
// hold Melhor Envio's own prices and Quote adds the fee on every read, so the
// new fee shows on the next quote.
func (s *Service) SavePostingFee(ctx context.Context, in SavePostingFeeInput) (PostingFeeView, error) {
	if _, err := authz.Require(ctx, identity.PermShippingFee); err != nil {
		return PostingFeeView{}, err
	}
	fee, err := shipping.NewPostingFee(in.PostingFee)
	if err != nil {
		return PostingFeeView{}, err
	}
	var view PostingFeeView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.updateSettings(ctx, in.Version, s.d.Settings.SavePostingFee, func(st *shipping.Settings) error {
			st.SetPostingFee(fee)
			return nil
		})
		if err != nil {
			return err
		}
		view = PostingFeeView{PostingFee: st.PostingFee(), Version: st.Version()}
		return nil
	})
	return view, err
}

// SaveRules replaces the Tabela de frete whole, with the version lock. It
// needs settings:write and returns the ValidationError of the first rules
// that break the table's checks (field "rules[i].<field>"). Cached quotes are
// dropped after the commit.
func (s *Service) SaveRules(ctx context.Context, in SaveRulesInput) (SettingsView, error) {
	by, err := authz.Require(ctx, identity.PermSettingsWrite)
	if err != nil {
		return SettingsView{}, err
	}
	view, err := s.saveSettings(ctx, in.Version, s.d.Settings.Save, func(st *shipping.Settings) error {
		return st.ReplaceRules(in.Rules, func() shared.ShippingRuleID { return shared.ShippingRuleID(s.d.IDs.NewID()) })
	})
	if err != nil {
		return SettingsView{}, err
	}
	s.dropQuotes(ctx, by.TenantID())
	return view, nil
}

// saveSettings applies change, writes it with save under the version lock
// and returns the view as stored, in one transaction.
func (s *Service) saveSettings(ctx context.Context, version int, save settingsWrite, change func(*shipping.Settings) error) (SettingsView, error) {
	var view SettingsView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.updateSettings(ctx, version, save, change); err != nil {
			return err
		}
		var err error
		view, err = s.settingsView(ctx)
		return err
	})
	return view, err
}

// settingsWrite is one of SettingsRepo's saves: the whole settings, or only
// the part a form changes.
type settingsWrite func(ctx context.Context, s *shipping.Settings) error

// updateSettings reads the settings, checks the form's version, applies
// change, writes it with save and returns the settings as stored. Call it
// inside a transaction.
func (s *Service) updateSettings(ctx context.Context, version int, save settingsWrite, change func(*shipping.Settings) error) (*shipping.Settings, error) {
	st, err := s.d.Settings.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("read shipping settings: %w", err)
	}
	if err := st.CheckVersion(version); err != nil {
		return nil, err
	}
	if err := change(st); err != nil {
		return nil, err
	}
	if err := save(ctx, st); err != nil {
		return nil, fmt.Errorf("save shipping settings: %w", err)
	}
	if st, err = s.d.Settings.Get(ctx); err != nil {
		return nil, fmt.Errorf("read shipping settings: %w", err)
	}
	return st, nil
}

// settingsView builds the view from what is stored. Call it inside a
// transaction.
func (s *Service) settingsView(ctx context.Context) (SettingsView, error) {
	st, err := s.d.Settings.Get(ctx)
	if err != nil {
		return SettingsView{}, fmt.Errorf("read shipping settings: %w", err)
	}
	c, found, err := s.d.Connections.Get(ctx)
	if err != nil {
		return SettingsView{}, fmt.Errorf("read the connection: %w", err)
	}
	v := SettingsView{
		DeclareValue: st.DeclareValue(), PostingFee: st.PostingFee(), Rules: st.Rules(), Version: st.Version(),
		Connection: s.summarize(c, found, s.d.Clock.Now()),
	}
	if o, ok := st.Origin(); ok {
		v.Origin = &o
	}
	return v, nil
}

// OriginCity reads the city and UF of the Endereço de envio alone, for the
// ads context's default region (ADR 0043, phase 2). It needs settings:read:
// a city and a state are no more than the store's page shows, while the
// sender's document and phone stay behind Settings' settings:write. Both
// are empty when the store has no sender.
func (s *Service) OriginCity(ctx context.Context) (city, uf string, err error) {
	if _, err := authz.Require(ctx, identity.PermSettingsRead); err != nil {
		return "", "", err
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.d.Settings.Get(ctx)
		if err != nil {
			return fmt.Errorf("read shipping settings: %w", err)
		}
		if o, ok := st.Origin(); ok {
			city, uf = o.City, o.State
		}
		return nil
	})
	return city, uf, err
}
