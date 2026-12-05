package charge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ForStorefront is what the store page asks of payments (ADR 0039 section
// 2). Every method calls authz.RequireStore first, so a staff or system
// caller and any scope but a store page's are refused. Every answer is the
// client's own: the amount due, the ways to pay, the Pix code or invoice
// link of the client's own attempt, never the fee, the account, a cost or
// anything staff-only (rule 7). The payer's CPF only passes to Asaas.
type ForStorefront interface {
	// PaymentOptions says what is due and how it can be paid.
	PaymentOptions(ctx context.Context, token shared.Secret) (OptionsView, error)
	// PayPix opens, or reuses, a Pix code for what is due.
	PayPix(ctx context.Context, in PixInput) (PixView, error)
	// PayCard opens, or reuses, a card payment in 1 to 12 installments.
	PayCard(ctx context.Context, in CardInput) (CardView, error)
	// Check reads the client's own pending attempt back from Asaas, so a
	// lost webhook only delays the payment.
	Check(ctx context.Context, token shared.Secret) (CheckView, error)
}

// Storefront implements ForStorefront over the Service's ports.
type Storefront struct{ s *Service }

var _ ForStorefront = (*Storefront)(nil)

// Storefront returns the store page's side of the service.
func (s *Service) Storefront() *Storefront { return &Storefront{s: s} }

// DueView is what the page asks the client to pay now.
type DueView struct {
	Kind   order.PaymentKind
	Amount shared.Money
	// Charge is the staff's open Cobrança being asked, zero when the page
	// asks by itself (the sinal, or the whole order when no sinal is due).
	Charge shared.ChargeID
	// ExpiresAt is when a staff Cobrança stops being payable ("Vale até").
	ExpiresAt time.Time
}

// PixView is a Pix code to show: the image, the "copia e cola" text and when
// it stops working.
type PixView struct {
	Charge    shared.ChargeID
	Attempt   shared.ChargeAttemptID
	Amount    shared.Money
	Payload   string
	ImagePNG  string // base64 of a PNG, no data: prefix
	ExpiresAt time.Time
	// Expired is true for a code past its time: the page offers "Gerar
	// outro código".
	Expired bool
}

// CardView is where the client goes to type the card.
type CardView struct {
	Charge       shared.ChargeID
	Attempt      shared.ChargeAttemptID
	InvoiceURL   string
	Installments int
	// Amount counts towards the order; CardCost is the "Acréscimo do
	// cartão" the client pays on top; Total is what the card is charged.
	Amount, CardCost, Total shared.Money
	// ReturnDropped is true when Asaas would not return the client to the
	// tracking page: the page opens the invoice in a new tab and keeps
	// checking (ADR 0039, answer 22).
	ReturnDropped bool
}

// OptionsView is the payment block of the confirmation, tracking page and
// Minhas encomendas.
type OptionsView struct {
	// Enabled is false while the store's account is not approved or nothing
	// can be paid online: the page shows the amounts and "Falar com a loja".
	Enabled bool
	Number  string
	// Due is nil when nothing is due.
	Due *DueView
	// Minimum is the least that is paid online; BelowMinimum is true when
	// what is due is under it, and the page keeps the manual flow.
	Minimum      shared.Money
	BelowMinimum bool
	// Installments are the lines of "Em quantas vezes?", 1x to 12x, priced
	// by the store's setting. Empty when Due is nil or below the minimum.
	Installments []charge.InstallmentLine
	// ClientPaysInterest is true when a card line may cost more than the
	// amount: the client pays the installment cost, or anticipation while
	// it is on (ADR 0048 section 5). False means "sem juros".
	ClientPaysInterest bool
	// Pix is the client's own open Pix code, if one is pending.
	Pix *PixView
	// Card is the client's own open card payment, if one is pending.
	Card *CardView
}

// CheckView is what a check found.
type CheckView struct {
	// Recorded is true when a Cobrança of the order is paid on the order.
	Recorded bool
	// Seen is true when Asaas says the client's attempt was paid and the
	// order will show it in seconds.
	Seen bool
	// Throttled is true when the read was skipped for asking too often.
	Throttled bool
}

// target is what a store page call found out about the order, in one
// transaction.
type target struct {
	tenant   shared.TenantID
	order    shared.OrderID
	due      OrderDue
	settings StoreSettings
	key      StoreKey
	charges  []StoreCharge
	kind     order.PaymentKind
	amount   shared.Money
	staff    shared.ChargeID // the staff Cobrança asked, if any
	expires  time.Time
	current  *StoreCharge // the open Cobrança for kind and amount, if any
}

// PaymentOptions implements ForStorefront. It returns ErrOrderNotFound for
// an unknown token; a store with no approved account, or an order that owes
// nothing, is a view with Enabled false.
func (f *Storefront) PaymentOptions(ctx context.Context, token shared.Secret) (OptionsView, error) {
	s := f.s
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return OptionsView{}, err
	}
	v := OptionsView{Minimum: money(charge.MinOnlineCents, Currency)}
	var t target
	var found bool
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		t, found, err = s.target(ctx, caller.Tenant, token, shared.ChargeID{})
		return err
	})
	if err != nil || !found {
		return v, err
	}
	v.Number, v.ClientPaysInterest = t.due.Number, t.settings.clientPays()
	v.Due = &DueView{Kind: t.kind, Amount: t.amount, Charge: t.staff, ExpiresAt: t.expires}
	v.BelowMinimum = !charge.PayableOnline(t.amount)
	v.Enabled = !v.BelowMinimum
	if v.Enabled {
		v.Installments = f.lines(ctx, t)
		now := s.d.Clock.Now()
		v.Pix, v.Card = pendingOf(t, now)
		t.capPix(v.Pix, now)
	}
	return v, nil
}

