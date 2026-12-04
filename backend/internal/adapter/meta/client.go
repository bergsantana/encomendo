package meta

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
)

// Defaults for Options' zero values.
const (
	// DefaultTimeout bounds one attempt of one Graph call.
	DefaultTimeout = 10 * time.Second
	// DefaultRetryDelay is the wait before the one retry of a read.
	DefaultRetryDelay = 300 * time.Millisecond

	maxResponseBytes = 4 << 20
)

// SecretValue is a setting kept out of logs that can give its text to the
// one caller that needs it: config.Secret is one, and StaticSecret the plain
// one for tests and the dev fake. This package never prints it.
type SecretValue interface{ Value() string }

// StaticSecret is a SecretValue held as plain text, for tests and the dev
// fake, whose secrets are not secret. Production passes config.Secret.
type StaticSecret string

// Value returns the text.
func (s StaticSecret) Value() string { return string(s) }

// Options is how to reach Meta.
type Options struct {
	// GraphBaseURL is the Graph API's root, https://graph.facebook.com or
	// the dev fake, with no path. Calls go to {GraphBaseURL}/{APIVersion}.
	GraphBaseURL string
	// DialogBaseURL is where the Dono's browser is sent for the login,
	// https://www.facebook.com or the fake at an address the browser
	// reaches.
	DialogBaseURL string
	// APIVersion is the pinned Graph version, such as v27.0.
	APIVersion string
	// AppID and AppSecret are Encomendo's Meta app. The secret exchanges the
	// login's code and signs every call with a token (appsecret_proof).
	AppID     string
	AppSecret SecretValue
	// LoginConfigID is the Facebook Login for Business configuration
	// (config_id) that asks for the ads, Pages and leads permissions.
	LoginConfigID string
	// RedirectURL is the app's registered redirect_uri: ADMIN_ORIGIN plus
	// the callback path.
	RedirectURL string
	// HTTP is optional. Its own Timeout bounds one attempt; the default
	// client uses Timeout below.
	HTTP *http.Client
	// Timeout bounds one attempt when HTTP is nil; zero is DefaultTimeout.
	Timeout time.Duration
	// RetryDelay is the wait before the retry of a read; nil is
	// DefaultRetryDelay. A function returning 0 turns the wait off.
	RetryDelay func() time.Duration
	// Log receives one line per call: method, path, status and duration,
	// never a query, a body or a header, so never a token. Nil logs
	// nothing.
	Log *slog.Logger
}

// Client implements the appads ports on Meta's Graph API over HTTP: the
// Connector (phase 1), the Publisher, Reporter and Locator (phase 2), the
// LeadReader (phase 3) and the Conversions API (phase 4).
type Client struct {
	graph  *url.URL
	dialog *url.URL
	opts   Options
	http   *http.Client
	delay  func() time.Duration
	log    *slog.Logger
}

var (
	_ appads.Graph       = (*Client)(nil)
	_ appads.Conversions = (*Client)(nil)
)

// New builds a Client. It fails on a URL that is not http(s), or on a
// missing version, app id, login configuration or redirect URL.
func New(opts Options) (*Client, error) {
	graph, err := httpURL(opts.GraphBaseURL)
	if err != nil {
		return nil, fmt.Errorf("meta: GraphBaseURL: %w", err)
	}
	dialog, err := httpURL(opts.DialogBaseURL)
	if err != nil {
		return nil, fmt.Errorf("meta: DialogBaseURL: %w", err)
	}
	if opts.APIVersion == "" || opts.AppID == "" || opts.LoginConfigID == "" || opts.RedirectURL == "" {
		return nil, errors.New("meta: APIVersion, AppID, LoginConfigID and RedirectURL are required")
	}
	c := &Client{graph: graph, dialog: dialog, opts: opts, http: opts.HTTP, delay: opts.RetryDelay, log: opts.Log}
	if c.http == nil {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = DefaultTimeout
		}
		// Graph never redirects; following one would send a POST's form, the
		// app secret included, to wherever it points.
		c.http = &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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

// call describes one Graph request. read marks a call that changes nothing,
// and repeatable a write that leaves the same state however often it is
// sent (a status switch, a delete, an upload Meta names by its bytes): both
// may be sent twice. Any other write is sent once. idem, when set, goes as
// X-Client-Idempotent-Key, so Meta answers a retried create with the object
// the first try made. body, when set, is sent as JSON instead of form.
type call struct {
	method, path string
	query        url.Values
	form         url.Values
	body         any
	token        appads.Secret
	out          any
	read         bool
	repeatable   bool
	idem         appads.IdempotencyKey
}

// retryable reports whether c may be sent a second time after an outage.
func (c call) retryable() bool { return c.read || c.repeatable || c.idem != "" }

// do sends c. A read, or a create that carries its idempotency key, is
// retried once after an outage; any other write is sent once. Meta's rate
// limits (ErrMetaBusy) and refusals are never retried at once.
func (cl *Client) do(ctx context.Context, c call) error {
	err := cl.once(ctx, c)
	if err == nil || !c.retryable() || !errors.Is(err, appads.ErrMetaUnavailable) {
		return err
	}
	select {
	case <-ctx.Done():
		return err
	case <-time.After(cl.delay()):
	}
	return cl.once(ctx, c)
}

func (cl *Client) once(ctx context.Context, c call) error {
	req, err := cl.request(ctx, c)
	if err != nil {
		return err
	}
	start := time.Now()
	resp, err := cl.http.Do(req)
	if err != nil {
		cl.logCall(c, 0, start)
		// The *url.Error would quote the address; transportCause keeps only
		// its cause.
		return fmt.Errorf("meta %s %s: %w: %w", c.method, c.path, appads.ErrMetaUnavailable, transportCause(err))
	}
	defer func() { _ = resp.Body.Close() }() // the body is read in full or abandoned; nothing to report
	cl.logCall(c, resp.StatusCode, start)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("meta %s %s: %w: %w", c.method, c.path, appads.ErrMetaUnavailable, transportCause(err))
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return decodeBody(c, raw)
	}
	return statusError(c, resp.StatusCode, resp.Header, raw)
}

