//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// 0046 (ADR 0049 sections 8, 9 and 10): an unpaid store's page stays up but
// takes no order and no online payment; store_plan() is the store page's
// read of its plan; asaas_billing_event() is the parent account's inbox.

// setStatus sets the store's status as the superuser, standing in for the
// billing trigger (unpaid) or the platform (suspended).
func setStatus(t *testing.T, tenant shared.TenantID, status string) {
	t.Helper()
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE tenants SET status = $2 WHERE id = $1`,
		tenant.String(), status); err != nil {
		t.Fatal(err)
	}
}

// scalar runs query on db in scope s, rolled back, and returns its one
// value. Each test opens db once: a pool per call would run Postgres out of
// connections while the suite runs in parallel.
func scalar[T any](t *testing.T, db *sql.DB, s appshared.Scope, query string, args ...any) (T, error) {
	t.Helper()
	var v T
	err := inScope(t, db, s, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, query, args...).Scan(&v)
	})
	return v, err
}

// TestUnpaidStore_TakesNoOrderAndNoOnlinePayment: with an approved Asaas
// account, an active store takes store page orders and online payments; an
// unpaid one (like a suspended one) takes neither, though its store_tenant
// row is still found; once active again, it takes both (ADR 0049 C5).
func TestUnpaidStore_TakesNoOrderAndNoOnlinePayment(t *testing.T) {
	t.Parallel()
	w := seed(t)
	takesOrders(t, w)
	app := env.Open(t, pgtest.App)
	p := oldStoreOrder(t, w.a)
	open := pick(t, `INSERT INTO charges (tenant_id, id, order_id, kind, amount_cents, currency, origin, expires_at, state, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'balance', 30000, 'BRL', 'staff', now() + interval '3 days', 'open', gen_random_uuid())
		RETURNING id`, w.a.String(), p.order)
	// The client's own order at the store: store_takes_online reads only
	// the stores of a client's orders (C29).
	env.Seeder(t).LinkOrder(w.a, p.order, w.account)
	client := appshared.Scope{ClientAccountID: w.account}

	for _, c := range []struct {
		status string
		takes  bool
	}{{"active", true}, {"unpaid", false}, {"suspended", false}, {"active", true}} {
		setStatus(t, w.a, c.status)
		slug := pick(t, `SELECT slug FROM tenants WHERE id = $1`, w.a.String())
		if got, err := scalar[string](t, app, appshared.Scope{}, `SELECT status FROM store_tenant($1)`, slug); err != nil || got != c.status {
			t.Errorf("%s: store_tenant = %q (%v), want the store with its status", c.status, got, err)
		}
		for name, q := range map[string]struct {
			scope appshared.Scope
			query string
			args  []any
		}{
			"store_payment_settings":                 {storePage(w), `SELECT approved FROM store_payment_settings()`, nil},
			"store_takes_online on the store page":   {storePage(w), `SELECT store_takes_online($1)`, []any{w.a.String()}},
			"store_takes_online in a client's scope": {client, `SELECT store_takes_online($1)`, []any{w.a.String()}},
			"store_open_charge": {storePage(w), `SELECT store_open_charge($1, gen_random_uuid(), 'deposit', 100)`,
				[]any{p.token}},
			"store_add_charge_attempt": {storePage(w), `SELECT store_add_charge_attempt($1, $2, gen_random_uuid(),
				'pay_' || md5(random()::text), NULL, 'pix', 1, 0, 300, 100, NULL, NULL, NULL, '000201', NULL, NULL)`,
				[]any{p.token, open}},
		} {
			got, err := scalar[bool](t, app, q.scope, q.query, q.args...)
			if err != nil || got != c.takes {
				t.Errorf("%s store, %s = %v (%v), want %v", c.status, name, got, err, c.takes)
			}
		}
		err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := place(ctx, tx, w.a, newStoreOrder())
			return err
		})
		switch {
		case c.takes && err != nil:
			t.Errorf("%s store: placing a store page order: %v", c.status, err)
		case !c.takes && sqlState(err) != "23514":
			t.Errorf("%s store: placing a store page order: err = %v, want 23514 at commit", c.status, err)
		}
	}
}

// TestOnlineFn_ClientLearnsNoOtherStoresStatus: in a client account's scope,
// store_takes_online reads the status of the stores where that client has
// an order and of no other (Claude's choice C29). With approved accounts at
// A, B and C, a client with an order at A only gets false for B and C
// whether B is active or unpaid, so no answer tells another store's bill;
// the client with orders at A and B sees B stop taking payments when it is
// unpaid, as client_orders.store_pays_online says on Minhas encomendas.
// encomendo_online_fn itself reads only those stores' rows of tenants, and
// only the client's own orders.
func TestOnlineFn_ClientLearnsNoOtherStoresStatus(t *testing.T) {
	t.Parallel()
	c := seedClients(t) // first: orders at A and B; second: an order at A
	for _, tenant := range []shared.TenantID{c.w.a, c.w.b, c.w.c} {
		newAsaasAccount(t, tenant, "approved")
	}
	app := env.Open(t, pgtest.App)
	takes := func(account shared.ClientAccountID, tenant shared.TenantID) bool {
		t.Helper()
		got, err := scalar[bool](t, app, asClient(account), `SELECT store_takes_online($1)`, tenant.String())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, status := range []string{"active", "unpaid"} {
		setStatus(t, c.w.b, status)
		if !takes(c.second, c.w.a) || takes(c.second, c.w.b) || takes(c.second, c.w.c) {
			t.Errorf("B %s: the client of A alone got A %v, B %v, C %v; want true, false, false",
				status, takes(c.second, c.w.a), takes(c.second, c.w.b), takes(c.second, c.w.c))
		}
		if got := takes(c.first, c.w.b); got != (status == "active") {
			t.Errorf("B %s: its own client got %v", status, got)
		}
	}

	db := env.Seeder(t).DB()
	asOnlineFn := func(account shared.ClientAccountID, query string) int {
		t.Helper()
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }() // read-only
		if _, err := tx.ExecContext(t.Context(), setScopeSQL, "", "", account.String(), "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(t.Context(), `SET LOCAL ROLE encomendo_online_fn`); err != nil {
			t.Fatal(err)
		}
		n, err := count(t.Context(), tx, query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	for _, q := range []struct {
		account     shared.ClientAccountID
		query       string
		want        int
		description string
	}{
		{c.first, `SELECT count(*) FROM tenants`, 2, "the first client's stores"},
		{c.second, `SELECT count(*) FROM tenants`, 1, "the second client's store"},
		{c.second, `SELECT count(*) FROM tenants WHERE id = '` + c.w.b.String() + `'`, 0, "store B, to the second client"},
		{c.first, `SELECT count(*) FROM orders`, 2, "the first client's orders"},
		{c.second, `SELECT count(*) FROM orders`, 1, "the second client's order"},
	} {
		if n := asOnlineFn(q.account, q.query); n != q.want {
			t.Errorf("encomendo_online_fn reads %d rows of %s, want %d", n, q.description, q.want)
		}
	}
}

// TestStorePlan_StorePageOnly: store_plan() answers the store page's own
// store's plan key and the features in effect (none while suspended or
// cancelled, never the state itself), no row for a store with no
// subscription, and 42501 in every other scope.
func TestStorePlan_StorePageOnly(t *testing.T) {
	t.Parallel()
	app := env.Open(t, pgtest.App)
	w := seed(t)
	const q = `SELECT plan_key || ' ' || array_to_string(features, ',') FROM store_plan()`
	if got, err := scalar[string](t, app, storePage(w), q); err != nil || got != "profissional ads,leads,campaigns" {
		t.Errorf("store A's plan = %q (%v), want profissional ads,leads,campaigns", got, err)
	}
	if n := pick(t, `SELECT count(*)::text FROM pg_proc WHERE proname = 'store_plan' AND 'state' = ANY(proargnames)`); n != "0" {
		t.Error("store_plan answers the subscription's state")
	}
	for name, c := range map[string]struct{ set, want string }{
		"Básico":                  {"plan_key = 'basico'", "basico "},
		"Profissional, suspended": {`state = 'suspended', period_start = ` + brToday + ` - 40, period_end = ` + brToday + ` - 10, suspended_at = now()`, "profissional "},
		"Avançado, paid":          {activePaidOn("avancado"), "avancado ads,leads,campaigns"},
	} {
		b := newBillingStore(t, c.set)
		if got, err := scalar[string](t, app, appshared.Scope{TenantID: b.tenant, Store: true}, q); err != nil || got != c.want {
			t.Errorf("%s: store_plan = %q (%v), want %q", name, got, err, c.want)
		}
	}
	s := env.Seeder(t)
	bare := s.Tenant(s.User())
	if n, err := scalar[int](t, app, appshared.Scope{TenantID: bare, Store: true}, `SELECT count(*) FROM store_plan()`); err != nil || n != 0 {
		t.Errorf("a store with no subscription: %d rows (%v), want none", n, err)
	}
	for name, scope := range map[string]appshared.Scope{
		"staff": storeA(w), "the system": systemScope(w), "an invitation": noUser(w), "empty": {},
		"a client": {ClientAccountID: w.account}, "a client in a store": {TenantID: w.a, ClientAccountID: w.account},
	} {
		if _, err := scalar[int](t, app, scope, `SELECT count(*) FROM store_plan()`); !refused(err) {
			t.Errorf("store_plan in %s's scope: err = %v, want 42501", name, err)
		}
	}
}

// billingEvent calls asaas_billing_event in an empty scope and returns its
// answer, committed.
func billingEvent(t *testing.T, app *sql.DB, customer, eventID, body string) (string, error) {
	t.Helper()
	var out string
	err := inScopeCommit(t, app, appshared.Scope{}, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT asaas_billing_event($1, $2, 'PAYMENT_RECEIVED', $3::jsonb)`,
			customer, eventID, body).Scan(&out)
	})
	return out, err
}