// lines prices the installments of the amount due with the store's card
// terms (cardTerms), or the configured tables when its key can't be opened.
func (f *Storefront) lines(ctx context.Context, t target) []charge.InstallmentLine {
	terms := f.s.fallbackTerms(t.settings)
	if plain, err := f.s.d.Vault.Open(t.key.Ciphertext, t.key.KeyID, AccountBind(t.tenant, t.key.Account)); err == nil {
		terms = f.s.cardTerms(ctx, t.tenant, t.settings, NewSecret(string(plain)))
	}
	lines, err := charge.InstallmentLines(t.amount, charge.MaxInstallmentsFor(t.amount), terms)
	if err != nil {
		return nil
	}
	return lines
}

// pendingOf returns the client's own pending Pix or card attempt of the
// current Cobrança.
func pendingOf(t target, now time.Time) (*PixView, *CardView) {
	if t.current == nil {
		return nil, nil
	}
	for _, a := range t.current.Attempts {
		if a.State != charge.AttemptPending {
			continue
		}
		if a.Method == charge.MethodPix {
			return pixView(t.current, a, now), nil
		}
		return nil, cardView(t.current, a)
	}
	return nil, nil
}

func pixView(c *StoreCharge, a StoreAttempt, now time.Time) *PixView {
	return &PixView{
		Charge: c.ID, Attempt: a.ID, Amount: c.Amount, Payload: a.PixPayload, ImagePNG: a.PixImage, ExpiresAt: a.PixExpiresAt,
		Expired: !a.PixExpiresAt.IsZero() && !now.Before(a.PixExpiresAt),
	}
}

func cardView(c *StoreCharge, a StoreAttempt) *CardView {
	total := money(c.Amount.Cents()+a.CardCost.Cents(), c.Amount.Currency())
	return &CardView{
		Charge: c.ID, Attempt: a.ID, InvoiceURL: a.InvoiceURL, Installments: a.Installments, Amount: c.Amount, CardCost: a.CardCost, Total: total,
	}
}

