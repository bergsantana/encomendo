package order_test

import (
	"errors"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// fieldMessage is the message of field in a ValidationError, "" when absent.
func fieldMessage(err error, field string) string {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return ""
	}
	for _, f := range ve.Fields {
		if f.Field == field {
			return f.Message
		}
	}
	return ""
}

// Novo pedido copies the customer's CPF or CNPJ into the order, asks one for
// a customer who has none and saves it on them, and refuses one for a
// customer who has one (ADR 0042).
func TestCreate_TheOrderKeepsTheCustomersDocument(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.create(h.staff(t), t, nil)
	stored, _ := h.repo.Stored(h.store, v.Order.ID)
	if !stored.Document.Equal(joaoDocument) {
		t.Fatalf("order document = %s, want the customer's", stored.Document.Masked())
	}

	_, err := h.svc.Create(h.staff(t), apporder.CreateInput{
		Customer: h.joao.ID, Document: &typedCPF, Lines: []apporder.LineRequest{h.bancoLine()},
		Terms: apporder.TermsInput{Handover: "pickup"}, Idempotency: h.key(),
	})
	if msg := fieldMessage(err, "document"); msg != "Este cliente já tem documento. Altere em Clientes." { //nolint:misspell // the pt-BR screen name "Clientes"
		t.Errorf("a document for a customer with one = %v", err)
	}

	bare := apporder.CustomerFacts{ID: shared.CustomerID(h.ids.NewID()), Name: "Sem Doc", Phone: "5592981230099"}
	h.customers.Add(bare)
	_, err = h.svc.Create(h.staff(t), apporder.CreateInput{
		Customer: bare.ID, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: apporder.TermsInput{Handover: "pickup"}, Idempotency: h.key(),
	})
	if msg := fieldMessage(err, "document"); msg != "Informe o CPF ou o CNPJ." {
		t.Errorf("a customer without one and no document = %v", err)
	}
	cnpj := apporder.DocumentInput{Kind: "cnpj", Value: "12.ABC.345/01DE-35"}
	made := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.Customer, in.Document = bare.ID, &cnpj })
	stored, _ = h.repo.Stored(h.store, made.Order.ID)
	if stored.Document.Reveal() != "12ABC34501DE35" || h.customers.DocumentOf(bare.ID).Reveal() != "12ABC34501DE35" {
		t.Errorf("order %s, customer %s; want the typed CNPJ on both", stored.Document.Masked(), h.customers.DocumentOf(bare.ID).Masked())
	}
}

func TestCreate_NewCustomerNeedsADocument(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	in := apporder.CreateInput{
		New: &apporder.NewCustomer{Name: "Nova", Phone: "5592970000011"}, Lines: []apporder.LineRequest{h.bancoLine()},
		Terms: apporder.TermsInput{Handover: "pickup"}, Idempotency: h.key(),
	}
	if _, err := h.svc.Create(h.staff(t), in); fieldMessage(err, "newCustomer.document") != "Informe o CPF ou o CNPJ." {
		t.Errorf("a new customer without a document = %v", err)
	}
	in.New.Document = apporder.DocumentInput{Kind: "cpf", Value: "111.111.111-11"}
	if _, err := h.svc.Create(h.staff(t), in); fieldMessage(err, "newCustomer.document.value") != "Confira o CPF." {
		t.Errorf("a bad CPF = %v", err)
	}
	in.New.Document, in.Document = typedCPF, &typedCPF
	if _, err := h.svc.Create(h.staff(t), in); fieldMessage(err, "document") == "" {
		t.Errorf("a document beside the new customer's = %v", err)
	}
}

// A view carries the order's document whole for the Dono and the Admin and
// masked for anyone else, and the "outro documento" mark only for the first.
func TestView_DocumentByRole(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.create(h.staff(t), t, nil)
	for role, whole := range map[shared.Role]bool{
		shared.RoleOwner: true, shared.RoleAdmin: true, shared.RoleStaff: false, shared.RoleViewer: false,
	} {
		got, err := h.svc.Get(h.as(t, role), v.Order.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.DocumentWhole != whole || got.Document.Masked() != "***.982.247-**" {
			t.Errorf("%s: whole %v, masked %q", role, got.DocumentWhole, got.Document.Masked())
		}
	}
}

// A store page order keeps what the client typed. The customer of the
// phone gets it only when they had none; when they had another, the order is
// marked, and only the Dono and the Admin see the mark (ADR 0042).
func TestPlace_KeepsTheTypedDocumentAndNeverChangesTheCustomers(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	cnpj := apporder.DocumentInput{Kind: "cnpj", Value: "11.222.333/0001-81"}
	_, first := h.place(h.page(), t, func(in *apporder.StorePlaceInput) { in.Contact.Document = cnpj })
	rec, _ := h.repo.Stored(h.store, first)
	if rec.Document.Reveal() != "11222333000181" || rec.DocumentDiffers {
		t.Fatalf("first order: %s, differs %v", rec.Document.Masked(), rec.DocumentDiffers)
	}
	if got := h.customers.DocumentOf(rec.Customer); got.Reveal() != "11222333000181" {
		t.Errorf("the new customer's document = %s", got.Masked())
	}
	_, second := h.place(h.page(), t, func(in *apporder.StorePlaceInput) { in.Contact.Document = typedCPF })
	rec2, _ := h.repo.Stored(h.store, second)
	if rec2.Customer != rec.Customer || rec2.Document.Reveal() != "52998224725" || !rec2.DocumentDiffers {
		t.Fatalf("second order: %s, differs %v", rec2.Document.Masked(), rec2.DocumentDiffers)
	}
	if got := h.customers.DocumentOf(rec.Customer); got.Reveal() != "11222333000181" {
		t.Errorf("a store page order changed the customer's document to %s", got.Masked())
	}
	owner, err := h.svc.Get(h.owner(t), second)
	if err != nil || !owner.DocumentDiffers {
		t.Errorf("owner view differs = %v, %v", owner.DocumentDiffers, err)
	}
	staff, err := h.svc.Get(h.staff(t), second)
	if err != nil || staff.DocumentDiffers {
		t.Errorf("staff view differs = %v, %v; want hidden", staff.DocumentDiffers, err)
	}
}

func TestPlace_RequiresADocument(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	in := h.placeIn(h.page(), t, h.cart(1), func(in *apporder.StorePlaceInput) { in.Contact.Document = apporder.DocumentInput{} })
	if _, err := h.svc.Storefront().Place(h.page(), in); fieldMessage(err, "contact.document") != "Informe o CPF ou o CNPJ." {
		t.Errorf("no document = %v", err)
	}
	in.Contact.Document = apporder.DocumentInput{Kind: "cnpj", Value: "11222333000182"}
	if _, err := h.svc.Storefront().Place(h.page(), in); fieldMessage(err, "contact.document.value") != "Confira o CNPJ." {
		t.Errorf("a bad CNPJ = %v", err)
	}
}

// The tracking page learns that the order keeps a document, never which.
func TestTrack_SaysTheOrderHasADocument(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	placed, _ := h.place(h.page(), t, nil)
	v, err := h.svc.Storefront().Track(h.page(), tokenOf(t, placed.TrackingURL))
	if err != nil || !v.OrderDocument {
		t.Errorf("track: order document %v, %v", v.OrderDocument, err)
	}
}
