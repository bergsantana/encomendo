package order

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// StorePlaceInput is "Fazer pedido". The client sends no terms: the store's
// are used (ADR 0033). A delivery names the frete option it chose, never a
// price: the server prices it (ADR 0038). With none, the frete is "a
// combinar" only when the store has no option for the CEP at all (A12).
type StorePlaceInput struct {
	Lines          []LineRequest
	Handover       order.Handover
	ShippingOption shipping.OptionID
	// Address is where to deliver: required for a delivery, refused for a
	// pickup. Kept on the order only, never added to the customer; its ID
	// and Label are ignored.
	Address     *order.DeliveryAddress
	Contact     ContactInput
	Expected    ExpectedQuote
	Idempotency appshared.IdempotencyKey
	// Measurement is set only with "Aceitar" on the measuring notice (ADR
	// 0043, phase 4); it is ignored while the store does not measure.
	Measurement *MeasurementInput
	// WhatsappNews is the checked box "Quero receber novidades da loja pelo
	// WhatsApp" (ADR 0043, phase 5): it opens the store's aceite for the
	// typed WhatsApp, in the order's transaction, while the store asks. An
	// unchecked box changes nothing: it is never a stop.
	WhatsappNews bool
}

// ContactInput is what the client typed in "Seus dados".
type ContactInput struct {
	Name, Phone, Email string
	Note               string        // "Observação para a loja"
	Document           DocumentInput // "CPF ou CNPJ", required (ADR 0042)
}

// ExpectedQuote is the total and the ready-by date of the quote the client
// saw, and whether it asked the payment at checkout ("Fazer pedido e
// pagar"; ADR 0046); nil Checkout is not checked (a page built before it).
type ExpectedQuote struct {
	TotalCents int64
	ReadyBy    shared.CivilDate
	Checkout   *bool
}

// StorePlacedView is the confirmation of a store page order. It never
// carries what the store knows of the customer.
type StorePlacedView struct {
	Number string
	// Total includes the frete; Deposit does not (ADR 0038).
	Total shared.Money
	// Handover, Freight and Shipping say how it goes: the confirmation says
	// "Frete a combinar com a loja" for a delivery with no option.
	Handover order.Handover
	Freight  shared.Money
	Shipping *StoreShippingChoice
	Deposit  shared.Money // "Pague o sinal para confirmar"
	// NoDepositDue is "Pedido confirmado" instead of "Pague o sinal": the
	// order asks for no sinal, and the system releases it in a moment (ADR
	// 0039 section 9). A replay reads it from the order as it is now.
	NoDepositDue bool
	ReadyBy      shared.CivilDate
	// Lines are the cart as it was placed, priced as the quote showed it,
	// for the confirmation email; none on a replay.
	Lines []StoreQuoteLine
	// TrackingURL is the order's link, in the first answer only: the server
	// keeps only its hash, so a replay has none.
	TrackingURL string
	Replayed    bool
	// ContactEmail is the email the client typed, for "Enviamos a
	// confirmação para {email}"; empty on a replay.
	ContactEmail string
	// PaymentTerm is the payment the order waits for (ADR 0046); every new
	// order has one (ADR 0048), a replay of one already paid or released
	// has none.
	PaymentTerm *StoreCheckoutView
}

// pt-BR refusals of the checkout (docs/product/design-document.md,
// Finalizar).
const (
	msgStorePhone      = "Informe seu WhatsApp."
	msgStorePhoneBad   = "Confira o número: use DDD e 8 ou 9 dígitos."
	msgStoreAddress    = "Informe o endereço de entrega."
	msgStoreAddressNot = "O endereço é só para entrega."
)

// Place implements ForStorefront ("Fazer pedido"), in one transaction:
//   - a replay of the Idempotency-Key answers the order without its link;
//   - the lines come from the published catalog only, the terms are the
//     store's, the customer is found by phone only and keeps its name;
//   - the order starts at the first awaiting_deposit status, whatever
//     "Liberar compras antes do sinal" says, with no sourcing;
//   - a store that does not take orders now (takesOrders) saves nothing and
//     returns ErrStoreNotTakingOrders, checked before anything is built;
//   - every order is placed under the checkout term (ADR 0048 section 2);
//   - a total or ready-by date other than in.Expected saves nothing and
//     returns a *QuoteChangedError with the new quote;
//   - a logged-in client's account claims it in the same transaction.
//
// The request hash of the key includes the client account, so another
// account (or none) replaying it is appshared.ErrIdempotencyKeyReused. It
// returns ErrIdempotencyKeyRequired, a *shared.ValidationError on contact,
// address or lines, and the catalog's refusal of an item not on the page.
func (f *Storefront) Place(ctx context.Context, in StorePlaceInput) (StorePlacedView, error) {
	s := f.s
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return StorePlacedView{}, err
	}
	if in.Idempotency.IsZero() {
		return StorePlacedView{}, ErrIdempotencyKeyRequired
	}
	p, err := s.checkPlace(in)
	if err != nil {
		return StorePlacedView{}, err
	}
	p.caller, p.key = caller, storeKey(in.Idempotency, caller)
	var out StorePlacedView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		w, err := s.storeCtx(ctx)
		if err != nil {
			return err
		}
		if replayed, ok, err := s.replayPlace(ctx, p.key); err != nil || ok {
			out = replayed
			return err
		}
		out, err = s.place(ctx, in, p, w)
		return err
	})
	return out, err
}

