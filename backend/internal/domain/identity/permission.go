package identity

import (
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Permission names one thing a staff role may do in its tenant. The values
// are part of the API contract: sessions list them so the web and Android
// apps can hide what the user cannot do. The backend stays the authority
// (docs/architecture.md section 5.4).
type Permission string

// Permissions. Each bounded context adds its own when it lands, with a row in
// the role table test.
const (
	PermOrderRead Permission = "order:read"
	// PermOrderWrite runs an order day to day: create it, change it before
	// any payment, advance it, move its items, record payments and send the
	// tracking link (ADR 0030).
	PermOrderWrite Permission = "order:write"
	// PermOrderManage covers what changes the deal with the client: cancel,
	// change the promised date, change an order after a payment (until it
	// enters assembling), and set a discount, a deposit percent or days other
	// than the store's (ADR 0030).
	PermOrderManage Permission = "order:manage"
	// PermOrderOverride is the owner's: release an order without the deposit
	// and void a wrong payment (ADR 0030; docs/architecture.md section 4.2).
	PermOrderOverride Permission = "order:override"
	// PermCustomerWrite edits customers on the customer screen. Creating
	// one inside a new order needs only PermOrderWrite (ADR 0030).
	PermCustomerWrite Permission = "customer:write"
	// PermCustomerDocument reads a customer's or an order's CPF or CNPJ
	// whole: Dono and Admin (ADR 0042). Every other role reads it masked;
	// nothing here grants a write, which stays customer:write.
	PermCustomerDocument Permission = "customer:document"
	PermPurchaseWrite    Permission = "purchase:write"
	PermReceivingWrite   Permission = "receiving:write"
	// PermCatalogRead lets every role read the catalog and the store's
	// suppliers. Costs and margins are not part of it: SeesCosts decides
	// those (ADR 0025).
	PermCatalogRead Permission = "catalog:read"
	// PermCatalogWrite covers the catalog and, in milestone 3, the suppliers
	// that source it (ADR 0025).
	PermCatalogWrite    Permission = "catalog:write"
	PermInventoryAdjust Permission = "inventory:adjust"
	PermProductionWrite Permission = "production:write"
	// PermProductionAssign chooses who makes a production job (Dono,
	// Admin). A Funcionário with PermProductionWrite may only take a job
	// with no responsável, or drop their own (ADR 0032).
	PermProductionAssign Permission = "production:assign"
	PermFinanceRead      Permission = "finance:read"
	PermMembersManage    Permission = "members:manage"
	PermPortalWrite      Permission = "portal:write"
	// PermSettingsRead lets every role read the store settings, because the
	// apps hide Produção and Estoque when the store turned them off.
	PermSettingsRead  Permission = "settings:read"
	PermSettingsWrite Permission = "settings:write"
	// PermAuditRead reads Atividade da loja, the store audit log (Dono and
	// Admin). Cost fields in it still follow SeesCosts (ADR 0034).
	PermAuditRead Permission = "audit:read"
	// PermPaymentAccount is the owner's alone: open and refresh the store's
	// Asaas account, choose who pays the installment cost, turn on automatic
	// anticipation and read the Taxa do Encomendo report (ADR 0039 section
	// 10).
	PermPaymentAccount Permission = "payment:account"
	// PermShippingConnect is the owner's alone: connect and disconnect the
	// store's Melhor Envio account, which lets Encomendo spend its balance
	// (ADR 0038).
	PermShippingConnect Permission = "shipping:connect"
	// PermShippingBuy buys and cancels Melhor Envio labels ("Comprar
	// etiqueta", "Cancelar etiqueta"): Dono and Admin (ADR 0038).
	PermShippingBuy Permission = "shipping:buy"
	// PermShippingFee reads and sets the store's "Remuneração por postagem":
	// Dono and Admin (ADR 0040). It grants no read or write of the sender or
	// anything else in Configurações, which stay settings:write. (An Admin
	// with audit:read still sees the sender's past changes in Atividade,
	// the document masked, ADR 0034; that comes from audit:read, not this.)
	PermShippingFee Permission = "shipping:fee"
	// PermAdsConnect is the owner's alone: "Conectar a Meta" and
	// "Desconectar", and the choice of the Page, the ad account and the
	// dataset, which let Encomendo spend on the store's own ad account
	// (ADR 0043).
	PermAdsConnect Permission = "ads:connect"
	// PermAdsManage creates, pauses, resumes and changes ads, creates
	// message templates and sends campaigns: Dono and Admin (ADR 0043).
	PermAdsManage Permission = "ads:manage"
	// PermAdsRead reads Anúncios, the Meta connection's state and the
	// campaigns' results: every staff role (ADR 0043). No token or secret
	// of the connection is ever part of what it reads.
	PermAdsRead Permission = "ads:read"
	// PermBillingManage is the owner's alone: Configurações › Plano, the
	// store's own subscription to Encomendo. It chooses and changes the
	// plan, cancels the subscription or keeps it, sets the Dados de
	// cobrança, and lists and pays Encomendo's invoices (ADR 0049 C14). It
	// is not payment:account, the store's own receiving account; reading the
	// plan's features needs only settings:read.
	PermBillingManage Permission = "billing:manage"
)

// grantsOf is the role → permission map of docs/architecture.md section
// 5.4: the owner does everything; admins run the store except finance,
// settings, the owner's own membership and the owner's order overrides
// (releasing without the deposit, voiding a payment); staff work orders,
// receiving and production; viewers only read, and never see costs or
// margins (that rule is a policy function in the contexts that hold costs,
// not a permission).
// Each list is sorted, and a new slice is built on every call so no caller
// can change the map.
func grantsOf(role shared.Role) []Permission {
	switch role {
	case shared.RoleOwner:
		return []Permission{
			PermAdsConnect, PermAdsManage, PermAdsRead,
			PermAuditRead, PermBillingManage, PermCatalogRead, PermCatalogWrite, PermCustomerDocument, PermCustomerWrite,
			PermFinanceRead, PermInventoryAdjust, PermMembersManage, PermOrderManage, PermOrderOverride, PermOrderRead, PermOrderWrite,
			PermPaymentAccount, PermPortalWrite, PermProductionAssign, PermProductionWrite, PermPurchaseWrite, PermReceivingWrite,
			PermSettingsRead, PermSettingsWrite, PermShippingBuy, PermShippingConnect, PermShippingFee,
		}
	case shared.RoleAdmin:
		return []Permission{
			PermAdsManage, PermAdsRead,
			PermAuditRead, PermCatalogRead, PermCatalogWrite, PermCustomerDocument, PermCustomerWrite, PermInventoryAdjust,
			PermMembersManage, PermOrderManage, PermOrderRead, PermOrderWrite, PermPortalWrite, PermProductionAssign,
			PermProductionWrite, PermPurchaseWrite, PermReceivingWrite, PermSettingsRead, PermShippingBuy, PermShippingFee,
		}
	case shared.RoleStaff:
		return []Permission{
			PermAdsRead, PermCatalogRead, PermOrderRead, PermOrderWrite, PermProductionWrite, PermReceivingWrite, PermSettingsRead,
		}
	case shared.RoleViewer:
		return []Permission{PermAdsRead, PermCatalogRead, PermOrderRead, PermSettingsRead}
	default:
		return nil
	}
}

// Allows reports whether role grants perm. Unknown roles and permissions
// grant nothing.
func Allows(role shared.Role, perm Permission) bool {
	return slices.Contains(grantsOf(role), perm)
}

// PermissionsOf returns the permissions role grants, sorted, as a new slice
// the caller may keep or change. It returns nil for an unknown role.
func PermissionsOf(role shared.Role) []Permission {
	return grantsOf(role)
}

// SeesCosts reports whether role may see costs and margins: item and
// supplier costs, kit costs and every margin computed from them. Only the
// owner may (ADR 0025; docs/product/design-document.md, Screens). It is a
// policy, not a permission, because it changes which fields a view
// carries rather than which calls a role may make: views built for any
// other role leave those fields out, and a write that sends a cost from any
// other role is refused.
func SeesCosts(role shared.Role) bool {
	return role == shared.RoleOwner
}

// SeesDocument reports whether role reads a client's CPF or CNPJ whole
// (PermCustomerDocument: Dono and Admin, ADR 0042). Every other role's view
// carries only the masked form.
func SeesDocument(role shared.Role) bool {
	return Allows(role, PermCustomerDocument)
}

// AllPermissions returns every permission, sorted. The owner holds them all.
func AllPermissions() []Permission {
	return grantsOf(shared.RoleOwner)
}
