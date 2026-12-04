package shipping

import (
	"context"
	"errors"
	"fmt"
	"slices"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// quoteSource is what a quote reads of the store: its table, where it ships
// from, whether products declare their value, and how its Melhor Envio link
// stands.
type quoteSource struct {
	rules     []shipping.Rule
	originCEP string
	declare   bool
	fee       shipping.PostingFee
	link      linkState
	access    shipping.Sealed
}

// linkState is the connection as a quote sees it.
type linkState int

const (
	linkNone linkState = iota
	linkReconnect
	linkUsable
)

// Quote merges the store's Tabela de frete and Melhor Envio for req and
// returns the options by price. It needs order:write, or a store page scope
// when req.Store is set (a staff call with Store set, or the reverse, is
// refused). A bad CEP, or a cart without a product, is a ValidationError.
//
// It never fails because Melhor Envio does: QuoteResult.Provider says why its
// options are missing (off, not connected, reconnect, no origin, products
// without a package, unavailable after QuoteTimeout, or busy once the store
// page's per-store budget is spent) and the table options are still there.
// A result is cached for QuoteTTL under the store, the CEP and the cart's
// fingerprint, except when Melhor Envio failed or was busy; a hit makes no
// call and spends no budget. The Packed volumes of Melhor Envio's answer are
// dropped: BuyLabel quotes again for the packing it buys.
//
// The store's "Remuneração por postagem" is added to every Melhor Envio
// option after the cache, never to a table option (ADR 0040): the cache
// keeps Melhor Envio's own prices, so a new fee shows on the next quote and
// the cache key does not carry it. Option.Fee is the part of Price that is
// the fee.
func (s *Service) Quote(ctx context.Context, req QuoteRequest) (shipping.QuoteResult, error) {
	tenant, err := s.authorizeQuote(ctx, req)
	if err != nil {
		return shipping.QuoteResult{}, err
	}
	cep, ok := shared.NormalizeCEP(req.PostalCode)
	if !ok {
		return shipping.QuoteResult{}, invalid("postalCode", MsgCEP)
	}
	if len(req.Cart.Parcels) == 0 {
		return shipping.QuoteResult{}, invalid("cart", MsgEmptyCart)
	}
	src, err := s.readSource(ctx, tenant, req.Store)
	if err != nil {
		return shipping.QuoteResult{}, err
	}
	key, keyErr := appshared.TenantKey(tenant, "shipping", "quote", cep, req.Cart.Fingerprint(src.declare))
	if res, hit := s.cachedQuote(ctx, key, keyErr); hit {
		return withPostingFee(res, src.fee), nil
	}
	res := shipping.QuoteResult{
		Options: shipping.TableOptions(src.rules, cep, req.Cart.Value), HasTable: len(src.rules) > 0,
		Provider: s.providerState(src, req.Cart),
	}
	if res.Provider == shipping.ProviderMissingPackages {
		_, res.Missing = req.Cart.Quotable()
	}
	if res.Provider == shipping.ProviderOK {
		res = s.askProvider(ctx, tenant, req, cep, src, res)
	}
	shipping.SortOptions(res.Options)
	if cacheable(res.Provider) {
		s.storeQuote(ctx, key, keyErr, res)
	}
	return withPostingFee(res, src.fee), nil
}

// withPostingFee returns res with fee added to each Melhor Envio option and
// the list sorted again, since prices moved. Table options are the store's
// own prices and stay as they are. res itself is not changed: it may be the
// value just cached.
func withPostingFee(res shipping.QuoteResult, fee shipping.PostingFee) shipping.QuoteResult {
	if fee.IsZero() {
		return res
	}
	opts := slices.Clone(res.Options)
	for i, o := range opts {
		if o.Source == shipping.SourceMelhorEnvio {
			opts[i].Price, opts[i].Fee = fee.Apply(o.Price)
		}
	}
	shipping.SortOptions(opts)
	res.Options = opts
	return res
}

// Option returns the option id of a quote of req: the cached one when there
// is one, else a fresh quote, with the posting fee in its price and Fee as
// Quote gives it. It returns ErrOptionGone when the quote no longer has it,
// which app/order turns into the 409 that asks the client to choose again.
func (s *Service) Option(ctx context.Context, req QuoteRequest, id shipping.OptionID) (shipping.Option, error) {
	if _, err := shipping.ParseOptionID(string(id)); err != nil {
		return shipping.Option{}, err
	}
	res, err := s.Quote(ctx, req)
	if err != nil {
		return shipping.Option{}, err
	}
	for _, o := range res.Options {
		if o.ID == id {
			return o, nil
		}
	}
	return shipping.Option{}, ErrOptionGone
}

// authorizeQuote returns the store a quote is for, from the caller.
func (s *Service) authorizeQuote(ctx context.Context, req QuoteRequest) (shared.TenantID, error) {
	if req.Store {
		caller, err := authz.RequireStore(ctx)
		return caller.Tenant, err
	}
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	return by.TenantID(), err
}

// readSource reads the table and the link in one short transaction: the
// store page's scope through the functions that hide the connection, staff
// through the tables.
func (s *Service) readSource(ctx context.Context, tenant shared.TenantID, store bool) (quoteSource, error) {
	var src quoteSource
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if store {
			src, err = s.storeSource(ctx)
		} else {
			src, err = s.staffSource(ctx)
		}
		return err
	})
	if err != nil {
		return quoteSource{}, fmt.Errorf("read the shipping source of store %s: %w", tenant, err)
	}
	return src, nil
}

