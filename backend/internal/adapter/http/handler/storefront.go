package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PhotoSigner signs a read of one stored photo (adapter/storage.S3).
type PhotoSigner interface {
	SignGet(ctx context.Context, key string, ttl time.Duration) (url string, expiresAt time.Time, err error)
}

// StoreDeps is what the store page handlers need.
type StoreDeps struct {
	UseCases   storefront.UseCases
	Limiter    ratelimit.Limiter
	Pseudonyms ratelimit.Pseudonyms
	Photos     PhotoSigner
	// ClientIP finds the client behind the proxies, as the per-IP limits
	// do: a measured order's Purchase carries it (ADR 0043, phase 4).
	ClientIP ratelimit.ClientIP
	Log      *slog.Logger
}

// Store serves /api/v1/store, the public store page, its checkout and the
// tracking page (ADR 0033). The router puts the store's Host resolution, the
// per-IP limits and the optional client bearer in front. Every answer is a
// closed StoreProblem on failure (respond.StoreError), and the answers that
// carry an order or a link are Cache-Control: no-store.
type Store struct {
	uc         storefront.UseCases
	limiter    ratelimit.Limiter
	pseudonyms ratelimit.Pseudonyms
	photos     PhotoSigner
	ip         ratelimit.ClientIP
	log        *slog.Logger
}

// NewStore returns the store page handlers, or an error when a dependency is
// missing: zero Pseudonyms would key every phone and client alike.
func NewStore(d StoreDeps) (*Store, error) {
	if d.UseCases == nil || d.Limiter == nil || d.Photos == nil || d.Log == nil || d.Pseudonyms.IsZero() {
		return nil, errors.New("handler: the store page handlers need use cases, a limiter, pseudonyms, a photo signer and a logger")
	}
	return &Store{uc: d.UseCases, limiter: d.Limiter, pseudonyms: d.Pseudonyms, photos: d.Photos, ip: d.ClientIP, log: d.Log}, nil
}

// storeReply writes err as a closed store problem, or status with body().
func (s *Store) storeReply(w http.ResponseWriter, r *http.Request, status int, err error, body func() any) {
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	respond.JSON(w, r, s.log, status, body())
}

// Page is GET /api/v1/store/page.
func (s *Store) Page(w http.ResponseWriter, r *http.Request) {
	v, err := s.uc.Page(r.Context())
	s.storeReply(w, r, http.StatusOK, err, func() any { return dto.NewStorePage(v) })
}

// Catalog is GET /api/v1/store/catalog: 404 store_not_published while the
// page is unpublished. fits keeps only what serves that "Serve em" value.
func (s *Store) Catalog(w http.ResponseWriter, r *http.Request) {
	var fits shared.AttributeValueID
	if raw := r.URL.Query().Get("fits"); raw != "" {
		id, err := shared.ParseID(raw)
		if err != nil {
			respond.StoreError(w, r, s.log, shared.NewValidationError(shared.FieldError{Field: "fits", Message: "Identificador inválido."}))
			return
		}
		fits = shared.AttributeValueID(id)
	}
	v, err := s.uc.Catalog(r.Context(), fits)
	s.storeReply(w, r, http.StatusOK, err, func() any { return dto.NewStoreCatalog(v) })
}

// Kit is GET /api/v1/store/kits/{kitId}. An id that is not one names no kit.
func (s *Store) Kit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "kitId")
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	v, err := s.uc.Kit(r.Context(), shared.KitID(id))
	s.storeReply(w, r, http.StatusOK, err, func() any { return dto.NewStoreKit(v) })
}

// Quote is POST /api/v1/store/quote: nothing is saved.
func (s *Store) Quote(w http.ResponseWriter, r *http.Request) {
	var req dto.StoreQuoteRequest
	if err := respond.Decode(w, r, &req, respond.DefaultMaxBodyBytes); err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	in, err := req.Input()
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	v, err := s.uc.Quote(r.Context(), in)
	s.storeReply(w, r, http.StatusOK, err, func() any { return dto.NewStoreQuote(v) })
}

// ShippingQuote is POST /api/v1/store/shipping/quote: the frete options of a
// cart for a CEP, in the client's words (ADR 0038). Nothing is saved, and the
// answer never says why Melhor Envio gave nothing, nor carries a package, an
// account or a cost. The per-IP limit ran in front; each store also has a
// budget of Melhor Envio quotes, after which only its table answers.
func (s *Store) ShippingQuote(w http.ResponseWriter, r *http.Request) {
	var req dto.StoreShippingQuoteRequest
	if err := respond.Decode(w, r, &req, respond.DefaultMaxBodyBytes); err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	in, err := req.Input()
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	v, err := s.uc.ShippingQuote(r.Context(), in)
	s.storeReply(w, r, http.StatusOK, err, func() any { return dto.NewStoreShippingQuote(v) })
}

