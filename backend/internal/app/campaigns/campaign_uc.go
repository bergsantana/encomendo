package campaigns

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Campaigns lists "Campanhas de WhatsApp" (ads:read), newest first, of the
// status when given ("" for every one; another value is a ValidationError
// on status). Counts only, never who.
func (s *Service) Campaigns(ctx context.Context, status string, page shared.PageRequest) (shared.Page[CampaignView], error) {
	if _, err := s.require(ctx, identity.PermAdsRead); err != nil {
		return shared.Page[CampaignView]{}, err
	}
	if status != "" {
		if _, err := campaigns.ParseCampaignStatus(status); err != nil {
			return shared.Page[CampaignView]{}, invalid("status", "Status de campanha desconhecido.")
		}
	}
	var out shared.Page[CampaignView]
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		got, err := s.d.Campaigns.List(ctx, campaigns.CampaignStatus(status), page)
		if err != nil {
			return err
		}
		views, err := s.campaignViews(ctx, got.Items, false)
		out = shared.Page[CampaignView]{Items: views, NextCursor: got.NextCursor}
		return err
	})
	if err != nil {
		return shared.Page[CampaignView]{}, fmt.Errorf("list the campaigns: %w", err)
	}
	return out, nil
}

// Campaign reads one campaign (ads:read): a draft with its count now, a
// started one with its results. ErrCampaignNotFound for none of the store.
func (s *Service) Campaign(ctx context.Context, id shared.ID) (CampaignView, error) {
	if _, err := s.require(ctx, identity.PermAdsRead); err != nil {
		return CampaignView{}, err
	}
	return s.readCampaign(ctx, id)
}

func (s *Service) readCampaign(ctx context.Context, id shared.ID) (CampaignView, error) {
	var out CampaignView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Campaigns.ByID(ctx, id)
		if err != nil {
			return err
		}
		views, err := s.campaignViews(ctx, []*campaigns.Campaign{c}, true)
		if err == nil {
			out = views[0]
		}
		return err
	})
	return out, err
}

// Preview counts an audience now (ads:manage), with the template picked,
// if any: only people with an open aceite, less the 7-day rest and, with
// {{1}}, those whose first name is unknown. Nothing is written.
func (s *Service) Preview(ctx context.Context, in PreviewInput) (PreviewView, error) {
	if _, err := s.require(ctx, identity.PermAdsManage); err != nil {
		return PreviewView{}, err
	}
	if err := in.Audience.Validate(); err != nil {
		return PreviewView{}, err
	}
	var out PreviewView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		usesName := false
		if !in.Template.IsZero() {
			t, err := s.d.Templates.ByID(ctx, in.Template)
			if err != nil {
				return templateField(err)
			}
			usesName = t.UsesName()
		}
		count, _, err := s.count(ctx, in.Audience, usesName)
		if err != nil {
			return err
		}
		out, err = s.preview(ctx, count)
		return err
	})
	return out, err
}

// templateField makes an unknown template a ValidationError on templateId.
func templateField(err error) error {
	if errors.Is(err, ErrTemplateNotFound) {
		return invalid("templateId", "Escolha um modelo.")
	}
	return err
}

// count reads the audience now and splits it.
func (s *Service) count(ctx context.Context, a campaigns.Audience, usesName bool) (campaigns.Count, []campaigns.Pick, error) {
	now := s.d.Clock.Now()
	people, err := s.d.Audience.People(ctx, a, now, now.Add(-campaigns.RestWindow))
	if err != nil {
		return campaigns.Count{}, nil, fmt.Errorf("read the audience: %w", err)
	}
	count, picks := campaigns.Select(people, usesName)
	return count, picks, nil
}

// preview prices count at the rate now, with the account's limit.
func (s *Service) preview(ctx context.Context, count campaigns.Count) (PreviewView, error) {
	limit := 0
	a, found, err := s.d.Accounts.Get(ctx)
	if err != nil {
		return PreviewView{}, err
	}
	if found {
		limit = a.Info().MessagingLimit
	}
	rate := s.d.Config.Rate
	return PreviewView{
		Count: count, CostPerMessage: rate, EstimatedCost: campaigns.EstimatedCost(count.Recipients(), rate),
		MessagingLimit: limit, SendingDays: campaigns.SendingDays(count.Recipients(), limit),
	}, nil
}

