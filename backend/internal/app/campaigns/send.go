package campaigns

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SendCampaign is "Enviar campanha" (ads:manage), under an Idempotency-Key.
// In one transaction it counts the audience again as Preview does, and when
// the count still is in.Expected it keeps one recipient per number, the
// price per message now, and moves the draft to sending; the worker sends.
// Refusals: ErrIdempotencyKeyRequired; a *MoveRefusedError for a started
// campaign; shared.ErrVersionConflict; ErrNotConnected or an
// *AccountRefusal; a *campaigns.TemplateRefusal; ErrCampaignSending; a
// ValidationError on audience for nobody; an *AudienceChangedError. A replay
// answers the campaign as it is now.
func (s *Service) SendCampaign(ctx context.Context, in SendInput) (CampaignView, error) {
	by, err := s.require(ctx, identity.PermAdsManage)
	if err != nil {
		return CampaignView{}, err
	}
	if in.Key.IsZero() {
		return CampaignView{}, ErrIdempotencyKeyRequired
	}
	replayed := false
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		resource, ok, err := s.d.Idempotency.Recall(ctx, in.Key)
		if err != nil || ok {
			replayed = ok && resource == in.ID.String()
			if ok && !replayed {
				return fmt.Errorf("the key started another campaign: %w", shared.ErrConflict)
			}
			return err
		}
		if err := s.start(ctx, by, in); err != nil {
			return err
		}
		return s.d.Idempotency.Remember(ctx, in.Key, in.ID.String(), idempotencyTTL)
	})
	if err != nil {
		return CampaignView{}, err
	}
	return s.readCampaign(ctx, in.ID)
}

// start runs the send's checks and starts the campaign, in the caller's
// transaction.
func (s *Service) start(ctx context.Context, by shared.Principal, in SendInput) error {
	c, err := s.atVersion(ctx, in.ID, in.Version)
	if err != nil {
		return err
	}
	if c.Status() != campaigns.CampaignDraft {
		return &MoveRefusedError{Title: MsgAlreadySent}
	}
	a, found, err := s.d.Accounts.Get(ctx)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotConnected
	}
	if err := a.Ready(); err != nil {
		return err
	}
	t, err := s.d.Templates.ByID(ctx, c.TemplateID())
	if err != nil {
		return err
	}
	if err := t.Sendable(a.WABAID()); err != nil {
		return err
	}
	if _, sending, err := s.d.Campaigns.Sending(ctx); err != nil || sending {
		return errors.Join(err, ifTrue(sending, ErrCampaignSending))
	}
	return s.fix(ctx, by, c, t.UsesName(), in.Expected)
}

func ifTrue(ok bool, err error) error {
	if ok {
		return err
	}
	return nil
}

// fix recounts the audience, compares it with what was confirmed, and
// starts the campaign with its recipients and the price now.
func (s *Service) fix(ctx context.Context, by shared.Principal, c *campaigns.Campaign, usesName bool, expected int) error {
	count, picks, err := s.count(ctx, c.Audience(), usesName)
	if err != nil {
		return err
	}
	if count.Recipients() == 0 {
		return invalid("audience", MsgNobody)
	}
	if count.Recipients() != expected {
		p, err := s.preview(ctx, count)
		if err != nil {
			return err
		}
		return &AudienceChangedError{Preview: p}
	}
	if err := c.Start(campaigns.StartSpec{Count: count, Rate: s.d.Config.Rate, By: by.UserID()}, s.d.Clock.Now()); err != nil {
		return err
	}
	if err := s.d.Campaigns.Update(ctx, c); err != nil {
		return err
	}
	return s.d.Recipients.Add(ctx, c.ID(), picks)
}

// campaignViews builds the views of list, with the templates, the authors'
// names, a draft's count now when withPreview, and a started one's results.
func (s *Service) campaignViews(ctx context.Context, list []*campaigns.Campaign, withPreview bool) ([]CampaignView, error) {
	ids, templates, people := make([]shared.ID, 0, len(list)), make([]shared.ID, 0, len(list)), []shared.UserID{}
	for _, c := range list {
		ids, templates = append(ids, c.ID()), append(templates, c.TemplateID())
		people = append(people, c.CreatedBy(), c.StartedBy(), c.CancelledBy())
	}
	tpls, err := s.d.Templates.Names(ctx, templates)
	if err != nil {
		return nil, err
	}
	tallies, err := s.d.Recipients.Tallies(ctx, ids)
	if err != nil {
		return nil, err
	}
	names, err := s.memberNames(ctx, people)
	if err != nil {
		return nil, err
	}
	out := make([]CampaignView, 0, len(list))
	for _, c := range list {
		v := campaignView(c, tpls[c.TemplateID()], names)
		if err := s.addCounts(ctx, &v, c, tpls[c.TemplateID()], tallies[c.ID()], withPreview); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func campaignView(c *campaigns.Campaign, t *campaigns.Template, names map[shared.UserID]string) CampaignView {
	v := CampaignView{
		ID: c.ID(), Name: c.Name(), Status: c.Status(), Audience: c.Audience(), Issue: c.Issue(),
		NextSendAt: c.NextSendAt(), WaitReason: c.WaitReason(), CancelReason: c.CancelReason(),
		CreatedBy: actorOf(c.CreatedBy(), names), StartedBy: actorOf(c.StartedBy(), names),
		CancelledBy: actorOf(c.CancelledBy(), names), StartedAt: c.StartedAt(), FinishedAt: c.FinishedAt(),
		CreatedAt: c.CreatedAt(), Version: c.Version(),
	}
	if t != nil {
		v.Template = TemplateRef{ID: t.ID(), Name: t.Name(), Status: t.Status(), Preview: t.Preview(campaigns.SampleName)}
	} else {
		v.Template = TemplateRef{ID: c.TemplateID(), Status: campaigns.TemplatePending}
	}
	return v
}

// addCounts fills a draft's preview (when asked) or a started one's
// results.
func (s *Service) addCounts(ctx context.Context, v *CampaignView, c *campaigns.Campaign, t *campaigns.Template, tally Tally, withPreview bool) error {
	if c.Status() != campaigns.CampaignDraft {
		r := resultsOf(c, tally)
		v.Results = &r
		if c.Status() == campaigns.CampaignSending {
			v.SentSoFar = tally.Sent + tally.Delivered + tally.Read + tally.Failed
		}
		return nil
	}
	if !withPreview {
		return nil
	}
	count, _, err := s.count(ctx, c.Audience(), t != nil && t.UsesName())
	if err != nil {
		return err
	}
	p, err := s.preview(ctx, count)
	v.Preview = &p
	return err
}

func resultsOf(c *campaigns.Campaign, t Tally) ResultsView {
	delivered := t.Delivered + t.Read
	return ResultsView{
		Count: c.Count(), Waiting: t.Queued + t.Claimed, Sent: t.Sent + delivered, Delivered: delivered, Read: t.Read,
		Failed: t.Failed, NotSent: t.NotSent, Stops: t.Stops, CostPerMessage: c.Rate(),
		EstimatedCost: campaigns.EstimatedCost(delivered, c.Rate()),
		Failures: Failures{
			NotOnWhatsApp: t.Failures[campaigns.FailureNotOnWhatsApp], StoppedOffers: t.Failures[campaigns.FailureStoppedOffers],
			MetaLimit: t.Failures[campaigns.FailureMetaLimit], Other: t.Failures[campaigns.FailureOther],
		},
		UpdatedAt: t.UpdatedAt,
	}
}
