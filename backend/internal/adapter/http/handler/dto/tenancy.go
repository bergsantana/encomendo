package dto

import (
	"encoding/json"
	"time"

	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// CreateTenantRequest is POST /api/v1/admin/tenants.
type CreateTenantRequest struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// Tenant is the Tenant schema.
type Tenant struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"createdAt"`
}

// UpdateSettingsRequest is PUT /api/v1/admin/settings. The contract asks
// for every field, so each is a pointer and a missing one is reported
// instead of read as false or zero.
type UpdateSettingsRequest struct {
	StockEnabled          *bool `json:"stockEnabled"`
	ProductionEnabled     *bool `json:"productionEnabled"`
	PurchaseBeforeDeposit *bool `json:"purchaseBeforeDeposit"`
	DepositPercent        *int  `json:"depositPercent"`
	AssemblyDays          *int  `json:"assemblyDays"`
	SafetyMarginDays      *int  `json:"safetyMarginDays"`
	// AsksDeposit is "Pedir sinal" (ADR 0039 section 9). Optional: left out
	// keeps the stored switch, so a client that does not know it never stops
	// a store asking for a sinal.
	AsksDeposit *bool `json:"asksDeposit"`
	// WhatsAppPhone is required but may be null for "no number".
	WhatsAppPhone nullableString `json:"whatsappPhone"`
	// TimeZone is optional: an older client that leaves it out keeps the
	// stored zone (the use case reads an empty one that way).
	TimeZone *string `json:"timeZone"`
	// WeeklyCapacity is optional: left out keeps the stored value, null
	// clears it ("no limit"), a number sets it (ADR 0032).
	WeeklyCapacity nullableInt `json:"weeklyCapacity"`
	// PaysAtCheckout is "Pagar ao fazer o pedido" (ADR 0046). Optional: left
	// out keeps the stored choice, except when the same update turns
	// asksDeposit off while the option is available.
	PaysAtCheckout *bool `json:"paysAtCheckout"`
	Version        *int  `json:"version"`
}

// nullableInt tells a JSON null from a missing field, like nullableString.
type nullableInt struct {
	set   bool
	value *int
}

// UnmarshalJSON records that the field was sent, null or not.
func (n *nullableInt) UnmarshalJSON(b []byte) error {
	n.set = true
	if string(b) == "null" {
		n.value = nil
		return nil
	}
	var v int
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	n.value = &v
	return nil
}

// nullableString tells a JSON null from a missing field.
type nullableString struct {
	set   bool
	value *string
}

// UnmarshalJSON records that the field was sent, null or not.
func (n *nullableString) UnmarshalJSON(b []byte) error {
	n.set = true
	if string(b) == "null" {
		n.value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	n.value = &s
	return nil
}

// Input returns the use case's input, or a ValidationError naming every
// missing field.
func (r UpdateSettingsRequest) Input() (apptenancy.UpdateSettingsInput, error) {
	var missing []shared.FieldError
	need := func(set bool, field string) {
		if !set {
			missing = append(missing, shared.FieldError{Field: field, Message: "Obrigatório."})
		}
	}
	need(r.StockEnabled != nil, "stockEnabled")
	need(r.ProductionEnabled != nil, "productionEnabled")
	need(r.PurchaseBeforeDeposit != nil, "purchaseBeforeDeposit")
	need(r.DepositPercent != nil, "depositPercent")
	need(r.AssemblyDays != nil, "assemblyDays")
	need(r.SafetyMarginDays != nil, "safetyMarginDays")
	need(r.WhatsAppPhone.set, "whatsappPhone")
	need(r.Version != nil, "version")
	// The contract's minimum is 1: 0 is the domain's "no limit", which the
	// API spells null.
	if r.WeeklyCapacity.value != nil && *r.WeeklyCapacity.value < 1 {
		missing = append(missing, shared.FieldError{Field: "weeklyCapacity", Message: "Use de 1 a 100000 unidades."})
	}
	if len(missing) > 0 {
		return apptenancy.UpdateSettingsInput{}, shared.NewValidationError(missing...)
	}
	capacity := 0
	if r.WeeklyCapacity.value != nil {
		capacity = *r.WeeklyCapacity.value
	}
	phone := ""
	if r.WhatsAppPhone.value != nil {
		phone = *r.WhatsAppPhone.value
	}
	zone := tenancy.TimeZone("")
	if r.TimeZone != nil {
		zone = tenancy.TimeZone(*r.TimeZone)
	}
	return apptenancy.UpdateSettingsInput{
		Settings: tenancy.Editable{
			StockEnabled: *r.StockEnabled, ProductionEnabled: *r.ProductionEnabled,
			PurchaseBeforeDeposit: *r.PurchaseBeforeDeposit, DepositPercent: *r.DepositPercent,
			AssemblyDays: *r.AssemblyDays, SafetyMarginDays: *r.SafetyMarginDays, WhatsAppPhone: phone, TimeZone: zone,
			WeeklyCapacity: capacity,
		},
		KeepWeeklyCapacity: !r.WeeklyCapacity.set,
		AsksDeposit:        r.AsksDeposit,
		PaysAtCheckout:     r.PaysAtCheckout,
		Version:            *r.Version,
	}, nil
}

// TenantSettings is the TenantSettings schema.
type TenantSettings struct {
	StockEnabled          bool              `json:"stockEnabled"`
	ProductionEnabled     bool              `json:"productionEnabled"`
	PurchaseBeforeDeposit bool              `json:"purchaseBeforeDeposit"`
	AsksDeposit           bool              `json:"asksDeposit"`
	DepositPercent        int               `json:"depositPercent"`
	AssemblyDays          int               `json:"assemblyDays"`
	SafetyMarginDays      int               `json:"safetyMarginDays"`
	WhatsAppPhone         *string           `json:"whatsappPhone"`
	TimeZone              string            `json:"timeZone"`
	WeeklyCapacity        *int              `json:"weeklyCapacity"`
	Currency              string            `json:"currency"`
	StatusWorkflow        StatusWorkflowRef `json:"statusWorkflow"`
	Version               int               `json:"version"`
	// PaysAtCheckout is "Pagar ao fazer o pedido", false when never chosen;
	// PaysAtCheckoutAvailable is absent while online payments are off on the
	// server, and PaysAtCheckoutSuggested absent when false (ADR 0046).
	PaysAtCheckout          bool  `json:"paysAtCheckout"`
	PaysAtCheckoutAvailable *bool `json:"paysAtCheckoutAvailable,omitempty"`
	PaysAtCheckoutSuggested bool  `json:"paysAtCheckoutSuggested,omitempty"`
}

// StatusWorkflowRef is the StatusWorkflowRef schema.
type StatusWorkflowRef struct {
	ID       string        `json:"id"`
	Version  int           `json:"version"`
	Name     string        `json:"name"`
	Statuses []OrderStatus `json:"statuses"`
}

// OrderStatus is the OrderStatus schema: a status of a workflow with its
// names for staff and for clients.
type OrderStatus struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	ClientLabel string `json:"clientLabel"`
	Phase       string `json:"phase"`
}

// ChangeRoleRequest is PUT /api/v1/admin/members/{userId}/role.
type ChangeRoleRequest struct {
	Role string `json:"role"`
}

// InviteMemberRequest is POST /api/v1/admin/invitations.
type InviteMemberRequest struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Member is the Member schema.
type Member struct {
	UserID   string    `json:"userId"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joinedAt"`
}

