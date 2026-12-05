package campaigns

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// sessionInfoVersion asks Meta to post the account and number ids to the
// admin when Embedded Signup finishes (docs/api/openapi.yaml,
// WhatsAppSignup).
const sessionInfoVersion = "3"

// require authorizes perm, asks the plan (ADR 0049 section 9), and refuses
// when campaigns are not served.
func (s *Service) require(ctx context.Context, perm identity.Permission) (shared.Principal, error) {
	by, err := authz.Require(ctx, perm)
	if err != nil {
		return shared.Principal{}, err
	}
	if err := s.inPlan(ctx, by.TenantID()); err != nil {
		return shared.Principal{}, err
	}
	if s.d.WhatsApp == nil {
		return shared.Principal{}, ErrCampaignsOff
	}
	return by, nil
}

// requireUngated is require without the plan, for what always works
// whatever the plan (ADR 0049 section 9): reading an aceite and "Parar de
// enviar" (LGPD; marking one is plan-gated by its use case), and
// disconnecting the WhatsApp, so a store that lost Campanhas can still
// take its number back.
func (s *Service) requireUngated(ctx context.Context, perm identity.Permission) (shared.Principal, error) {
	by, err := authz.Require(ctx, perm)
	if err != nil {
		return shared.Principal{}, err
	}
	if s.d.WhatsApp == nil {
		return shared.Principal{}, ErrCampaignsOff
	}
	return by, nil
}

// StartSignup begins "Conectar o WhatsApp" (ads:connect): it draws a state,
// keeps its hash with the store and the user for SignupTTL, and answers what
// the admin opens Meta's Embedded Signup with. The state serves once.
func (s *Service) StartSignup(ctx context.Context) (SignupStart, error) {
	by, err := s.require(ctx, identity.PermAdsConnect)
	if err != nil {
		return SignupStart{}, err
	}
	state, err := s.d.Secrets.NewSecret(ctx)
	if err != nil {
		return SignupStart{}, fmt.Errorf("draw the signup state: %w", err)
	}
	st := SignupState{Tenant: by.TenantID(), User: by.UserID(), IssuedAt: s.d.Clock.Now()}
	if err := s.d.States.Put(ctx, state.Hash(), st, SignupTTL); err != nil {
		return SignupStart{}, fmt.Errorf("keep the signup state: %w", err)
	}
	c := s.d.Config
	return SignupStart{
		AppID: c.AppID, ConfigID: c.ConfigID, APIVersion: c.APIVersion, State: state.Reveal(),
		Coexistence: c.Coexistence, SessionInfoVersion: sessionInfoVersion,
	}, nil
}

// Account reads the store's WhatsApp account (ads:read), as the worker last
// read it from Meta. It never calls Meta and never returns a token.
func (s *Service) Account(ctx context.Context) (AccountView, error) {
	if _, err := s.require(ctx, identity.PermAdsRead); err != nil {
		return AccountView{}, err
	}
	a, found, err := s.account(ctx)
	if err != nil {
		return AccountView{}, err
	}
	return s.accountView(a, found), nil
}

func (s *Service) accountView(a *campaigns.Account, found bool) AccountView {
	if !found {
		return AccountView{State: AccountNone, CostPerMessage: s.d.Config.Rate}
	}
	return AccountView{
		State: AccountState(a.State()), Info: a.Info(), Coexistence: a.Coexistence(), CostPerMessage: s.d.Config.Rate,
		ConnectedAt: a.ConnectedAt(), CheckedAt: a.CheckedAt(),
	}
}

// account reads the store's account in its own transaction.
func (s *Service) account(ctx context.Context) (*campaigns.Account, bool, error) {
	var (
		a     *campaigns.Account
		found bool
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		a, found, err = s.d.Accounts.Get(ctx)
		return err
	})
	if err != nil {
		return nil, false, fmt.Errorf("read the WhatsApp account: %w", err)
	}
	return a, found, nil
}

// CompleteSignup finishes "Conectar o WhatsApp" (ads:connect) with what
// Meta's popup answered. The state must be one StartSignup gave this store
// and user within SignupTTL, and is spent whatever the outcome
// (ErrSignupExpired). The code is exchanged for the store's token, and the
// popup's ids are trusted only once Meta confirms them: the account among the
// token's granted ones and the number among the account's. The number is
// registered when Meta asks (never with coexistence) and the app subscribed
// to the account's webhooks; then the sealed token and the account are kept,
// after the member's access is read again. A refusal of Meta is a
// *ProviderRefusedError; another store's number ErrNumberTaken.
func (s *Service) CompleteSignup(ctx context.Context, in SignupInput) (AccountView, error) {
	by, err := s.require(ctx, identity.PermAdsConnect)
	if err != nil {
		return AccountView{}, err
	}
	if err := s.takeState(ctx, by, in.State); err != nil {
		return AccountView{}, err
	}
	token, facts, err := s.confirmSignup(ctx, in)
	if err != nil {
		return AccountView{}, signupRefused(err)
	}
	sealed, err := s.seal(by.TenantID(), token)
	if err != nil {
		return AccountView{}, err
	}
	a, err := campaigns.Connect(campaigns.AccountSpec{
		TenantID: by.TenantID(), WABAID: in.WABAID, PhoneNumberID: in.PhoneNumberID, Token: sealed, Info: facts.Info,
		Coexistence: facts.Coexistence, By: by.UserID(), Now: s.d.Clock.Now(),
	})
	if err != nil {
		return AccountView{}, err
	}
	if err := s.saveSignup(ctx, by, a); err != nil {
		return AccountView{}, err
	}
	s.dropPage(ctx, by.TenantID())
	return s.accountView(a, true), nil
}

