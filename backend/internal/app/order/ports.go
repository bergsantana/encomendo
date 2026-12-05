package order

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// UseCases is the driving port: what the HTTP adapter (and the M7 store
// page) calls. Every write runs in one transaction with its events.
type UseCases interface {
	Quote(ctx context.Context, in QuoteInput) (QuoteView, error)
	Create(ctx context.Context, in CreateInput) (CreatedView, error)
	Change(ctx context.Context, in ChangeInput) (ChangedView, error)
	RecordPayment(ctx context.Context, in PaymentInput) (View, error)
	VoidPayment(ctx context.Context, in VoidPaymentInput) (View, error)
	Release(ctx context.Context, in VersionInput) (View, error)
	Advance(ctx context.Context, in AdvanceInput) (View, error)
	MoveItem(ctx context.Context, in MoveItemInput) (View, error)
	UseBackupSupplier(ctx context.Context, in ItemVersionInput) (View, error)
	ChangeDeliveryDate(ctx context.Context, in DateInput) (MessagedView, error)
	RecordStockDefect(ctx context.Context, in ItemNoteInput) (View, error)
	SendTrackingLink(ctx context.Context, id shared.OrderID) (LinkView, error)
	SendChargeLink(ctx context.Context, id shared.OrderID, ask ChargeAsk) (LinkView, error)
	UnlinkClient(ctx context.Context, in VersionInput) (UnlinkedView, error)
	// StopMeasurement is "Parar a medição" (order:write; ADR 0043, phase 4).
	StopMeasurement(ctx context.Context, id shared.OrderID) (View, error)
	Cancel(ctx context.Context, in CancelInput) (View, error)
	Get(ctx context.Context, id shared.OrderID) (View, error)
	List(ctx context.Context, f ListFilter, p shared.PageRequest) (shared.Page[SummaryView], error)
	History(ctx context.Context, id shared.OrderID, p shared.PageRequest) (shared.Page[HistoryView], error)
	Today(ctx context.Context) (TodayView, error)
	Finance(ctx context.Context, from, to shared.CivilDate) (FinanceView, error)

	// The shipping side of an order (milestone 11, ADR 0038).

	// ShippingQuote is the frete calculator: the options for the lines and the
	// CEP (order:write).
	ShippingQuote(ctx context.Context, in ShippingQuoteInput) (ShippingQuoteView, error)
	// AddTrackingCode is "Informar código de rastreio" on a delivery order
	// (order:write).
	AddTrackingCode(ctx context.Context, in TrackingCodeInput) (TrackingCodeView, error)
	// BuyLabel is "Comprar etiqueta" (shipping:buy).
	BuyLabel(ctx context.Context, in LabelInput) (LabelView, error)
	// SendShipmentMessage is "Enviar código pelo WhatsApp" (order:write).
	SendShipmentMessage(ctx context.Context, order shared.OrderID, shipment shared.ShipmentID) (ShipmentLinkView, error)
}

