package handler_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var auditAt = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

// auditCases is a fake AuditUseCases answering a fixed page or err, and
// recording what it was asked.
type auditCases struct {
	page   shared.Page[appaudit.EntryView]
	err    error
	filter appaudit.Filter
	asked  shared.PageRequest
}

func (u *auditCases) List(_ context.Context, f appaudit.Filter, p shared.PageRequest) (shared.Page[appaudit.EntryView], error) {
	u.filter, u.asked = f, p
	return u.page, u.err
}

func auditHandler(t *testing.T, uc handler.AuditUseCases) *handler.Audit {
	t.Helper()
	h, err := handler.NewAudit(handler.AuditDeps{UseCases: uc, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func getAudit(t *testing.T, h *handler.Audit, query string) (*http.Request, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit"+query, nil)
	rec := httptest.NewRecorder()
	h.List(rec, r)
	return r, rec
}

func someEntries() shared.Page[appaudit.EntryView] {
	ana := shared.UserID(mustID("01936d1e-8b5a-7c2e-9f3a-00000000a0a1"))
	return shared.Page[appaudit.EntryView]{
		NextCursor: "opaque-cursor",
		Items: []appaudit.EntryView{
			{
				ID: "e1", At: auditAt, Actor: appaudit.ActorView{Kind: audit.ActorMember, UserID: &ana, Name: "Ana Souza"},
				Action: audit.ActionChanged, Area: audit.AreaCatalog,
				Subject: appaudit.SubjectView{Kind: audit.SubjectItem, ID: "01936d1e-8b5a-7c2e-9f3a-00000000a0b1", Label: "Banco de couro"},
				Changes: []appaudit.ChangeView{
					{Row: audit.RowUpdate, Field: "price_cents", Label: "Preço", Kind: audit.KindMoney, From: json.RawMessage(`1000`), To: json.RawMessage(`1500`), Currency: "BRL"},
					{Row: audit.RowUpdate, Field: "description", Label: "Descrição", Kind: audit.KindText, From: json.RawMessage(`null`), To: json.RawMessage(`"Couro legítimo"`)},
				},
			},
			{
				ID: "e2", At: auditAt.Add(-time.Hour), Actor: appaudit.ActorView{Kind: audit.ActorClient},
				Action: audit.ActionCreated, Area: audit.AreaOrders,
				Subject: appaudit.SubjectView{Kind: audit.SubjectOrder, Label: "P-0231"},
				Changes: []appaudit.ChangeView{{Row: audit.RowInsert, Field: "note", Label: "Observação", Kind: audit.KindText, To: json.RawMessage(`"Entregar à tarde"`)}},
			},
		},
	}
}

func TestAudit_List_AnswersThePageAsTheContractSays(t *testing.T) {
	t.Parallel()

	uc := &auditCases{page: someEntries()}
	r, rec := getAudit(t, auditHandler(t, uc), "?limit=20&cursor=abc")
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	if rec.Code != http.StatusOK || uc.asked.Cursor() != "abc" || uc.asked.Limit() != 20 {
		t.Fatalf("%d %s, asked %v", rec.Code, rec.Body.String(), uc.asked)
	}
	var out struct {
		Items []struct {
			ID      string                       `json:"id"`
			Actor   map[string]any               `json:"actor"`
			Changes []map[string]json.RawMessage `json:"changes"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || out.NextCursor != "opaque-cursor" || out.Items[0].ID != "e1" {
		t.Fatalf("page = %s", rec.Body.String())
	}
	// A member carries an id and a name; a client carries its kind alone.
	if a := out.Items[0].Actor; a["kind"] != "member" || a["name"] != "Ana Souza" || a["userId"] == nil {
		t.Errorf("member actor = %v", a)
	}
	if a := out.Items[1].Actor; len(a) != 1 || a["kind"] != "client" {
		t.Errorf("client actor = %v, want its kind alone", a)
	}
	// from and to are the raw JSON values, and absent when the service has none.
	first, second := out.Items[0].Changes, out.Items[1].Changes
	if string(first[0]["from"]) != "1000" || string(first[0]["to"]) != "1500" || string(first[1]["from"]) != "null" {
		t.Errorf("values = %v", first)
	}
	if _, has := second[0]["from"]; has || string(second[0]["to"]) != `"Entregar à tarde"` {
		t.Errorf("insert change = %v, want no from", second[0])
	}
}

func TestAudit_List_TheLastPageHasNoCursorAndAnEmptyOneHasItems(t *testing.T) {
	t.Parallel()

	r, rec := getAudit(t, auditHandler(t, &auditCases{}), "")
	checkContract(t, r, rec)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) || strings.Contains(rec.Body.String(), "nextCursor") {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestAudit_List_PassesTheFiltersToTheUseCase(t *testing.T) {
	t.Parallel()

	uc := &auditCases{}
	member := "01936d1e-8b5a-7c2e-9f3a-00000000a0a1"
	r, rec := getAudit(t, auditHandler(t, uc), "?area=pedidos&actorKind=member&memberId="+member+"&from=2026-11-01&to=2026-11-30")
	checkContract(t, r, rec)
	f := uc.filter
	if rec.Code != http.StatusOK || f.Area == nil || *f.Area != audit.AreaOrders || f.ActorKind == nil || *f.ActorKind != audit.ActorMember ||
		f.Member == nil || f.Member.String() != member || f.From == nil || f.From.String() != "2026-11-01" || f.To == nil || f.To.String() != "2026-11-30" {
		t.Errorf("%d, filter = %+v", rec.Code, f)
	}

	uc = &auditCases{}
	getAudit(t, auditHandler(t, uc), "")
	if f := uc.filter; f.Area != nil || f.ActorKind != nil || f.Member != nil || f.From != nil || f.To != nil || uc.asked.Limit() != shared.DefaultPageLimit {
		t.Errorf("no query: filter = %+v, limit %d", f, uc.asked.Limit())
	}
}

func TestAudit_List_Refusals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		err   error
		want  int
		code  string
		field string
	}{
		{"a member id that is not an id", "?memberId=ana", nil, http.StatusBadRequest, "invalid", "memberId"},
		{"a date that is not a date", "?from=01/11/2026", nil, http.StatusBadRequest, "invalid", "from"},
		{"another bad date", "?to=2026-13-40", nil, http.StatusBadRequest, "invalid", "to"},
		{"a limit that is not a number", "?limit=muitos", nil, http.StatusBadRequest, "invalid", "limit"},
		{"a limit over 100", "?limit=101", nil, http.StatusBadRequest, "invalid", "limit"},
		{"an area the use case refuses", "?area=nada", shared.NewValidationError(shared.FieldError{Field: "area", Message: "Área inválida."}), http.StatusBadRequest, "invalid", "area"},
		{"an altered cursor", "?cursor=x", shared.NewValidationError(shared.FieldError{Field: "cursor", Message: "Cursor inválido."}), http.StatusBadRequest, "invalid", "cursor"},
		{"a role without audit:read", "", shared.ErrForbidden, http.StatusForbidden, "forbidden", ""},
		{"no caller", "", shared.ErrUnauthenticated, http.StatusUnauthorized, "unauthenticated", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r, rec := getAudit(t, auditHandler(t, &auditCases{err: tt.err}), tt.query)
			checkContract(t, r, rec)
			var p map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatalf("body is not JSON: %q", rec.Body.String())
			}
			if rec.Code != tt.want || p["code"] != tt.code || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/problem+json") {
				t.Errorf("answered %d %v (%s), want %d %s", rec.Code, p, rec.Header().Get("Content-Type"), tt.want, tt.code)
			}
			if tt.field != "" && !hasIssue(p, tt.field) {
				t.Errorf("problem %v does not name %s", p, tt.field)
			}
		})
	}
}

func TestAudit_NeedsItsParts(t *testing.T) {
	t.Parallel()

	if _, err := handler.NewAudit(handler.AuditDeps{Log: slog.New(slog.DiscardHandler)}); err == nil {
		t.Error("no use case: want an error")
	}
	if _, err := handler.NewAudit(handler.AuditDeps{UseCases: &auditCases{}}); err == nil {
		t.Error("no logger: want an error")
	}
}