// takeState spends the signup's state and checks it binds this store and
// user.
func (s *Service) takeState(ctx context.Context, by shared.Principal, text string) error {
	state, err := shared.ParseSecret(text)
	if err != nil {
		return ErrSignupExpired
	}
	st, found, err := s.d.States.Take(ctx, state.Hash())
	if err != nil {
		return fmt.Errorf("take the signup state: %w", err)
	}
	if !found || s.d.Clock.Now().Sub(st.IssuedAt) > SignupTTL || st.Tenant != by.TenantID() || st.User != by.UserID() {
		return ErrSignupExpired
	}
	return nil
}

// confirmSignup exchanges the code and checks the popup's ids with Meta,
// then registers the number when Meta asks and subscribes the app.
func (s *Service) confirmSignup(ctx context.Context, in SignupInput) (Secret, AccountFacts, error) {
	wa := s.d.WhatsApp
	token, err := wa.ExchangeCode(ctx, in.Code)
	if err != nil {
		return Secret{}, AccountFacts{}, err
	}
	granted, err := wa.GrantedAccounts(ctx, token)
	if err != nil {
		return Secret{}, AccountFacts{}, err
	}
	if !slices.Contains(granted, in.WABAID) {
		return Secret{}, AccountFacts{}, &Refusal{Message: "the WhatsApp account is not among the token's"}
	}
	numbers, err := wa.Numbers(ctx, token, in.WABAID)
	if err != nil {
		return Secret{}, AccountFacts{}, err
	}
	if !slices.Contains(numbers, in.PhoneNumberID) {
		return Secret{}, AccountFacts{}, &Refusal{Message: "the number is not the account's"}
	}
	facts, err := wa.ReadAccount(ctx, token, in.WABAID, in.PhoneNumberID)
	if err != nil {
		return Secret{}, AccountFacts{}, err
	}
	if err := s.register(ctx, token, in.PhoneNumberID, facts); err != nil {
		return Secret{}, AccountFacts{}, err
	}
	return token, facts, wa.Subscribe(ctx, token, in.WABAID)
}

// register registers the number for the Cloud API with a random two-step
// PIN when Meta asks; a coexistence number stays on the WhatsApp Business
// app and is never registered. The PIN is not kept: Encomendo never
// registers the number again (adapter/meta/assumptions.go).
func (s *Service) register(ctx context.Context, token Secret, phoneNumberID string, f AccountFacts) error {
	if !f.NeedsRegister || f.Coexistence {
		return nil
	}
	secret, err := s.d.Secrets.NewSecret(ctx)
	if err != nil {
		return fmt.Errorf("draw the number's PIN: %w", err)
	}
	h := secret.Hash()
	pin := fmt.Sprintf("%06d", (uint32(h[0])<<16|uint32(h[1])<<8|uint32(h[2]))%1000000)
	return s.d.WhatsApp.Register(ctx, token, phoneNumberID, pin)
}

// signupRefused turns Meta's refusals of a signup into the title the Dono
// reads; Meta not answering stays as it is (503).
func signupRefused(err error) error {
	var r *Refusal
	if errors.As(err, &r) || errors.Is(err, ErrWhatsAppUnauthorized) || errors.Is(err, shared.ErrInvalid) {
		return &ProviderRefusedError{Title: MsgSignupRefused, Err: err}
	}
	return err
}

// saveSignup keeps the account in one transaction, after reading the
// member's access again. Another account in place of the store's cancels a
// campaign sending through the old one.
func (s *Service) saveSignup(ctx context.Context, by shared.Principal, a *campaigns.Account) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		ok, err := s.d.Access.MayConnect(ctx, by.TenantID(), by.UserID())
		if err != nil {
			return fmt.Errorf("check the member's access: %w", err)
		}
		if !ok {
			return shared.ErrForbidden
		}
		stored, found, err := s.d.Accounts.Get(ctx)
		if err != nil {
			return err
		}
		if !found {
			return s.d.Accounts.Save(ctx, a)
		}
		if stored.Reconnect(a) {
			if err := s.cancelSending(ctx, campaigns.CancelWhatsAppDisconnected); err != nil {
				return err
			}
		}
		return s.d.Accounts.Save(ctx, stored)
	})
}