// target reads what the order asks the client for now: the staff Cobrança in
// asked or any open one, else the sinal, else the whole order. found is
// false when the account is not approved or the order owes nothing, and
// ErrOrderNotFound is returned for an unknown token.
func (s *Service) target(ctx context.Context, tenant shared.TenantID, token shared.Secret, asked shared.ChargeID) (target, bool, error) {
	t := target{tenant: tenant}
	settings, err := s.d.StoreCharges.Settings(ctx)
	if err != nil {
		return t, false, fmt.Errorf("read the payment settings: %w", err)
	}
	t.settings = settings
	id, ok, err := s.d.StoreCharges.OrderByToken(ctx, token)
	if err != nil {
		return t, false, fmt.Errorf("find the order: %w", err)
	}
	if !ok {
		return t, false, ErrOrderNotFound
	}
	t.order = id
	key, ok, err := s.d.StoreCharges.Key(ctx, token)
	if err != nil {
		return t, false, fmt.Errorf("read the account key: %w", err)
	}
	if !settings.Approved || !ok {
		return t, false, nil
	}
	t.key = key
	if t.due, err = s.d.Orders.DueFor(ctx, tenant, id); err != nil {
		return t, false, fmt.Errorf("read what the order owes: %w", err)
	}
	if t.charges, err = s.d.StoreCharges.Charges(ctx, token); err != nil {
		return t, false, fmt.Errorf("read the charges: %w", err)
	}
	return t, s.choose(&t, asked), nil
}

// choose fills the kind and amount: the asked or any open staff Cobrança
// that still fits, else what the page asks by itself. It reports whether
// something is due.
func (s *Service) choose(t *target, asked shared.ChargeID) bool {
	now := s.d.Clock.Now()
	if t.due.awaiting() {
		// Past its deadline the order takes no new payment: the worker
		// cancels it within minutes (ADR 0046 section 4).
		return now.Before(t.due.Checkout.ExpiresAt) && t.chooseCheckout(asked)
	}
	for i := range t.charges {
		c := &t.charges[i]
		staff := c.Origin == charge.OriginStaff
		if c.State != charge.StateOpen || (!c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt)) || (!asked.IsZero() && c.ID != asked) {
			continue
		}
		if staff && c.Amount.Cents() <= owedOf(t.due, c.Kind).Cents() && !t.due.Closed {
			t.kind, t.amount, t.staff, t.expires, t.current = c.Kind, c.Amount, c.ID, c.ExpiresAt, c
			return true
		}
	}
	if !asked.IsZero() || t.due.Closed {
		return false
	}
	switch {
	case t.due.DepositOwed.Cents() > 0:
		t.kind, t.amount = order.PaymentDeposit, t.due.DepositOwed
	case t.due.BalanceDue.Cents() > 0:
		t.kind, t.amount = order.PaymentBalance, t.due.BalanceDue
	default:
		return false
	}
	for i := range t.charges {
		if c := &t.charges[i]; c.Origin == charge.OriginStorePage && c.State == charge.StateOpen && c.Kind == t.kind {
			t.current = c
		}
	}
	return true
}

// PayPix implements ForStorefront. It opens, or finds, the Cobrança for
// what is due, and returns the open Pix code of the same amount when one
// still works; otherwise it creates the Asaas customer and payment with the
// Taxa do Encomendo as a fixed split, reads the Pix code and records the
// attempt. It returns ErrOrderNotFound, ErrOnlinePaymentOff (the account is
// not approved, or nothing is due), charge.ErrBelowMinimum, a
// ValidationError on "name" or "cpf", ErrAmountChanged and an error
// carrying MsgPaymentUnavailable when Asaas can't open the payment.
func (f *Storefront) PayPix(ctx context.Context, in PixInput) (PixView, error) {
	s := f.s
	p, err := s.prepare(ctx, in, charge.MethodPix, 1)
	if err != nil || p.reuse != nil {
		if p != nil && p.reuse != nil {
			now := s.d.Clock.Now()
			v := pixView(p.charge, *p.reuse, now)
			p.capPix(v, now)
			return *v, nil
		}
		return PixView{}, err
	}
	m, err := s.payAtProvider(ctx, p, s.mintPix)
	if err != nil {
		return PixView{}, err
	}
	v := PixView{
		Charge: p.charge.ID, Attempt: p.attempt, Amount: p.charge.Amount, Payload: m.payload, ImagePNG: m.image,
		ExpiresAt: m.refs.PixExpiry,
	}
	p.capPix(&v, s.d.Clock.Now())
	return v, nil
}

