package charge

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AccountSecrets is what a repository keeps beside the domain Account and
// the domain never sees (ADR 0039 section 11): the sealed API key, and the
// webhook's opaque reference and the SHA-256 of its token.
type AccountSecrets struct {
	// Ref is the opaque reference in the webhook URL.
	Ref string
	// WebhookTokenHash is the SHA-256 of the webhook token; the token itself
	// is kept nowhere.
	WebhookTokenHash [32]byte
	// KeyCiphertext and KeyID are KeyVault.Seal's output for the account's
	// API key, bound to AccountBind.
	KeyCiphertext []byte
	KeyID         string
}

// AccountBind is the bind the account's key is sealed with: the tenant id
// bytes followed by the payment account id bytes, so a ciphertext copied to
// another store's row fails to open.
func AccountBind(tenant shared.TenantID, account shared.PaymentAccountID) []byte {
	bind := make([]byte, 0, len(tenant)+len(account))
	bind = append(bind, tenant[:]...)
	return append(bind, account[:]...)
}

// Accounts keeps each store's account. Every method takes the tenant of the
// transaction's scope (staff or system; the store page has no access) and
// refuses another.
type Accounts interface {
	// ByTenant returns the store's account with its secrets, or
	// ErrAccountNotFound.
	ByTenant(ctx context.Context, tenant shared.TenantID) (*charge.Account, AccountSecrets, error)
	// Create stores a store's first account with its secrets. It returns
	// shared.ErrConflict (ErrAccountExists is the use case's reading of it)
	// when the store already has one.
	Create(ctx context.Context, a *charge.Account, s AccountSecrets) error
	// Save writes the account's state, anticipation, installment cost and
	// terms, when its stored version is still a.Version(); the stored
	// version then becomes a.Version()+1. It returns shared.ErrVersionConflict
	// otherwise and ErrAccountNotFound for an account that is gone.
	Save(ctx context.Context, a *charge.Account) error
	// Refreshed records that the provider was read at at. It changes
	// nothing else, not the version, so a daily read never conflicts with
	// the owner's edit.
	Refreshed(ctx context.Context, tenant shared.TenantID, at time.Time) error
	// LockShared holds the store's account lock, shared, until the
	// transaction ends: whatever makes a Cobrança takes it before it reads
	// the account, so an unlink in progress is waited for and then seen, and
	// an unlink that comes later waits and counts the new Cobrança (ADR
	// 0047).
	LockShared(ctx context.Context, tenant shared.TenantID) error
	// LockExclusive holds the store's account lock, exclusive, until the
	// transaction ends: the unlink takes it before it reads anything.
	LockExclusive(ctx context.Context, tenant shared.TenantID) error
	// InUse counts what still runs through the store's account (ADR 0047,
	// section 1), a refund counting while asked at or after refundsSince,
	// and names up to limit of the orders behind it, newest number first.
	InUse(ctx context.Context, tenant shared.TenantID, refundsSince time.Time, limit int) (InUse, error)
	// Delete forgets the account: its row, sealed key, webhook reference and
	// token hash, when its stored version is still a.Version(). The
	// Cobranças, attempts and payments stay. Only a staff scope may delete;
	// the system scope is refused. It returns ErrAccountNotFound for an
	// account already gone and shared.ErrVersionConflict for one changed
	// meanwhile.
	Delete(ctx context.Context, a *charge.Account) error
}

// InUse is what keeps a store's account in use: the counts, and the orders
// behind them (none for the webhook events).
type InUse struct {
	Items  charge.OpenItems
	Orders []OrderRef
}

// OrderRef names an order by its number, for a refusal.
type OrderRef struct {
	ID     shared.OrderID
	Number order.Number
}