// cancelSending cancels the store's sending campaign, if any, by the
// system, inside the caller's transaction: the people not sent yet are
// never sent.
func (s *Service) cancelSending(ctx context.Context, reason campaigns.CancelReason) error {
	c, found, err := s.d.Campaigns.Sending(ctx)
	if err != nil || !found {
		return err
	}
	return s.cancel(ctx, c, reason, shared.UserID{})
}

// cancel cancels c and marks its queued people not sent, in the caller's
// transaction.
func (s *Service) cancel(ctx context.Context, c *campaigns.Campaign, reason campaigns.CancelReason, by shared.UserID) error {
	now := s.d.Clock.Now()
	if err := c.Cancel(reason, by, now); err != nil {
		return err
	}
	if err := s.d.Campaigns.Update(ctx, c); err != nil {
		return fmt.Errorf("cancel campaign %s: %w", c.ID(), err)
	}
	_, err := s.d.Recipients.CancelQueued(ctx, c.ID(), now)
	return err
}

// Disconnect is "Desconectar" the WhatsApp (ads:connect): a sending campaign
// is cancelled by the system and the account deleted, with its token, in one
// transaction; then the app is unsubscribed from the account at Meta, best
// effort. Templates, campaigns and aceites stay. No account is no error.
// It works whatever the plan (ADR 0049 section 9).
func (s *Service) Disconnect(ctx context.Context) error {
	by, err := s.requireUngated(ctx, identity.PermAdsConnect)
	if err != nil {
		return err
	}
	var gone *campaigns.Account
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, found, err := s.d.Accounts.Get(ctx)
		if err != nil || !found {
			return err
		}
		if err := s.cancelSending(ctx, campaigns.CancelWhatsAppDisconnected); err != nil {
			return err
		}
		gone = a
		return s.d.Accounts.Delete(ctx)
	})
	if err != nil || gone == nil {
		return err
	}
	s.dropPage(ctx, by.TenantID())
	if token, err := s.open(by.TenantID(), gone.Token()); err == nil {
		// Best effort: the token is forgotten either way, and Meta drops a
		// subscription whose token is gone.
		_ = s.d.WhatsApp.Unsubscribe(ctx, token, gone.WABAID())
	}
	return nil
}

// RefreshAccount reads the store's number and account from Meta again, in
// the store's system scope (the worker's daily read, and Meta's quality
// webhook). A token Meta refuses marks the account needs_reconnect. With
// campaigns off, or no account, it does nothing.
func (s *Service) RefreshAccount(ctx context.Context) error {
	p, err := authz.RequireSystem(ctx)
	if err != nil || s.d.WhatsApp == nil {
		return err
	}
	a, found, err := s.account(ctx)
	if err != nil || !found || a.State() != campaigns.AccountConnected {
		return err
	}
	token, err := s.open(p.TenantID(), a.Token())
	if err != nil {
		return err
	}
	facts, err := s.d.WhatsApp.ReadAccount(ctx, token, a.WABAID(), a.PhoneNumberID())
	if errors.Is(err, ErrWhatsAppUnauthorized) {
		return s.refused(ctx, a.Token())
	}
	if err != nil {
		return fmt.Errorf("read the WhatsApp account from Meta: %w", err)
	}
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		stored, found, err := s.d.Accounts.Get(ctx)
		if err != nil || !found || !sameAccount(stored, a) {
			// Gone, or another signup meanwhile: what Meta said is of the
			// old one.
			return err
		}
		if err := stored.Refresh(facts.Info, s.d.Clock.Now()); err != nil {
			return err
		}
		return s.d.Accounts.Save(ctx, stored)
	})
}

// sameAccount reports whether b is still the account a was read as: the
// same ids at Meta and the same sealed token.
func sameAccount(a, b *campaigns.Account) bool {
	ta, tb := a.Token(), b.Token()
	return a.WABAID() == b.WABAID() && a.PhoneNumberID() == b.PhoneNumberID() && ta.KeyID == tb.KeyID &&
		bytes.Equal(ta.Ciphertext, tb.Ciphertext)
}

// refused marks the store's account needs_reconnect, only while it still
// holds token: a newer signup is never undone.
func (s *Service) refused(ctx context.Context, token ads.Sealed) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, found, err := s.d.Accounts.Get(ctx)
		if err != nil || !found || !a.Refused(token) {
			return err
		}
		return s.d.Accounts.Save(ctx, a)
	})
}

// dropPage drops the store page's cached page, under which Asks is kept:
// StorePage.asksWhatsappNews follows the account. A cache that fails only
// leaves the page stale for its TTL.
func (s *Service) dropPage(ctx context.Context, tenant shared.TenantID) {
	if key, err := appshared.TenantKey(tenant, "portal", "page"); err == nil {
		_ = s.d.Cache.DeleteByPrefix(ctx, key)
	}
}