// Repository stores orders. Every method runs in the caller's transaction.
type Repository interface {
	// NextNumber takes the store's next order number, in the caller's
	// transaction, so two orders never share one.
	NextNumber(ctx context.Context, tenant shared.TenantID) (order.Number, error)
	// Insert stores a new order with its lines, items, sourcing, payments and
	// pending history.
	Insert(ctx context.Context, o *order.Order) error
	// Update stores o while the stored version is still o.Version(), and the
	// next version; it writes the pending history. It returns
	// shared.ErrVersionConflict for a stale version and ErrNotFound when the
	// order is gone.
	Update(ctx context.Context, o *order.Order) error
	// ByID returns the stored order, or ErrNotFound. Outside a staff scope
	// the staff-only sourcing comes back empty.
	ByID(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (order.Record, error)
	// ByIDs returns the stored orders of ids that the store has, each once,
	// in the order ids first name them, in one read: a screen that needs
	// hundreds of orders never loads them one by one. An id the store does
	// not have is left out, not an error; the caller counts. Like ByID,
	// outside a staff scope the staff-only sourcing comes back empty.
	ByIDs(ctx context.Context, tenant shared.TenantID, ids []shared.OrderID) ([]order.Record, error)
	// AddMessage records a wa.me message made for an order. Its text never
	// holds a tracking link (ADR 0030, Amendments).
	AddMessage(ctx context.Context, m Message) error
	// StaffNames returns the name of each user in ids, for "Registrado por"
	// on payments; a user that no longer exists is absent, not an error.
	StaffNames(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error)

	// List returns one page of the store's orders that match f, by
	// (delivery date, id) ascending. The cursor is the repository's own and
	// opaque; p.Limit() is at most shared.MaxPageLimit. f arrives validated
	// (List normalizes it): Scope is set, Phase is a phase, Query is
	// trimmed. Query is read with NumberQuery: a number matches the order's
	// number, anything else matches the start of the customer's name,
	// ignoring case, with LIKE wildcards in it taken literally. f.Alert is
	// not the repository's: List applies it.
	List(ctx context.Context, tenant shared.TenantID, f ListFilter, p shared.PageRequest) (shared.Page[order.Record], error)
	// Active returns up to limit orders neither handed over nor cancelled,
	// nor awaiting their payment at checkout (ADR 0046), by (delivery date,
	// id) ascending, each with when it entered its current status.
	Active(ctx context.Context, tenant shared.TenantID, limit int) ([]ActiveOrder, error)
	// History returns one page of an order's history, newest first, by
	// (at, id) descending, or ErrNotFound when the store has no such order.
	History(ctx context.Context, tenant shared.TenantID, id shared.OrderID, p shared.PageRequest) (shared.Page[HistoryRow], error)
	// Payments returns the payments recorded in [from, to), voided ones
	// included and marked, oldest first.
	Payments(ctx context.Context, tenant shared.TenantID, from, to time.Time) ([]PaymentRow, error)
	// HandedOver returns the orders handed over in [from, to), by hand-over
	// time ascending, up to HandedOverCap of them.
	HandedOver(ctx context.Context, tenant shared.TenantID, from, to time.Time) ([]order.Record, error)
	// InHouseQueue returns "Na fila": the in-house items still planned of
	// the store's open orders whose purchases may start (released, or past
	// draft when beforeDeposit is on; ADR 0031, ADR 0032), first released
	// first made: by the day the order was released (its creation day when
	// it was not, under beforeDeposit), then order number, then the item's
	// position in the order.
	InHouseQueue(ctx context.Context, tenant shared.TenantID, beforeDeposit bool) ([]QueuedItem, error)
	// StartedUnits returns the units of in-house items whose production
	// started in [from, to), whatever their order's state now: what the
	// weekly capacity has spent (ADR 0032).
	StartedUnits(ctx context.Context, tenant shared.TenantID, from, to shared.CivilDate) (int, error)
	// ExpiredCheckouts returns up to limit of the store's open orders still
	// awaiting their payment at checkout whose deadline is not after now,
	// earliest deadline first (ADR 0046 section 4).
	ExpiredCheckouts(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]shared.OrderID, error)

	// The store page and client area methods (ADR 0033). Postgres answers
	// them through the store functions and the client views of 0021: none
	// reads the order tables directly, and none restores an order.

	// InsertFromStore stores a new store page order: the order, its lines,
	// its items and its pending history (the created entry), and nothing
	// staff-only (no sourcing, payments or messages). It needs a store page
	// scope and refuses any other, a staff one included.
	InsertFromStore(ctx context.Context, o *order.Order) error
	// StoreStartedUnits is StartedUnits for a store page scope, through
	// store_started_units: a window of at most 7 days, starting at most 8
	// days back.
	StoreStartedUnits(ctx context.Context, from, to shared.CivilDate) (int, error)
	// ClientByToken returns the client read model of the store's order
	// whose tracking token is token, in a store page scope. An unknown or
	// replaced token, or one of another store, is ErrTrackingNotFound: the
	// lookup only ever sees the current store, so the answer is the same.
	ClientByToken(ctx context.Context, token shared.Secret) (ClientOrderRecord, error)
	// ClientOrders returns one page of the client account's orders, from
	// every store, newest first (created, then id, descending), in a client
	// scope. The cursor is the repository's own.
	ClientOrders(ctx context.Context, p shared.PageRequest) (shared.Page[ClientOrderRecord], error)
	// ClientOrder returns the client read model of order id as the client
	// views show it to the scope: in a client scope only the account's own
	// orders, in a store page scope the store's (Place's replay). Any other
	// order is ErrNotFound.
	ClientOrder(ctx context.Context, id shared.OrderID) (ClientOrderRecord, error)
	// Claim adds the store's order whose tracking token is token to account
	// (store_claim_order, in a store page scope); the first claim wins. On
	// ClaimClaimed it also writes the client_linked history entry, at at,
	// with no author.
	Claim(ctx context.Context, token shared.Secret, account shared.ClientAccountID, at time.Time) (ClaimOutcome, error)
	// UnlinkClient takes order out of account (staff_unlink_client, in a
	// staff scope) and reports whether it was in it. Update never writes
	// the client account: Claim and UnlinkClient are its only writers.
	UnlinkClient(ctx context.Context, order shared.OrderID, account shared.ClientAccountID) (bool, error)
}