// Charges keeps the Cobranças and their attempts, in a staff or system
// scope. The store page reads its own through StoreCharges.
type Charges interface {
	// ByID returns the charge with its attempts, or ErrChargeNotFound.
	ByID(ctx context.Context, tenant shared.TenantID, id shared.ChargeID) (*charge.Charge, error)
	// ByOrder returns the order's charges, newest first.
	ByOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]*charge.Charge, error)
	// OpenByOrder returns the order's open charges, newest first.
	OpenByOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]*charge.Charge, error)
	// ByProviderPayment returns the charge that holds the attempt made for
	// that provider payment, or ErrChargeNotFound. It locks the charge for
	// the rest of the transaction, so two events for it apply one after the
	// other.
	ByProviderPayment(ctx context.Context, tenant shared.TenantID, providerPaymentID string) (*charge.Charge, error)
	// ByProviderInstallment is ByProviderPayment for a card in
	// installments, by the provider's installment id.
	ByProviderInstallment(ctx context.Context, tenant shared.TenantID, providerInstallmentID string) (*charge.Charge, error)
	// Attention returns the charges Hoje lists, "A devolver" and
	// "Contestada", oldest first.
	Attention(ctx context.Context, tenant shared.TenantID) ([]*charge.Charge, error)
	// Stale returns the charges with an attempt still pending that was made
	// before olderThan, oldest first, at most limit: the ones the worker
	// reads back in case a webhook was lost (ADR 0039 section 13, check 2).
	Stale(ctx context.Context, tenant shared.TenantID, olderThan time.Time, limit int) ([]*charge.Charge, error)
	// Expiring returns the open charges whose expiry is not after now (the
	// staff Cobranças past their 3 days), oldest expiry first, at most
	// limit (0 for all).
	Expiring(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]*charge.Charge, error)
	// Holding returns the charges with an attempt made at or after since
	// whose money the provider accepted and could still give back or lose:
	// confirmed, received, partly refunded, contested or "A devolver".
	// Newest first, at most limit (0 for all). The worker's daily read-back
	// finds there the refunds and chargebacks a lost or paused webhook hid.
	Holding(ctx context.Context, tenant shared.TenantID, since time.Time, limit int) ([]*charge.Charge, error)
	// Note appends what happened to a charge (a cancellation, a refund
	// asked). It is append-only; a note of a charge that does not exist is
	// an error.
	Note(ctx context.Context, n Note) error
	// Notes returns the notes of the charges of an order, oldest first.
	Notes(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]Note, error)
	// Create stores a new charge, with the attempts it already has.
	Create(ctx context.Context, c *charge.Charge) error
	// Save writes the charge's state and its attempts' states, refunds and
	// order payment links, when its stored version is still c.Version(); the
	// stored version then becomes c.Version()+1. An attempt the store does
	// not have yet is inserted. It returns shared.ErrVersionConflict
	// otherwise.
	Save(ctx context.Context, c *charge.Charge) error
}

// NoteKind says what a Note records.
type NoteKind string

// The note kinds.
const (
	// NoteCancelled is a Cobrança cancelled, by a person or by the system
	// because the order changed (By zero).
	NoteCancelled NoteKind = "cancelled"
	// NoteRefundRequested is a refund asked of the provider by the owner.
	NoteRefundRequested NoteKind = "refund_requested"
)

// Note is one thing that happened to a Cobrança after it was made,
// for the order screen. By is zero for the system. Amount is the refund's,
// towards the order, and zero for a cancellation. Attempt names the attempt
// of a refund the system asked (the automatic refund of a late payment,
// ADR 0046), and is zero otherwise.
type Note struct {
	ID      shared.ID
	Charge  shared.ChargeID
	Kind    NoteKind
	By      shared.UserID
	Amount  shared.Money
	At      time.Time
	Attempt shared.ChargeAttemptID
}

// StoreSettings is what the store page may know of the store's account
// without a tracking token: whether it takes online payments, who pays the
// installment cost, and whether automatic anticipation is on and who pays
// it (ADR 0048 choice H).
type StoreSettings struct {
	Approved          bool
	InstallmentCost   charge.InstallmentCost
	Anticipation      bool
	AnticipationPayer charge.AnticipationPayer
}

