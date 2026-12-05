package audit

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// RowData is one row's columns as audit_row() stored them (to_jsonb of the
// row, without its *_hash columns).
type RowData = map[string]json.RawMessage

// Field is one column that may be shown.
type Field struct {
	Column string
	Label  string // pt-BR, no niche word; "{Montagem}" is the store's assembly word
	Kind   FieldKind
	Cost   bool              // a cost or price-paid column, shown only to a reader who SeesCosts
	Values map[string]string // for a coded column, each code's pt-BR name; a code not listed is shown as stored
	Null   string            // what a NULL stands for in an update ("Padrão"); empty shows it as no value
	// Opaque, when set, never shows the value: the column holds a document
	// or a storage key that means nothing to a reader (ADR 0037). A change
	// shows its words instead.
	Opaque *Opaque
}

// Opaque are the words of a column whose value is never shown: Set for a
// value where there was none (or on an insert or a delete), Changed for a
// value that replaced another. Null words the absence, as for any field.
type Opaque struct {
	Set     string
	Changed string
}

// Parent names the subject a child row belongs to.
type Parent struct {
	Column string
	Kind   SubjectKind
}

// Table says how one audited table is explained.
//
// A row whose Parents name a subject (the first column that is not null
// wins) is a child of that subject, such as a payment of its order. A row
// with no parent, or of a table with none, is its own subject: Subject,
// with its id in IDColumn ("" for a store-wide subject such as the
// settings).
type Table struct {
	Name     string
	Area     Area
	Subject  SubjectKind
	IDColumn string
	Parents  []Parent
	// Label names the subject from its own row; nil when the rows do not
	// carry it, and the app looks it up. It never reads a cost column.
	Label func(RowData) string
	// Part says whose a child row is ("Item Banco de couro"); nil for none.
	// It never reads a cost column.
	Part           func(RowData) string
	CurrencyColumn string // the column with the money fields' currency
	Fields         []Field
}

// Catalogue returns every audited table (0006, 0008, 0012, 0013, 0020, 0023,
// 0029, 0030, 0031 and the later ones each table names, up to 0045). A
// migration test compares it with the tables that have an audit trigger,
// and every column whose name holds "cost", "paid" or "margin" with the
// fields flagged Cost.
func Catalogue() []Table {
	var out []Table
	for _, group := range [][]Table{
		teamTables(), {settingsTable(), paymentAccountTable()}, catalogTables(), supplierTables(), customerTables(),
		orderTables(), purchasingTables(), stockTables(), productionTables(), {storefrontTable()}, shippingTables(),
		{metaConnectionTable(), adTable(), adsSettingsTable(), leadTable(), adSourceTable()},
		campaignTables(), billingTables(),
	} {
		out = append(out, group...)
	}
	return out
}

// metaConnectionTable is "Conectar a Meta" (ADR 0043): the state and what
// the Dono picked, by name. Who connected is the entry's actor. The token and
// its key never reach the log (audit_row); the Meta ids stay in the row but
// are never shown.
func metaConnectionTable() Table {
	return Table{Name: "meta_connections", Area: AreaSettings, Subject: SubjectSettings, Fields: []Field{
		{Column: "state", Label: "Meta", Kind: KindText, Values: map[string]string{
			"choosing": "Escolhendo a página e a conta", "connected": "Conectada", "needs_reconnect": "Precisa reconectar",
		}},
		{Column: "page_name", Label: "Página do Facebook", Kind: KindText},
		{Column: "ad_account_name", Label: "Conta de anúncios", Kind: KindText},
		{Column: "dataset_name", Label: "Conjunto de dados", Kind: KindText},
	}}
}

// adTable is Anúncios (ADR 0043, phase 2): an ad made, sent, paused,
// resumed, ended, rejected or flagged, and its budget, named by its own
// label. Meta's ids, the worker's results and the budget change times are
// not entries (0035).
func adTable() Table {
	return Table{Name: "ads", Area: AreaAds, Subject: SubjectAd, IDColumn: "id", Label: text("name"), CurrencyColumn: "currency",
		Fields: []Field{
			{Column: "name", Label: "Nome", Kind: KindText},
			{Column: "status", Label: "Situação", Kind: KindText, Values: map[string]string{
				"draft": "Rascunho", "in_review": "Em análise", "active": "Ativo", "paused": "Pausado",
				"ended": "Encerrado", "rejected": "Recusado",
			}},
			{Column: "daily_budget_cents", Label: "Orçamento por dia", Kind: KindMoney},
			{Column: "rejection_reason", Label: "Motivo da recusa", Kind: KindText},
			{Column: "issue", Label: "Aviso da Meta", Kind: KindText, Values: map[string]string{
				"billing": "Forma de pagamento", "account_disabled": "Conta de anúncios desativada",
			}, Null: "Nenhum"},
			// The system's pause (ADR 0049 section 9, 0047): an ad in review
			// changes only here, so the entry says why.
			{Column: "paused_for", Label: "Pausado pelo sistema", Kind: KindText, Values: map[string]string{
				"plan": "O plano não inclui anúncios", "store_suspended": "Loja suspensa",
			}, Null: "Não"},
		}}
}

// adsSettingsTable is Configurações › Anúncios › Privacidade (ADR 0043,
// phase 3): the store's own privacy link, or Encomendo's notice.
func adsSettingsTable() Table {
	return Table{Name: "ads_settings", Area: AreaSettings, Subject: SubjectSettings, Fields: []Field{
		{Column: "privacy_url", Label: "Link da política de privacidade", Kind: KindText, Null: "Aviso do Encomendo"},
	}}
}