// PayCard implements ForStorefront: PayPix for a card in in.Installments (1
// to 12). The card is typed on Asaas's page, so no card number reaches
// Encomendo. Who pays the installment cost and anticipation are the store's
// settings; the card cost is computed here from the store's card terms
// (cardTerms), never sent by the client, and the attempt keeps the
// anticipation estimate while anticipation is on (ADR 0048 section 5).
// It returns the invoice URL, and ReturnDropped when Asaas would not return
// the client to the tracking page. A card attempt for the same installments
// that is still pending and unpaid at Asaas is reused.
func (f *Storefront) PayCard(ctx context.Context, in CardInput) (CardView, error) {
	s := f.s
	if in.Installments < 1 || in.Installments > charge.MaxInstallments {
		return CardView{}, invalid("installments", "Escolha de 1 a 12 parcelas.")
	}
	p, err := s.prepare(ctx, in.PixInput, charge.MethodCard, in.Installments)
	if err != nil {
		return CardView{}, err
	}
	if p.reuse != nil {
		if v, ok := s.reuseCard(ctx, p); ok {
			return v, nil
		}
	}
	p.terms = s.cardTerms(ctx, p.tenant, p.settings, p.secret)
	site := s.d.StoreOrigin(p.facts.Slug) + "/p/" + in.Token.Reveal()
	m, err := s.payAtProvider(ctx, p, s.mintCard(site))
	if err != nil {
		return CardView{}, err
	}
	return CardView{
		Charge: p.charge.ID, Attempt: p.attempt, InvoiceURL: m.created.InvoiceURL, Installments: in.Installments, Amount: p.price.Amount,
		CardCost: p.price.CardCost, Total: p.price.Total, ReturnDropped: m.created.ReturnDropped,
	}, nil
}

// reuseCard returns the pending card attempt as the page's answer, once
// Asaas confirms the payment is still open and not past its due day.
func (s *Service) reuseCard(ctx context.Context, p *prepared) (CardView, bool) {
	a := p.reuse
	pay, err := s.d.Provider.GetPayment(ctx, p.secret, a.ProviderPayment)
	if err != nil || pay.Status != StatusPending || pay.InvoiceURL == "" {
		return CardView{}, false
	}
	if !pay.DueDate.IsZero() && pay.DueDate.Before(s.d.Clock.Now().Add(-24*time.Hour)) {
		return CardView{}, false
	}
	return *cardView(p.charge, *a), true
}

// prepared is a store page payment checked and ready for the provider.
type prepared struct {
	target
	payer    Payer // the payer as Asaas gets it: the order's document when asked
	charge   *StoreCharge
	secret   Secret
	attempt  shared.ChargeAttemptID
	method   charge.Method
	installs int
	price    charge.Price
	// terms are the card terms a new card attempt is priced with; a Pix
	// ignores them.
	terms charge.CardTerms
	// facts are the store's: the slug of the return address and the fee
	// rate every new attempt is priced at (ADR 0048 choice E).
	facts StoreFacts
	token shared.Secret
	reuse *StoreAttempt
}

// prepare runs the checks and the database work before the provider call:
// the payer, the target, the Cobrança (opened if needed) and the key.
func (s *Service) prepare(ctx context.Context, in PixInput, method charge.Method, installments int) (*prepared, error) {
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return nil, err
	}
	if err := validatePayer(in.Payer); err != nil {
		return nil, err
	}
	p := &prepared{method: method, installs: installments, token: in.Token, payer: in.Payer}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		t, found, err := s.target(ctx, caller.Tenant, in.Token, in.Charge)
		if err != nil {
			return err
		}
		if !found {
			return ErrOnlinePaymentOff
		}
		if !charge.PayableOnline(t.amount) {
			return refuse(charge.ErrBelowMinimum, "amount", belowMinimumMessage())
		}
		p.target = t
		if p.facts, err = s.d.Store.Facts(ctx); err != nil {
			return fmt.Errorf("read the store: %w", err)
		}
		if err := s.orderDocument(ctx, p); err != nil {
			return err
		}
		return s.cobranca(ctx, p)
	})
	if err != nil {
		return nil, err
	}
	p.attempt = shared.ChargeAttemptID(s.d.IDs.NewID())
	return p, s.openSecret(p)
}

