//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/contract/campaignsports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// campaignsHarness is the campaigns persistence on real rows, as
// encomendo_app, against RLS, the constraints, the triggers, the column
// grants and the two functions of 0039.
func campaignsHarness(w *orderWorld) campaignsports.Harness {
	return campaignsports.Harness{
		Accounts: postgres.NewWhatsAppAccounts(), Asking: postgres.NewNewsAsking(), Consents: postgres.NewConsents(),
		Templates: postgres.NewMessageTemplates(), Campaigns: postgres.NewCampaigns(),
		Recipients: postgres.NewCampaignRecipients(system.NewIDs()), Audience: postgres.NewCampaignAudience(),
		Inbox: postgres.NewWhatsAppWebhooks(w.tx), Events: postgres.NewWhatsAppEvents(), Tx: w.tx,
		NewID: orderedID, NewMetaID: orderedNumber, Now: dbNow,
		NewStore: func(t *testing.T) campaignsports.Store {
			tenant, user := w.store(t)
			return campaignsports.Store{Tenant: tenant, User: user}
		},
		Customer: func(t *testing.T, s campaignsports.Store, phone, name string, orders ...campaignsports.Order) {
			id := pgtest.NewID()
			if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
				VALUES ($1, $2, $3, $4)`, s.Tenant.String(), id.String(), name, phone); err != nil {
				t.Fatal(err)
			}
			for _, o := range orders {
				seedOrder(t, w.seed.DB(), s.Tenant, shared.CustomerID(id), o.PlacedAt, o.Cancelled)
			}
		},
		Lead: func(t *testing.T, s campaignsports.Store, phone, name string, status leads.Status, erased bool) shared.ID {
			return seedLead(t, w, s.Tenant, phone, name, status, erased)
		},
		Place: func(t *testing.T, s campaignsports.Store, fn func(ctx context.Context, o shared.OrderID, n int) error) error {
			return placeAnd(t, w, s.Tenant, fn)
		},
	}
}

// seedLead inserts, as the superuser, an Interessado of tenant; an erased
// one has no name or phone.
func seedLead(t *testing.T, w *orderWorld, tenant shared.TenantID, phone, name string, status leads.Status, erased bool) shared.ID {
	t.Helper()
	id := orderedID()
	var err error
	if erased {
		_, err = w.seed.DB().ExecContext(t.Context(), `INSERT INTO leads (tenant_id, id, status, source_kind,
			last_activity_at, anonymized_at, created_at) VALUES ($1, $2, $3, 'meta_form', now(), now(), now())`,
			tenant.String(), id.String(), string(status))
	} else {
		_, err = w.seed.DB().ExecContext(t.Context(), `INSERT INTO leads (tenant_id, id, name, phone, status, source_kind,
			last_activity_at, created_at) VALUES ($1, $2, $3, $4, $5, 'meta_form', now(), now())`,
			tenant.String(), id.String(), name, phone, string(status))
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// placeAnd places a store page order of tenant, as the store page does, and
// runs fn in the same transaction. The store gets an approved Asaas account
// first: its page takes orders only then (ADR 0048).
func placeAnd(t *testing.T, w *orderWorld, tenant shared.TenantID, fn func(ctx context.Context, o shared.OrderID, n int) error) error {
	t.Helper()
	approveAccount(t, w.seed.DB(), tenant)
	w.mu.Lock()
	customer := w.customers[tenant]
	w.mu.Unlock()
	scope := appshared.Scope{TenantID: tenant, Store: true}
	return w.tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
		n, err := w.orders.NextNumber(ctx, tenant)
		if err != nil {
			return err
		}
		spec := testkit.NewOrder().FromStore().WithItems(1).Spec(t)
		spec.Tenant, spec.Customer, spec.Number, spec.Workflow = tenant, customer, n, w.wf
		spec.Tracking = shared.SecretHash(pgtest.RandomHash())
		o, err := order.New(spec)
		if err != nil {
			return err
		}
		if err := w.orders.InsertFromStore(ctx, o); err != nil {
			return err
		}
		return fn(ctx, o.ID(), int(n))
	})
}

// The campaigns persistence's contract (0039), the same suites the
// in-memory fakes pass.
func TestCampaigns_Contract(t *testing.T) {
	w := newOrderWorld(t)
	campaignsports.Run(t, func(*testing.T) campaignsports.Harness { return campaignsHarness(w) })
}

// TestPlatformStores_Campaigns: the worker's lists name the stores with
// WhatsApp events (not leadgen ones), with a campaign whose window has come,
// with an account, and with recipients to erase; and the leads side reads
// leadgen events only.
func TestPlatformStores_Campaigns(t *testing.T) {
	w := newOrderWorld(t)
	h := campaignsHarness(w)
	db := w.seed.DB()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	withEvent, _ := w.store(t)
	exec(`INSERT INTO meta_events (tenant_id, id, kind, ref_id, status, dedupe_key)
		VALUES ($1, gen_random_uuid(), 'message_status', 'wamid.1', 'read', 'wamid.1:read')`, withEvent.String())
	leadgenOnly, _ := w.store(t)
	exec(`INSERT INTO meta_events (tenant_id, id, kind, leadgen_id) VALUES ($1, gen_random_uuid(), 'leadgen', $2)`,
		leadgenOnly.String(), orderedNumber())
	exec(`INSERT INTO meta_connections (tenant_id, state, business_id, token_ciphertext, token_key_id, connected_by,
		connected_at, page_id, page_name, ad_account_id, ad_account_name, ad_account_currency, dataset_id, dataset_name)
		VALUES ($1, 'connected', '4242', '\x01', 'k1', gen_random_uuid(), now(), $2, 'P', 'act_1', 'C', 'BRL', '9', 'D')`,
		withEvent.String(), orderedNumber())

	ready, readyUser := w.store(t)
	waiting, waitingUser := w.store(t)
	finished, finishedUser := w.store(t)
	for _, s := range []campaignsports.Store{{Tenant: ready, User: readyUser}, {Tenant: waiting, User: waitingUser}} {
		harnessSending(t, h, s)
	}
	exec(`UPDATE campaigns SET next_send_at = now() + interval '1 hour', wait_reason = 'window' WHERE tenant_id = $1`, waiting.String())
	done := harnessSending(t, h, campaignsports.Store{Tenant: finished, User: finishedUser})
	exec(`UPDATE campaigns SET status = 'sent', finished_at = now() - interval '31 days' WHERE id = $1`, done.String())

	exec(`UPDATE campaigns SET started_at = now() - interval '31 days' WHERE tenant_id = $1 AND status = 'sending'`, ready.String())

	platform := postgres.NewPlatformStores(openPlatform(t))
	stalled, err := platform.WithCampaignsToCancel(t.Context(), time.Now().Add(-30*24*time.Hour))
	if err != nil || !slices.Contains(stalled, ready) || slices.Contains(stalled, waiting) || slices.Contains(stalled, finished) {
		t.Errorf("WithCampaignsToCancel = %v, %v", stalled, err)
	}
	events, err := platform.WithWhatsAppEventsToApply(t.Context())
	if err != nil || !slices.Contains(events, withEvent) || slices.Contains(events, leadgenOnly) {
		t.Errorf("WithWhatsAppEventsToApply = %v, %v", events, err)
	}
	leadStores, err := platform.WithLeadEventsToApply(t.Context())
	if err != nil || slices.Contains(leadStores, withEvent) {
		t.Errorf("WithLeadEventsToApply lists a store with WhatsApp events only: %v, %v", leadStores, err)
	}
	send, err := platform.WithCampaignsToSend(t.Context(), time.Now())
	if err != nil || !slices.Contains(send, ready) || slices.Contains(send, waiting) || slices.Contains(send, finished) {
		t.Errorf("WithCampaignsToSend = %v, %v", send, err)
	}
	accounts, err := platform.WithWhatsAppAccounts(t.Context())
	if err != nil || slices.Contains(accounts, ready) {
		t.Errorf("WithWhatsAppAccounts lists a store with no account: %v, %v", accounts, err)
	}
	erase, err := platform.WithRecipientsToErase(t.Context(), time.Now().Add(-30*24*time.Hour))
	if err != nil || !slices.Contains(erase, finished) || slices.Contains(erase, ready) {
		t.Errorf("WithRecipientsToErase = %v, %v", erase, err)
	}

	scope := appshared.WithScope(context.Background(), appshared.Scope{TenantID: withEvent, System: true})
	err = w.tx.WithinTx(scope, func(ctx context.Context) error {
		got, err := postgres.NewLeadEvents().Pending(ctx, 10)
		if err == nil && len(got) != 0 {
			t.Errorf("the leads side read %d WhatsApp events", len(got))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// harnessSending starts a campaign of s with one recipient and returns its
// id.
func harnessSending(t *testing.T, h campaignsports.Harness, s campaignsports.Store) shared.ID {
	t.Helper()
	tpl, err := campaigns.NewTemplate(campaigns.TemplateSpec{
		TenantID: s.Tenant, ID: orderedID(), Name: "Natal", Body: "Oi, {{1}}! Chegou.", WABAID: "1", CreatedBy: s.User,
	}, dbNow())
	if err != nil {
		t.Fatal(err)
	}
	c, err := campaigns.NewCampaign(campaigns.CampaignSpec{
		TenantID: s.Tenant, ID: orderedID(), Name: "Natal", TemplateID: tpl.ID(),
		Audience: campaigns.Audience{Kind: campaigns.AudienceAllConsented}, CreatedBy: s.User,
	}, dbNow())
	if err != nil {
		t.Fatal(err)
	}
	rate, _ := shared.NewMoney(32, "BRL")
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: s.Tenant, UserID: s.User})
	err = h.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := h.Templates.Insert(ctx, tpl); err != nil {
			return err
		}
		if err := h.Campaigns.Insert(ctx, c); err != nil {
			return err
		}
		stored, err := h.Campaigns.ByID(ctx, c.ID())
		if err != nil {
			return err
		}
		if err := stored.Start(campaigns.StartSpec{Count: campaigns.Count{InAudience: 1}, Rate: rate, By: s.User}, dbNow()); err != nil {
			return err
		}
		if err := h.Campaigns.Update(ctx, stored); err != nil {
			return err
		}
		return h.Recipients.Add(ctx, c.ID(), []campaigns.Pick{{Phone: "5519988887777", FirstName: "Maria"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID()
}

// TestMessageTemplates_TargetOfTheStore: a button to an item that is not
// the store's is ErrTargetGone.
func TestMessageTemplates_TargetOfTheStore(t *testing.T) {
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	tpl, err := campaigns.NewTemplate(campaigns.TemplateSpec{
		TenantID: tenant, ID: orderedID(), Name: "Natal", Body: "Oi, {{1}}! Chegou.", WABAID: "1", CreatedBy: user,
		Button: &campaigns.Button{Label: "Ver", Target: ads.Target{Kind: ads.TargetItem, ID: orderedID()}, URL: "https://x.example/"},
	}, dbNow())
	if err != nil {
		t.Fatal(err)
	}
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, UserID: user})
	err = w.tx.WithinTx(ctx, func(ctx context.Context) error { return postgres.NewMessageTemplates().Insert(ctx, tpl) })
	if !errors.Is(err, appcampaigns.ErrTargetGone) {
		t.Errorf("a button to another store's item: %v", err)
	}
}

// TestCampaignPeople_ReadsTheStoresOwnPeople: the aceite routes find a
// customer's or an Interessado's WhatsApp in the caller's store only; an
// erased Interessado has none, and another store's rows are not found.
func TestCampaignPeople_ReadsTheStoresOwnPeople(t *testing.T) {
	w := newOrderWorld(t)
	h := campaignsHarness(w)
	people := postgres.NewCampaignPeople()
	s, other := h.NewStore(t), h.NewStore(t)
	customer := pgtest.NewID()
	if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
		VALUES ($1, $2, 'Maria', '5592999990000')`, s.Tenant.String(), customer.String()); err != nil {
		t.Fatal(err)
	}
	lead := h.Lead(t, s, "5592999990001", "Joana", leads.StatusNew, false)
	erased := h.Lead(t, s, "", "", leads.StatusLost, true)
	staff := func(st campaignsports.Store) context.Context {
		return appshared.WithScope(context.Background(), appshared.Scope{TenantID: st.Tenant, UserID: st.User})
	}
	err := w.tx.WithinTx(staff(s), func(ctx context.Context) error {
		if phone, err := people.CustomerPhone(ctx, shared.CustomerID(customer)); err != nil || phone != "5592999990000" {
			t.Errorf("customer = %q, %v", phone, err)
		}
		if l, err := people.Lead(ctx, lead); err != nil || l.Phone != "5592999990001" || l.Erased {
			t.Errorf("lead = %+v, %v", l, err)
		}
		if l, err := people.Lead(ctx, erased); err != nil || !l.Erased || l.Phone != "" {
			t.Errorf("erased lead = %+v, %v", l, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = w.tx.WithinTx(staff(other), func(ctx context.Context) error {
		if _, err := people.CustomerPhone(ctx, shared.CustomerID(customer)); !errors.Is(err, appcampaigns.ErrPersonNotFound) {
			t.Errorf("another store's customer = %v", err)
		}
		if _, err := people.Lead(ctx, lead); !errors.Is(err, appcampaigns.ErrPersonNotFound) {
			t.Errorf("another store's lead = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
