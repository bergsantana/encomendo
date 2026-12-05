package tenancy

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The ranges of docs/api/openapi.yaml (EditableSettings) and the CHECK
// constraints of 0004_tenancy.
const (
	maxDepositPercent = 100
	maxDays           = 365
	defaultCurrency   = "BRL"
	// maxWeeklyCapacity bounds "Capacidade por semana" (0018_production).
	maxWeeklyCapacity = 100000
)

// WorkflowRef names the status workflow new orders take (ADR 0004): one
// immutable published version of a preset. Name is the preset's pt-BR name,
// carried for display; rules use ID and Version only.
type WorkflowRef struct {
	ID      shared.WorkflowID
	Version int
	Name    string
}

// IsZero reports whether no workflow is set. A store never has none (ADR
// 0006).
func (w WorkflowRef) IsZero() bool { return w.ID.IsZero() || w.Version < 1 }

// Editable is what the owner changes in settings. The workflow is chosen
// with ChooseWorkflow and the currency is fixed.
type Editable struct {
	StockEnabled          bool // Estoque and the stock sourcing mode
	ProductionEnabled     bool // Produção and the in-house sourcing mode
	PurchaseBeforeDeposit bool // purchases before the Sinal is paid
	// AsksDeposit is "Pedir sinal" (ADR 0039 section 9): off, no new order
	// asks for a sinal; on, a new order asks for DepositPercent when any of
	// its lines asks. DepositPercent is kept while it is off, so turning it
	// back on restores the store's percent.
	AsksDeposit      bool
	DepositPercent   int
	AssemblyDays     int
	SafetyMarginDays int    // Margem de segurança
	WhatsAppPhone    string // 55 + DDD + number, digits only; "" for none
	TimeZone         TimeZone
	// WeeklyCapacity is "Capacidade por semana": the in-house units the
	// workshop starts per week, 0 for no limit (ADR 0032). The API's null
	// is 0.
	WeeklyCapacity int
	// PaysAtCheckout is "Pagar ao fazer o pedido" (ADR 0046): nil when the
	// store never chose, which is what the suggestion reads (choice L). It
	// takes effect only while the store's Asaas account is approved; the app
	// decides that, the stored choice stays.
	PaysAtCheckout *bool
}

// Validate returns a ValidationError listing every field out of range: the
// deposit 0 to 100 (checked whether or not AsksDeposit is on, since it is
// kept for when it is turned back on), assembly days and safety margin 0 to 365, the WhatsApp
// number as wa.me needs it, a time zone among Zones, and a weekly capacity
// of 0 (no limit) or 1 to 100000.
func (e Editable) Validate() error {
	var fields []shared.FieldError
	if e.DepositPercent < 0 || e.DepositPercent > maxDepositPercent {
		fields = append(fields, shared.FieldError{Field: "depositPercent", Message: "Use um sinal de 0 a 100%."})
	}
	if e.AssemblyDays < 0 || e.AssemblyDays > maxDays {
		fields = append(fields, shared.FieldError{Field: "assemblyDays", Message: "Use de 0 a 365 dias."})
	}
	if e.SafetyMarginDays < 0 || e.SafetyMarginDays > maxDays {
		fields = append(fields, shared.FieldError{Field: "safetyMarginDays", Message: "Use de 0 a 365 dias."})
	}
	if e.WhatsAppPhone != "" && !shared.ValidWhatsAppPhone(e.WhatsAppPhone) {
		fields = append(fields, shared.FieldError{
			Field:   "whatsappPhone",
			Message: "Use 55, o DDD e o número, só com dígitos. Exemplo: 5592991234567.",
		})
	}
	if e.WeeklyCapacity < 0 || e.WeeklyCapacity > maxWeeklyCapacity {
		fields = append(fields, shared.FieldError{Field: "weeklyCapacity", Message: "Use de 1 a 100000 unidades."})
	}
	if !e.TimeZone.Valid() {
		fields = append(fields, shared.FieldError{Field: "timeZone", Message: "Escolha o fuso horário."})
	}
	if len(fields) > 0 {
		return shared.NewValidationError(fields...)
	}
	return nil
}