// cobranca finds the Cobrança to pay, opening the store page's own when
// there is none, and the attempt to reuse.
func (s *Service) cobranca(ctx context.Context, p *prepared) error {
	if p.current == nil {
		if err := s.openOwn(ctx, p); err != nil {
			return err
		}
	}
	if p.current.Amount != p.amount {
		return messageFor(MsgAmountChanged, ErrAmountChanged)
	}
	p.charge = p.current
	now := s.d.Clock.Now()
	for i := range p.charge.Attempts {
		a := &p.charge.Attempts[i]
		if a.State == charge.AttemptPending && a.Method == p.method && a.Installments == p.installs && !pixExpired(*a, now) {
			p.reuse = a
			return nil
		}
	}
	return nil
}

// openOwn opens the store page's own Cobrança for the target, or finds the
// one of that kind that is already open.
func (s *Service) openOwn(ctx context.Context, p *prepared) error {
	opened, err := s.d.StoreCharges.OpenCharge(ctx, p.token, shared.ChargeID(s.d.IDs.NewID()), p.kind, p.amount)
	if err != nil {
		return fmt.Errorf("open the charge: %w", err)
	}
	charges, err := s.d.StoreCharges.Charges(ctx, p.token)
	if err != nil {
		return fmt.Errorf("read the charges: %w", err)
	}
	for i := range charges {
		if c := &charges[i]; c.Origin == charge.OriginStorePage && c.State == charge.StateOpen && c.Kind == p.kind {
			p.current = c
		}
	}
	switch {
	case p.current != nil:
		return nil
	case !opened:
		return ErrOnlinePaymentOff
	}
	return errors.New("the charge just opened is not readable")
}

func pixExpired(a StoreAttempt, now time.Time) bool {
	return a.Method == charge.MethodPix && !a.PixExpiresAt.IsZero() && !now.Before(a.PixExpiresAt)
}

// openSecret opens the account key just before the provider call.
func (s *Service) openSecret(p *prepared) error {
	plain, err := s.d.Vault.Open(p.key.Ciphertext, p.key.KeyID, AccountBind(p.tenant, p.key.Account))
	if err != nil {
		return fmt.Errorf("open the account key: %w", err)
	}
	p.secret = NewSecret(string(plain))
	return nil
}

// validatePayer checks "Nome de quem paga" and the CPF or CNPJ. The message
// never repeats the document.
func validatePayer(p Payer) error {
	var errs []error
	if n := utf8.RuneCountInString(strings.TrimSpace(p.Name)); n < 2 || n > 100 {
		errs = append(errs, invalid("name", "Informe o nome de quem paga."))
	}
	_, valid := payerDocument(p.CPFCNPJ.Reveal())
	switch {
	case p.UseOrderDocument && strings.TrimSpace(p.CPFCNPJ.Reveal()) != "":
		errs = append(errs, invalid("cpf", msgBothDocuments))
	case p.UseOrderDocument:
	case !valid:
		errs = append(errs, invalid("cpf", MsgCheckCPF))
	}
	return shared.MergeValidation(errs...)
}

// The payment step's words for the order's own document (ADR 0042).
const (
	msgBothDocuments   = "Use o documento do pedido ou informe outro CPF, não os dois."
	msgNoOrderDocument = "Este pedido não tem CPF ou CNPJ. Informe o de quem paga."
)

// orderDocument puts the order's own CPF or CNPJ in p.payer when the payer
// asked for it ("Usar o CPF/CNPJ informado no pedido", ADR 0042). An order
// without one, or no reader wired, is a ValidationError on
// "useOrderDocument".
func (s *Service) orderDocument(ctx context.Context, p *prepared) error {
	if !p.payer.UseOrderDocument {
		return nil
	}
	if s.d.OrderDocuments == nil {
		return invalid("useOrderDocument", msgNoOrderDocument)
	}
	doc, ok, err := s.d.OrderDocuments.OrderDocument(ctx, p.token)
	if err != nil {
		return fmt.Errorf("read the order's document: %w", err)
	}
	if !ok {
		return invalid("useOrderDocument", msgNoOrderDocument)
	}
	p.payer.CPFCNPJ = NewSecret(doc.Reveal())
	return nil
}

