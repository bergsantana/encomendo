package order

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// HistoryKind says what a history entry records. The values are part of the
// API contract.
type HistoryKind string

// The history kinds.
const (
	HistoryCreated        HistoryKind = "created"
	HistoryStatus         HistoryKind = "status"
	HistoryItem           HistoryKind = "item"
	HistoryBackupSupplier HistoryKind = "backup_supplier"
	HistoryPayment        HistoryKind = "payment"
	HistoryPaymentVoided  HistoryKind = "payment_voided"
	HistoryReleased       HistoryKind = "released"
	HistoryDate           HistoryKind = "date"
	HistoryChanged        HistoryKind = "changed"
	HistoryTrackingLink   HistoryKind = "tracking_link"
	HistoryCancelled      HistoryKind = "cancelled"
	HistoryPromised       HistoryKind = "promised_date" // a supplier's promised date (ADR 0031)

	// The milestone 6 kinds (ADR 0032).
	HistoryStockReserved   HistoryKind = "stock_reserved"   // the stock held an item at release; no user
	HistoryOutOfStock      HistoryKind = "out_of_stock"     // the stock could not, or no longer can, hold it; no user
	HistoryStockDefect     HistoryKind = "stock_defect"     // a defective reserved unit, with its note
	HistoryProductionStage HistoryKind = "production_stage" // a move between stages of the board
	HistoryAlert           HistoryKind = "alert"            // the daily check noted an alert; no user

	// The milestone 7 kinds (ADR 0033). Neither names an account, an email
	// or a name.
	HistoryClientLinked   HistoryKind = "client_linked"   // the client added the order to their account; no user
	HistoryClientUnlinked HistoryKind = "client_unlinked" // the team took it out of the account

	// The milestone 10 kinds (ADR 0039). Neither has a user: the system
	// writes them.
	HistoryReleasedNoDeposit HistoryKind = "released_no_deposit" // "Pedido sem sinal: liberado pelo sistema"
	HistoryPaymentRefunded   HistoryKind = "payment_refunded"    // part of an online payment went back through the provider

	// The milestone 11 kinds (ADR 0038).
	HistoryTrackingCode  HistoryKind = "tracking_code"  // staff typed a carrier and code ("Informar código de rastreio"); by the user
	HistoryCarrierPosted HistoryKind = "carrier_posted" // the carrier posted an order staff had not handed over; no user
)

// HistoryEntry is one event of an order's history, for staff. Only the
// fields its kind uses are set. It never holds a tracking token, a
// customer's phone or a supplier (ADR 0030), so the table needs no client
// policy and leaks nothing if a staff screen shows it whole.
type HistoryEntry struct {
	Kind HistoryKind
	By   shared.UserID // zero for a store page order and for the client's own claim
	At   time.Time
	// Origin is where a "created" entry's order was made; empty for any
	// other kind.
	Origin Origin

	From, To workflow.Status // status moves and cancel
	Handover Handover        // a move into handed_over

	Item             shared.OrderItemID
	ItemFrom, ItemTo ItemStatus
	Check            Check

	Payment       shared.PaymentID
	PaymentKind   PaymentKind
	PaymentMethod PaymentMethod
	Amount        shared.Money // a payment, a void, a refund, or the new total of a change
	// Online says a payment, void or refund came through the store's
	// payment provider account ("Asaas" in the UI; ADR 0039 section 3).
	// Installments is a card payment's number of installments, 1 to 12;
	// 0 for any other entry.
	Online       bool
	Installments int

	OldDate, NewDate shared.CivilDate
	Reason           string
	CustomerApproved bool

	// Ref is the pedido de compra ("C-0012") of an item move made by
	// purchasing or of a promised date; empty otherwise.
	Ref string
	// Stage is the production stage's name of a board move; empty
	// otherwise.
	Stage string
	// Carrier, CarrierName and TrackingCode are the carrier and code of a
	// "tracking_code" or "carrier_posted" entry, and of the status entry
	// HandOverByCarrier makes; empty otherwise. A client's tracking code is
	// shown on the order, never taken from the history.
	Carrier      shipping.Carrier
	CarrierName  string
	TrackingCode string
	// Alert is the alert an "alert" entry notes. "Pode atrasar" is staff
	// data, like the whole history.
	Alert schedule.Alert
}
