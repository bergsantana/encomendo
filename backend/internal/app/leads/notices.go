package leads

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// NoticeDeps are the StaffNotices' ports and settings; every one is
// required.
type NoticeDeps struct {
	Leads    Repository
	Refs     Refs
	Audience StaffRecipients
	Mail     StaffMailer
	Tx       appshared.TxManager
	// AdminOrigin is where the admin app lives, with no path.
	AdminOrigin string
}

// StaffNotices e-mails the members who turned "Avisar quando chegar um novo
// interessado" on. Only the worker's system principal calls it, from the
// outbox (leads.arrived).
type StaffNotices struct {
	d      NoticeDeps
	origin string
}

// NewStaffNotices returns the notices over d, or an error naming the first
// missing port or a bad admin origin (https, or http on localhost only).
func NewStaffNotices(d NoticeDeps) (*StaffNotices, error) {
	if d.Leads == nil || d.Refs == nil || d.Audience == nil || d.Mail == nil || d.Tx == nil {
		return nil, errors.New("leads staff notices: Leads, Refs, Audience, Mail and Tx are required")
	}
	u, err := url.Parse(strings.TrimSuffix(d.AdminOrigin, "/"))
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("leads staff notices: AdminOrigin must be an origin such as https://painel.example.com")
	}
	host := strings.ToLower(u.Hostname())
	local := host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return nil, errors.New("leads staff notices: AdminOrigin must be https, or http on localhost")
	}
	return &StaffNotices{d: d, origin: u.Scheme + "://" + u.Host}, nil
}

// LeadArrived e-mails every member who asked about the lead e names, one
// message each, trying them all; it fails, so the relay retries, only when
// none went out or the deadline ended the sends, as the store order notice
// does (ADR 0034). A lead gone or erased since sends nothing. The text names
// the store and the ad, never the person (docs/product/design-document.md,
// "E-mail to staff: new Interessado").
func (n *StaffNotices) LeadArrived(ctx context.Context, e LeadArrived) error {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return err
	}
	var (
		audience Audience
		adName   string
		found    bool
	)
	err := n.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		l, err := n.d.Leads.ByID(ctx, e.Lead)
		if errors.Is(err, ErrLeadNotFound) {
			return nil
		}
		if err != nil || l.Anonymized() {
			return err
		}
		if adName, err = n.adName(ctx, e.Ad); err != nil {
			return err
		}
		audience, err = n.d.Audience.NewLeadAudience(ctx)
		found = err == nil
		return err
	})
	if err != nil || !found {
		return err
	}
	return n.send(ctx, audience, n.text(audience.StoreName, adName, e))
}

func (n *StaffNotices) adName(ctx context.Context, ad shared.ID) (string, error) {
	if ad.IsZero() {
		return "", nil
	}
	names, err := n.d.Refs.AdNames(ctx, []shared.ID{ad})
	if err != nil {
		return "", fmt.Errorf("read the ad's name: %w", err)
	}
	return names[ad], nil
}

// text is the e-mail of the design document, with the links.
func (n *StaffNotices) text(store, ad string, e LeadArrived) LeadNotice {
	first := "Chegou um novo interessado por um formulário da Meta."
	switch {
	case e.CameBack:
		first = "Um interessado que estava como Perdido preencheu o formulário de novo."
	case ad != "":
		first = fmt.Sprintf("Chegou um novo interessado pelo formulário do anúncio \"%s\".", ad)
	}
	body := first + "\n\nAbrir o interessado: " + n.origin + "/interessados/" + e.Lead.String() +
		"\n\nVocê recebe este aviso porque ligou Avisos por e-mail em Minha conta. Para desligar: " + n.origin + "/minha-conta\n"
	return LeadNotice{Subject: "Novo interessado na " + store, Body: body}
}

func (n *StaffNotices) send(ctx context.Context, a Audience, msg LeadNotice) error {
	var first error
	sent := 0
	for _, to := range a.Recipients {
		msg.To = to
		if err := n.d.Mail.SendLeadNotice(ctx, msg); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		sent++
	}
	if first != nil && (sent == 0 || ctx.Err() != nil) {
		return fmt.Errorf("send the new Interessado notice: %w", first)
	}
	return nil
}
