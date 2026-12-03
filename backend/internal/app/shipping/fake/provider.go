package fake

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Melhor Envio's status words the fake moves a cart item through.
const (
	statusPending     = "pending"
	statusReleased    = "released"
	statusGenerated   = "generated"
	statusPosted      = "posted"
	statusDelivered   = "delivered"
	statusUndelivered = "undelivered"
	statusCanceled    = "canceled"
)

// CartItem is a label the fake Melhor Envio holds, as a test reads it.
type CartItem struct {
	ID, Tag, Protocol, Status, Tracking string
	Price                               shared.Money
	Input                               appshipping.CartInput
}

type cartItem struct {
	CartItem
	paidAt, generatedAt, postedAt, deliveredAt, canceledAt time.Time
}

// Provider is an appshipping.Provider that plays Melhor Envio: a cart, a
// balance, labels that move pending, released, generated, posted and
// delivered, and answers a test can break. A write that "loses its answer"
// (LoseAnswer) happens at Melhor Envio and then fails for the caller, which
// is what a timeout after a write looks like and what a retry must survive.
// It never prints a token.
type Provider struct {
	mu       sync.Mutex
	clock    appshared.Clock
	options  []shipping.Option
	balance  shared.Money
	fails    map[string]error
	lost     map[string]error
	block    bool
	revoked  bool
	items    map[string]*cartItem
	nextItem int
	nextTok  int
	calls    map[string]int
	pays     map[string]int
	calcs    []appshipping.CalcInput
	inTx     []string
}

var _ appshipping.Provider = (*Provider)(nil)

// NewProvider returns a Provider with a balance of R$ 1.000,00 and no options.
func NewProvider(clock appshared.Clock) *Provider {
	bal, _ := shared.NewMoney(100000, shipping.Currency) // a valid code
	return &Provider{
		clock: clock, balance: bal, fails: map[string]error{}, lost: map[string]error{},
		items: map[string]*cartItem{}, calls: map[string]int{}, pays: map[string]int{},
	}
}

// SetOptions sets what Calculate offers (one per service).
func (p *Provider) SetOptions(opts ...shipping.Option) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.options = slices.Clone(opts)
}

// SetBalance sets the account's balance.
func (p *Provider) SetBalance(m shared.Money) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.balance = m
}

// Fail makes every later call of the method return err; nil heals it.
func (p *Provider) Fail(method string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		delete(p.fails, method)
		return
	}
	p.fails[method] = err
}

// LoseAnswer makes the next call of the write method happen at Melhor Envio
// and then return err, once.
func (p *Provider) LoseAnswer(method string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lost[method] = err
}

// BlockCalculate makes Calculate wait until its context ends, as a slow
// Melhor Envio does, and then fail as unavailable.
func (p *Provider) BlockCalculate(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.block = on
}

// Revoke makes every call that takes a token fail as unauthorized, as when the
// owner revokes the app; false heals it.
func (p *Provider) Revoke(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.revoked = on
}

// Calls returns how many times the method was called.
func (p *Provider) Calls(method string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[method]
}

// Checkouts returns how many times the cart item was paid.
func (p *Provider) Checkouts(id string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pays[id]
}

// CalcInputs returns the input of every Calculate call.
func (p *Provider) CalcInputs() []appshipping.CalcInput {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.calcs)
}

// CallsInTx returns the methods that were called with a database transaction
// open: no use case may call Melhor Envio inside one.
func (p *Provider) CallsInTx() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.inTx)
}

// Items returns every cart item, by id.
func (p *Provider) Items() []CartItem {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]CartItem, 0, len(p.items))
	for _, it := range p.items {
		out = append(out, it.CartItem)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Post marks the label posted at at, with the tracking code.
func (p *Provider) Post(id, code string, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if it := p.items[id]; it != nil {
		it.Status, it.Tracking, it.postedAt = statusPosted, code, at
	}
}

// Deliver marks the label delivered at at.
func (p *Provider) Deliver(id string, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if it := p.items[id]; it != nil {
		it.Status, it.deliveredAt = statusDelivered, at
	}
}

// Undeliver marks the label undelivered.
func (p *Provider) Undeliver(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if it := p.items[id]; it != nil {
		it.Status = statusUndelivered
	}
}

// begin counts a call and returns the failure set for it, if any.
func (p *Provider) begin(ctx context.Context, method string, access *appshipping.Secret) error {
	p.calls[method]++
	if sharedfake.InTx(ctx) {
		p.inTx = append(p.inTx, method)
	}
	if access != nil && (p.revoked || access.IsZero()) {
		return fmt.Errorf("%s: %w", method, appshipping.ErrProviderUnauthorized)
	}
	if err := p.fails[method]; err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	return nil
}

// lostAnswer returns the one-shot lost answer of the write method, if any.
func (p *Provider) lostAnswer(method string) error {
	err, ok := p.lost[method]
	if !ok {
		return nil
	}
	delete(p.lost, method)
	return fmt.Errorf("%s: %w", method, err)
}

// AuthorizeURL implements appshipping.Provider.
func (p *Provider) AuthorizeURL(state string) string {
	return "https://melhorenvio.test/oauth/authorize?state=" + state
}

func (p *Provider) tokens() appshipping.Tokens {
	p.nextTok++
	return appshipping.Tokens{
		Access:          appshipping.NewSecret("access-" + strconv.Itoa(p.nextTok)),
		Refresh:         appshipping.NewSecret("refresh-" + strconv.Itoa(p.nextTok)),
		AccessExpiresIn: 30 * 24 * time.Hour,
	}
}

// Exchange implements appshipping.Provider.
func (p *Provider) Exchange(ctx context.Context, code string) (appshipping.Tokens, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Exchange", nil); err != nil {
		return appshipping.Tokens{}, err
	}
	if code == "" {
		return appshipping.Tokens{}, fmt.Errorf("Exchange: %w", appshipping.NewRefusedError([]string{"invalid code"}, nil))
	}
	return p.tokens(), nil
}

