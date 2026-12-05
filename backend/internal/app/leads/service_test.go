package leads_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	billingfake "github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/app/leads/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	storeA = shared.TenantID{0xa}
	storeB = shared.TenantID{0xb}
	ana    = shared.UserID{1}
	adA    = shared.ID{0xad}
	start  = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
)

type world struct {
	t      *testing.T
	svc    *appleads.Service
	repo   *fake.Leads
	events *fake.Events
	forms  *fake.Forms
	outbox *sharedfake.Events
	clock  *sharedfake.Clock
	cache  *sharedfake.Cache
	news   *newsSpy
	plan   *billingfake.Plan
}

func newWorld(t *testing.T) *world {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	w := &world{
		t: t, repo: fake.NewLeads(), events: fake.NewEvents(ids, clock), forms: fake.NewForms(),
		outbox: sharedfake.NewEvents(), clock: clock, cache: sharedfake.NewCache(clock), news: &newsSpy{},
		plan: billingfake.NewPlan(),
	}
	refs := fake.NewRefs()
	refs.AddAd(storeA, adA, "Banco de couro", "9001")
	svc, err := appleads.NewService(appleads.Deps{
		Leads: w.repo, Plan: w.plan, Refs: refs, Customers: fake.Customers{"5519999998888": {ID: shared.ID{0xc}, Name: "Maria Cliente"}},
		Names: fake.Names{ana: "Ana"}, WhatsApp: fake.WhatsApp{}, Store: fake.Store{Name: "Alta RPM", Location: time.UTC},
		Privacy: fake.Privacy{storeA: {StoreName: "Alta RPM", CNPJ: "12ABC34501DE35", WhatsApp: "5592991234567", Email: "loja@a.com"}},
		Forms:   w.forms, Events: w.events, Publisher: w.outbox, Cache: w.cache, Tx: sharedfake.NewTxManager(),
		Clock: clock, IDs: ids, News: w.news,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.svc = svc
	return w
}

func (w *world) as(role shared.Role, tenant shared.TenantID) context.Context {
	p, err := shared.NewBackofficePrincipal(ana, tenant, role)
	if err != nil {
		w.t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func (w *world) owner() context.Context { return w.as(shared.RoleOwner, storeA) }

func (w *world) system(tenant shared.TenantID) context.Context {
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		w.t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

// form makes Meta hold a lead and the webhook store its event for store A.
func (w *world) form(leadgen, phone, name string) {
	w.t.Helper()
	w.events.ConnectPage("777", storeA)
	yes := true
	w.forms.Put(appleads.FormLead{
		LeadgenID: leadgen, FormID: "f1", MetaAdID: "9001", CreatedAt: w.clock.Now(), OptIn: &yes,
		Fields: []appleads.Field{{Name: "full_name", Values: []string{name}}, {Name: "phone_number", Values: []string{phone}},
			{Name: "email", Values: []string{"maria@x.com"}}, {Name: "cidade", Values: []string{"Manaus"}}},
	})
	if out, err := w.events.Store(context.Background(), appleads.Change{PageID: "777", LeadgenID: leadgen}); err != nil || out != appleads.WebhookStored {
		w.t.Fatalf("store the event: %s %v", out, err)
	}
}

func (w *world) apply() appleads.ApplyResult {
	w.t.Helper()
	res, err := w.svc.ApplyEvents(w.system(storeA))
	if err != nil {
		w.t.Fatal(err)
	}
	return res
}

func (w *world) only() appleads.Summary {
	w.t.Helper()
	page, err := w.svc.List(w.owner(), appleads.ListQuery{}, mustPage(w.t))
	if err != nil || len(page.Items) != 1 {
		w.t.Fatalf("list: %d leads, %v", len(page.Items), err)
	}
	return page.Items[0]
}

func mustPage(t *testing.T) shared.PageRequest {
	t.Helper()
	p, err := shared.NewPageRequest("", 0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestApplyEvents_MakesThenJoinsOneLeadPerPhone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.form("101", "(19) 99999-8888", "Maria Souza")
	if res := w.apply(); res.Applied != 1 {
		t.Fatalf("first form: %+v", res)
	}
	got := w.only()
	if got.Status != leads.StatusNew || got.Name != "Maria Souza" || got.Source.Ad == nil || got.Source.Ad.Name != "Banco de couro" {
		t.Fatalf("lead = %+v", got)
	}
	if !strings.Contains(got.WhatsAppURL, "Recebemos o seu contato pelo nosso anúncio") || !strings.Contains(got.WhatsAppURL, "Olá, Maria!") {
		t.Errorf("whatsapp = %s", got.WhatsAppURL)
	}
	if names := w.outbox.Names(); len(names) != 1 || names[0] != "leads.arrived" {
		t.Errorf("events = %v", names)
	}
	if _, err := w.svc.Move(w.owner(), appleads.MoveInput{ID: got.ID, Status: leads.StatusLost, Version: got.Version}); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(time.Hour)
	w.form("102", "+55 19 99999-8888", "Maria S.")
	if res := w.apply(); res.Applied != 1 {
		t.Fatalf("second form: %+v", res)
	}
	back := w.only()
	if back.ID != got.ID || back.Status != leads.StatusNew || back.Name != "Maria S." {
		t.Errorf("joined lead = %+v", back)
	}
	ev := w.outbox.Published()
	if last, ok := ev[len(ev)-1].(appleads.LeadArrived); len(ev) != 2 || !ok || !last.CameBack {
		t.Errorf("events = %+v", ev)
	}
}

func TestApplyEvents_IdempotentAndFailures(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.form("201", "19999998888", "Maria")
	w.apply()
	// An event whose form is already stored (applied by another worker
	// meanwhile) is applied without asking Meta.
	w.events.Requeue(storeA, "201")
	calls := w.forms.Calls
	w.apply()
	if w.forms.Calls != calls || w.events.Outcomes(storeA)["201"] != appleads.EventApplied {
		t.Errorf("Meta was asked again for a stored form")
	}
	w.form("202", "+1 415 555 0100", "John")
	w.form("203", "19988887777", "")
	w.events.ConnectPage("777", storeA)
	if _, err := w.events.Store(context.Background(), appleads.Change{PageID: "777", LeadgenID: "204"}); err != nil {
		t.Fatal(err)
	}
	res := w.apply()
	if res.Failed != 3 {
		t.Errorf("a foreign phone, no name and a lead Meta lost: %+v", res)
	}
	out := w.events.Outcomes(storeA)
	if out["202"] != appleads.EventFailed || out["204"] != appleads.EventFailed {
		t.Errorf("outcomes = %v", out)
	}
}

func TestApplyEvents_WaitsForTheConnectionThenGivesUp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.form("301", "19999998888", "Maria")
	w.forms.FailWith(appleads.ErrNotConnected)
	if res := w.apply(); res.Waiting != 1 || w.events.Outcomes(storeA)["301"] != "" {
		t.Fatalf("a store that must reconnect: %+v", res)
	}
	w.events.Age(appleads.EventKeptFor + time.Minute)
	if res := w.apply(); res.Failed != 1 {
		t.Errorf("an event older than Meta keeps a lead: %+v", res)
	}
}

func TestApplyEvents_OnlyTheSystem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.ApplyEvents(w.owner()); !errors.Is(err, shared.ErrForbidden) && !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("a staff caller: %v", err)
	}
	if _, err := w.svc.AnonymizeDue(w.owner()); err == nil {
		t.Error("a staff caller erased leads")
	}
}

func TestCreate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := appleads.NewInput{Name: "Ana Paula", Phone: "(92) 99123-4567", Note: "Direct do Instagram"}
	if _, err := w.svc.Create(w.as(shared.RoleViewer, storeA), in); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	v, err := w.svc.Create(w.as(shared.RoleStaff, storeA), in)
	if err != nil {
		t.Fatal(err)
	}
	if v.Source.Kind != leads.SourceStaff || v.Version != 1 || len(v.Entries) != 2 || v.Entries[0].Kind != leads.EntryNote || v.Entries[1].By == nil {
		t.Errorf("view = %+v", v)
	}
	if !strings.Contains(v.WhatsAppURL, "Olá, Ana! Aqui é da Alta RPM. Como podemos ajudar?") || v.AnonymizesOn == nil || v.AnonymizesOn.String() != "2027-12-04" {
		t.Errorf("whatsapp %s, erasure %v", v.WhatsAppURL, v.AnonymizesOn)
	}
	if len(w.outbox.Names()) != 0 {
		t.Error("a lead staff added sent an e-mail")
	}
	_, err = w.svc.Create(w.owner(), appleads.NewInput{Name: "Outra", Phone: "92991234567"})
	var taken *appleads.PhoneTakenError
	if !errors.As(err, &taken) || taken.Lead.ID != v.ID || taken.Lead.Name != "Ana Paula" || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a second lead with the WhatsApp: %v", err)
	}
	// Store B has its own list.
	if _, err := w.svc.Create(w.as(shared.RoleOwner, storeB), in); err != nil {
		t.Errorf("the same WhatsApp in another store: %v", err)
	}
}

func TestMoveCorrectNote(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.Create(w.owner(), appleads.NewInput{Name: "Ana", Phone: "92991234567"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Move(w.owner(), appleads.MoveInput{ID: v.ID, Status: leads.StatusTalking, Version: 9}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale version: %v", err)
	}
	v, err = w.svc.Move(w.owner(), appleads.MoveInput{ID: v.ID, Status: leads.StatusConverted, Version: v.Version})
	if err != nil || v.Status != leads.StatusConverted || v.AnonymizesOn != nil || v.Order != nil {
		t.Fatalf("converted by hand: %+v %v", v, err)
	}
	_, err = w.svc.Move(w.owner(), appleads.MoveInput{ID: v.ID, Status: leads.StatusLost, Version: v.Version})
	var te *leads.TransitionError
	if !errors.As(err, &te) || te.Title != leads.MsgConverted {
		t.Errorf("a move from converted: %v", err)
	}
	same, err := w.svc.Move(w.owner(), appleads.MoveInput{ID: v.ID, Status: leads.StatusConverted, Version: v.Version})
	if err != nil || same.Version != v.Version {
		t.Errorf("the same status: %v, version %d", err, same.Version)
	}
	v, err = w.svc.Correct(w.owner(), appleads.CorrectInput{ID: v.ID, Name: "Ana Lúcia", Email: "ana@x.com", Version: v.Version})
	if err != nil || v.Name != "Ana Lúcia" || v.Email != "ana@x.com" {
		t.Fatalf("correct: %+v %v", v, err)
	}
	n, err := w.svc.AddNote(w.as(shared.RoleStaff, storeA), appleads.NoteInput{ID: v.ID, Text: "Ligou de novo"})
	if err != nil || n.Version != v.Version || n.Entries[0].Kind != leads.EntryNote || n.Entries[0].Text != "Ligou de novo" {
		t.Errorf("note: %+v %v", n.Entries, err)
	}
	if _, err := w.svc.Get(w.as(shared.RoleOwner, storeB), v.ID); !errors.Is(err, appleads.ErrLeadNotFound) {
		t.Errorf("another store reads the lead: %v", err)
	}
}

func TestAnonymize_ErasesAndKeepsTheCounts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.form("401", "19999998888", "Maria Souza")
	w.apply()
	sum := w.only()
	if _, err := w.svc.AddNote(w.owner(), appleads.NoteInput{ID: sum.ID, Text: "Quer um banco"}); err != nil {
		t.Fatal(err)
	}
	v, err := w.svc.Get(w.owner(), sum.ID)
	if err != nil || v.Customer == nil || v.Customer.Name != "Maria Cliente" {
		t.Fatalf("the customer with the same WhatsApp: %+v %v", v.Customer, err)
	}
	if _, err := w.svc.Anonymize(w.as(shared.RoleStaff, storeA), appleads.VersionInput{ID: v.ID, Version: v.Version}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff without order:manage: %v", err)
	}
	gone, err := w.svc.Anonymize(w.as(shared.RoleAdmin, storeA), appleads.VersionInput{ID: v.ID, Version: v.Version})
	if err != nil || !gone.Anonymized || gone.Name != "" || gone.Phone != "" || gone.WhatsAppURL != "" || gone.Customer != nil || gone.AnonymizedAt == nil {
		t.Fatalf("erased view = %+v, %v", gone, err)
	}
	for _, e := range gone.Entries {
		if e.Answers != nil || e.OptIn != nil || e.Text != "" {
			t.Errorf("entry %s kept data", e.Kind)
		}
	}
	if gone.Source.Ad == nil || gone.Status != leads.StatusNew {
		t.Errorf("the counts' fields: %+v", gone)
	}
	again, err := w.svc.Anonymize(w.owner(), appleads.VersionInput{ID: v.ID, Version: gone.Version})
	if err != nil || again.Version != gone.Version {
		t.Errorf("erased twice: %v", err)
	}
	if _, err := w.svc.AddNote(w.owner(), appleads.NoteInput{ID: v.ID, Text: "x"}); !errors.Is(err, leads.ErrAnonymized) {
		t.Errorf("a note on an erased lead: %v", err)
	}
	page, _ := w.svc.List(w.owner(), appleads.ListQuery{}, mustPage(t))
	if len(page.Items) != 0 {
		t.Error("an erased lead is listed")
	}
	// The same WhatsApp may come back as a new Interessado.
	w.form("402", "19999998888", "Maria")
	if w.apply(); w.only().ID == v.ID {
		t.Error("the erased lead came back")
	}
}

func TestAnonymizeDue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	old, _ := w.svc.Create(w.owner(), appleads.NewInput{Name: "Velho", Phone: "92991234567"})
	conv, _ := w.svc.Create(w.owner(), appleads.NewInput{Name: "Comprou", Phone: "92991234568"})
	if _, err := w.svc.Move(w.owner(), appleads.MoveInput{ID: conv.ID, Status: leads.StatusConverted, Version: conv.Version}); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(200 * 24 * time.Hour)
	fresh, _ := w.svc.Create(w.owner(), appleads.NewInput{Name: "Novo", Phone: "92991234569"})
	w.clock.Advance(170 * 24 * time.Hour)
	n, err := w.svc.AnonymizeDue(w.system(storeA))
	if err != nil || n != 1 {
		t.Fatalf("erased %d, %v", n, err)
	}
	for id, want := range map[shared.ID]bool{old.ID: true, conv.ID: false, fresh.ID: false} {
		rec, entries, _ := w.repo.Stored(storeA, id)
		if (!rec.AnonymizedAt.IsZero()) != want {
			t.Errorf("%s: erased %v, want %v", rec.Status, !rec.AnonymizedAt.IsZero(), want)
		}
		if want && (entries[len(entries)-1].Kind != leads.EntryAnonymized || !entries[len(entries)-1].Actor.IsZero()) {
			t.Errorf("the job's entry: %+v", entries[len(entries)-1])
		}
	}
	if n, _ := w.svc.AnonymizeDue(w.system(storeB)); n != 0 {
		t.Errorf("store B's job erased %d of A's", n)
	}
}

func TestConvertForOrder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, _ := w.svc.Create(w.owner(), appleads.NewInput{Name: "Ana", Phone: "92991234567"})
	order := shared.OrderID{0x0f}
	if _, err := w.svc.ConvertForOrder(w.owner(), appleads.ConvertInput{Lead: v.ID, Order: order, Number: 231}); err != nil {
		t.Fatal(err)
	}
	got, _ := w.svc.Get(w.owner(), v.ID)
	if got.Status != leads.StatusConverted || got.Order == nil || got.Order.Number != "P-0231" || got.Entries[0].Order == nil {
		t.Fatalf("converted = %+v", got)
	}
	if _, err := w.svc.ConvertForOrder(w.owner(), appleads.ConvertInput{Lead: v.ID, Order: shared.OrderID{0x10}, Number: 232}); err != nil {
		t.Errorf("a second order: %v", err)
	}
	if again, _ := w.svc.Get(w.owner(), v.ID); again.Order.ID != order {
		t.Error("the lead lost its first order")
	}
	for name, id := range map[string]shared.ID{"unknown": {0x99}} {
		_, err := w.svc.ConvertForOrder(w.owner(), appleads.ConvertInput{Lead: id, Order: order, Number: 1})
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Field != "leadId" || ve.Fields[0].Message != appleads.MsgLeadNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}
	erased, _ := w.svc.Create(w.owner(), appleads.NewInput{Name: "Bia", Phone: "92991234500"})
	if _, err := w.svc.Anonymize(w.owner(), appleads.VersionInput{ID: erased.ID, Version: erased.Version}); err != nil {
		t.Fatal(err)
	}
	_, err := w.svc.ConvertForOrder(w.owner(), appleads.ConvertInput{Lead: erased.ID, Order: order, Number: 1})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || ve.Fields[0].Message != appleads.MsgLeadErased {
		t.Errorf("an erased lead: %v", err)
	}
}