// Settings are one store's defaults and switches.
type Settings struct {
	tenant   shared.TenantID
	workflow WorkflowRef
	editable Editable
	currency string
	version  int
}

// DefaultSettings returns a new store's settings (docs/architecture.md 4.2):
// "Pedir sinal" on (ADR 0039 section 9), deposit 50%, assembly 3 days, safety margin 2 days, BRL, Brasília time,
// stock and production off, purchases only after the deposit, and workflow
// as the status workflow. It returns ErrInvalidSettings for a zero tenant or
// workflow.
func DefaultSettings(tenant shared.TenantID, workflow WorkflowRef) (*Settings, error) {
	if tenant.IsZero() || workflow.IsZero() {
		return nil, fmt.Errorf("default settings of %v: %w", tenant, ErrInvalidSettings)
	}
	return &Settings{
		tenant:   tenant,
		workflow: workflow,
		editable: Editable{AsksDeposit: true, DepositPercent: 50, AssemblyDays: 3, SafetyMarginDays: 2, TimeZone: ZoneSaoPaulo},
		currency: defaultCurrency,
		version:  1,
	}, nil
}

// SettingsRecord is a store's settings as a repository stores them.
type SettingsRecord struct {
	Tenant   shared.TenantID
	Workflow WorkflowRef
	Editable Editable
	Currency string
	Version  int
}

// RestoreSettings rebuilds stored settings. It returns ErrInvalidSettings
// when the record breaks a rule stored settings always keep.
func RestoreSettings(r SettingsRecord) (*Settings, error) {
	if r.Tenant.IsZero() || r.Workflow.IsZero() || !currencyCode(r.Currency) || r.Version < 1 || r.Editable.Validate() != nil {
		return nil, fmt.Errorf("restore settings of %v: %w", r.Tenant, ErrInvalidSettings)
	}
	return &Settings{tenant: r.Tenant, workflow: r.Workflow, editable: r.Editable, currency: r.Currency, version: r.Version}, nil
}

func currencyCode(c string) bool {
	return len(c) == 3 && c[0] >= 'A' && c[0] <= 'Z' && c[1] >= 'A' && c[1] <= 'Z' && c[2] >= 'A' && c[2] <= 'Z'
}

// TenantID returns the store.
func (s *Settings) TenantID() shared.TenantID { return s.tenant }

// Workflow returns the status workflow new orders take.
func (s *Settings) Workflow() WorkflowRef { return s.workflow }

// Editable returns what the owner can change.
func (s *Settings) Editable() Editable { return s.editable }

// Currency returns the store's currency, fixed at BRL for now.
func (s *Settings) Currency() string { return s.currency }

// Version returns the version the settings were read at. A repository's
// update stores the next one, and only while the stored version is still
// this one.
func (s *Settings) Version() int { return s.version }

// Change replaces every editable setting with e, as the owner sends them
// all with the version they read. It returns a ValidationError when e is out
// of range and shared.ErrVersionConflict when expectedVersion is not the
// version read; either way nothing changes.
func (s *Settings) Change(e Editable, expectedVersion int) error {
	if err := e.Validate(); err != nil {
		return err
	}
	if expectedVersion != s.version {
		return shared.ErrVersionConflict
	}
	s.editable = e
	return nil
}

// ChooseWorkflow makes w the status workflow new orders take; orders already
// made keep theirs (ADR 0004). It returns ErrInvalidSettings for a zero
// reference and shared.ErrVersionConflict when expectedVersion is not the
// version read; either way nothing changes. Whether w exists is the use
// case's check.
func (s *Settings) ChooseWorkflow(w WorkflowRef, expectedVersion int) error {
	if w.IsZero() {
		return fmt.Errorf("choose workflow for %v: %w", s.tenant, ErrInvalidSettings)
	}
	if expectedVersion != s.version {
		return shared.ErrVersionConflict
	}
	s.workflow = w
	return nil
}