// Refresh implements appshipping.Provider.
func (p *Provider) Refresh(ctx context.Context, refresh appshipping.Secret) (appshipping.Tokens, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Refresh", &refresh); err != nil {
		return appshipping.Tokens{}, err
	}
	return p.tokens(), nil
}

// Account implements appshipping.Provider.
func (p *Provider) Account(ctx context.Context, access appshipping.Secret) (appshipping.Account, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Account", &access); err != nil {
		return appshipping.Account{}, err
	}
	return appshipping.Account{Name: "Loja Teste", Email: "loja@exemplo.com.br"}, nil
}

// Balance implements appshipping.Provider.
func (p *Provider) Balance(ctx context.Context, access appshipping.Secret) (shared.Money, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Balance", &access); err != nil {
		return shared.Money{}, err
	}
	return p.balance, nil
}

// Calculate implements appshipping.Provider.
func (p *Provider) Calculate(ctx context.Context, access appshipping.Secret, in appshipping.CalcInput) ([]shipping.Option, error) {
	p.mu.Lock()
	err := p.begin(ctx, "Calculate", &access)
	p.calcs = append(p.calcs, in)
	block := p.block
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if block {
		<-ctx.Done()
		return nil, fmt.Errorf("Calculate: %w: %w", appshipping.ErrProviderUnavailable, ctx.Err())
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []shipping.Option
	for _, o := range p.options {
		if in.ServiceID != "" && o.Service != in.ServiceID {
			continue
		}
		o.Packed = clonePacked(o.Packed)
		out = append(out, o)
	}
	return out, nil
}

func clonePacked(vs []shipping.Volume) []shipping.Volume {
	out := slices.Clone(vs)
	for i := range out {
		out[i].Products = slices.Clone(out[i].Products)
	}
	return out
}

// AddToCart implements appshipping.Provider. It does not look for an item
// with the same tag, as Melhor Envio does not: a second call makes a second
// item, which is what a retry that skips FindInCart would cause.
func (p *Provider) AddToCart(ctx context.Context, access appshipping.Secret, in appshipping.CartInput) (appshipping.CartItem, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "AddToCart", &access); err != nil {
		return appshipping.CartItem{}, err
	}
	p.nextItem++
	price, _ := shared.NewMoney(1500, shipping.Currency) // a valid code
	it := &cartItem{CartItem: CartItem{
		ID: "ME-" + strconv.Itoa(p.nextItem), Tag: in.Tag, Protocol: "ORD-" + strconv.Itoa(p.nextItem),
		Status: statusPending, Price: price, Input: in,
	}}
	p.items[it.ID] = it
	if err := p.lostAnswer("AddToCart"); err != nil {
		return appshipping.CartItem{}, err
	}
	return appshipping.CartItem{ID: it.ID, Protocol: it.Protocol, Price: it.Price}, nil
}

// FindInCart implements appshipping.Provider.
func (p *Provider) FindInCart(ctx context.Context, access appshipping.Secret, tag string) (appshipping.CartItem, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "FindInCart", &access); err != nil {
		return appshipping.CartItem{}, false, err
	}
	for _, id := range p.sortedIDs() {
		if it := p.items[id]; it.Tag == tag && it.Status != statusCanceled {
			return appshipping.CartItem{ID: it.ID, Protocol: it.Protocol, Price: it.Price}, true, nil
		}
	}
	return appshipping.CartItem{}, false, nil
}

