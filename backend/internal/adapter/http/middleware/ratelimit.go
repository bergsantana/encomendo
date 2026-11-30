package middleware

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RateLimits applies per-IP rules (ADR 0021) and the per-principal ceilings
// of ADR 0034.
type RateLimits struct {
	limiter    ratelimit.Limiter
	ip         ratelimit.ClientIP
	pseudonyms ratelimit.Pseudonyms
	log        *slog.Logger
	// warnPrivate logs once when a client resolves to a private address.
	warnPrivate bool
	warnOnce    sync.Once
}

// NewRateLimits returns the per-IP limits that count with limiter, find the
// client with ip, and key it by its pseudonym.
func NewRateLimits(limiter ratelimit.Limiter, ip ratelimit.ClientIP, pseudonyms ratelimit.Pseudonyms, log *slog.Logger) *RateLimits {
	return &RateLimits{limiter: limiter, ip: ip, pseudonyms: pseudonyms, log: log}
}

// WarnOnPrivateClients makes the limits log a warning, once, when a client
// resolves to a private, loopback or link-local address. A real client in
// production never has one, so it means something on the way collapses
// clients onto one address, such as Docker's bridge gateway handing Caddy
// every IPv6 client, and one key would limit all of them (ADR 0021).
// Development stacks reach the API from such addresses, so they leave it
// off.
func (l *RateLimits) WarnOnPrivateClients() *RateLimits {
	l.warnPrivate = true
	return l
}

// ByIP returns the middleware that counts each request under rule, keyed
// on the client's address behind the proxies, and answers 429 rate_limited
// with Retry-After once the rule is used up (ADRs 0013 and 0021). It runs
// before the body is read. On /auth routes it must run after the
// cross-origin check, so a cross-site page cannot spend its visitors'
// budgets. A request whose peer address cannot be read is let through and
// logged: net/http always sets it, so only a misused handler gets there.
func (l *RateLimits) ByIP(rule ratelimit.Rule) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ok, wait := l.countIP(r, rule); !ok {
				respond.RateLimited(w, r, wait)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// countIP counts one attempt of r under rule and reports whether it is
// allowed, and if not, how long until it would be.
func (l *RateLimits) countIP(r *http.Request, rule ratelimit.Rule) (ok bool, wait time.Duration) {
	addr, found := l.ip.Of(r)
	if !found {
		l.log.ErrorContext(r.Context(), "rate limit skipped: no client address", "rule", rule.Name)
		return true, 0
	}
	if l.warnPrivate && (addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast()) {
		l.warnOnce.Do(func() {
			l.log.WarnContext(r.Context(), "a client resolved to a private address: clients may share one rate-limit key; check TRUSTED_PROXIES and the proxies' X-Forwarded-For")
		})
	}
	key := rule.Key(l.pseudonyms.IP(ratelimit.ValueOf(addr)))
	return l.limiter.Allow(r.Context(), key, rule.Limit, rule.Window)
}

// ByIPOnRefusal returns authn wrapped in a per-IP rule that counts only the
// requests authn refuses (ADR 0034). It runs authn first:
//   - a request authn lets through reaches the next handler and is never
//     counted, so signed-in staff are limited by their principal alone, and
//     a website or a stranger behind the same NAT cannot lock a shop out;
//   - a request authn refuses with 401 (a missing, malformed, forged,
//     wrong-audience or denylisted token) is counted against the client's
//     address; once the rule is used up, the answer is 429 rate_limited with
//     Retry-After in place of the 401, and a refused count never extends the
//     block (ADR 0021);
//   - a token that is genuine but expired (appidentity.ErrAccessTokenExpired,
//     which authn reports through the request's context) is never counted
//     and always gets its 401: the web client refreshes only after a 401, so
//     a 429 would end a live session because someone else spent the budget;
//   - any other refusal, such as 503 when the denylist cannot be read, is
//     answered as authn made it and is not counted.
//
// There is no uncounted peek at the budget, so authn runs on every request,
// including those from an address past its limit. That costs one signature
// check (bounded by auth.MaxTokenLength), and it is what lets a valid token
// through while a stranger's budget is spent. authn's refusal is held in
// memory and either replaced or replayed; the next handler's answer is
// never held, so a 401 from the handler itself is not a refusal and is not
// counted.
func (l *RateLimits) ByIPOnRefusal(rule ratelimit.Rule, authn Middleware) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			passed := false
			through := http.HandlerFunc(func(_ http.ResponseWriter, ar *http.Request) {
				passed = true
				next.ServeHTTP(w, ar)
			})
			held := &heldResponse{header: http.Header{}}
			note := &expiryNote{}
			authn(through).ServeHTTP(held, r.WithContext(context.WithValue(r.Context(), expiryNoteKey{}, note)))
			if passed {
				return
			}
			if held.status == http.StatusUnauthorized && !note.expired {
				if ok, wait := l.countIP(r, rule); !ok {
					respond.RateLimited(w, r, wait)
					return
				}
			}
			held.replay(w)
		})
	}
}

