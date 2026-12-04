//go:build integration

package rls_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestShippingFunctions_OnlyInTheirScope: store_shipping_source answers only
// in a store page scope and melhor_envio_webhook_event only in an empty one,
// every other scope getting 42501; store_shipping_choice_ok, an RLS helper,
// says false outside a store page scope rather than raising. The platform
// role may run none of them.
func TestShippingFunctions_OnlyInTheirScope(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	scopes := map[string]appshared.Scope{
		"store page": storePage(w), "staff": storeA(w), "system": systemScope(w),
		"client": asClient(w.account), "invitation": noUser(w), "empty": {},
	}
	calls := map[string]struct{ query, in string }{
		"store_shipping_source":      {`SELECT count(*)::text FROM store_shipping_source()`, "store page"},
		"melhor_envio_webhook_event": {`SELECT melhor_envio_webhook_event('ord_desconhecido', 'posted', now(), NULL)`, "empty"},
		"store_shipping_choice_ok":   {`SELECT store_shipping_choice_ok('melhor_envio', '1', 100, 1000, '01310100', 3)::text`, ""},
	}
	platform := env.Open(t, pgtest.Platform)
	for fn, call := range calls {
		for name, scope := range scopes {
			var out string
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				return tx.QueryRowContext(ctx, call.query).Scan(&out)
			})
			switch {
			case call.in == "" && (err != nil || out != strconv.FormatBool(name == "store page")):
				t.Errorf("%s in a %s scope: %q (err %v), want %v", fn, name, out, err, name == "store page")
			case call.in != "" && name == call.in && err != nil:
				t.Errorf("%s in a %s scope: %v, want an answer", fn, name, err)
			case call.in != "" && name != call.in && sqlState(err) != "42501":
				t.Errorf("%s in a %s scope: err = %v, want 42501", fn, name, err)
			}
		}
		if _, err := platform.ExecContext(t.Context(), call.query); !refused(err) {
			t.Errorf("%s as encomendo_platform: err = %v, want 42501", fn, err)
		}
	}
}

// setOrigin gives tenant, as the superuser, a whole origin at cep and the
// "Declarar" switch declare.
func setOrigin(t *testing.T, tenant shared.TenantID, cep string, declare bool) {
	t.Helper()
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE shipping_settings SET origin_name = 'Oficina',
		origin_document_kind = 'cpf', origin_document = '12345678909', origin_phone = '92991234567',
		origin_email = 'loja@exemplo.com.br', origin_postal_code = $2, origin_street = 'Rua A', origin_number = '10',
		origin_district = 'Centro', origin_city = 'Manaus', origin_state = 'AM', declare_value = $3
		WHERE tenant_id = $1`, tenant.String(), cep, declare); err != nil {
		t.Fatal(err)
	}
}

// setConnection sets tenant's connection, as the superuser: its state, its
// access token's expiry from now, and its access token and key id.
func setConnection(t *testing.T, tenant shared.TenantID, state string, expiresIn time.Duration, token []byte, keyID string) {
	t.Helper()
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE shipping_connections SET state = $2,
		access_expires_at = now() + make_interval(secs => $3), access_token_ciphertext = $4, token_key_id = $5
		WHERE tenant_id = $1`, tenant.String(), state, expiresIn.Seconds(), token, keyID); err != nil {
		t.Fatal(err)
	}
}

// shippingSource is one row of store_shipping_source.
type shippingSource struct {
	cep, state, keyID sql.NullString
	declare           bool
	token             []byte
	expires           sql.NullTime
}

func readSource(t *testing.T, app *sql.DB, tenant shared.TenantID) (rows []shippingSource) {
	t.Helper()
	err := inScope(t, app, storeOf(tenant), func(ctx context.Context, tx *sql.Tx) error {
		r, err := tx.QueryContext(ctx, `SELECT origin_postal_code, declare_value, connection_state,
			access_token_ciphertext, token_key_id, access_expires_at FROM store_shipping_source()`)
		if err != nil {
			return err
		}
		defer func() { _ = r.Close() }()
		for r.Next() {
			var s shippingSource
			if err := r.Scan(&s.cep, &s.declare, &s.state, &s.token, &s.keyID, &s.expires); err != nil {
				return err
			}
			rows = append(rows, s)
		}
		return r.Err()
	})
	if err != nil {
		t.Fatalf("store_shipping_source as %s's page: %v", tenant, err)
	}
	return rows
}

