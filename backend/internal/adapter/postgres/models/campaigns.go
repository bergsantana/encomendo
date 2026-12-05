package models

import (
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// WhatsAppAccount maps whatsapp_accounts (0039): the store's WhatsApp
// Business account with its token as ciphertext (ADR 0043, phase 5).
type WhatsAppAccount struct {
	TenantID        string    `gorm:"column:tenant_id"`
	State           string    `gorm:"column:state"`
	WABAID          string    `gorm:"column:waba_id"`
	PhoneNumberID   string    `gorm:"column:phone_number_id"`
	Phone           string    `gorm:"column:phone"`
	DisplayName     string    `gorm:"column:display_name"`
	NameStatus      string    `gorm:"column:name_status"`
	Quality         string    `gorm:"column:quality"`
	MessagingLimit  *int      `gorm:"column:messaging_limit"`
	BillingReady    *bool     `gorm:"column:billing_ready"`
	Coexistence     bool      `gorm:"column:coexistence"`
	TokenCiphertext []byte    `gorm:"column:token_ciphertext"`
	TokenKeyID      string    `gorm:"column:token_key_id"`
	CheckedAt       time.Time `gorm:"column:checked_at"`
	ConnectedBy     string    `gorm:"column:connected_by"`
	ConnectedAt     time.Time `gorm:"column:connected_at"`
	Version         int       `gorm:"column:version"`
}

// TableName returns whatsapp_accounts.
func (WhatsAppAccount) TableName() string { return "whatsapp_accounts" }

// WhatsAppAccountFromRecord returns the row of the account; a messaging
// limit of 0 (none) is null.
func WhatsAppAccountFromRecord(r campaigns.AccountRecord) WhatsAppAccount {
	m := WhatsAppAccount{
		TenantID: r.TenantID.String(), State: string(r.State), WABAID: r.WABAID, PhoneNumberID: r.PhoneNumberID,
		Phone: r.Info.Phone, DisplayName: r.Info.DisplayName, NameStatus: string(r.Info.NameStatus),
		Quality: string(r.Info.Quality), BillingReady: r.Info.BillingReady, Coexistence: r.Coexistence,
		TokenCiphertext: r.Token.Ciphertext, TokenKeyID: r.Token.KeyID, CheckedAt: r.CheckedAt.UTC(),
		ConnectedBy: r.By.String(), ConnectedAt: r.Now.UTC(), Version: r.Version,
	}
	if r.Info.MessagingLimit > 0 {
		limit := r.Info.MessagingLimit
		m.MessagingLimit = &limit
	}
	return m
}

// Update returns every column an update may change, with the new version.
func (m WhatsAppAccount) Update(version int) map[string]any {
	return map[string]any{
		"state": m.State, "waba_id": m.WABAID, "phone_number_id": m.PhoneNumberID, "phone": m.Phone,
		"display_name": m.DisplayName, "name_status": m.NameStatus, "quality": m.Quality,
		"messaging_limit": nilable(m.MessagingLimit), "billing_ready": nilable(m.BillingReady),
		"coexistence": m.Coexistence, "token_ciphertext": m.TokenCiphertext, "token_key_id": m.TokenKeyID,
		"checked_at": m.CheckedAt, "connected_by": m.ConnectedBy, "connected_at": m.ConnectedAt, "version": version,
		"updated_at": gorm.Expr("now()"),
	}
}

// ToRecord returns the stored form.
func (m WhatsAppAccount) ToRecord() (campaigns.AccountRecord, error) {
	ids, err := parseIDs(m.TenantID, m.ConnectedBy)
	if err != nil {
		return campaigns.AccountRecord{}, err
	}
	info := campaigns.NumberInfo{
		Phone: m.Phone, DisplayName: m.DisplayName, NameStatus: campaigns.NameStatus(m.NameStatus),
		Quality: campaigns.Quality(m.Quality), BillingReady: m.BillingReady,
	}
	if m.MessagingLimit != nil {
		info.MessagingLimit = *m.MessagingLimit
	}
	return campaigns.AccountRecord{
		AccountSpec: campaigns.AccountSpec{
			TenantID: shared.TenantID(ids[0]), WABAID: m.WABAID, PhoneNumberID: m.PhoneNumberID,
			Token: ads.Sealed{Ciphertext: m.TokenCiphertext, KeyID: m.TokenKeyID}, Info: info, Coexistence: m.Coexistence,
			By: shared.UserID(ids[1]), Now: m.ConnectedAt,
		},
		State: campaigns.AccountState(m.State), CheckedAt: m.CheckedAt, Version: m.Version,
	}, nil
}

// Consent maps consents (0039): one aceite de novidades.
type Consent struct {
	TenantID    string     `gorm:"column:tenant_id"`
	ID          string     `gorm:"column:id"`
	Phone       string     `gorm:"column:phone"`
	Source      string     `gorm:"column:source"`
	GivenAt     time.Time  `gorm:"column:given_at"`
	GivenBy     *string    `gorm:"column:given_by"`
	OrderID     *string    `gorm:"column:order_id"`
	OrderNumber *int       `gorm:"column:order_number"`
	LeadID      *string    `gorm:"column:lead_id"`
	ClosedAt    *time.Time `gorm:"column:closed_at"`
	CloseSource *string    `gorm:"column:close_source"`
	ClosedBy    *string    `gorm:"column:closed_by"`
}

// TableName returns consents.
func (Consent) TableName() string { return "consents" }

// ConsentColumns are the columns a read selects.
const ConsentColumns = "tenant_id, id, phone, source, given_at, given_by, order_id, order_number, lead_id, closed_at, close_source, closed_by"

// ConsentFromRecord returns the row of a new aceite.
func ConsentFromRecord(r campaigns.ConsentRecord, orderNumber int) Consent {
	m := Consent{
		TenantID: r.TenantID.String(), ID: r.ID.String(), Phone: r.Phone, Source: string(r.Source),
		GivenAt: r.GivenAt.UTC(), GivenBy: optID(r.GivenBy), OrderID: optID(r.Order), LeadID: optID(r.Lead),
		ClosedAt: timeOrNil(r.ClosedAt), CloseSource: optString(string(r.CloseSource)), ClosedBy: optID(r.ClosedBy),
	}
	if r.Source == campaigns.ConsentFinalizar {
		n := orderNumber
		m.OrderNumber = &n
	}
	return m
}

// ToRecord returns the stored form and the order's number (0 for none).
func (m Consent) ToRecord() (campaigns.ConsentRecord, int, error) {
	ids, err := parseIDs(m.TenantID, m.ID)
	if err != nil {
		return campaigns.ConsentRecord{}, 0, err
	}
	r := campaigns.ConsentRecord{
		ConsentSpec: campaigns.ConsentSpec{
			TenantID: shared.TenantID(ids[0]), ID: ids[1], Phone: m.Phone, Source: campaigns.ConsentSource(m.Source),
			GivenAt: m.GivenAt,
		},
		CloseSource: campaigns.CloseSource(deref(m.CloseSource)),
	}
	if m.ClosedAt != nil {
		r.ClosedAt = *m.ClosedAt
	}
	if r.GivenBy, err = parseOptID[shared.UserID](m.GivenBy); err != nil {
		return r, 0, err
	}
	if r.Order, err = parseOptID[shared.OrderID](m.OrderID); err != nil {
		return r, 0, err
	}
	if r.Lead, err = parseOptID[shared.ID](m.LeadID); err != nil {
		return r, 0, err
	}
	if r.ClosedBy, err = parseOptID[shared.UserID](m.ClosedBy); err != nil {
		return r, 0, err
	}
	number := 0
	if m.OrderNumber != nil {
		number = *m.OrderNumber
	}
	return r, number, nil
}

// MessageTemplate maps message_templates (0039).
type MessageTemplate struct {
	TenantID         string     `gorm:"column:tenant_id"`
	ID               string     `gorm:"column:id"`
	Name             string     `gorm:"column:name"`
	MetaName         string     `gorm:"column:meta_name"`
	Body             string     `gorm:"column:body"`
	ButtonLabel      *string    `gorm:"column:button_label"`
	ButtonTargetKind *string    `gorm:"column:button_target_kind"`
	ButtonTargetID   *string    `gorm:"column:button_target_id"`
	ButtonURL        *string    `gorm:"column:button_url"`
	WABAID           string     `gorm:"column:waba_id"`
	Status           string     `gorm:"column:status"`
	RejectionReason  *string    `gorm:"column:rejection_reason"`
	MetaID           *string    `gorm:"column:meta_id"`
	CreatedBy        *string    `gorm:"column:created_by"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
	DeletedAt        *time.Time `gorm:"column:deleted_at"`
}

// TableName returns message_templates.
func (MessageTemplate) TableName() string { return "message_templates" }

// MessageTemplateColumns are the columns a read selects.
const MessageTemplateColumns = "tenant_id, id, name, meta_name, body, button_label, button_target_kind, button_target_id, " +
	"button_url, waba_id, status, rejection_reason, meta_id, created_by, created_at, updated_at, deleted_at"

// MessageTemplateFromRecord returns the row of the template, with metaName
// the name Encomendo gave it at Meta.
func MessageTemplateFromRecord(r campaigns.TemplateRecord, metaName string) MessageTemplate {
	m := MessageTemplate{
		TenantID: r.TenantID.String(), ID: r.ID.String(), Name: r.Name, MetaName: metaName, Body: r.Body,
		WABAID: r.WABAID, Status: string(r.Status), RejectionReason: optString(r.Reason), MetaID: optString(r.MetaID),
		CreatedBy: optID(r.CreatedBy), CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
		DeletedAt: timeOrNil(r.DeletedAt),
	}
	if b := r.Button; b != nil {
		kind := string(b.Target.Kind)
		m.ButtonLabel, m.ButtonTargetKind, m.ButtonURL = &b.Label, &kind, &b.URL
		m.ButtonTargetID = optID(b.Target.ID)
	}
	return m
}

// Update returns the columns an update may change.
func (m MessageTemplate) Update() map[string]any {
	return map[string]any{
		"status": m.Status, "rejection_reason": nilable(m.RejectionReason), "meta_id": nilable(m.MetaID),
		"updated_at": m.UpdatedAt, "deleted_at": nilable(m.DeletedAt),
	}
}

// ToRecord returns the stored form.
func (m MessageTemplate) ToRecord() (campaigns.TemplateRecord, error) {
	ids, err := parseIDs(m.TenantID, m.ID)
	if err != nil {
		return campaigns.TemplateRecord{}, err
	}
	r := campaigns.TemplateRecord{
		TemplateSpec: campaigns.TemplateSpec{
			TenantID: shared.TenantID(ids[0]), ID: ids[1], Name: m.Name, Body: m.Body, WABAID: m.WABAID,
		},
		Status: campaigns.TemplateStatus(m.Status), MetaID: deref(m.MetaID), Reason: deref(m.RejectionReason),
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
	if m.DeletedAt != nil {
		r.DeletedAt = *m.DeletedAt
	}
	if r.CreatedBy, err = parseOptID[shared.UserID](m.CreatedBy); err != nil {
		return r, err
	}
	if m.ButtonLabel != nil {
		target, err := parseOptID[shared.ID](m.ButtonTargetID)
		if err != nil {
			return r, err
		}
		r.Button = &campaigns.Button{
			Label: *m.ButtonLabel, Target: ads.Target{Kind: ads.TargetKind(deref(m.ButtonTargetKind)), ID: target},
			URL: deref(m.ButtonURL),
		}
	}
	return r, nil
}

// Campaign maps campaigns (0039).
type Campaign struct {
	TenantID           string     `gorm:"column:tenant_id"`
	ID                 string     `gorm:"column:id"`
	Name               string     `gorm:"column:name"`
	TemplateID         string     `gorm:"column:template_id"`
	AudienceKind       string     `gorm:"column:audience_kind"`
	AudienceDays       *int       `gorm:"column:audience_days"`
	AudienceLeadStatus *string    `gorm:"column:audience_lead_status"`
	Status             string     `gorm:"column:status"`
	InAudience         int        `gorm:"column:in_audience"`
	SkippedRecent      int        `gorm:"column:skipped_recent"`
	SkippedNoName      int        `gorm:"column:skipped_no_name"`
	RateCents          *int64     `gorm:"column:rate_cents"`
	Currency           *string    `gorm:"column:currency"`
	Issue              *string    `gorm:"column:issue"`
	NextSendAt         *time.Time `gorm:"column:next_send_at"`
	WaitReason         *string    `gorm:"column:wait_reason"`
	CancelReason       *string    `gorm:"column:cancel_reason"`
	CreatedBy          *string    `gorm:"column:created_by"`
	StartedBy          *string    `gorm:"column:started_by"`
	CancelledBy        *string    `gorm:"column:cancelled_by"`
	StartedAt          *time.Time `gorm:"column:started_at"`
	FinishedAt         *time.Time `gorm:"column:finished_at"`
	Version            int        `gorm:"column:version"`
	CreatedAt          time.Time  `gorm:"column:created_at"`
}

// TableName returns campaigns.
func (Campaign) TableName() string { return "campaigns" }

// CampaignColumns are the columns a read selects.
const CampaignColumns = "tenant_id, id, name, template_id, audience_kind, audience_days, audience_lead_status, status, " +
	"in_audience, skipped_recent, skipped_no_name, rate_cents, currency, issue, next_send_at, wait_reason, cancel_reason, " +
	"created_by, started_by, cancelled_by, started_at, finished_at, version, created_at"

// CampaignFromRecord returns the row of the campaign. A draft has no
// price.
func CampaignFromRecord(r campaigns.CampaignRecord) Campaign {
	m := Campaign{
		TenantID: r.TenantID.String(), ID: r.ID.String(), Name: r.Name, TemplateID: r.TemplateID.String(),
		AudienceKind: string(r.Audience.Kind), AudienceLeadStatus: optString(string(r.Audience.LeadStatus)),
		Status: string(r.Status), InAudience: r.Count.InAudience, SkippedRecent: r.Count.SkippedRecent,
		SkippedNoName: r.Count.SkippedNoName, Issue: optString(string(r.Issue)), NextSendAt: timeOrNil(r.NextSendAt),
		WaitReason:   optString(string(r.WaitReason)),
		CancelReason: optString(string(r.CancelReason)), CreatedBy: optID(r.CreatedBy), StartedBy: optID(r.StartedBy),
		CancelledBy: optID(r.CancelledBy), StartedAt: timeOrNil(r.StartedAt), FinishedAt: timeOrNil(r.FinishedAt),
		Version: r.Version, CreatedAt: r.CreatedAt.UTC(),
	}
	if r.Audience.Days > 0 {
		days := r.Audience.Days
		m.AudienceDays = &days
	}
	if r.Status != campaigns.CampaignDraft {
		cents, currency := r.Rate.Cents(), r.Rate.Currency()
		m.RateCents, m.Currency = &cents, &currency
	}
	return m
}

// Update returns every column an update may change, with the new version.
func (m Campaign) Update(version int) map[string]any {
	return map[string]any{
		"name": m.Name, "template_id": m.TemplateID, "audience_kind": m.AudienceKind,
		"audience_days": nilable(m.AudienceDays), "audience_lead_status": nilable(m.AudienceLeadStatus),
		"status": m.Status, "in_audience": m.InAudience, "skipped_recent": m.SkippedRecent,
		"skipped_no_name": m.SkippedNoName, "rate_cents": nilable(m.RateCents), "currency": nilable(m.Currency),
		"issue": nilable(m.Issue), "next_send_at": nilable(m.NextSendAt), "wait_reason": nilable(m.WaitReason), "cancel_reason": nilable(m.CancelReason),
		"started_by": nilable(m.StartedBy), "cancelled_by": nilable(m.CancelledBy), "started_at": nilable(m.StartedAt),
		"finished_at": nilable(m.FinishedAt), "version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ToRecord returns the stored form.
func (m Campaign) ToRecord() (campaigns.CampaignRecord, error) {
	ids, err := parseIDs(m.TenantID, m.ID, m.TemplateID)
	if err != nil {
		return campaigns.CampaignRecord{}, err
	}
	r := campaigns.CampaignRecord{
		CampaignSpec: campaigns.CampaignSpec{
			TenantID: shared.TenantID(ids[0]), ID: ids[1], Name: m.Name, TemplateID: ids[2],
			Audience: campaigns.Audience{
				Kind: campaigns.AudienceKind(m.AudienceKind), LeadStatus: leads.Status(deref(m.AudienceLeadStatus)),
			},
		},
		Status: campaigns.CampaignStatus(m.Status),
		Count:  campaigns.Count{InAudience: m.InAudience, SkippedRecent: m.SkippedRecent, SkippedNoName: m.SkippedNoName},
		Issue:  campaigns.Issue(deref(m.Issue)), WaitReason: campaigns.WaitReason(deref(m.WaitReason)), CancelReason: campaigns.CancelReason(deref(m.CancelReason)),
		CreatedAt: m.CreatedAt, Version: m.Version,
	}
	if m.AudienceDays != nil {
		r.Audience.Days = *m.AudienceDays
	}
	if m.RateCents != nil {
		if r.Rate, err = shared.NewMoney(*m.RateCents, deref(m.Currency)); err != nil {
			return r, fmt.Errorf("stored campaign %s: %w", m.ID, err)
		}
	}
	for _, t := range []struct {
		src *time.Time
		dst *time.Time
	}{{m.NextSendAt, &r.NextSendAt}, {m.StartedAt, &r.StartedAt}, {m.FinishedAt, &r.FinishedAt}} {
		if t.src != nil {
			*t.dst = *t.src
		}
	}
	for _, u := range []struct {
		src *string
		dst *shared.UserID
	}{{m.CreatedBy, &r.CreatedBy}, {m.StartedBy, &r.StartedBy}, {m.CancelledBy, &r.CancelledBy}} {
		if *u.dst, err = parseOptID[shared.UserID](u.src); err != nil {
			return r, err
		}
	}
	return r, nil
}
