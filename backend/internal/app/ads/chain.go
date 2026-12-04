package ads

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

// OptInText is the lead form's opt-in question, never pre-checked (ADR
// 0043, answer 5).
const OptInText = "Quero receber novidades da loja pelo WhatsApp"

// errNoStoreOrigin is a send by a service built without the store page's
// origin: a wiring bug, never the store's doing.
var errNoStoreOrigin = errors.New("ads: no store origin to link to")

// chainRun is one send of an ad to Meta: what is made so far, and what the
// creates need.
type chainRun struct {
	s     *Service
	l     linked
	ad    *ads.Ad
	facts sendFacts
	p     ads.Progress
	// note keeps the progress before the ad is switched on.
	note func(ads.Progress) error
}

// runChain makes at Meta what the ad's progress still lacks, in order: the
// photo, the lead form of a lead form ad, then the campaign, the ad set, the
// creative and the ad, all PAUSED and each with the key of its step, so a
// later send never makes one twice; then it switches the ad, the ad set and
// the campaign on, the campaign last, so nothing runs before all exist.
// Before switching, note keeps what was made, so an ad that may spend is
// never unknown to Encomendo. It returns what is made, also when a step
// fails, with Meta's error. It never runs inside a transaction.
func (s *Service) runChain(ctx context.Context, run sendRun, note func(ads.Progress) error) (ads.Progress, error) {
	if s.d.StoreTemplate == "" {
		return run.ad.Progress(), errNoStoreOrigin
	}
	r := &chainRun{s: s, l: run.l, ad: run.ad, facts: run.facts, p: run.ad.Progress(), note: note}
	for _, step := range []func(context.Context) error{r.image, r.leadForm, r.campaign, r.adSet, r.creative, r.metaAd, r.noted, r.switchOn} {
		if err := step(ctx); err != nil {
			return r.p, err
		}
	}
	return r.p, nil
}

// input is the CreateInput of step st.
func (r *chainRun) input(st Step) CreateInput {
	c := r.ad.Creative()
	f := Facts{
		PageID: r.l.conn.Choice().Page.ID, AdAccountID: r.l.conn.Choice().AdAccount.ID, ImageHash: r.p.ImageHash,
		Headline: c.Headline, WelcomeText: c.WelcomeMessage, LeadFormID: r.p.LeadFormID, Location: r.facts.store.Location,
	}
	if r.ad.Kind() == ads.KindTraffic {
		f.LinkURL = linkURL(r.s.d.StoreTemplate, r.facts.store.Slug, r.ad)
	}
	return CreateInput{Ad: r.ad, Facts: f, Parents: r.p.Refs, Key: NewKey(r.ad.ID(), st)}
}

func (r *chainRun) image(ctx context.Context) error {
	if r.p.ImageHash != "" {
		return nil
	}
	data, err := r.s.d.Photos.Read(ctx, r.facts.photoKey)
	if err != nil {
		return fmt.Errorf("read the ad's photo: %w", err)
	}
	hash, err := r.s.d.Publisher.UploadImage(ctx, r.l.access, r.l.conn.Choice().AdAccount.ID, Image{Name: r.ad.ID().String(), Data: data})
	if err != nil {
		return fmt.Errorf("upload the ad's photo: %w", err)
	}
	r.p.ImageHash = hash
	return nil
}

func (r *chainRun) leadForm(ctx context.Context) error {
	form := r.ad.Creative().LeadForm
	if r.ad.Kind() != ads.KindLeadForm || form == nil || r.p.LeadFormID != "" {
		return nil
	}
	origin := strings.TrimRight(strings.Replace(r.s.d.StoreTemplate, "{slug}", r.facts.store.Slug, 1), "/")
	id, err := r.s.d.Publisher.CreateLeadForm(ctx, r.l.access, r.l.conn.Choice().Page.ID, LeadForm{
		Name: r.ad.Name(), PrivacyURL: origin + "/privacidade", ThankYouURL: origin + "/",
		AsksEmail: form.AsksEmail, AsksOptIn: form.AsksOptIn, OptInText: OptInText,
	}, NewKey(r.ad.ID(), StepLeadForm))
	if err != nil {
		return fmt.Errorf("create the lead form: %w", err)
	}
	r.p.LeadFormID = id
	return nil
}

// create runs one create of the chain unless its id is already there.
func (r *chainRun) create(ctx context.Context, st Step, dst *string, call func(context.Context, Secret, CreateInput) (string, error)) error {
	if *dst != "" {
		return nil
	}
	id, err := call(ctx, r.l.access, r.input(st))
	if err != nil {
		return fmt.Errorf("create the %s: %w", st, err)
	}
	*dst = id
	return nil
}

func (r *chainRun) campaign(ctx context.Context) error {
	return r.create(ctx, StepCampaign, &r.p.Refs.CampaignID, r.s.d.Publisher.CreateCampaign)
}

func (r *chainRun) adSet(ctx context.Context) error {
	return r.create(ctx, StepAdSet, &r.p.Refs.AdSetID, r.s.d.Publisher.CreateAdSet)
}

func (r *chainRun) creative(ctx context.Context) error {
	return r.create(ctx, StepCreative, &r.p.Refs.CreativeID, r.s.d.Publisher.CreateCreative)
}

func (r *chainRun) metaAd(ctx context.Context) error {
	return r.create(ctx, StepAd, &r.p.Refs.AdID, r.s.d.Publisher.CreateAd)
}

// noted keeps the progress before anything is switched on.
func (r *chainRun) noted(context.Context) error {
	if err := r.note(r.p); err != nil {
		return fmt.Errorf("keep what Meta made: %w", err)
	}
	return nil
}

// switchOn switches the ad, the ad set and the campaign on. It runs on every
// send: a switch that answered already answers again.
func (r *chainRun) switchOn(ctx context.Context) error {
	for _, id := range []string{r.p.Refs.AdID, r.p.Refs.AdSetID, r.p.Refs.CampaignID} {
		if err := r.s.d.Publisher.SetStatus(ctx, r.l.access, id, RunActive); err != nil {
			return fmt.Errorf("switch the ad on: %w", err)
		}
	}
	return nil
}