// leadTable is Interessados (ADR 0043, phase 3): a lead added, moved or
// erased. The person's name, WhatsApp and e-mail never reach the log
// (audit_row leaves them out, 0037), so the entry has no label of its own
// and the screen shows the kind's word; the history of the lead itself is
// its lead_entries, which are not audited. The daily erasure is one entry per
// lead, by "O sistema", with no data.
func leadTable() Table {
	return Table{Name: "leads", Area: AreaAds, Subject: SubjectLead, IDColumn: "id", Fields: []Field{
		{Column: "source_kind", Label: "Origem", Kind: KindText, Values: map[string]string{
			"meta_form": "Formulário da Meta", "staff": "Cadastrado pela equipe",
		}},
		{Column: "status", Label: "Situação", Kind: KindText, Values: map[string]string{
			"new": "Novo", "talking": "Em conversa", "converted": "Virou pedido", "lost": "Perdido",
		}},
		{Column: "anonymized_at", Label: "Dados do interessado", Kind: KindText, Opaque: &Opaque{Set: "apagados", Changed: "apagados"}},
	}}
}

// adSourceTable is an order's Meta ad and measuring consent (ADR 0043,
// phase 4), a child of its order. The click id and the WhatsApp never reach
// the log (audit_row leaves them out, 0038).
func adSourceTable() Table {
	return Table{Name: "order_ad_sources", Area: AreaOrders, Subject: SubjectOrder, Parents: []Parent{{"order_id", SubjectOrder}},
		Fields: []Field{
			{Column: "via", Label: "Origem", Kind: KindText, Values: map[string]string{
				"store_page": "Página da loja", "lead_form": "Formulário do anúncio",
			}},
			{Column: "consent_at", Label: "Medição aceita em", Kind: KindDateTime},
			{Column: "match_expires_at", Label: "Dados de medição até", Kind: KindDateTime},
			{Column: "stopped_at", Label: "Medição parada em", Kind: KindDateTime},
		}}
}

// campaignTables are Campanhas de WhatsApp (ADR 0043, phase 5). The token
// never reaches the log (audit_row drops *_ciphertext and *_key_id), nor an
// aceite's number (0039), so an aceite has no label and the screen shows the
// kind's word. Meta's ids stay in the rows but are never shown; the
// recipients are not audited.
func campaignTables() []Table {
	return []Table{
		{Name: "whatsapp_accounts", Area: AreaSettings, Subject: SubjectSettings, Fields: []Field{
			{Column: "state", Label: "WhatsApp para campanhas", Kind: KindText, Values: map[string]string{
				"connected": "Conectado", "needs_reconnect": "Precisa reconectar",
			}},
			{Column: "display_name", Label: "Nome exibido", Kind: KindText},
			{Column: "coexistence", Label: "Também no WhatsApp Business", Kind: KindBool},
		}},
		{Name: "consents", Area: AreaAds, Subject: SubjectNewsConsent, IDColumn: "id", Fields: []Field{
			{Column: "source", Label: "Aceite dado por", Kind: KindText, Values: map[string]string{
				"finalizar": "Pedido na página da loja", "staff": "Equipe", "lead_form": "Formulário da Meta",
			}},
			{Column: "close_source", Label: "Fim do aceite", Kind: KindText, Values: map[string]string{
				"reply_stop": "Respondeu Parar", "staff": "Equipe", "whatsapp_stop": "Parou as ofertas no WhatsApp",
				"erased": "Dados apagados",
			}, Null: "Aberto"},
		}},
		{Name: "message_templates", Area: AreaAds, Subject: SubjectMessageTemplate, IDColumn: "id", Label: text("name"),
			Fields: []Field{
				{Column: "name", Label: "Nome", Kind: KindText},
				{Column: "status", Label: "Situação", Kind: KindText, Values: map[string]string{
					"pending": "Em análise", "approved": "Aprovado", "rejected": "Recusado", "paused": "Pausado",
					"disabled": "Desativado",
				}},
				{Column: "rejection_reason", Label: "Motivo da Meta", Kind: KindText},
				{Column: "deleted_at", Label: "Modelo", Kind: KindText, Opaque: &Opaque{Set: "excluído", Changed: "excluído"}},
			}},
		{Name: "campaigns", Area: AreaAds, Subject: SubjectCampaign, IDColumn: "id", Label: text("name"), CurrencyColumn: "currency",
			Fields: []Field{
				{Column: "name", Label: "Nome", Kind: KindText},
				{Column: "status", Label: "Situação", Kind: KindText, Values: map[string]string{
					"draft": "Rascunho", "sending": "Enviando", "sent": "Enviada", "cancelled": "Cancelada",
				}},
				{Column: "rate_cents", Label: "Custo estimado por mensagem", Kind: KindMoney},
				{Column: "issue", Label: "Envio parado", Kind: KindText, Values: map[string]string{
					"whatsapp_reconnect": "Reconectar o WhatsApp", "billing": "Forma de pagamento",
					"template_paused": "Modelo pausado",
				}, Null: "Nenhum"},
				{Column: "cancel_reason", Label: "Motivo do cancelamento", Kind: KindText, Values: map[string]string{
					"staff": "Pela equipe", "whatsapp_disconnected": "WhatsApp desconectado",
					"template_disabled": "Modelo desativado pela Meta", "stalled": "Parada há mais de 30 dias",
					"plan": "O plano não inclui campanhas", "store_suspended": "Loja suspensa",
				}},
			}},
	}
}

// tableNamed returns the catalogue entry of a table, and false when the
// table is not audited or not explained.
func tableNamed(name string) (Table, bool) {
	for _, t := range Catalogue() {
		if t.Name == name {
			return t, true
		}
	}
	return Table{}, false
}

var roles = map[string]string{"owner": "Dono", "admin": "Admin", "staff": "Funcionário", "viewer": "Visualizador"}