// cardTerms returns the card terms the store prices a card with (ADR 0048
// section 5): the card rates, who pays the installment cost, and whether
// anticipation is on, who pays it and its rates. It is the one place the
// terms are put together, so the store page's lines, a card payment and a
// staff Cobrança paid by card always price alike. anticipation must be
// resolved (charge.ResolveAnticipation or the configured table): PriceOf
// estimates anticipation whenever it is on, even when the store pays it.
func (s StoreSettings) cardTerms(rates charge.Rates, anticipation charge.AnticipationRates) charge.CardTerms {
	return charge.CardTerms{
		Rates: rates, InstallmentCost: s.InstallmentCost, Anticipation: s.Anticipation,
		AnticipationPayer: s.AnticipationPayer, AnticipationRates: anticipation,
	}
}

// clientPays reports whether a card may cost the client more than the
// amount: the client pays the installment cost, or anticipation while it
// is on. Its negation is "sem juros" (ADR 0048 section 5); it reads no rate.
func (s StoreSettings) clientPays() bool {
	return !s.cardTerms(charge.Rates{}, charge.AnticipationRates{}).NoInterest()
}

// StoreKey is the approved account's sealed key, handed to a store page
// call only for an order of that store that still owes money.
type StoreKey struct {
	Ciphertext      []byte
	KeyID           string
	ProviderAccount string
	Account         shared.PaymentAccountID
}

// StoreAttempt is one attempt as the store page sees it: never the fee,
// the author, the installment id or what was refunded.
type StoreAttempt struct {
	ID              shared.ChargeAttemptID
	ProviderPayment string
	Method          charge.Method
	Installments    int
	CardCost        shared.Money
	PixExpiresAt    time.Time // zero for a card
	PixPayload      string    // "copia e cola"
	PixImage        string    // base64 of a PNG, no data: prefix
	InvoiceURL      string
	State           charge.AttemptState
}

// StoreCharge is one Cobrança as the store page sees it, with its attempts
// that are not cancelled, newest first.
type StoreCharge struct {
	ID        shared.ChargeID
	Kind      order.PaymentKind
	Amount    shared.Money
	Origin    charge.Origin
	State     charge.State
	ExpiresAt time.Time // zero for a store page charge
	Attempts  []StoreAttempt
}

// NewAttempt is an attempt the store page just made at the provider.
type NewAttempt struct {
	ID           shared.ChargeAttemptID
	Charge       shared.ChargeID
	Method       charge.Method
	Installments int
	Price        charge.Price
	Refs         charge.ProviderRefs
	PixPayload   string
	PixImage     string
}

// StoreCharges is the store page's way to the charge tables: the store
// functions of migration 0029, keyed by the plain tracking token, since a
// store page scope has no policy on them (ADR 0039, Decided during the
// build). It needs a store page scope and refuses any other.
type StoreCharges interface {
	// Settings reads the store's account settings; Approved is false when
	// the store has no account or it is not approved.
	Settings(ctx context.Context) (StoreSettings, error)
	// Key returns the sealed key for the order with that token, and false
	// when the account is not approved or the token names no order of the
	// store that is not cancelled and still owes money.
	Key(ctx context.Context, token shared.Secret) (StoreKey, bool, error)
	// OrderByToken returns the order's id, and false for an unknown token.
	OrderByToken(ctx context.Context, token shared.Secret) (shared.OrderID, bool, error)
	// Charges returns the order's open or paid charges, newest first.
	Charges(ctx context.Context, token shared.Secret) ([]StoreCharge, error)
	// OpenCharge makes a store page Cobrança for the order with that token,
	// bounded by what the order still owes. It returns false when the token
	// names no order or the amount does not fit; a Cobrança of that kind
	// that is already open is left as it is (read it with Charges).
	OpenCharge(ctx context.Context, token shared.Secret, id shared.ChargeID, kind order.PaymentKind, amount shared.Money) (bool, error)
	// AddAttempt records the provider payment made for an open, unexpired
	// Cobrança of the order with that token. It returns false when there
	// is none.
	AddAttempt(ctx context.Context, token shared.Secret, a NewAttempt) (bool, error)
}

