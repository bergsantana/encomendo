//go:build e2e

package e2e_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Plans and billing (ADR 0049) against the stack's fake Asaas, with
// BILLING_ENABLED on. Every case skips on a stack without it. What a real
// clock would take days or weeks to do, the cases do by SQL, as the
// platform could: a date of the subscription moves into the past, and the
// worker's next round (a restart of the worker runs one at once, where the
// loop alone waits 15 minutes) takes the step due. Everything else goes
// through the API, the worker and the fake, as the Dono's browser and
// Asaas would.
//
// The stack needs the compose profile "payments" (the fake Asaas), the
// worker running with BILLING_ENABLED=true and BILLING_LIVE_SINCE on or
// before today, and E2E_WORKER_RESTART_CMD, a shell command that restarts
// the worker, for example
//
//	docker compose --env-file .env -f deploy/docker-compose.yml restart worker
//
// Cases that look at the ads routes need META_ENABLED=true (profile "ads");
// without it that check is logged and left out. Cases that look at the
// store page taking orders need ASAAS_ENABLED=true.

// workerRestartCmd restarts the stack's worker; empty skips the cases.
var workerRestartCmd = env("E2E_WORKER_RESTART_CMD", "")

// brazil is the billing day's clock: billing.Zone is a fixed UTC-3.
var brazil = time.FixedZone("BRT", -3*60*60)

