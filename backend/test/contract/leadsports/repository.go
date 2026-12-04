package leadsports

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Store is one store of the suite, with a staff user.
type Store struct {
	Tenant shared.TenantID
	User   shared.UserID
}

func (s Store) staff() appshared.Scope  { return appshared.Scope{TenantID: s.Tenant, UserID: s.User} }
func (s Store) system() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, System: true} }

// RepositoryHarness is a leads repository with what the suite needs around
// it.
type RepositoryHarness struct {
	Leads appleads.Repository
	Tx    appshared.TxManager
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// NewID returns a new id, later than every one before.
	NewID func() shared.ID
	// Ad returns an ad of the store, for a form's source.
	Ad func(t *testing.T, s Store) shared.ID
	// Now is the time the suite stamps leads with, at microseconds.
	Now func() time.Time
}

type repositoryCase struct {
	name string
	run  func(*testing.T, RepositoryHarness)
}

// RepositoryCases are the contract of appleads.Repository.
var RepositoryCases = []repositoryCase{
	{"a lead round-trips with its history, newest first", repoRoundTrip},
	{"Update raises the version and refuses a stale one", repoVersion},
	{"one lead per WhatsApp among those not erased, per store", repoPhone},
	{"a form is stored once per store", repoLeadgen},
	{"the erasure clears the person's data and the entries' answers and notes", repoErasure},
	{"a note takes no version and raises the activity", repoAppend},
	{"the list orders, filters and pages", repoList},
	{"Hoje's count and the erasure's list", repoCounts},
	{"another store, the store page and no transaction see nothing", repoIsolation},
	{"a failed transaction keeps nothing", repoRollback},
}

// RunRepository runs every case; fresh makes a new harness for each.
func RunRepository(t *testing.T, fresh func(t *testing.T) RepositoryHarness) {
	t.Helper()
	for _, c := range RepositoryCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

func (h RepositoryHarness) in(scope appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), fn)
}

func (h RepositoryHarness) must(t *testing.T, scope appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.in(scope, fn); err != nil {
		t.Fatal(err)
	}
}

// number is a number of at most mod values taken from a new id's random
// tail, so it never repeats in practice.
func (h RepositoryHarness) number(mod uint64) uint64 {
	id := h.NewID()
	return binary.BigEndian.Uint64(id[8:]) % mod
}

// phone is a new WhatsApp number.
func (h RepositoryHarness) phone() string { return fmt.Sprintf("5592%09d", h.number(1e9)) }

// leadgen is a new Meta leadgen id.
func (h RepositoryHarness) leadgen() string { return fmt.Sprint(h.number(1e15) + 1) }

// formLead stores a lead from a form of ad in s and returns it.
func (h RepositoryHarness) formLead(t *testing.T, s Store, number, name string, ad shared.ID) *leads.Lead {
	t.Helper()
	yes := true
	l, err := leads.FromForm(s.Tenant, h.NewID(), leads.Form{
		LeadgenID: h.leadgen(), FormID: "55", MetaAdID: "66", AdID: ad, At: h.Now().Add(-time.Minute), Name: name,
		Phone: number, Email: "a@x.com", Answers: []leads.Answer{{Key: "full_name", Value: name}}, OptIn: &yes,
	}, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.system(), func(ctx context.Context) error { return h.Leads.Insert(ctx, l) })
	return h.read(t, s, l.ID())
}

func (h RepositoryHarness) read(t *testing.T, s Store, id shared.ID) *leads.Lead {
	t.Helper()
	var l *leads.Lead
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		l, err = h.Leads.ByID(ctx, id)
		return err
	})
	return l
}

func (h RepositoryHarness) entries(t *testing.T, s Store, id shared.ID) []leads.Entry {
	t.Helper()
	var out []leads.Entry
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		out, err = h.Leads.Entries(ctx, id, 100)
		return err
	})
	return out
}

func repoRoundTrip(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	ad := h.Ad(t, s)
	number := h.phone()
	l := h.formLead(t, s, number, "Maria Souza", ad)
	if l.Version() != 1 || l.Name() != "Maria Souza" || l.Phone() != number || l.Email() != "a@x.com" || l.SourceAd() != ad ||
		l.Source() != leads.SourceMetaForm || l.Status() != leads.StatusNew {
		t.Fatalf("read back %+v", l.Record())
	}
	if err := l.AddNote("Ligou", s.User, h.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Leads.Update(ctx, l) })
	got := h.entries(t, s, l.ID())
	if len(got) != 2 || got[0].Kind != leads.EntryNote || got[0].Actor != s.User || got[0].Text != "Ligou" {
		t.Fatalf("entries = %+v", got)
	}
	form := got[1]
	if form.Kind != leads.EntryForm || form.AdID != ad || form.OptIn == nil || !*form.OptIn ||
		!slices.Equal(form.Answers, []leads.Answer{{Key: "full_name", Value: "Maria Souza"}}) || form.FormID != "55" {
		t.Errorf("form entry = %+v", form)
	}
	var found *leads.Lead
	h.must(t, s.staff(), func(ctx context.Context) error {
		var ok bool
		var err error
		found, ok, err = h.Leads.ByPhone(ctx, number)
		if err == nil && !ok {
			err = errors.New("not found by phone")
		}
		return err
	})
	if found.ID() != l.ID() {
		t.Errorf("ByPhone found %s", found.ID())
	}
	err := h.in(s.staff(), func(ctx context.Context) error { _, err := h.Leads.ByID(ctx, h.NewID()); return err })
	if !errors.Is(err, appleads.ErrLeadNotFound) || !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("an unknown id: %v", err)
	}
}

