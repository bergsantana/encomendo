package asaas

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
	"regexp"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// UserAgent is sent on every call: Asaas requires one from accounts created
// after 2024-06-13. It names the product and nothing about the host or the
// store.
const UserAgent = "Encomendo/1.0"

// Defaults for Config's zero values.
const (
	// DefaultReadTimeout bounds one read attempt.
	DefaultReadTimeout = 15 * time.Second
	// DefaultWriteTimeout bounds a write. Asaas advises 60 s for payments
	// and installments (docs/plans/m10-asaas-api-notes.md, items 6 and 8).
	DefaultWriteTimeout = 60 * time.Second
	// DefaultReadAttempts is how many times a read is sent, the first
	// included.
	DefaultReadAttempts = 3

	maxResponseBytes = 1 << 20
)

// Config is how to reach Asaas.
type Config struct {
	// BaseURL is Asaas's API root with its version, such as
	// https://api-sandbox.asaas.com/v3, without a trailing slash.
	BaseURL string
	// ParentKey is Encomendo's own key, used only to open subaccounts.
	ParentKey charge.Secret
	// HTTPClient is optional; its own Timeout is ignored, the per-call
	// timeouts below apply.
	HTTPClient *http.Client
	// ReadTimeout and WriteTimeout bound one attempt; zero values are the
	// Default constants.
	ReadTimeout, WriteTimeout time.Duration
	// ReadAttempts is how many times a read is sent; zero is
	// DefaultReadAttempts, and 1 turns retries off. Writes are never retried.
	ReadAttempts int
	// RetryDelay is the wait before attempt n+1 of a read; nil is 250 ms × n.
	RetryDelay func(attempt int) time.Duration
	// Now is the clock the due date and the fee discounts read; nil is time.Now.
	Now func() time.Time
	// Log receives one line per call: method, path, status and duration,
	// never a body or a header. Nil logs nothing.
	Log *slog.Logger
}

// Client implements charge.Provider on Asaas's HTTP API.
type Client struct {
	base       *url.URL
	parentKey  charge.Secret
	http       *http.Client
	readTO     time.Duration
	writeTO    time.Duration
	attempts   int
	retryDelay func(int) time.Duration
	now        func() time.Time
	log        *slog.Logger
}

var _ charge.Provider = (*Client)(nil)

// New builds a Client. It fails only on a BaseURL that is not an http(s) URL.
func New(cfg Config) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(cfg.BaseURL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("asaas: BaseURL must be an http(s) URL")
	}
	c := &Client{
		base: u, parentKey: cfg.ParentKey, http: cfg.HTTPClient,
		readTO: cfg.ReadTimeout, writeTO: cfg.WriteTimeout, attempts: cfg.ReadAttempts,
		retryDelay: cfg.RetryDelay, now: cfg.Now, log: cfg.Log,
	}
	if c.http == nil {
		c.http = &http.Client{}
	}
	if c.readTO <= 0 {
		c.readTO = DefaultReadTimeout
	}
	if c.writeTO <= 0 {
		c.writeTO = DefaultWriteTimeout
	}
	if c.attempts <= 0 {
		c.attempts = DefaultReadAttempts
	}
	if c.retryDelay == nil {
		c.retryDelay = func(n int) time.Duration { return time.Duration(n) * 250 * time.Millisecond }
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.log == nil {
		c.log = slog.New(slog.DiscardHandler)
	}
	return c, nil
}

// call describes one request. A nil body sends none (a GET must not carry
// one: Asaas answers 403).
type call struct {
	method, path string
	query        url.Values
	key          charge.Secret
	body         any
	out          any
}

// do sends c. Reads are retried on an outage; writes never are.
func (cl *Client) do(ctx context.Context, c call) error {
	read := c.method == http.MethodGet
	attempts := 1
	if read {
		attempts = cl.attempts
	}
	var err error
	for n := 1; n <= attempts; n++ {
		err = cl.once(ctx, c, read)
		if err == nil || !errors.Is(err, charge.ErrProviderUnavailable) || errors.Is(err, errRateLimited) || n == attempts {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(cl.retryDelay(n)):
		}
	}
	return err
}

// errRateLimited marks a 429, which is an outage that is not retried at
// once: Asaas asks callers to back off.
var errRateLimited = errors.New("rate limited")

func (cl *Client) once(ctx context.Context, c call, read bool) error {
	timeout := cl.writeTO
	if read {
		timeout = cl.readTO
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := cl.request(ctx, c)
	if err != nil {
		return err
	}
	start := time.Now()
	resp, err := cl.http.Do(req)
	if err != nil {
		cl.logCall(c, 0, start)
		return fmt.Errorf("asaas %s %s: %w: %w", c.method, c.path, charge.ErrProviderUnavailable, transportCause(err))
	}
	defer func() { _ = resp.Body.Close() }() // the body is read in full or abandoned; nothing to report
	cl.logCall(c, resp.StatusCode, start)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("asaas %s %s: %w: %w", c.method, c.path, charge.ErrProviderUnavailable, transportCause(err))
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return decodeBody(c, raw)
	}
	return statusError(c, resp.StatusCode, raw)
}

