package handler_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// clientAreaCases is a fake clientarea.UseCases.
type clientAreaCases struct {
	err  error
	page shared.PageRequest
	id   shared.OrderID
}

var _ clientarea.UseCases = (*clientAreaCases)(nil)

func (u *clientAreaCases) Orders(_ context.Context, p shared.PageRequest) (shared.Page[apporder.ClientOrderSummary], error) {
	u.page = p
	logo := spPhoto
	d := spDate(28)
	return shared.Page[apporder.ClientOrderSummary]{
		Items: []apporder.ClientOrderSummary{
			{
				ID: orOrder, Store: apporder.ClientStoreView{Name: "Alta RPM", Slug: "altarpm", HasLogo: true, Logo: &logo}, Number: "P-0231",
				Step: "Separando as peças", DeliveryDate: &d, BalanceDue: ctMoney(50000),
			},
			{ID: shared.OrderID(ctID(401)), Store: apporder.ClientStoreView{Name: "Outra", Slug: "outra"}, Number: "P-0001", Step: "Aguardando o sinal", AwaitingDeposit: true, BalanceDue: ctMoney(1000)},
			// An order awaiting its payment at checkout (ADR 0046).
			{ID: shared.OrderID(ctID(402)), Store: apporder.ClientStoreView{Name: "Outra", Slug: "outra"}, Number: "P-0002", Step: "Aguardando o sinal", AwaitingPayment: true, BalanceDue: ctMoney(3500)},
		},
		NextCursor: "next",
	}, u.err
}

func (u *clientAreaCases) Order(_ context.Context, id shared.OrderID) (apporder.ClientOrderView, error) {
	u.id = id
	v := spClientView(true)
	v.ID = id
	v.WhatsApp = "5592999990000"
	v.Pix = &apporder.ClientPix{Kind: portal.PixEmail, Value: "loja@altarpm.com.br", Receiver: "Alta RPM"}
	return v, u.err
}

type caLinks struct{}

func (caLinks) Link(phone, text string) (string, error) {
	return "https://wa.me/" + phone + "?text=" + strings.ReplaceAll(text, " ", "%20"), nil
}

func caCall(t *testing.T, uc *clientAreaCases, path string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := handler.NewClientOrders(handler.ClientOrdersDeps{
		UseCases: uc, Links: caLinks{}, Origins: dto.StoreOrigins{Template: "https://{slug}.encomendo.com.br"}, Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/me/orders", h.List)
	mux.HandleFunc("GET /api/v1/me/orders/{orderId}", h.Get)
	r := httptest.NewRequest("GET", path, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	checkContract(t, r, rec)
	return rec
}

func TestClientOrders_List(t *testing.T) {
	t.Parallel()
	uc := &clientAreaCases{}
	rec := caCall(t, uc, "/api/v1/me/orders?limit=2&cursor=abc")
	body := rec.Body.String()
	// The logo is read from the store's own host: the client area lives on another.
	if rec.Code != 200 || !strings.Contains(body, `"logo":{"url":"https://altarpm.encomendo.com.br/api/v1/store/photos/`+spPhoto.String()+`"}`) ||
		!strings.Contains(body, `"nextCursor":"next"`) || uc.page.Limit() != 2 || strings.Count(body, `"awaitingPayment":true`) != 1 {
		t.Errorf("%d %s (page %+v)", rec.Code, body, uc.page)
	}
	wantNoStore(t, rec)
	if p := clientProblem(t, caCall(t, uc, "/api/v1/me/orders?limit=x")); p["code"] != "invalid" {
		t.Errorf("a bad limit = %v", p)
	}
}

func TestClientOrders_Get(t *testing.T) {
	t.Parallel()
	uc := &clientAreaCases{}
	rec := caCall(t, uc, "/api/v1/me/orders/"+orOrder.String())
	body := rec.Body.String()
	if rec.Code != 200 || uc.id != orOrder || !strings.Contains(body, `"pix":{"kind":"email"`) ||
		!strings.Contains(body, `"whatsappUrl":"https://wa.me/5592999990000?text=Ol%C3%A1`) && !strings.Contains(body, "wa.me/5592999990000") {
		t.Errorf("%d %s", rec.Code, body)
	}
	wantNoStore(t, rec)
	for name, c := range map[string]struct {
		path string
		err  error
	}{
		"not an id":       {"/api/v1/me/orders/xyz", nil},
		"not the account": {"/api/v1/me/orders/" + orOrder.String(), shared.ErrNotFound},
	} {
		rec := caCall(t, &clientAreaCases{err: c.err}, c.path)
		if p := clientProblem(t, rec); rec.Code != 404 || p["code"] != "not_found" {
			t.Errorf("%s: %d %v", name, rec.Code, p)
		}
	}
}
