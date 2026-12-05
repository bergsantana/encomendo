package campaigns_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var errDB = errors.New("db down")

type brokenAudience struct{}

func (brokenAudience) People(context.Context, campaigns.Audience, time.Time, time.Time) ([]campaigns.Person, error) {
	return nil, errDB
}

type brokenConsents struct{ *fake.Consents }

func (brokenConsents) Open(context.Context, []string) (*campaigns.Consent, bool, error) {
	return nil, false, errDB
}
func (brokenConsents) History(context.Context, []string, int) ([]appcampaigns.ConsentLine, error) {
	return nil, errDB
}

type brokenNames struct{}

func (brokenNames) Members(context.Context, []shared.UserID) (map[shared.UserID]string, error) {
	return nil, errDB
}

type brokenAsking struct{}

func (brokenAsking) StoreAsks(context.Context) (bool, error) { return false, errDB }

type brokenTemplates struct{ *fake.Templates }

func (brokenTemplates) List(context.Context) ([]*campaigns.Template, error) { return nil, errDB }
func (brokenTemplates) Names(context.Context, []shared.ID) (map[shared.ID]*campaigns.Template, error) {
	return nil, errDB
}

type brokenRecipients struct{ *fake.Recipients }

func (brokenRecipients) Tallies(context.Context, []shared.ID) (map[shared.ID]appcampaigns.Tally, error) {
	return nil, errDB
}
func (brokenRecipients) EraseEnded(context.Context, time.Time, time.Time) (int64, error) {
	return 0, errDB
}
func (brokenRecipients) FailStale(context.Context, time.Time, time.Time) (int64, error) {
	return 0, errDB
}

func TestBrokenPorts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	tpl := w.template("Chegou.", true)
	w.customer(phoneMaria, "Maria")
	w.subscribe(phoneMaria)
	draft, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "N", Template: tpl.ID, Audience: everyone})
	if err != nil {
		t.Fatal(err)
	}
	d := w.deps(w.wa)
	d.Audience, d.Names, d.Asking = brokenAudience{}, brokenNames{}, brokenAsking{}
	d.Consents = brokenConsents{w.consents}
	d.Templates = brokenTemplates{w.templates}
	d.Recipients = brokenRecipients{w.recipients}
	svc, err := appcampaigns.NewService(d)
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]func() error{
		"Preview": func() error {
			_, err := svc.Preview(w.admin(), appcampaigns.PreviewInput{Audience: everyone})
			return err
		},
		"Send": func() error {
			_, err := svc.SendCampaign(w.admin(), appcampaigns.SendInput{ID: draft.ID, Key: key("b"), Version: draft.Version, Expected: 1})
			return err
		},
		"Templates":    func() error { _, err := svc.Templates(w.viewer()); return err },
		"Campaigns":    func() error { _, err := svc.Campaigns(w.viewer(), "", firstPage()); return err },
		"Campaign":     func() error { _, err := svc.Campaign(w.viewer(), draft.ID); return err },
		"CustomerNews": func() error { _, err := svc.CustomerNews(w.viewer(), custA); return err },
		"SetNews":      func() error { _, err := svc.SetCustomerNews(w.staff(), custA, true); return err },
		"AsksNow":      func() error { _, err := svc.AsksNow(w.page(storeA)); return err },
		"Asks":         func() error { _, err := svc.Asks(w.page(storeA)); return err },
		"Erase":        func() error { _, err := svc.EraseRecipients(w.system(storeA)); return err },
		"SendDue":      func() error { _, err := svc.SendDue(w.system(storeA)); return err },
		"CloseErased": func() error {
			return w.tx.WithinTx(w.system(storeA), func(ctx context.Context) error {
				return svc.CloseErased(ctx, phoneMaria, shared.UserID{}, start)
			})
		},
		"OpenFromOrder": func() error {
			return w.tx.WithinTx(w.page(storeA), func(ctx context.Context) error {
				return svc.OpenFromOrder(ctx, appcampaigns.OrderConsent{Order: shared.OrderID{1}, Number: 1, Phone: phoneMaria, At: start})
			})
		},
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, errDB) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
