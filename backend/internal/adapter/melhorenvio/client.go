package melhorenvio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
)

// AppName starts the User-Agent Melhor Envio requires from every app:
// "Encomendo (contact@example.com)".
const AppName = "Encomendo"

// Defaults for Options' zero values.
const (
	// DefaultTimeout bounds one attempt. A quote is bounded tighter by the
	// context the app gives it (3 s).
	DefaultTimeout = 10 * time.Second
	// DefaultRetryDelay is the wait before the one retry of a read.
	DefaultRetryDelay = 200 * time.Millisecond

	maxResponseBytes = 4 << 20
)

// SecretValue is a setting kept out of logs that can give its text to the
// one caller that needs it: config.Secret is one, and StaticSecret is the
// plain one for tests and the dev fake. This package never prints it.
type SecretValue interface{ Value() string }

// StaticSecret is a SecretValue held as plain text, for tests and the dev
// fake, whose secrets are not secret. Production passes config.Secret.
type StaticSecret string

// Value returns the text.
func (s StaticSecret) Value() string { return string(s) }

// Options is how to reach Melhor Envio.
type Options struct {
	// BaseURL is the host, such as https://sandbox.melhorenvio.com.br, with
	// no path and no trailing slash. The API is under /api/v2 and OAuth
	// under /oauth.
	BaseURL string
	// AuthorizeBaseURL is where the owner's browser is sent to authorize.
	// Empty is BaseURL; the dev fake needs another, since the browser and the
	// API reach it at different addresses.
	AuthorizeBaseURL string
	// ClientID and ClientSecret are the app's credentials. The secret also
	// keys the webhook's HMAC.
	ClientID     string
	ClientSecret SecretValue
	// RedirectURL is the app's registered redirect_uri.
	RedirectURL string
	// Contact is the email Melhor Envio may reach the app's owner at, sent in
	// the User-Agent.
	Contact string
	// HTTP is optional. Its own Timeout bounds one attempt; the default
	// client uses Timeout below.
	HTTP *http.Client
	// Timeout bounds one attempt when HTTP is nil; zero is DefaultTimeout.
	Timeout time.Duration
	// RetryDelay is the wait before the retry of a read; nil is
	// DefaultRetryDelay. A function returning 0 turns the wait off.
	RetryDelay func() time.Duration
	// Log receives one line per call: method, path, status and duration,
	// never a body or a header. Nil logs nothing.
	Log *slog.Logger
}

// Client implements appshipping.Provider on Melhor Envio's HTTP API.
type Client struct {
	base      *url.URL
	authorize *url.URL
	opts      Options
	http      *http.Client
	ua        string
	delay     func() time.Duration
	log       *slog.Logger
}

var _ appshipping.Provider = (*Client)(nil)

// New builds a Client. It fails only on a URL that is not http(s), or on a
// missing client id or redirect URL.
func New(opts Options) (*Client, error) {
	base, err := httpURL(opts.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("melhorenvio: BaseURL: %w", err)
	}
	authorize := base
	if opts.AuthorizeBaseURL != "" {
		if authorize, err = httpURL(opts.AuthorizeBaseURL); err != nil {
			return nil, fmt.Errorf("melhorenvio: AuthorizeBaseURL: %w", err)
		}
	}
	if opts.ClientID == "" || opts.RedirectURL == "" {
		return nil, errors.New("melhorenvio: ClientID and RedirectURL are required")
	}
	c := &Client{base: base, authorize: authorize, opts: opts, http: opts.HTTP, delay: opts.RetryDelay, log: opts.Log}
	c.ua = AppName + " (" + opts.Contact + ")"
	if c.http == nil {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = DefaultTimeout
		}
		c.http = &http.Client{Timeout: timeout}
	}
	if c.delay == nil {
		c.delay = func() time.Duration { return DefaultRetryDelay }
	}
	if c.log == nil {
		c.log = slog.New(slog.DiscardHandler)
	}
	return c, nil
}

func httpURL(s string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(s, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("must be an http(s) URL")
	}
	return u, nil
}

// operation names the few calls whose failures are read specially.
type operation int

const (
	opOther operation = iota
	opCheckout
)

// call describes one request. read marks a call that changes nothing, so it
// may be sent twice; a write is sent once.
type call struct {
	method, path string
	query        url.Values
	token        appshipping.Secret
	body         any
	out          any
	read         bool
	op           operation
}

// do sends c. A read is retried once after an outage that is not a 429.
func (cl *Client) do(ctx context.Context, c call) error {
	err := cl.once(ctx, c)
	if err == nil || !c.read || !errors.Is(err, appshipping.ErrProviderUnavailable) || errors.Is(err, errRateLimited) {
		return err
	}
	select {
	case <-ctx.Done():
		return err
	case <-time.After(cl.delay()):
	}
	return cl.once(ctx, c)
}

// errRateLimited marks a 429: an outage that is not retried at once.
var errRateLimited = errors.New("rate limited")

func (cl *Client) once(ctx context.Context, c call) error {
	req, err := cl.request(ctx, c)
	if err != nil {
		return err
	}
	start := time.Now()
	resp, err := cl.http.Do(req)
	if err != nil {
		cl.logCall(c, 0, start)
		return fmt.Errorf("melhorenvio %s %s: %w: %w", c.method, c.path, appshipping.ErrProviderUnavailable, transportCause(err))
	}
	defer func() { _ = resp.Body.Close() }() // the body is read in full or abandoned; nothing to report
	cl.logCall(c, resp.StatusCode, start)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("melhorenvio %s %s: %w: %w", c.method, c.path, appshipping.ErrProviderUnavailable, transportCause(err))
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return decodeBody(c, raw)
	}
	err = statusError(c, resp.StatusCode, raw)
	if resp.StatusCode == http.StatusTooManyRequests {
		err = fmt.Errorf("%w: %w", err, errRateLimited)
	}
	return err
}

func (cl *Client) request(ctx context.Context, c call) (*http.Request, error) {
	u := *cl.base
	// c.path holds escaped segments (a label id goes through PathEscape), so
	// it is set as the raw path and decoded for Path; setting only Path would
	// escape the '%' a second time.
	u.RawPath = strings.TrimRight(cl.base.EscapedPath(), "/") + c.path
	if p, err := url.PathUnescape(u.RawPath); err == nil {
		u.Path = p
	} else {
		u.Path, u.RawPath = u.RawPath, ""
	}
	if c.query != nil {
		u.RawQuery = c.query.Encode()
	}
	var body io.Reader
	if c.body != nil {
		b, err := json.Marshal(c.body)
		if err != nil {
			return nil, fmt.Errorf("melhorenvio %s %s: encode request: %w", c.method, c.path, err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, c.method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("melhorenvio %s %s: build request: %w", c.method, c.path, err)
	}
	req.Header.Set("User-Agent", cl.ua)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if !c.token.IsZero() {
		req.Header.Set("Authorization", "Bearer "+c.token.Reveal())
	}
	return req, nil
}

func (cl *Client) logCall(c call, status int, start time.Time) {
	cl.log.Debug("melhorenvio call", slog.String("method", c.method), slog.String("path", c.path),
		slog.Int("status", status), slog.Duration("took", time.Since(start)))
}

func decodeBody(c call, raw []byte) error {
	if c.out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, c.out); err != nil {
		// A 2xx that is not the JSON we expected, such as a proxy's page:
		// treated as an outage, since we cannot say what happened. The
		// decoder's own message is left out: it can quote the body.
		return fmt.Errorf("melhorenvio %s %s: %w: unreadable answer", c.method, c.path, appshipping.ErrProviderUnavailable)
	}
	return nil
}
