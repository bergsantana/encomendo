package audit

import (
	"encoding/json"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Area is the part of the admin an entry belongs to. The values are part of
// the API contract (AuditArea).
type Area string

// The areas, in the order of the Atividade filter.
const (
	AreaOrders     Area = "pedidos"
	AreaCustomers  Area = "clientes" //nolint:misspell // a pt-BR area key of the API contract (AuditArea), not English
	AreaCatalog    Area = "catalogo"
	AreaSuppliers  Area = "fornecedores"
	AreaPurchasing Area = "compras"
	AreaStock      Area = "estoque"
	AreaProduction Area = "producao"
	AreaStorefront Area = "pagina_da_loja"
	AreaTeam       Area = "equipe"
	AreaSettings   Area = "configuracoes"
	// AreaAds is Anúncios (ADR 0043).
	AreaAds Area = "anuncios"
)

// Areas returns every area, in the order of the Atividade filter.
func Areas() []Area {
	return []Area{AreaOrders, AreaCustomers, AreaCatalog, AreaSuppliers, AreaPurchasing,
		AreaStock, AreaProduction, AreaStorefront, AreaAds, AreaTeam, AreaSettings}
}

// Valid reports whether a is a known area.
func (a Area) Valid() bool {
	for _, known := range Areas() {
		if a == known {
			return true
		}
	}
	return false
}

// ActorKind says who acted, as audit_row() records it from the scope.
type ActorKind string

// The actor kinds (0023).
const (
	ActorMember    ActorKind = "member"    // a staff user
	ActorSystem    ActorKind = "system"    // the worker, "O sistema"
	ActorStore     ActorKind = "store"     // the store page
	ActorClient    ActorKind = "client"    // a client account
	ActorAnonymous ActorKind = "anonymous" // no one signed in: an invitation accepted, a store created at sign-up
)

// Valid reports whether k is a known actor kind.
func (k ActorKind) Valid() bool {
	switch k {
	case ActorMember, ActorSystem, ActorStore, ActorClient, ActorAnonymous:
		return true
	}
	return false
}

// RowAction is what happened to one row.
type RowAction string

// The row actions, as audit_row() writes them.
const (
	RowInsert RowAction = "insert"
	RowUpdate RowAction = "update"
	RowDelete RowAction = "delete"
)

// Action is what an entry did to its subject.
type Action string

// The entry actions: the subject's own row was inserted, changed (or only
// its children changed) or deleted.
const (
	ActionCreated Action = "created"
	ActionChanged Action = "changed"
	ActionDeleted Action = "deleted"
)

// FieldKind says how a value is shown. The values are part of the API
// contract (AuditChange.kind).
type FieldKind string

// The field kinds. The contract also has "list", which no field uses yet.
const (
	KindText     FieldKind = "text"
	KindMoney    FieldKind = "money"    // integer cents, with the row's currency
	KindDate     FieldKind = "date"     // a civil date, yyyy-mm-dd
	KindDateTime FieldKind = "datetime" // an instant
	KindNumber   FieldKind = "number"
	KindBool     FieldKind = "bool"
	// KindPercent is a percent in basis points, hundredths of a percent:
	// 1250 is 12,5% (the "Remuneração por postagem", ADR 0040).
	KindPercent FieldKind = "percent"
)

// SubjectKind is what an entry is about. The values are part of the API
// contract (AuditSubjectKind); the screen gives each its fixed article.
type SubjectKind string

// The subject kinds.
const (
	SubjectMembership       SubjectKind = "membership"
	SubjectInvitation       SubjectKind = "invitation"
	SubjectSettings         SubjectKind = "settings"
	SubjectCategory         SubjectKind = "category"
	SubjectAttribute        SubjectKind = "attribute"
	SubjectItem             SubjectKind = "item"
	SubjectKit              SubjectKind = "kit"
	SubjectSupplier         SubjectKind = "supplier"
	SubjectCustomer         SubjectKind = "customer"
	SubjectOrder            SubjectKind = "order"
	SubjectSupplierOrder    SubjectKind = "supplier_order"
	SubjectPurchaseLine     SubjectKind = "purchase_line"
	SubjectStockItem        SubjectKind = "stock_item"
	SubjectProductionJob    SubjectKind = "production_job"
	SubjectProductionStages SubjectKind = "production_stages"
	SubjectStorefront       SubjectKind = "storefront"
	SubjectAd               SubjectKind = "ad"
	// SubjectLead is an Interessado (ADR 0043, phase 3).
	SubjectLead SubjectKind = "lead"
	// SubjectMessageTemplate is a modelo de mensagem, SubjectCampaign a
	// Campanha de WhatsApp and SubjectNewsConsent an aceite de novidades,
	// which never names its number (ADR 0043, phase 5).
	SubjectMessageTemplate SubjectKind = "message_template"
	SubjectCampaign        SubjectKind = "campaign"
	SubjectNewsConsent     SubjectKind = "news_consent"
	// SubjectPaymentAccount is the store's Asaas account, "a conta do
	// Asaas": opened, changed, and deleted when the owner unlinks it, which
	// the screen reads "Conta do Asaas desvinculada" (ADR 0047).
	SubjectPaymentAccount SubjectKind = "payment_account"
)

// Row is one audit_log row as the repository reads it. Old is absent on an
// insert and New on a delete.
type Row struct {
	Tenant    shared.TenantID // the store the row belongs to
	ID        int64
	Xact      uint64 // 0 for rows written before 0023: such a row is its own entry
	At        time.Time
	Table     string
	Action    RowAction
	Actor     shared.UserID // zero unless ActorKind is member
	ActorKind ActorKind
	Old, New  map[string]json.RawMessage
}

// Viewer is who reads the log, as far as the log cares.
type Viewer struct {
	// Store is the reader's store. A row of any other store is dropped:
	// one transaction can write under several stores (a client deleting
	// their account), and RLS is not the only guard (ADR 0034).
	Store shared.TenantID
	// SeesCosts is identity.SeesCosts of the reader's role: only the owner.
	SeesCosts bool
}

// Subject is what an entry is about. ID is empty for a store-wide subject
// (the settings, the store page, the production stages); Label is empty
// when the rows do not carry it, and the app looks it up.
type Subject struct {
	Kind  SubjectKind
	ID    string
	Label string
}

// Change is one field of one row that an entry shows. From is absent on an
// insert and To on a delete; a JSON null is an empty value. Values are
// already what the screen shows: codes are their pt-BR names, money is
// integer cents in Currency.
type Change struct {
	Table    string
	Row      RowAction
	Part     string // for a child row, whose it is ("Item Banco de couro"); empty for the subject's own row
	Field    string // a stable key: the column
	Label    string
	Kind     FieldKind
	From, To json.RawMessage
	Currency string // with KindMoney
}

// Entry is one write as a person reads it: the changes one transaction made
// to one subject.
type Entry struct {
	Xact      uint64 // 0 for a row written before 0023
	FirstRow  int64  // the lowest row id of the entry; with Xact, what the app seals into an opaque id
	At        time.Time
	Actor     shared.UserID
	ActorKind ActorKind
	Action    Action
	Area      Area
	Subject   Subject
	Changes   []Change
}
