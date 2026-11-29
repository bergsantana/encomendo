package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

// ClientAuthDeps is what the /auth/client handlers need.
type ClientAuthDeps struct {
	UseCases   appidentity.ClientUseCases
	Limiter    ratelimit.Limiter
	Pseudonyms ratelimit.Pseudonyms
	// ClientIP finds the caller behind the proxies, for the per-IP
	// wrong-code budget of VerifyEmailCode (ADR 0033).
	ClientIP ratelimit.ClientIP
	Cookie   ClientCookie
	// Google turns "Continuar com o Google" on; a local stack without
	// GOOGLE_CLIENT_ID leaves it off, and its routes are not served.
	Google bool
	Log    *slog.Logger
}

// ClientAuth serves /auth/client/*: client sign-in by emailed code and by
// Google, and client sessions (ADR 0033). The router puts the origin check,
// the deadline and the per-IP limits in front; the per-email limit of the
// code check runs here, after decoding, and the per-email send limit in
// the use case, so it is never counted twice (ADR 0021). Every answer is
// Cache-Control: no-store and, on failure, a closed StoreProblem.
type ClientAuth struct {
	uc         appidentity.ClientUseCases
	limiter    ratelimit.Limiter
	pseudonyms ratelimit.Pseudonyms
	ip         ratelimit.ClientIP
	cookie     ClientCookie
	google     bool
	log        *slog.Logger
}

// NewClientAuth returns the /auth/client handlers. It returns an error
// when a dependency is missing: zero Pseudonyms would key every email and
// address alike, and a zero cookie would end every client session.
func NewClientAuth(d ClientAuthDeps) (*ClientAuth, error) {
	if d.UseCases == nil || d.Limiter == nil || d.Log == nil || d.Pseudonyms.IsZero() || d.Cookie.IsZero() {
		return nil, errors.New("handler: the /auth/client handlers need use cases, a limiter, pseudonyms, the client cookie and a logger")
	}
	return &ClientAuth{
		uc: d.UseCases, limiter: d.Limiter, pseudonyms: d.Pseudonyms, ip: d.ClientIP,
		cookie: d.Cookie, google: d.Google, log: d.Log,
	}, nil
}

// GoogleEnabled reports whether the Google routes are served.
func (c *ClientAuth) GoogleEnabled() bool { return c.google }

// errNoClientAddress is a request whose peer address cannot be read, which
// net/http never gives a real one. Refused, because every such caller
// would share one wrong-code budget.
var errNoClientAddress = errors.New("handler: no client address for the sign-in code budget")