func teamTables() []Table {
	return []Table{
		{Name: "memberships", Area: AreaTeam, Subject: SubjectMembership, IDColumn: "user_id", Fields: []Field{
			{Column: "role", Label: "Papel", Kind: KindText, Values: roles},
			{Column: "notify_store_orders", Label: "Avisos por e-mail", Kind: KindBool},
			{Column: "notify_new_leads", Label: "Avisos de novos interessados", Kind: KindBool},
		}},
		{Name: "invitations", Area: AreaTeam, Subject: SubjectInvitation, IDColumn: "id", Label: text("email"), Fields: []Field{
			{Column: "email", Label: "E-mail", Kind: KindText},
			{Column: "role", Label: "Papel", Kind: KindText, Values: roles},
			{Column: "expires_at", Label: "Vale até", Kind: KindDateTime},
			{Column: "accepted_at", Label: "Aceito em", Kind: KindDateTime},
			{Column: "revoked_at", Label: "Cancelado em", Kind: KindDateTime},
		}},
	}
}

func settingsTable() Table {
	return Table{Name: "tenant_settings", Area: AreaSettings, Subject: SubjectSettings, Fields: []Field{
		{Column: "asks_deposit", Label: "Pedir sinal", Kind: KindBool}, // ADR 0039
		// pays_at_checkout (ADR 0046) was dropped by 0044 (ADR 0048): the label
		// explains the entries written before it, as the audit log keeps them.
		{Column: "pays_at_checkout", Label: "Pagar ao fazer o pedido", Kind: KindBool},
		{Column: "deposit_percent", Label: "Sinal (%)", Kind: KindNumber},
		{Column: "assembly_days", Label: "Dias de {Montagem}", Kind: KindNumber},
		{Column: "safety_margin_days", Label: "Margem de segurança (dias)", Kind: KindNumber},
		{Column: "purchase_before_deposit", Label: "Liberar compras antes do sinal", Kind: KindBool},
		{Column: "stock_enabled", Label: "Usar Estoque", Kind: KindBool},
		{Column: "production_enabled", Label: "Usar Produção própria", Kind: KindBool},
		{Column: "weekly_capacity", Label: "Capacidade por semana", Kind: KindNumber},
		{Column: "whatsapp_phone", Label: "WhatsApp da loja", Kind: KindText},
		{Column: "time_zone", Label: "Fuso horário", Kind: KindText, Values: map[string]string{
			"America/Sao_Paulo": "Horário de Brasília", "America/Manaus": "Horário do Amazonas (Manaus)",
			"America/Rio_Branco": "Horário do Acre (Rio Branco)", "America/Noronha": "Horário de Fernando de Noronha",
		}},
	}}
}

// paymentAccountTable is the store's Asaas account, "Conta de recebimento"
// (ADR 0039), in the settings area with a subject of its own (ADR 0047), so
// its delete reads "Conta do Asaas desvinculada". Its Asaas ids, key id and
// webhook reference are never shown, and audit_row never stores its key or
// token. installment_cost says who pays the installments, not a cost, but
// every column named so is flagged Cost; the setting is the owner's anyway.
// anticipation_payer, who pays anticipation (ADR 0048 choice H), is the
// owner's the same way, so it is flagged Cost too.
func paymentAccountTable() Table {
	return Table{Name: "payment_accounts", Area: AreaSettings, Subject: SubjectPaymentAccount, Fields: []Field{
		{Column: "state", Label: "Conta de recebimento", Kind: KindText, Values: map[string]string{
			"awaiting_documents": "Envie os documentos", "under_review": "Em análise", "approved": "Aprovada",
			"rejected": "Recusada",
		}},
		{Column: "state_reason", Label: "Motivo", Kind: KindText},
		{Column: "anticipation", Label: "Antecipação automática do cartão", Kind: KindBool},
		{Column: "installment_cost", Label: "Juros do parcelamento", Kind: KindText, Cost: true, Values: map[string]string{
			"store": "A loja paga", "client": "O cliente paga",
		}},
		{Column: "anticipation_payer", Label: "Taxa de antecipação", Kind: KindText, Cost: true, Values: map[string]string{
			"store": "A loja paga", "client": "O cliente paga",
		}},
		{Column: "terms_version", Label: "Versão dos termos", Kind: KindText},
		{Column: "terms_accepted_at", Label: "Termos aceitos em", Kind: KindDateTime},
	}}
}

var sourcingModes = map[string]string{"to_order": "Sob encomenda", "stock": "Estoque", "in_house": "Produção própria"}