// ClaimOutcome is what store_claim_order answered; the values are the
// function's own.
type ClaimOutcome string

// The claim outcomes.
const (
	ClaimClaimed      ClaimOutcome = "claimed"       // in no account before; now in this one
	ClaimAlreadyYours ClaimOutcome = "already_yours" // already in this account
	ClaimOtherAccount ClaimOutcome = "other_account" // another account claimed it first
	ClaimNotFound     ClaimOutcome = "not_found"     // no order of the store has that token
)

// QueuedItem is one in-house item waiting in "Na fila".
type QueuedItem struct {
	Order shared.OrderID
	Item  shared.OrderItemID
	Units int // the item's quantity
}

// ActiveOrder is a stored order that is neither handed over nor cancelled,
// with the moment it entered its current status: the time of the latest
// status move into it, or the order's creation when it never moved.
// Hoje counts days from it ("Aguardando o sinal há 4 dias").
type ActiveOrder struct {
	Record      order.Record
	StatusSince time.Time
}

// HistoryRow is one stored history entry with the name of whoever made it.
// ByName is empty for an entry with no user (an order placed on the store
// page) and for a user who no longer exists.
type HistoryRow struct {
	Entry  order.HistoryEntry
	ByName string
}

// PaymentRow is one stored payment, for the finance summary.
type PaymentRow struct {
	Order  shared.OrderID
	Kind   order.PaymentKind
	Method order.PaymentMethod
	Amount shared.Money
	At     time.Time
	Voided bool
	// Online says the payment came through the store's Asaas account (ADR
	// 0039): it carries a charge attempt.
	Online bool
	// Refunded is what went back to the client; the payment counts its Amount
	// less this (ADR 0039 section 7). Zero for a payment recorded by hand.
	Refunded shared.Money
	// CardCost is "Acréscimo do cartão": what the client paid on top, never
	// counted towards the order. Zero unless the client paid the card cost.
	CardCost shared.Money
}

// Message is one wa.me message made for an order, as order_messages keeps
// it: the text with any tracking link replaced, and the wa.me URL of that
// text.
type Message struct {
	ID      shared.ID
	Order   shared.OrderID
	Kind    MessageKind
	ToPhone string
	Text    string
	URL     string
	By      shared.UserID
	At      time.Time
}

// MessageKind says why a message was made.
type MessageKind string

// The message kinds.
const (
	MessageTrackingLink MessageKind = "tracking_link"
	MessageCreated      MessageKind = "created"
	MessageDateChanged  MessageKind = "date_changed"
	MessageChanged      MessageKind = "changed"
	// MessageShipped is "Enviar código pelo WhatsApp": the carrier and the
	// tracking code of a shipment, never the order's link (ADR 0038).
	MessageShipped MessageKind = "shipped"
)