// placing is what Place checked before its transaction.
type placing struct {
	caller   authz.StoreCaller
	key      appshared.IdempotencyKey
	contact  order.PlacedContact
	phone    string
	document customer.Document
	address  *order.DeliveryAddress
}

// checkPlace checks what the client typed: every field error at once.
func (s *Service) checkPlace(in StorePlaceInput) (placing, error) {
	var errs []error
	contact, err := order.NewPlacedContact(in.Contact.Name, in.Contact.Email, in.Contact.Note)
	errs = append(errs, err)
	phone := strings.TrimSpace(in.Contact.Phone)
	switch {
	case phone == "":
		errs = append(errs, shared.NewValidationError(shared.FieldError{Field: "contact.phone", Message: msgStorePhone}))
	case !shared.ValidWhatsAppPhone(phone):
		errs = append(errs, shared.NewValidationError(shared.FieldError{Field: "contact.phone", Message: msgStorePhoneBad}))
	}
	doc, err := customer.ParseDocument("contact.document", in.Contact.Document.Kind, in.Contact.Document.Value)
	errs = append(errs, err)
	addr, err := s.storeAddress(in)
	errs = append(errs, err)
	if err := shared.MergeValidation(errs...); err != nil {
		return placing{}, err
	}
	return placing{contact: contact, phone: phone, document: doc, address: addr}, nil
}

// storeAddress checks the delivery address as the customer's address
// fields are checked, named address.<field>.
func (s *Service) storeAddress(in StorePlaceInput) (*order.DeliveryAddress, error) {
	switch {
	case in.Handover == order.HandoverPickup && in.Address != nil:
		return nil, shared.NewValidationError(shared.FieldError{Field: "address", Message: msgStoreAddressNot})
	case in.Handover == order.HandoverDelivery && in.Address == nil:
		return nil, shared.NewValidationError(shared.FieldError{Field: "address", Message: msgStoreAddress})
	case in.Address == nil:
		return nil, nil
	}
	a := *in.Address
	a.ID, a.Label = shared.AddressID(s.d.IDs.NewID()), storeAddressLabel
	checked, err := customer.CheckNewAddress(0, customer.AddressSpec(a))
	var ve *shared.ValidationError
	if errors.As(err, &ve) {
		fields := make([]shared.FieldError, len(ve.Fields))
		for i, f := range ve.Fields {
			fields[i] = shared.FieldError{Field: "address." + f.Field, Message: f.Message}
		}
		return nil, shared.NewValidationError(fields...)
	}
	if err != nil {
		return nil, err
	}
	d := order.DeliveryAddress(checked)
	// The UF is the CEP's, never the client's word (code design section 11, H1).
	if err := shipping.CheckStateMatchesCEP(d.CEP, d.State, "address.state"); err != nil {
		return nil, err
	}
	return &d, nil
}

// storeKeyPrefix starts every store page key, so store page keys never
// meet staff ones and 0021's successor can fence the store page scope to
// them (security review of 7.5, idempotency hand-off).
const storeKeyPrefix = "s:"

// storeKey binds k to the store page and to the logged-in client, so a key
// is never replayed for another account, for no account, or as a staff
// request (ADR 0033, Idempotency). The key itself becomes storeKeyPrefix
// and its SHA-256 in base64url: 45 characters, within the column's 128.
func storeKey(k appshared.IdempotencyKey, c authz.StoreCaller) appshared.IdempotencyKey {
	h := sha256.New()
	h.Write([]byte("store-page-order\x00"))
	h.Write(k.RequestHash[:])
	if !c.Client.IsZero() {
		h.Write([]byte(c.Client.String()))
	}
	copy(k.RequestHash[:], h.Sum(nil))
	name := sha256.Sum256([]byte(k.Key))
	k.Key = storeKeyPrefix + base64.RawURLEncoding.EncodeToString(name[:])
	return k
}