func (p *Provider) sortedIDs() []string {
	ids := make([]string, 0, len(p.items))
	for id := range p.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// RemoveFromCart implements appshipping.Provider: only an unpaid item can go.
func (p *Provider) RemoveFromCart(ctx context.Context, access appshipping.Secret, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "RemoveFromCart", &access); err != nil {
		return err
	}
	it := p.items[id]
	if it == nil {
		return fmt.Errorf("RemoveFromCart: %w", appshipping.ErrProviderNotFound)
	}
	if it.Status != statusPending {
		return fmt.Errorf("RemoveFromCart: %w", appshipping.NewRefusedError([]string{"the label is already paid"}, nil))
	}
	delete(p.items, id)
	return nil
}

// OrderStatus implements appshipping.Provider.
func (p *Provider) OrderStatus(ctx context.Context, access appshipping.Secret, id string) (appshipping.ProviderOrder, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "OrderStatus", &access); err != nil {
		return appshipping.ProviderOrder{}, err
	}
	it := p.items[id]
	if it == nil {
		return appshipping.ProviderOrder{}, fmt.Errorf("OrderStatus: %w", appshipping.ErrProviderNotFound)
	}
	return orderOf(it), nil
}

func orderOf(it *cartItem) appshipping.ProviderOrder {
	return appshipping.ProviderOrder{
		Status: it.Status, Tracking: it.Tracking, PaidAt: it.paidAt, GeneratedAt: it.generatedAt,
		PostedAt: it.postedAt, DeliveredAt: it.deliveredAt, CanceledAt: it.canceledAt,
	}
}

// Checkout implements appshipping.Provider: it pays the pending items from the
// balance, or none of them and ErrInsufficientBalance when it falls short. A
// payment of an item already paid is counted again, so a test sees a double
// payment.
func (p *Provider) Checkout(ctx context.Context, access appshipping.Secret, ids []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Checkout", &access); err != nil {
		return err
	}
	var total int64
	for _, id := range ids {
		it := p.items[id]
		if it == nil {
			return fmt.Errorf("Checkout: %w", appshipping.ErrProviderNotFound)
		}
		total += it.Price.Cents()
	}
	if total > p.balance.Cents() {
		return fmt.Errorf("Checkout: %w", appshipping.ErrInsufficientBalance)
	}
	p.balance, _ = p.balance.Sub(mustBRL(total)) // both are BRL
	for _, id := range ids {
		it := p.items[id]
		p.pays[id]++
		it.Status, it.paidAt = statusReleased, p.clock.Now()
	}
	return p.lostAnswer("Checkout")
}

func mustBRL(cents int64) shared.Money {
	m, _ := shared.NewMoney(cents, shipping.Currency) // a valid code
	return m
}

// Generate implements appshipping.Provider.
func (p *Provider) Generate(ctx context.Context, access appshipping.Secret, ids []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Generate", &access); err != nil {
		return err
	}
	for _, id := range ids {
		it := p.items[id]
		if it == nil || it.Status != statusReleased {
			return fmt.Errorf("Generate: %w", appshipping.NewRefusedError([]string{"the label is not paid"}, nil))
		}
	}
	for _, id := range ids {
		p.items[id].Status, p.items[id].generatedAt = statusGenerated, p.clock.Now()
	}
	return p.lostAnswer("Generate")
}

// Print implements appshipping.Provider.
func (p *Provider) Print(ctx context.Context, access appshipping.Secret, ids []string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Print", &access); err != nil {
		return "", err
	}
	for _, id := range ids {
		if it := p.items[id]; it == nil || it.generatedAt.IsZero() {
			return "", fmt.Errorf("Print: %w", appshipping.NewRefusedError([]string{"the label is not generated"}, nil))
		}
	}
	return "https://melhorenvio.test/print/" + ids[0], nil
}

// Track implements appshipping.Provider.
func (p *Provider) Track(ctx context.Context, access appshipping.Secret, ids []string) (map[string]appshipping.ProviderOrder, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Track", &access); err != nil {
		return nil, err
	}
	out := make(map[string]appshipping.ProviderOrder, len(ids))
	for _, id := range ids {
		if it := p.items[id]; it != nil {
			out[id] = orderOf(it)
		}
	}
	return out, nil
}

// Cancel implements appshipping.Provider: a paid label is cancelled and its
// price goes back to the balance.
func (p *Provider) Cancel(ctx context.Context, access appshipping.Secret, id, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin(ctx, "Cancel", &access); err != nil {
		return err
	}
	it := p.items[id]
	if it == nil {
		return fmt.Errorf("Cancel: %w", appshipping.ErrProviderNotFound)
	}
	if it.Status == statusPosted || it.Status == statusDelivered || it.Status == statusUndelivered {
		return fmt.Errorf("Cancel: %w", appshipping.NewRefusedError([]string{"the label is already posted"}, nil))
	}
	if it.Status == statusReleased || it.Status == statusGenerated {
		p.balance, _ = p.balance.Add(it.Price) // both are BRL
	}
	it.Status, it.canceledAt = statusCanceled, p.clock.Now()
	return p.lostAnswer("Cancel")
}
