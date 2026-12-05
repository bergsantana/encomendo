package order_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const adminOrigin = "https://painel.encomendo.com.br"

var errMailDown = errors.New("smtp is down")

// noticeKit is the StaffNotices under test with its fakes.
type noticeKit struct {
	svc        *apporder.StaffNotices
	recipients *fake.Recipients
	mail       *fake.StaffMail
}

func recipient(t *testing.T, email string) apporder.Recipient {
	t.Helper()
	e, err := identity.ParseEmail(email)
	if err != nil {
		t.Fatal(err)
	}
	return apporder.Recipient{Email: e}
}

func (h *harness) noticeKit(t *testing.T, rs ...apporder.Recipient) noticeKit {
	t.Helper()
	k := noticeKit{
		recipients: fake.NewRecipients(apporder.Audience{StoreName: "Alta RPM", Recipients: rs}),
		mail:       fake.NewStaffMail(),
	}
	svc, err := apporder.NewStaffNotices(apporder.NoticeDeps{
		Repo: h.repo, Workflows: h.workflows, Audience: k.recipients, Mail: k.mail, Tx: h.tx, AdminOrigin: adminOrigin,
	})
	if err != nil {
		t.Fatal(err)
	}
	k.svc = svc
	return k
}

func TestNewStaffNotices_RefusesAMissingPortOrABadOrigin(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	good := apporder.NoticeDeps{
		Repo: h.repo, Workflows: h.workflows, Audience: fake.NewRecipients(apporder.Audience{}), Mail: fake.NewStaffMail(),
		Tx: h.tx, AdminOrigin: adminOrigin,
	}
	for name, edit := range map[string]func(*apporder.NoticeDeps){
		"no repo":              func(d *apporder.NoticeDeps) { d.Repo = nil },
		"no workflows":         func(d *apporder.NoticeDeps) { d.Workflows = nil },
		"no audience":          func(d *apporder.NoticeDeps) { d.Audience = nil },
		"no mail":              func(d *apporder.NoticeDeps) { d.Mail = nil },
		"no tx":                func(d *apporder.NoticeDeps) { d.Tx = nil },
		"no origin":            func(d *apporder.NoticeDeps) { d.AdminOrigin = "" },
		"no scheme":            func(d *apporder.NoticeDeps) { d.AdminOrigin = "painel.encomendo.com.br" },
		"plain http":           func(d *apporder.NoticeDeps) { d.AdminOrigin = "http://painel.encomendo.com.br" },
		"another scheme":       func(d *apporder.NoticeDeps) { d.AdminOrigin = "ftp://painel.encomendo.com.br" },
		"a path":               func(d *apporder.NoticeDeps) { d.AdminOrigin = "https://painel.encomendo.com.br/admin" },
		"a query":              func(d *apporder.NoticeDeps) { d.AdminOrigin = "https://painel.encomendo.com.br?x=1" },
		"a fragment":           func(d *apporder.NoticeDeps) { d.AdminOrigin = "https://painel.encomendo.com.br#x" },
		"a user":               func(d *apporder.NoticeDeps) { d.AdminOrigin = "https://a:b@painel.encomendo.com.br" },
		"a lookalike of local": func(d *apporder.NoticeDeps) { d.AdminOrigin = "http://localhost.evil.com" },
		"a name ending in it":  func(d *apporder.NoticeDeps) { d.AdminOrigin = "http://evillocalhost" },
	} {
		d := good
		edit(&d)
		if _, err := apporder.NewStaffNotices(d); err == nil {
			t.Errorf("%s: a notice service was made", name)
		}
	}
	// admin.localhost is the compose stack's admin (deploy/docker-compose.yml):
	// every *.localhost name is loopback (RFC 6761).
	for _, origin := range []string{adminOrigin + "/", "http://localhost:5173", "http://127.0.0.1:5173", "http://admin.localhost:8080"} {
		d := good
		d.AdminOrigin = origin
		if _, err := apporder.NewStaffNotices(d); err != nil {
			t.Errorf("origin %q refused: %v", origin, err)
		}
	}
}

