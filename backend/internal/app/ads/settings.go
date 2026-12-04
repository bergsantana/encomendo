package ads

import (
	"context"
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MsgFormNeedsPrivacy refuses a "Formulário" ad of a store with neither its
// own privacy link nor a WhatsApp number, which Encomendo's notice shows
// (docs/api/openapi.yaml, createAd's leadForm).
const MsgFormNeedsPrivacy = "O aviso de privacidade mostra o WhatsApp da loja. Informe o WhatsApp em Configurações ou o link da sua política em Configurações › Anúncios."

// privacyPath is where the store page serves Encomendo's privacy notice.
const privacyPath = "/privacidade"

// SettingsView is Configurações › Anúncios, "Privacidade".
type SettingsView struct {
	// PrivacyURL is the store's own link, "" when it uses Encomendo's notice.
	PrivacyURL string
	// PrivacyPageURL is the notice Encomendo serves for the store.
	PrivacyPageURL string
	// FormPrivacyURL is what the next "Formulário" ads carry.
	FormPrivacyURL string
	// PageNeedsWhatsApp is true when the store has no WhatsApp number, which
	// the notice shows: without its own link it cannot make a form ad.
	PageNeedsWhatsApp bool
	Version           int
}

// SettingsInput is "Salvar": PrivacyURL nil or "" removes the store's own
// link. Version is the one Settings answered, 0 when never saved.
type SettingsInput struct {
	PrivacyURL *string
	Version    int
}

// Settings reads the store's privacy link (ads:read, META_ENABLED or
// ErrMetaOff). It works with the Meta connection in any state.
func (s *Service) Settings(ctx context.Context) (SettingsView, error) {
	if _, err := authz.Require(ctx, identity.PermAdsRead); err != nil {
		return SettingsView{}, err
	}
	if s.d.Connector == nil {
		return SettingsView{}, ErrMetaOff
	}
	store, err := s.d.Store.Facts(ctx)
	if err != nil {
		return SettingsView{}, fmt.Errorf("read the store page: %w", err)
	}
	return s.settingsOf(ctx, store)
}

// settingsOf reads the stored row and builds its view for store.
func (s *Service) settingsOf(ctx context.Context, store StoreFacts) (SettingsView, error) {
	var stored StoredSettings
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		stored, err = s.d.Settings.Get(ctx)
		return err
	})
	if err != nil {
		return SettingsView{}, fmt.Errorf("read the ads settings: %w", err)
	}
	return s.settingsView(stored, store), nil
}

func (s *Service) settingsView(stored StoredSettings, store StoreFacts) SettingsView {
	page := strings.TrimRight(strings.Replace(s.d.StoreTemplate, "{slug}", store.Slug, 1), "/") + privacyPath
	v := SettingsView{
		PrivacyURL: stored.PrivacyURL, PrivacyPageURL: page, FormPrivacyURL: page,
		PageNeedsWhatsApp: !shared.ValidWhatsAppPhone(store.WhatsApp), Version: stored.Version,
	}
	if stored.PrivacyURL != "" {
		v.FormPrivacyURL = stored.PrivacyURL
	}
	return v
}

// SaveSettings saves or removes the store's own privacy link (ads:connect,
// META_ENABLED or ErrMetaOff), in any connection state. The link is fixed in
// a Meta form when the form is made, so it applies to the next "Formulário"
// ads only. It returns a ValidationError on "privacyUrl" and
// shared.ErrVersionConflict when someone saved first.
func (s *Service) SaveSettings(ctx context.Context, in SettingsInput) (SettingsView, error) {
	if _, err := authz.Require(ctx, identity.PermAdsConnect); err != nil {
		return SettingsView{}, err
	}
	if s.d.Connector == nil {
		return SettingsView{}, ErrMetaOff
	}
	link := ""
	if in.PrivacyURL != nil {
		var err error
		if link, err = ads.ParsePrivacyURL(*in.PrivacyURL); err != nil {
			return SettingsView{}, err
		}
	}
	if in.Version < 0 {
		return SettingsView{}, shared.ErrVersionConflict
	}
	store, err := s.d.Store.Facts(ctx)
	if err != nil {
		return SettingsView{}, fmt.Errorf("read the store page: %w", err)
	}
	if err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		return s.d.Settings.Save(ctx, link, in.Version)
	}); err != nil {
		return SettingsView{}, fmt.Errorf("save the ads settings: %w", err)
	}
	return s.settingsOf(ctx, store)
}

// formPrivacyURL returns the privacy link a new lead form carries: the
// store's own, or the notice Encomendo serves, which shows the store's
// WhatsApp; without either it is a ValidationError on "leadForm".
func (s *Service) formPrivacyURL(ctx context.Context, store StoreFacts) (string, error) {
	v, err := s.settingsOf(ctx, store)
	if err != nil {
		return "", err
	}
	if v.PrivacyURL == "" && v.PageNeedsWhatsApp {
		return "", invalid("leadForm", MsgFormNeedsPrivacy)
	}
	return v.FormPrivacyURL, nil
}

// FetchLead reads one form contact back from Meta with the store's token
// and its connected Page, in the store's system scope (ADR 0043, phase 3):
// the token never leaves this context. It returns ErrMetaOff,
// ErrNotConnected, ads.ErrReconnectNeeded (also when Meta refuses the token,
// which marks the connection), ErrConnectionIncomplete, an error matching
// shared.ErrNotFound for a lead Meta no longer holds, and Meta's other
// errors.
func (s *Service) FetchLead(ctx context.Context, leadgenID string) (MetaLead, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return MetaLead{}, err
	}
	if s.d.Leads == nil {
		return MetaLead{}, ErrMetaOff
	}
	l, err := s.connected(ctx)
	if err != nil {
		return MetaLead{}, err
	}
	lead, err := s.d.Leads.FetchLead(ctx, l.access, l.conn.Choice().Page.ID, leadgenID)
	if err != nil {
		return MetaLead{}, s.metaFailed(ctx, l.conn, err)
	}
	return lead, nil
}