// minted is a provider payment made for an attempt, ready to record: its
// refs, and a Pix's code.
type minted struct {
	created        ProviderPayment
	refs           charge.ProviderRefs
	payload, image string
}

// mintFunc makes the provider payment of a priced attempt.
type mintFunc func(ctx context.Context, p *prepared) (minted, error)

// mintPix makes a Pix payment and reads its code; a code that can't be
// read cancels the payment.
func (s *Service) mintPix(ctx context.Context, p *prepared) (minted, error) {
	created, err := s.createAtProvider(ctx, p, p.payer, "")
	if err != nil {
		return minted{}, err
	}
	code, err := s.d.Provider.PixCode(ctx, p.secret, created.ID)
	if err != nil {
		s.cancelQuietly(ctx, p.secret, charge.ProviderRefs{Payment: created.ID})
		return minted{}, s.storeProviderError(ctx, p, "read the Pix code", err)
	}
	refs := charge.ProviderRefs{Payment: created.ID, PixExpiry: code.ExpiresAt}
	return minted{created: created, refs: refs, payload: code.Payload, image: code.ImagePNGBase64}, nil
}

// mintCard makes a card payment on Asaas's page, which returns the client
// to site once paid.
func (s *Service) mintCard(site string) mintFunc {
	return func(ctx context.Context, p *prepared) (minted, error) {
		created, err := s.createAtProvider(ctx, p, p.payer, site)
		if err != nil {
			return minted{}, err
		}
		refs := charge.ProviderRefs{Payment: created.ID, Installment: created.InstallmentID, InvoiceURL: created.InvoiceURL}
		return minted{created: created, refs: refs}, nil
	}
}

// payAtProvider prices the attempt at the store's fee rate, makes its provider
// payment with mint and records it. A payment that can't be recorded is
// cancelled at Asaas, so no code is left that nobody can match.
//
// The race of ADR 0049 section 7: a plan change between pricing and
// recording changes tenants.fee_basis_points, and store_add_charge_attempt
// then refuses the attempt, whose Asaas payment already carries the old
// split. When the store's rate did change, the attempt is priced once more
// at the new rate, under a new id (the external reference of the new
// payment), and made again; a second refusal is final.
func (s *Service) payAtProvider(ctx context.Context, p *prepared, mint mintFunc) (minted, error) {
	for retried := false; ; retried = true {
		if err := s.price(p); err != nil {
			return minted{}, err
		}
		m, err := mint(ctx, p)
		if err != nil {
			return minted{}, err
		}
		ok, err := s.addAttempt(ctx, p, m)
		if err == nil && ok {
			return m, nil
		}
		s.cancelQuietly(ctx, p.secret, m.refs)
		if err != nil {
			return minted{}, messageFor(MsgPaymentUnavailable, fmt.Errorf("record the attempt: %w", err))
		}
		if retried || !s.rateMoved(ctx, p) {
			return minted{}, s.whyRefused(ctx, p)
		}
		p.attempt = shared.ChargeAttemptID(s.d.IDs.NewID())
	}
}

// price prices the attempt at p.facts.FeeRate, with the card terms for a
// card (a Pix ignores them).
func (s *Service) price(p *prepared) error {
	price, err := charge.PriceOf(charge.PriceSpec{
		Amount: p.charge.Amount, Method: p.method, Installments: p.installs, Terms: p.terms, FeeRate: p.facts.FeeRate,
	})
	if err != nil {
		return err
	}
	p.price = price
	return nil
}

// rateMoved reads the store's facts again and reports whether its fee rate
// is no longer the one the attempt was priced at, keeping the new facts in
// p when it moved. A read that fails reports no move: the refusal then
// stands as it was.
func (s *Service) rateMoved(ctx context.Context, p *prepared) bool {
	var facts StoreFacts
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		facts, err = s.d.Store.Facts(ctx)
		return err
	})
	if err != nil || facts.FeeRate == p.price.FeeRate {
		return false
	}
	p.facts = facts
	return true
}