func TestStoreOrderPlaced_SystemOnly(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	k := h.noticeKit(t, recipient(t, "dona@alta.com"))
	for name, ctx := range map[string]context.Context{
		"an owner":   h.owner(t),
		"a store":    h.page(),
		"no one":     context.Background(),
		"the client": clientArea(t, h.account()),
	} {
		if err := k.svc.StoreOrderPlaced(ctx, id); err == nil || !errors.Is(err, shared.ErrForbidden) && !errors.Is(err, shared.ErrUnauthenticated) {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
	}
	if err := k.svc.StoreOrderPlaced(h.owner(t), id); !errors.Is(err, authz.ErrNotSystem) {
		t.Errorf("an owner: err = %v, want ErrNotSystem", err)
	}
	if len(k.mail.Sent()) != 0 || k.recipients.Asked() != 0 {
		t.Errorf("a refused call sent %d emails and asked for the audience %d times", len(k.mail.Sent()), k.recipients.Asked())
	}
}

func TestStoreOrderPlaced_SkipsWhatIsNotAStorePageOrder(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	admin := h.create(h.staff(t), t, nil).Order
	k := h.noticeKit(t, recipient(t, "dona@alta.com"))

	if err := k.svc.StoreOrderPlaced(h.system(t), admin.ID); err != nil {
		t.Errorf("an admin order: %v", err)
	}
	if err := k.svc.StoreOrderPlaced(h.system(t), shared.OrderID(h.ids.NewID())); err != nil {
		t.Errorf("an order that is gone: %v", err)
	}
	if len(k.mail.Sent()) != 0 || k.recipients.Asked() != 0 {
		t.Errorf("sent %d emails, asked %d times; want none", len(k.mail.Sent()), k.recipients.Asked())
	}
}

func TestStoreOrderPlaced_AnotherStoresOrderIsNotFound(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	k := h.noticeKit(t, recipient(t, "dona@alta.com"))
	p, err := shared.NewSystemPrincipal(shared.TenantID(h.ids.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	if err := k.svc.StoreOrderPlaced(authz.WithPrincipal(context.Background(), p), id); err != nil {
		t.Errorf("err = %v, want nil: the other store has no such order", err)
	}
	if len(k.mail.Sent()) != 0 {
		t.Errorf("sent %d emails for another store's order", len(k.mail.Sent()))
	}
}

func TestStoreOrderPlaced_OneEmailPerOptedInMember(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	v, id := h.placeBeforeTheTerm(h.page(), t, nil)
	dona, ana := recipient(t, "dona@alta.com"), recipient(t, "ana@alta.com")
	k := h.noticeKit(t, dona, ana)

	if err := k.svc.StoreOrderPlaced(h.system(t), id); err != nil {
		t.Fatal(err)
	}
	sent := k.mail.Sent()
	if len(sent) != 2 || sent[0].To != dona.Email || sent[1].To != ana.Email {
		t.Fatalf("sent = %+v, want one email to Dona then one to Ana", sent)
	}
	wantSubject := "Novo pedido na página da loja: " + v.Number
	wantBody := "A Alta RPM recebeu o pedido " + v.Number + " pela página da loja.\n\n" +
		"1 item · Total R$ 1.000,00 · Sinal a confirmar R$ 500,00\n\n" +
		"Abrir o pedido: " + adminOrigin + "/pedidos/" + id.String() + "\n\n" +
		"Você recebe este aviso porque ligou Avisos por e-mail em Minha conta. Para desligar: " + adminOrigin + "/minha-conta\n"
	for _, n := range sent {
		if n.Subject != wantSubject || n.Body != wantBody {
			t.Errorf("notice to %s:\nsubject %q\nbody %q\nwant\n%q\n%q", n.To, n.Subject, n.Body, wantSubject, wantBody)
		}
	}
}

func TestStoreOrderPlaced_CountsItemsLikeTheCart(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ctx := h.page()
	lines := []apporder.LineRequest{{Item: h.banco, Quantity: 1}, {Item: h.banco, Quantity: 2}, {Item: h.banco, Quantity: 1}}
	v, err := h.svc.Storefront().Place(ctx, h.placeIn(ctx, t, lines, nil))
	if err != nil {
		t.Fatal(err)
	}
	// StoreOrderPlaced sends for an order placed before ADR 0048 only.
	id := h.orderNumbered(t, v.Number)
	h.repo.DropCheckout(h.store, id)
	k := h.noticeKit(t, recipient(t, "dona@alta.com"))
	if err := k.svc.StoreOrderPlaced(h.system(t), id); err != nil {
		t.Fatal(err)
	}
	sent := k.mail.Sent()
	if len(sent) != 1 || !strings.Contains(sent[0].Body, "3 itens · Total R$ 4.000,00 · Sinal a confirmar R$ 2.000,00") {
		t.Errorf("sent = %+v, want 3 itens at R$ 4.000,00", sent)
	}
}

func TestStoreOrderPlaced_NoRecipientsSendsNothing(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	k := h.noticeKit(t)
	if err := k.svc.StoreOrderPlaced(h.system(t), id); err != nil {
		t.Fatal(err)
	}
	if len(k.mail.Sent()) != 0 {
		t.Errorf("sent %d emails with nobody opted in", len(k.mail.Sent()))
	}
}

func TestStoreOrderPlaced_OneFailedEmailStopsNoOtherAndRetriesNothing(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	k := h.noticeKit(t,
		recipient(t, "dona@alta.com"), recipient(t, "ana@alta.com"), recipient(t, "beto@alta.com"))
	k.mail.FailAt(2, errMailDown)

	if err := k.svc.StoreOrderPlaced(h.system(t), id); err != nil {
		t.Fatalf("err = %v, want nil: a retry would email Dona and Beto again", err)
	}
	sent := k.mail.Sent()
	if len(sent) != 2 || sent[0].To.String() != "dona@alta.com" || sent[1].To.String() != "beto@alta.com" {
		t.Errorf("sent = %+v, want Dona and Beto: Ana's failure stops no one", sent)
	}
}

func TestStoreOrderPlaced_NoEmailOutReturnsTheErrorForTheRelayToRetry(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	k := h.noticeKit(t, recipient(t, "ana@alta.com"))
	k.mail.FailAt(1, errMailDown)

	err := k.svc.StoreOrderPlaced(h.system(t), id)
	if !errors.Is(err, errMailDown) {
		t.Fatalf("err = %v, want the mail error", err)
	}
	if strings.Contains(err.Error(), "ana@alta.com") {
		t.Errorf("the error carries the address: %v", err)
	}
}

// cancellingMail sends the first notice, then runs out of time.
type cancellingMail struct {
	cancel context.CancelFunc
	calls  int
}

func (m *cancellingMail) SendStoreOrderNotice(ctx context.Context, _ apporder.StoreOrderNotice) error {
	m.calls++
	if m.calls == 1 {
		m.cancel()
		return nil
	}
	return ctx.Err()
}

func TestStoreOrderPlaced_OutOfTimeIsRetriedEvenAfterSomeWentOut(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	ctx, cancel := context.WithCancel(h.system(t))
	defer cancel()
	mail := &cancellingMail{cancel: cancel}
	svc, err := apporder.NewStaffNotices(apporder.NoticeDeps{
		Repo: h.repo, Workflows: h.workflows, Audience: fake.NewRecipients(apporder.Audience{StoreName: "Alta RPM",
			Recipients: []apporder.Recipient{recipient(t, "dona@alta.com"), recipient(t, "ana@alta.com")}}),
		Mail: mail, Tx: h.tx, AdminOrigin: adminOrigin,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.StoreOrderPlaced(ctx, id); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the deadline, so Ana is not left out", err)
	}
}

func TestStoreOrderPlaced_ReadFailuresReturnTheError(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	k := h.noticeKit(t, recipient(t, "dona@alta.com"))

	k.recipients.Fail(errMailDown)
	if err := k.svc.StoreOrderPlaced(h.system(t), id); !errors.Is(err, errMailDown) {
		t.Errorf("audience failure: err = %v", err)
	}
	k.recipients.Fail(nil)
	h.repo.Fail(errMailDown)
	if err := k.svc.StoreOrderPlaced(h.system(t), id); !errors.Is(err, errMailDown) {
		t.Errorf("repository failure: err = %v", err)
	}
	if len(k.mail.Sent()) != 0 {
		t.Errorf("sent %d emails after a failed read", len(k.mail.Sent()))
	}
}

// TestStoreOrderPlaced_TheTextHasNoClientData: the email crosses third-party
// servers, and staff see the client in the admin (ADR 0034).
func TestStoreOrderPlaced_TheTextHasNoClientData(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ctx := h.page()
	in := h.placeIn(ctx, t, h.cart(1), func(in *apporder.StorePlaceInput) {
		in.Handover = order.HandoverDelivery
		in.Address = &order.DeliveryAddress{CEP: "69057000", Street: "Rua das Palmeiras", Number: "12", Complement: "Casa azul", District: "Centro", City: "Manaus", State: "AM"}
		in.Contact = apporder.ContactInput{Document: typedCPF, Name: "Maria Souza", Phone: "5592999990000", Email: "maria@example.com", Note: "Sem pressa, toco a campainha"}
	})
	v, err := h.svc.Storefront().Place(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	// StoreOrderPlaced sends for an order placed before ADR 0048 only.
	id := h.orderNumbered(t, v.Number)
	h.repo.DropCheckout(h.store, id)
	k := h.noticeKit(t, recipient(t, "dona@alta.com"))
	if err := k.svc.StoreOrderPlaced(h.system(t), id); err != nil {
		t.Fatal(err)
	}
	sent := k.mail.Sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sent))
	}
	text := strings.ToLower(sent[0].Subject + "\n" + sent[0].Body)
	forbidden := []string{
		"maria", "souza", "5592999990000", "99999", "maria@example.com", "example.com", "sem pressa", "campainha",
		"palmeiras", "casa azul", "69057", "centro", "manaus",
		strings.ToLower(h.joao.Name), strings.ToLower(h.joao.Phone), // the admin fixture's customer
		strings.ToLower(in.Contact.Name),
	}
	for _, s := range forbidden {
		if s != "" && strings.Contains(text, s) {
			t.Errorf("the email carries %q:\n%s", s, text)
		}
	}
}