// TestStoreShippingSource: the store page reads its own store's origin CEP,
// switch and connection state, and the sealed access token only while the
// connection is connected and unexpired (section 11, L2); never another
// store's, and no row for a store with neither settings nor a connection.
func TestStoreShippingSource(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	tokenA := pgtest.RandomHash()
	setOrigin(t, w.a, "69057000", false)
	setConnection(t, w.a, "connected", 10*24*time.Hour, tokenA, "kA")
	setOrigin(t, w.b, "01310100", true)
	setConnection(t, w.b, "needs_reconnect", 10*24*time.Hour, pgtest.RandomHash(), "kB")
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `DELETE FROM shipping_connections WHERE tenant_id = $1`,
		w.c.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `DELETE FROM shipping_settings WHERE tenant_id = $1`,
		w.c.String()); err != nil {
		t.Fatal(err)
	}

	a := readSource(t, app, w.a)
	if len(a) != 1 || a[0].cep.String != "69057000" || a[0].declare || a[0].state.String != "connected" ||
		!bytes.Equal(a[0].token, tokenA) || a[0].keyID.String != "kA" || !a[0].expires.Valid {
		t.Errorf("store A's source = %+v, want its CEP, declare off, connected, its own token and key", a)
	}
	b := readSource(t, app, w.b)
	if len(b) != 1 || b[0].cep.String != "01310100" || !b[0].declare || b[0].state.String != "needs_reconnect" ||
		b[0].token != nil || b[0].keyID.Valid {
		t.Errorf("store B's source = %+v, want its CEP and needs_reconnect, no token", b)
	}
	if c := readSource(t, app, w.c); len(c) != 0 {
		t.Errorf("store C's source = %+v, want no row", c)
	}
	setConnection(t, w.a, "connected", -time.Minute, tokenA, "kA")
	if a := readSource(t, app, w.a); len(a) != 1 || a[0].token != nil || a[0].keyID.Valid || a[0].state.String != "connected" {
		t.Errorf("store A's source once the token expired = %+v, want no token", a)
	}
}

// labelOf writes, as the superuser, an order of tenant with a Melhor Envio
// label in state whose Melhor Envio order id is providerID, and returns the
// shipment's id.
func labelOf(t *testing.T, tenant shared.TenantID, state, providerID string) string {
	t.Helper()
	return pick(t, `WITH `+cteCustomer+`, `+cteOrder+`
		INSERT INTO shipments (tenant_id, id, order_id, kind, state, carrier, service_ref, service_name, provider_order_id,
			created_by)
		SELECT tenant_id, gen_random_uuid(), id, 'label', $2, 'correios', '1', 'PAC', $3, gen_random_uuid() FROM o
		RETURNING id::text`, tenant.String(), state, providerID)
}

func newProviderID() string { return "ord_" + pgtest.NewID().String() }