// storedEvents counts, past RLS, the billing events of tenant with id.
func storedEvents(t *testing.T, tenant shared.TenantID, eventID string) string {
	t.Helper()
	return pick(t, `SELECT count(*)::text FROM billing_events WHERE tenant_id = $1 AND asaas_event_id = $2`,
		tenant.String(), eventID)
}

func newRef(prefix string) string {
	return prefix + strings.ReplaceAll(pgtest.NewID().String(), "-", "")
}

// TestAsaasBillingEvent_StoresVerifiedEventsOnce: the parent account's
// webhook stores an event in the inbox of the store whose Asaas customer
// sent it, once per event id, only when the event also names an object
// Encomendo made for that store; anything else is unknown and stored
// nowhere (ADR 0049 section 10).
func TestAsaasBillingEvent_StoresVerifiedEventsOnce(t *testing.T) {
	t.Parallel()
	app := env.Open(t, pgtest.App)
	cusA, cusB, subA := newRef("cus_"), newRef("cus_"), newRef("sub_")
	a := newBillingStore(t, "asaas_customer_id = '"+cusA+"', asaas_subscription_id = '"+subA+"', "+activeUnpaid,
		activeUnpaidInvoice)
	b := newBillingStore(t, "asaas_customer_id = '"+cusB+"'")
	payA := pgtest.NewID().String()
	a.asSystem(t, `INSERT INTO billing_payments (tenant_id, id, invoice_id, source, amount_cents)
		SELECT tenant_id, '`+payA+`', id, 'one_off', 5000 FROM billing_invoices WHERE tenant_id = $1 AND subscription_id = $2`)
	a.asSystem(t, `UPDATE billing_payments SET state = 'pending', asaas_payment_id = 'pay_`+payA[:8]+`' WHERE tenant_id = $1`)

	payment := func(customer, fields string) string {
		return `{"event": "PAYMENT_RECEIVED", "payment": {"object": "payment", "customer": "` + customer + `"` + fields + `}}`
	}
	for _, c := range []struct {
		name, customer, body string
		want                 string
	}{
		{"its subscription's id as externalReference", cusA, payment(cusA, `, "externalReference": "`+a.sub+`"`), "stored"},
		{"its Asaas subscription", cusA, payment(cusA, `, "subscription": "`+subA+`"`), "stored"},
		{"its billing payment as externalReference", cusA, payment(cusA, `, "id": "pay_other", "externalReference": "`+payA+`"`), "stored"},
		{"its Asaas payment", cusA, payment(cusA, `, "id": "pay_`+payA[:8]+`"`), "stored"},
		{"a subscription event", cusA, `{"subscription": {"id": "` + subA + `", "customer": "` + cusA + `"}}`, "stored"},
		{"another store's subscription id", cusA, payment(cusA, `, "externalReference": "`+b.sub+`"`), "unknown"},
		{"no object of the store", cusB, payment(cusB, `, "externalReference": "`+a.sub+`", "subscription": "`+subA+`"`), "unknown"},
		{"another customer in the body", cusA, payment(cusB, `, "externalReference": "`+a.sub+`"`), "unknown"},
		{"no payment or subscription", cusA, `{"event": "PAYMENT_RECEIVED"}`, "unknown"},
		{"no reference at all", cusA, payment(cusA, ``), "unknown"},
		{"an unknown customer", newRef("cus_"), payment(cusA, `, "externalReference": "`+a.sub+`"`), "unknown"},
		{"a malformed customer", "cus a';--", payment(cusA, `, "externalReference": "`+a.sub+`"`), "unknown"},
		{"no customer", "", payment(cusA, `, "externalReference": "`+a.sub+`"`), "unknown"},
	} {
		id := newRef("evt_")
		got, err := billingEvent(t, app, c.customer, id, c.body)
		if err != nil || got != c.want {
			t.Errorf("%s: %q (%v), want %s", c.name, got, err, c.want)
			continue
		}
		wantA := map[string]string{"stored": "1", "unknown": "0"}[c.want]
		if n := storedEvents(t, a.tenant, id); n != wantA {
			t.Errorf("%s: store A has %s events, want %s", c.name, n, wantA)
		}
		if n := storedEvents(t, b.tenant, id); n != "0" {
			t.Errorf("%s: store B has %s events, want none", c.name, n)
		}
		if c.want == "stored" {
			if again, err := billingEvent(t, app, c.customer, id, c.body); err != nil || again != "duplicate" {
				t.Errorf("%s, replayed: %q (%v), want duplicate", c.name, again, err)
			}
		}
	}
}