func catalogTables() []Table {
	return []Table{
		{Name: "categories", Area: AreaCatalog, Subject: SubjectCategory, IDColumn: "id", Label: text("name"), Fields: []Field{
			{Column: "name", Label: "Nome", Kind: KindText},
			{Column: "position", Label: "Posição", Kind: KindNumber},
		}},
		{Name: "attributes", Area: AreaCatalog, Subject: SubjectAttribute, IDColumn: "id", Label: text("name"), Fields: []Field{
			{Column: "name", Label: "Nome", Kind: KindText},
			{Column: "position", Label: "Posição", Kind: KindNumber},
		}},
		{Name: "items", Area: AreaCatalog, Subject: SubjectItem, IDColumn: "id", Label: text("name"), CurrencyColumn: "currency", Fields: []Field{
			{Column: "name", Label: "Nome", Kind: KindText},
			{Column: "description", Label: "Descrição", Kind: KindText},
			{Column: "sourcing_mode", Label: "Origem", Kind: KindText, Values: sourcingModes},
			{Column: "price_cents", Label: "Preço", Kind: KindMoney},
			{Column: "price_on_request", Label: "Preço sob consulta", Kind: KindBool}, // ADR 0037; price_cents is null while it is on
			{Column: "production_days", Label: "Dias de produção", Kind: KindNumber},
			{Column: "asks_deposit", Label: "Pede sinal", Kind: KindBool}, // ADR 0039
			{Column: "published", Label: "No portal", Kind: KindBool},
			{Column: "archived_at", Label: "Arquivado em", Kind: KindDateTime},
			{Column: "package_weight_g", Label: "Peso (g)", Kind: KindNumber}, // "Peso e medidas", ADR 0038
			{Column: "package_height_cm", Label: "Altura (cm)", Kind: KindNumber},
			{Column: "package_width_cm", Label: "Largura (cm)", Kind: KindNumber},
			{Column: "package_length_cm", Label: "Comprimento (cm)", Kind: KindNumber},
		}},
		{Name: "item_costs", Area: AreaCatalog, Subject: SubjectItem, Parents: []Parent{{"item_id", SubjectItem}},
			Part: fixed("Custo de produção"), CurrencyColumn: "currency", Fields: []Field{
				{Column: "cost_cents", Label: "Custo de produção", Kind: KindMoney, Cost: true},
			}},
		{Name: "kits", Area: AreaCatalog, Subject: SubjectKit, IDColumn: "id", Label: text("name"), CurrencyColumn: "currency", Fields: []Field{
			{Column: "name", Label: "Nome", Kind: KindText},
			{Column: "description", Label: "Descrição", Kind: KindText},
			{Column: "price_cents", Label: "Preço", Kind: KindMoney},
			{Column: "price_on_request", Label: "Preço sob consulta", Kind: KindBool}, // ADR 0037
			{Column: "swap_discount", Label: "Na troca", Kind: KindText, Values: map[string]string{"keep": "Manter o desconto", "lose": "Cobrar a soma avulsa"}},
			{Column: "assembly_days", Label: "Dias de {Montagem}", Kind: KindNumber},
			{Column: "safety_margin_days", Label: "Margem de segurança (dias)", Kind: KindNumber},
			{Column: "published", Label: "No portal", Kind: KindBool},
			{Column: "archived_at", Label: "Arquivado em", Kind: KindDateTime},
			{Column: "package_weight_g", Label: "Peso (g)", Kind: KindNumber}, // the kit's own box, ADR 0038
			{Column: "package_height_cm", Label: "Altura (cm)", Kind: KindNumber},
			{Column: "package_width_cm", Label: "Largura (cm)", Kind: KindNumber},
			{Column: "package_length_cm", Label: "Comprimento (cm)", Kind: KindNumber},
		}},
	}
}

func supplierTables() []Table {
	return []Table{
		{Name: "suppliers", Area: AreaSuppliers, Subject: SubjectSupplier, IDColumn: "id", Label: text("name"), Fields: []Field{
			{Column: "name", Label: "Nome", Kind: KindText},
			{Column: "whatsapp_phone", Label: "WhatsApp", Kind: KindText},
		}},
		{Name: "supplier_items", Area: AreaCatalog, Subject: SubjectItem, Parents: []Parent{{"item_id", SubjectItem}},
			Part:           coded("role", map[string]string{"main": "Fornecedor principal", "backup": "Fornecedor reserva"}),
			CurrencyColumn: "currency", Fields: []Field{
				{Column: "lead_days", Label: "Prazo do fornecedor (dias)", Kind: KindNumber},
				{Column: "cost_cents", Label: "Custo", Kind: KindMoney, Cost: true},
			}},
	}
}

func customerTables() []Table {
	return []Table{
		{Name: "customers", Area: AreaCustomers, Subject: SubjectCustomer, IDColumn: "id", Label: text("name"), Fields: []Field{
			{Column: "name", Label: "Nome", Kind: KindText},
			{Column: "whatsapp_phone", Label: "WhatsApp", Kind: KindText},
			{Column: "email", Label: "E-mail", Kind: KindText},
			{Column: "notes", Label: "Observações", Kind: KindText},
			// The client's CPF or CNPJ (ADR 0042): the entry says it was given
			// or changed, never which, for every role. It reads the date the
			// repository stamps on a change; audit_row drops the sealed bytes
			// and the key id, and no column holds the document in the clear.
			{Column: "document_set_at", Label: "CPF ou CNPJ", Kind: KindText, Opaque: &Opaque{Set: "informado", Changed: "alterado"}},
		}},
		{Name: "customer_addresses", Area: AreaCustomers, Subject: SubjectCustomer, Parents: []Parent{{"customer_id", SubjectCustomer}},
			Part: prefixed("Endereço", "label"), Fields: []Field{
				{Column: "label", Label: "Nome do endereço", Kind: KindText},
				{Column: "cep", Label: "CEP", Kind: KindText},
				{Column: "street", Label: "Rua", Kind: KindText},
				{Column: "number", Label: "Número", Kind: KindText},
				{Column: "complement", Label: "Complemento", Kind: KindText},
				{Column: "district", Label: "Bairro", Kind: KindText},
				{Column: "city", Label: "Cidade", Kind: KindText},
				{Column: "state", Label: "UF", Kind: KindText},
			}},
	}
}

var itemStatuses = map[string]string{
	"to_buy": "A comprar", "sent_to_supplier": "Enviado ao fornecedor", "in_transit": "A caminho",
	"received": "Recebido", "reserved": "Reservado do estoque", "planned": "Na fila",
	"in_production": "Em produção", "ready": "Pronto", "installed": "Instalado",
}

// G101 reads "credito" as a credential; these are the payment method codes
// of the API contract.
var paymentMethods = map[string]string{ //nolint:gosec // see above
	"pix": "Pix", "dinheiro": "Dinheiro", "cartao_credito": "Cartão de crédito",
	"cartao_debito": "Cartão de débito", "transferencia": "Transferência", "outro": "Outro",
}

