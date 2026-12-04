package models

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Lead maps leads (0037): one Interessado of the store. The personal
// columns are null once the data were erased.
type Lead struct {
	TenantID       string     `gorm:"column:tenant_id"`
	ID             string     `gorm:"column:id"`
	Name           *string    `gorm:"column:name"`
	Phone          *string    `gorm:"column:phone"`
	Email          *string    `gorm:"column:email"`
	Status         string     `gorm:"column:status"`
	SourceKind     string     `gorm:"column:source_kind"`
	SourceAdID     *string    `gorm:"column:source_ad_id"`
	OrderID        *string    `gorm:"column:order_id"`
	OrderNumber    *int       `gorm:"column:order_number"`
	LastActivityAt time.Time  `gorm:"column:last_activity_at"`
	AnonymizedAt   *time.Time `gorm:"column:anonymized_at"`
	CreatedBy      *string    `gorm:"column:created_by"`
	Version        int        `gorm:"column:version"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
}

// TableName implements gorm's Tabler.
func (Lead) TableName() string { return "leads" }

// LeadFromRecord maps a lead to its row.
func LeadFromRecord(r leads.Record) Lead {
	m := Lead{
		TenantID: r.TenantID.String(), ID: r.ID.String(), Name: textOrNil(r.Name), Phone: textOrNil(r.Phone),
		Email: textOrNil(r.Email), Status: string(r.Status), SourceKind: string(r.Source),
		LastActivityAt: r.LastActivity.UTC(), CreatedAt: r.CreatedAt.UTC(), Version: r.Version,
	}
	if !r.SourceAd.IsZero() {
		m.SourceAdID = textOrNil(r.SourceAd.String())
	}
	if !r.Order.IsZero() {
		m.OrderID = textOrNil(r.Order.String())
	}
	if r.OrderNumber > 0 {
		n := r.OrderNumber
		m.OrderNumber = &n
	}
	if !r.AnonymizedAt.IsZero() {
		at := r.AnonymizedAt.UTC()
		m.AnonymizedAt = &at
	}
	if !r.CreatedBy.IsZero() {
		m.CreatedBy = textOrNil(r.CreatedBy.String())
	}
	return m
}

// UpdateValues are the columns a save writes, at version: the person's data
// (null once erased), the status, the order and the times. The store, the
// id, the source and the creation never change.
func (m Lead) UpdateValues(version int) map[string]any {
	return map[string]any{
		"name": m.Name, "phone": m.Phone, "email": m.Email, "status": m.Status, "order_id": m.OrderID,
		"order_number": m.OrderNumber, "last_activity_at": m.LastActivityAt, "anonymized_at": m.AnonymizedAt,
		"version": version, "updated_at": time.Now().UTC(),
	}
}

// ToRecord maps the row back.
func (m Lead) ToRecord() (leads.Record, error) {
	ids, err := parseIDs(m.TenantID, m.ID)
	if err != nil {
		return leads.Record{}, err
	}
	r := leads.Record{
		TenantID: shared.TenantID(ids[0]), ID: ids[1], Name: deref(m.Name), Phone: deref(m.Phone), Email: deref(m.Email),
		Status: leads.Status(m.Status), Source: leads.SourceKind(m.SourceKind), LastActivity: m.LastActivityAt,
		CreatedAt: m.CreatedAt, Version: m.Version,
	}
	if m.OrderNumber != nil {
		r.OrderNumber = *m.OrderNumber
	}
	if m.AnonymizedAt != nil {
		r.AnonymizedAt = *m.AnonymizedAt
	}
	for _, opt := range []struct {
		s   *string
		dst *shared.ID
	}{{m.SourceAdID, &r.SourceAd}, {m.OrderID, (*shared.ID)(&r.Order)}, {m.CreatedBy, (*shared.ID)(&r.CreatedBy)}} {
		if opt.s == nil {
			continue
		}
		if *opt.dst, err = shared.ParseID(*opt.s); err != nil {
			return leads.Record{}, fmt.Errorf("stored lead %s: %w", m.ID, err)
		}
	}
	return r, nil
}

// metaID is the shape of an id at Meta the tables keep (0037).
var metaID = regexp.MustCompile(`^[0-9]{1,30}$`)

// metaIDOrNil keeps an id at Meta only in the shape the table takes; an id
// of another shape is informative only and dropped, so it never fails the
// form it came with.
func metaIDOrNil(s string) *string {
	if !metaID.MatchString(s) {
		return nil
	}
	return &s
}

// LeadEntry maps lead_entries (0037): one event of a lead's history.
type LeadEntry struct {
	TenantID    string    `gorm:"column:tenant_id"`
	ID          string    `gorm:"column:id"`
	LeadID      string    `gorm:"column:lead_id"`
	Kind        string    `gorm:"column:kind"`
	At          time.Time `gorm:"column:at"`
	ActorID     *string   `gorm:"column:actor_id"`
	LeadgenID   *string   `gorm:"column:leadgen_id"`
	MetaFormID  *string   `gorm:"column:meta_form_id"`
	MetaAdID    *string   `gorm:"column:meta_ad_id"`
	AdID        *string   `gorm:"column:ad_id"`
	Answers     []byte    `gorm:"column:answers;type:jsonb"`
	OptIn       *bool     `gorm:"column:opt_in"`
	FromStatus  *string   `gorm:"column:from_status"`
	ToStatus    *string   `gorm:"column:to_status"`
	OrderID     *string   `gorm:"column:order_id"`
	OrderNumber *int      `gorm:"column:order_number"`
	Text        *string   `gorm:"column:text"`
}

// TableName implements gorm's Tabler.
func (LeadEntry) TableName() string { return "lead_entries" }

type answerJSON struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// LeadEntryFrom maps a new entry of lead to its row, with its own id.
func LeadEntryFrom(tenant shared.TenantID, lead, id shared.ID, e leads.Entry) (LeadEntry, error) {
	m := LeadEntry{
		TenantID: tenant.String(), ID: id.String(), LeadID: lead.String(), Kind: string(e.Kind), At: e.At.UTC(),
		OptIn: e.OptIn, FromStatus: textOrNil(string(e.From)), ToStatus: textOrNil(string(e.To)), Text: textOrNil(e.Text),
	}
	if e.Kind == leads.EntryForm {
		m.LeadgenID, m.MetaFormID, m.MetaAdID = metaIDOrNil(e.LeadgenID), metaIDOrNil(e.FormID), metaIDOrNil(e.MetaAdID)
		answers := make([]answerJSON, 0, len(e.Answers))
		for _, a := range e.Answers {
			answers = append(answers, answerJSON(a))
		}
		raw, err := json.Marshal(answers)
		if err != nil {
			return LeadEntry{}, fmt.Errorf("encode the form's answers: %w", err)
		}
		m.Answers = raw
	}
	for _, opt := range []struct {
		id  shared.ID
		dst **string
	}{{shared.ID(e.Actor), &m.ActorID}, {e.AdID, &m.AdID}, {shared.ID(e.Order), &m.OrderID}} {
		if !opt.id.IsZero() {
			*opt.dst = textOrNil(opt.id.String())
		}
	}
	if e.OrderNumber > 0 {
		n := e.OrderNumber
		m.OrderNumber = &n
	}
	return m, nil
}

// ToEntry maps the row back.
func (m LeadEntry) ToEntry() (leads.Entry, error) {
	e := leads.Entry{
		Kind: leads.EntryKind(m.Kind), At: m.At, LeadgenID: deref(m.LeadgenID), FormID: deref(m.MetaFormID),
		MetaAdID: deref(m.MetaAdID), OptIn: m.OptIn, From: leads.Status(deref(m.FromStatus)),
		To: leads.Status(deref(m.ToStatus)), Text: deref(m.Text),
	}
	if m.OrderNumber != nil {
		e.OrderNumber = *m.OrderNumber
	}
	if len(m.Answers) > 0 {
		var answers []answerJSON
		if err := json.Unmarshal(m.Answers, &answers); err != nil {
			return leads.Entry{}, fmt.Errorf("stored answers of entry %s: %w", m.ID, err)
		}
		for _, a := range answers {
			e.Answers = append(e.Answers, leads.Answer(a))
		}
	}
	for _, opt := range []struct {
		s   *string
		dst *shared.ID
	}{{m.ActorID, (*shared.ID)(&e.Actor)}, {m.AdID, &e.AdID}, {m.OrderID, (*shared.ID)(&e.Order)}} {
		if opt.s == nil {
			continue
		}
		id, err := shared.ParseID(*opt.s)
		if err != nil {
			return leads.Entry{}, fmt.Errorf("stored entry %s: %w", m.ID, err)
		}
		*opt.dst = id
	}
	return e, nil
}

// parseIDs parses each of ss as an id.
func parseIDs(ss ...string) ([]shared.ID, error) {
	out := make([]shared.ID, len(ss))
	for i, s := range ss {
		id, err := shared.ParseID(s)
		if err != nil {
			return nil, fmt.Errorf("stored id %q: %w", s, err)
		}
		out[i] = id
	}
	return out, nil
}
