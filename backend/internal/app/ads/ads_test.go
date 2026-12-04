package ads_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The catalog of the ads world: one published item with a photo, one kit
// that is not on the page, and one archived item.
var (
	itemID     = shared.ID{0x11}
	kitID      = shared.ID{0x12}
	archivedID = shared.ID{0x13}
	itemPhoto  = shared.PhotoID{0x21}
	jpeg       = []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3}
)

// ready connects the world's store to Meta, picks the default assets and
// fills its catalog and photos.
func (w *world) ready() *world {
	w.t.Helper()
	w.connected()
	if _, err := w.svc.Choose(w.as(w.owner), goodChoice()); err != nil {
		w.t.Fatalf("Choose: %v", err)
	}
	w.catalog.Put(itemID, appads.TargetFacts{Name: "Banco de couro", Published: true,
		Photos: []appads.PhotoFile{{ID: itemPhoto, Key: "t/x/items/i/p21"}}})
	w.catalog.Put(kitID, appads.TargetFacts{Name: "Kit Natal"})
	w.catalog.Put(archivedID, appads.TargetFacts{Name: "Velho", Archived: true, Published: true})
	for _, id := range []shared.ID{itemID, kitID, archivedID} {
		w.ads.AllowTarget(w.tenant, id)
	}
	w.photos.Put("t/x/items/i/p21", jpeg)
	w.photos.Put("t/x/portal/cover/c0", jpeg)
	return w
}

func readyWorld(t *testing.T) *world { t.Helper(); return newWorld(t).ready() }