// Invitation is the Invitation schema. It never carries the link: that is
// only in the email (ADR 0011).
type Invitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	InvitedAt time.Time `json:"invitedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Page is the MemberPage and InvitationPage schemas: nextCursor is absent
// on the last page, and items is never null.
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
}

// NewTenant maps a store.
func NewTenant(t apptenancy.TenantView) Tenant {
	return Tenant{ID: t.ID.String(), Name: t.Name, Slug: t.Slug, CreatedAt: t.CreatedAt.UTC()}
}

// NewTenantSettings maps a store's settings; no WhatsApp number is null.
func NewTenantSettings(s apptenancy.SettingsView) TenantSettings {
	var phone *string
	if s.Editable.WhatsAppPhone != "" {
		p := s.Editable.WhatsAppPhone
		phone = &p
	}
	var capacity *int
	if c := s.Editable.WeeklyCapacity; c != 0 {
		capacity = &c
	}
	return TenantSettings{
		WeeklyCapacity: capacity,
		StockEnabled:   s.Editable.StockEnabled, ProductionEnabled: s.Editable.ProductionEnabled,
		PurchaseBeforeDeposit: s.Editable.PurchaseBeforeDeposit, AsksDeposit: s.Editable.AsksDeposit, DepositPercent: s.Editable.DepositPercent,
		AssemblyDays: s.Editable.AssemblyDays, SafetyMarginDays: s.Editable.SafetyMarginDays,
		WhatsAppPhone: phone, TimeZone: string(s.Editable.TimeZone), Currency: s.Currency,
		StatusWorkflow:          newStatusWorkflowRef(s.Workflow),
		Version:                 s.Version,
		PaysAtCheckout:          s.Editable.PaysAtCheckout != nil && *s.Editable.PaysAtCheckout,
		PaysAtCheckoutAvailable: s.CheckoutAvailable, PaysAtCheckoutSuggested: s.CheckoutSuggested,
	}
}

func newStatusWorkflowRef(w apptenancy.WorkflowView) StatusWorkflowRef {
	statuses := make([]OrderStatus, 0, len(w.Statuses))
	for _, s := range w.Statuses {
		statuses = append(statuses, OrderStatus{Key: string(s.Key), Label: s.Label, ClientLabel: s.ClientLabel, Phase: string(s.Phase)})
	}
	return StatusWorkflowRef{ID: w.Ref.ID.String(), Version: w.Ref.Version, Name: w.Ref.Name, Statuses: statuses}
}

// NewMember maps a team member.
func NewMember(m apptenancy.MemberView) Member {
	return Member{UserID: m.UserID.String(), Name: m.Name, Email: m.Email, Role: string(m.Role), JoinedAt: m.JoinedAt.UTC()}
}

// NewInvitation maps a pending invitation.
func NewInvitation(i apptenancy.InvitationView) Invitation {
	return Invitation{
		ID: i.ID.String(), Email: i.Email, Role: string(i.Role), InvitedAt: i.InvitedAt.UTC(), ExpiresAt: i.ExpiresAt.UTC(),
	}
}

// NewPage maps one page of a list with each.
func NewPage[V, T any](p shared.Page[V], each func(V) T) Page[T] {
	out := Page[T]{Items: make([]T, 0, len(p.Items)), NextCursor: p.NextCursor}
	for _, v := range p.Items {
		out.Items = append(out.Items, each(v))
	}
	return out
}