func TestListAndToday(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.form("501", "19999998888", "Maria Souza")
	w.apply()
	w.clock.Advance(time.Minute)
	if _, err := w.svc.Create(w.owner(), appleads.NewInput{Name: "José Álvares", Phone: "92991234567"}); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[appleads.ListQuery]int{
		{}: 2, {Search: "sou"}: 1, {Search: "1234"}: 1, {Search: "123"}: 0, {Ad: adA}: 1, {Status: leads.StatusLost}: 0,
	} {
		page, err := w.svc.List(w.as(shared.RoleViewer, storeA), q, mustPage(t))
		if err != nil || len(page.Items) != want {
			t.Errorf("%+v: %d leads, %v; want %d", q, len(page.Items), err, want)
		}
	}
	if _, err := w.svc.List(w.owner(), appleads.ListQuery{Status: "won"}, mustPage(t)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an unknown status: %v", err)
	}
	if v, err := w.svc.Today(w.as(shared.RoleStaff, storeA)); err != nil || v.NewCount != 2 {
		t.Errorf("today = %+v, %v", v, err)
	}
	if _, err := w.svc.Today(w.as(shared.RoleViewer, storeA)); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a viewer's Hoje: %v", err)
	}
}

func TestPrivacy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	page := appshared.WithScope(context.Background(), appshared.Scope{TenantID: storeA, Store: true})
	v, err := w.svc.Privacy(page)
	if err != nil {
		t.Fatal(err)
	}
	if v.StoreName != "Alta RPM" || v.CNPJ == "" || v.WhatsAppURL != "https://wa.me/5592991234567" || v.RetentionMonths != 12 || v.UpdatedOn.String() != "2026-12-04" {
		t.Errorf("privacy = %+v", v)
	}
	if _, err := w.svc.Privacy(w.owner()); err == nil {
		t.Error("a staff scope read the store page's notice")
	}
	other := appshared.WithScope(context.Background(), appshared.Scope{TenantID: storeB, Store: true})
	if v, err := w.svc.Privacy(other); err != nil || v.StoreName != "" || v.WhatsApp != "" {
		t.Errorf("store B answered %+v, %v", v, err)
	}
}