// Catalog resolves requested lines against the store's catalog: prices,
// snapshots and the staff-only sourcing. Ids are left zero; the service
// fills them.
type Catalog interface {
	// OrderLines resolves a staff order's lines (order:write), with their
	// sourcing. It refuses archived items and kits (catalog.ErrItemArchived).
	OrderLines(ctx context.Context, reqs []LineRequest) ([]order.LineSpec, error)
	// StoreLines resolves a store page order's lines in a store page scope:
	// published, unarchived items and kits and published alternatives only,
	// every Sourcing empty (no supplier, no cost), and each item's days from
	// its own ready days (ADR 0033). An item or kit not on the page is
	// refused with the catalog's error, naming the line.
	StoreLines(ctx context.Context, reqs []LineRequest) ([]order.LineSpec, error)
	// Sourcing returns the staff-only sourcing of each catalog item of ids,
	// as the catalog has it now: what a store page order's items take at the
	// team's first save (ADR 0033). It runs under whatever staff write first
	// saves the order (a payment, a release, a change, a purchasing or
	// production move), so it needs a staff caller with order:write, which
	// every writing role holds, and nothing stricter. An item with neither
	// supplier nor cost may be absent.
	Sourcing(ctx context.Context, ids []shared.ItemID) (map[shared.ItemID]order.Sourcing, error)
	// Packages returns the current "Peso e medidas" of the items and kits
	// that have one, for a quote or a label (order:write). A product with
	// none is absent.
	Packages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (Packages, error)
	// StorePackages is Packages in a store page scope, for the published
	// products only; the packages never reach the client.
	StorePackages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (Packages, error)
}

// Customers reads and makes the store's customers for orders.
type Customers interface {
	// Get returns the customer, or an error matching shared.ErrNotFound.
	Get(ctx context.Context, id shared.CustomerID) (CustomerFacts, error)
	// FindOrCreate returns the store's customer with phone, unchanged but
	// for its document, filled with doc when it had none, or creates one with
	// name, phone and doc (ADR 0042). doc is required.
	FindOrCreate(ctx context.Context, name, phone string, doc customer.Document) (CustomerFacts, error)
	// FillDocument gives the customer doc when it has none, and answers the
	// customer as it is now: a customer with one keeps it (only the customer
	// screen changes a document, ADR 0042). It needs order:write.
	FillDocument(ctx context.Context, id shared.CustomerID, doc customer.Document) (CustomerFacts, error)
	// AddAddress adds a to the customer's addresses, in the caller's
	// transaction, and returns it as stored, with its new id (a's own id is
	// ignored). It needs only order:write, like FindOrCreate, and never edits
	// or removes an address (ADR 0030, Amendments). It returns a
	// *shared.ValidationError naming the address's bare fields ("cep"), or
	// "addresses" past 10 addresses, and an error matching shared.ErrNotFound
	// for an unknown customer.
	AddAddress(ctx context.Context, id shared.CustomerID, a order.DeliveryAddress) (order.DeliveryAddress, error)
	// ForStoreOrder returns the id of the store's customer with phone, or
	// of a new one named name, in a store page scope (store_customer). It
	// never changes a stored name and answers nothing else of the customer:
	// on the store page a phone proves nothing (ADR 0033). The id never
	// reaches the client. doc, the CPF or CNPJ the client typed, is given to
	// a customer that had none; differs reports that the customer keeps
	// another one (ADR 0042).
	ForStoreOrder(ctx context.Context, phone, name string, doc customer.Document) (id shared.CustomerID, differs bool, err error)
}

// CustomerFacts is what an order needs of its customer. Document is the
// customer's CPF or CNPJ, the zero Document for none; a new order copies it,
// and no order view answers it from here.
type CustomerFacts struct {
	ID        shared.CustomerID
	Name      string
	Phone     string
	Document  customer.Document
	Addresses []order.DeliveryAddress
}

// Workflows gives the store's current status workflow for new orders, and a
// given version for existing ones (docs/architecture.md section 4.3,
// WorkflowSource).
type Workflows interface {
	Current(ctx context.Context) (workflow.Workflow, error)
	Get(ctx context.Context, id shared.WorkflowID, version int) (workflow.Workflow, error)
}

// Store gives the store's facts an order needs.
type Store interface {
	Facts(ctx context.Context) (StoreFacts, error)
}

// StoreFacts are the store's settings and identity for orders.
type StoreFacts struct {
	Name, Slug, WhatsApp string
	Currency             string
	// AsksDeposit is "Pedir sinal" (ADR 0039 section 9): off, a new order
	// asks for no sinal; on, it asks for DepositPercent when any line asks.
	AsksDeposit                    bool
	DepositPercent                 int
	AssemblyDays, SafetyMarginDays int
	Location                       *time.Location // the store's time zone
	// PurchaseBeforeDeposit is "Liberar compras antes do sinal": bought
	// items show in "A comprar" once their order leaves its draft (ADR 0031).
	PurchaseBeforeDeposit bool
	// StockEnabled is "Usar Estoque": stock items are reserved when their
	// order's purchases may start (ADR 0032).
	StockEnabled bool
	// ProductionEnabled is "Usar Produção própria": the board drives
	// in-house items (ADR 0032).
	ProductionEnabled bool
	// WeeklyCapacity is "Capacidade por semana", in units; 0 for no limit.
	WeeklyCapacity int
	// PaysAtCheckout is "Pagar ao fazer o pedido" as the store chose it
	// (ADR 0046): nil when it never chose. A store page order takes it only
	// while the store's account is approved too (OnlineAccount).
	PaysAtCheckout *bool
}