func orderTables() []Table {
	return []Table{
		{Name: "orders", Area: AreaOrders, Subject: SubjectOrder, IDColumn: "id", Label: numbered("P-", "number"), CurrencyColumn: "currency", Fields: []Field{
			{Column: "delivery_date", Label: "Entrega prevista", Kind: KindDate},
			{Column: "deposit_percent", Label: "Sinal (%)", Kind: KindNumber},
			{Column: "deposit_confirmed_cents", Label: "Sinal confirmado", Kind: KindMoney},
			{Column: "release_date", Label: "Liberado em", Kind: KindDate},
			{Column: "assembly_days", Label: "Dias de {Montagem}", Kind: KindNumber},
			{Column: "safety_margin_days", Label: "Margem de segurança (dias)", Kind: KindNumber},
			{Column: "subtotal_cents", Label: "Subtotal", Kind: KindMoney},
			{Column: "freight_cents", Label: "Frete", Kind: KindMoney},
			{Column: "discount_cents", Label: "Desconto", Kind: KindMoney},
			{Column: "handover", Label: "Entrega ou retirada", Kind: KindText, Values: map[string]string{"delivery": "Entrega", "pickup": "Retirada"}},
			{Column: "handed_over_at", Label: "Entregue em", Kind: KindDateTime},
			{Column: "cancelled_at", Label: "Cancelado em", Kind: KindDateTime},
			{Column: "cancel_reason", Label: "Motivo do cancelamento", Kind: KindText},
			// The frete's quoted option (ADR 0038). The carrier's service
			// name and price are not a cost: the client pays them.
			{Column: "shipping_service_name", Label: "Frete por", Kind: KindText},
			{Column: "shipping_price_cents", Label: "Frete cotado", Kind: KindMoney},
			// The "Remuneração por postagem" inside it is the store's pay,
			// internal like a cost (ADR 0040): the owner's only.
			{Column: "shipping_fee_cents", Label: "Remuneração por postagem", Kind: KindMoney, Cost: true},
			{Column: "carrier_posted_at", Label: "Postado pela transportadora", Kind: KindDateTime},
			{Column: "carrier_delivered_at", Label: "Entregue pela transportadora", Kind: KindDateTime},
			// "Pagar ao fazer o pedido" (ADR 0046): the term, its deadline and
			// what became of a payment made after the system's cancel.
			{Column: "checkout_state", Label: "Pagamento ao fazer o pedido", Kind: KindText, Values: map[string]string{
				"awaiting": "Aguardando pagamento", "paid": "Pago", "released": "Liberado sem o pagamento", "expired": "Cancelado: não foi pago",
			}},
			{Column: "checkout_expires_at", Label: "Pagar até", Kind: KindDateTime},
			{Column: "checkout_late_payment", Label: "Pagamento depois do cancelamento", Kind: KindText, Values: map[string]string{
				"refunding": "Em devolução pelo Asaas", "refunded": "Devolvido", "to_refund": "A devolver",
			}},
			// The order's own CPF or CNPJ (ADR 0042), written once with it:
			// its kind says one was given, and is never shown.
			{Column: "document_kind", Label: "CPF ou CNPJ", Kind: KindText, Opaque: &Opaque{Set: "informado", Changed: "alterado"}},
		}},
		{Name: "order_lines", Area: AreaOrders, Subject: SubjectOrder, Parents: []Parent{{"order_id", SubjectOrder}},
			Part: lineName, Fields: []Field{
				{Column: "price_cents", Label: "Preço", Kind: KindMoney},
			}},
		{Name: "order_items", Area: AreaOrders, Subject: SubjectOrder, Parents: []Parent{{"order_id", SubjectOrder}},
			Part: itemName, Fields: []Field{
				{Column: "quantity", Label: "Quantidade", Kind: KindNumber},
				{Column: "status", Label: "Situação", Kind: KindText, Values: itemStatuses},
				{Column: "check_result", Label: "Conferência", Kind: KindText, Values: map[string]string{"ok": "Tudo certo", "defective": "Com defeito"}},
				{Column: "expected_date", Label: "Previsto", Kind: KindDate},
				{Column: "arrived_on", Label: "Chegou em", Kind: KindDate},
			}},
		{Name: "payments", Area: AreaOrders, Subject: SubjectOrder, Parents: []Parent{{"order_id", SubjectOrder}},
			Part: paymentName, CurrencyColumn: "currency", Fields: []Field{
				{Column: "kind", Label: "Tipo", Kind: KindText, Values: map[string]string{"deposit": "Sinal", "balance": "Saldo"}},
				{Column: "amount_cents", Label: "Valor", Kind: KindMoney},
				{Column: "method", Label: "Forma", Kind: KindText, Values: paymentMethods},
				// The client's "Acréscimo do cartão" (ADR 0039); flagged as every
				// column named a cost is.
				{Column: "card_cost_cents", Label: "Acréscimo do cartão", Kind: KindMoney, Cost: true},
				{Column: "refunded_cents", Label: "Devolvido", Kind: KindMoney},
				{Column: "voided_at", Label: "Anulado em", Kind: KindDateTime},
				{Column: "void_reason", Label: "Motivo da anulação", Kind: KindText},
			}},
		// A Cobrança (ADR 0039). Its attempts are not audited: the Taxa do
		// Encomendo on them is the owner's.
		{Name: "charges", Area: AreaOrders, Subject: SubjectOrder, Parents: []Parent{{"order_id", SubjectOrder}},
			Part: chargeName, CurrencyColumn: "currency", Fields: []Field{
				{Column: "kind", Label: "Tipo", Kind: KindText, Values: map[string]string{"deposit": "Sinal", "balance": "Saldo"}},
				{Column: "amount_cents", Label: "Valor", Kind: KindMoney},
				{Column: "origin", Label: "Origem", Kind: KindText, Values: map[string]string{"store_page": "Página da loja", "staff": "Equipe"}},
				{Column: "state", Label: "Situação", Kind: KindText, Values: chargeStates},
				{Column: "expires_at", Label: "Vale até", Kind: KindDateTime},
			}},
	}
}