// replayPlace answers a key already used: the order's number, totals and
// date as the client views show them now, without the tracking link, which
// can't be shown again. A key that made anything else was reused.
func (s *Service) replayPlace(ctx context.Context, k appshared.IdempotencyKey) (StorePlacedView, bool, error) {
	resource, ok, err := s.d.Idempotency.Recall(ctx, k)
	if err != nil || !ok {
		return StorePlacedView{}, false, err
	}
	id, err := shared.ParseOrderID(resource)
	if err != nil {
		return StorePlacedView{}, false, appshared.ErrIdempotencyKeyReused
	}
	rec, err := s.d.Repo.ClientOrder(ctx, id)
	if errors.Is(err, shared.ErrNotFound) || (err == nil && rec.Origin != order.OriginStore) {
		return StorePlacedView{}, false, appshared.ErrIdempotencyKeyReused
	}
	if err != nil {
		return StorePlacedView{}, false, fmt.Errorf("replay order %s: %w", id, err)
	}
	a, err := clientAmountsOf(rec)
	if err != nil {
		return StorePlacedView{}, false, err
	}
	v := StorePlacedView{
		Number: rec.Number.String(), Total: a.total, Handover: rec.Handover, Freight: rec.Freight, Shipping: recordChoice(rec),
		Deposit: a.deposit, NoDepositDue: a.deposit.IsZero(), ReadyBy: rec.Promise, Replayed: true,
	}
	if c := clientCheckout(rec, a); c != nil && c.State == order.CheckoutAwaiting {
		v.PaymentTerm = &StoreCheckoutView{Kind: c.Kind, Amount: c.Amount, ExpiresAt: c.ExpiresAt, Whole: c.Whole}
	}
	return v, true, nil
}

// place builds, checks and stores the new order, then claims it for a
// logged-in client: the order, its lines, items and created entry go in
// before the claim, as store_order_is_new needs (code design 2.2,
// Amendments).
func (s *Service) place(ctx context.Context, in StorePlaceInput, p placing, w writeCtx) (StorePlacedView, error) {
	takes, err := s.takesOrders(ctx)
	if err != nil {
		return StorePlacedView{}, err
	}
	if !takes {
		return StorePlacedView{}, ErrStoreNotTakingOrders
	}
	o, token, onShelf, err := s.buildStore(ctx, in, p, w)
	if err != nil {
		return StorePlacedView{}, err
	}
	if err := checkPlaced(o, onShelf, in.Expected); err != nil {
		return StorePlacedView{}, err
	}
	if err := s.storePlaced(ctx, o, p.key); err != nil {
		return StorePlacedView{}, err
	}
	placed := placedOrder{order: o, w: w, phone: p.phone}
	if err := s.measurePlaced(ctx, in.Measurement, placed); err != nil {
		return StorePlacedView{}, err
	}
	if err := s.newsPlaced(ctx, in.WhatsappNews, placed); err != nil {
		return StorePlacedView{}, err
	}
	if !p.caller.Client.IsZero() {
		if err := s.claimAtCheckout(ctx, o, token, p.caller.Client, w); err != nil {
			return StorePlacedView{}, err
		}
	}
	link, err := s.d.Tracking.URL(w.facts.Slug, token)
	if err != nil {
		return StorePlacedView{}, fmt.Errorf("tracking url: %w", err)
	}
	t := o.Terms()
	return StorePlacedView{
		Number: o.Number().String(), Total: total(o), Handover: t.Handover, Freight: t.Freight, Shipping: storeChoice(t.Shipping),
		Deposit: o.DepositDue(), NoDepositDue: o.NoDepositDue(), ReadyBy: o.Promise(),
		Lines: storeQuoteView(o, onShelf).Lines, TrackingURL: link, ContactEmail: p.contact.Email.String(),
		PaymentTerm: placedCheckout(o),
	}, nil
}

// storePlaced inserts the new store page order, remembers its idempotency
// key and publishes its events.
func (s *Service) storePlaced(ctx context.Context, o *order.Order, key appshared.IdempotencyKey) error {
	if err := s.d.Repo.InsertFromStore(ctx, o); err != nil {
		return fmt.Errorf("insert store page order: %w", err)
	}
	if err := s.d.Idempotency.Remember(ctx, key, o.ID().String(), idempotencyTTL); err != nil {
		return fmt.Errorf("remember idempotency key: %w", err)
	}
	return s.publish(ctx, placedEvents(o))
}