func (s *Service) storeSource(ctx context.Context) (quoteSource, error) {
	rules, err := s.d.StoreRules.All(ctx)
	if err != nil {
		return quoteSource{}, err
	}
	f, err := s.d.StoreSource.Get(ctx)
	if err != nil {
		return quoteSource{}, err
	}
	src := quoteSource{rules: rules, originCEP: f.OriginPostalCode, declare: f.DeclareValue, fee: f.PostingFee}
	if f.Connected && s.d.Clock.Now().Before(f.AccessExpires) {
		src.link, src.access = linkUsable, f.Access
	}
	return src, nil
}

func (s *Service) staffSource(ctx context.Context) (quoteSource, error) {
	st, err := s.d.Settings.Get(ctx)
	if err != nil {
		return quoteSource{}, err
	}
	c, found, err := s.d.Connections.Get(ctx)
	if err != nil {
		return quoteSource{}, err
	}
	src := quoteSource{rules: st.Rules(), declare: st.DeclareValue(), fee: st.PostingFee()}
	if o, ok := st.Origin(); ok {
		src.originCEP = o.PostalCode
	}
	switch {
	case !found:
	case c.Usable(s.d.Clock.Now()):
		src.link, src.access = linkUsable, c.Access()
	default:
		src.link = linkReconnect
	}
	return src, nil
}

// providerState says, without a call, why Melhor Envio will not be asked, or
// ProviderOK when it will.
func (s *Service) providerState(src quoteSource, cart shipping.Cart) shipping.ProviderState {
	switch {
	case s.d.Provider == nil:
		return shipping.ProviderOff
	case src.link == linkNone:
		return shipping.ProviderNotConnected
	case src.link == linkReconnect:
		return shipping.ProviderReconnect
	case src.originCEP == "":
		return shipping.ProviderNoOrigin
	}
	if ok, _ := cart.Quotable(); !ok {
		return shipping.ProviderMissingPackages
	}
	return shipping.ProviderOK
}

// askProvider adds Melhor Envio's options to res, or says why it could not:
// the store page's budget spent, the call timed out or failed, or the token
// was refused. The table options in res are never lost.
func (s *Service) askProvider(ctx context.Context, tenant shared.TenantID, req QuoteRequest, cep string, src quoteSource, res shipping.QuoteResult) shipping.QuoteResult {
	if req.Store && !s.d.Budget.Allow(ctx, tenant) {
		res.Provider = shipping.ProviderBusy
		return res
	}
	access, err := s.openToken(tenant, src.access, SlotAccess)
	if err != nil {
		res.Provider = shipping.ProviderUnavailable
		return res
	}
	callCtx, cancel := context.WithTimeout(ctx, s.quoteTimeout())
	defer cancel()
	opts, err := s.d.Provider.Calculate(callCtx, access, CalcInput{From: src.originCEP, To: cep, Parcels: req.Cart.Parcels, Declare: src.declare})
	switch {
	case err == nil:
		res.Options = append(res.Options, offered(opts)...)
		res.Provider = shipping.ProviderOK
	case errors.Is(err, ErrProviderUnauthorized):
		res.Provider = shipping.ProviderReconnect
		if !req.Store {
			s.markRefused(ctx)
		}
	default:
		res.Provider = shipping.ProviderUnavailable
	}
	return res
}

// offered keeps the options a quote may show: Melhor Envio's own, in BRL,
// with no Packed volumes (the packing is for the label and never leaves).
func offered(opts []shipping.Option) []shipping.Option {
	out := make([]shipping.Option, 0, len(opts))
	for _, o := range opts {
		if o.Source != shipping.SourceMelhorEnvio || o.Price.Currency() != shipping.Currency || o.Price.IsNegative() {
			continue
		}
		o.Packed = nil
		out = append(out, o)
	}
	return out
}

// cacheable says whether a result may be kept: one where Melhor Envio
// answered or was not asked at all, never one where it failed or was busy.
func cacheable(p shipping.ProviderState) bool {
	return p != shipping.ProviderUnavailable && p != shipping.ProviderBusy
}

func (s *Service) cachedQuote(ctx context.Context, key appshared.Key, keyErr error) (shipping.QuoteResult, bool) {
	if s.d.Cache == nil || keyErr != nil {
		return shipping.QuoteResult{}, false
	}
	var res shipping.QuoteResult
	ok, err := s.d.Cache.Get(ctx, key, &res)
	return res, err == nil && ok
}

func (s *Service) storeQuote(ctx context.Context, key appshared.Key, keyErr error, res shipping.QuoteResult) {
	if s.d.Cache == nil || keyErr != nil {
		return
	}
	_ = s.d.Cache.Set(ctx, key, res, QuoteTTL) // a cache that is down only costs another quote
}
