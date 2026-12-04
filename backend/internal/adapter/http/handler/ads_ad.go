package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// maxDailyBudgetCents is the contract's largest daily budget asked for
// (getAdMinimumBudget, daily).
const maxDailyBudgetCents = 100000000000

// MinimumBudget is GET /api/v1/admin/ads/meta/minimum-budget: Meta's
// minimum, and the plan when daily, start and end are all given.
func (h *Ads) MinimumBudget(w http.ResponseWriter, r *http.Request) {
	q, err := budgetQuery(r)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	v, err := h.uc.MinimumBudget(r.Context(), q)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewMinimumBudget(v) })
}

// budgetQuery reads ?daily, ?start and ?end, each optional.
func budgetQuery(r *http.Request) (appads.BudgetQuery, error) {
	var (
		q      appads.BudgetQuery
		issues []shared.FieldError
	)
	if raw := r.URL.Query().Get("daily"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 || n > maxDailyBudgetCents {
			issues = append(issues, shared.FieldError{Field: "daily", Message: "Informe o orçamento por dia."})
		} else {
			q.Daily = &n
		}
	}
	q.Start = optionalDate(r, "start", &issues)
	q.End = optionalDate(r, "end", &issues)
	if len(issues) > 0 {
		return appads.BudgetQuery{}, shared.NewValidationError(issues...)
	}
	return q, nil
}

// optionalDate reads the day named name from the query: the zero day when
// it is absent, an issue when it is not AAAA-MM-DD.
func optionalDate(r *http.Request, name string, issues *[]shared.FieldError) shared.CivilDate {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return shared.CivilDate{}
	}
	d, err := shared.ParseCivilDate(raw)
	if err != nil {
		*issues = append(*issues, shared.FieldError{Field: name, Message: "Use uma data no formato AAAA-MM-DD."})
	}
	return d
}

// Cities is GET /api/v1/admin/ads/meta/cities: Meta's search, or the
// store's own city without ?q.
func (h *Ads) Cities(w http.ResponseWriter, r *http.Request) {
	list, err := h.uc.Cities(r.Context(), r.URL.Query().Get("q"))
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewMetaCities(list) })
}

// ListAds is GET /api/v1/admin/ads: "Anúncios", one page.
func (h *Ads) ListAds(w http.ResponseWriter, r *http.Request) {
	page, err := pageRequest(r)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	filter := appads.ListFilter{Status: ads.Status(r.URL.Query().Get("status"))}
	v, err := h.uc.List(r.Context(), filter, page)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewAdPage(v) })
}

// CreateAd is POST /api/v1/admin/ads: "Novo anúncio", with its
// Idempotency-Key.
func (h *Ads) CreateAd(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeKeyed(w, r, h.log, dto.NewAdRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.Create(r.Context(), in)
	reply(w, r, h.log, http.StatusCreated, err, func() any { return dto.NewAd(v) })
}

// GetAd is GET /api/v1/admin/ads/{adId}, with the days of ?from and ?to.
func (h *Ads) GetAd(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.ID](w, r, h.log, "adId")
	if !ok {
		return
	}
	var issues []shared.FieldError
	p := appads.Period{From: optionalDate(r, "from", &issues), To: optionalDate(r, "to", &issues)}
	if len(issues) > 0 {
		respond.Error(w, r, h.log, shared.NewValidationError(issues...))
		return
	}
	v, err := h.uc.Get(r.Context(), id, p)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewAd(v) })
}

// DiscardAd is POST /api/v1/admin/ads/{adId}/discard: "Excluir rascunho".
func (h *Ads) DiscardAd(w http.ResponseWriter, r *http.Request) {
	in, ok := h.action(w, r)
	if !ok {
		return
	}
	reply(w, r, h.log, http.StatusNoContent, h.uc.Discard(r.Context(), in), nil)
}

// SubmitAd is POST /api/v1/admin/ads/{adId}/submit: "Enviar para a Meta".
func (h *Ads) SubmitAd(w http.ResponseWriter, r *http.Request) { h.act(w, r, h.uc.Submit) }

// PauseAd is POST /api/v1/admin/ads/{adId}/pause: "Pausar".
func (h *Ads) PauseAd(w http.ResponseWriter, r *http.Request) { h.act(w, r, h.uc.Pause) }

// ResumeAd is POST /api/v1/admin/ads/{adId}/resume: "Retomar".
func (h *Ads) ResumeAd(w http.ResponseWriter, r *http.Request) { h.act(w, r, h.uc.Resume) }

// EndAd is POST /api/v1/admin/ads/{adId}/end: "Encerrar".
func (h *Ads) EndAd(w http.ResponseWriter, r *http.Request) { h.act(w, r, h.uc.End) }

// ChangeAdBudget is PUT /api/v1/admin/ads/{adId}/budget: "Mudar orçamento".
func (h *Ads) ChangeAdBudget(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.ID](w, r, h.log, "adId")
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.AdBudgetRequest) (appads.BudgetInput, error) { return req.Input(id) })
	if !ok {
		return
	}
	v, err := h.uc.ChangeBudget(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewAd(v) })
}

// act runs one of the actions that answer the ad.
func (h *Ads) act(w http.ResponseWriter, r *http.Request, do func(context.Context, appads.ActionInput) (appads.AdView, error)) {
	in, ok := h.action(w, r)
	if !ok {
		return
	}
	v, err := do(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewAd(v) })
}

// action reads the ad's id and the version of an AdActionRequest.
func (h *Ads) action(w http.ResponseWriter, r *http.Request) (appads.ActionInput, bool) {
	id, ok := idParam[shared.ID](w, r, h.log, "adId")
	if !ok {
		return appads.ActionInput{}, false
	}
	return decode(w, r, h.log, func(req dto.AdActionRequest) (appads.ActionInput, error) { return req.Input(id) })
}
