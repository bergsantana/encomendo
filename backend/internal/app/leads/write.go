package leads

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Create is "Novo interessado" (order:write): a lead from "Cadastrado pela
// equipe", status new. It sends no e-mail. It returns a ValidationError
// ("name", "phone", "email", "note") and a *PhoneTakenError naming the
// Interessado that has the WhatsApp; a customer with it does not stop it.
func (s *Service) Create(ctx context.Context, in NewInput) (View, error) {
	by, err := s.require(ctx, identity.PermOrderWrite)
	if err != nil {
		return View{}, err
	}
	l, err := leads.NewByStaff(by.TenantID(), s.d.IDs.NewID(), by.UserID(), leads.StaffSpec(in), s.d.Clock.Now())
	if err != nil {
		return View{}, err
	}
	var out View
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.phoneFree(ctx, l.Phone()); err != nil {
			return err
		}
		// Its own savepoint: a refused insert leaves the transaction usable
		// for the read that names the winner.
		err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.d.Leads.Insert(ctx, l) })
		if errors.Is(err, ErrPhoneTaken) {
			// Another one won the race between the check and the insert.
			return s.phoneFree(ctx, l.Phone())
		}
		if err != nil {
			return fmt.Errorf("save the lead: %w", err)
		}
		out, err = s.reread(ctx, l.ID())
		return err
	})
	return out, err
}

// phoneFree returns a *PhoneTakenError when a lead not erased has phone.
func (s *Service) phoneFree(ctx context.Context, phone string) error {
	other, found, err := s.d.Leads.ByPhone(ctx, phone)
	if err != nil {
		return fmt.Errorf("find the lead with the WhatsApp: %w", err)
	}
	if found {
		return &PhoneTakenError{Lead: Ref{ID: other.ID(), Name: other.Name()}}
	}
	return nil
}

// reread reads the lead back after a save and builds its page.
func (s *Service) reread(ctx context.Context, id shared.ID) (View, error) {
	l, err := s.d.Leads.ByID(ctx, id)
	if err != nil {
		return View{}, err
	}
	return s.viewOf(ctx, l)
}

// change runs one staff change of the lead at version with perm: it reads
// the lead, lets do change it, saves it and answers its page. do reports
// whether anything changed; nothing changed saves nothing.
func (s *Service) change(ctx context.Context, perm identity.Permission, in VersionInput, do func(*leads.Lead, shared.Principal) (bool, error)) (View, error) {
	return s.changeThen(ctx, perm, in, do, nil)
}

// leadChange is one staff change of a lead: do changes it and reports
// whether anything changed; after, when set, runs in the same transaction
// once the changed lead is saved.
type leadChange struct {
	do    func(*leads.Lead, shared.Principal) (bool, error)
	after func(context.Context, shared.Principal) error
}

// changeThen is change with after, run in the same transaction once the
// lead is saved, when it changed.
func (s *Service) changeThen(ctx context.Context, perm identity.Permission, in VersionInput, do func(*leads.Lead, shared.Principal) (bool, error), after func(context.Context, shared.Principal) error) (View, error) {
	by, err := s.require(ctx, perm)
	if err != nil {
		return View{}, err
	}
	return s.changeAs(ctx, by, in, leadChange{do: do, after: after})
}

// changeAs runs ch for by, already authorized, on the lead at in's
// version, and answers its page.
func (s *Service) changeAs(ctx context.Context, by shared.Principal, in VersionInput, ch leadChange) (View, error) {
	var out View
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		l, err := s.leadAt(ctx, in.ID, in.Version)
		if err != nil {
			return err
		}
		changed, err := ch.do(l, by)
		if err != nil {
			return err
		}
		if changed {
			if err := s.d.Leads.Update(ctx, l); err != nil {
				return fmt.Errorf("save the lead: %w", err)
			}
			if ch.after != nil {
				if err := ch.after(ctx, by); err != nil {
					return err
				}
			}
		}
		out, err = s.reread(ctx, in.ID)
		return err
	})
	return out, err
}

// Correct is "Corrigir dados" (order:write): the name and the e-mail. It
// returns a ValidationError, shared.ErrVersionConflict, leads.ErrAnonymized
// and ErrLeadNotFound.
func (s *Service) Correct(ctx context.Context, in CorrectInput) (View, error) {
	return s.change(ctx, identity.PermOrderWrite, VersionInput{ID: in.ID, Version: in.Version},
		func(l *leads.Lead, by shared.Principal) (bool, error) {
			return true, l.Correct(in.Name, in.Email, by.UserID(), s.d.Clock.Now())
		})
}

