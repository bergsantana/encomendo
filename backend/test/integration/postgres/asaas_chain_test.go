//go:build integration

package postgres_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas/asaasfake"
	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The Asaas webhook and the worker's inbox on Postgres (ADR 0039 section 5,
// step 10.6): the webhook functions of 0029 in an empty scope, the
// platform role's store lists, and the whole chain from an account opened
// at a fake Asaas to a sinal recorded on the order.

// anyLimit allows every count.
type anyLimit struct{}

func (anyLimit) Allow(context.Context, string, int, time.Duration) (bool, time.Duration) {
	return true, 0
}

// webhookServer serves the webhook handler over inbox, as the router will.
func webhookServer(t *testing.T, inbox handler.WebhookInbox) *httptest.Server {
	t.Helper()
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	h, err := handler.NewAsaasWebhook(handler.AsaasWebhookDeps{
		Inbox: inbox, Parse: asaas.ParseWebhook, Limiter: anyLimit{}, ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()),
		Pseudonyms: p, Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/webhooks/asaas/{accountRef}", h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// webhookAccount writes, as the superuser, an Asaas account of tenant with
// a fresh reference and token, and returns both.
func webhookAccount(t *testing.T, w *storeWorld, tenant shared.TenantID) (ref, token string) {
	t.Helper()
	ref = base64.RawURLEncoding.EncodeToString(pgtest.RandomHash())
	token = base64.RawURLEncoding.EncodeToString(pgtest.RandomHash())
	hash := sha256.Sum256([]byte(token))
	_, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO payment_accounts (tenant_id, id, provider_account_id, wallet_id,
		api_key_ciphertext, api_key_key_id, webhook_token_hash, account_ref, state, installment_cost, terms_version,
		terms_accepted_by, terms_accepted_at)
		VALUES ($1, gen_random_uuid(), 'acc_1', 'wallet_1', gen_random_bytes(60), 'k1', $2, $3, 'approved', 'store', '2026-12-02',
			gen_random_uuid(), now())`, tenant.String(), hash[:], ref)
	if err != nil {
		t.Fatal(err)
	}
	return ref, token
}

// inboxOf returns, as the superuser, the provider event ids in tenant's
// inbox and how many still hold a body.
func inboxOf(t *testing.T, w *storeWorld, tenant shared.TenantID) (ids []string, withBody int) {
	t.Helper()
	rows, err := w.seed.DB().QueryContext(t.Context(), `SELECT provider_event_id, body IS NOT NULL FROM charge_events
		WHERE tenant_id = $1 ORDER BY received_at, id`, tenant.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var body bool
		if err := rows.Scan(&id, &body); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		if body {
			withBody++
		}
	}
	return ids, withBody
}

// TestAsaasWebhooks_StoreThroughTheFunctions: the adapter finds a store's
// token hash by its reference and stores an event once, in an empty scope
// whatever scope the caller carries; another store's token, an unknown
// reference and a body Postgres cannot keep are refused.
func TestAsaasWebhooks_StoreThroughTheFunctions(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	other := w.seed.Tenant(w.seed.User())
	refA, tokenA := webhookAccount(t, w, w.tenant)
	refB, tokenB := webhookAccount(t, w, other)
	inbox := postgres.NewAsaasWebhooks(w.tx)
	// A caller in a store's scope still runs the functions in the empty one.
	ctx := appshared.WithScope(context.Background(), w.staff())

	hash, found, err := inbox.TokenHash(ctx, refA)
	if err != nil || !found || hash != sha256.Sum256([]byte(tokenA)) {
		t.Fatalf("TokenHash(A) = %x, %v, %v", hash, found, err)
	}
	if _, found, err := inbox.TokenHash(ctx, "dW5rbm93bi1yZWZlcmVuY2UtMDAwMDAwMDAwMDAwMDA"); err != nil || found {
		t.Errorf("an unknown reference: found %v, %v", found, err)
	}
	deliver := func(ref, token, id, body string) (appcharge.WebhookOutcome, error) {
		return inbox.Store(ctx, appcharge.WebhookDelivery{
			Ref: ref, Token: appcharge.NewSecret(token), Event: appcharge.WebhookEvent{ID: id, Type: "PAYMENT_RECEIVED"}, Body: []byte(body),
		})
	}
	for _, c := range []struct {
		name, ref, token, id, body string
		want                       appcharge.WebhookOutcome
	}{
		{"stored", refA, tokenA, "evt_1&9", `{"id":"evt_1&9"}`, appcharge.WebhookStored},
		{"a replay", refA, tokenA, "evt_1&9", `{"id":"evt_1&9","again":true}`, appcharge.WebhookDuplicate},
		{"store A's token on store B", refB, tokenA, "evt_2", `{"id":"evt_2"}`, appcharge.WebhookRefused},
		{"a wrong token", refA, "nope", "evt_3", `{"id":"evt_3"}`, appcharge.WebhookRefused},
		{"store B's own", refB, tokenB, "evt_1&9", `{"id":"evt_1&9"}`, appcharge.WebhookStored},
	} {
		got, err := deliver(c.ref, c.token, c.id, c.body)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	for name, body := range map[string]string{
		"a NUL character":       `{"id":"evt_4","x":"\u0000"}`,
		"over the inbox's size": `{"id":"evt_5","pad":"` + strings.Repeat("x", 300<<10) + `"}`,
		"not an object":         `[1]`,
	} {
		if _, err := deliver(refA, tokenA, "evt_bad", body); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: %v, want shared.ErrInvalid", name, err)
		}
	}
	if ids, _ := inboxOf(t, w, w.tenant); len(ids) != 1 || ids[0] != "evt_1&9" {
		t.Errorf("store A's inbox = %v", ids)
	}
	if ids, _ := inboxOf(t, w, other); len(ids) != 1 {
		t.Errorf("store B's inbox = %v", ids)
	}
}

// openPlatform connects as encomendo_platform, as cmd/worker does.
func openPlatform(t *testing.T) *postgres.DB {
	t.Helper()
	db, err := postgres.Open(t.Context(), config.Database{
		URL: env.DSN(pgtest.Platform), MaxOpenConns: 2, MaxIdleConns: 1, ConnMaxLifetime: time.Minute,
		StatementTimeout: 5 * time.Second, SlowQueryThreshold: time.Second,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestPlatformStores_AsaasLists: the platform role lists the stores with a
// webhook event due (not one waiting for its retry, processed or given up
// on) and the stores with an account and whether it is approved; an unpaid
// store is in both, for its clients' payments in flight (ADR 0049 C27), and
// a suspended store is in neither.
func TestPlatformStores_AsaasLists(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	waiting, suspended, unpaid := w.seed.Tenant(w.seed.User()), w.seed.Tenant(w.seed.User()), w.seed.Tenant(w.seed.User())
	db := w.seed.DB()
	for _, tenant := range []shared.TenantID{w.tenant, waiting, suspended, unpaid} {
		webhookAccount(t, w, tenant)
		if _, err := db.ExecContext(t.Context(), `INSERT INTO charge_events (tenant_id, id, provider_event_id, event_type, body)
			VALUES ($1, gen_random_uuid(), 'evt_1', 'PAYMENT_RECEIVED', '{}')`, tenant.String()); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`UPDATE charge_events SET next_attempt_at = now() + interval '1 hour' WHERE tenant_id = $1`,
		`UPDATE payment_accounts SET state = 'under_review' WHERE tenant_id = $1`,
	} {
		if _, err := db.ExecContext(t.Context(), q, waiting.String()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE tenants SET status = 'suspended' WHERE id = $1`, suspended.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE tenants SET status = 'unpaid' WHERE id = $1`, unpaid.String()); err != nil {
		t.Fatal(err)
	}
	stores := postgres.NewPlatformStores(openPlatform(t))
	due, err := stores.WithDueChargeEvents(t.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	has := func(list []shared.TenantID, id shared.TenantID) bool {
		for _, x := range list {
			if x == id {
				return true
			}
		}
		return false
	}
	if !has(due, w.tenant) || !has(due, unpaid) || has(due, waiting) || has(due, suspended) {
		t.Errorf("due = %v; want the store and the unpaid one, not the one waiting nor the suspended one", due)
	}
	if later, err := stores.WithDueChargeEvents(t.Context(), time.Now().Add(2*time.Hour)); err != nil || !has(later, waiting) {
		t.Errorf("after its retry time the store waiting is due: %v, %v", later, err)
	}
	accounts, err := stores.WithPaymentAccount(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[shared.TenantID]bool{}
	for _, a := range accounts {
		got[a.Tenant] = a.Approved
	}
	if approved, ok := got[w.tenant]; !ok || !approved {
		t.Errorf("the approved store = %v, %v", approved, ok)
	}
	if approved, ok := got[waiting]; !ok || approved {
		t.Errorf("the store under review = %v, %v", approved, ok)
	}
	if approved, ok := got[unpaid]; !ok || !approved {
		t.Errorf("the unpaid store = %v, %v; want it listed, approved", approved, ok)
	}
	if _, ok := got[suspended]; ok {
		t.Error("a suspended store is listed")
	}
}

// chainOrders is the charge context's port onto the order context for the
// chain test: the order side's writes go to the real apporder.System, and
// what the order owes, which cmd/api reads through apporder.Storefront in
// the store page's scope, is the order's own sums.
type chainOrders struct {
	system *apporder.System
	due    appcharge.OrderDue
}

func (o *chainOrders) DueFor(context.Context, shared.TenantID, shared.OrderID) (appcharge.OrderDue, error) {
	return o.due, nil
}

func (o *chainOrders) RecordOnlinePayment(ctx context.Context, p appcharge.OnlinePayment) (shared.PaymentID, bool, error) {
	res, err := o.system.RecordOnlinePayment(ctx, apporder.OnlinePaymentInput{
		Tenant: p.Tenant, Order: p.Order, Kind: p.Kind, Amount: p.Amount, CardCost: p.CardCost, Method: p.Method,
		Installments: p.Installments, Charge: p.Charge, Attempt: p.Attempt, At: p.At,
	})
	return res.Payment, res.DepositConfirmed, err
}

func (o *chainOrders) RefundOnlinePayment(ctx context.Context, tenant shared.TenantID, ord shared.OrderID, payment shared.PaymentID, amount shared.Money, at time.Time) (bool, error) {
	return o.system.RefundOnlinePayment(ctx, apporder.OnlineRefundInput{Tenant: tenant, Order: ord, Payment: payment, Amount: amount, At: at})
}

func (o *chainOrders) ExpiredCheckouts(ctx context.Context, tenant shared.TenantID, limit int) ([]shared.OrderID, error) {
	return o.system.ExpiredCheckouts(ctx, tenant, limit)
}

func (o *chainOrders) ExpireCheckout(ctx context.Context, tenant shared.TenantID, id shared.OrderID) error {
	return o.system.ExpireCheckout(ctx, tenant, id)
}

func (o *chainOrders) NoteLatePayment(ctx context.Context, n appcharge.LateNote) error {
	return o.system.NoteLatePayment(ctx, apporder.LatePaymentInput{
		Tenant: n.Tenant, Order: n.Order, State: n.State, Amount: n.Amount, Method: n.Method, At: n.At,
	})
}

// chain is the whole payment chain over the world's database: a fake
// Asaas over HTTP, the webhook over HTTP, the charge service and the inbox
// processor wired as cmd/worker wires them.
type chain struct {
	asaas   *asaasfake.Server
	svc     *appcharge.Service
	inbox   *appcharge.InboxProcessor
	orders  *chainOrders
	stores  *postgres.PlatformStores
	webhook *httptest.Server
}

func newChain(t *testing.T, w *storeWorld) *chain {
	t.Helper()
	c := &chain{asaas: asaasfake.New(asaasfake.Options{ParentKey: "parent-key", IgnoreSuccessURL: true})}
	api := httptest.NewServer(c.asaas.Handler())
	t.Cleanup(api.Close)
	c.webhook = webhookServer(t, postgres.NewAsaasWebhooks(w.tx))
	provider, err := asaas.New(asaas.Config{BaseURL: api.URL + "/v3", ParentKey: appcharge.NewSecret("parent-key"), ReadAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, secretbox.KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	vault, err := secretbox.New(map[string][]byte{"k1": key}, "k1")
	if err != nil {
		t.Fatal(err)
	}
	rates, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	anticipation, err := charge.NewAnticipationTable(200, 249)
	if err != nil {
		t.Fatal(err)
	}
	clock, ids := system.NewClock(), system.NewIDs()
	c.orders = &chainOrders{system: systemOrders(t, w)}
	c.svc, err = appcharge.NewService(appcharge.Deps{
		Provider: provider, Vault: vault, Accounts: postgres.NewPaymentAccounts(), Charges: postgres.NewCharges(),
		StoreCharges: postgres.NewStoreCharges(), Reports: postgres.NewChargeReports(), Orders: c.orders,
		Store: inproc.NewChargeStore(apptenancy.NewDefaults(postgres.NewTenants(), w.tx)), Secrets: auth.NewSecrets(),
		Idempotency: postgres.NewIdempotency(), Tx: w.tx, Clock: clock, IDs: ids, Events: postgres.NewOutbox(),
		Cache: sharedfake.NewCache(clock), FallbackRates: rates, FallbackAnticipation: anticipation, WebhookBaseURL: c.webhook.URL,
		StoreOrigin: func(slug string) string { return "https://" + slug + ".encomendo.test" }, FeeWalletID: "wallet-encomendo",
	})
	if err != nil {
		t.Fatal(err)
	}
	c.inbox, err = appcharge.NewInboxProcessor(appcharge.InboxDeps{
		Inbox: postgres.NewChargeInbox(), Parse: asaas.ParseWebhook, System: c.svc, Tx: w.tx, Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	c.stores = postgres.NewPlatformStores(openPlatform(t))
	return c
}

// process runs the worker's inbox round for the world's store, after
// checking the platform role lists it.
func (c *chain) process(t *testing.T, w *storeWorld) appcharge.InboxRun {
	t.Helper()
	due, err := c.stores.WithDueChargeEvents(t.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, id := range due {
		listed = listed || id == w.tenant
	}
	if !listed {
		t.Fatalf("the store with webhook events is not among the stores due: %v", due)
	}
	run, err := c.inbox.Process(systemContext(t, w.tenant), w.tenant)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(run.Errors) > 0 {
		t.Fatalf("inbox errors: %+v", run.Errors)
	}
	return run
}

// pixOnTheStorePage runs the chain up to a client's Pix shown on the store
// page: the owner opens the account at the fake Asaas, Asaas approves it
// and the worker reads it back, and the client asks for the sinal by Pix.
// It returns the order, the Pix and the account's webhook token.
func pixOnTheStorePage(t *testing.T, w *storeWorld, c *chain) (placed *order.Order, pix appcharge.PixView, webhookToken string) {
	t.Helper()
	placed = placeCatalogOrder(t, w, true)
	token := sharedSecret(t)
	hash := token.Hash()
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE orders SET tracking_token_hash = $2 WHERE id = $1`,
		placed.ID().String(), hash[:]); err != nil {
		t.Fatal(err)
	}
	total, err := placed.Total()
	if err != nil {
		t.Fatal(err)
	}
	c.orders.due = appcharge.OrderDue{
		Order: placed.ID(), Number: placed.Number().String(), Currency: total.Currency(), DepositOwed: placed.DepositDue(),
		BalanceDue: total, Total: total, AwaitingDeposit: true,
	}

	// The owner opens the account; Asaas approves it and says so by webhook.
	owner, err := shared.NewBackofficePrincipal(w.user, w.tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.svc.OpenAccount(authz.WithPrincipal(context.Background(), owner), appcharge.OpenAccountInput{
		Terms: appcharge.TermsVersion, Name: "Moto Peças Ltda", Email: "dono@motopecas.example", CPFCNPJ: appcharge.NewSecret("529.982.247-25"),
		BirthDate: time.Date(1985, 3, 4, 0, 0, 0, 0, time.UTC), Phone: "9232345678", MobilePhone: "92981234567", IncomeCents: 500000,
		Street: "Rua das Flores", Number: "123", District: "Centro", PostalCode: "69000-000",
	}); err != nil {
		t.Fatalf("open the account: %v", err)
	}
	accounts := c.asaas.Accounts()
	if len(accounts) != 1 || !strings.HasPrefix(accounts[0].WebhookURL, c.webhook.URL+"/api/v1/webhooks/asaas/") {
		t.Fatalf("Asaas accounts = %+v", accounts)
	}
	if err := c.asaas.Approve(accounts[0].ID); err != nil {
		t.Fatal(err)
	}
	if run := c.process(t, w); run.Processed != 1 {
		t.Fatalf("the account event: %+v", run)
	}
	var state string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT state FROM payment_accounts WHERE tenant_id = $1`, w.tenant.String()).
		Scan(&state); err != nil || state != "approved" {
		t.Fatalf("account state = %q, %v; want approved by the worker's read-back", state, err)
	}

	// The client asks for the sinal by Pix.
	page := appshared.WithScope(context.Background(), appshared.Scope{TenantID: w.tenant, Store: true})
	pix, err = c.svc.Storefront().PayPix(page, appcharge.PixInput{
		Token: token, Payer: appcharge.Payer{Name: "Maria Souza", CPFCNPJ: appcharge.NewSecret("249.715.637-92"), Email: "maria@example.com"},
	})
	if err != nil || pix.Payload == "" || pix.Amount != placed.DepositDue() {
		t.Fatalf("PayPix = %+v, %v", pix, err)
	}
	payments := c.asaas.Payments()
	if len(payments) != 1 {
		t.Fatalf("Asaas payments = %+v", payments)
	}
	return placed, pix, accounts[0].WebhookToken
}

// TestAsaasChain_AWebhookRecordsTheSinal runs the whole path of ADR 0039
// section 5 on Postgres: the owner opens the account at a fake Asaas, which
// registers the store's webhook; Asaas approves it and its webhook goes
// through the handler into the inbox, and the worker reads the account
// back; the client pays the sinal by Pix on the store page; Asaas's payment
// webhook is stored once, even redelivered, and the worker reads the
// payment back with the store's key and records it on the order as the
// system, which releases the order. A store whose token is not the
// account's gets nothing into the inbox.
func TestAsaasChain_AWebhookRecordsTheSinal(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	c := newChain(t, w)
	placed, pix, webhookToken := pixOnTheStorePage(t, w, c)
	payments := c.asaas.Payments()
	if err := c.asaas.Pay(payments[0].ID); err != nil {
		t.Fatal(err)
	}
	last := c.asaas.Deliveries()[len(c.asaas.Deliveries())-1]
	if last.Err != nil || last.Event != "PAYMENT_RECEIVED" {
		t.Fatalf("the payment webhook: %+v", last)
	}
	// Asaas redelivers the same event: answered 200, stored once.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, last.URL, strings.NewReader(string(last.Body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(handler.HeaderAsaasToken, webhookToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("the redelivery: %v, %v", res, err)
	}
	_ = res.Body.Close()
	// Another store's token on this store's URL is refused, and stores nothing.
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodPost, last.URL, strings.NewReader(`{"id":"evt_forged","event":"PAYMENT_RECEIVED","payment":{"id":"`+payments[0].ID+`"}}`))
	req.Header.Set(handler.HeaderAsaasToken, "a-token-of-another-store")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a forged delivery: %v, %v", res, err)
	} else {
		_ = res.Body.Close()
	}
	if ids, withBody := inboxOf(t, w, w.tenant); len(ids) != 2 || withBody != 1 {
		t.Fatalf("inbox = %v (%d with a body), want the account event closed and the payment event once", ids, withBody)
	}

	// The worker processes it: the payment is read back and recorded.
	if run := c.process(t, w); run.Processed != 1 {
		t.Fatalf("the payment event: %+v", run)
	}
	var paid, card int64
	var attempt, recordedBy *string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT amount_cents, card_cost_cents, charge_attempt_id::text, recorded_by::text
		FROM payments WHERE order_id = $1`, placed.ID().String()).Scan(&paid, &card, &attempt, &recordedBy); err != nil {
		t.Fatalf("the order payment: %v", err)
	}
	if paid != placed.DepositDue().Cents() || card != 0 || attempt == nil || *attempt != pix.Attempt.String() || recordedBy != nil {
		t.Errorf("payment = %d (card %d), attempt %v, by %v; want the sinal by the system for the Pix attempt", paid, card, attempt, recordedBy)
	}
	var released bool
	var status string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT release_date IS NOT NULL, status_key FROM orders WHERE id = $1`,
		placed.ID().String()).Scan(&released, &status); err != nil || !released || status == "awaiting_deposit" {
		t.Errorf("order: released %v, status %s, %v; want released and moved on", released, status, err)
	}
	var chargeState, attemptState string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT c.state, a.state FROM charges c
		JOIN charge_attempts a ON a.tenant_id = c.tenant_id AND a.charge_id = c.id WHERE a.id = $1`, pix.Attempt.String()).
		Scan(&chargeState, &attemptState); err != nil || chargeState != "paid" || attemptState != "received" {
		t.Errorf("charge %s, attempt %s, %v; want paid and received", chargeState, attemptState, err)
	}
	if _, withBody := inboxOf(t, w, w.tenant); withBody != 0 {
		t.Errorf("%d processed events keep their body", withBody)
	}
	// Nothing is left: the store is not due, and the read-back of lost
	// webhooks finds nothing pending.
	due, err := c.stores.WithDueChargeEvents(t.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range due {
		if id == w.tenant {
			t.Error("the store is still due after its events were processed")
		}
	}
	if left, err := c.svc.Unsettled(systemContext(t, w.tenant), w.tenant, time.Now().Add(time.Hour), 10); err != nil || len(left) != 0 {
		t.Errorf("unsettled after the payment = %v, %v", left, err)
	}
}

// TestAsaasChain_AnUnpaidStoreStillCreditsTheClient: a client's Pix shown
// before the store stopped paying Encomendo, paid after it became unpaid
// (ADR 0049 section 8), is still read back by the worker and credited to
// the order, since it is the client's money (C27). That an unpaid store
// takes no new Pix is 0046's (test/integration/rls).
func TestAsaasChain_AnUnpaidStoreStillCreditsTheClient(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	c := newChain(t, w)
	placed, pix, _ := pixOnTheStorePage(t, w, c)
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE tenants SET status = 'unpaid' WHERE id = $1`, w.tenant.String()); err != nil {
		t.Fatal(err)
	}
	if err := c.asaas.Pay(c.asaas.Payments()[0].ID); err != nil {
		t.Fatal(err)
	}
	if run := c.process(t, w); run.Processed != 1 {
		t.Fatalf("the payment event: %+v", run)
	}
	var paid int64
	var attempt string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT amount_cents, charge_attempt_id::text FROM payments WHERE order_id = $1`,
		placed.ID().String()).Scan(&paid, &attempt); err != nil {
		t.Fatalf("the order payment: %v", err)
	}
	if paid != placed.DepositDue().Cents() || attempt != pix.Attempt.String() {
		t.Errorf("payment = %d for attempt %s; want the sinal of the Pix attempt", paid, attempt)
	}
	// The read-back of lost webhooks lists it too, and finds nothing left.
	accounts, err := c.stores.WithPaymentAccount(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, a := range accounts {
		listed = listed || (a.Tenant == w.tenant && a.Approved)
	}
	if !listed {
		t.Errorf("the unpaid store is not among the accounts the worker reads back: %+v", accounts)
	}
	if left, err := c.svc.Unsettled(systemContext(t, w.tenant), w.tenant, time.Now().Add(time.Hour), 10); err != nil || len(left) != 0 {
		t.Errorf("unsettled after the payment = %v, %v", left, err)
	}
}

// sharedSecret is a fresh tracking token.
func sharedSecret(t *testing.T) shared.Secret {
	t.Helper()
	var s shared.Secret
	copy(s[:], pgtest.RandomHash())
	return s
}