// createAtProvider creates the Asaas customer and payment of an attempt
// priced by price, in no transaction. The attempt's id is the payment's
// external reference.
func (s *Service) createAtProvider(ctx context.Context, p *prepared, payer Payer, successURL string) (ProviderPayment, error) {
	customer, err := s.d.Provider.CreateCustomer(ctx, p.secret, CustomerInput{
		Name: strings.TrimSpace(payer.Name), CPFCNPJ: NewSecret(payerChars(payer.CPFCNPJ.Reveal())), Email: strings.TrimSpace(payer.Email),
	})
	if errors.Is(err, ErrProviderRefused) {
		// Asaas refused the payer, almost always the document. Its reasons
		// may echo it, so the client reads only the field message.
		return ProviderPayment{}, invalid("cpf", MsgCheckCPF)
	}
	if err != nil {
		return ProviderPayment{}, s.storeProviderError(ctx, p, "create the customer", err)
	}
	pay, err := s.d.Provider.CreatePayment(ctx, p.secret, PaymentInput{
		CustomerID: customer, Method: Method(p.method), AmountCents: p.price.Total.Cents(), Installments: p.installs,
		DueDate: s.d.Clock.Now(), Description: describe(p.due.Number, p.kind), ExternalReference: p.attempt.String(),
		Split:      Split{WalletID: s.d.FeeWalletID, FeeCents: p.price.Fee.Cents(), Description: "Taxa do Encomendo"},
		SuccessURL: successURL,
	})
	if err != nil {
		return ProviderPayment{}, s.storeProviderError(ctx, p, "create the payment", err)
	}
	return pay, nil
}

func describe(number string, kind order.PaymentKind) string {
	return "Pedido " + number + ": " + kindWord(kind)
}

// storeProviderError is the store page's answer to a provider failure: the
// pt-BR text, with the cause kept for logs. A key Asaas no longer accepts
// is reported to the worker through an event, because the store page scope
// can't change the account.
func (s *Service) storeProviderError(ctx context.Context, p *prepared, doing string, err error) error {
	if errors.Is(err, ErrProviderUnauthorized) {
		_ = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { // a lost event only delays the mark: the daily refresh finds it
			return s.d.Events.Publish(ctx, KeyRejected{Account: p.key.Account})
		})
	}
	return messageFor(MsgPaymentUnavailable, fmt.Errorf("%s: %w", doing, err))
}

// addAttempt records the attempt in its own transaction. It answers false
// when the store function refuses it.
func (s *Service) addAttempt(ctx context.Context, p *prepared, m minted) (bool, error) {
	var ok bool
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		ok, err = s.d.StoreCharges.AddAttempt(ctx, p.token, NewAttempt{
			ID: p.attempt, Charge: p.charge.ID, Method: p.method, Installments: p.installs, Price: p.price, Refs: m.refs,
			PixPayload: m.payload, PixImage: m.image,
		})
		return err
	})
	return ok, err
}

// whyRefused tells apart why the store function refused an attempt it was
// ready for: when the order still takes an online payment, but not of the
// amount the Cobrança asked, the order changed while the client paid
// (ErrAmountChanged, "O valor do pedido mudou."); otherwise it takes no
// online payment now (ErrOnlinePaymentOff). Found by the step 10.11 end to
// end, where the page could not word the refusal.
func (s *Service) whyRefused(ctx context.Context, p *prepared) error {
	var (
		now   target
		found bool
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		now, found, err = s.target(ctx, p.tenant, p.token, shared.ChargeID{})
		return err
	})
	if err == nil && found && now.amount != p.amount {
		return messageFor(MsgAmountChanged, ErrAmountChanged)
	}
	return ErrOnlinePaymentOff
}

// cancelQuietly cancels a provider payment nobody will pay, ignoring a
// failure: the payment then expires on its due day unpaid.
func (s *Service) cancelQuietly(ctx context.Context, key Secret, r charge.ProviderRefs) {
	if r.Installment != "" {
		_ = s.d.Provider.CancelInstallment(ctx, key, r.Installment)
		return
	}
	_ = s.d.Provider.CancelPayment(ctx, key, r.Payment)
}

// maxChecks is how many pending attempts one Check reads back.
const maxChecks = 3