func brl(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, ads.Currency)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func day(t *testing.T, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// keySeq numbers the keys of the parallel tests.
var keySeq atomic.Int64

// newAd is a traffic ad of the item, from 2026-12-05 to 2026-12-14.
func (w *world) newAd(mod ...func(*appads.NewAdInput)) appads.NewAdInput {
	n := keySeq.Add(1)
	in := appads.NewAdInput{
		Key:  appshared.IdempotencyKey{Key: "k" + strconv.FormatInt(n, 10), RequestHash: [32]byte{byte(n), byte(n >> 8)}},
		Kind: ads.KindTraffic, Name: "Banco no Natal", Text: "Banco de couro sob medida.",
		Target: ads.Target{Kind: ads.TargetItem, ID: itemID}, Photo: ads.Photo{Source: ads.PhotoCatalog, ID: itemPhoto},
		Creative: ads.Creative{Headline: "Feito à mão"}, DailyBudget: brl(w.t, 2000),
		Area:  appads.AreaInput{CityKey: "2673660", CityName: "Campinas", Region: "São Paulo", RadiusKm: 10},
		Start: day(w.t, "2026-12-05"), End: day(w.t, "2026-12-14"),
	}
	for _, m := range mod {
		m(&in)
	}
	return in
}

func (w *world) created(mod ...func(*appads.NewAdInput)) appads.AdView {
	w.t.Helper()
	v, err := w.svc.Create(w.as(w.admin), w.newAd(mod...))
	if err != nil {
		w.t.Fatalf("Create: %v", err)
	}
	return v
}

func (w *world) record(id shared.ID) ads.Record {
	w.t.Helper()
	rec, ok := w.ads.Record(w.tenant, id)
	if !ok {
		w.t.Fatalf("ad %s is not stored", id)
	}
	return rec
}

func fieldsOf(err error) []string {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	var out []string
	for _, f := range ve.Fields {
		out = append(out, f.Field+": "+f.Message)
	}
	return out
}

func TestCreate_MakesTheChainAndSendsToReview(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	if v.Status != ads.StatusInReview || v.Version != 3 || v.Target.Name != "Banco de couro" || v.Plan == nil ||
		v.Plan.Days != 10 || v.Plan.Total != brl(t, 20000) || v.BudgetChangesLeft != 4 {
		t.Fatalf("view = %+v", v)
	}
	// The ad starts tomorrow: its period is today's, until it starts.
	if v.Photo.URL == "" || v.Results.From != day(t, "2026-12-04") || v.Results.To != day(t, "2026-12-04") {
		t.Errorf("photo %q, period %s..%s", v.Photo.URL, v.Results.From, v.Results.To)
	}
	refs := w.record(v.ID).Progress.Refs
	for _, id := range []string{refs.AdID, refs.AdSetID, refs.CampaignID} {
		if st, ok := w.connector.Status(id); !ok || st != appads.RunActive {
			t.Errorf("object %s is %s, want ACTIVE", id, st)
		}
	}
	if w.connector.Objects("campaign") != 1 || w.connector.Objects("leadform") != 0 {
		t.Errorf("campaigns %d, forms %d", w.connector.Objects("campaign"), w.connector.Objects("leadform"))
	}
}

func TestCreate_LeadFormAndWhatsApp(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	form := w.created(func(in *appads.NewAdInput) {
		in.Kind, in.Creative = ads.KindLeadForm, ads.Creative{LeadForm: &ads.LeadForm{AsksOptIn: true}}
		in.Target, in.Photo = ads.Target{Kind: ads.TargetPage}, ads.Photo{Source: ads.PhotoStoreCover}
	})
	if form.Status != ads.StatusInReview || w.record(form.ID).Progress.LeadFormID == "" || !form.Creative.LeadForm.AsksOptIn {
		t.Errorf("lead form ad = %+v", form)
	}
	chat := w.created(func(in *appads.NewAdInput) {
		in.Kind, in.Creative = ads.KindWhatsApp, ads.Creative{WelcomeMessage: "Olá! Como podemos ajudar?"}
		in.Target, in.Photo = ads.Target{Kind: ads.TargetBuild}, ads.Photo{Source: ads.PhotoStoreCover}
	})
	if chat.Status != ads.StatusInReview || chat.Creative.WelcomeMessage == "" {
		t.Errorf("whatsapp ad = %+v", chat)
	}
}

func TestCreate_ReplaysItsKey(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	in := w.newAd()
	first, err := w.svc.Create(w.as(w.admin), in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.svc.Create(w.as(w.admin), in)
	if err != nil || again.ID != first.ID || w.connector.Objects("campaign") != 1 || w.ads.Len(w.tenant) != 1 {
		t.Errorf("replay = %s (%v), campaigns %d", again.ID, err, w.connector.Objects("campaign"))
	}
	other := in
	other.Key.RequestHash = [32]byte{0xee}
	if _, err := w.svc.Create(w.as(w.admin), other); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("the key with another body: %v", err)
	}
	in.Key = appshared.IdempotencyKey{}
	if _, err := w.svc.Create(w.as(w.admin), in); !errors.Is(err, appads.ErrIdempotencyKeyRequired) {
		t.Errorf("no key: %v", err)
	}
}

func TestCreate_ChecksTheForm(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		mod  func(*appads.NewAdInput)
		want []string
	}{
		"below the minimum": {func(in *appads.NewAdInput) { in.DailyBudget = brl(t, 599) },
			[]string{"dailyBudget: O orçamento mínimo por dia é R$ 6,00."}},
		"start before today": {func(in *appads.NewAdInput) { in.Start = day(t, "2026-12-03") },
			[]string{"schedule.start: O início não pode ser antes de hoje."}},
		"archived item": {func(in *appads.NewAdInput) {
			in.Target.ID, in.Photo = archivedID, ads.Photo{Source: ads.PhotoStoreCover}
		},
			[]string{"target: Este item não está mais no catálogo."}},
		"kit not on the page": {func(in *appads.NewAdInput) {
			in.Target, in.Photo = ads.Target{Kind: ads.TargetKit, ID: kitID}, ads.Photo{Source: ads.PhotoStoreCover}
		}, []string{"target: Este kit não aparece na página da loja. Publique-o antes de anunciar."}},
		"photo of another item": {func(in *appads.NewAdInput) { in.Photo.ID = shared.PhotoID{0x99} },
			[]string{"photo: Esta foto não é do item escolhido."}},
		"no radius and no name": {func(in *appads.NewAdInput) { in.Area.RadiusKm, in.Name = 0, "" },
			[]string{"area.radiusKm: O raio vai de 1 a 80 km."}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := readyWorld(t)
			_, err := w.svc.Create(w.as(w.owner), w.newAd(tt.mod))
			if got := fieldsOf(err); strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("fields = %v (%v), want %v", got, err, tt.want)
			}
			if w.ads.Len(w.tenant) != 0 {
				t.Error("a refused form kept an ad")
			}
		})
	}
}