// OnlineAccount answers whether the store of the scope takes online
// payments now: its Asaas account is approved (adapter/postgres over
// store_takes_online). The Service's port is nil while ASAAS_ENABLED is
// off, when "Pagar ao fazer o pedido" is paused (ADR 0046 section 1).
type OnlineAccount interface {
	TakesOnline(ctx context.Context) (bool, error)
}

// StockReserver holds stock for order items (adapter/inproc/stock_reserver.go
// over app/inventory; architecture section 4.3; ADR 0032). Every method
// joins the caller's transaction. Hold, Consume and WriteOff lock the stock
// items they touch, so two orders never hold the same unit; Available takes
// no lock, so a quote never makes a reservation wait. Hold, Consume and
// WriteOff act for an order write: they need the caller's order:write, never
// inventory:adjust. Available needs only order:read, because every role's
// order reads ask it (review of milestone 6).
type StockReserver interface {
	// Available reports, per request in order, whether its whole quantity
	// is available now; requests of the same stock item count together.
	// Nothing is held (the quote's "pronto hoje").
	Available(ctx context.Context, reqs []StockRequest) ([]bool, error)
	// Hold makes the order's active reservations exactly holds: a
	// reservation of an item not in holds is released; one with the same
	// stock item and quantity is kept; any other is made again, whole or
	// not at all. It answers per hold, in order, whether it is held.
	Hold(ctx context.Context, order shared.OrderID, holds []StockRequest) ([]bool, error)
	// Consume turns the active reservations of items into consumption
	// movements, with ref the order number ("P-0231"). An item with no
	// active reservation is skipped.
	Consume(ctx context.Context, order shared.OrderID, items []shared.OrderItemID, ref string) error
	// WriteOff writes one unit of the item's reservation off as defective,
	// with the note and ref, and reports whether the reservation still holds
	// whole; when it does not, it was released.
	WriteOff(ctx context.Context, order shared.OrderID, item shared.OrderItemID, note, ref string) (bool, error)
	// AvailableForStore is Available for the store page, in a store page
	// scope (ADR 0033): yes or no per request, never a count, and false for
	// an item not on the page or with Estoque off. Requests of the same
	// stock item count together. Nothing is held or locked.
	AvailableForStore(ctx context.Context, reqs []StockRequest) ([]bool, error)
}

// StockRequest is one order item's ask of the stock: its catalog item, the
// choices that split its stock (from the order's snapshot) and its quantity.
type StockRequest struct {
	Item        shared.OrderItemID
	CatalogItem shared.ItemID
	Choices     []shared.ChoiceID
	Quantity    int
}

// TrackingURLs builds the tracking page URL of a token on a store's page.
type TrackingURLs interface {
	URL(slug string, token shared.Secret) (string, error)
	// PageURL is the store page's own address, ending in "/".
	PageURL(slug string) (string, error)
}

// LeadConversion is "Criar pedido" from an Interessado (ADR 0043): the lead
// and the order just made for it, with its number.
type LeadConversion struct {
	Lead   shared.ID
	Order  shared.OrderID
	Number int
}

// Leads moves an Interessado to "Virou pedido" with its order (the leads
// context, through adapter/inproc), inside the order's own transaction. It
// returns a ValidationError on "leadId" for a lead the store does not have
// or one whose data were erased; the order is then not made.
//
// It returns the Interessado's source ad when this order is the one the
// lead became ("Veio do formulário do anúncio"), or the zero id.
type Leads interface {
	ConvertForOrder(ctx context.Context, in LeadConversion) (shared.ID, error)
}

// WhatsApp builds wa.me links with a prefilled text. Nothing is sent.
type WhatsApp interface {
	Link(phone, text string) (string, error)
}