// Check implements ForStorefront. For each pending attempt of the order's
// open Cobrança (at most 3) that the limiter allows, it reads the payment
// from Asaas with the store's key. When Asaas says it was paid it
// publishes PaymentSeen, which the worker turns into ApplyPayment: the
// store page scope can't write a payment, and recording stays on the one
// path the webhook uses. It returns ErrOrderNotFound for an unknown token.
func (f *Storefront) Check(ctx context.Context, token shared.Secret) (CheckView, error) {
	s := f.s
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return CheckView{}, err
	}
	var (
		charges []StoreCharge
		key     StoreKey
		hasKey  bool
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, ok, err := s.d.StoreCharges.OrderByToken(ctx, token); err != nil || !ok {
			if err == nil {
				err = ErrOrderNotFound
			}
			return err
		}
		if charges, err = s.d.StoreCharges.Charges(ctx, token); err != nil {
			return err
		}
		key, hasKey, err = s.d.StoreCharges.Key(ctx, token)
		return err
	})
	if err != nil {
		return CheckView{}, err
	}
	view := CheckView{}
	var pending []pendingRead
	for _, c := range charges {
		view.Recorded = view.Recorded || c.State == charge.StatePaid
		for _, a := range c.Attempts {
			if c.State == charge.StateOpen && a.State == charge.AttemptPending && len(pending) < maxChecks {
				pending = append(pending, pendingRead{charge: c.ID, attempt: a.ID, payment: a.ProviderPayment})
			}
		}
	}
	if !hasKey || len(pending) == 0 {
		return view, nil
	}
	return f.readBack(ctx, caller.Tenant, key, pending, view)
}

type pendingRead struct {
	charge  shared.ChargeID
	attempt shared.ChargeAttemptID
	payment string
}

// readBack asks Asaas about each pending attempt the limiter allows.
func (f *Storefront) readBack(ctx context.Context, tenant shared.TenantID, key StoreKey, pending []pendingRead, view CheckView) (CheckView, error) {
	s := f.s
	plain, err := s.d.Vault.Open(key.Ciphertext, key.KeyID, AccountBind(tenant, key.Account))
	if err != nil {
		return view, fmt.Errorf("open the account key: %w", err)
	}
	secret := NewSecret(string(plain))
	for _, r := range pending {
		if s.d.Limiter != nil {
			ok, err := s.d.Limiter.Allow(ctx, tenant, r.attempt)
			if err != nil {
				return view, fmt.Errorf("check the limit: %w", err)
			}
			if !ok {
				view.Throttled = true
				continue
			}
		}
		pay, err := s.d.Provider.GetPayment(ctx, secret, r.payment)
		if err != nil {
			continue // a read that failed only delays the answer; the webhook or the worker still records it
		}
		if !pay.Status.IsPaid() {
			continue
		}
		view.Seen = true
		err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
			return s.d.Events.Publish(ctx, PaymentSeen{Charge: r.charge, Attempt: r.attempt, ProviderPayment: r.payment})
		})
		if err != nil {
			return view, fmt.Errorf("publish the payment seen: %w", err)
		}
	}
	return view, nil
}

// chooseCheckout fills the kind and amount of an order awaiting its payment
// at checkout: exactly what the checkout asks (ADR 0046 section 3), on the
// store page's own Cobrança of that kind, payable until the order's
// deadline. Staff make no Cobrança for such an order.
func (t *target) chooseCheckout(asked shared.ChargeID) bool {
	c := t.due.Checkout
	t.kind, t.amount, t.expires = c.Kind, c.Amount, c.ExpiresAt
	for i := range t.charges {
		ch := &t.charges[i]
		if ch.Origin == charge.OriginStorePage && ch.State == charge.StateOpen && ch.Kind == t.kind {
			t.current = ch
		}
	}
	return asked.IsZero() || (t.current != nil && t.current.ID == asked)
}

// capPix keeps a Pix code of an order awaiting its checkout payment from
// saying it lasts past the order's deadline (ADR 0046 section 4).
func (t target) capPix(v *PixView, now time.Time) {
	if v == nil || !t.due.awaiting() || v.ExpiresAt.Before(t.due.Checkout.ExpiresAt) {
		return
	}
	v.ExpiresAt = t.due.Checkout.ExpiresAt
	v.Expired = !now.Before(v.ExpiresAt)
}