// CreateCampaign saves a draft (ads:manage). Any template of the store's
// current account may be picked; only an approved one can be sent.
func (s *Service) CreateCampaign(ctx context.Context, in CampaignInput) (CampaignView, error) {
	by, err := s.require(ctx, identity.PermAdsManage)
	if err != nil {
		return CampaignView{}, err
	}
	c, err := campaigns.NewCampaign(campaigns.CampaignSpec{
		TenantID: by.TenantID(), ID: s.d.IDs.NewID(), Name: in.Name, TemplateID: in.Template, Audience: in.Audience,
		CreatedBy: by.UserID(),
	}, s.d.Clock.Now())
	if err != nil {
		return CampaignView{}, err
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.pickable(ctx, in.Template); err != nil {
			return err
		}
		return s.d.Campaigns.Insert(ctx, c)
	})
	if err != nil {
		return CampaignView{}, err
	}
	return s.readCampaign(ctx, c.ID())
}

// pickable refuses a template that is not the store's, deleted, or of
// another WhatsApp account.
func (s *Service) pickable(ctx context.Context, id shared.ID) error {
	t, err := s.d.Templates.ByID(ctx, id)
	if err != nil {
		return templateField(err)
	}
	if !t.DeletedAt().IsZero() {
		return invalid("templateId", "Escolha um modelo.")
	}
	waba, err := s.wabaNow(ctx)
	if err != nil {
		return err
	}
	if t.OtherAccount(waba) {
		return invalid("templateId", MsgOtherAccount)
	}
	return nil
}

// UpdateCampaign changes a draft's name, template and audience (ads:manage)
// at its version: a started one is a *MoveRefusedError, another version
// shared.ErrVersionConflict.
func (s *Service) UpdateCampaign(ctx context.Context, in UpdateInput) (CampaignView, error) {
	if _, err := s.require(ctx, identity.PermAdsManage); err != nil {
		return CampaignView{}, err
	}
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.atVersion(ctx, in.ID, in.Version)
		if err != nil {
			return err
		}
		if c.Status() != campaigns.CampaignDraft {
			return &MoveRefusedError{Title: MsgAlreadySent}
		}
		if err := c.Update(in.Name, in.Template, in.Audience); err != nil {
			return err
		}
		if err := s.pickable(ctx, in.Template); err != nil {
			return err
		}
		return s.d.Campaigns.Update(ctx, c)
	})
	if err != nil {
		return CampaignView{}, err
	}
	return s.readCampaign(ctx, in.ID)
}

// atVersion reads the campaign and refuses another version.
func (s *Service) atVersion(ctx context.Context, id shared.ID, version int) (*campaigns.Campaign, error) {
	c, err := s.d.Campaigns.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.Version() != version {
		return nil, shared.ErrVersionConflict
	}
	return c, nil
}

// DeleteCampaign is "Excluir rascunho" (ads:manage): drafts only (a
// *MoveRefusedError otherwise); one already deleted is no error.
func (s *Service) DeleteCampaign(ctx context.Context, id shared.ID) error {
	if _, err := s.require(ctx, identity.PermAdsManage); err != nil {
		return err
	}
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Campaigns.ByID(ctx, id)
		if errors.Is(err, ErrCampaignNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if c.Status() != campaigns.CampaignDraft {
			return &MoveRefusedError{Title: MsgOnlyDrafts}
		}
		return s.d.Campaigns.DeleteDraft(ctx, id, c.Version())
	})
}

// CancelCampaign is "Cancelar envio" (ads:manage): a sending campaign at its
// version is cancelled by the member, and the people not sent yet are never
// sent; what Meta has stays sent.
func (s *Service) CancelCampaign(ctx context.Context, in CancelInput) (CampaignView, error) {
	by, err := s.require(ctx, identity.PermAdsManage)
	if err != nil {
		return CampaignView{}, err
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.atVersion(ctx, in.ID, in.Version)
		if err != nil {
			return err
		}
		if c.Status() != campaigns.CampaignSending {
			return &MoveRefusedError{Title: MsgOnlySending}
		}
		return s.cancel(ctx, c, campaigns.CancelStaff, by.UserID())
	})
	if err != nil {
		return CampaignView{}, err
	}
	return s.readCampaign(ctx, in.ID)
}
