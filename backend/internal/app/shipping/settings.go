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
// switch change a quote.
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
	view, err := s.saveSettings(ctx, in.Version, func(st *shipping.Settings) error {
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

// SaveRules replaces the Tabela de frete whole, with the version lock. It
// needs settings:write and returns the ValidationError of the first rules
// that break the table's checks (field "rules[i].<field>"). Cached quotes are
// dropped after the commit.
func (s *Service) SaveRules(ctx context.Context, in SaveRulesInput) (SettingsView, error) {
	by, err := authz.Require(ctx, identity.PermSettingsWrite)
	if err != nil {
		return SettingsView{}, err
	}
	view, err := s.saveSettings(ctx, in.Version, func(st *shipping.Settings) error {
		return st.ReplaceRules(in.Rules, func() shared.ShippingRuleID { return shared.ShippingRuleID(s.d.IDs.NewID()) })
	})
	if err != nil {
		return SettingsView{}, err
	}
	s.dropQuotes(ctx, by.TenantID())
	return view, nil
}

// saveSettings reads the settings, checks the screen's version, applies
// change, saves and returns the view as stored, in one transaction.
func (s *Service) saveSettings(ctx context.Context, version int, change func(*shipping.Settings) error) (SettingsView, error) {
	var view SettingsView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.d.Settings.Get(ctx)
		if err != nil {
			return fmt.Errorf("read shipping settings: %w", err)
		}
		if err := st.CheckVersion(version); err != nil {
			return err
		}
		if err := change(st); err != nil {
			return err
		}
		if err := s.d.Settings.Save(ctx, st); err != nil {
			return fmt.Errorf("save shipping settings: %w", err)
		}
		view, err = s.settingsView(ctx)
		return err
	})
	return view, err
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
		DeclareValue: st.DeclareValue(), Rules: st.Rules(), Version: st.Version(),
		Connection: s.summarize(c, found, s.d.Clock.Now()),
	}
	if o, ok := st.Origin(); ok {
		v.Origin = &o
	}
	return v, nil
}