// billingToday is today's billing day, as the worker counts it.
func billingToday() time.Time {
	n := time.Now().In(brazil)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func isoDate(d time.Time) string { return d.Format("2006-01-02") }

// platformSQL runs one statement against exactly one row as the platform's
// superuser. Triggers are off for it (session_replication_role replica):
// the guard that keeps staff from moving a subscription's dates does not
// apply to the platform, and the cases move only dates, never a state.
func platformSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("pgx", platformDBURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck // after a commit it only reports the closed transaction
	if _, err := tx.ExecContext(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	res, err := tx.ExecContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("%s changed %d rows (%v), want 1", query, n, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// platformScalar reads one value as the platform's superuser.
func platformScalar(t *testing.T, query string, args ...any) string {
	t.Helper()
	db, err := sql.Open("pgx", platformDBURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v sql.NullString
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v.String
}

const brazilToday = `(now() AT TIME ZONE 'America/Sao_Paulo')::date`

// billingStore is a store with a published page and a Dono, with billing
// on: the subscription is made and waiting for its trial to start.
type billingStore struct {
	*storeSeller
	id string
}

// billingSkip is why billing cannot run here, once a store found out; the
// cases are not parallel, so no lock guards it.
var billingSkip string

// newBillingStore makes a store and waits for its subscription, skipping t
// when the stack has no billing. The first call decides for every case, so
// a stack without billing waits only once.
func newBillingStore(t *testing.T) *billingStore {
	t.Helper()
	if workerRestartCmd == "" {
		t.Skip("set E2E_WORKER_RESTART_CMD to a command that restarts the worker (see billing_test.go)")
	}
	if res, err := client.Get(fakeAsaasURL + "/dev"); err != nil {
		t.Skipf("the fake Asaas is not reachable at %s: start the stack with COMPOSE_PROFILES=payments (%v)", fakeAsaasURL, err)
	} else {
		res.Body.Close()
	}
	if billingSkip != "" {
		t.Skip(billingSkip)
	}
	s := newStoreSeller(t)
	s.publish(t)
	b := &billingStore{storeSeller: s}
	b.id = platformScalar(t, `SELECT id::text FROM tenants WHERE slug = $1`, s.slug)
	deadline := time.Now().Add(60 * time.Second)
	for {
		a := call(t, "GET", "/api/v1/admin/plan", nil, s.owner.access)
		if a.Status == 200 {
			return b
		}
		if time.Now().After(deadline) {
			// A 404 is a stack with billing off, or a worker that does not
			// make subscriptions: either way, nothing here can run.
			billingSkip = fmt.Sprintf("billing is off on this stack (GET /admin/plan = %d %v): start it with BILLING_ENABLED=true", a.Status, a.Body)
			t.Skip(billingSkip)
		}
		time.Sleep(time.Second)
	}
}

// restartWorker restarts the worker, whose first round takes every billing
// step due at once.
func restartWorker(t *testing.T) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "sh", "-c", workerRestartCmd).CombinedOutput()
	if err != nil {
		t.Fatalf("E2E_WORKER_RESTART_CMD: %v\n%s", err, out)
	}
}

// roundNow makes the store's next billing step due and has the worker take
// it.
func (b *billingStore) roundNow(t *testing.T) {
	t.Helper()
	platformSQL(t, `UPDATE subscriptions SET next_action_at = now() - interval '1 minute' WHERE tenant_id = $1`, b.id)
	restartWorker(t)
}

func (b *billingStore) plan(t *testing.T) answer {
	t.Helper()
	return must(t, call(t, "GET", "/api/v1/admin/plan", nil, b.owner.access), 200, "read the plan")
}

func (b *billingStore) billing(t *testing.T) answer {
	t.Helper()
	return must(t, call(t, "GET", "/api/v1/admin/billing", nil, b.owner.access), 200, "read Plano")
}

// waitState waits until the plan reads state.
func (b *billingStore) waitState(t *testing.T, state string) {
	t.Helper()
	eventually(t, "the plan reads "+state, func() bool {
		a := call(t, "GET", "/api/v1/admin/plan", nil, b.owner.access)
		return a.Status == 200 && a.str("state") == state
	})
}

// tenant reads the store's status and rate, which only Postgres writes.
func (b *billingStore) tenant(t *testing.T) (status string, fee string) {
	t.Helper()
	return platformScalar(t, `SELECT status FROM tenants WHERE id = $1`, b.id),
		platformScalar(t, `SELECT fee_basis_points::text FROM tenants WHERE id = $1`, b.id)
}

func (b *billingStore) wantTenant(t *testing.T, status, fee string) {
	t.Helper()
	if s, f := b.tenant(t); s != status || f != fee {
		t.Errorf("the store is %q at %s basis points, want %q at %s", s, f, status, fee)
	}
}

// startTrial has the worker start the store's 14 days.
func (b *billingStore) startTrial(t *testing.T) {
	t.Helper()
	restartWorker(t)
	eventually(t, "the trial starts", func() bool {
		a := call(t, "GET", "/api/v1/admin/plan", nil, b.owner.access)
		return a.Status == 200 && a.str("trialEndsAt") != ""
	})
}

// endTrial moves the trial's end to today, and with it the day of a plan
// chosen during the trial, and has the worker end it.
func (b *billingStore) endTrial(t *testing.T) {
	t.Helper()
	platformSQL(t, `UPDATE subscriptions SET trial_ends_on = `+brazilToday+`,
		pending_effective_on = CASE WHEN pending_plan_key IS NULL THEN NULL ELSE `+brazilToday+` END,
		cancel_effective_on = CASE WHEN cancel_effective_on IS NULL THEN NULL ELSE `+brazilToday+` END,
		next_action_at = now() - interval '1 minute' WHERE tenant_id = $1 AND state = 'trialing'`, b.id)
	restartWorker(t)
	b.waitState(t, "active")
}

// fillDetails gives the Dados de cobrança, as the Dono's form does.
func (b *billingStore) fillDetails(t *testing.T) answer {
	t.Helper()
	a := must(t, callWith(t, "PUT", "/api/v1/admin/billing/details", map[string]any{
		"name": "Ana Souza", "email": b.owner.email, "document": e2eDocument, "acceptedTerms": true,
	}, b.owner.access, map[string]string{"Idempotency-Key": unique("dados")}), 200, "fill the Dados de cobrança")
	if strings.Contains(string(mustJSON(t, a.Body)), e2eDocument["value"].(string)) {
		t.Errorf("the Dados de cobrança carry the whole document: %v", a.Body)
	}
	return a
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// invoice returns the store's open invoice of kind, or nil.
func (b *billingStore) invoice(t *testing.T, kind string) map[string]any {
	t.Helper()
	open, _ := b.billing(t).Body["openInvoices"].([]any)
	for _, o := range open {
		if inv, _ := o.(map[string]any); inv["kind"] == kind {
			return inv
		}
	}
	return nil
}

// pay presses "Pagar" on the invoice and returns the fake's id of the
// payment behind it.
func (b *billingStore) pay(t *testing.T, invoice string, body map[string]any) (answer, string) {
	t.Helper()
	a := must(t, callWith(t, "POST", "/api/v1/admin/billing/invoices/"+invoice+"/pay", body, b.owner.access,
		map[string]string{"Idempotency-Key": unique("pagar")}), 200, "pay the invoice")
	m := billingPaymentPage.FindStringSubmatch(a.str("invoiceUrl"))
	if m == nil {
		t.Fatalf("no fake payment id in the invoice page %q", a.str("invoiceUrl"))
	}
	return a, m[1]
}

// billingPaymentPage is Asaas's page of a payment on the fake: /i/{id}.
var billingPaymentPage = regexp.MustCompile(`/i/(pay_[A-Za-z0-9_]+)$`)

// payOnFake pays the invoice on the fake as the Dono's bank would, and
// waits until Encomendo reads it paid.
func (b *billingStore) payOnFake(t *testing.T, invoice, action string) {
	t.Helper()
	_, id := b.pay(t, invoice, map[string]any{"mode": "any"})
	fakePost(t, "/dev/payments/"+id+"/"+action, nil)
	b.waitPaid(t, invoice)
}

func (b *billingStore) waitPaid(t *testing.T, invoice string) {
	t.Helper()
	eventually(t, "the invoice reads paid", func() bool {
		list := call(t, "GET", "/api/v1/admin/billing/invoices", nil, b.owner.access)
		items, _ := list.Body["items"].([]any)
		for _, it := range items {
			if inv, _ := it.(map[string]any); inv["id"] == invoice && inv["state"] == "paid" {
				return true
			}
		}
		return false
	})
}

// paidBasico takes a store through its trial's end to a paid Básico mensal.
func (b *billingStore) paidBasico(t *testing.T) {
	t.Helper()
	b.endTrial(t)
	b.fillDetails(t)
	first := b.invoice(t, "first")
	if first == nil {
		t.Fatalf("no first invoice after the trial: %v", b.billing(t).Body)
	}
	b.payOnFake(t, first["id"].(string), "pay")
	b.wantTenant(t, "active", "100")
}

// planOffer returns the catalogue row of plan and cycle, as the Dono's
// cards carry it.
func (b *billingStore) planOffer(t *testing.T, plan, cycle string) map[string]any {
	t.Helper()
	offers, _ := b.billing(t).Body["plans"].([]any)
	for _, o := range offers {
		if p, _ := o.(map[string]any); p["plan"] == plan && p["cycle"] == cycle {
			return map[string]any{"plan": plan, "cycle": cycle, "version": p["version"]}
		}
	}
	t.Fatalf("no %s %s in the catalogue: %v", plan, cycle, offers)
	return nil
}

func (b *billingStore) change(t *testing.T, plan, cycle string) answer {
	t.Helper()
	return callWith(t, "PUT", "/api/v1/admin/billing/plan", b.planOffer(t, plan, cycle), b.owner.access,
		map[string]string{"Idempotency-Key": unique("plano")})
}

func hasFeature(a answer, feature string) bool {
	list, _ := a.Body["features"].([]any)
	for _, f := range list {
		if f == feature {
			return true
		}
	}
	return false
}

func wantProblem(t *testing.T, a answer, status int, code, what string) {
	t.Helper()
	if a.Status != status || a.str("code") != code {
		t.Errorf("%s = %d %v, want %d %s", what, a.Status, a.Body, status, code)
	}
}

// A store's trial starts at 70 basis points and ends, with nothing chosen,
// on Básico mensal (Q1); the Dono fills the Dados de cobrança and pays the
// first invoice on Asaas's page, and the store is active at the plan's
// rate.
func TestBilling_TrialEndsOnBasicoAndTheFirstInvoiceIsPaid(t *testing.T) {
	b := newBillingStore(t)

	if a := b.plan(t); a.str("state") != "trialing" || a.str("plan") != "profissional" {
		t.Fatalf("a new store's plan = %v, want trialing Profissional", a.Body)
	}
	b.startTrial(t)
	trial := b.plan(t)
	if !hasFeature(trial, "ads") {
		t.Errorf("the trial's features = %v, want Profissional's", trial.Body["features"])
	}
	if days := platformScalar(t, `SELECT (trial_ends_on - `+brazilToday+`)::text FROM subscriptions WHERE tenant_id = $1`, b.id); days != "14" {
		t.Errorf("the trial ends in %s days, want 14", days)
	}
	b.wantTenant(t, "active", "70")

	b.endTrial(t)
	ended := b.plan(t)
	if ended.str("plan") != "basico" || ended.str("cycle") != "monthly" || hasFeature(ended, "ads") {
		t.Errorf("after a trial with no choice the plan = %v, want Básico mensal with no ads", ended.Body)
	}
	first := b.invoice(t, "first")
	if first == nil || first["amountCents"] != float64(5000) || first["dueOn"] != isoDate(billingToday()) {
		t.Fatalf("the first invoice = %v, want R$ 50,00 due today", first)
	}
	b.wantTenant(t, "active", "100")

	// Paying needs the Dados de cobrança first.
	wantProblem(t, callWith(t, "POST", "/api/v1/admin/billing/invoices/"+first["id"].(string)+"/pay", map[string]any{"mode": "any"},
		b.owner.access, map[string]string{"Idempotency-Key": unique("pagar")}), 409, "billing_details_required", "paying with no details")
	details := b.fillDetails(t)
	if d, _ := details.Body["details"].(map[string]any); d["name"] != "Ana Souza" || d["document"] == e2eDocument["value"] {
		t.Errorf("the Dados de cobrança = %v, want the name and a masked document", details.Body["details"])
	}

	b.payOnFake(t, first["id"].(string), "pay")
	paid := b.plan(t)
	if paid.str("state") != "active" || paid.str("periodEnd") == "" {
		t.Errorf("after paying the plan = %v, want active with a period", paid.Body)
	}
	b.wantTenant(t, "active", "100")
	if b.invoice(t, "first") != nil {
		t.Error("the first invoice is still open after it was paid")
	}
}

// An invoice that stays unpaid makes the subscription past due, then
// suspends the store (status unpaid): staff are refused, the Dono reaches
// only Plano, and the store page takes no orders. Paying reactivates it.
func TestBilling_UnpaidStoreIsSuspendedAndReactivatedByPaying(t *testing.T) {
	b := newBillingStore(t)
	payments := paymentsOn(t, b.owner)
	if payments {
		approveAccount(t, b.owner, b.slug)
	}
	staff := addStaff(t, b.owner)
	b.endTrial(t)
	b.fillDetails(t)
	first := b.invoice(t, "first")["id"].(string)
	// The Dono opened Asaas's page and left; Asaas reports the payment
	// overdue.
	_, payment := b.pay(t, first, map[string]any{"mode": "any"})
	fakePost(t, "/dev/payments/"+payment+"/overdue", nil)
	takesOrders := func(want bool) {
		t.Helper()
		if !payments {
			return
		}
		page := must(t, site(t, "GET", b.slug, "/api/v1/store/page", nil, ""), 200, "the store page")
		if page.Body["published"] != true || page.Body["takesOrders"] != want {
			t.Errorf("the store page = published %v, takes orders %v, want published and takes orders %v", page.Body["published"], page.Body["takesOrders"], want)
		}
	}
	takesOrders(true)

	// Past due: the day after the due date. The store still works.
	platformSQL(t, `UPDATE billing_invoices SET due_date = `+brazilToday+` - 1 WHERE tenant_id = $1 AND state = 'open'`, b.id)
	b.roundNow(t)
	b.waitState(t, "past_due")
	if grace := b.plan(t).str("graceEndsAt"); grace != isoDate(billingToday().AddDate(0, 0, 7)) {
		t.Errorf("the grace ends %s, want 7 days from today", grace)
	}
	must(t, call(t, "GET", "/api/v1/admin/settings", nil, staff.access), 200, "staff while past due")
	b.wantTenant(t, "active", "100")

	// The grace is over: suspended.
	platformSQL(t, `UPDATE subscriptions SET grace_ends_on = `+brazilToday+` - 1 WHERE tenant_id = $1`, b.id)
	b.roundNow(t)
	b.waitState(t, "suspended")
	b.wantTenant(t, "unpaid", "100")
	for who, tok := range map[string]string{"staff": staff.access, "the Dono": b.owner.access} {
		wantProblem(t, call(t, "GET", "/api/v1/admin/settings", nil, tok), 403, "tenant_unpaid", who+" on a settings read")
	}
	// Only the Dono reaches Plano (ADR 0049 section 8).
	wantProblem(t, call(t, "GET", "/api/v1/admin/plan", nil, staff.access), 403, "tenant_unpaid", "staff reading the plan while unpaid")
	must(t, call(t, "GET", "/api/v1/admin/plan", nil, b.owner.access), 200, "the Dono reading the plan while unpaid")
	must(t, call(t, "GET", "/api/v1/admin/billing", nil, b.owner.access), 200, "the Dono reading Plano while unpaid")
	takesOrders(false)
	cart := []any{map[string]any{"itemId": b.item, "quantity": 1}}
	quote := must(t, site(t, "POST", b.slug, "/api/v1/store/quote", map[string]any{"lines": cart, "handover": "pickup"}, ""), 200, "the cart still quotes")
	placed, _ := siteCall(t, "POST", b.slug, "/api/v1/store/orders", map[string]any{
		"lines": cart, "handover": "pickup",
		"contact":  map[string]any{"name": "Maria Souza", "phone": "5592988887777", "document": e2eDocument},
		"expected": map[string]any{"totalCents": cents(quote.Body, "total"), "readyBy": quote.str("readyBy")},
	}, "", "", map[string]string{"Idempotency-Key": unique("sem-pagar")})
	wantProblem(t, placed, 409, "store_not_taking_orders", "an order on an unpaid store")

	// The Dono pays the same invoice, the payment Asaas still holds.
	if inv := b.invoice(t, "first"); inv == nil || inv["id"] != first {
		t.Fatalf("the open invoice while suspended = %v, want the first one", inv)
	}
	_, again := b.pay(t, first, map[string]any{"mode": "any"})
	if again != payment {
		t.Errorf("paying again made payment %s, want the pending one %s reused", again, payment)
	}
	fakePost(t, "/dev/payments/"+again+"/pay", nil)
	b.waitState(t, "active")
	b.wantTenant(t, "active", "100")
	must(t, call(t, "GET", "/api/v1/admin/settings", nil, staff.access), 200, "staff after the payment")
	if start := b.billing(t).str("periodEnd"); start == "" {
		t.Error("the reactivated subscription has no period")
	}
	takesOrders(true)
}

// Básico has no ads, leads or campaigns: their routes answer 403
// plan_feature_unavailable. An upgrade to Profissional takes effect at
// once, drops the rate, opens them, and issues the proration invoice.
func TestBilling_BasicoRefusesAdsAndAnUpgradeOpensThem(t *testing.T) {
	b := newBillingStore(t)
	b.paidBasico(t)

	ads := func() answer { return call(t, "GET", "/api/v1/admin/ads", nil, b.owner.access) }
	adsServed := ads().Status != 404
	if adsServed {
		wantProblem(t, ads(), 403, "plan_feature_unavailable", "the ads list on Básico")
	} else {
		t.Log("META_ENABLED is off on this stack: the ads routes answer 404 and the plan gate is not checked")
	}
	if a := b.plan(t); hasFeature(a, "ads") || hasFeature(a, "leads") || hasFeature(a, "campaigns") {
		t.Errorf("Básico's features = %v, want none", a.Body["features"])
	}

	profissional := b.planOffer(t, "profissional", "monthly")
	preview := must(t, call(t, "POST", "/api/v1/admin/billing/plan-change/preview", profissional, b.owner.access), 200, "preview the upgrade")
	charge, _ := preview.Body["chargeCents"].(float64)
	if preview.str("effective") != "now" || charge < 500 || charge > 6000 || preview.Body["feeBasisPoints"] != float64(70) {
		t.Errorf("the upgrade's preview = %v, want now, between R$ 5,00 and R$ 60,00, at 70", preview.Body)
	}

	changed := must(t, b.change(t, "profissional", "monthly"), 200, "upgrade to Profissional")
	if changed.str("plan") != "profissional" || !hasFeature(changed, "ads") || !hasFeature(changed, "leads") || !hasFeature(changed, "campaigns") {
		t.Errorf("after the upgrade the plan = %v, want Profissional with its features", changed.Body)
	}
	proration := b.invoice(t, "proration")
	if proration == nil || proration["amountCents"] != charge {
		t.Fatalf("the proration invoice = %v, want %v cents as previewed", proration, charge)
	}
	b.wantTenant(t, "active", "70")
	if adsServed {
		if a := ads(); a.Status == 403 {
			t.Errorf("the ads list on Profissional = %d %v, want it allowed", a.Status, a.Body)
		}
	}

	// One change at a time: the next waits for the proration to be paid.
	wantProblem(t, b.change(t, "avancado", "monthly"), 409, "billing_invoice_open", "a second upgrade with the proration open")
	b.payOnFake(t, proration["id"].(string), "pay")
	if b.invoice(t, "proration") != nil {
		t.Error("the proration invoice is still open after it was paid")
	}
	b.wantTenant(t, "active", "70")
}

// The Dono cancels at the end of the paid period and takes it back; a
// cancel that takes effect makes the store unpaid, and choosing a plan and
// paying brings it back.
func TestBilling_CancelAtPeriodEndWithdrawAndReactivate(t *testing.T) {
	b := newBillingStore(t)
	b.paidBasico(t)
	staff := addStaff(t, b.owner)

	view := b.billing(t)
	periodEnd := view.str("periodEnd")
	outcome, _ := view.Body["cancelOutcome"].(map[string]any)
	if outcome["effectiveOn"] != periodEnd || outcome["atOnce"] != false {
		t.Fatalf("the cancel's outcome = %v, want the period's end %s and not at once", outcome, periodEnd)
	}
	cancel := func(version any) answer {
		return call(t, "POST", "/api/v1/admin/billing/cancel", map[string]any{"version": version}, b.owner.access)
	}
	marked := must(t, cancel(view.Body["version"]), 200, "cancel at the period's end")
	if marked.str("state") != "active" || marked.str("cancelOn") != periodEnd {
		t.Errorf("after cancelling the plan = %v, want active and cancelling on %s", marked.Body, periodEnd)
	}
	wantProblem(t, b.change(t, "profissional", "monthly"), 409, "billing_cancel_pending", "a plan change with a cancel pending")
	b.wantTenant(t, "active", "100")

	// "Manter a assinatura".
	kept := must(t, call(t, "DELETE", fmt.Sprintf("/api/v1/admin/billing/cancel?version=%v", marked.Body["version"]), nil, b.owner.access), 200, "keep the subscription")
	if kept.str("cancelOn") != "" || kept.str("state") != "active" {
		t.Errorf("after keeping the plan = %v, want no cancel", kept.Body)
	}

	// Cancel again, and let the period end: the cancel takes effect.
	marked = must(t, cancel(kept.Body["version"]), 200, "cancel again")
	platformSQL(t, `UPDATE billing_invoices SET period_start = period_start - interval '1 month', period_end = period_end - interval '1 month'
		WHERE tenant_id = $1 AND kind = 'first' AND state = 'paid'`, b.id)
	platformSQL(t, `UPDATE subscriptions SET period_start = period_start - interval '1 month', period_end = period_end - interval '1 month',
		cancel_effective_on = `+brazilToday+` WHERE tenant_id = $1`, b.id)
	b.roundNow(t)
	b.waitState(t, "cancelled")
	b.wantTenant(t, "unpaid", "100")
	wantProblem(t, call(t, "GET", "/api/v1/admin/settings", nil, staff.access), 403, "tenant_unpaid", "staff on a cancelled store")
	wantProblem(t, call(t, "POST", "/api/v1/admin/billing/cancel", map[string]any{"version": b.billing(t).Body["version"]}, b.owner.access),
		409, "billing_not_cancellable", "cancelling a cancelled subscription")

	// Choose a plan and pay: the reactivation.
	must(t, b.change(t, "profissional", "monthly"), 200, "choose a plan to reactivate")
	reactivation := b.invoice(t, "reactivation")
	if reactivation == nil || reactivation["amountCents"] != float64(11000) {
		t.Fatalf("the reactivation invoice = %v, want R$ 110,00", reactivation)
	}
	b.payOnFake(t, reactivation["id"].(string), "pay")
	b.waitState(t, "active")
	if a := b.plan(t); a.str("plan") != "profissional" || a.str("cancelOn") != "" {
		t.Errorf("after reactivating the plan = %v, want Profissional with no cancel", a.Body)
	}
	b.wantTenant(t, "active", "70")
	must(t, call(t, "GET", "/api/v1/admin/settings", nil, staff.access), 200, "staff after the reactivation")
}

// A yearly invoice is paid by card in 12x: the Dono pays the "Acréscimo do
// cartão" on top, which never counts towards the invoice.
func TestBilling_YearlyInvoiceInTwelveInstallmentsWithTheSurcharge(t *testing.T) {
	b := newBillingStore(t)
	b.fillDetails(t)
	b.startTrial(t)
	// Chosen during the trial, it takes effect at the trial's end.
	chosen := must(t, b.change(t, "basico", "yearly"), 200, "choose Básico anual in the trial")
	if p, _ := chosen.Body["pendingChange"].(map[string]any); p["plan"] != "basico" || p["cycle"] != "yearly" {
		t.Fatalf("the pending change = %v, want Básico anual", chosen.Body["pendingChange"])
	}
	b.endTrial(t)
	first := b.invoice(t, "first")
	if first == nil || first["amountCents"] != float64(50000) || first["allowsInstallments"] != true {
		t.Fatalf("the first invoice = %v, want R$ 500,00 payable in installments", first)
	}
	id := first["id"].(string)

	lines := must(t, call(t, "GET", "/api/v1/admin/billing/invoices/"+id+"/installments", nil, b.owner.access), 200, "the installment lines")
	items, _ := lines.Body["items"].([]any)
	if len(items) != 12 {
		t.Fatalf("the installment lines = %v, want 12", items)
	}
	twelve, _ := items[11].(map[string]any)
	surcharge, _ := twelve["surchargeCents"].(float64)
	if one, _ := items[0].(map[string]any); one["surchargeCents"] != float64(0) || surcharge <= 0 || twelve["totalCents"] != float64(50000)+surcharge {
		t.Fatalf("the lines 1x and 12x = %v and %v, want no surcharge in 1x and one in 12x on top of R$ 500,00", one, twelve)
	}

	paid, payment := b.pay(t, id, map[string]any{"mode": "card_installments", "installments": 12})
	if paid.Body["totalCents"] != twelve["totalCents"] || paid.Body["surchargeCents"] != twelve["surchargeCents"] {
		t.Errorf("the payment = %v, want the 12x line %v", paid.Body, twelve)
	}
	fakePost(t, "/dev/payments/"+payment+"/pay-card", nil)
	b.waitPaid(t, id)
	stored := platformScalar(t, `SELECT installments || ':' || surcharge_cents FROM billing_payments WHERE tenant_id = $1 AND state = 'confirmed'`, b.id)
	if want := fmt.Sprintf("12:%d", int64(surcharge)); stored != want {
		t.Errorf("the confirmed payment keeps %q, want %q", stored, want)
	}
	if amount := platformScalar(t, `SELECT amount_cents::text FROM billing_invoices WHERE tenant_id = $1 AND id = $2`, b.id, id); amount != "50000" {
		t.Errorf("the invoice's amount is %s after the surcharge, want 50000", amount)
	}
	b.wantTenant(t, "active", "85")
}

// addStaff invites a Funcionário to the owner's store and returns the
// session that accepted.
func addStaff(t *testing.T, owner *session) *session {
	t.Helper()
	email := unique("funcionaria") + "@teste.encomendo.local"
	must(t, call(t, "POST", "/api/v1/admin/invitations", map[string]any{"email": email, "role": "staff"}, owner.access), 201, "invite")
	joined := &session{email: email, password: "segredo-forte-2"}
	joined.take(must(t, call(t, "POST", "/auth/invitations/accept", map[string]any{
		"token": invitationLink(t, email), "name": "Bia Lima", "password": joined.password, "refreshTransport": "body",
	}, ""), 200, "accept"))
	return joined
}