// request builds the HTTP request. The token goes in the Authorization
// header, never the address, and with it appsecret_proof, the HMAC of the
// token under the app secret, which Meta checks when the app requires it.
func (cl *Client) request(ctx context.Context, c call) (*http.Request, error) {
	u := *cl.graph
	// c.path holds escaped segments (an id goes through PathEscape), so it is
	// set as the raw path and decoded for Path; setting only Path would
	// escape a '%' a second time.
	u.RawPath = strings.TrimRight(cl.graph.EscapedPath(), "/") + "/" + cl.opts.APIVersion + c.path
	if p, err := url.PathUnescape(u.RawPath); err == nil {
		u.Path = p
	} else {
		u.Path, u.RawPath = u.RawPath, ""
	}
	q := url.Values{}
	for k, v := range c.query {
		q[k] = v
	}
	if !c.token.IsZero() {
		q.Set("appsecret_proof", cl.proof(c.token))
	}
	u.RawQuery = q.Encode()
	body, contentType, err := c.encode()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, c.method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("meta %s %s: build request: %w", c.method, c.path, err)
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if !c.token.IsZero() {
		req.Header.Set("Authorization", "Bearer "+c.token.Reveal())
	}
	if c.idem != "" {
		req.Header.Set("X-Client-Idempotent-Key", string(c.idem))
	}
	return req, nil
}

// encode returns the request's body and its content type: JSON for a body,
// a form for form values, nothing otherwise.
func (c call) encode() (io.Reader, string, error) {
	switch {
	case c.body != nil:
		raw, err := json.Marshal(c.body)
		if err != nil {
			return nil, "", fmt.Errorf("meta %s %s: write the body: %w", c.method, c.path, err)
		}
		return bytes.NewReader(raw), "application/json", nil
	case c.form != nil:
		return strings.NewReader(c.form.Encode()), "application/x-www-form-urlencoded", nil
	}
	return nil, "", nil
}

// proof is appsecret_proof: the hex HMAC-SHA256 of the token under the app
// secret.
func (cl *Client) proof(token appads.Secret) string {
	mac := hmac.New(sha256.New, []byte(secretText(cl.opts.AppSecret)))
	mac.Write([]byte(token.Reveal()))
	return hex.EncodeToString(mac.Sum(nil))
}

func (cl *Client) logCall(c call, status int, start time.Time) {
	cl.log.Debug("meta call", slog.String("method", c.method), slog.String("path", c.path),
		slog.Int("status", status), slog.Duration("took", time.Since(start)))
}

func decodeBody(c call, raw []byte) error {
	if c.out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, c.out); err != nil {
		// A 2xx that is not the JSON we expected, such as a proxy's page:
		// treated as an outage. The decoder's message is left out: it can
		// quote the body, which may hold a token.
		return fmt.Errorf("meta %s %s: %w: unreadable answer", c.method, c.path, appads.ErrMetaUnavailable)
	}
	return nil
}

// secretText reads a SecretValue that may be nil.
func secretText(s SecretValue) string {
	if s == nil {
		return ""
	}
	return s.Value()
}
