package order_test

import (
	"context"
	"errors"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// fakeLeads records the conversions it is asked for and answers err.
type fakeLeads struct {
	got  []apporder.LeadConversion
	inTx bool
	err  error
	// ad is the lead's source ad, answered with a conversion.
	ad shared.ID
}

func (f *fakeLeads) ConvertForOrder(ctx context.Context, in apporder.LeadConversion) (shared.ID, error) {
	f.got = append(f.got, in)
	f.inTx = sharedfake.InTx(ctx)
	return f.ad, f.err
}

// withLeads rebuilds the harness's service with leads as its Leads port.
func withLeads(t *testing.T, h *harness, leads apporder.Leads) {
	t.Helper()
	d := h.deps
	d.Leads = leads
	svc, err := apporder.NewService(d)
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
}

func (h *harness) orderCount(ctx context.Context, t *testing.T) int {
	t.Helper()
	page, err := h.svc.List(ctx, apporder.ListFilter{}, mustPageRequest(t))
	if err != nil {
		t.Fatal(err)
	}
	return len(page.Items)
}

func mustPageRequest(t *testing.T) shared.PageRequest {
	t.Helper()
	p, err := shared.NewPageRequest("", 0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCreate_LeadIsConvertedInTheOrdersTransaction(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	leads := &fakeLeads{}
	withLeads(t, h, leads)
	lead := shared.ID{0x1e}
	ctx := h.staff(t)
	in := apporder.CreateInput{Customer: h.joao.ID, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: pickup, Idempotency: h.key(), Lead: lead}
	v, err := h.svc.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(leads.got) != 1 || !leads.inTx || leads.got[0] != (apporder.LeadConversion{Lead: lead, Order: v.Order.ID, Number: 1}) || v.Order.Number != "P-0001" {
		t.Fatalf("conversions = %+v (in a transaction: %v), order %s %s", leads.got, leads.inTx, v.Order.ID, v.Order.Number)
	}
	// A replay of the key answers the order and converts nothing again.
	if _, err := h.svc.Create(ctx, in); err != nil || len(leads.got) != 1 {
		t.Errorf("replay: %v, %d conversions", err, len(leads.got))
	}
	// An order without an Interessado asks nothing of the port.
	h.create(ctx, t, nil)
	if len(leads.got) != 1 {
		t.Errorf("an order without a lead converted %d", len(leads.got))
	}
}

func TestCreate_ARefusedLeadUndoesTheOrder(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	refusal := shared.NewValidationError(shared.FieldError{Field: "leadId", Message: "Os dados deste interessado foram apagados."})
	withLeads(t, h, &fakeLeads{err: refusal})
	ctx := h.staff(t)
	_, err := h.svc.Create(ctx, apporder.CreateInput{Customer: h.joao.ID, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: pickup,
		Idempotency: h.key(), Lead: shared.ID{0x1e}})
	if !errors.Is(err, refusal) {
		t.Fatalf("err = %v, want the port's refusal", err)
	}
	if n := h.orderCount(ctx, t); n != 0 {
		t.Errorf("%d orders kept after the refusal", n)
	}
}

func TestCreate_LeadWithMetaOffIsRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := h.staff(t)
	_, err := h.svc.Create(ctx, apporder.CreateInput{Customer: h.joao.ID, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: pickup,
		Idempotency: h.key(), Lead: shared.ID{0x1e}})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || ve.Fields[0].Field != "leadId" || ve.Fields[0].Message != "Este interessado não foi encontrado." {
		t.Fatalf("err = %v, want a refusal on leadId", err)
	}
	if n := h.orderCount(ctx, t); n != 0 {
		t.Errorf("%d orders kept", n)
	}
}