// InboxEvent is a webhook event waiting for the worker. Body is dropped
// once the event is processed.
type InboxEvent struct {
	ID              shared.ID
	ProviderEventID string
	Type            string
	Body            []byte
	ReceivedAt      time.Time
	Attempts        int
}

// Inbox is the webhook inbox of one store, read and closed by the worker in
// the store's system scope. Only the webhook function writes events.
type Inbox interface {
	// Pending returns the events neither processed nor given up on that are
	// due by now (never tried, or their retry time is not after now),
	// oldest first, at most limit (0 for all).
	Pending(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]InboxEvent, error)
	// Processed closes an event and drops its body.
	Processed(ctx context.Context, tenant shared.TenantID, id shared.ID, at time.Time) error
	// Failed counts a failed try, keeps the first 500 characters of the
	// reason, and leaves the event pending until next.
	Failed(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, next time.Time) error
	// Postpone leaves an open event pending until next without counting a
	// try: the provider was down, which says nothing about the event.
	Postpone(ctx context.Context, tenant shared.TenantID, id shared.ID, next time.Time) error
	// GaveUp counts a last failed try and closes the event at at, as failed:
	// its body is dropped and the first 500 characters of the reason kept.
	GaveUp(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, at time.Time) error
}

// MonthFee is one month of the Taxa do Encomendo report, in the store's
// time zone (ADR 0039 section 4).
type MonthFee struct {
	// Month is the first day of the month.
	Month shared.CivilDate
	// Payments counts the attempts whose money was accepted that month.
	Payments int
	// Received is what the clients paid, card cost included, less the fee:
	// what the store receives before the provider's own tariffs.
	Received shared.Money
	// Fee is the Taxa do Encomendo on those payments; FeeReturned the part
	// given back by refunds.
	Fee, FeeReturned shared.Money
}

// Reports reads the owner's report across a store's attempts.
type Reports interface {
	// MonthFees returns one row per month from the month of since up to now
	// (months with no payment left out), newest first, with months cut in
	// zone. Only the owner's use case calls it.
	MonthFees(ctx context.Context, tenant shared.TenantID, since time.Time, zone *time.Location) ([]MonthFee, error)
}

// OrderDocuments reads the CPF or CNPJ a store page order keeps (ADR 0042),
// by the order's plain tracking token, in a store page scope: the
// store_order_document function of 0032, opened by the server
// (PERSONAL_DATA_KEYS). ok is false for a token that names no order of the
// store, and for an order without a document. The document goes to Asaas
// only, as a typed CPF does.
type OrderDocuments interface {
	OrderDocument(ctx context.Context, token shared.Secret) (doc customer.Document, ok bool, err error)
}

// OrderDue is what an order still asks, read from the order context.
type OrderDue struct {
	Order  shared.OrderID
	Number string // "P-0231"
	// CustomerName is the order's customer, read only in a staff scope (the
	// worker and the store page leave it empty): Hoje's lines name them.
	CustomerName string
	// Currency is the order's currency.
	Currency string
	// DepositOwed is what is still owed of the sinal, zero when it is paid or
	// none is due; BalanceDue what is still owed of the whole order; Total
	// the order's total.
	DepositOwed, BalanceDue, Total shared.Money
	// AwaitingDeposit is true while a sinal is owed, so the store page asks
	// for it first.
	AwaitingDeposit bool
	// Closed is true for a cancelled or handed over order; Cancelled for a
	// cancelled one.
	Closed, Cancelled bool
	// Checkout is the order's term under "Pagar ao fazer o pedido" (ADR
	// 0046), nil for none: while it awaits, the store page asks exactly its
	// kind and amount; once expired, a payment that arrives goes back by
	// itself.
	Checkout *DueCheckout
}

// DueCheckout is an order's checkout term as the charge context reads it.
type DueCheckout struct {
	State     order.CheckoutState
	Kind      order.PaymentKind
	Amount    shared.Money
	ExpiresAt time.Time
	Late      order.LatePayment
}

