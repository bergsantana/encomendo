package dto

import (
	"encoding/json"
	"time"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
)

// AuditActor is the AuditActor schema. Only a staff member carries a user
// id and a name; every other kind is its kind alone, so a client account id,
// which spans stores, never reaches a store (ADR 0034).
type AuditActor struct {
	Kind   string  `json:"kind"`
	UserID *string `json:"userId,omitempty"`
	Name   *string `json:"name,omitempty"`
}

// AuditSubject is the AuditSubject schema.
type AuditSubject struct {
	Kind  string `json:"kind"`
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
}

// AuditChange is the AuditChange schema. From and To are raw JSON values
// (text, integer cents, boolean, list or null) and absent when the service
// leaves them out: From on an insert, To on a delete.
type AuditChange struct {
	Row      string          `json:"row"`
	Part     string          `json:"part,omitempty"`
	Field    string          `json:"field"`
	Label    string          `json:"label"`
	Kind     string          `json:"kind"`
	From     json.RawMessage `json:"from,omitempty"`
	To       json.RawMessage `json:"to,omitempty"`
	Currency string          `json:"currency,omitempty"`
}

// AuditEntry is the AuditEntry schema. It has no field for a transaction
// number, a row id, a table or a store id: nothing of them reaches the
// admin.
type AuditEntry struct {
	ID      string        `json:"id"`
	At      time.Time     `json:"at"`
	Actor   AuditActor    `json:"actor"`
	Action  string        `json:"action"`
	Area    string        `json:"area"`
	Subject AuditSubject  `json:"subject"`
	Changes []AuditChange `json:"changes"`
}

// NewAuditEntry maps one entry of Atividade da loja.
func NewAuditEntry(e appaudit.EntryView) AuditEntry {
	changes := make([]AuditChange, 0, len(e.Changes))
	for _, c := range e.Changes {
		changes = append(changes, AuditChange{
			Row: string(c.Row), Part: c.Part, Field: c.Field, Label: c.Label, Kind: string(c.Kind),
			From: c.From, To: c.To, Currency: c.Currency,
		})
	}
	return AuditEntry{
		ID: e.ID, At: e.At.UTC(), Actor: newAuditActor(e.Actor), Action: string(e.Action), Area: string(e.Area),
		Subject: AuditSubject{Kind: string(e.Subject.Kind), ID: e.Subject.ID, Label: e.Subject.Label},
		Changes: changes,
	}
}

// newAuditActor keeps the name, and the id when there is one, for a staff
// member only. A member whose account is gone has a name ("Ex-membro") and
// no id, so the name is always set and the id only when known.
func newAuditActor(a appaudit.ActorView) AuditActor {
	out := AuditActor{Kind: string(a.Kind)}
	if a.Kind != audit.ActorMember {
		return out
	}
	name := a.Name
	out.Name = &name
	if a.UserID != nil {
		id := a.UserID.String()
		out.UserID = &id
	}
	return out
}

// MyMembership is the MyMembership schema.
type MyMembership struct {
	StoreID           string `json:"storeId"`
	StoreName         string `json:"storeName"`
	Role              string `json:"role"`
	NotifyStoreOrders bool   `json:"notifyStoreOrders"`
	// NotifyNewLeads is present only while META_ENABLED is on (ADR 0043).
	NotifyNewLeads *bool `json:"notifyNewLeads,omitempty"`
	Version        int   `json:"version"`
}

// NewMyMembership maps the caller's own membership; leads says whether
// Interessados are on, and with them the new Interessado switch.
func NewMyMembership(m apptenancy.MyMembershipView, leads bool) MyMembership {
	out := MyMembership{
		StoreID: m.Store.String(), StoreName: m.StoreName, Role: string(m.Role),
		NotifyStoreOrders: m.NotifyStoreOrders, Version: m.Version,
	}
	if leads {
		on := m.NotifyNewLeads
		out.NotifyNewLeads = &on
	}
	return out
}

// StoreOrderNoticesRequest is PUT /api/v1/admin/membership/notifications.
// Both fields are pointers so a missing one is reported, not read as false
// or zero.
type StoreOrderNoticesRequest struct {
	StoreOrders *bool `json:"storeOrders"`
	// NewLeads is optional: left out, the stored value stays (ADR 0043).
	NewLeads *bool `json:"newLeads"`
	Version  *int  `json:"version"`
}

// Input checks the request and returns the use case's input.
func (r StoreOrderNoticesRequest) Input() (apptenancy.SetNotificationsInput, error) {
	var f fields
	storeOrders := need(&f, r.StoreOrders, "storeOrders")
	version := need(&f, r.Version, "version")
	if err := f.err(); err != nil {
		return apptenancy.SetNotificationsInput{}, err
	}
	return apptenancy.SetNotificationsInput{StoreOrders: storeOrders, NewLeads: r.NewLeads, Version: version}, nil
}