func repoVersion(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	l := h.formLead(t, s, h.phone(), "Ana", shared.ID{})
	stale := h.read(t, s, l.ID())
	if _, err := l.Move(leads.StatusTalking, s.User, h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Leads.Update(ctx, l) })
	if got := h.read(t, s, l.ID()); got.Version() != 2 || got.Status() != leads.StatusTalking {
		t.Errorf("after the move: version %d status %s", got.Version(), got.Status())
	}
	if _, err := stale.Move(leads.StatusLost, s.User, h.Now()); err != nil {
		t.Fatal(err)
	}
	err := h.in(s.staff(), func(ctx context.Context) error { return h.Leads.Update(ctx, stale) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale save: %v", err)
	}
}

func repoPhone(t *testing.T, h RepositoryHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	number := h.phone()
	first := h.formLead(t, s, number, "Ana", shared.ID{})
	second, err := leads.NewByStaff(s.Tenant, h.NewID(), s.User, leads.StaffSpec{Name: "Bia", Phone: number}, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.in(s.staff(), func(ctx context.Context) error { return h.Leads.Insert(ctx, second) }); !errors.Is(err, appleads.ErrPhoneTaken) {
		t.Errorf("a second lead with the WhatsApp: %v", err)
	}
	h.formLead(t, other, number, "Ana", shared.ID{})
	first.Anonymize(shared.UserID{}, h.Now())
	h.must(t, s.system(), func(ctx context.Context) error { return h.Leads.Update(ctx, first) })
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Leads.Insert(ctx, second) })
}

func repoLeadgen(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	l := h.formLead(t, s, h.phone(), "Ana", shared.ID{})
	id := h.entries(t, s, l.ID())[0].LeadgenID
	h.must(t, s.staff(), func(ctx context.Context) error {
		has, err := h.Leads.HasLeadgen(ctx, id)
		if err == nil && !has {
			err = errors.New("HasLeadgen says no")
		}
		return err
	})
	again, err := leads.FromForm(s.Tenant, h.NewID(), leads.Form{LeadgenID: id, Name: "Ana", Phone: h.phone()}, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.in(s.system(), func(ctx context.Context) error { return h.Leads.Insert(ctx, again) }); !errors.Is(err, appleads.ErrLeadgenTaken) {
		t.Errorf("the same form again: %v", err)
	}
}

func repoErasure(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	l := h.formLead(t, s, h.phone(), "Ana", shared.ID{})
	if err := l.AddNote("Quer um banco", s.User, h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Leads.AppendEntries(ctx, l) })
	l = h.read(t, s, l.ID())
	l.Anonymize(s.User, h.Now())
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Leads.Update(ctx, l) })
	got := h.read(t, s, l.ID())
	if !got.Anonymized() || got.Name() != "" || got.Phone() != "" || got.Email() != "" || got.Status() != leads.StatusNew {
		t.Errorf("erased lead = %+v", got.Record())
	}
	for _, e := range h.entries(t, s, l.ID()) {
		if e.Answers != nil || e.OptIn != nil || e.Text != "" {
			t.Errorf("entry %s kept data: %+v", e.Kind, e)
		}
	}
}

func repoAppend(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	l := h.formLead(t, s, h.phone(), "Ana", shared.ID{})
	later := h.Now().Add(time.Hour)
	if err := l.AddNote("Ligou", s.User, later); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Leads.AppendEntries(ctx, l) })
	got := h.read(t, s, l.ID())
	if got.Version() != 1 || !got.LastActivity().Equal(later) || len(h.entries(t, s, l.ID())) != 2 {
		t.Errorf("after a note: version %d activity %v", got.Version(), got.LastActivity())
	}
}

func (h RepositoryHarness) list(t *testing.T, s Store, f appleads.ListFilter, cursor string, limit int) shared.Page[*leads.Lead] {
	t.Helper()
	page, err := shared.NewPageRequest(cursor, limit)
	if err != nil {
		t.Fatal(err)
	}
	var out shared.Page[*leads.Lead]
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		out, err = h.Leads.List(ctx, f, page)
		return err
	})
	return out
}