func (cl *Client) request(ctx context.Context, c call) (*http.Request, error) {
	u := *cl.base
	u.Path = strings.TrimRight(u.Path, "/") + c.path
	if c.query != nil {
		u.RawQuery = c.query.Encode()
	}
	var body io.Reader
	if c.body != nil {
		b, err := json.Marshal(c.body)
		if err != nil {
			return nil, fmt.Errorf("asaas %s %s: encode request: %w", c.method, c.path, err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, c.method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("asaas %s %s: build request: %w", c.method, c.path, err)
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")
	if c.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	key := c.key
	if key.IsZero() {
		key = cl.parentKey
	}
	req.Header.Set("access_token", key.Reveal())
	return req, nil
}

// transportCause drops the *url.Error wrapper, whose text carries the full
// URL, and keeps the cause: a timeout, a refused connection.
func transportCause(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func (cl *Client) logCall(c call, status int, start time.Time) {
	cl.log.Debug("asaas call", slog.String("method", c.method), slog.String("path", c.path),
		slog.Int("status", status), slog.Duration("took", time.Since(start)))
}

func decodeBody(c call, raw []byte) error {
	if c.out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, c.out); err != nil {
		// A 2xx that is not the JSON we expected, such as a proxy's page:
		// treated as an outage, since we cannot say what happened.
		return fmt.Errorf("asaas %s %s: %w: unreadable answer: %w", c.method, c.path, charge.ErrProviderUnavailable, errors.Unwrap(err))
	}
	return nil
}

// apiErrorItem is one entry of Asaas's errors array.
type apiErrorItem struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

type apiErrors struct {
	Errors []apiErrorItem `json:"errors"`
}

// statusError maps a non-2xx answer to a charge sentinel.
func statusError(c call, status int, raw []byte) error {
	where := fmt.Sprintf("asaas %s %s: HTTP %d", c.method, c.path, status)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%s: %w", where, charge.ErrProviderUnauthorized)
	case status == http.StatusNotFound:
		return fmt.Errorf("%s: %w", where, charge.ErrNotFound)
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("%s: %w: %w", where, charge.ErrProviderUnavailable, errRateLimited)
	case status >= 500:
		return fmt.Errorf("%s: %w", where, charge.ErrProviderUnavailable)
	}
	items := parseErrors(raw)
	return fmt.Errorf("%s: %w", where, &charge.RefusedError{Reasons: reasonsOf(items), Codes: codesOf(items)})
}

func codesOf(items []apiErrorItem) []string {
	var out []string
	for _, it := range items {
		if it.Code != "" && len(out) < maxReasons {
			out = append(out, it.Code)
		}
	}
	return out
}

func parseErrors(raw []byte) []apiErrorItem {
	var body apiErrors
	if json.Unmarshal(raw, &body) != nil {
		return nil
	}
	return body.Errors
}

// maxReasons and maxReasonLen keep a refusal short enough to show.
const (
	maxReasons   = 5
	maxReasonLen = 300
)

var (
	// documentLike matches a CPF or CNPJ with or without its punctuation,
	// and any other run of 11 or more digits.
	documentLike = regexp.MustCompile(`\d[\d.\-/]{9,}\d`)
	// keyLike matches an Asaas key, and any other run of 24 or more letters,
	// digits, '_' or '-': a webhook token or a key in another shape, which no
	// sentence of Asaas's contains.
	keyLike = regexp.MustCompile(`\$?aact_[A-Za-z0-9_\-]+|[A-Za-z0-9_\-]{24,}`)
)

// reasonsOf turns Asaas's errors into reasons safe to show and to log: a
// CPF or CNPJ or a key the text echoes is masked, and a refusal with no
// reason says so.
func reasonsOf(items []apiErrorItem) []string {
	var out []string
	for _, it := range items {
		if len(out) == maxReasons {
			break
		}
		text := strings.TrimSpace(it.Description)
		if text == "" {
			continue
		}
		text = keyLike.ReplaceAllString(documentLike.ReplaceAllString(text, "[…]"), "[…]")
		if r := []rune(text); len(r) > maxReasonLen {
			text = string(r[:maxReasonLen]) + "…"
		}
		out = append(out, strings.TrimRight(text, ". "))
	}
	if len(out) == 0 {
		out = []string{"o Asaas não disse o motivo"}
	}
	return out
}