// Move is "Mudar status" (order:write). Moving to the status the lead has
// changes nothing. It returns a ValidationError on "status", a
// *leads.TransitionError, shared.ErrVersionConflict, leads.ErrAnonymized and
// ErrLeadNotFound.
func (s *Service) Move(ctx context.Context, in MoveInput) (View, error) {
	return s.change(ctx, identity.PermOrderWrite, VersionInput{ID: in.ID, Version: in.Version},
		func(l *leads.Lead, by shared.Principal) (bool, error) {
			return l.Move(in.Status, by.UserID(), s.d.Clock.Now())
		})
}

// Anonymize is "Apagar dados" (order:manage), at the person's request: it
// does at once what the daily job does, for any status. An erased lead
// answers as it is. It returns shared.ErrVersionConflict and
// ErrLeadNotFound.
//
// The open aceite de novidades of the erased number closes as erased, by
// the member, in the same transaction: the approved notice promises the
// contact is gone (ADR 0043, phase 5).
//
// It works whatever the plan: a person's right to have their data erased
// (LGPD) does not depend on what the store pays (ADR 0049 section 9).
func (s *Service) Anonymize(ctx context.Context, in VersionInput) (View, error) {
	by, err := authz.Require(ctx, identity.PermOrderManage)
	if err != nil {
		return View{}, err
	}
	var phone string
	return s.changeAs(ctx, by, in, leadChange{do: func(l *leads.Lead, by shared.Principal) (bool, error) {
		phone = l.Phone()
		return l.Anonymize(by.UserID(), s.d.Clock.Now()), nil
	}, after: func(ctx context.Context, by shared.Principal) error {
		return s.closeNews(ctx, phone, by.UserID())
	}})
}

// closeNews closes the open aceite of an erased lead's number, when the
// campaigns context is wired.
func (s *Service) closeNews(ctx context.Context, phone string, by shared.UserID) error {
	if s.d.News == nil || phone == "" {
		return nil
	}
	if err := s.d.News.CloseErased(ctx, phone, by, s.d.Clock.Now()); err != nil {
		return fmt.Errorf("close the aceite de novidades: %w", err)
	}
	return nil
}

// AddNote is "Adicionar observação" (order:write). It takes no version: two
// notes at once are both kept. It returns a ValidationError on "text",
// leads.ErrAnonymized and ErrLeadNotFound.
func (s *Service) AddNote(ctx context.Context, in NoteInput) (View, error) {
	by, err := s.require(ctx, identity.PermOrderWrite)
	if err != nil {
		return View{}, err
	}
	var out View
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		l, err := s.d.Leads.ByID(ctx, in.ID)
		if err != nil {
			return err
		}
		if err := l.AddNote(in.Text, by.UserID(), s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Leads.AppendEntries(ctx, l); err != nil {
			return fmt.Errorf("save the note: %w", err)
		}
		out, err = s.reread(ctx, in.ID)
		return err
	})
	return out, err
}

// ConvertForOrder is "Criar pedido"'s move, called by app/order inside the
// order's own transaction with the caller's order:write: the lead becomes
// "Virou pedido" with the order; one already converted keeps its first
// order. It returns a ValidationError on "leadId" for a lead the store does
// not have ("Este interessado não foi encontrado.") or one erased ("Os dados
// deste interessado foram apagados."). It returns the lead's source ad when
// this order is the one the lead became, so the order counts in the ad's
// "Pedidos" (ADR 0043, phase 4), and the zero id otherwise.
func (s *Service) ConvertForOrder(ctx context.Context, in ConvertInput) (shared.ID, error) {
	by, err := s.require(ctx, identity.PermOrderWrite)
	if err != nil {
		return shared.ID{}, err
	}
	var ad shared.ID
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		l, err := s.d.Leads.ByID(ctx, in.Lead)
		if errors.Is(err, ErrLeadNotFound) {
			return invalid("leadId", MsgLeadNotFound)
		}
		if err != nil {
			return err
		}
		changed, err := l.Convert(in.Order, in.Number, by.UserID(), s.d.Clock.Now())
		if errors.Is(err, leads.ErrAnonymized) {
			return invalid("leadId", MsgLeadErased)
		}
		if err != nil || !changed {
			return err
		}
		ad = l.SourceAd()
		return s.d.Leads.Update(ctx, l)
	})
	if err != nil {
		return shared.ID{}, err
	}
	return ad, nil
}