func names(p shared.Page[*leads.Lead]) []string {
	var out []string
	for _, l := range p.Items {
		out = append(out, l.Name())
	}
	return out
}

func repoList(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	ad := h.Ad(t, s)
	maria := h.formLead(t, s, "5592991110000", "Maria Souza", ad)
	h.formLead(t, s, h.phone(), "José Álvares", shared.ID{})
	gone := h.formLead(t, s, h.phone(), "Zeca", shared.ID{})
	gone.Anonymize(shared.UserID{}, h.Now())
	h.must(t, s.system(), func(ctx context.Context) error { return h.Leads.Update(ctx, gone) })
	if _, err := maria.Move(leads.StatusLost, s.User, h.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Leads.Update(ctx, maria) })
	if got := names(h.list(t, s, appleads.ListFilter{}, "", 0)); !slices.Equal(got, []string{"Maria Souza", "José Álvares"}) {
		t.Errorf("list = %v, want the latest activity first and no erased lead", got)
	}
	for name, c := range map[string]struct {
		f    appleads.ListFilter
		want []string
	}{
		"status":           {appleads.ListFilter{Status: leads.StatusLost}, []string{"Maria Souza"}},
		"a word's start":   {appleads.ListFilter{Name: "sou"}, []string{"Maria Souza"}},
		"without accents":  {appleads.ListFilter{Name: "alva"}, []string{"José Álvares"}},
		"not a word's mid": {appleads.ListFilter{Name: "ouza"}, nil},
		"digits":           {appleads.ListFilter{Name: "1110", Digits: "1110"}, []string{"Maria Souza"}},
		"an ad":            {appleads.ListFilter{Ad: ad}, []string{"Maria Souza"}},
	} {
		if got := names(h.list(t, s, c.f, "", 0)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	first := h.list(t, s, appleads.ListFilter{}, "", 1)
	if len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatalf("first page = %v, next %q", names(first), first.NextCursor)
	}
	if rest := h.list(t, s, appleads.ListFilter{}, first.NextCursor, 1); !slices.Equal(names(rest), []string{"José Álvares"}) || rest.NextCursor != "" {
		t.Errorf("second page = %v, next %q", names(rest), rest.NextCursor)
	}
}

func repoCounts(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	old := h.formLead(t, s, h.phone(), "Velho", shared.ID{})
	conv := h.formLead(t, s, h.phone(), "Comprou", shared.ID{})
	if _, err := conv.Move(leads.StatusConverted, s.User, h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Leads.Update(ctx, conv) })
	h.must(t, s.system(), func(ctx context.Context) error {
		n, err := h.Leads.CountNew(ctx)
		if err == nil && n != 1 {
			t.Errorf("CountNew = %d, want 1", n)
		}
		due, err := h.Leads.DueForErasure(ctx, h.Now().Add(time.Hour), 10)
		if err == nil && (len(due) != 1 || due[0].ID() != old.ID()) {
			t.Errorf("due = %d leads, want the one not converted", len(due))
		}
		none, err2 := h.Leads.DueForErasure(ctx, h.Now().Add(-time.Hour), 10)
		if err2 == nil && len(none) != 0 {
			t.Errorf("due before its activity: %d", len(none))
		}
		return errors.Join(err, err2)
	})
}

func repoIsolation(t *testing.T, h RepositoryHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	l := h.formLead(t, s, h.phone(), "Ana", shared.ID{})
	err := h.in(other.staff(), func(ctx context.Context) error { _, err := h.Leads.ByID(ctx, l.ID()); return err })
	if !errors.Is(err, appleads.ErrLeadNotFound) {
		t.Errorf("another store reads the lead: %v", err)
	}
	if got := h.list(t, other, appleads.ListFilter{}, "", 0); len(got.Items) != 0 {
		t.Errorf("another store lists %d leads", len(got.Items))
	}
	page := appshared.Scope{TenantID: s.Tenant, Store: true}
	if err := h.in(page, func(ctx context.Context) error { _, err := h.Leads.ByID(ctx, l.ID()); return err }); err == nil {
		t.Error("the store page read a lead")
	}
	if _, err := h.Leads.ByID(appshared.WithScope(context.Background(), s.staff()), l.ID()); err == nil {
		t.Error("a read outside a transaction worked")
	}
}

func repoRollback(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	l, err := leads.NewByStaff(s.Tenant, h.NewID(), s.User, leads.StaffSpec{Name: "Ana", Phone: h.phone()}, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if err := h.in(s.staff(), func(ctx context.Context) error {
		if err := h.Leads.Insert(ctx, l); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	err = h.in(s.staff(), func(ctx context.Context) error { _, err := h.Leads.ByID(ctx, l.ID()); return err })
	if !errors.Is(err, appleads.ErrLeadNotFound) {
		t.Errorf("a rolled back lead: %v", err)
	}
}