// placedEvents are the events of a new store page order: order.created,
// and order.placed_without_deposit when it asks for no sinal. The store
// page scope can't write what a release sets off (purchases, stock,
// production), so the worker releases it on that event
// (System.ReleaseWithoutDeposit; ADR 0039 section 9).
func placedEvents(o *order.Order) []appshared.Event {
	wf := o.Workflow()
	events := []appshared.Event{order.Created{Order: o.ID(), Number: o.Number(), Workflow: wf.ID(), Version: wf.Version(), Origin: o.Origin()}}
	if o.AwaitsSystemRelease() {
		events = append(events, order.PlacedWithoutDeposit{Order: o.ID()})
	}
	return events
}

// buildStore makes the order in memory: the published lines, the store's
// terms, the customer of the phone, the store's next number and a tracking
// token.
func (s *Service) buildStore(ctx context.Context, in StorePlaceInput, p placing, w writeCtx) (*order.Order, shared.Secret, map[shared.OrderItemID]bool, error) {
	lines, err := s.storeLines(ctx, in.Lines)
	if err != nil {
		return nil, shared.Secret{}, nil, err
	}
	terms, err := storeTerms(w.facts, lines, in.Handover, p.address)
	if err != nil {
		return nil, shared.Secret{}, nil, err
	}
	if terms, err = s.placeShipping(ctx, w, lines, terms, in); err != nil {
		return nil, shared.Secret{}, nil, err
	}
	// Matched by phone only; the stored name stays, and nothing of the
	// customer comes back (ADR 0033). The customer gets the typed document
	// only when it had none; the order always keeps the typed one (ADR 0042).
	cust, differs, err := s.d.Customers.ForStoreOrder(ctx, p.phone, p.contact.Name.String(), p.document)
	if err != nil {
		return nil, shared.Secret{}, nil, fmt.Errorf("customer of the store page order: %w", err)
	}
	number, err := s.d.Repo.NextNumber(ctx, p.caller.Tenant)
	if err != nil {
		return nil, shared.Secret{}, nil, fmt.Errorf("next order number: %w", err)
	}
	token, err := s.d.Secrets.NewSecret(ctx)
	if err != nil {
		return nil, shared.Secret{}, nil, fmt.Errorf("tracking token: %w", err)
	}
	contact := p.contact
	o, onShelf, err := s.newStoreOrder(ctx, storeDraft{
		tenant: p.caller.Tenant, lines: lines, terms: terms, customer: cust,
		number: number, tracking: token.Hash(), contact: &contact, document: p.document, differs: differs,
	}, w)
	return o, token, onShelf, err
}

// placeShipping gives a store page order its frete (ADR 0038, A12): the
// option the client chose, priced by the server, or, on a delivery with none
// chosen, "a combinar" when the store has no option for the CEP at all. A
// delivery with options and none chosen is a validation error on
// "shippingOptionId"; an option with a pickup too. An option a fresh quote no
// longer has is an error matching ErrShippingOptionGone.
func (s *Service) placeShipping(ctx context.Context, w writeCtx, lines []order.LineSpec, t order.Terms, in StorePlaceInput) (order.Terms, error) {
	if in.Handover != order.HandoverDelivery {
		if in.ShippingOption != "" {
			return order.Terms{}, shared.NewValidationError(shared.FieldError{Field: "shippingOptionId", Message: msgShippingDelivery})
		}
		return t, nil
	}
	cep, ok := shared.NormalizeCEP(t.Address.CEP)
	if !ok {
		return order.Terms{}, shared.NewValidationError(shared.FieldError{Field: "address.cep", Message: msgCEP})
	}
	if in.ShippingOption == "" {
		return t, s.requireStoreChoice(ctx, lines, cep)
	}
	return s.storeShipping(ctx, w, lines, t, cep, in.ShippingOption)
}

// claimAtCheckout links the new order to the logged-in client's account,
// through the same store function as a later claim, and keeps the
// aggregate in step. A new order can only be claimed now: any other
// outcome is a bug.
func (s *Service) claimAtCheckout(ctx context.Context, o *order.Order, token shared.Secret, account shared.ClientAccountID, w writeCtx) error {
	outcome, err := s.d.Repo.Claim(ctx, token, account, w.now)
	if err != nil {
		return fmt.Errorf("claim the new order %s: %w", o.ID(), err)
	}
	if outcome != ClaimClaimed {
		return fmt.Errorf("claim the new order %s: %s", o.ID(), outcome)
	}
	return o.Claimed(account, w.now)
}