// expiryNote is how authn tells ByIPOnRefusal that the token it refused was
// genuine and only expired. It travels in the request's context, so no
// header or body parse is needed and nothing reaches the client.
type expiryNote struct{ expired bool }

type expiryNoteKey struct{}

// noteExpired records, if a ByIPOnRefusal wraps the request, that the token
// authn refused was expired and no more.
func noteExpired(ctx context.Context) {
	if n, ok := ctx.Value(expiryNoteKey{}).(*expiryNote); ok {
		n.expired = true
	}
}

// heldResponse keeps authn's refusal in memory so it can be replayed or
// dropped. Headers authn sets before passing a request on are dropped with
// it (it sets none today), and it has no Unwrap, so no Flusher or Hijacker
// reaches authn: both are fine for the small refusals it holds, and the
// next handler writes to the real writer.
type heldResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (h *heldResponse) Header() http.Header { return h.header }

func (h *heldResponse) WriteHeader(code int) {
	if h.status == 0 {
		h.status = code
	}
}

func (h *heldResponse) Write(b []byte) (int, error) {
	h.WriteHeader(http.StatusOK)
	return h.body.Write(b)
}

// replay sends the held answer to w.
func (h *heldResponse) replay(w http.ResponseWriter) {
	maps.Copy(w.Header(), h.header)
	if h.status != 0 {
		w.WriteHeader(h.status)
	}
	// The status line is sent; a failed write means the client left.
	_, _ = w.Write(h.body.Bytes())
}

// errNoPrincipal means ByPrincipal ran with no principal in the context or
// with a rule of the wrong kind for it: authn is missing in front of it.
var errNoPrincipal = errors.New("middleware: ByPrincipal must run behind authn, with a rule of the principal's kind")

// ByPrincipal returns the middleware that counts each request under read,
// for GET and HEAD, or under write, for every other method, keyed on the
// authenticated principal: the staff user (ratelimit.KindUser) or the client
// account (ratelimit.KindClient). It answers 429 rate_limited with
// Retry-After once the rule is used up. It must run after authn and before
// anything that reads the store or the body (ADR 0034). Without a principal,
// or with a rule whose kind does not fit it, it answers 500 and logs, since
// that is a wiring bug. A count Redis cannot make lets the request through
// (ADR 0021).
func (l *RateLimits) ByPrincipal(read, write ratelimit.Rule) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rule := write
			if ratelimit.ReadMethod(r.Method) {
				rule = read
			}
			value, ok := l.principalValue(r, rule)
			if !ok {
				respond.Error(w, r, l.log, errNoPrincipal)
				return
			}
			if ok, wait := l.limiter.Allow(r.Context(), rule.Key(value), rule.Limit, rule.Window); !ok {
				respond.RateLimited(w, r, wait)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// principalValue is the value of rule's key for r's principal. A staff
// user's id is no secret and is keyed as the per-user rules of the handlers
// are; a client account is pseudonymised (ADR 0021).
func (l *RateLimits) principalValue(r *http.Request, rule ratelimit.Rule) (string, bool) {
	p, ok := authz.PrincipalFrom(r.Context())
	if !ok {
		return "", false
	}
	switch {
	case p.Audience() == shared.AudienceBackoffice && rule.Kind == ratelimit.KindUser:
		return p.UserID().String(), true
	case p.Audience() == shared.AudienceClient && rule.Kind == ratelimit.KindClient:
		return l.pseudonyms.Client(p.ClientAccountID()), true
	}
	return "", false
}