// TestAsaasBillingEvent_EmptyScopeAndBadArguments: the function runs only in
// an empty scope (42501 elsewhere), refuses a malformed event or a body
// over the inbox's 256 KB with 22023, and keeps the event's type and body.
func TestAsaasBillingEvent_EmptyScopeAndBadArguments(t *testing.T) {
	t.Parallel()
	app := env.Open(t, pgtest.App)
	w := seed(t)
	cus := newRef("cus_")
	a := newBillingStore(t, "asaas_customer_id = '"+cus+"'")
	body := `{"payment": {"customer": "` + cus + `", "externalReference": "` + a.sub + `"}}`
	call := `SELECT asaas_billing_event($1, $2, 'PAYMENT_CONFIRMED', $3::jsonb)`
	for name, scope := range map[string]appshared.Scope{
		"staff": storeA(w), "the store page": storePage(w), "the system": systemScope(w), "an invitation": noUser(w),
		"a client": {ClientAccountID: w.account}, "a user alone": {UserID: w.ownerA},
	} {
		if _, err := scalar[string](t, app, scope, call, cus, newRef("evt_"), body); !refused(err) {
			t.Errorf("in %s's scope: err = %v, want 42501", name, err)
		}
	}
	for name, args := range map[string][]any{
		"no event id":              {cus, "", body},
		"a long event id":          {cus, strings.Repeat("e", 201), body},
		"a body that is no object": {cus, newRef("evt_"), `[1]`},
		"a body over 256 KB": {cus, newRef("evt_"), `{"payment": {"customer": "` + cus + `", "externalReference": "` + a.sub +
			`"}, "pad": "` + strings.Repeat("x", 262144) + `"}`},
	} {
		if _, err := scalar[string](t, app, appshared.Scope{}, call, args...); sqlState(err) != "22023" {
			t.Errorf("%s: err = %v, want 22023", name, err)
		}
	}
	id := newRef("evt_")
	if got, err := billingEvent(t, app, cus, id, body); err != nil || got != "stored" {
		t.Fatalf("a good event: %q (%v)", got, err)
	}
	if got := pick(t, `SELECT event_type || ' ' || (body -> 'payment' ->> 'externalReference') || ' ' ||
		(processed_at IS NULL AND failed_at IS NULL)::text FROM billing_events WHERE tenant_id = $1 AND asaas_event_id = $2`,
		a.tenant.String(), id); got != "PAYMENT_RECEIVED "+a.sub+" true" {
		t.Errorf("stored event = %q, want its type, its body and pending", got)
	}
}