var chargeStates = map[string]string{
	"open": "Aberta", "paid": "Paga", "expired": "Expirada", "cancelled": "Cancelada", "refunded": "Devolvida",
	"contested": "Contestada", "to_refund": "A devolver",
}

var lineStatuses = map[string]string{
	"pending": "A comprar", "sent": "Enviado", "in_transit": "A caminho",
	"received": "Recebido", "defective": "Com defeito", "cancelled": "Cancelado",
}

func purchasingTables() []Table {
	return []Table{
		{Name: "supplier_orders", Area: AreaPurchasing, Subject: SubjectSupplierOrder, IDColumn: "id", Label: numbered("C-", "number"), Fields: []Field{
			{Column: "supplier_name", Label: "Fornecedor", Kind: KindText},
			{Column: "promised_date", Label: "Prazo do fornecedor", Kind: KindDate},
			{Column: "sent_at", Label: "Enviado em", Kind: KindDateTime},
			{Column: "in_transit_at", Label: "A caminho desde", Kind: KindDateTime},
			{Column: "undone_at", Label: "Desfeito em", Kind: KindDateTime},
			// What the supplier gave, typed by staff (ADR 0038); it moves no date.
			{Column: "carrier", Label: "Transportadora", Kind: KindText, Values: carrierNames()},
			{Column: "carrier_name", Label: "Nome da transportadora", Kind: KindText},
			{Column: "tracking_code", Label: "Código de rastreio", Kind: KindText},
		}},
		{Name: "purchase_lines", Area: AreaPurchasing, Subject: SubjectPurchaseLine, IDColumn: "id", Label: text("name"),
			Parents: []Parent{{"supplier_order_id", SubjectSupplierOrder}, {"order_id", SubjectOrder}},
			Part:    prefixed("Linha", "name"), Fields: []Field{
				{Column: "quantity", Label: "Quantidade", Kind: KindNumber},
				{Column: "status", Label: "Situação", Kind: KindText, Values: lineStatuses},
				{Column: "promised_date", Label: "Prazo do fornecedor", Kind: KindDate},
				{Column: "check_note", Label: "Nota do recebimento", Kind: KindText},
				{Column: "received_on", Label: "Recebido em", Kind: KindDate},
			}},
		{Name: "purchase_line_costs", Area: AreaPurchasing, Subject: SubjectPurchaseLine, IDColumn: "line_id",
			CurrencyColumn: "currency", Fields: []Field{
				{Column: "cost_cents", Label: "Custo previsto", Kind: KindMoney, Cost: true},
				{Column: "paid_cost_cents", Label: "Preço pago", Kind: KindMoney, Cost: true},
			}},
	}
}

func stockTables() []Table {
	return []Table{
		{Name: "stock_items", Area: AreaStock, Subject: SubjectStockItem, IDColumn: "id", Fields: []Field{
			{Column: "min_quantity", Label: "Estoque mínimo", Kind: KindNumber},
		}},
		{Name: "stock_movements", Area: AreaStock, Subject: SubjectStockItem, Parents: []Parent{{"stock_item_id", SubjectStockItem}},
			Part: coded("kind", movementKinds), Fields: []Field{
				{Column: "kind", Label: "Movimento", Kind: KindText, Values: movementKinds},
				{Column: "quantity", Label: "Quantidade", Kind: KindNumber},
				{Column: "reason", Label: "Motivo", Kind: KindText, Values: map[string]string{
					"count": "Contagem", "loss": "Perda", "damage": "Avaria", "correction": "Correção",
				}},
				{Column: "note", Label: "Observação", Kind: KindText},
			}},
	}
}

var movementKinds = map[string]string{
	"entry": "Entrada", "adjustment": "Ajuste", "receipt": "Recebimento", "consumption": "Consumo", "write_off": "Baixa",
}

func productionTables() []Table {
	return []Table{
		{Name: "production_jobs", Area: AreaProduction, Subject: SubjectProductionJob, IDColumn: "id", Fields: []Field{
			{Column: "state", Label: "Situação", Kind: KindText, Values: map[string]string{"queued": "Na fila", "in_stage": "Em produção", "done": "Pronto"}},
		}},
		{Name: "production_stages", Area: AreaProduction, Subject: SubjectProductionStages, Part: prefixed("Etapa", "name"), Fields: []Field{
			{Column: "name", Label: "Nome", Kind: KindText},
			{Column: "position", Label: "Posição", Kind: KindNumber},
		}},
	}
}