func TestStaffNotices(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.form("601", "19999998888", "Maria Souza")
	w.apply()
	id := w.only().ID
	to, _ := identity.ParseEmail("dono@a.com")
	bad, _ := identity.ParseEmail("bad@a.com")
	mail := &fake.Mailer{Fail: map[string]bool{"bad@a.com": true}}
	refs := fake.NewRefs()
	refs.AddAd(storeA, adA, "Banco de couro", "9001")
	n, err := appleads.NewStaffNotices(appleads.NoticeDeps{
		Leads: w.repo, Refs: refs, Audience: fake.Recipients{StoreName: "Alta RPM", Recipients: []identity.Email{bad, to}},
		Mail: mail, Tx: sharedfake.NewTxManager(), AdminOrigin: "https://painel.encomendo.com.br",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := n.LeadArrived(w.system(storeA), appleads.LeadArrived{Lead: id, Ad: adA}); err != nil {
		t.Fatal(err)
	}
	if len(mail.Sent) != 1 || mail.Sent[0].Subject != "Novo interessado na Alta RPM" {
		t.Fatalf("sent = %+v", mail.Sent)
	}
	body := mail.Sent[0].Body
	if !strings.Contains(body, `anúncio "Banco de couro"`) || !strings.Contains(body, "/interessados/"+id.String()) ||
		strings.Contains(body, "Maria") || strings.Contains(body, "9999") {
		t.Errorf("body = %s", body)
	}
	if err := n.LeadArrived(w.owner(), appleads.LeadArrived{Lead: id}); err == nil {
		t.Error("a staff caller sent the notice")
	}
	if _, err := appleads.NewStaffNotices(appleads.NoticeDeps{Leads: w.repo, Refs: refs, Audience: fake.Recipients{}, Mail: mail,
		Tx: sharedfake.NewTxManager(), AdminOrigin: "http://painel.example.com"}); err == nil {
		t.Error("a plain http origin was accepted")
	}
}