// RequestEmailCode is POST /auth/client/email-code ("Receber código"):
// 202 for every valid email, with or without an account.
func (c *ClientAuth) RequestEmailCode(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in dto.ClientEmailCodeRequest
	if !c.decode(w, r, &in) {
		return
	}
	if err := c.uc.RequestEmailCode(r.Context(), appidentity.EmailCodeInput{Email: in.Email}); err != nil {
		respond.StoreError(w, r, c.log, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// VerifyEmailCode is POST /auth/client/email-code/verify ("Entrar"): a
// client session, and the Google account linked when googleLink came.
func (c *ClientAuth) VerifyEmailCode(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in dto.ClientVerifyCodeRequest
	if !c.decode(w, r, &in) || !c.allowEmail(w, r, ratelimit.ClientEmailCodeVerifyByEmail, in.Email) {
		return
	}
	addr := c.ip.Value(r)
	if addr == "" {
		respond.StoreError(w, r, c.log, errNoClientAddress)
		return
	}
	s, err := c.uc.VerifyEmailCode(r.Context(), appidentity.VerifyCodeInput{
		Email: in.Email, Code: in.Code, GoogleLink: in.GoogleLink, ClientIP: c.pseudonyms.IP(addr),
	})
	c.session(w, r, s, err)
}

// GoogleNonce is POST /auth/client/google/nonce: a single-use nonce for
// Google Identity Services.
func (c *ClientAuth) GoogleNonce(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in dto.EmptyRequest
	if !c.decode(w, r, &in) {
		return
	}
	nonce, err := c.uc.GoogleNonce(r.Context())
	if err != nil {
		respond.StoreError(w, r, c.log, err)
		return
	}
	respond.JSON(w, r, c.log, http.StatusOK, dto.GoogleNonce{Nonce: nonce})
}

// LoginWithGoogle is POST /auth/client/google ("Continuar com o Google"):
// a client session, or 409 google_needs_email_code with the googleLink.
func (c *ClientAuth) LoginWithGoogle(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in dto.ClientGoogleRequest
	if !c.decode(w, r, &in) {
		return
	}
	s, err := c.uc.LoginWithGoogle(r.Context(), appidentity.GoogleInput{IDToken: in.IDToken, Nonce: in.Nonce})
	c.session(w, r, s, err)
}

// Refresh is POST /auth/client/refresh: the client cookie traded for a new
// client session. No cookie, more than one, and any token the use case
// refuses (a staff one included) are 401; a failure behind it is a 5xx,
// never a 401 (ADR 0013).
func (c *ClientAuth) Refresh(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in dto.EmptyRequest
	if !c.decode(w, r, &in) {
		return
	}
	token, err := c.cookie.one(r)
	if err != nil {
		respond.StoreError(w, r, c.log, err)
		return
	}
	s, err := c.uc.RefreshClient(r.Context(), appidentity.RefreshInput{RefreshToken: token})
	c.session(w, r, s, err)
}

// LogOut is POST /auth/client/logout ("Sair"): it revokes the family of
// every client cookie the call presents, since logout must always work and
// a planted token is only the planter's own session, and answers 204 for
// any cookie or none. The cookie is cleared only once every revoke has
// succeeded, so after a store failure the client can retry.
func (c *ClientAuth) LogOut(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in dto.EmptyRequest
	if !c.decode(w, r, &in) {
		return
	}
	for _, token := range logoutTokens(c.cookie.values(r)) {
		if err := r.Context().Err(); err != nil {
			respond.StoreError(w, r, c.log, err)
			return
		}
		if err := c.uc.LogoutClient(r.Context(), token); err != nil {
			respond.StoreError(w, r, c.log, err)
			return
		}
	}
	c.cookie.clear(w)
	w.WriteHeader(http.StatusNoContent)
}

// decode reads the body into dst, writing the error and returning false
// on bad input.
func (c *ClientAuth) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := respond.Decode(w, r, dst, respond.DefaultMaxBodyBytes); err != nil {
		respond.StoreError(w, r, c.log, err)
		return false
	}
	return true
}

// allowEmail counts the call under rule for email and answers 429 when the
// rule is used up (ADR 0021). An email that does not parse is not counted:
// the use case refuses it before any attempt is spent.
func (c *ClientAuth) allowEmail(w http.ResponseWriter, r *http.Request, rule ratelimit.Rule, raw string) bool {
	email, err := identity.ParseClientEmail(raw)
	if err != nil {
		return true
	}
	ok, wait := c.limiter.Allow(r.Context(), rule.Key(c.pseudonyms.Email(email)), rule.Limit, rule.Window)
	if !ok {
		respond.RateLimited(w, r, wait)
	}
	return ok
}

// session answers a call that starts or renews a client session: the
// refresh token goes back only as the client cookie, never in the body.
func (c *ClientAuth) session(w http.ResponseWriter, r *http.Request, s appidentity.ClientSession, err error) {
	if err != nil {
		respond.StoreError(w, r, c.log, err)
		return
	}
	c.cookie.set(w, s.Refresh.Reveal(), s.RefreshExpiresAt)
	respond.JSON(w, r, c.log, http.StatusOK, dto.NewClientSession(s))
}

// noStore keeps every answer of a client sign-in route out of any cache on
// the way: sessions, nonces and refusals alike.
func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }
