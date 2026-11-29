package middleware

import (
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// contaLabel is the client account page's host label: conta.{base}, where
// "Continuar com o Google" lives (ADR 0033). It is a reserved slug, so no
// store ever takes it.
const contaLabel = "conta"

// StoreHosts knows the hosts the public store page and client routes are
// called on (ADR 0033): a store host, exactly one label under the base
// domain that is a valid, unreserved slug; and the client account page,
// conta.{base}. It reads nothing from the database: whether a store has the
// slug is the StoreResolver's answer.
type StoreHosts struct {
	base   string
	scheme string
	slugs  tenancy.SlugPolicy
}

// NewStoreHosts returns the hosts under baseDomain (config.Origins.BaseDomain),
// served over https when https is set and plain http otherwise (a local
// stack only), with slugs refusing the reserved labels and the configured
// admin and API hosts' labels. It returns an error for a base domain that is
// empty, not lower case, or carries a port or a leading or trailing dot.
func NewStoreHosts(baseDomain string, https bool, slugs tenancy.SlugPolicy) (StoreHosts, error) {
	if err := CheckBaseDomain(baseDomain); err != nil {
		return StoreHosts{}, err
	}
	scheme := "http"
	if https {
		scheme = "https"
	}
	return StoreHosts{base: baseDomain, scheme: scheme, slugs: slugs}, nil
}

// CheckBaseDomain returns an error unless baseDomain is a domain as
// config.Origins.BaseDomain holds it: not empty, lower case, with no port,
// path, space or leading or trailing dot. The store hosts and the client
// cookie's Domain both rest on it.
func CheckBaseDomain(baseDomain string) error {
	if baseDomain == "" || baseDomain != strings.ToLower(baseDomain) || strings.ContainsAny(baseDomain, ":/[]; ") ||
		strings.HasPrefix(baseDomain, ".") || strings.HasSuffix(baseDomain, ".") {
		return errors.New("middleware: the base domain must be a lower-case domain such as encomendo.com.br")
	}
	return nil
}

// IsZero reports whether h is the zero StoreHosts, which knows no host.
func (h StoreHosts) IsZero() bool { return h.base == "" }

// Slug returns the store slug a Host header names, and false when it names
// none: not exactly one label under the base domain (the base itself, a
// nested host and another domain included), a reserved label such as conta
// or admin, or a label that is not a slug. The port is ignored and the name
// compared in lower case, as DNS does.
func (h StoreHosts) Slug(hostHeader string) (tenancy.Slug, bool) {
	name, _, ok := splitHost(hostHeader)
	if !ok {
		return tenancy.Slug{}, false
	}
	label, rest, found := strings.Cut(name, ".")
	if !found || rest != h.base {
		return tenancy.Slug{}, false
	}
	slug, err := h.slugs.Parse(label)
	if err != nil {
		return tenancy.Slug{}, false
	}
	return slug, true
}

// IsConta reports whether a Host header names conta.{base}.
func (h StoreHosts) IsConta(hostHeader string) bool {
	name, _, ok := splitHost(hostHeader)
	return ok && name == contaLabel+"."+h.base
}

// isOwnOrigin reports whether origin is the origin of the page on
// hostHeader: the store hosts' scheme and the same name. Over https the
// origin carries no port, which is how browsers write the default one (the
// configuration refuses an https store template with a port). Over plain
// http (a local stack only) its port must be the Host's, unless a proxy
// dropped the Host's port (nginx's $host does), and then any port passes:
// accepted for local stacks, where the name and scheme still tie it to the
// host.
func (h StoreHosts) isOwnOrigin(origin, hostHeader string) bool {
	if !browserOrigin(origin) {
		return false
	}
	u, err := url.Parse(origin)
	name, port, ok := splitHost(hostHeader)
	if err != nil || !ok || u.Scheme != h.scheme || u.Hostname() != name {
		return false
	}
	if h.scheme == "https" {
		return u.Port() == ""
	}
	return port == "" || u.Port() == port
}

// splitHost returns the lower-cased name and the port of a Host header, and
// false for an empty one or an IP literal in brackets, which never names a
// store.
func splitHost(hostHeader string) (name, port string, ok bool) {
	h := strings.ToLower(hostHeader)
	if strings.Contains(h, "[") {
		return "", "", false
	}
	if strings.Contains(h, ":") {
		var err error
		if h, port, err = net.SplitHostPort(h); err != nil {
			return "", "", false
		}
	}
	return h, port, h != ""
}