func TestCreate_NeedsThePageAndTheConnection(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.store.Edit(func(f *appads.StoreFacts) { f.Published, f.Cover = false, nil })
	if _, err := w.svc.Create(w.as(w.owner), w.newAd()); !errors.Is(err, appads.ErrStoreNotPublished) {
		t.Errorf("unpublished page: %v", err)
	}
	_, err := w.svc.Create(w.as(w.owner), w.newAd(func(in *appads.NewAdInput) {
		in.Kind, in.Creative = ads.KindWhatsApp, ads.Creative{WelcomeMessage: "Oi"}
		in.Photo = ads.Photo{Source: ads.PhotoStoreCover}
	}))
	if got := fieldsOf(err); len(got) != 1 || !strings.Contains(got[0], "capa") {
		t.Errorf("no cover: %v", err)
	}

	fresh := newWorld(t)
	_, err = fresh.svc.Create(fresh.as(fresh.owner), fresh.newAd())
	isErr(t, err, appads.ErrNotConnected)
	fresh.connected()
	_, err = fresh.svc.Create(fresh.as(fresh.owner), fresh.newAd())
	isErr(t, err, appads.ErrConnectionIncomplete)
}

func TestCreate_MetaFailureKeepsADraftThatSubmitResumes(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.connector.Fail("CreateAdSet", appads.ErrMetaUnavailable)
	_, err := w.svc.Create(w.as(w.admin), w.newAd())
	var kept *appads.DraftKeptError
	if !errors.As(err, &kept) || !errors.Is(err, appads.ErrMetaUnavailable) || kept.Name != "Banco no Natal" {
		t.Fatalf("error = %v, want a DraftKeptError", err)
	}
	rec := w.record(kept.Ad)
	if rec.Status != ads.StatusDraft || rec.Progress.Refs.CampaignID == "" || rec.Progress.ImageHash == "" || !rec.Submitting.IsZero() {
		t.Fatalf("draft = %+v", rec)
	}
	w.connector.Fail("CreateAdSet", nil)
	v, err := w.svc.Submit(w.as(w.owner), appads.ActionInput{ID: kept.Ad, Version: rec.Version})
	if err != nil || v.Status != ads.StatusInReview {
		t.Fatalf("Submit = %+v, %v", v.Status, err)
	}
	if w.connector.Objects("campaign") != 1 || w.connector.Calls("UploadImage") != 1 {
		t.Errorf("the resume made a second campaign (%d) or upload (%d)", w.connector.Objects("campaign"), w.connector.Calls("UploadImage"))
	}
	_, err = w.svc.Submit(w.as(w.owner), appads.ActionInput{ID: kept.Ad, Version: v.Version})
	var moved *appads.MoveRefusedError
	if !errors.As(err, &moved) || moved.Title != appads.MsgAlreadySent {
		t.Errorf("a second submit: %v", err)
	}
}

func TestCreate_RefusedTokenMarksReconnect(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.cache.Set(context.Background(), mustKey(t, w), int64(600), time.Minute) //nolint:errcheck // the fake cache never fails
	w.connector.RefuseTokens(true)
	_, err := w.svc.Create(w.as(w.owner), w.newAd())
	isErr(t, err, ads.ErrReconnectNeeded)
	if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionNeedsReconnect {
		t.Errorf("state = %s", rec.State)
	}
}