func storefrontTable() Table {
	return Table{Name: "storefronts", Area: AreaStorefront, Subject: SubjectStorefront, Fields: []Field{
		{Column: "colour", Label: "Cor", Kind: KindText},
		// The PIX key's three columns were dropped by 0044 (ADR 0048 choice
		// L): their labels explain the entries written before it, as the
		// audit log keeps them.
		{Column: "pix_kind", Label: "Tipo da chave PIX", Kind: KindText, Values: map[string]string{
			"cpf": "CPF", "cnpj": "CNPJ", "email": "E-mail", "phone": "Telefone", "random": "Chave aleatória",
		}},
		{Column: "pix_value", Label: "Chave PIX", Kind: KindText},
		{Column: "pix_receiver", Label: "Nome de quem recebe", Kind: KindText},
		{Column: "published_at", Label: "Publicada em", Kind: KindDateTime},
		{Column: "presentation_key", Label: "Estilo da página", Kind: KindText, Values: presentationNames(), Null: "Padrão"},
		{Column: "hero_title", Label: "Título da capa", Kind: KindText},
		{Column: "hero_text", Label: "Texto da capa", Kind: KindText},
		// The fit question is the store's own and varies by niche, so the
		// catalogue names it without a niche word (ADR 0036).
		{Column: "hero_cta", Label: "Botão da capa", Kind: KindText, Values: map[string]string{
			"kits": "Ver kits prontos", "build": "Monte o seu", "fit": "Pergunta da página",
			"tracking": "Acompanhar pedido", "about": "Sobre a loja", "footer": "Rodapé",
		}},
		{Column: "hero_label", Label: "Texto do botão da capa", Kind: KindText},
		// The appearance settings (ADR 0037) are documents and a storage
		// key: the entry says what changed, never their content. Focal
		// points, the shade and the panel are not listed.
		{Column: "theme", Label: "Cores da loja", Kind: KindText, Null: "Automática", Opaque: &Opaque{Set: "Personalizadas", Changed: "Alteradas"}},
		{Column: "header", Label: "Cabeçalho", Kind: KindText, Null: "Padrão", Opaque: &Opaque{Set: "Personalizado", Changed: "Alterado"}},
		{Column: "strip", Label: "Faixa", Kind: KindText, Null: "Sem faixa", Opaque: &Opaque{Set: "Personalizada", Changed: "Alterada"}},
		{Column: "catalog_display", Label: "Exibição de preços", Kind: KindText, Null: "Padrão", Opaque: &Opaque{Set: "Personalizada", Changed: "Alterada"}},
		{Column: "footer", Label: "Rodapé", Kind: KindText, Null: "Sem rodapé", Opaque: &Opaque{Set: "Personalizado", Changed: "Alterado"}},
		{Column: "footer_key", Label: "Foto do rodapé", Kind: KindText, Null: "Sem foto", Opaque: &Opaque{Set: "Enviada", Changed: "Trocada"}},
	}}
}

// carrierNames maps each carrier key of domain/shipping to its name, so that
// package stays the one list (ADR 0038).
func carrierNames() map[string]string {
	names := map[string]string{}
	for _, c := range shipping.Carriers() {
		names[string(c)] = c.Name()
	}
	return names
}

// shipmentName is "Envio Correios": the typed name for "Outra", else the
// carrier's. The tracking code is a field, not part of the name.
func shipmentName(row RowData) string {
	name := stringOf(row, "carrier_name")
	if name == "" {
		name = carrierNames()[stringOf(row, "carrier")]
	}
	return strings.TrimSpace("Envio " + name)
}

// shippingTables are the tables of milestone 11 (migration 0030, ADR 0038).
// Not listed, by design: shipment_events (the raw tracking feed, like
// charge_events), every *_ciphertext column and *_key_id column (audit_row
// drops them, so no token reaches the log), and a rule's states and CEP
// ranges (arrays, which an entry cannot show; the rule's region says which
// kind it is). A shipment's lease and Melhor Envio ids mean nothing to a
// reader and are not listed.
func shippingTables() []Table {
	return []Table{
		{Name: "shipping_settings", Area: AreaSettings, Subject: SubjectSettings, Fields: []Field{
			{Column: "origin_name", Label: "Nome de quem envia", Kind: KindText},
			// A CPF or CNPJ is the sender's data: the entry says it changed.
			{Column: "origin_document", Label: "CPF ou CNPJ de quem envia", Kind: KindText, Opaque: &Opaque{Set: "informado", Changed: "alterado"}},
			{Column: "origin_phone", Label: "Telefone de quem envia", Kind: KindText},
			{Column: "origin_email", Label: "E-mail de quem envia", Kind: KindText},
			{Column: "origin_postal_code", Label: "CEP de quem envia", Kind: KindText},
			{Column: "origin_street", Label: "Rua de quem envia", Kind: KindText},
			{Column: "origin_number", Label: "Número de quem envia", Kind: KindText},
			{Column: "origin_complement", Label: "Complemento de quem envia", Kind: KindText},
			{Column: "origin_district", Label: "Bairro de quem envia", Kind: KindText},
			{Column: "origin_city", Label: "Cidade de quem envia", Kind: KindText},
			{Column: "origin_state", Label: "UF de quem envia", Kind: KindText},
			{Column: "declare_value", Label: "Declarar o valor dos produtos", Kind: KindBool},
			// The store's "Remuneração por postagem" (ADR 0040): a setting the
			// owner and the admin read in Atividade, not a cost of an order.
			{Column: "posting_fee_basis_points", Label: "Remuneração por postagem (porcentagem)", Kind: KindPercent},
			{Column: "posting_fee_fixed_cents", Label: "Remuneração por postagem (valor fixo)", Kind: KindMoney},
		}},
		// The connection lets Encomendo spend the store's balance: the owner's
		// only. The account's email is owner-only data, flagged like a cost
		// (code design section 11, M5); who connected it is the entry's actor.
		{Name: "shipping_connections", Area: AreaSettings, Subject: SubjectSettings, Fields: []Field{
			{Column: "state", Label: "Melhor Envio", Kind: KindText, Values: map[string]string{
				"connected": "Conectado", "needs_reconnect": "Precisa reconectar",
			}},
			{Column: "account_email", Label: "Conta do Melhor Envio", Kind: KindText, Cost: true},
		}},
		{Name: "shipping_rules", Area: AreaSettings, Subject: SubjectSettings, Part: prefixed("Regra", "label"), Fields: []Field{
			{Column: "label", Label: "Nome da regra", Kind: KindText},
			{Column: "region", Label: "Região", Kind: KindText, Values: map[string]string{
				"all": "Todo o Brasil", "states": "Estados (UF)", "cep_ranges": "Faixas de CEP",
			}},
			{Column: "price_cents", Label: "Frete", Kind: KindMoney},
			{Column: "days", Label: "Dias úteis", Kind: KindNumber},
			{Column: "free_above_cents", Label: "Grátis acima de", Kind: KindMoney},
		}, CurrencyColumn: "currency"},
		// A package of an order on its way. The label's cost is the owner's.
		{Name: "shipments", Area: AreaOrders, Subject: SubjectOrder, Parents: []Parent{{"order_id", SubjectOrder}},
			Part: shipmentName, CurrencyColumn: "currency", Fields: []Field{
				{Column: "kind", Label: "Origem do código", Kind: KindText, Values: map[string]string{"typed": "Código digitado", "label": "Etiqueta"}},
				{Column: "state", Label: "Situação", Kind: KindText, Values: shipmentStates},
				{Column: "carrier", Label: "Transportadora", Kind: KindText, Values: carrierNames()},
				{Column: "carrier_name", Label: "Nome da transportadora", Kind: KindText},
				{Column: "tracking_code", Label: "Código de rastreio", Kind: KindText},
				{Column: "service_name", Label: "Serviço", Kind: KindText},
				{Column: "label_cost_cents", Label: "Custo da etiqueta", Kind: KindMoney, Cost: true},
			}},
	}
}