// TestMelhorEnvioWebhookEvent: an event goes to the store of the label its
// Melhor Envio id names, once per shipment, kind and time; an id of no
// label (a typed shipment has none) is unknown; bad arguments are 22023.
func TestMelhorEnvioWebhookEvent(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	idA, idB := newProviderID(), newProviderID()
	labelA, labelB := labelOf(t, w.a, "generated", idA), labelOf(t, w.b, "posted", idB)
	typed := pick(t, `WITH `+cteCustomer+`, `+cteOrder+`, `+cteShipment+` SELECT id::text FROM sh`, w.a.String())
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	call := func(id, kind string, when any, code any) (string, error) {
		var out string
		err := inScopeCommit(t, app, appshared.Scope{}, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT melhor_envio_webhook_event($1, $2, $3, $4)`, id, kind, when, code).
				Scan(&out)
		})
		return out, err
	}
	for _, c := range []struct {
		name, id, kind string
		when           time.Time
		code           any
		want           string
	}{
		{"A's label", idA, "posted", at, "AA123456789BR", "stored"},
		{"A's label again", idA, "posted", at, "AA123456789BR", "duplicate"},
		{"A's label, delivered", idA, "delivered", at.Add(time.Hour), nil, "stored"},
		{"B's label", idB, "posted", at, nil, "stored"},
		{"no label of ours", newProviderID(), "posted", at, nil, "unknown"},
		{"a typed shipment's id", typed, "posted", at, nil, "unknown"},
	} {
		if got, err := call(c.id, c.kind, c.when, c.code); err != nil || got != c.want {
			t.Errorf("%s: %q (err %v), want %q", c.name, got, err, c.want)
		}
	}
	for name, args := range map[string][]any{
		"no id":           {"", "posted", at, nil},
		"an id too long":  {strings.Repeat("x", 101), "posted", at, nil},
		"an unknown kind": {idA, "returned", at, nil},
		"no time":         {idA, "posted", nil, nil},
		"a day ahead":     {idA, "posted", time.Now().Add(49 * time.Hour), nil},
		"a bad code":      {idA, "posted", at, "aa1"},
	} {
		if _, err := call(args[0].(string), args[1].(string), args[2], args[3]); sqlState(err) != "22023" {
			t.Errorf("%s: err = %v, want 22023", name, err)
		}
	}
	expectWebhookEvents(t, map[string]int{labelA: 2, labelB: 1, typed: 0})
}

func expectWebhookEvents(t *testing.T, want map[string]int) {
	t.Helper()
	for shipment, n := range want {
		rows := tableNames(t, env.Seeder(t).DB(), `SELECT id::text || ' ' || source || ' ' || coalesce(tracking_code, '-')
			FROM shipment_events WHERE shipment_id = $1`, shipment)
		if len(rows) != n {
			t.Errorf("events of shipment %s = %v, want %d", shipment, rows, n)
		}
		for _, row := range rows {
			parts := strings.Fields(row)
			if id, err := shared.ParseID(parts[0]); err != nil || id.Version() != 7 || parts[1] != "webhook" {
				t.Errorf("event %v: want a UUIDv7 from the webhook (err %v)", parts, err)
			}
		}
	}
}

// freightRules writes, as the superuser, store A's rules for the frete
// cases (besides the one seed gave it) and one of store B, and returns
// their ids: all of Brazil at R$ 25,00, free from R$ 500,00; Amazonas at
// R$ 15,00; Manaus's CEPs 69000000 to 69099999 at R$ 10,00; B's.
func freightRules(t *testing.T, w world) (all, uf, ranges, ofB string) {
	t.Helper()
	insert := `INSERT INTO shipping_rules (tenant_id, id, position, label, region, states, cep_ranges, price_cents, days,
		free_above_cents) VALUES ($1, gen_random_uuid(), $2, 'Regra', $3, $4::text[], $5::jsonb, $6, 3, $7) RETURNING id::text`
	all = pick(t, insert, w.a.String(), 1, "all", "{}", "[]", 2500, 50000)
	uf = pick(t, insert, w.a.String(), 2, "states", "{AM}", "[]", 1500, nil)
	ranges = pick(t, insert, w.a.String(), 3, "cep_ranges", "{}", `[{"from": "69000000", "to": "69099999"}]`, 1000, nil)
	ofB = pick(t, insert, w.b.String(), 1, "all", "{}", "[]", 999, nil)
	return all, uf, ranges, ofB
}

// withFreight is a store page delivery order to cep with a frete choice
// (none when source is empty) of price, and freight on the order; more
// overrides or adds columns.
func withFreight(source, service, cep string, price, freight int, more map[string]string) storeOrder {
	s := newStoreOrder()
	s.extra = map[string]string{
		"handover": "'delivery'", "delivery_address_id": "gen_random_uuid()",
		"delivery_address": `'{"cep": "` + cep + `"}'`, "freight_cents": strconv.Itoa(freight),
	}
	if source != "" {
		maps.Copy(s.extra, map[string]string{
			"shipping_source": "'" + source + "'", "shipping_service": "'" + service + "'",
			"shipping_service_name": "'Entrega local'", "shipping_price_cents": strconv.Itoa(price),
			"shipping_days": "3", "shipping_postal_code": "'" + cep + "'", "shipping_quoted_at": "now()",
			"shipping_lines_key": "repeat('a', 64)",
		})
	}
	if source == "melhor_envio" {
		s.extra["shipping_carrier"], s.extra["shipping_carrier_name"] = "'correios'", "'Correios'"
	}
	maps.Copy(s.extra, more)
	return s
}

// outcome names how the store page's order insert ended: ok, refused (by
// a policy, 42501) or check (a CHECK, 23514).
func outcome(err error) string {
	var se statementError
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &se) && se.stmt == "order" && refused(err):
		return "refused"
	case errors.As(err, &se) && se.stmt == "order" && sqlState(err) == "23514":
		return "check"
	}
	return err.Error()
}

// TestStoreOrderInsert_Freight: a store page order's freight is its frete
// choice, zero without one. A table choice must be a rule of the store
// whose region covers the destination CEP, by the CEP's own UF (section 11,
// H1) and the delivery address's own CEP, at the rule's price or at zero
// from "Grátis acima de"; a Melhor Envio choice passes with a service id
// while the store is connected (code design section 9's residue).
func TestStoreOrderInsert_Freight(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	all, uf, ranges, ofB := freightRules(t, w)
	below := map[string]string{"subtotal_cents": "40000"} // under all's "Grátis acima de" R$ 500,00
	pickup := map[string]string{"handover": "'pickup'"}   // the address stays, so only the frete's CHECK stops it
	cases := map[string]struct {
		s    storeOrder
		want string
	}{
		"no frete, a pickup":              {newStoreOrder(), "ok"},
		"no frete, a delivery":            {withFreight("", "", "69057000", 0, 0, nil), "ok"},
		"no frete, a typed freight":       {withFreight("", "", "69057000", 0, 500, nil), "refused"},
		"a rule at its price":             {withFreight("table", all, "69057000", 2500, 2500, below), "ok"},
		"a rule at a forged price":        {withFreight("table", all, "69057000", 1000, 1000, below), "refused"},
		"a rule, free above":              {withFreight("table", all, "69057000", 0, 0, nil), "ok"},
		"a rule, charged when free":       {withFreight("table", all, "69057000", 2500, 2500, nil), "refused"},
		"a freight that is not the frete": {withFreight("table", all, "69057000", 2500, 0, below), "refused"},
		"a UF rule, a CEP of its UF":      {withFreight("table", uf, "69057000", 1500, 1500, nil), "ok"},
		"a UF rule, a CEP of another":     {withFreight("table", uf, "01310100", 1500, 1500, nil), "refused"},
		"a CEP rule, inside":              {withFreight("table", ranges, "69050000", 1000, 1000, nil), "ok"},
		"a CEP rule, outside":             {withFreight("table", ranges, "69100000", 1000, 1000, nil), "refused"},
		"another store's rule":            {withFreight("table", ofB, "69057000", 999, 999, nil), "refused"},
		"an unknown rule":                 {withFreight("table", pgtest.NewID().String(), "69057000", 0, 0, nil), "refused"},
		"Melhor Envio":                    {withFreight("melhor_envio", "2", "69057000", 3190, 3190, nil), "ok"},
		"Melhor Envio, a bad service":     {withFreight("melhor_envio", "sedex", "69057000", 3190, 3190, nil), "refused"},
		"a choice on a pickup":            {withFreight("table", all, "69057000", 0, 0, pickup), "check"},
		"a CEP written with a hyphen": {withFreight("table", uf, "69057000", 1500, 1500,
			map[string]string{"delivery_address": `'{"cep": "69057-000"}'`}), "ok"},
		"quoted for another CEP than the address's": {withFreight("table", all, "69057000", 2500, 2500,
			map[string]string{"subtotal_cents": "40000", "delivery_address": `'{"cep": "01310100"}'`}), "refused"},
		"a rule at other days": {withFreight("table", uf, "69057000", 1500, 1500,
			map[string]string{"shipping_days": "5"}), "refused"},
		"a choice not whole":    {withFreight("table", all, "69057000", 0, 0, map[string]string{"shipping_lines_key": "NULL"}), "check"},
		"posted by the carrier": {withFreight("table", all, "69057000", 0, 0, map[string]string{"carrier_posted_at": "now()"}), "refused"},
		// 0033: no insert writes the delivery either (ADR 0041).
		"delivered by the carrier": {withFreight("table", all, "69057000", 0, 0, map[string]string{"carrier_delivered_at": "now()"}), "refused"},
	}
	for name, c := range cases {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := place(ctx, tx, w.a, c.s)
			return err
		})
		if got := outcome(err); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	// A Melhor Envio choice needs the store connected (security review of 11.4).
	setConnection(t, w.a, "needs_reconnect", time.Hour, pgtest.RandomHash(), "kA")
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := place(ctx, tx, w.a, withFreight("melhor_envio", "2", "69057000", 3190, 3190, nil))
		return err
	})
	if got := outcome(err); got != "refused" {
		t.Errorf("Melhor Envio while the store must reconnect: %s, want refused", got)
	}
}