func mustKey(t *testing.T, w *world) appshared.Key {
	t.Helper()
	k, err := appshared.TenantKey(w.tenant, "ads", "minimum-budget", fake.DefaultAdAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSubmit_WaitsForARunningSend(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.connector.Fail("CreateAd", &appads.RefusedError{Code: 100, Message: "bad"})
	_, err := w.svc.Create(w.as(w.admin), w.newAd())
	var kept *appads.DraftKeptError
	if !errors.As(err, &kept) {
		t.Fatal(err)
	}
	if _, ok := appads.IsRefused(err); !ok {
		t.Errorf("error = %v, want Meta's refusal inside", err)
	}
	w.connector.Fail("CreateAd", nil)
	rec := w.record(kept.Ad)
	a, err := ads.Restore(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.BeginSubmit(w.clock.Now()); err != nil {
		t.Fatal(err)
	}
	taken := a.Record()
	taken.Version = rec.Version
	// Another send holds the draft: its lease is stored.
	err = updateRecord(w, taken)
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Submit(w.as(w.owner), appads.ActionInput{ID: kept.Ad, Version: rec.Version + 1})
	isErr(t, err, ads.ErrSubmitInProgress)
	err = w.svc.Discard(w.as(w.owner), appads.ActionInput{ID: kept.Ad, Version: rec.Version + 1})
	isErr(t, err, ads.ErrSubmitInProgress)
}

// updateRecord stores rec as the ad's row, through the repository.
func updateRecord(w *world, rec ads.Record) error {
	a, err := ads.Restore(rec)
	if err != nil {
		return err
	}
	return w.inStore(func(ctx context.Context) error { return w.ads.Update(ctx, a) })
}

// inStore runs fn in a staff transaction of the world's store.
func (w *world) inStore(fn func(ctx context.Context) error) error {
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: w.tenant, UserID: w.owner.UserID()})
	return sharedfake.NewTxManager().WithinTx(ctx, fn)
}

func TestDiscard_DeletesTheDraftAndItsObjects(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.connector.Fail("CreateCreative", appads.ErrMetaUnavailable)
	_, err := w.svc.Create(w.as(w.admin), w.newAd())
	var kept *appads.DraftKeptError
	if !errors.As(err, &kept) {
		t.Fatal(err)
	}
	rec := w.record(kept.Ad)
	isErr(t, w.svc.Discard(w.as(w.admin), appads.ActionInput{ID: kept.Ad, Version: rec.Version + 5}), shared.ErrVersionConflict)
	if err := w.svc.Discard(w.as(w.admin), appads.ActionInput{ID: kept.Ad, Version: rec.Version}); err != nil {
		t.Fatal(err)
	}
	if w.ads.Len(w.tenant) != 0 || w.connector.Objects("campaign") != 0 || w.connector.Objects("adset") != 0 {
		t.Errorf("left %d ads, %d campaigns", w.ads.Len(w.tenant), w.connector.Objects("campaign"))
	}
	w.connector.Fail("CreateCreative", nil)
	v := w.created()
	err = w.svc.Discard(w.as(w.admin), appads.ActionInput{ID: v.ID, Version: v.Version})
	var moved *appads.MoveRefusedError
	if !errors.As(err, &moved) || moved.Title != appads.MsgOnlyDrafts {
		t.Errorf("discard of a sent ad: %v", err)
	}
}

func TestMoves_SwitchTheCampaignFirst(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	campaign := w.record(v.ID).Progress.Refs.CampaignID
	act := func(do func(context.Context, appads.ActionInput) (appads.AdView, error), version int) (appads.AdView, error) {
		return do(w.as(w.admin), appads.ActionInput{ID: v.ID, Version: version})
	}
	_, err := act(w.svc.Pause, v.Version)
	var moved *appads.MoveRefusedError
	if !errors.As(err, &moved) || moved.Title != appads.MsgCannotPause {
		t.Fatalf("pause in review: %v", err)
	}
	w.approve(v.ID)
	cur := w.record(v.ID)
	paused, err := act(w.svc.Pause, cur.Version)
	if st, _ := w.connector.Status(campaign); err != nil || paused.Status != ads.StatusPaused || st != appads.RunPaused {
		t.Fatalf("pause: %v, campaign %s", err, st)
	}
	resumed, err := act(w.svc.Resume, paused.Version)
	if st, _ := w.connector.Status(campaign); err != nil || resumed.Status != ads.StatusActive || st != appads.RunActive {
		t.Fatalf("resume: %v, campaign %s", err, st)
	}
	_, err = act(w.svc.End, paused.Version)
	isErr(t, err, shared.ErrVersionConflict)
	ended, err := act(w.svc.End, resumed.Version)
	if st, _ := w.connector.Status(campaign); err != nil || ended.Status != ads.StatusEnded || st != appads.RunArchived ||
		!ended.EndedAt.Equal(w.clock.Now()) {
		t.Fatalf("end: %v, campaign %s", err, st)
	}
	if _, err := act(w.svc.Resume, ended.Version); !errors.As(err, &moved) || moved.Title != appads.MsgCannotResume {
		t.Errorf("resume an ended ad: %v", err)
	}
}

// approve makes Meta approve the ad and the worker see it.
func (w *world) approve(id shared.ID) {
	w.t.Helper()
	w.connector.SetAdState(w.record(id).Progress.Refs.AdID, appads.AdState{Review: appads.ReviewApproved})
	if _, err := w.svc.Poll(w.system()); err != nil {
		w.t.Fatalf("Poll: %v", err)
	}
	if st := w.record(id).Status; st != ads.StatusActive {
		w.t.Fatalf("status after approval = %s", st)
	}
}

func (w *world) system() context.Context {
	p, err := shared.NewSystemPrincipal(w.tenant)
	if err != nil {
		w.t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func TestResume_RefusedPastTheEnd(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	w.approve(v.ID)
	paused, err := w.svc.Pause(w.as(w.owner), appads.ActionInput{ID: v.ID, Version: w.record(v.ID).Version})
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC))
	_, err = w.svc.Resume(w.as(w.owner), appads.ActionInput{ID: v.ID, Version: paused.Version})
	var moved *appads.MoveRefusedError
	if !errors.As(err, &moved) {
		t.Errorf("resume after the end date: %v", err)
	}
}

func TestChangeBudget(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	adSet := w.record(v.ID).Progress.Refs.AdSetID
	for i := range ads.MaxBudgetChangesPerHour {
		w.clock.Advance(time.Minute)
		got, err := w.svc.ChangeBudget(w.as(w.admin), appads.BudgetInput{ID: v.ID, Version: v.Version, Daily: brl(t, int64(3000+i))})
		if err != nil {
			t.Fatalf("change %d: %v", i, err)
		}
		v = got
	}
	if w.connector.Budget(adSet) != 3003 || v.BudgetChangesLeft != 0 || v.NextBudgetChangeAt.IsZero() {
		t.Fatalf("budget at Meta %d, left %d, next %v", w.connector.Budget(adSet), v.BudgetChangesLeft, v.NextBudgetChangeAt)
	}
	_, err := w.svc.ChangeBudget(w.as(w.admin), appads.BudgetInput{ID: v.ID, Version: v.Version, Daily: brl(t, 5000)})
	var limit *appads.BudgetLimitError
	// The first change was at 15:01 UTC, 12:01 in São Paulo: the next is
	// allowed at 13:01 there.
	if !errors.As(err, &limit) || !errors.Is(err, ads.ErrBudgetChangeLimit) ||
		!strings.HasSuffix(limit.Title, "Tente de novo às 13:01.") || !limit.RetryAt.Equal(start.Add(61*time.Minute)) {
		t.Fatalf("fifth change: %v", err)
	}
	if w.connector.Budget(adSet) != 3003 {
		t.Error("Meta changed on a refused change")
	}
}

func TestChangeBudget_MetasOwnLimitAndTheRules(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	w.connector.LimitBudgets(true)
	_, err := w.svc.ChangeBudget(w.as(w.owner), appads.BudgetInput{ID: v.ID, Version: v.Version, Daily: brl(t, 4000)})
	var limit *appads.BudgetLimitError
	if !errors.As(err, &limit) || !limit.RetryAt.Equal(start.Add(time.Hour)) {
		t.Errorf("Meta's limit: %v", err)
	}
	w.connector.LimitBudgets(false)
	_, err = w.svc.ChangeBudget(w.as(w.owner), appads.BudgetInput{ID: v.ID, Version: v.Version, Daily: brl(t, 100)})
	if got := fieldsOf(err); len(got) != 1 || !strings.Contains(got[0], "R$ 6,00") {
		t.Errorf("below the minimum: %v", err)
	}
	ended, err := w.svc.End(w.as(w.owner), appads.ActionInput{ID: v.ID, Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.ChangeBudget(w.as(w.owner), appads.BudgetInput{ID: v.ID, Version: ended.Version, Daily: brl(t, 4000)})
	var moved *appads.MoveRefusedError
	if !errors.As(err, &moved) || moved.Title != appads.MsgCannotBudget {
		t.Errorf("an ended ad: %v", err)
	}
}

func TestChangeBudget_DraftChangesOnlyHere(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.connector.Fail("CreateCampaign", appads.ErrMetaUnavailable)
	_, err := w.svc.Create(w.as(w.admin), w.newAd())
	var kept *appads.DraftKeptError
	if !errors.As(err, &kept) {
		t.Fatal(err)
	}
	v, err := w.svc.ChangeBudget(w.as(w.admin), appads.BudgetInput{ID: kept.Ad, Version: w.record(kept.Ad).Version, Daily: brl(t, 900)})
	if err != nil || v.DailyBudget != brl(t, 900) || v.BudgetChangesLeft != 4 || w.connector.Calls("SetDailyBudget") != 0 {
		t.Errorf("draft change: %+v, %v", v.DailyBudget, err)
	}
}

func TestMinimumBudget(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	daily := int64(1500)
	v, err := w.svc.MinimumBudget(w.as(w.admin), appads.BudgetQuery{Daily: &daily, Start: day(t, "2026-12-04"), End: day(t, "2026-12-06")})
	if err != nil || v.Minimum != brl(t, 600) || v.Plan == nil || v.Plan.Days != 3 || v.Plan.Total != brl(t, 4500) {
		t.Fatalf("view = %+v, %v", v, err)
	}
	w.connector.SetMinimum(900)
	again, err := w.svc.MinimumBudget(w.as(w.admin), appads.BudgetQuery{})
	if err != nil || again.Minimum != brl(t, 600) || again.Plan != nil || w.connector.Calls("MinimumBudget") != 1 {
		t.Errorf("within 10 minutes Meta is asked again: %+v, calls %d", again, w.connector.Calls("MinimumBudget"))
	}
	w.clock.Advance(appads.MinimumBudgetTTL + time.Second)
	if later, _ := w.svc.MinimumBudget(w.as(w.admin), appads.BudgetQuery{}); later.Minimum != brl(t, 900) {
		t.Errorf("after 10 minutes = %v", later.Minimum)
	}
	low := int64(10)
	_, err = w.svc.MinimumBudget(w.as(w.admin), appads.BudgetQuery{Daily: &low, Start: day(t, "2026-12-01"), End: day(t, "2026-12-06")})
	got := strings.Join(fieldsOf(err), "|")
	if !strings.Contains(got, "daily: O orçamento mínimo") || !strings.Contains(got, "start: O início não pode ser antes de hoje.") {
		t.Errorf("fields = %s", got)
	}
}

func TestCities(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	got, err := w.svc.Cities(w.as(w.owner), "camp")
	if err != nil || len(got) != 2 {
		t.Fatalf("search = %+v, %v", got, err)
	}
	if got, err := w.svc.Cities(w.as(w.owner), ""); err != nil || len(got) != 0 {
		t.Errorf("no address = %+v, %v", got, err)
	}
	w.store.SetCity("SÃO PAULO", "sp")
	if got, err := w.svc.Cities(w.as(w.owner), ""); err != nil || len(got) != 1 || got[0].Key != "2676360" {
		t.Errorf("own city = %+v, %v", got, err)
	}
	w.store.SetCity("Campinas", "AM")
	if got, _ := w.svc.Cities(w.as(w.owner), ""); len(got) != 0 {
		t.Errorf("a city of another state = %+v", got)
	}
	if _, err := w.svc.Cities(w.as(w.owner), "a"); fieldsOf(err) == nil {
		t.Errorf("one letter: %v", err)
	}
}

func TestListAndGet(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	first := w.created()
	w.clock.Advance(time.Minute)
	second := w.created(func(in *appads.NewAdInput) {
		in.Target, in.Photo, in.Creative = ads.Target{Kind: ads.TargetPage}, ads.Photo{Source: ads.PhotoStoreCover}, ads.Creative{}
	})
	page, err := w.svc.List(w.as(w.viewer), appads.ListFilter{}, mustPage(t, 1))
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != second.ID || page.NextCursor == "" {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	next, err := w.svc.List(w.as(w.staff), appads.ListFilter{Status: ads.StatusInReview}, mustPage2(t, page.NextCursor))
	if err != nil || len(next.Items) != 1 || next.Items[0].Target.Name != "Banco de couro" || next.Items[0].SpendToday != brl(t, 0) {
		t.Fatalf("second page = %+v, %v", next, err)
	}
	if _, err := w.svc.List(w.as(w.viewer), appads.ListFilter{Status: "lost"}, mustPage(t, 5)); fieldsOf(err) == nil {
		t.Errorf("unknown status: %v", err)
	}
	if _, err := w.svc.Get(w.as(w.viewer), first.ID, appads.Period{From: day(t, "2026-12-10"), To: day(t, "2026-12-01")}); fieldsOf(err) == nil {
		t.Errorf("reversed period: %v", err)
	}
	if _, err := w.svc.Get(w.as(w.viewer), first.ID, appads.Period{From: day(t, "2026-01-01"), To: day(t, "2026-12-01")}); fieldsOf(err) == nil {
		t.Errorf("long period: %v", err)
	}
	if _, err := w.svc.Get(w.as(w.viewer), first.ID, appads.Period{From: day(t, "2026-01-01")}); fieldsOf(err) == nil {
		t.Errorf("one date: %v", err)
	}
	_, err = w.svc.Get(w.as(w.viewer), shared.ID{0xaa}, appads.Period{})
	isErr(t, err, appads.ErrAdNotFound)
}

func mustPage(t *testing.T, limit int) shared.PageRequest {
	t.Helper()
	p, err := shared.NewPageRequest("", limit)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mustPage2(t *testing.T, cursor string) shared.PageRequest {
	t.Helper()
	p, err := shared.NewPageRequest(cursor, 5)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAdUseCases_Authorize(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	act := appads.ActionInput{ID: v.ID, Version: v.Version}
	for name, p := range map[string]shared.Principal{"staff": w.staff, "viewer": w.viewer} {
		ctx := w.as(p)
		calls := map[string]error{}
		_, calls["Create"] = w.svc.Create(ctx, w.newAd())
		_, calls["Submit"] = w.svc.Submit(ctx, act)
		calls["Discard"] = w.svc.Discard(ctx, act)
		_, calls["Pause"] = w.svc.Pause(ctx, act)
		_, calls["Resume"] = w.svc.Resume(ctx, act)
		_, calls["End"] = w.svc.End(ctx, act)
		_, calls["ChangeBudget"] = w.svc.ChangeBudget(ctx, appads.BudgetInput{ID: v.ID, Version: v.Version, Daily: brl(t, 900)})
		_, calls["MinimumBudget"] = w.svc.MinimumBudget(ctx, appads.BudgetQuery{})
		_, calls["Cities"] = w.svc.Cities(ctx, "cam")
		_, calls["Poll"] = w.svc.Poll(ctx)
		for call, err := range calls {
			if !errors.Is(err, shared.ErrForbidden) && !errors.Is(err, authz.ErrNotSystem) {
				t.Errorf("%s %s: %v", name, call, err)
			}
		}
		if _, err := w.svc.Get(ctx, v.ID, appads.Period{}); err != nil {
			t.Errorf("%s Get: %v", name, err)
		}
	}
	off := newWorldWith(t, func(d *appads.Deps) {
		d.Connector, d.Publisher, d.Reporter, d.Locator, d.Leads = nil, nil, nil, nil, nil
	})
	ctx := off.as(off.owner)
	_, err := off.svc.List(ctx, appads.ListFilter{}, mustPage(t, 5))
	isErr(t, err, appads.ErrMetaOff)
	_, err = off.svc.Get(ctx, v.ID, appads.Period{})
	isErr(t, err, appads.ErrMetaOff)
	_, err = off.svc.Create(ctx, off.newAd())
	isErr(t, err, appads.ErrMetaOff)
	_, err = off.svc.Poll(off.system())
	isErr(t, err, appads.ErrMetaOff)
}

// A replay while the key's first call is still sending is a conflict, not
// the draft: the store would otherwise see "Enviar para a Meta" mid-send.
func TestCreate_ReplayWhileSendingIsAConflict(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.connector.Fail("CreateCampaign", appads.ErrMetaUnavailable)
	in := w.newAd()
	_, err := w.svc.Create(w.as(w.admin), in)
	var kept *appads.DraftKeptError
	if !errors.As(err, &kept) {
		t.Fatal(err)
	}
	rec := w.record(kept.Ad)
	a, err := ads.Restore(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.BeginSubmit(w.clock.Now()); err != nil {
		t.Fatal(err)
	}
	taken := a.Record()
	taken.Version = rec.Version
	if err := updateRecord(w, taken); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Create(w.as(w.admin), in)
	isErr(t, err, appshared.ErrIdempotencyKeyInFlight)
}

// A draft whose failed send made the ad set changes its budget at Meta
// first, counted against Meta's limit, and the resumed send keeps it.
func TestChangeBudget_DraftWithItsAdSetAtMeta(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.connector.Fail("CreateCreative", appads.ErrMetaUnavailable)
	_, err := w.svc.Create(w.as(w.admin), w.newAd())
	var kept *appads.DraftKeptError
	if !errors.As(err, &kept) {
		t.Fatal(err)
	}
	w.connector.Fail("CreateCreative", nil)
	adSet := w.record(kept.Ad).Progress.Refs.AdSetID
	v, err := w.svc.ChangeBudget(w.as(w.admin), appads.BudgetInput{ID: kept.Ad, Version: w.record(kept.Ad).Version, Daily: brl(t, 4500)})
	if err != nil || w.connector.Budget(adSet) != 4500 || v.BudgetChangesLeft != 3 {
		t.Fatalf("change = %v, Meta's budget %d, left %d", err, w.connector.Budget(adSet), v.BudgetChangesLeft)
	}
	sent, err := w.svc.Submit(w.as(w.admin), appads.ActionInput{ID: kept.Ad, Version: v.Version})
	if err != nil || sent.DailyBudget != brl(t, 4500) || w.connector.Budget(adSet) != 4500 {
		t.Errorf("after the send: %v, %v", sent.DailyBudget, err)
	}
}

// Retomar switches the ad and its ad set on as well as the campaign: either
// may have been paused in Ads Manager.
func TestResume_SwitchesTheWholeChain(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	w.approve(v.ID)
	refs := w.record(v.ID).Progress.Refs
	if err := w.connector.SetStatus(w.as(w.owner), w.liveToken(), refs.AdSetID, appads.RunPaused); err != nil {
		t.Fatal(err)
	}
	paused, err := w.svc.Pause(w.as(w.owner), appads.ActionInput{ID: v.ID, Version: w.record(v.ID).Version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Resume(w.as(w.owner), appads.ActionInput{ID: v.ID, Version: paused.Version}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{refs.AdID, refs.AdSetID, refs.CampaignID} {
		if st, _ := w.connector.Status(id); st != appads.RunActive {
			t.Errorf("object %s is %s after Retomar", id, st)
		}
	}
}