// awaiting reports whether d waits for its checkout payment.
func (d OrderDue) awaiting() bool {
	return d.Checkout != nil && d.Checkout.State == order.CheckoutAwaiting && !d.Closed
}

// expired reports whether the system cancelled d unpaid, so a payment that
// arrives is refunded by itself (ADR 0046 section 4).
func (d OrderDue) expired() bool {
	return d.Checkout != nil && d.Checkout.State == order.CheckoutExpired
}

// LateNote is what became of a payment the provider confirmed after the
// system cancelled an unpaid checkout order: State, and with
// order.LateRefunded the refund's amount, method and time.
type LateNote struct {
	Tenant shared.TenantID
	Order  shared.OrderID
	State  order.LatePayment
	Amount shared.Money
	Method order.PaymentMethod
	At     time.Time
}

// OnlinePayment is a confirmed Asaas payment to record on its order.
type OnlinePayment struct {
	Tenant       shared.TenantID
	Order        shared.OrderID
	Kind         order.PaymentKind
	Amount       shared.Money // towards the order
	CardCost     shared.Money // paid on top, zero for a Pix
	Method       order.PaymentMethod
	Installments int
	Charge       shared.ChargeID
	Attempt      shared.ChargeAttemptID
	At           time.Time
}

// OrderPayments is the order side of payments, implemented over app/order
// in adapter/inproc (a context never calls another's service directly). It
// runs in the scope of the transaction it is called in: DueFor in a staff,
// store page or system scope; the others in the store's system scope.
type OrderPayments interface {
	// DueFor reads what the order still owes. It returns an error matching
	// shared.ErrNotFound for an order of another store.
	DueFor(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (OrderDue, error)
	// RecordOnlinePayment records the payment as the system and says
	// whether it confirmed the sinal. It returns order.ErrPaymentExceedsDue
	// when it no longer fits, and order.ErrOrderClosed for a closed order.
	RecordOnlinePayment(ctx context.Context, p OnlinePayment) (payment shared.PaymentID, depositConfirmed bool, err error)
	// RefundOnlinePayment applies a refund Asaas confirmed, as the system,
	// and reports whether it voided the payment.
	RefundOnlinePayment(ctx context.Context, tenant shared.TenantID, order shared.OrderID, payment shared.PaymentID, amount shared.Money, at time.Time) (voided bool, err error)
	// ExpiredCheckouts lists, as the system, up to limit of the store's
	// orders still awaiting their checkout payment past their deadline
	// (ADR 0046 section 4).
	ExpiredCheckouts(ctx context.Context, tenant shared.TenantID, limit int) ([]shared.OrderID, error)
	// ExpireCheckout cancels such an order as the system; one paid,
	// released or closed meanwhile is left alone.
	ExpireCheckout(ctx context.Context, tenant shared.TenantID, order shared.OrderID) error
	// NoteLatePayment records on an expired order what became of a payment
	// made after its cancel; a state already noted changes nothing.
	NoteLatePayment(ctx context.Context, n LateNote) error
}

// StoreFacts are the store's own facts the charge use cases need.
type StoreFacts struct {
	// Slug is the store's address name.
	Slug string
	// Zone is the store's time zone, which cuts the months of the fee
	// report.
	Zone *time.Location
	// FeeRate is the store's Taxa do Encomendo, tenants.fee_basis_points
	// (ADR 0048 choice E). Every new attempt is priced at it, and the store
	// functions refuse an attempt at any other rate. It never reaches a
	// store page answer (rule 7).
	FeeRate charge.FeeRate
}

// Store reads the store of the transaction's scope (staff, store page or
// system). *apptenancy.Service answers it through adapter/inproc.
type Store interface {
	Facts(ctx context.Context) (StoreFacts, error)
}

// CheckLimiter bounds how often the store page may ask the provider about
// one attempt: a read-back by the client's own page is a read of Asaas.
type CheckLimiter interface {
	// Allow reports whether one more read of the attempt may go to the
	// provider now, and counts it when it may.
	Allow(ctx context.Context, tenant shared.TenantID, attempt shared.ChargeAttemptID) (bool, error)
}