var shipmentStates = map[string]string{
	"draft": "Rascunho", "cart": "No carrinho", "paid": "Paga", "generated": "Etiqueta gerada", "posted": "Postado",
	"delivered": "Entregue", "undelivered": "Não entregue", "cancelled": "Cancelada",
}

// presentationNames maps each style key of the portal registry to its name,
// so the registry stays the one list (ADR 0036). A retired key is not in it
// and is shown as stored.
func presentationNames() map[string]string {
	names := map[string]string{}
	for _, p := range portal.Presentations() {
		names[p.Key.String()] = p.Name
	}
	return names
}

// stringOf returns a text column of row, or "" when it is absent, null or
// not text.
func stringOf(row RowData, column string) string {
	var s string
	if raw, ok := row[column]; ok && json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

func text(column string) func(RowData) string {
	return func(row RowData) string { return stringOf(row, column) }
}

func fixed(s string) func(RowData) string { return func(RowData) string { return s } }

func coded(column string, names map[string]string) func(RowData) string {
	return func(row RowData) string {
		code := stringOf(row, column)
		if name, ok := names[code]; ok {
			return name
		}
		return code
	}
}

// prefixed is "{prefix} {column}", or the prefix alone when the column is empty.
func prefixed(prefix, column string) func(RowData) string {
	return func(row RowData) string {
		return strings.TrimSpace(prefix + " " + stringOf(row, column))
	}
}

// numbered shows a store-counted number the way the screens do: "P-0231",
// at least four digits (ADR 0030, ADR 0031).
func numbered(prefix, column string) func(RowData) string {
	return func(row RowData) string {
		var n int64
		if raw, ok := row[column]; !ok || json.Unmarshal(raw, &n) != nil || n <= 0 {
			return ""
		}
		return fmt.Sprintf("%s%04d", prefix, n)
	}
}

// lineName is "Kit {nome}" for a kit line, from its snapshot, and "Item
// avulso" for a loose item.
func lineName(row RowData) string {
	var kit struct {
		Name string `json:"name"`
	}
	if raw, ok := row["kit"]; ok && json.Unmarshal(raw, &kit) == nil && kit.Name != "" {
		// A kit is often named "Kit Scrambler" already.
		if strings.HasPrefix(strings.ToLower(kit.Name), "kit ") {
			return kit.Name
		}
		return "Kit " + kit.Name
	}
	return "Item avulso"
}

// itemName is "Item {nome}", from the order item's snapshot.
func itemName(row RowData) string {
	var snap struct {
		Name string `json:"name"`
	}
	if raw, ok := row["snapshot"]; ok && json.Unmarshal(raw, &snap) == nil && snap.Name != "" {
		return "Item " + snap.Name
	}
	return "Item"
}

// paymentName is "Pagamento de R$ 300,00 (Pix)", or "(Pix, Asaas)" for a
// payment made through the store's Asaas account (ADR 0039): the amount a
// client pays is not a cost. The row carries the attempt's id only to tell
// the two apart, and the id itself is never shown.
func paymentName(row RowData) string {
	var cents int64
	if raw, ok := row["amount_cents"]; !ok || json.Unmarshal(raw, &cents) != nil {
		return "Pagamento"
	}
	name := "Pagamento de " + formatMoney(cents, stringOf(row, "currency"))
	method, known := paymentMethods[stringOf(row, "method")]
	online := !isNull(valueOf(row, "charge_attempt_id"))
	switch {
	case known && online:
		name += " (" + method + ", Asaas)"
	case known:
		name += " (" + method + ")"
	case online:
		name += " (Asaas)"
	}
	return name
}

// chargeName names a Cobrança by its amount, "Cobrança de R$ 150,00".
func chargeName(row RowData) string {
	var cents int64
	if raw, ok := row["amount_cents"]; !ok || json.Unmarshal(raw, &cents) != nil {
		return "Cobrança"
	}
	return "Cobrança de " + formatMoney(cents, stringOf(row, "currency"))
}

// formatMoney writes cents as the screens do, "R$ 1.234,56" for BRL; any
// other currency keeps its code in front.
func formatMoney(cents int64, currency string) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	whole := strconv.FormatInt(cents/100, 10)
	var groups []string
	for len(whole) > 3 {
		groups = append([]string{whole[len(whole)-3:]}, groups...)
		whole = whole[:len(whole)-3]
	}
	groups = append([]string{whole}, groups...)
	symbol := "R$"
	if currency != "" && currency != "BRL" {
		symbol = currency
	}
	return fmt.Sprintf("%s%s %s,%02d", sign, symbol, strings.Join(groups, "."), cents%100)
}