// Place is POST /api/v1/store/orders ("Fazer pedido"): 201, also for a
// replay of the same Idempotency-Key and body, which has no tracking link.
// The per-IP limit ran in front; the per-phone one runs here, once the
// phone is known and well formed.
func (s *Store) Place(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	body, ok := readBody(w, r, s.log, respond.DefaultMaxBodyBytes)
	if !ok {
		return
	}
	// The client's CPF or CNPJ never enters the stored hash (ADR 0042).
	key, err := idempotencyKey(r, dto.StoreOrderHashBody(body))
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	var req dto.StoreOrderRequest
	if err := respond.Decode(w, r, &req, respond.DefaultMaxBodyBytes); err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	in, err := req.Input(key)
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	if !s.allowPhone(w, r, req.Phone()) {
		return
	}
	if in.Measurement != nil {
		// Read here and kept only in the queued Purchase, never on the order
		// (ADR 0043, phase 4).
		in.Measurement.UserAgent = r.UserAgent()
		if addr, ok := s.ip.Of(r); ok {
			in.Measurement.IP = addr.String()
		}
	}
	v, err := s.uc.Place(r.Context(), in)
	s.storeReply(w, r, http.StatusCreated, err, func() any { return dto.NewStorePlacedOrder(v) })
}

// allowPhone counts one order under the per-phone rule and answers 429 when
// it is used up. A phone that is not well formed is not counted: the use
// case refuses it, and it names no one.
func (s *Store) allowPhone(w http.ResponseWriter, r *http.Request, phone string) bool {
	phone = strings.TrimSpace(phone)
	if !shared.ValidWhatsAppPhone(phone) {
		return true
	}
	// The count is per store: a number spent on one store's page never
	// locks its owner out of another's (security review of 7.13). A try that
	// the quote check then refuses counts too: it is the cost of limiting
	// before the use case runs.
	rule := ratelimit.StoreOrderByPhone
	tenant := appshared.ScopeFrom(r.Context()).TenantID.String()
	ok, wait := s.limiter.Allow(r.Context(), rule.Key(s.pseudonyms.Phone(tenant+":"+phone)), rule.Limit, rule.Window)
	if !ok {
		respond.RateLimited(w, r, wait)
	}
	return ok
}

// clientAccountOf returns the client account of the caller, when the
// request carries a client principal (OptionalClient attached it).
func clientAccountOf(r *http.Request) (shared.ClientAccountID, bool) {
	p, ok := authz.PrincipalFrom(r.Context())
	if !ok || p.Audience() != shared.AudienceClient || p.ClientAccountID().IsZero() {
		return shared.ClientAccountID{}, false
	}
	return p.ClientAccountID(), true
}

// trackingToken reads the secret of the path. Whatever is wrong with it, its
// shape included, names no order: tracking_not_found, never a 400, so the
// answer tells a guesser nothing (ADR 0033).
func trackingToken(r *http.Request) (shared.Secret, error) {
	token, err := shared.ParseSecret(r.PathValue("token"))
	if err != nil {
		return shared.Secret{}, apporder.ErrTrackingNotFound
	}
	return token, nil
}

// Track is GET /api/v1/store/track/{token} ("Acompanhar pedido"). The token
// is a secret: it is never logged, and the page it comes with is
// Cache-Control: no-store.
func (s *Store) Track(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	token, err := trackingToken(r)
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	v, err := s.uc.Track(r.Context(), token)
	s.storeReply(w, r, http.StatusOK, err, func() any { return dto.StoreOrigins{}.NewStoreTracking(v) })
}

// Claim is POST /api/v1/store/track/{token}/claim ("Adicionar às minhas
// encomendas"). It needs a client bearer (401 without one, before the
// per-account limit counts anything) and answers 409 claimed_by_other when
// the order is in another account: the first claim wins (ADR 0033).
func (s *Store) Claim(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var body dto.EmptyRequest
	if err := respond.Decode(w, r, &body, respond.DefaultMaxBodyBytes); err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	account, ok := clientAccountOf(r)
	if !ok {
		respond.StoreError(w, r, s.log, shared.ErrUnauthenticated)
		return
	}
	rule := ratelimit.StoreClaimByClient
	if allowed, wait := s.limiter.Allow(r.Context(), rule.Key(s.pseudonyms.Client(account)), rule.Limit, rule.Window); !allowed {
		respond.RateLimited(w, r, wait)
		return
	}
	token, err := trackingToken(r)
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	v, err := s.uc.Claim(r.Context(), token)
	s.storeReply(w, r, http.StatusOK, err, func() any { return dto.ClaimResult{Result: v.Outcome} })
}
