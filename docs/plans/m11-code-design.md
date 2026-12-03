# Milestone 11 — code design

Written on Opus in step 11.1, against `feat/m11-shipping` at `4b4b7fe` (main at `c436936`, milestone 10 merged). It is the code-level design every step of `docs/plans/m11-shipping.md` builds from: packages, types, signatures, SQL, endpoints, problem codes, web files, file owners and test names. ADR 0038 holds the decisions; section 10 lists what this design adds to it. The contract (`docs/api/openapi.yaml`) was written from section 5 in this step, every new operation marked `x-unserved: "11.9"`.

If a step finds this design wrong, it stops and says so, then amends this file in the main session instead of redesigning.

**Three rules shape everything:**

- **No two contexts have ports to each other** (`backend/CLAUDE.md`). `app/order` calls `app/shipping` (quotes, the chosen option, typed codes, labels, the client's shipments). `app/shipping` never calls `app/order`: a posted label reaches the order through an outbox event that `cmd/worker` hands to `apporder.System`.
- **The store page scope reads no secret table.** It reads `shipping_rules` (allow-listed, read only) and the package columns of `items` and `kits` (already allow-listed), and reaches the origin CEP, the "Declarar" switch and the access token only through `store_shipping_source()`, a definer function. It never reads `shipping_settings`, `shipping_connections`, `shipments` or `shipment_events` directly.
- **The server prices everything.** The client sends an option id, never a price. Place and the admin save read the option from the quote cache or quote again, and refuse a price that moved (`409`).

```text
adapter/http ──► app/shipping ──Provider────────► adapter/melhorenvio (stdlib HTTP)  | mefake (dev, e2e)
                      ├──Vault──────────► adapter/secretbox (AES-256-GCM, SHIPPING_TOKEN_KEYS)
                      ├──Settings, Connections, Shipments, Events, StoreSource, ClientReads ──► adapter/postgres
                      ├──OAuthStates, ProviderBudget ──► adapter/redis
                      ├──appshared.Cache (quotes) ──► adapter/redis
                      └──StaffRoles ──► inproc ──► app/tenancy (callback's role check)
adapter/http ──► app/order ──Shipping──► inproc (order_shipping.go) ──► app/shipping (ForOrders)
                      └──Catalog (+Packages, parcels on every line) ──► inproc ──► app/catalog
adapter/http ──► app/storefront ──Orders (+ShippingQuote)──► inproc ──► app/order (ForStorefront)
adapter/http ──► app/clientarea ──Orders──► inproc ──► app/order (ForClients; shipments inside the view)
adapter/http ──► app/purchasing        (tracking code on the pedido de compra; no shipping port)
cmd/worker ──► app/shipping.System (apply events, poll, refresh) ──outbox shipping.shipment_posted──► relay ──► app/order.System.HandOverByCarrier
domain/catalog, domain/order, domain/purchasing ──import──► domain/shipping ──import──► domain/shared only
```

Direction check: `app/shipping` imports `domain/shipping`, `domain/identity`, `domain/shared`, `app/shared`. `app/order` imports `domain/shipping` (value types) and never `app/shipping`. `main.go` builds `app/shipping` first, then the inproc adapter, then `app/order`: no cycle.

---

## 1. Domain

### 1.1 `domain/shared` additions (step 11.2)

ADR 0038 keeps `domain/shipping` free of other contexts. Three pure checks it needs live today in `portal`, `customer` and `identity`; they move to `shared`, and the old callers call them (no behaviour change, their tests stay green):

- `taxid.go`: `ValidCPF(digits string) bool`, `ValidCNPJ(digits string) bool`, `Digits(s string) string` (keeps 0–9). From `portal/pix.go`, which calls them.
- `cep.go`: `NormalizeCEP(s string) (string, bool)` (8 digits after `Digits`), `ValidUF(s string) bool`, `UFs() []string` (the 27, sorted). From `customer/address.go`, which calls them.
- `email.go`: `ValidEmailSyntax(s string) bool`, the syntax rule `identity.ParseEmail` applies (ASCII, one `@`, 3–254). `identity.ParseEmail` calls it.

Tests: `TestValidCPF`, `TestValidCNPJ`, `FuzzDigits`, `TestNormalizeCEP`, `TestValidUF`, `TestValidEmailSyntax` (the cases moved from the three packages).

### 1.2 `domain/shipping` (step 11.2)

New package; `doc.go` says what it owns: packages, carriers, the store's origin and table, the Melhor Envio connection (ciphertext only), quote options and the order's choice, shipments and their tracking events. It imports `domain/shared` only.

#### `package.go`

```go
// Package is one product's box: weight in grams and the three sides in whole
// centimetres (ADR 0038). It is held by catalog.Item and, optionally,
// catalog.Kit ("Peso e medidas").
type Package struct{ weight, height, width, length int }

// Limits of a package: what any carrier Melhor Envio quotes could take at
// most. A carrier refuses a smaller limit itself, and its option is left out.
const (
	MaxWeightGrams = 100_000 // 100 kg
	MaxSideCm      = 200
)

// PackageInput is a form's four fields; all nil means no package.
type PackageInput struct{ WeightGrams, HeightCm, WidthCm, LengthCm *int }

// ParsePackage returns nil for an input with no field, a *Package for four
// valid fields, and a *shared.ValidationError on prefix (such as "package")
// otherwise:
//   - some fields and not others: prefix, "Preencha peso, altura, largura e comprimento, ou deixe todos em branco."
//   - prefix+".weightGrams" outside 1..MaxWeightGrams: "Use um peso de 1 g a 100 kg."
//   - prefix+".heightCm" / ".widthCm" / ".lengthCm" outside 1..MaxSideCm: "Use de 1 a 200 cm."
func ParsePackage(in PackageInput, prefix string) (*Package, error)

func RestorePackage(weightG, heightCm, widthCm, lengthCm int) (Package, error) // ErrInvalidPackage
func (p Package) WeightGrams() int
func (p Package) HeightCm() int
func (p Package) WidthCm() int
func (p Package) LengthCm() int
func (p Package) IsZero() bool
```

#### `carrier.go`

```go
// Carrier is a transportadora. The values are part of the API contract and
// of the shipments.carrier and supplier_orders.carrier CHECKs.
type Carrier string

const (
	CarrierCorreios Carrier = "correios"
	CarrierJadlog   Carrier = "jadlog"
	CarrierLoggi    Carrier = "loggi"
	CarrierJT       Carrier = "jet"   // J&T Express
	CarrierTotal    Carrier = "total" // Total Express
	CarrierOther    Carrier = "other" // "Outra": the name is typed
)

func Carriers() []Carrier                      // in the order above
func ParseCarrier(s string) (Carrier, error)   // ErrUnknownCarrier
func (c Carrier) Name() string                 // "Correios", "Jadlog", "Loggi", "J&T Express", "Total Express", "Outra"
// Site returns the carrier's public tracking page for code, and whether the
// code is in the address. The Correios page takes no code in its address, so
// the screens offer "Copiar código" and "Abrir site da transportadora"
// (ADR 0038). Other has no site.
func (c Carrier) Site(code string) (url string, withCode bool)
// NeedsRecipientDocument reports whether a Melhor Envio label of this
// carrier needs the recipient's CPF (ADR 0038 answer 11). The table lives in
// carriers_assumptions.go with a note to confirm each row in the sandbox.
func (c Carrier) NeedsRecipientDocument() bool
// OneVolumePerLabel reports whether the carrier takes one volume per cart
// item (Correios, J&T, Loggi), so a label purchase makes one shipment per
// packed volume; the others take every volume in one cart item.
func (c Carrier) OneVolumePerLabel() bool
// CarrierOfCompany maps Melhor Envio's company name (lower-cased; "correios",
// "jadlog", "loggi", "j&t", "total express") to a Carrier, Other for any other.
func CarrierOfCompany(name string) Carrier
```

`carriers_assumptions.go` holds the rows the sandbox step (11.14) confirms, one comment each:

| Carrier | Site | Code in URL | Needs CPF | One volume per label |
| --- | --- | --- | --- | --- |
| correios | `https://rastreamento.correios.com.br/app/index.php` | no | no | yes |
| jadlog | `https://www.jadlog.com.br/jadlog/tracking?cte={code}` [confirm] | yes | yes [confirm] | no |
| loggi | `https://www.loggi.com/rastreador/{code}` [confirm] | yes | yes [confirm] | yes |
| jet | `https://www.jtexpress.com.br/` [confirm a code URL] | no | yes [confirm] | yes |
| total | `https://totalexpress.com.br/rastreamento/` [confirm] | no | yes [confirm] | no |
| other | none | — | no | — |

An unconfirmed code URL stays code-less (the base site) until 11.14 confirms it; the screens then still offer "Copiar código".

#### `tracking_ref.go`

```go
// TrackingRef is a carrier and a tracking code ("Transportadora", "Código de
// rastreio"): what staff type on a hand-over or a pedido de compra.
type TrackingRef struct{ carrier Carrier; carrierName, code string }

// NewTrackingRef trims and upper-cases code. It returns a *shared.ValidationError on:
//   - "carrier": "Escolha a transportadora."
//   - "carrierName" (Other only, 1–40): "Informe o nome da transportadora." / "Use um nome de até 40 caracteres."
//   - "trackingCode": "Informe o código de rastreio."; 4–40 of [A-Z0-9-]:
//     "Use só letras, números e hífen, até 40 caracteres."; Correios, ^[A-Z]{2}[0-9]{9}[A-Z]{2}$:
//     "Confira o código: os dos Correios são como AA123456789BR."
func NewTrackingRef(carrier, carrierName, code string) (TrackingRef, error)
func RestoreTrackingRef(c Carrier, name, code string) TrackingRef
func (t TrackingRef) Carrier() Carrier
func (t TrackingRef) CarrierName() string // Carrier.Name(), or the typed name for Other
func (t TrackingRef) Code() string
func (t TrackingRef) IsZero() bool
```

#### `origin.go` and `settings.go`

```go
// Origin is the store's sender ("Endereço de envio"): what a label needs
// and the CEP a quote starts from. It is separate from portal.Info's free-text
// pickup address. The document is never shown to a client (rule 7).
type Origin struct {
	Name, Document, Phone, Email                                   string
	DocumentKind                                                   DocumentKind // cpf | cnpj
	PostalCode, Street, Number, Complement, District, City, State string
}

type OriginInput struct{ Name, Document, Phone, Email, PostalCode, Street, Number, Complement, District, City, State string }

// NewOrigin checks every field and returns a *shared.ValidationError naming
// "origin.<field>":
//   name 1–100: "Informe o nome de quem envia." / "Use um nome de até 100 caracteres."
//   document, CPF or CNPJ by length after shared.Digits, check digits: "Confira o CPF ou CNPJ."
//   phone, 10 or 11 digits: "Confira o telefone: use DDD e 8 ou 9 dígitos."
//   email: "Confira o e-mail."
//   postalCode: "Confira o CEP: use 8 dígitos."
//   street 1–200: "Informe a rua." / "Use uma rua de até 200 caracteres."
//   number 1–20: "Informe o número (ou S/N)." / "Use um número de até 20 caracteres."
//   complement 0–100: "Use um complemento de até 100 caracteres."
//   district 1–100: "Informe o bairro." / "Use um bairro de até 100 caracteres."
//   city 1–100: "Informe a cidade." / "Use uma cidade de até 100 caracteres."
//   state: "Escolha a UF."
func NewOrigin(in OriginInput) (Origin, error)

// Settings is a store's shipping settings: the origin, "Declarar o valor dos
// produtos" (on by default) and the "Tabela de frete". One version covers all
// three; the screen saves the origin and the switch together, and the table
// on its own (ADR 0038).
type Settings struct{ tenant shared.TenantID; origin *Origin; declareValue bool; rules []Rule; version int }

func NewSettings(tenant shared.TenantID) *Settings // no origin, declare on, no rules, version 1
func RestoreSettings(r SettingsRecord) (*Settings, error)
func (s *Settings) SetOrigin(o *Origin)            // nil clears it
func (s *Settings) SetDeclareValue(on bool)
func (s *Settings) ReplaceRules(rules []RuleInput, ids func() shared.ShippingRuleID) error // see Table
func (s *Settings) Origin() (Origin, bool)
func (s *Settings) DeclareValue() bool
func (s *Settings) Rules() []Rule
func (s *Settings) CheckVersion(expected int) error // shared.ErrVersionConflict
func (s *Settings) Version() int
func (s *Settings) Record() SettingsRecord
```

`domain/shared/id.go` gains `ShippingRuleID` and `ShipmentID` (the existing UUID id pattern).

#### `table.go` — "Tabela de frete"

```go
// RegionKind is how a rule names where it delivers.
type RegionKind string
const (
	RegionAll       RegionKind = "all"        // "Todo o Brasil"
	RegionStates    RegionKind = "states"     // "Estados (UF)"
	RegionCEPRanges RegionKind = "cep_ranges" // "Faixas de CEP"
)

// CEPRange is one inclusive range of 8-digit CEPs.
type CEPRange struct{ From, To string }

type RuleInput struct {
	ID         shared.ShippingRuleID // zero for a new rule
	Label      string
	Region     RegionKind
	States     []string
	CEPRanges  []CEPRange
	PriceCents int64
	Days       int
	FreeAbove  *int64 // "Grátis acima de", cents; nil for none
}

// Rule is one row of the table. Its price is in BRL (Melhor Envio and the
// store page quote in reais only).
type Rule struct{ /* id, label, region, states, ranges, price shared.Money, days int, freeAbove *shared.Money */ }

const (
	MaxRules      = 30
	MaxCEPRanges  = 20
	MaxRuleCents  = 1_000_000 // R$ 10.000,00
	MaxRuleDays   = 60
)

// ReplaceRules validates every rule and keeps their order. It returns a
// *shared.ValidationError on "rules" ("Use até 30 regras.") and on
// "rules[i].<field>":
//   label 1–40: "Informe o nome da regra." / "Use um nome de até 40 caracteres."
//   region: "Escolha a região."
//   states (RegionStates): none "Escolha ao menos uma UF."; unknown "Escolha UFs da lista."; repeated "Esta UF já está na regra."
//   cepRanges (RegionCEPRanges): none "Informe ao menos uma faixa de CEP."; over 20 "Use até 20 faixas de CEP.";
//     cepRanges[j].from / .to: "Confira o CEP: use 8 dígitos."; from > to on cepRanges[j]: "O CEP inicial vem antes do final."
//   priceCents 0..MaxRuleCents: "Use um frete de R$ 0,00 a R$ 10.000,00."
//   days 0..60: "Use de 0 a 60 dias úteis."
//   freeAboveCents ≥ 1 and ≤ 100_000_000_000: "Use um valor maior que zero."
// A rule of another kind ignores the other kind's fields (they are dropped).

// Specificity is how narrow a rule's region is: CEP ranges 3, UFs 2, all of Brazil 1.
func (r Rule) Specificity() int
// Matches reports whether the 8-digit cep is in the rule's region. stateOf
// is the destination's UF when known (the store page and the admin pass the
// address's UF; a quote by CEP alone passes "" and a RegionStates rule then
// matches by the CEP's UF range table in cep_states.go).
func (r Rule) Matches(cep, state string) bool

// TableOptions returns the options of the table for a destination and a cart
// value (the items' total): every matching rule of the most specific level
// that has a match (CEP range beats UF beats all of Brazil; several matching
// rules of that level make several options, in the table's order). A rule
// with FreeAbove at or below value costs zero and is marked Free.
func TableOptions(rules []Rule, cep, state string, value shared.Money) []Option
```

`cep_states.go` holds the Correios CEP ranges of each UF (a fixed, tested table), so a quote by CEP alone (item detail, cart) can match a UF rule.

#### `option.go` — quotes

```go
type Source string
const (
	SourceMelhorEnvio Source = "melhor_envio"
	SourceTable       Source = "table"
)

// OptionID names an option within one quote: "me-{serviceId}" or
// "rule-{ruleId}". Stable across quotes of the same cart, so a cached or a
// fresh quote finds the option the client chose. Valid as a cache key part.
type OptionID string

func MelhorEnvioOptionID(serviceID string) OptionID
func RuleOptionID(id shared.ShippingRuleID) OptionID
func ParseOptionID(s string) (OptionID, error) // ErrUnknownOption; ^(me-[0-9]{1,6}|rule-<uuid>)$

// Option is one quoted way to ship. Carrier is zero for a table option (the
// store's own delivery): CarrierName is then empty and ServiceName the rule's
// label.
type Option struct {
	ID          OptionID
	Source      Source
	Service     string // Melhor Envio's service id, or the rule id
	Carrier     Carrier
	CarrierName string // Melhor Envio's company name ("Correios")
	ServiceName string // "PAC", "SEDEX", or the rule label ("Entrega local")
	Price       shared.Money
	Days        int  // business days after it is sent: the top of Melhor Envio's custom range, or the rule's
	Free        bool // a table rule's "Grátis acima de" applied
	// Packed is Melhor Envio's packing of the cart for this service, for
	// the label; empty for a table option. Never sent to a client.
	Packed []Volume
}

// Volume is one box Melhor Envio packed: its size, weight and which products.
type Volume struct {
	Package  Package
	Products []VolumeProduct // Ref and Quantity
}

// SortOptions orders options by price, then days, then source (table first),
// then name: the merged list the screens show (ADR 0038).
func SortOptions(opts []Option)

// ProviderState says why Melhor Envio options are, or are not, in a quote.
type ProviderState string
const (
	ProviderOK              ProviderState = "ok"
	ProviderOff             ProviderState = "off"              // MELHOR_ENVIO_ENABLED is off
	ProviderNotConnected    ProviderState = "not_connected"
	ProviderReconnect       ProviderState = "reconnect"        // needs_reconnect, or the token expired
	ProviderNoOrigin        ProviderState = "no_origin"        // no origin CEP
	ProviderMissingPackages ProviderState = "missing_packages" // a product has no package
	ProviderUnavailable     ProviderState = "unavailable"      // timeout (3 s), 5xx, 429, refused token
	ProviderBusy            ProviderState = "busy"             // the store page's budget for this store is spent
)

// QuoteResult is a merged quote. Missing names the products without a
// package (their Ref), only with ProviderMissingPackages.
type QuoteResult struct {
	Options  []Option
	Provider ProviderState
	Missing  []string
	HasTable bool // the store has rules at all (matching or not)
}
```

#### `cart.go` — what is quoted

```go
// Parcel is one product line of a cart as Melhor Envio sees it: a kit with
// its own package (one box), or one catalog item. Value is the part of the
// line price this parcel carries, for "Declarar o valor dos produtos".
type Parcel struct {
	Ref      string   // "kit:{uuid}" or "item:{uuid}"; Melhor Envio's product id
	Name     string   // for the label's content declaration and "Sem peso e medidas: {itens}"
	Package  *Package // nil when the product has none
	Quantity int      // 1..99
	Value    shared.Money // the whole parcel's value (not per unit)
}

// LineShape is what LineParcels needs of a cart or order line.
type LineShape struct {
	KitRef     string   // "kit:{uuid}"; empty for a loose item
	KitName    string
	KitPackage *Package // the kit's own "Peso e medidas"; nil to ship it as its items
	Price      shared.Money
	Items      []ItemShape
}
type ItemShape struct {
	Ref       string // "item:{uuid}"
	Name      string
	Package   *Package
	Quantity  int
	UnitPrice shared.Money // the single-item price, to split a kit line's price
}

// LineParcels turns one line into parcels (ADR 0038 answer 14): a kit with
// its own package is one parcel of quantity 1 carrying the whole line price;
// a kit without one is one parcel per kit item, the line price split across
// them in proportion to UnitPrice × Quantity (SplitValue, largest remainder,
// so the parts add up to the line price); a loose item is one parcel of its
// quantity carrying the line price. Catalog (quotes) and order (labels) both
// call it, so a label packs what the quote priced.
func LineParcels(l LineShape) []Parcel
func SplitValue(total shared.Money, weights []int64) []shared.Money

// Cart is what a quote prices.
type Cart struct{ Parcels []Parcel; Value shared.Money /* the items' total */ }

// Quotable reports whether every parcel has a package, and the names of
// those that do not.
func (c Cart) Quotable() (bool, []string)
// Fingerprint is the cart's cache key part: SHA-256 hex of the parcels sorted
// by Ref, each with its package, quantity and, when declare is on, its value.
// A price, a package or the switch changing makes a new key.
func (c Cart) Fingerprint(declare bool) string
```

#### `choice.go` — the order's snapshot

```go
// Choice is the option an order took, snapshotted with where to and when it
// was quoted (ADR 0038). LinesKey is order.LinesKey of the lines it was
// quoted for: when the order's lines differ, the screens offer
// "Os itens mudaram. Recalcular frete?".
type Choice struct {
	Option     Option // Packed is not kept
	PostalCode string
	QuotedAt   time.Time
	LinesKey   string
}

// NewChoice checks the snapshot: a known source, a price ≥ 0 in BRL, days
// 0..90, an 8-digit CEP, a quoted time and a 64-hex LinesKey; ErrInvalidChoice.
func NewChoice(o Option, cep string, at time.Time, linesKey string) (Choice, error)
```

#### `connection.go`

```go
type ConnectionState string
const (
	ConnectionConnected      ConnectionState = "connected"
	ConnectionNeedsReconnect ConnectionState = "needs_reconnect"
)

// Sealed is a token as stored: AES-256-GCM ciphertext and the id of the key
// that sealed it. The domain never sees a plain token.
type Sealed struct{ Ciphertext []byte; KeyID string }

// RefreshWindow: the worker refreshes a connection whose access token
// expires within 7 days (ADR 0038). RefreshTokenLife is Melhor Envio's 45 days.
const (
	RefreshWindow    = 7 * 24 * time.Hour
	RefreshTokenLife = 45 * 24 * time.Hour
)

// Connection is the store's Melhor Envio account link. Disconnecting deletes it.
type Connection struct{ /* tenant, state, access, refresh Sealed, accessExpires, refreshExpires time.Time,
	accountName, accountEmail string, connectedBy shared.UserID, connectedAt, refreshedAt time.Time, version int */ }

type ConnectSpec struct {
	Tenant                        shared.TenantID
	Access, Refresh               Sealed
	AccessExpires, RefreshExpires time.Time
	AccountName, AccountEmail     string // from Melhor Envio's /me; shown to the owner only
	By                            shared.UserID
	Now                           time.Time
}

func Connect(s ConnectSpec) (*Connection, error)       // ErrInvalidConnection on a missing field
func RestoreConnection(r ConnectionRecord) (*Connection, error)
// Reconnect replaces the tokens after a new OAuth: state back to connected.
func (c *Connection) Reconnect(s ConnectSpec) error
// Refreshed stores renewed tokens; state connected.
func (c *Connection) Refreshed(access, refresh Sealed, accessExpires time.Time, now time.Time) error
// RefreshRefused marks needs_reconnect: "Reconecte o Melhor Envio para calcular fretes."
func (c *Connection) RefreshRefused(now time.Time)
// Usable reports connected and an access token valid at now.
func (c *Connection) Usable(now time.Time) bool
// DueForRefresh reports connected (or needs_reconnect with a refresh token
// still in its 45 days) and the access token expiring within RefreshWindow.
func (c *Connection) DueForRefresh(now time.Time) bool
```

#### `shipment.go` and `event.go`

```go
type ShipmentKind string
const (
	ShipmentTyped ShipmentKind = "typed" // a code staff typed (hand-over or "Informar código")
	ShipmentLabel ShipmentKind = "label" // a Melhor Envio label bought in Encomendo
)

// ShipmentState: a typed shipment is born posted. A label moves
// draft → cart → paid → generated → posted → delivered | undelivered, and to
// cancelled from draft, cart, paid or generated.
type ShipmentState string
const (
	StateDraft       ShipmentState = "draft"     // planned, nothing at Melhor Envio yet
	StateCart        ShipmentState = "cart"      // in the account's cart (POST /me/cart)
	StatePaid        ShipmentState = "paid"      // checkout from the balance
	StateGenerated   ShipmentState = "generated" // printable
	StatePosted      ShipmentState = "posted"
	StateDelivered   ShipmentState = "delivered"
	StateUndelivered ShipmentState = "undelivered"
	StateCancelled   ShipmentState = "cancelled"
)

// Shipment is one package of an order on its way (ADR 0038). A label
// purchase makes one per cart item: Volume is its place (1..n) in the
// purchase, Volumes how many boxes it holds.
type Shipment struct{ /* tenant, id, order, kind, state, ref TrackingRef (code may be empty until posted),
	service, serviceName string, providerOrderID, protocol string, volume, volumes int,
	labelCost *shared.Money (owner only), leaseUntil time.Time, postedAt, deliveredAt, cancelledAt time.Time,
	events []TrackingEvent, createdBy shared.UserID, createdAt time.Time, version int */ }

// NewTyped makes a typed shipment, posted at now. ErrInvalidShipment on a zero id, order or ref.
func NewTyped(tenant shared.TenantID, id shared.ShipmentID, order shared.OrderID, ref TrackingRef, by shared.UserID, now time.Time) (*Shipment, error)

// LabelPlan is one cart item of a purchase: which products, which boxes.
type LabelPlan struct{ Volume int; Volumes []Volume; Parcels []Parcel }
// PlanLabels splits a Melhor Envio option's packing into cart items: one per
// volume for a carrier that takes one volume per label, else one with all.
// ErrNothingPacked when the option has no volumes.
func PlanLabels(o Option, parcels []Parcel) ([]LabelPlan, error)

// NewLabel makes a draft label shipment of a purchase.
func NewLabel(tenant shared.TenantID, id shared.ShipmentID, order shared.OrderID, o Option, plan LabelPlan, by shared.UserID, now time.Time) (*Shipment, error)

// Lease takes the shipment for one purchase or cancel step until now+d; a
// shipment leased by an unexpired lease is ErrShipmentBusy. Release clears it.
func (s *Shipment) Lease(now time.Time, d time.Duration) error
func (s *Shipment) Release()

// The label steps. Each refuses a shipment not in the state before it
// (ErrShipmentState), so a retry repeats only the step that did not land.
func (s *Shipment) InCart(providerOrderID, protocol string, cost shared.Money) error // draft → cart
func (s *Shipment) Paid() error                                                     // cart → paid
func (s *Shipment) Generated() error                                                // paid → generated
func (s *Shipment) Cancel(now time.Time) error // draft|cart|paid|generated → cancelled; ErrShipmentState after posted
// Typed shipments are removed (a typo), never cancelled: CanRemove reports kind typed.
func (s *Shipment) CanRemove() bool

// ApplyEvent records a tracking event once per (kind, at) and moves the
// state forward only (posted < out_for_delivery < delivered | undelivered);
// cancelled from Melhor Envio's panel cancels a label not yet posted. A code
// carried by the event fills an empty code. It reports what changed and
// whether the shipment became posted now, so the app publishes
// ShipmentPosted once.
func (s *Shipment) ApplyEvent(e TrackingEvent) (Applied, error) // ErrNotLabel for a typed shipment
type Applied struct{ Recorded, BecamePosted bool }

// Final reports delivered, undelivered or cancelled: the poll skips it.
func (s *Shipment) Final() bool
```

```go
// EventKind is what the carrier reports. The client sees the first four
// ("Postado", "Saiu para entrega", "Entregue", "Não entregue"); cancelled is
// staff only.
type EventKind string
const (
	EventPosted         EventKind = "posted"
	EventOutForDelivery EventKind = "out_for_delivery" // no Melhor Envio event maps to it until 11.14 finds one
	EventDelivered      EventKind = "delivered"
	EventUndelivered    EventKind = "undelivered"
	EventCancelled      EventKind = "cancelled"
)
type EventSource string // "webhook" | "poll"
type TrackingEvent struct{ Kind EventKind; At time.Time; Source EventSource; Code string }
func NewTrackingEvent(kind EventKind, at time.Time, src EventSource, code string) (TrackingEvent, error)
// ClientKinds are the kinds a client may see.
func (k EventKind) ForClient() bool

// WebhookEvent is one verified webhook delivery, as adapter/melhorenvio
// parses it: the label's Melhor Envio order id and the event.
type WebhookEvent struct{ ProviderOrderID string; Event TrackingEvent }
```

`Shipment.Record() ShipmentRecord` and `RestoreShipment(r ShipmentRecord) (*Shipment, error)` follow the other aggregates; `ShipmentRecord` is also the read model the two apps hand each other.

#### `label.go` — the request app/order builds

```go
// Recipient is the label's "to": the order's customer and delivery address.
// Document is a CPF typed in "Comprar etiqueta" when the carrier needs it:
// sent to Melhor Envio and never stored or logged (ADR 0038 answer 11).
type Recipient struct {
	Name, Phone, Email string
	Document           Document // redacted in every format and in slog
	Address            Address
}
type Address struct{ PostalCode, Street, Number, Complement, District, City, State string }

// Document is a CPF or CNPJ that prints "[redacted]" (String, GoString,
// LogValue, MarshalText), like charge.Secret.
type Document struct{ digits string }
// ParseRecipientDocument: "recipientDocument", "Confira o CPF de quem recebe."
func ParseRecipientDocument(s string) (Document, error)
func (d Document) Reveal() string
func (d Document) IsZero() bool

// InvoiceKey is "Chave da nota fiscal": 44 digits, "A chave da nota fiscal tem 44 números."
func ParseInvoiceKey(s string) (string, error)

// LabelRequest is everything a label purchase needs, built by app/order.
type LabelRequest struct {
	Order       shared.OrderID
	OrderNumber string // "P-0231": Melhor Envio's tag, never shown to the carrier as anything else
	Choice      Choice
	Recipient   Recipient
	Parcels     []Parcel
	Value       shared.Money
	InvoiceKey  string // empty: declaração de conteúdo (non_commercial)
	By          shared.UserID
}
```

#### `errors.go`

`ErrInvalidPackage`, `ErrUnknownCarrier`, `ErrUnknownOption`, `ErrInvalidChoice`, `ErrInvalidConnection`, `ErrInvalidShipment`, `ErrShipmentState` ("shipping: the shipment is not in a state for this step"), `ErrShipmentBusy` (matches `shared.ErrConflict`), `ErrNotLabel`, `ErrNotTyped`, `ErrNothingPacked`. Each wraps `shared.ErrInvalid` or `shared.ErrConflict` as its doc comment says.

**Tests (11.2):** `TestParsePackage` (table: every message, partial input, limits), `TestCarrier_Site` (every carrier, Correios has no code), `TestCarrierOfCompany`, `TestNewTrackingRef` (table incl. Correios pattern, Other name), `TestNewOrigin` (every field message), `TestReplaceRules` (every message, 30 rules, 20 ranges, dropped fields), `TestRule_Matches` (UF, CEP range edges, all), `TestTableOptions_SpecificityAndFree` (CEP range beats UF beats all; two rules of one level make two options; "Grátis acima de" at and below the value), `TestCEPStates_TableCoversEveryUF`, `TestLineParcels` (kit with package, kit as items with a remainder, loose item), `FuzzSplitValue` (parts sum to the total, never negative), `TestCart_Fingerprint` (order-independent, declare switch, a package change), `TestSortOptions`, `TestNewChoice`, `TestConnection_Lifecycle` (connect, refresh, refused, usable, due), `TestShipment_LabelSteps` (every pair of state and step), `TestShipment_Lease`, `TestShipment_ApplyEvent` (repeats, out of order, forward only, code fill, cancelled after posted refused, BecamePosted once), `TestPlanLabels` (one volume per label, one item with all), `TestDocument_IsRedacted` (`%v`, `%#v`, slog JSON, json.Marshal).

### 1.3 `domain/catalog` (step 11.3)

- `ItemDetails` gains `Package *shipping.Package` (validated by the caller with `shipping.ParsePackage(in, "package")`; the app passes the parsed value). `Item.Package() (shipping.Package, bool)`. `ItemRecord.Package *shipping.Package`. `Item.Facts()` and `ItemFacts` gain `Package *shipping.Package`.
- `KitInput` gains `Package *shipping.Package`; `Kit.Package() (shipping.Package, bool)`; `KitRecord.Package`. A kit's package never comes from its items ("Deixe em branco para usar os itens do kit.").
- Neither changes a price, a sinal or a swap. Published or on-request items keep their package.
- **Tests:** `TestItem_Package_RoundTrip`, `TestKit_Package_Optional`, `TestItemFacts_CarriesPackage`.

### 1.4 `domain/order` (step 11.3)

**Terms and the store page (`terms.go`, `origin.go`):**

- `Terms` gains `Shipping *shipping.Choice`. `cloneTerms` copies it.
- `Terms.check` adds: a choice needs `HandoverDelivery` (`shipping`, "O frete por transportadora é só para entrega."), and the choice's price is BRL in the order's currency (`freightCents`, existing `msgCurrency`).
- `checkOrigin` for `OriginStore` replaces "no freight or discount" with: no discount; the freight is zero without a choice, and equals the choice's price with one (`shared.ErrInvalid` otherwise: "a store page order's frete comes from a quote"). Still no staff author and no sourcing. An admin order may carry a choice with any freight (staff adjust it, ADR 0038 answer 4).
- `func LinesKey(specs []LineSpec) string` and `(o *Order) LinesKey() string`: SHA-256 hex over the lines in order, each its kit id (or none), its items' catalog ids, quantities and option choice ids, and its price. The app stamps it on a new `shipping.Choice`.
- `(o *Order) ShippingStale() bool`: a choice whose `LinesKey` differs from the order's, or whose `PostalCode` differs from the delivery address's CEP — "Os itens mudaram. Recalcular frete?".

**The sinal leaves the frete out (`pricing.go`):**

```go
// DepositBase is what the sinal is a percent of: the total less the frete,
// that is subtotal − discount (ADR 0038 answer 3, amending ADR 0030; the
// base ADR 0039 section 9 anticipated). Never below zero: a discount never
// passes the subtotal.
func (o *Order) DepositBase() shared.Money

// DepositDue returns (DepositBase × DepositPercent), half up to the cent.
// Once confirmed it stays the frozen amount, never above DepositBase: a
// later change adds to the balance, not to the deposit (ADR 0030).
func (o *Order) DepositDue() shared.Money
```

`DepositPercentFor`, `NoDepositDue`, `depositReached`, `DepositPaid`, `DepositOwed` keep their code; they follow `DepositDue`. `BalanceDue`, `RefundDue` and `Total` still count the frete. `app/order.clientAmountsOf` uses the same base (`subtotal − discount`), with the frozen deposit capped at that base (step 11.6).

**Hand-over by carrier (`carrier.go`, new):**

```go
// NoteTrackingCode records a code staff typed for a delivery order
// ("Informar código de rastreio", or the fields of "Marcar como entregue"):
// a tracking_code history entry. ErrNotDelivery for a pickup
// ("O código de rastreio é só para pedidos com entrega.") and ErrOrderClosed
// once cancelled. The shipment itself is the shipping context's.
func (o *Order) NoteTrackingCode(ref shipping.TrackingRef, by shared.Principal, now time.Time) error

// CarrierHandover is what HandOverByCarrier did.
type CarrierHandover struct {
	Moved   bool          // the order went to its handed-over status
	Result  AdvanceResult // when Moved
	Noted   bool          // not moved: carrier_posted_at set, for Hoje
	Already bool          // handed over or cancelled before: nothing changed
}

// HandOverByCarrier is the system's move when Melhor Envio reports a label
// posted (ADR 0038 answer 13): to the first status of phase handed_over, as
// Advance with HandoverDelivery and no user, when a staff member could make
// that move now (the workflow allows it from the current status and every
// guard holds: deposit, items, balance). Otherwise it sets carrierPostedAt
// and writes carrier_posted (To: the status it is still in), and Hoje shows "Pedido P-0231 postado, mas ainda
// em {status}" until staff move it. A second call after either is a no-op
// (Already, or Noted again without a second entry).
func (o *Order) HandOverByCarrier(ref shipping.TrackingRef, today shared.CivilDate, now time.Time) (CarrierHandover, error)

// CarrierPostedAt returns when the carrier posted an order not yet handed over.
func (o *Order) CarrierPostedAt() (time.Time, bool)
// AwaitsHandoverAfterPost reports an open order, not handed over, whose label was posted.
func (o *Order) AwaitsHandoverAfterPost() bool
```

`HandOverByCarrier` finds the target with the phase, never a key (rule 9). Its status entry has no user and carries the carrier and code ("O sistema moveu para {status}: postado pela transportadora").

**History (`history.go`):** kinds `HistoryTrackingCode = "tracking_code"` (by the user) and `HistoryCarrierPosted = "carrier_posted"` (no user). `HistoryEntry` gains `Carrier shipping.Carrier`, `CarrierName string`, `TrackingCode string`, set on those two kinds and on a status entry made by `HandOverByCarrier`.

**Events (`events.go`):** none new in `order`. (The posted event is the shipping context's.)

**Record (`record.go`):** `Record` gains `Shipping *shipping.Choice` (inside `Terms`) and `CarrierPostedAt time.Time`. `Restore` checks a store order's choice like `New`.

**Errors:** `ErrNotDelivery` (matches `shared.ErrInvalid`, field `handover`).

**Tests (11.3):** `TestDepositDue_LeavesFreightOut` (draft; 30 % of 1000 + frete 100 = 300), `TestDepositDue_FrozenCappedAtBase`, `TestDepositDue_ZeroPercent`, `TestDepositDue_FreightChangedAfterPayment` (the deposit stays, the balance moves), `TestNew_StoreOrderFreightFromChoice` (with a choice: freight = price; without: zero; a typed freight refused), `TestNew_ChoiceNeedsDelivery`, `TestLinesKey_StableAndSensitive`, `TestShippingStale` (lines changed, address changed), `TestNoteTrackingCode` (delivery, pickup refused, cancelled refused), `TestHandOverByCarrier` for **every preset workflow** (moves from ready; noted when the balance is due; noted when the workflow cannot jump; already handed over; cancelled), `TestRestore_StoreChoice`, the Kit Scrambler date reference through a store spec with a frete.

### 1.5 `domain/purchasing` (step 11.3)

- `SupplierOrder` gains `tracking shipping.TrackingRef` (zero for none).
- `MarkInTransit(now time.Time, ref shipping.TrackingRef) ([]shared.OrderItemID, error)` stores a non-zero ref; the signature change updates its one caller.
- `SetTracking(ref shipping.TrackingRef) error`: set or clear (zero) the code while the order is sent or in transit; `ErrUndone`, and `ErrTrackingClosed` ("O pedido de compra já foi recebido.") once every line is received or cancelled.
- `Tracking() (shipping.TrackingRef, bool)`; `Record`/`Restore` carry it.
- A supplier's code never fills the forecast: nothing reads it but the screens (ADR 0038; "Informar prazo" stays the only source, ADR 0031).
- **Tests:** `TestMarkInTransit_WithAndWithoutCode`, `TestSetTracking` (sent, in transit, received refused, undone refused).

### 1.6 `domain/identity` (step 11.5)

```go
// PermShippingConnect is the owner's: connect and disconnect the store's
// Melhor Envio account, which lets Encomendo spend its balance (ADR 0038).
PermShippingConnect Permission = "shipping:connect"
// PermShippingBuy buys and cancels Melhor Envio labels ("Comprar etiqueta",
// "Cancelar etiqueta"): owner and admin (ADR 0038).
PermShippingBuy Permission = "shipping:buy"
```

Owner gets both; admin gets `shipping:buy`. The role table test gains the two rows. The contract's `Permission` enum lists both.

### 1.7 `domain/audit` catalogue (step 11.3)

`Catalogue()` adds, with the migration test comparing it to the triggers:

| Table | Area / subject | Fields (label) | Never |
| --- | --- | --- | --- |
| `shipping_settings` | Configurações / settings | origin name "Nome de quem envia", document "CPF ou CNPJ de quem envia" (Opaque: "informado" / "alterado"), phone, email, the address fields, `declare_value` "Declarar o valor dos produtos" | — |
| `shipping_connections` | Configurações / settings | `state` "Melhor Envio" (`connected` "Conectado", `needs_reconnect` "Precisa reconectar"), `account_email` "Conta do Melhor Envio", `connected_by` | the `*_ciphertext` columns (dropped by `audit_row`), `token_key_id` |
| `shipping_rules` | Configurações / settings, part "Regra {label}" | label, region, states, ranges, price "Frete", days "Dias úteis", free above "Grátis acima de" | — |
| `shipments` | Pedidos / child of the order | carrier, carrier name, code, kind, state, service name, `label_cost_cents` "Custo da etiqueta" (**Cost**, owner only) | `lease_until`, provider ids (not listed) |
| `orders` (add) | — | `shipping_service_name` "Frete por", `shipping_price_cents` "Frete cotado", `carrier_posted_at` "Postado pela transportadora" | — |
| `supplier_orders` (add) | — | `carrier` "Transportadora", `carrier_name`, `tracking_code` "Código de rastreio" | — |
| `items`, `kits` (add) | — | `package_weight_g` "Peso (g)", `package_height_cm` "Altura (cm)", `package_width_cm` "Largura (cm)", `package_length_cm` "Comprimento (cm)" | — |

`shipment_events` is not audited (the raw tracking feed), as `charge_events` is not. No new column name holds "cost", "paid" or "margin" except `label_cost_cents`, which is flagged.

---

## 2. Migration `0030_shipping.sql` (step 11.4)

One file, written with `/new-migration`, Up and Down, numbered 0030 (ADR 0014; the next free number now). It follows 0021 and 0029 exactly: `SET search_path = pg_catalog, public, pg_temp` on every function, `REVOKE ALL … FROM PUBLIC`, grants first, then `ALTER FUNCTION … OWNER TO` inside `GRANT CREATE ON SCHEMA public TO <role>` / `REVOKE CREATE`. **No new role:** it reuses `encomendo_store_fn`, `encomendo_webhook_fn` and `encomendo_platform`.

### 2.1 Tables

```sql
-- One row per store, made lazily on the first save. The store page reads
-- none of it directly: store_shipping_source() hands it the CEP and the switch.
CREATE TABLE shipping_settings (
    tenant_id              uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    origin_name            text CHECK (char_length(origin_name) BETWEEN 1 AND 100),
    origin_document_kind   text CHECK (origin_document_kind IN ('cpf', 'cnpj')),
    origin_document        text CHECK (origin_document ~ '^([0-9]{11}|[0-9]{14})$'),
    origin_phone           text CHECK (origin_phone ~ '^[0-9]{10,11}$'),
    origin_email           text CHECK (char_length(origin_email) BETWEEN 3 AND 254),
    origin_postal_code     char(8) CHECK (origin_postal_code ~ '^[0-9]{8}$'),
    origin_street          text CHECK (char_length(origin_street) BETWEEN 1 AND 200),
    origin_number          text CHECK (char_length(origin_number) BETWEEN 1 AND 20),
    origin_complement      text CHECK (char_length(origin_complement) <= 100),
    origin_district        text CHECK (char_length(origin_district) BETWEEN 1 AND 100),
    origin_city            text CHECK (char_length(origin_city) BETWEEN 1 AND 100),
    origin_state           char(2) CHECK (origin_state ~ '^[A-Z]{2}$'),
    declare_value          boolean NOT NULL DEFAULT true,
    version                int NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at, updated_at timestamptz NOT NULL DEFAULT now(),
    -- the origin is all or nothing (complement optional)
    CHECK (num_nulls(origin_name, origin_document_kind, origin_document, origin_phone, origin_email,
        origin_postal_code, origin_street, origin_number, origin_district, origin_city, origin_state) IN (0, 11)),
    CHECK ((origin_document_kind = 'cpf') = (char_length(origin_document) = 11) OR origin_document IS NULL)
);

-- The Melhor Envio link, one per store; disconnecting deletes the row.
CREATE TABLE shipping_connections (
    tenant_id                uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    provider                 text NOT NULL DEFAULT 'melhor_envio' CHECK (provider = 'melhor_envio'),
    state                    text NOT NULL CHECK (state IN ('connected', 'needs_reconnect')),
    -- adapter/secretbox output; both sealed with the key token_key_id names.
    access_token_ciphertext  bytea NOT NULL CHECK (octet_length(access_token_ciphertext) BETWEEN 1 AND 8192),
    refresh_token_ciphertext bytea NOT NULL CHECK (octet_length(refresh_token_ciphertext) BETWEEN 1 AND 8192),
    token_key_id             text NOT NULL CHECK (token_key_id ~ '^[A-Za-z0-9._-]{1,32}$'),
    access_expires_at        timestamptz NOT NULL,
    refresh_expires_at       timestamptz NOT NULL,
    account_name             text CHECK (char_length(account_name) <= 200),
    account_email            text CHECK (char_length(account_email) <= 254),
    connected_by             uuid NOT NULL,
    connected_at             timestamptz NOT NULL,
    refreshed_at             timestamptz,
    version                  int NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at, updated_at   timestamptz NOT NULL DEFAULT now()
);

-- "Tabela de frete": replaced whole on save (delete, then insert, one transaction).
CREATE TABLE shipping_rules (
    tenant_id        uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id               uuid NOT NULL,
    position         int  NOT NULL CHECK (position BETWEEN 0 AND 29),
    label            text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 40),
    region           text NOT NULL CHECK (region IN ('all', 'states', 'cep_ranges')),
    states           text[] NOT NULL DEFAULT '{}' CHECK (cardinality(states) <= 27),
    cep_ranges       jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(cep_ranges) = 'array' AND jsonb_array_length(cep_ranges) <= 20),
    price_cents      bigint NOT NULL CHECK (price_cents BETWEEN 0 AND 1000000),
    currency         char(3) NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    days             int NOT NULL CHECK (days BETWEEN 0 AND 60),
    free_above_cents bigint CHECK (free_above_cents BETWEEN 1 AND 100000000000),
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id), UNIQUE (tenant_id, id), UNIQUE (tenant_id, position),
    CHECK (region <> 'states' OR cardinality(states) >= 1),
    CHECK (region <> 'cep_ranges' OR jsonb_array_length(cep_ranges) >= 1)
);
CREATE INDEX shipping_rules_tenant_idx ON shipping_rules (tenant_id, position);

-- One package of an order on its way.
CREATE TABLE shipments (
    tenant_id         uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                uuid NOT NULL,
    order_id          uuid NOT NULL,
    kind              text NOT NULL CHECK (kind IN ('typed', 'label')),
    state             text NOT NULL CHECK (state IN ('draft', 'cart', 'paid', 'generated', 'posted', 'delivered', 'undelivered', 'cancelled')),
    carrier           text CHECK (carrier IN ('correios', 'jadlog', 'loggi', 'jet', 'total', 'other')),
    carrier_name      text CHECK (char_length(carrier_name) BETWEEN 1 AND 60),
    tracking_code     text CHECK (tracking_code ~ '^[A-Z0-9-]{4,40}$'),
    service_ref       text CHECK (service_ref ~ '^[0-9]{1,6}$'),           -- Melhor Envio's service id
    service_name      text CHECK (char_length(service_name) BETWEEN 1 AND 80),
    provider_order_id text CHECK (char_length(provider_order_id) BETWEEN 1 AND 100),
    protocol          text CHECK (char_length(protocol) BETWEEN 1 AND 100),
    volume            int  NOT NULL DEFAULT 1 CHECK (volume BETWEEN 1 AND 50),
    volumes           int  NOT NULL DEFAULT 1 CHECK (volumes BETWEEN 1 AND 50),
    label_cost_cents  bigint CHECK (label_cost_cents >= 0),                 -- owner only
    currency          char(3) NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    lease_until       timestamptz,
    posted_at, delivered_at, cancelled_at timestamptz,
    created_by        uuid NOT NULL,
    version           int NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at, updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id), UNIQUE (tenant_id, id),
    UNIQUE (provider_order_id),  -- the webhook finds the store by it, across stores
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id) ON DELETE CASCADE,
    CHECK (kind = 'label' OR (state = 'posted' AND carrier IS NOT NULL AND tracking_code IS NOT NULL
        AND provider_order_id IS NULL AND service_ref IS NULL AND label_cost_cents IS NULL)),
    CHECK (kind = 'typed' OR (service_ref IS NOT NULL AND carrier IS NOT NULL)),
    CHECK (state IN ('draft', 'cancelled') OR kind = 'typed' OR provider_order_id IS NOT NULL),
    CHECK (carrier <> 'other' OR carrier_name IS NOT NULL)
);
CREATE INDEX shipments_tenant_order_idx ON shipments (tenant_id, order_id, created_at);
-- One live purchase per order: a second "Comprar etiqueta" meets volume 1.
CREATE UNIQUE INDEX shipments_one_live_label_idx ON shipments (tenant_id, order_id, volume)
    WHERE kind = 'label' AND state <> 'cancelled';
-- The worker's poll of labels without a final event.
CREATE INDEX shipments_tenant_open_idx ON shipments (tenant_id, state)
    WHERE kind = 'label' AND state IN ('generated', 'posted');

-- Tracking events, from the webhook (through melhor_envio_webhook_event) or
-- the poll; applied by the worker.
CREATE TABLE shipment_events (
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id            uuid NOT NULL,
    shipment_id   uuid NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('posted', 'out_for_delivery', 'delivered', 'undelivered', 'cancelled')),
    occurred_at   timestamptz NOT NULL,
    source        text NOT NULL CHECK (source IN ('webhook', 'poll')),
    tracking_code text CHECK (tracking_code ~ '^[A-Z0-9-]{4,40}$'),
    received_at   timestamptz NOT NULL DEFAULT now(),
    applied_at    timestamptz,
    PRIMARY KEY (id), UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, shipment_id, kind, occurred_at),   -- idempotent per shipment, kind and time
    FOREIGN KEY (tenant_id, shipment_id) REFERENCES shipments (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX shipment_events_tenant_pending_idx ON shipment_events (tenant_id, received_at) WHERE applied_at IS NULL;
CREATE INDEX shipment_events_tenant_shipment_idx ON shipment_events (tenant_id, shipment_id, occurred_at);
```

### 2.2 Columns on existing tables

```sql
ALTER TABLE items ADD COLUMN package_weight_g int CHECK (package_weight_g BETWEEN 1 AND 100000),
                  ADD COLUMN package_height_cm int CHECK (package_height_cm BETWEEN 1 AND 200),
                  ADD COLUMN package_width_cm int CHECK (package_width_cm BETWEEN 1 AND 200),
                  ADD COLUMN package_length_cm int CHECK (package_length_cm BETWEEN 1 AND 200),
                  ADD CONSTRAINT items_package_whole CHECK (num_nulls(package_weight_g, package_height_cm, package_width_cm, package_length_cm) IN (0, 4));
-- kits: the same four columns and kits_package_whole.
GRANT UPDATE (package_weight_g, package_height_cm, package_width_cm, package_length_cm) ON items, kits TO encomendo_app;

ALTER TABLE orders
    ADD COLUMN shipping_source       text CHECK (shipping_source IN ('melhor_envio', 'table')),
    ADD COLUMN shipping_service      text CHECK (char_length(shipping_service) BETWEEN 1 AND 60),
    ADD COLUMN shipping_carrier      text CHECK (shipping_carrier IN ('correios', 'jadlog', 'loggi', 'jet', 'total', 'other')),
    ADD COLUMN shipping_carrier_name text CHECK (char_length(shipping_carrier_name) BETWEEN 1 AND 60),
    ADD COLUMN shipping_service_name text CHECK (char_length(shipping_service_name) BETWEEN 1 AND 80),
    ADD COLUMN shipping_price_cents  bigint CHECK (shipping_price_cents >= 0),
    ADD COLUMN shipping_days         int CHECK (shipping_days BETWEEN 0 AND 90),
    ADD COLUMN shipping_postal_code  char(8) CHECK (shipping_postal_code ~ '^[0-9]{8}$'),
    ADD COLUMN shipping_quoted_at    timestamptz,
    ADD COLUMN shipping_lines_key    char(64) CHECK (shipping_lines_key ~ '^[0-9a-f]{64}$'),
    ADD COLUMN carrier_posted_at     timestamptz,
    ADD CONSTRAINT orders_shipping_whole CHECK (num_nulls(shipping_source, shipping_service, shipping_service_name,
        shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at, shipping_lines_key) IN (0, 8)),
    ADD CONSTRAINT orders_shipping_delivery CHECK (shipping_source IS NULL OR handover = 'delivery'),
    ADD CONSTRAINT orders_shipping_carrier CHECK (shipping_source <> 'melhor_envio' OR shipping_carrier IS NOT NULL);
GRANT INSERT (shipping_source, shipping_service, shipping_carrier, shipping_carrier_name, shipping_service_name,
    shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at, shipping_lines_key) ON orders TO encomendo_app;
GRANT UPDATE (shipping_source, shipping_service, shipping_carrier, shipping_carrier_name, shipping_service_name,
    shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at, shipping_lines_key,
    carrier_posted_at) ON orders TO encomendo_app;

ALTER TABLE supplier_orders
    ADD COLUMN carrier       text CHECK (carrier IN ('correios', 'jadlog', 'loggi', 'jet', 'total', 'other')),
    ADD COLUMN carrier_name  text CHECK (char_length(carrier_name) BETWEEN 1 AND 60),
    ADD COLUMN tracking_code text CHECK (tracking_code ~ '^[A-Z0-9-]{4,40}$'),
    ADD CONSTRAINT supplier_orders_tracking_whole CHECK ((carrier IS NULL) = (tracking_code IS NULL)),
    ADD CONSTRAINT supplier_orders_tracking_other CHECK (carrier IS DISTINCT FROM 'other' OR carrier_name IS NOT NULL);
GRANT UPDATE (carrier, carrier_name, tracking_code) ON supplier_orders TO encomendo_app;

-- History kinds (the 0029 list, extended) and the system kind.
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check CHECK (kind IN (… 0029's list …,
    'tracking_code', 'carrier_posted'));
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_system_kinds;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_system_kinds
    CHECK (kind NOT IN ('released_no_deposit', 'payment_refunded', 'carrier_posted') OR by_user IS NULL);

-- The hand-over message ("Enviar código pelo WhatsApp"): order_messages.kind
-- gains 'shipped' (its CHECK list, extended the same way).
```

### 2.3 Row level security

| Table | Policies (all `ENABLE` + `FORCE`) | Store page scope | Client scope |
| --- | --- | --- | --- |
| `shipping_settings` | `system_or_staff` (0019's shape) | fence `not_store` (FOR ALL); reached only through `store_shipping_source()` | none |
| `shipping_connections` | `system_or_staff` | fence `not_store`; the access ciphertext only through `store_shipping_source()` | none |
| `shipping_rules` | `tenant_read` FOR SELECT (`tenant_id = current_tenant_id()`); `staff_write` FOR INSERT, UPDATE, DELETE (tenant and user) | **allow-listed `"r"`**: restrictive `not_store_insert`, `not_store_update`, `not_store_delete` TO encomendo_app, written by hand as 0021's generator writes them | none |
| `shipments` | `system_or_staff` | fence `not_store`; client data only through `client_order_shipments` | through the view |
| `shipment_events` | `system_or_staff` | fence `not_store` | through the view |

The worker's system scope applies events, polls, refreshes tokens and hands orders over: `system_or_staff` covers the new tables, and 0029's `system_update ON orders` and history policies cover the order side.

`TestStoreScope_FenceAllowList`'s list (in `test/integration/rls/`) gains `"shipping_rules": "r"`; the four other tables are not listed, so the test expects them fully fenced.

**The store page insert of a store order** (`DROP POLICY tenant_insert ON orders; CREATE …`), as 0029 with two changes in the store branch:

```sql
-- was: freight_cents = 0
AND freight_cents = coalesce(shipping_price_cents, 0)
AND (shipping_source IS NULL OR store_shipping_choice_ok(shipping_source, shipping_service, shipping_price_cents,
        subtotal_cents, shipping_postal_code))
AND carrier_posted_at IS NULL
```

`store_shipping_choice_ok` (below) checks a table choice against the store's own rule (it exists, and its price is the rule's, or zero at or above "Grátis acima de"); a Melhor Envio choice passes (its price comes from the provider through the server). Residue: a forged Melhor Envio price in a store page scope would pass RLS; only server code writes that scope.

### 2.4 Functions

All `SECURITY DEFINER`, `SET search_path = pg_catalog, public, pg_temp`, `REVOKE ALL … FROM PUBLIC`, `GRANT EXECUTE … TO encomendo_app`. Scope guards raise `42501`, bad arguments `22023`.

```sql
-- store_shipping_source returns, for the store page's own store, what a
-- quote needs and nothing else: the origin CEP, "Declarar o valor dos
-- produtos", the connection's state, and the sealed ACCESS token with its key
-- id and expiry (never the refresh token, the account or the document). No
-- row when the store has neither settings nor a connection. Only the server
-- can open the ciphertext (SHIPPING_TOKEN_KEYS).
CREATE FUNCTION store_shipping_source()
    RETURNS TABLE (origin_postal_code char(8), declare_value boolean, connection_state text,
        access_token_ciphertext bytea, token_key_id text, access_expires_at timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER …
    -- requires current_is_store(); FROM (SELECT current_tenant_id()) t LEFT JOIN shipping_settings LEFT JOIN shipping_connections
-- OWNER encomendo_store_fn

-- store_shipping_choice_ok: the RLS helper of tenant_insert above. False
-- outside a store page scope. Plain SQL over shipping_rules of the current
-- store.
CREATE FUNCTION store_shipping_choice_ok(p_source text, p_service text, p_price bigint, p_subtotal bigint, p_cep char(8))
    RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER …
-- OWNER encomendo_store_fn

-- melhor_envio_webhook_event stores one tracking event for the label whose
-- Melhor Envio order id is p_provider_order_id, in that label's store, and
-- returns stored, duplicate (same shipment, kind and time) or unknown (no
-- label of ours: Melhor Envio sends events only for labels our app made, so
-- this is a stale or forged id). The handler verified X-ME-Signature first.
-- Runs only in an empty scope, as asaas_webhook_event.
CREATE FUNCTION melhor_envio_webhook_event(p_provider_order_id text, p_kind text, p_occurred_at timestamptz,
    p_tracking_code text) RETURNS text LANGUAGE plpgsql VOLATILE SECURITY DEFINER …
    -- 22023: id not 1–100, kind not in the list, occurred_at null or more than a day ahead, code not ^[A-Z0-9-]{4,40}$
    -- SELECT tenant_id, id FROM shipments WHERE provider_order_id = p AND kind = 'label'; none → 'unknown'
    -- INSERT … (UUIDv7 as 0029 makes it), source 'webhook'; unique_violation → 'duplicate'
-- OWNER encomendo_webhook_fn
```

Grants and policies those owners need, column by column:

```sql
-- encomendo_store_fn, bounded to the store page's own store:
GRANT SELECT (tenant_id, origin_postal_code, declare_value) ON shipping_settings TO encomendo_store_fn;
GRANT SELECT (tenant_id, state, access_token_ciphertext, token_key_id, access_expires_at) ON shipping_connections TO encomendo_store_fn;
GRANT SELECT (tenant_id, id, price_cents, free_above_cents, region, states, cep_ranges) ON shipping_rules TO encomendo_store_fn;
CREATE POLICY store_fn_read ON shipping_settings    FOR SELECT TO encomendo_store_fn USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON shipping_connections FOR SELECT TO encomendo_store_fn USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON shipping_rules       FOR SELECT TO encomendo_store_fn USING (tenant_id = current_tenant_id() AND current_is_store());
-- encomendo_webhook_fn, in an empty scope only:
GRANT SELECT (tenant_id, id, provider_order_id, kind) ON shipments TO encomendo_webhook_fn;
GRANT INSERT (tenant_id, id, shipment_id, kind, occurred_at, source, tracking_code) ON shipment_events TO encomendo_webhook_fn;
CREATE POLICY webhook_fn_read ON shipments FOR SELECT TO encomendo_webhook_fn USING (<empty scope, as 0029>);
CREATE POLICY webhook_fn_insert ON shipment_events FOR INSERT TO encomendo_webhook_fn WITH CHECK (<empty scope>);
-- encomendo_platform: which stores have work, never a token, a code or an id of Melhor Envio:
GRANT SELECT (tenant_id, state, access_expires_at) ON shipping_connections TO encomendo_platform;
GRANT SELECT (tenant_id, kind, state) ON shipments TO encomendo_platform;
GRANT SELECT (tenant_id, applied_at) ON shipment_events TO encomendo_platform;
CREATE POLICY platform_list ON shipping_connections FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON shipments            FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON shipment_events      FOR SELECT TO encomendo_platform USING (true);
```

The worker's due lists are plain `postgres` reads as `encomendo_platform` (0029's pattern), not a definer function: `ShippingStores.Due(ctx, now)` returns the stores with a connection to refresh (`access_expires_at < now + 7 days`), labels to poll (`kind = 'label' AND state IN ('generated', 'posted')`) or events to apply (`applied_at IS NULL`).

### 2.5 The client view

```sql
SET LOCAL ROLE encomendo_store_fn;  -- it owns the client views (0021, 0029)
-- What the client sees of their order's shipments: carrier, code, service,
-- state, the dates, and the events a client may see. Never the label cost,
-- Melhor Envio's ids, the protocol, the author, the lease, a label still in
-- the cart or unpaid, or a cancelled one. A generated label is shown as
-- "prepared" by app/order ("A loja já preparou o envio…").
CREATE VIEW client_order_shipments WITH (security_barrier = true) AS
SELECT s.tenant_id, s.order_id, s.id, s.carrier, s.carrier_name, s.tracking_code, s.service_name,
       s.state, s.posted_at, s.delivered_at, s.created_at,
       coalesce((SELECT jsonb_agg(jsonb_build_object('kind', e.kind, 'at', e.occurred_at) ORDER BY e.occurred_at)
                 FROM shipment_events e
                 WHERE e.tenant_id = s.tenant_id AND e.shipment_id = s.id AND e.applied_at IS NOT NULL
                   AND e.kind IN ('posted', 'out_for_delivery', 'delivered', 'undelivered')), '[]') AS events
FROM shipments s JOIN orders o ON o.tenant_id = s.tenant_id AND o.id = s.order_id
WHERE s.state NOT IN ('draft', 'cart', 'paid', 'cancelled')
  AND ((current_is_store() AND o.tenant_id = current_tenant_id())
    OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
        AND o.client_account_id = current_client_account_id()));
-- client_orders gains, last: shipping_carrier_name, shipping_service_name, shipping_days (the frete is freight_cents).
RESET ROLE;
-- column grants and store_fn_client_read policies for the columns the view reads, as 0021/0029;
GRANT SELECT ON client_order_shipments TO encomendo_app;
```

### 2.6 Audit triggers

```sql
CREATE TRIGGER shipping_settings_audit_write AFTER INSERT OR DELETE ON shipping_settings FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER shipping_settings_audit_update AFTER UPDATE ON shipping_settings FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{version,updated_at}'::text[] IS DISTINCT FROM to_jsonb(NEW) - '{version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();
-- shipping_connections: the same pair, ignoring {refreshed_at, access_expires_at, refresh_expires_at, token_key_id,
--   access_token_ciphertext, refresh_token_ciphertext, version, updated_at}: a refresh is no entry; the tokens
--   never reach the log anyway (audit_row drops *_ciphertext since 0029).
-- shipping_rules: AFTER INSERT OR UPDATE OR DELETE.
-- shipments: the pair, ignoring {lease_until, version, updated_at}.
-- orders, supplier_orders, items, kits: already audited; their new columns follow.
```

**RLS tests (`test/integration/rls/m11_test.go`):** the five cases for each new table, plus the sixth (a store page scope reads zero rows and writes none) for `shipping_settings`, `shipping_connections`, `shipments`, `shipment_events`; `shipping_rules` reads in a store page scope and writes nothing; `TestStoreShippingSource` (store scope answers its own store's CEP, switch and access ciphertext only; every other scope raises; another store's never); `TestMelhorEnvioWebhookEvent` (empty scope only; stored, duplicate, unknown; a typed shipment's id is unknown; bad kind 22023); `TestStoreOrderInsert_Freight` (zero without a choice; equal to a table rule's price; zero at "Grátis acima de"; a forged table price refused; a choice on a pickup refused by the CHECK); `TestClientOrderShipments` (no cost or ids in `information_schema` columns; a client sees only their orders; a draft, cart, paid or cancelled label never shows; events only of client kinds); `TestAuditLog_NoTokens` (insert, refresh and reconnect a connection: no audit row holds a ciphertext or a key id); `TestPlatform_ShippingLists` (only the granted columns); the fence test with the new allow-list.

---

## 3. Application layer

### 3.1 `app/shipping` (step 11.5)

Files: `doc.go`, `ports.go`, `inputs.go`, `views.go`, `errors.go`, `service.go` (Deps, constructor), `settings.go`, `connect.go`, `quotes.go`, `labels.go`, `shipments.go`, `tracking.go` (System), `clients.go`, `fake/` (every driven port, the Provider included), `*_test.go`.

**Driving ports:**

```go
// UseCases is what the admin's shipping handler calls.
type UseCases interface {
	Settings(ctx context.Context) (SettingsView, error)                              // settings:write
	SaveSettings(ctx context.Context, in SaveSettingsInput) (SettingsView, error)    // settings:write
	SaveRules(ctx context.Context, in SaveRulesInput) (SettingsView, error)          // settings:write
	Connection(ctx context.Context) (ConnectionView, error)                          // shipping:connect; reads the balance
	StartConnect(ctx context.Context) (ConnectStart, error)                          // shipping:connect
	CompleteConnect(ctx context.Context, in CallbackInput) (CallbackOutcome, error)  // no principal: the state decides
	Disconnect(ctx context.Context) error                                            // shipping:connect
	OrderShipments(ctx context.Context, order shared.OrderID) (OrderShipmentsView, error) // order:read
	PrintLabel(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (string, error) // order:write
	CancelLabel(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (ShipmentView, error) // shipping:buy
	RemoveTyped(ctx context.Context, order shared.OrderID, id shared.ShipmentID) error // order:write
}

// ForOrders is what app/order asks (adapter/inproc/order_shipping.go). Every
// method runs in the caller's context and transaction, with its principal.
type ForOrders interface {
	// Quote merges the table and Melhor Envio for req (section "Quotes").
	Quote(ctx context.Context, req QuoteRequest) (shipping.QuoteResult, error)
	// Option returns the option id of a quote of req: from the cache, or by
	// quoting again; ErrOptionGone when the fresh quote has no such option.
	Option(ctx context.Context, req QuoteRequest, id shipping.OptionID) (shipping.Option, error)
	// RecordTyped stores a typed shipment (order:write), in the caller's transaction.
	RecordTyped(ctx context.Context, in TypedInput) (shipping.ShipmentRecord, error)
	// BuyLabel buys the order's label (shipping:buy); see "Labels".
	BuyLabel(ctx context.Context, req shipping.LabelRequest) ([]shipping.ShipmentRecord, error)
	// Shipment reads one shipment of the order (order:read).
	Shipment(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (shipping.ShipmentRecord, error)
	// ClientShipments reads the client view of the order's shipments in a
	// store page or client scope (client_order_shipments).
	ClientShipments(ctx context.Context, order shared.OrderID) ([]shipping.ClientShipment, error)
}

// ForSystem is the worker's (authz.RequireSystem, the store's system principal).
type ForSystem interface {
	ApplyEvents(ctx context.Context, tenant shared.TenantID) (int, error)
	Poll(ctx context.Context, tenant shared.TenantID) (int, error)
	RefreshDue(ctx context.Context, tenant shared.TenantID) error
}
```

`QuoteRequest{Cart shipping.Cart; PostalCode, State string; Store bool}`. `Store` marks the store page (its budget applies, and `store_shipping_source` is read instead of the staff tables). `TypedInput{Order shared.OrderID; Ref shipping.TrackingRef}`. `shipping.ClientShipment{Carrier; CarrierName; Code; ServiceName; State; PostedAt; DeliveredAt; Events []TrackingEvent}` lives in `domain/shipping/client.go` (a read model both apps share; no cost field exists on it).

**Driven ports (`ports.go`):**

```go
// Provider is Melhor Envio (adapter/melhorenvio; fake.Provider in tests;
// mefake behind it in dev and e2e). Errors: ErrProviderUnavailable (timeout,
// connection, 5xx, 429), ErrProviderUnauthorized (401: the token is refused),
// ErrInsufficientBalance, ErrProviderRefused (*RefusedError), ErrProviderNotFound.
// None carries a token. Reads may retry once; writes never.
type Provider interface {
	AuthorizeURL(state string) string
	Exchange(ctx context.Context, code string) (Tokens, error)
	Refresh(ctx context.Context, refresh Secret) (Tokens, error)
	Account(ctx context.Context, access Secret) (Account, error)       // GET /me: name, email
	Balance(ctx context.Context, access Secret) (shared.Money, error)  // GET /me/balance
	Calculate(ctx context.Context, access Secret, in CalcInput) ([]shipping.Option, error) // 3 s, ME options only, Packed filled
	AddToCart(ctx context.Context, access Secret, in CartInput) (CartItem, error)
	FindInCart(ctx context.Context, access Secret, tag string) (CartItem, bool, error)
	RemoveFromCart(ctx context.Context, access Secret, providerOrderID string) error
	OrderStatus(ctx context.Context, access Secret, providerOrderID string) (ProviderOrder, error)
	Checkout(ctx context.Context, access Secret, ids []string) error
	Generate(ctx context.Context, access Secret, ids []string) error
	Print(ctx context.Context, access Secret, ids []string) (string, error)
	Track(ctx context.Context, access Secret, ids []string) (map[string]ProviderOrder, error)
	Cancel(ctx context.Context, access Secret, providerOrderID, reason string) error
}

type Tokens struct{ Access, Refresh Secret; AccessExpiresIn time.Duration }
type Account struct{ Name, Email string }
type CalcInput struct{ From, To string; Parcels []shipping.Parcel; Declare bool; ServiceID string /* "" for all */ }
type CartInput struct{ ServiceID string; From shipping.Origin; To shipping.Recipient; Plan shipping.LabelPlan;
	Declare bool; InvoiceKey string; Tag string /* the shipment id */; OrderNumber string }
type CartItem struct{ ID, Protocol string; Price shared.Money }
// ProviderOrder is Melhor Envio's view of one label: its status word
// (pending, released, posted, delivered, canceled, undelivered, expired),
// the tracking code once known and each step's time.
type ProviderOrder struct{ Status, Tracking string; PaidAt, GeneratedAt, PostedAt, DeliveredAt, CanceledAt time.Time }

// Secret holds a token or the client secret: redacted everywhere, as charge.Secret.
type Secret struct{ text string }

// Vault seals tokens at rest: adapter/secretbox.Box with SHIPPING_TOKEN_KEYS.
// bind is TokenBind(tenant, kind): the tenant id bytes, then "melhor-envio-access"
// or "melhor-envio-refresh", so a ciphertext copied to another store or slot never opens.
type Vault interface {
	Seal(plain, bind []byte) (ciphertext []byte, keyID string, err error)
	Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error)
}

type SettingsRepo interface {
	Get(ctx context.Context) (*shipping.Settings, error)   // NewSettings when there is no row
	Save(ctx context.Context, s *shipping.Settings) error  // upsert; version lock; rules replaced whole
}
type Connections interface {
	Get(ctx context.Context) (*shipping.Connection, bool, error)
	Save(ctx context.Context, c *shipping.Connection) error // upsert; version lock
	Delete(ctx context.Context) error
}
type Shipments interface {
	ByOrder(ctx context.Context, order shared.OrderID) ([]*shipping.Shipment, error)
	ByID(ctx context.Context, id shared.ShipmentID) (*shipping.Shipment, error)
	LiveLabels(ctx context.Context, order shared.OrderID) ([]*shipping.Shipment, error) // not cancelled, by volume
	Open(ctx context.Context) ([]*shipping.Shipment, error)        // the poll's: generated or posted labels
	Insert(ctx context.Context, s *shipping.Shipment) error        // a live volume 1 twice → ErrShipmentBusy (23505)
	Update(ctx context.Context, s *shipping.Shipment) error        // version lock
	Delete(ctx context.Context, id shared.ShipmentID) error        // typed only
}
type Events interface {
	Pending(ctx context.Context, limit int) ([]PendingEvent, error) // applied_at IS NULL, oldest first
	Add(ctx context.Context, shipment shared.ShipmentID, e shipping.TrackingEvent) (bool, error) // the poll's; false on a duplicate
	MarkApplied(ctx context.Context, ids []shared.ID, at time.Time) error
}
// StoreSource reads store_shipping_source() in a store page scope.
type StoreSource interface{ Get(ctx context.Context) (StoreSourceFacts, error) }
type StoreSourceFacts struct{ OriginPostalCode string; DeclareValue bool; Connected bool; Access shipping.Sealed; AccessExpires time.Time }
// StoreRules reads shipping_rules in a store page scope (the allow-list).
type StoreRules interface{ All(ctx context.Context) ([]shipping.Rule, error) }
type ClientReads interface{ ByOrder(ctx context.Context, order shared.OrderID) ([]shipping.ClientShipment, error) }
// WebhookInbox stores a verified event through melhor_envio_webhook_event,
// in an empty scope (adapter/postgres). The handler calls it directly, as the
// Asaas webhook calls its inbox (ADR 0039).
type WebhookInbox interface{ Store(ctx context.Context, e shipping.WebhookEvent) (WebhookOutcome, error) }
type WebhookOutcome string // "stored" | "duplicate" | "unknown"
type PendingEvent struct{ ID shared.ID; Shipment shared.ShipmentID; Event shipping.TrackingEvent }
// OAuthStates holds a started connection for 10 minutes (adapter/redis,
// fail closed). Take removes it (GETDEL), so a state serves once.
type OAuthStates interface {
	Put(ctx context.Context, hash shared.SecretHash, s OAuthState, ttl time.Duration) error
	Take(ctx context.Context, hash shared.SecretHash) (OAuthState, bool, error)
}
type OAuthState struct{ Tenant shared.TenantID; User shared.UserID; Binding shared.SecretHash; IssuedAt time.Time }
// ProviderBudget counts the store page's Melhor Envio quotes per store
// (adapter/redis rate limiter; fails open). Spent: the quote is table only, ProviderBusy.
type ProviderBudget interface{ Allow(ctx context.Context, tenant shared.TenantID) bool }
// StaffRoles reads a user's role in a store, for the callback (inproc over app/tenancy's membership read).
type StaffRoles interface{ RoleIn(ctx context.Context, tenant shared.TenantID, user shared.UserID) (shared.Role, bool, error) }
```

Plus `appshared.TxManager`, `appshared.Cache`, `appshared.Clock`, `appshared.IDGenerator`, `appshared.EventPublisher`, `appshared.SecretGenerator`. `Deps.Provider` nil means `MELHOR_ENVIO_ENABLED` is off.

**Quotes (`quotes.go`):**

1. Authorize: `Store` → `authz.RequireStore`; else `authz.Require(ctx, identity.PermOrderWrite)`.
2. Rules and source: store → `StoreRules.All` + `StoreSource.Get`; staff → `SettingsRepo.Get` + `Connections.Get` (+ `Vault.Open` of the access token, bind for the tenant).
3. Table options: `shipping.TableOptions(rules, cep, state, cart.Value)`.
4. Melhor Envio, in this order, each a `ProviderState` without a call: off (nil Provider), not connected, reconnect (state, or expired), no origin CEP, missing packages (`cart.Quotable()`), budget (store only, `ProviderBudget.Allow`).
5. Cache: key `appshared.TenantKey(tenant, "shipping", "quote", cep, cart.Fingerprint(declare))`, TTL 10 minutes, value the merged `QuoteResult` (Melhor Envio part included). Hit → return it. Redis errors fall back to quoting (never fail).
6. Otherwise `Provider.Calculate` with a 3 s `context.WithTimeout`. Error → `ProviderUnavailable` with the table options still returned; `ErrProviderUnauthorized` on a staff call also marks the connection `needs_reconnect` in its own `WithinTx` (a store page scope cannot write it: it publishes nothing and the worker's daily refresh finds it).
7. Merge, `SortOptions`, cache (only when Melhor Envio answered or was not asked), return.

`Option(req, id)`: the cached result, else `Quote`; `ErrOptionGone` when `id` is absent.

**Connect (`connect.go`):**

- `StartConnect`: `authz.Require(PermShippingConnect)`; `ErrMelhorEnvioOff` when off. Draws `state` and `binding` (32 bytes each, `SecretGenerator`), stores `OAuthState{tenant, user, sha256(binding), now}` under `sha256(state)` for 10 minutes, returns `ConnectStart{AuthorizeURL: Provider.AuthorizeURL(state), Binding: binding}`. The handler sets the binding as the `__Host-encomendo_me_oauth` cookie (section 5.2).
- `CompleteConnect(CallbackInput{State, Code, ProviderError string; Binding shared.Secret})`: **sets its own scope** (added to `appshared.Scope`'s list, ADR 0009): `Take(sha256(state))` — missing → `OutcomeExpired`. The cookie's hash must equal `Binding` (constant time) — else `OutcomeExpired` (a link opened in another browser). `ProviderError == "access_denied"` → `OutcomeDenied`. Then `appshared.WithScope(ctx, Scope{TenantID, UserID})` and, in `WithinTx`, `StaffRoles.RoleIn` must allow `PermShippingConnect` (else `OutcomeForbidden`), then `authz.WithPrincipal` with that role so the rest runs as the user. Outside the transaction: `Provider.Exchange(code)` (failure → `OutcomeFailed`), `Provider.Account(access)`. Then in a transaction: seal both tokens (`Vault.Seal`, bind per slot), `Connect` or `Reconnect`, `Connections.Save`, delete the tenant's quote cache prefix after commit. Returns `CallbackOutcome` (`connected`, `denied`, `expired`, `forbidden`, `failed`) for the handler's redirect. Nothing in the URL names a store.
- `Disconnect`: `PermShippingConnect`; deletes the row and the quote cache prefix. Live labels keep working at Melhor Envio; the poll stops for the store until it connects again.
- `Connection`: `PermShippingConnect`; the row's state, account name and email, who and when, the access expiry, and `Provider.Balance` (`ErrProviderUnavailable` → `balance` null). Owner only: the balance is internal (ADR 0038).

**Labels (`labels.go`), `BuyLabel(req)`:**

1. `authz.Require(PermShippingBuy)`; Provider nil → `ErrMelhorEnvioOff`; `req.Choice.Option.Source` must be Melhor Envio → `ErrLabelState`.
2. Transaction A: connection usable (`ErrNotConnected`, `ErrReconnect`), origin complete (`ErrNoOrigin`). `LiveLabels(order)`: none → `Provider.Calculate` with `ServiceID` = the choice's service and the current parcels (the packing; outside the transaction, then a new one) → `PlanLabels` → `NewLabel` per plan, `Insert` (a concurrent purchase meets `shipments_one_live_label_idx` → `ErrShipmentBusy`, 409 `conflict`); some → resume them. Lease every live label for 2 minutes (`ErrShipmentBusy` if any is leased).
3. Per shipment, each step outside a transaction, the result saved in its own short transaction:
   - draft → `FindInCart(tag = shipment id)` first (a lost answer of an earlier try), else `AddToCart` → `InCart(id, protocol, price)`.
   - cart → `OrderStatus`: already paid → `Paid()`; else collect for checkout.
   - one `Checkout(ids of the cart ones)` → each `Paid()`. `ErrInsufficientBalance` → stop, release the leases, return it (409 `shipping_balance`); the shipments stay in `cart` and a retry resumes them. A checkout never repeats for a shipment Melhor Envio reports paid.
   - paid → one `Generate(ids)` → `Generated()`.
4. Release the leases; return the records. Label costs are summed by the view, owner only.

`CancelLabel`: `PermShippingBuy`; lease; cart → `RemoveFromCart`; paid or generated → `Provider.Cancel` (Melhor Envio returns the money to the balance); `Cancel(now)`; posted → `ErrShipmentState` (409 `shipment_state`, "A etiqueta já foi postada e não pode ser cancelada."). `PrintLabel`: `PermOrderWrite`; generated or later and not cancelled → `Provider.Print([id])`; the URL is returned, never stored. `RemoveTyped`: `PermOrderWrite`; typed only (`ErrNotTyped`).

**Tracking (`tracking.go`), the worker's `System`:**

- `ApplyEvents(tenant)`: `authz.RequireSystem`; `Events.Pending(100)`; per event, lock the shipment, `ApplyEvent`, `Update`, `MarkApplied`; on `BecamePosted` publish `ShipmentPosted{Order, Shipment, Carrier, CarrierName, Code, PostedAt}` (`EventName() "shipping.shipment_posted"`, payload key `order` first) in the same transaction.
- `Poll(tenant)`: every 6 hours; the store's `Open()` labels in groups of 50 → `Provider.Track` → one `TrackingEvent` per new step time (`posted_at`, `delivered_at`, …) through `Events.Add` (source `poll`), then `ApplyEvents`. A refused token marks `needs_reconnect`.
- `RefreshDue(tenant)`: `DueForRefresh` → `Provider.Refresh` → `Refreshed` (resealed under the current key id: this is also the key rotation path); `ErrProviderUnauthorized` → `RefreshRefused`. Unavailable → retried the next day (the 7-day window leaves six tries).

**Errors (`errors.go`)** and their problem codes (section 5.4): `ErrMelhorEnvioOff` (404 `not_found`), `ErrNotConnected` (409 `shipping_not_connected`), `ErrReconnect` (409 `shipping_reconnect`), `ErrNoOrigin` (409 `shipping_no_origin`), `ErrOptionGone` (409 `shipping_option_gone`), `ErrLabelState` (409 `label_state`), `ErrInsufficientBalance` (409 `shipping_balance`), `ErrProviderUnavailable` (503 `provider_unavailable`), `ErrProviderUnauthorized` (→ `ErrReconnect` to callers), `ErrProviderRefused` + `*RefusedError` (422 `provider_refused`, "O Melhor Envio recusou: {motivo}."; digit runs of 11+ masked as charge does), `domain/shipping.ErrShipmentState` (409 `shipment_state`), `ErrShipmentBusy` (409 `conflict`).

**Views (`views.go`):** `SettingsView{Origin *shipping.Origin; DeclareValue bool; Rules []shipping.Rule; Version int; MelhorEnvioEnabled bool; Connection ConnectionSummary}`; `ConnectionSummary{State string /* none | connected | needs_reconnect */}`; `ConnectionView{Summary; AccountName, AccountEmail string; ConnectedBy string /* name */; ConnectedAt, AccessExpires time.Time; Balance *shared.Money}`; `ShipmentView{Record shipping.ShipmentRecord; LabelCost *shared.Money /* owner only (identity.SeesCosts) */; Site string; SiteWithCode bool; Events []shipping.TrackingEvent}`; `OrderShipmentsView{Shipments []ShipmentView; Connection ConnectionSummary; LabelCostTotal *shared.Money}`.

**Tests (11.5)**, all with `fake/` and a fixed clock: `TestQuote_MergesAndSorts`, `TestQuote_ProviderStates` (each state, no provider call), `TestQuote_TimeoutKeepsTable`, `TestQuote_CacheHitAndKey` (tenant-prefixed, fingerprint), `TestQuote_StoreScopeReadsSourceOnly`, `TestQuote_BudgetSpent`, `TestOption_CacheThenRequote`, `TestOption_Gone`, `TestStartConnect_OwnerOnly` (admin, staff, viewer refused), `TestCompleteConnect` (expired state, wrong binding, denied, role lost meanwhile, exchange failed, connected, reconnect replaces tokens, cache cleared), `TestCompleteConnect_TokensSealedAndBound`, `TestDisconnect`, `TestBuyLabel_Permission` (staff, viewer refused), `TestBuyLabel_HappyPath` (Correios two volumes → two shipments), `TestBuyLabel_RetryNeverPaysTwice` (lost cart answer found by tag; checkout after a lost answer skipped by OrderStatus), `TestBuyLabel_InsufficientBalanceResumes`, `TestBuyLabel_Concurrent` (busy), `TestBuyLabel_NotConnected`, `TestCancelLabel` (cart, generated, posted refused), `TestPrintLabel`, `TestApplyEvents_PostedPublishesOnce`, `TestPoll_AddsEventsOnce`, `TestRefreshDue` (refreshed and resealed; refused → needs_reconnect; unavailable → unchanged), `TestOrderShipments_CostOwnerOnly`, `TestSecret_IsRedacted`.

### 3.2 `app/order` (step 11.6, Opus)

**New port** (`ports.go`), implemented by `inproc.OrderShipping`:

```go
// Shipping is what orders ask of the shipping context (ADR 0038).
type Shipping interface {
	Quote(ctx context.Context, req ShippingRequest) (shipping.QuoteResult, error)
	Option(ctx context.Context, req ShippingRequest, id shipping.OptionID) (shipping.Option, error)
	RecordTyped(ctx context.Context, order shared.OrderID, ref shipping.TrackingRef) (shipping.ShipmentRecord, error)
	BuyLabel(ctx context.Context, req shipping.LabelRequest) ([]shipping.ShipmentRecord, error)
	Shipment(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (shipping.ShipmentRecord, error)
	ClientShipments(ctx context.Context, order shared.OrderID) ([]shipping.ClientShipment, error)
}
type ShippingRequest struct{ Cart shipping.Cart; PostalCode, State string; Store bool }
```

`Catalog` gains `Packages(ctx, items []shared.ItemID, kits []shared.KitID) (Packages, error)` (`order:write`; the catalog's current packages for a label), and every `LineSpec` from `OrderLines` / `StoreLines` carries `Parcels []shipping.Parcel` (filled by the catalog, see 3.4). `LineSpec` gains the field; `New` and `Change` ignore it.

**Inputs (`inputs.go`):**

- `TermsInput` gains `ShippingOption shipping.OptionID` (a freshly quoted option to take), `ShippingPriceCents *int64` (the price the staff saw; required with an option) and `RemoveShipping bool`. Both set is a `ValidationError` on `terms.shippingOptionId`.
- `ShippingQuoteInput{Lines []LineRequest; PostalCode string; Order shared.OrderID /* a change */}`.
- `AdvanceInput` gains `Shipment *TrackingInput`; `TrackingInput{Carrier, CarrierName, Code string}`.
- `TrackingCodeInput{Order shared.OrderID; Tracking TrackingInput; Version int}`.
- `LabelInput{Order shared.OrderID; RecipientDocument, InvoiceKey string; Idempotency appshared.IdempotencyKey}`.
- `StoreQuoteInput` gains `Shipping *StoreShippingPick{PostalCode string; Option shipping.OptionID}`; `StorePlaceInput` gains `ShippingOption shipping.OptionID`. `StoreShippingInput{Lines []LineRequest; PostalCode string}`.

**Use cases (new or changed):**

- `ShippingQuote(ctx, ShippingQuoteInput) (ShippingQuoteView, error)` — `order:write`; resolves the lines with `Catalog.OrderLines`, builds the cart (`cartOf(lines)`: every line's parcels, value = subtotal), calls `Shipping.Quote`. `ShippingQuoteView{Options []ShippingOptionView; Provider shipping.ProviderState; Missing []string /* product names */; HasTable bool}`.
- `Quote`, `Create`, `Change`: `resolveTerms` gains the shipping step after the address: pickup → no choice and zero freight; `RemoveShipping` → nil choice (freight as sent or kept); `ShippingOption` → `Shipping.Option(cartOf(lines), address CEP and UF, id)` — `ErrOptionGone` passes through; a price other than `ShippingPriceCents` → `*ShippingQuoteChangedError{Quote ShippingQuoteView}` (409 `shipping_quote_changed`), nothing saved; else `Choice = shipping.NewChoice(opt, cep, now, order.LinesKey(lines))` and the freight is `FreightCents` when sent (staff adjust), else the option's price. Neither field → keep the order's choice (a change) or none (a new order). Who may set the freight follows today's rules: before any payment `order:write`, after it only the paid change (`order:manage` and approval, ADR 0030).
- `Advance`: with `Shipment` set on a move into handed_over with `HandoverDelivery`, after `o.Advance`: `shipping.NewTrackingRef`, `o.NoteTrackingCode`, `Shipping.RecordTyped` in the same transaction. With `HandoverPickup` and a shipment: `ValidationError` on `shipment`, "O código de rastreio é só para entrega.".
- `AddTrackingCode(ctx, TrackingCodeInput) (TrackingCodeView, error)` — `order:write`; delivery order not cancelled; `NoteTrackingCode` + `RecordTyped` + `Update`, one transaction; answers the order view, the shipment and a `wa.me` link (`MessageShipped`).
- `BuyLabel(ctx, LabelInput) (LabelView, error)` — `shipping:buy` (`authz.Require(ctx, identity.PermShippingBuy)`); requires `Idempotency-Key`. In one read transaction: the order is a delivery order, in phase ready (rule 9: the phase, never a key), not cancelled, with a Melhor Envio choice (`ErrLabelNotAllowed`, 409 `label_state`, "Este pedido não pode ter etiqueta agora."); `ParseRecipientDocument` and `ParseInvoiceKey`; the carrier's `NeedsRecipientDocument` and no document → `ValidationError` on `recipientDocument`, "Informe o CPF de quem recebe. Esta transportadora pede.". Builds `LabelRequest` (recipient from the customer's name and WhatsApp, the store page contact's email when there is one, the order's address; parcels from `shipping.LineParcels` over the order's lines and `Catalog.Packages`). Then, outside the transaction, `Shipping.BuyLabel`. `Idempotency.Remember` stores the order id; a replay calls `BuyLabel` again, which resumes and returns the same shipments. `LabelView{Shipments []LabelShipment; Cost *shared.Money /* owner */}`.
- `SendShipmentMessage(ctx, order, shipment) (LinkView, error)` — `order:write`; `Shipping.Shipment`; a shipment with a code; the `wa.me` text "Olá, {nome}! Aqui é da {loja}. Seu pedido {número} foi enviado pela {Transportadora}. Código de rastreio: {código}." plus " Acompanhe em: {site}" when the carrier's site takes the code. `MessageShipped = "shipped"` is a new `MessageKind` (order_messages' CHECK gains it in 0030; the text holds no tracking link).
- `Get` and the order `View` gain `Shipping *ShippingChoiceView{Source; CarrierName; ServiceName; Price; Days; PostalCode; QuotedAt; Stale bool}` and `CarrierPostedAt *time.Time`.
- `Today`: a `NeedCarrierPosted` need (`"carrier_posted"`) for every active order with `AwaitsHandoverAfterPost()`, after `ready_not_handed_over`, with `days` since posting.

**System** (`system.go`): `HandOverByCarrier(ctx, tenant shared.TenantID, id shared.OrderID, ref shipping.TrackingRef) error` — `authz.RequireSystem` and `authz.GrantSystem(ctx, identity.PermOrderWrite)`; loads the order, fills any pending store order sourcing first (as `ReleaseWithoutDeposit` does), calls `o.HandOverByCarrier`, `Update`, publishes `Advanced` when moved. Already handed over or cancelled → nil (the relay marks the event done).

**Store page (`store.go`, `store_place.go`):**

- `ForStorefront` gains `ShippingQuote(ctx, StoreShippingInput) (StoreShippingView, error)`: `authz.RequireStore`; `storeLines`; cart; `Shipping.Quote(Store: true)`; `StoreShippingView{Options []StoreShippingOption; CarrierFailed bool /* ProviderUnavailable or ProviderBusy */; ToAgree bool /* no option at all */}`. Never the provider state's other words, packages or missing products.
- `Quote` with `Shipping` set: `Shipping.Option`; the quote's `Total` includes the frete, `Freight` and `Shipping` are set; `ErrOptionGone` → the view's `ShippingGone` true and no frete (the summary asks again).
- `Place`: `storeTerms` gains the choice: delivery with `ShippingOption` → `Shipping.Option(cart, address CEP and UF)`; `ErrOptionGone` passes through (409 `shipping_option_gone`); freight = the option's price. Delivery without an option → `Shipping.Quote`; any option → `ValidationError` on `shippingOptionId`, "Escolha uma opção de frete."; none → freight zero ("Frete a combinar com a loja"). The `Expected.TotalCents` check now includes the frete, and a moved price is the existing `*QuoteChangedError` (409 `store_quote_changed`) whose `Quote` carries the new frete. `StorePlacedView` gains `Freight` and `Shipping`.
- `StoreQuoteView` gains `Freight shared.Money`, `Shipping *StoreShippingChoice{CarrierName, ServiceName string; Days int}`, `ShippingGone bool`; `Total` is lines + frete. `FreightToAgree` stays true on a delivery with no option chosen.
- `ClientOrderView` gains `Freight shared.Money`, `Shipping *StoreShippingChoice` and `Shipments []ClientShipmentView{CarrierName, Code, ServiceName, State string; Site string; SiteWithCode bool; PostedAt, DeliveredAt *time.Time; Events []ClientEventView{Kind; At}}`, filled in `Track` and `MyOrder` through `Shipping.ClientShipments` (the record's id is known inside app/order; the tracking page never learns it). `clientAmountsOf` uses the new deposit base.

**Errors:** `ErrLabelNotAllowed`, `*ShippingQuoteChangedError` (matches `shared.ErrConflict`), `ErrNotDelivery` (domain's).

**Tests (11.6):** `TestShippingQuote_ResolvesLinesAndCart`, `TestCreate_TakesQuotedOption` (freight from the option, adjusted freight kept, choice stamped with LinesKey), `TestCreate_OptionPriceChanged` (409, nothing saved), `TestChange_KeepsChoiceAndGoesStale`, `TestChange_RemoveShipping`, `TestChange_PickupDropsChoice`, `TestChange_FreightAfterPaymentNeedsManage`, `TestDeposit_LeavesFreightOut` (create and view), `TestAdvance_HandOverWithTypedCode` (shipment recorded in the same transaction; pickup refused), `TestAddTrackingCode`, `TestBuyLabel_Permissions` (staff and viewer refused; admin allowed), `TestBuyLabel_NotReadyOrNoChoice`, `TestBuyLabel_DocumentRequired`, `TestBuyLabel_IdempotentReplay`, `TestSendShipmentMessage_Text` (no tracking link, no supplier), `TestHandOverByCarrier_System` (moved, noted, already), `TestToday_CarrierPosted`, store: `TestStoreShippingQuote_ViewHidesProviderDetails`, `TestPlace_WithOption`, `TestPlace_OptionGone`, `TestPlace_DeliveryWithoutOptionWhenOptionsExist`, `TestPlace_ToAgreeWithoutSources`, `TestPlace_PriceMovedIsQuoteChanged`, `TestTrack_ShowsShipmentsNeverCost` (the visibility list).

### 3.3 `app/storefront` (step 11.6)

- `UseCases` gains `ShippingQuote(ctx, apporder.StoreShippingInput) (apporder.StoreShippingView, error)`: `published` first (`ErrNotPublished`), then `Orders.ShippingQuote`. `Orders` (the port) gains the method.
- `Place` maps the new fields; the confirmation email's lines gain "Frete R$ {valor} ({Transportadora} {serviço})" when there is one, and "Frete a combinar com a loja" otherwise on a delivery (texts in the design document).
- Tests: `TestShippingQuote_UnpublishedRefused`, `TestConfirmation_FreightLine`.

### 3.4 `app/catalog` (step 11.6, Sonnet after the order part)

- Item and kit writes take `Package *shipping.PackageInput`, parsed with `shipping.ParsePackage(in, "package")`; views carry `Package`. `catalog:write`; no cost rule.
- `OrderLines` and `StoreLines` fill each `OrderLine.Parcels` with `shipping.LineParcels` (the kit's own package or its items after swaps; `Ref` `kit:{id}` / `item:{id}`; names from the snapshot).
- `Packages(ctx, items, kits)` for labels (`order:write`).
- The store catalog's views do **not** gain the package (the client does not need it); the cache keys stay.
- Tests: `TestReplaceItem_Package`, `TestReplaceKit_PackageOptional`, `TestOrderLines_Parcels` (kit with and without a package, a swap), `TestStoreLines_Parcels`.

### 3.5 `app/purchasing` (step 11.6, Sonnet)

- `MarkInTransit(ctx, InTransitInput{ID; Version; Tracking *TrackingInput})`: `shipping.NewTrackingRef` when given (field errors named `tracking.<field>`).
- `SetTracking(ctx, SetTrackingInput{ID; Version; Tracking *TrackingInput /* nil clears */})` — `purchase:write`.
- `SupplierOrderView` and the Receber itens groups gain `Tracking *TrackingView{Carrier, CarrierName, Code, Site string; SiteWithCode bool}`.
- Tests: `TestMarkInTransit_WithCode`, `TestSetTracking_Permissions`, `TestToReceive_ShowsCode`.

### 3.6 `app/clientarea` (step 11.6)

No new port: `MyOrder` returns the extended `apporder.ClientOrderView`. Test `TestOrder_ShipmentsWithoutInternalFields`.

### 3.7 `app/shared` (step 11.5)

`Scope`'s doc comment adds the Melhor Envio callback to the list of use cases that set a scope themselves: "the Melhor Envio callback (the tenant and user bound to the OAuth state; ADR 0038)". `authz` itself does not change.

### 3.8 `adapter/inproc` (step 11.6)

- `order_shipping.go`: `OrderShipping` implements `apporder.Shipping` over `appshipping.ForOrders`; translation only (`ShippingRequest` → `QuoteRequest`, `TrackingRef` → `TypedInput`). It adds no power.
- `shipping_roles.go`: `ShippingRoles` implements `appshipping.StaffRoles` over the tenancy membership read (`apptenancy` repository method `RoleOf(ctx, tenant, user)`, run in the scope the callback set).
- `order_ports.go`: `OrderCatalog` maps `appcatalog.OrderLine.Parcels` into `order.LineSpec.Parcels`, and adds `Packages`.
- `storefront_ports.go`: the storefront's `Orders` adapter forwards `ShippingQuote`.
- Tests: `TestOrderShipping_Translates`, `TestShippingRoles_ReadsInCallbackScope`, `TestOrderCatalog_Parcels`.

---

## 4. Adapters

### 4.1 `adapter/melhorenvio` (step 11.7, Sonnet; Opus reviews OAuth and the signature)

Files: `doc.go`, `client.go` (`Client`, `Options`, `New`), `oauth.go`, `calculate.go`, `cart.go`, `labels.go`, `tracking.go`, `webhook.go`, `money.go`, `errors.go`, `assumptions.go`, `testdata/*.json` (recorded shapes from the docs), `mefake/` (in-memory fake server: OAuth pages, every endpoint, a dev page that posts signed webhooks), and `client_test.go`.

- **Standard library only:** `net/http`, `encoding/json`, `crypto/hmac`, `crypto/sha256`, `encoding/base64`, `net/url`. No SDK, no generated code.
- `Options{BaseURL, ClientID string; ClientSecret config.Secret; RedirectURL, Contact string; HTTP *http.Client}`. Every request: `Authorization: Bearer {token}`, `Accept` and `Content-Type: application/json`, `User-Agent: Encomendo ({MELHOR_ENVIO_CONTACT})`. A 10 s client timeout; `Calculate` gets the 3 s context from the app.
- **OAuth:** `AuthorizeURL(state)` = `{base}/oauth/authorize?client_id=…&redirect_uri=…&response_type=code&state=…&scope=cart-read cart-write shipping-calculate shipping-checkout shipping-generate shipping-print shipping-tracking shipping-cancel orders-read users-read` (query-escaped). `Exchange` and `Refresh` POST `{base}/oauth/token` (form or JSON as the docs show; `grant_type`, `client_id`, `client_secret`, `redirect_uri`, `code` / `refresh_token`). `expires_in` seconds → `AccessExpiresIn`; the refresh expiry is `RefreshTokenLife` from now (`assumptions.go`).
- **Calls:** `POST /api/v2/me/shipment/calculate` (`from.postal_code`, `to.postal_code`, `products[{id, width, height, length, weight, insurance_value, quantity}]`, `options{receipt:false, own_hand:false}`, `services` when one) → keeps entries without `error`, maps `custom_price` → cents, `custom_delivery_range.max` (else `custom_delivery_time`) → days, `company.name` → `shipping.CarrierOfCompany`, `packages[]` → `Volume`s. `POST /api/v2/me/cart` (from, to, products with `unitary_value`, volumes, `options{insurance_value, receipt:false, own_hand:false, non_commercial: invoice empty, invoice{key}, tags[{tag: shipment id, url: null}]}`), `GET /api/v2/me/cart` (FindInCart by tag), `DELETE /api/v2/me/cart/{id}`, `GET /api/v2/me/orders/{id}`, `POST /api/v2/me/shipment/checkout {orders}`, `/generate {orders}`, `/print {mode:"public", orders}` → `url`, `/tracking {orders}`, `/cancel {order:{id, reason_id:"2", description}}`, `GET /api/v2/me` (account), `GET /api/v2/me/balance`.
- **Money and weights without floats** (`money.go`): prices arrive as JSON strings or numbers (`json.Number`), parsed to cents by splitting on "." (at most two decimals, else an error); grams go out as a decimal string of kilograms (`350` → `"0.350"`); declared values as reais strings from cents. Insurance is 0 for every product when "Declarar o valor dos produtos" is off; the content declaration's `unitary_value` always carries the line value, because the declaração de conteúdo must list what is inside (amendment A9).
- **Errors** (`errors.go`): timeout, connection error, 5xx, 429 → `appshipping.ErrProviderUnavailable`; 401 → `ErrProviderUnauthorized`; 422/400 on checkout whose message names the balance ("saldo", `assumptions.go`) → `ErrInsufficientBalance`; other 400/422 → `*RefusedError` with the messages (digit runs of 11+ masked); 404 → `ErrProviderNotFound`. No error string carries a token, a CPF or a request body.
- **Webhook** (`webhook.go`): `VerifySignature(secret config.Secret, body []byte, header string) bool` — HMAC-SHA256 of the raw body under the app's client secret, the header decoded as **standard base64** (`assumptions.go`: Melhor Envio's documentation shows `base64_encode(hash_hmac('sha256', $body, $secret, true))`; 11.14 confirms against the sandbox and switches the one constant to hex if needed), compared with `hmac.Equal`; a missing or undecodable header is false. `ParseWebhook(body) (shipping.WebhookEvent, error)`: `{event, data{id, status, tracking, posted_at, delivered_at, canceled_at, …}}`; `order.posted` → posted at `data.posted_at`, `order.delivered` → delivered, `order.undelivered` → undelivered, `order.cancelled` → cancelled; every other event → `ErrIgnoredEvent` (answered 200, stored nowhere). Times without a zone are read in America/Sao_Paulo (`assumptions.go`).
- **Log masks:** the adapter never logs a body; `slog` gets the path, status and duration only.

**Contract suite** (`test/contract/shippingports/provider.go`): one suite over `appshipping.Provider`, run against `appshipping/fake.Provider` and against `melhorenvio.Client` pointed at an `httptest` server replaying `testdata/` (and `mefake`). Cases: exchange and refresh; calculate keeps priced options, drops errored ones, maps money exactly; the cart's tag is found again; checkout of a paid order is refused by OrderStatus first; insufficient balance; print returns a URL; tracking maps every status; 401 → unauthorized; timeout → unavailable. Signature tests: valid, tampered body, wrong secret, missing header, hex instead of base64 refused.

**`cmd/fakemelhorenvio`** (dev compose profile `shipping` and Playwright only, never in a production image, like `cmd/fakeasaas`): serves `mefake` with `/oauth/authorize` (a page with "Autorizar" that redirects back with a code), `/oauth/token`, the API, and `/dev` to post a signed `order.posted` or `order.delivered` webhook to the API. Settings: `FAKEME_ADDR` (`:8083`), `FAKEME_PUBLIC_URL`, `FAKEME_CLIENT_SECRET` (signs webhooks), `FAKEME_WEBHOOK_URL`, `FAKEME_BALANCE_CENTS`. `deploy/fakemelhorenvio.dev.Dockerfile`; compose profile `shipping` sets the API's `MELHOR_ENVIO_*` to it.

### 4.2 `adapter/postgres` (step 11.8, Sonnet)

- `models/shipping.go`: `ShippingSettings`, `ShippingConnection`, `ShippingRule`, `Shipment`, `ShipmentEvent` with `toDomain`/`fromDomain`.
- `shipping_repo.go`: `SettingsRepo`, `Connections`, `Shipments`, `Events`, `StoreRules` (a plain read: the store page scope may read `shipping_rules`), `StoreSource` (`SELECT * FROM store_shipping_source()`), `ClientReads` (`client_order_shipments` by order id), `ShippingStores` (the worker's due lists as `encomendo_platform`), `ShippingWebhookInbox` (`SELECT melhor_envio_webhook_event(…)` in an empty scope; implements `appshipping.WebhookInbox`).
- `order_repo.go` / `models/order.go`: the shipping and `carrier_posted_at` columns (column-listed `Select` on update, as the GORM rule says), `InsertFromStore` writes the choice; `order_client_reads.go` reads the three new `client_orders` columns.
- `catalog_repo.go` / models: the package columns of items and kits.
- `purchasing_repo.go` / models: the tracking columns.
- `errors.go`: `shipments_one_live_label_idx` 23505 → `shipping.ErrShipmentBusy`.
- Tests (`test/integration/postgres/shipping_test.go`, plus the contract suites `test/contract/shippingports/{settings,connections,shipments,events}.go` run against fakes and Postgres): round trips; rules replaced whole; version conflicts; the live-label unique index; `Pending`/`MarkApplied`; the store source read in a store page scope; the client view by order.

### 4.3 Token cipher (step 11.8)

No new package. `adapter/secretbox.Box` (built in milestone 10 for this) implements `appshipping.Vault`. A second `Box` is built from **`SHIPPING_TOKEN_KEYS`** ("id:base64,id:base64", 32 bytes each) and `SHIPPING_TOKEN_KEY_ID` (optional with one key), never from the payment keys, so one leaked key opens one kind of secret. `platform/config/shipping.go` reads them like `keyRing` (refactored into a shared reader taking the variable names); `DevShippingTokenKey` is refused outside development. Rotation: add a key, point `SHIPPING_TOKEN_KEY_ID` at it; the daily refresh reseals every refreshed connection under it. Test: `TestVault_RoundTripBindAndRotate` (a wrong bind, a wrong key id, a rotated key opens the old ciphertext).

### 4.4 `adapter/redis` (step 11.8)

- **Quote cache:** the generic `Cache` with `appshared.TenantKey(tenant, "shipping", "quote", cep, fingerprint)`; `DeleteByPrefix(TenantKey(tenant, "shipping", "quote"))` after a settings, rules, connect or disconnect write. Nothing new in the adapter.
- `shipping_oauth.go`: `OAuthStates` on `g:ott:shipping-oauth:{sha256 hex}` with `SET … EX 600` and `GETDEL`, fail closed like `OneTimeTokens` (amendment A5: the callback knows no store until it reads the state).
- `shipping_budget.go`: `ProviderBudget` over the rate limiter, key `g:rl:melhor-envio-quote:store:{tenant}`, 600 quotes per 10 minutes per store, failing open.
- Tests (`test/integration/redis/shipping_test.go`): key shapes, TTL, GETDEL single use, Redis down → `Take` fails closed and the cache falls back.

### 4.5 Configuration and logs (step 11.8)

`platform/config/shipping.go`, `Config.Shipping`:

| Variable | Rule |
| --- | --- |
| `MELHOR_ENVIO_ENABLED` | bool, default false. Off: nothing below is read; the Melhor Envio source, the connect routes and the webhook answer 404; table quotes and typed codes still work |
| `MELHOR_ENVIO_BASE_URL` | required when on; https outside development (`https://melhorenvio.com.br`, `https://sandbox.melhorenvio.com.br`, or the dev fake) |
| `MELHOR_ENVIO_CLIENT_ID` | required when on |
| `MELHOR_ENVIO_CLIENT_SECRET` | required when on; a `Secret` (also the webhook's HMAC key) |
| `MELHOR_ENVIO_REDIRECT_URL` | required when on; must be `ADMIN_ORIGIN` + `/api/v1/shipping/melhor-envio/callback` (Load checks it: the binding cookie lives on the admin's origin) |
| `MELHOR_ENVIO_CONTACT` | required when on; an email, in the `User-Agent` |
| `SHIPPING_TOKEN_KEYS`, `SHIPPING_TOKEN_KEY_ID` | required when on; as `PAYMENT_ACCOUNT_KEYS` |

`Config.String` and `LogValue` print none of the secrets. The request logger already drops query strings; the callback's `code` and `state` never reach a log line.

---

## 5. HTTP and contract

### 5.1 Routes

Every admin route is under `/api/v1/admin`, behind authn, with the default `admin-read` / `admin-write` and `api-ip` rules. Tag `shipping`. "Off" means `MELHOR_ENVIO_ENABLED` off → `404 not_found`.

| Method and path | Operation | Permission | Served by | Request → response |
| --- | --- | --- | --- | --- |
| GET `/shipping/settings` | `getShippingSettings` | `settings:write` | shipping | — → `ShippingSettings` |
| PUT `/shipping/settings` | `saveShippingSettings` | `settings:write` | shipping | `SaveShippingSettingsRequest` → `ShippingSettings` |
| PUT `/shipping/rules` | `saveShippingRules` | `settings:write` | shipping | `SaveShippingRulesRequest` → `ShippingSettings` |
| GET `/shipping/connection` | `getShippingConnection` | `shipping:connect` | shipping (off: 404) | — → `ShippingConnection` |
| POST `/shipping/melhor-envio/connect` | `startMelhorEnvioConnection` | `shipping:connect` | shipping (off: 404) | `EmptyRequest` → `MelhorEnvioAuthorization` + `Set-Cookie` |
| DELETE `/shipping/melhor-envio/connection` | `disconnectMelhorEnvio` | `shipping:connect` | shipping (off: 404) | — → 204 |
| POST `/orders/shipping-quote` | `quoteOrderShipping` | `order:write` | order | `OrderShippingQuoteRequest` → `ShippingQuote` |
| GET `/orders/{orderId}/shipments` | `listOrderShipments` | `order:read` | shipping | — → `OrderShipments` |
| POST `/orders/{orderId}/shipments` | `addOrderTrackingCode` | `order:write` | order | `TrackingCodeRequest` → `TrackingCodeAdded` |
| DELETE `/orders/{orderId}/shipments/{shipmentId}` | `removeOrderTrackingCode` | `order:write` | shipping | — → 204 |
| POST `/orders/{orderId}/shipments/label` | `buyShippingLabel` | `shipping:buy` | order (off: 404) | `BuyLabelRequest` + `Idempotency-Key` → 201 `LabelPurchase` |
| POST `/orders/{orderId}/shipments/{shipmentId}/print` | `printShippingLabel` | `order:write` | shipping (off: 404) | `EmptyRequest` → `LabelPrint` |
| POST `/orders/{orderId}/shipments/{shipmentId}/cancel` | `cancelShippingLabel` | `shipping:buy` | shipping (off: 404) | `EmptyRequest` → `Shipment` |
| POST `/orders/{orderId}/shipments/{shipmentId}/whatsapp` | `sendShipmentMessage` | `order:write` | order | `EmptyRequest` → `TrackingLink`-shaped `{whatsappUrl}` (`ShipmentMessage`) |
| PUT `/purchasing/supplier-orders/{supplierOrderId}/tracking` | `setSupplierOrderTracking` | `purchase:write` | purchasing | `SupplierOrderTrackingRequest` → `SupplierOrder` |
| POST `/api/v1/store/shipping/quote` | `quoteStoreShipping` | public (store host) | storefront | `StoreShippingQuoteRequest` → `StoreShippingQuote` |
| GET `/api/v1/shipping/melhor-envio/callback` | `completeMelhorEnvioConnection` | public; the state and the binding cookie | shipping | query `code`, `state`, `error` → 303 to the admin |
| POST `/api/v1/webhooks/melhor-envio` | `receiveMelhorEnvioWebhook` | public; `X-ME-Signature` | handler + `WebhookInbox` (off: 404) | Melhor Envio's event → 200, no body |

**Changed operations** (served today; new fields are optional until 11.9 serves them):

- `quoteOrder`, `createOrder`, `changeOrder`: `TermsInput` gains `shippingOptionId`, `shippingPriceCents`, `removeShipping`; `Quote` gains `shipping`. `409 shipping_quote_changed` (with `shippingQuote`) and `409 shipping_option_gone`.
- `getOrder` and every `Order` answer: `shipping` (`OrderShippingChoice`, null without one) and `carrierPostedAt`.
- `advanceOrder`: `AdvanceRequest.shipment` (`TrackingInput`).
- `orderHistory`: `HistoryKind` gains `tracking_code`, `carrier_posted`; `HistoryEntry` gains `carrier`, `carrierName`, `trackingCode`.
- `getToday`: `NeedKind` gains `carrier_posted`.
- `getItem`, `createItem`, `replaceItem`, `getKit`, `createKit`, `replaceKit`: `package` on `Item`, `ItemInput`, `Kit`, `KitInput`.
- `markSupplierOrderInTransit`: request `InTransitRequest` (`version` + optional `tracking`); `SupplierOrder`, `ToReceiveGroup` gain `tracking`.
- `quoteStoreOrder`: `StoreQuoteRequest.shipping` (`{cep, optionId}`); `StoreQuote` gains `freight`, `shipping`, `shippingGone`; `total` now includes the chosen frete.
- `placeStoreOrder`: `StoreOrderRequest.shippingOptionId`; `expected.totalCents` includes the frete; `StorePlacedOrder` gains `freight`, `shipping`; `409 shipping_option_gone`.
- `getStoreTracking`, `getClientOrder`: `ClientOrder` gains `freight`, `shipping`, `shipments`.
- `Permission` gains `shipping:buy`, `shipping:connect`.

### 5.2 The OAuth callback

1. The owner taps "Conectar Melhor Envio". The admin POSTs `startMelhorEnvioConnection`; the answer is `{authorizeUrl}` and `Set-Cookie: __Host-encomendo_me_oauth={binding}; Path=/; Max-Age=600; HttpOnly; Secure; SameSite=Lax` (`encomendo_me_oauth` without `Secure` on plain-HTTP development, as the refresh cookie). The admin sends the browser to `authorizeUrl` (the Android shell opens it in the same WebView, so the cookie comes back).
2. Melhor Envio redirects to `MELHOR_ENVIO_REDIRECT_URL` on the admin's origin, which proxies `/api` to the API (`deploy/web/nginx.conf.template`). `SameSite=Lax` sends the cookie on that top-level GET.
3. `handler.MelhorEnvioCallback` reads `state`, `code`, `error` and the cookie (no body, no bearer), calls `CompleteConnect`, clears the cookie, and answers **303** to `{ADMIN_ORIGIN}/configuracoes?melhorEnvio={conectado|recusado|expirado|sem-permissao|falhou}#envio`. Every outcome redirects; none names a store or echoes the code. `Referrer-Policy: no-referrer` and `Cache-Control: no-store` on the answer.
4. The settings page reads the query, shows the message (design document, Configurações › Envio) and drops the query with `router.replace`.

Why the cookie: without it, someone could start a connection for their own store and send the owner of another store the authorize link; that owner's Melhor Envio account (and balance) would be linked to the attacker's store. The binding makes the callback valid only in the browser that started it.

### 5.3 The webhook

`handler.MelhorEnvioWebhook` (`POST /api/v1/webhooks/melhor-envio`): per-IP rule before the body; body at most 64 KB (413); `melhorenvio.VerifySignature` on the raw body before anything is parsed (401, no body, on any failure); `ParseWebhook` (an ignored event → 200; malformed → 400); `WebhookInbox.Store` → `stored` / `duplicate` / `unknown` all answer 200 (Melhor Envio retries only failures; an unknown id is logged at info, never retried); a database failure → 500 (Melhor Envio retries 5 times, 15 minutes apart, and the 6-hourly poll covers the rest). 6 s is Melhor Envio's timeout: the handler does no provider call. No answer carries a body.

### 5.4 Problem codes (`respond/problem.go`, step 11.9)

New codes, added to the `Problem.code` enum in this step: `shipping_not_connected`, `shipping_reconnect`, `shipping_no_origin`, `shipping_balance`, `shipping_option_gone`, `shipping_quote_changed`, `label_state`, `shipment_state`. Reused: `provider_unavailable` (title "Não foi possível falar com o Melhor Envio agora. Tente de novo em instantes." for the shipping sentinels), `provider_refused` ("O Melhor Envio recusou: {motivo}."), `conflict`, `invalid`, `not_found`, `store_quote_changed`. `Problem` gains `shippingQuote` (with `shipping_quote_changed`); `StoreProblem` keeps `quote` (whose `StoreQuote` now holds the frete). `TestCodes_AreInTheContract` gains the eight.

### 5.5 Rate limits (`ratelimit/ratelimit.go`, step 11.9)

| Rule | Kind | Limit | Where |
| --- | --- | --- | --- |
| `store-freight` (`StoreFreightByIP`) | IP | 60 per 10 min | `quoteStoreShipping` (the name `store-quote` already belongs to Monte o seu's quote; amendment A7) |
| `shipping-webhook` (`ShippingWebhookByIP`) | IP | 3000 per minute | `receiveMelhorEnvioWebhook`, counted before the body |
| `shipping-callback` (`ShippingCallbackByIP`) | IP | 30 per 10 min | `completeMelhorEnvioConnection` |
| `melhor-envio-quote` (app-level `ProviderBudget`) | store | 600 per 10 min | store page quotes that reach Melhor Envio; spent → table only (`busy`) |

`Rules()` lists the three HTTP rules; `TestRouter_EveryRouteHasARule` covers the routes once `x-unserved` is gone.

### 5.6 Visibility tests (step 11.9)

`TestStoreAndClient_NeverInternal` (the M7 list) gains: no `labelCost`, `cost`, `providerOrderId`, `protocol`, `balance`, `accountEmail`, `document`, `origin`, `packages`/`packed`, `tracking` of a supplier order, `carrierPostedAt` or `missing` in `quoteStoreShipping`, `quoteStoreOrder`, `placeStoreOrder`, `getStoreTracking`, `getClientOrder`, `listClientOrders`. Admin: `listOrderShipments` and `buyShippingLabel` carry `labelCost` for the owner only (`TestShipments_LabelCostOwnerOnly`); `getShippingConnection` is owner only.

### 5.7 Wiring (`cmd/api/main.go` and `cmd/api/shipping.go`, step 11.9)

`buildShipping(cfg, db, cache, rdb, ids, clock, tenancyRepo) (*appshipping.Service, *handler.Shipping, *handler.MelhorEnvioWebhook, *handler.MelhorEnvioCallback)`: the Provider is `melhorenvio.New(...)` when enabled, else nil; the Vault is a `secretbox.Box` from `cfg.Shipping.TokenKeys` (enabled only); repositories, `redis.ShippingOAuth`, `redis.ShippingBudget`, `inproc.ShippingRoles`. Then `inproc.NewOrderShipping(shippingService)` goes into `apporder.Deps.Shipping` before `apporder.NewService` — app/shipping first, app/order second. `router.go` gains `Handlers.Shipping`, `Handlers.MelhorEnvioWebhook`, `Handlers.MelhorEnvioCallback` and the routes of 5.1.

### 5.8 Worker (`cmd/worker/shipping.go`, step 11.9)

`shippingJobs` with `loop(ctx, relayEvery)`, as `paymentJobs`:

- every `relayEvery`: stores with pending events (`ShippingStores.Due`) → `System.ApplyEvents`;
- every **6 hours** (`PollEvery`): stores with open labels → `System.Poll`;
- every **24 hours** (`RefreshEvery`): stores with a connection due → `System.RefreshDue`;
- each per store in its system scope, bounded deadlines, errors logged per store.

The jobs run only with `MELHOR_ENVIO_ENABLED` on. `handlers.go` gains `"shipping.shipment_posted": shipmentPosted(orders)`, which decodes `{order, shipment, carrier, carrierName, code}` and calls `apporder.System.HandOverByCarrier` in the relay's store (never one the payload names). It is registered whatever the switch says (a label bought before a switch-off still hands over).

### 5.9 API e2e (`test/e2e/shipping_test.go`, step 11.9)

Against `make stack-up` with the `shipping` profile (`fakemelhorenvio`): the owner saves the origin and a table rule; connects (follows the fake's authorize page with the cookie); quotes a store page cart by CEP (table + fake carriers); places with a Melhor Envio option (frete in the total, sinal without it); records the sinal; moves to ready; buys a label (fake balance); prints; posts a signed `order.posted` from the fake's dev page; the worker hands the order over ("O sistema"); the tracking page shows "Postado" and the code; a supplier code on a pedido de compra never reaches the tracking page; the x-unserved half of the suite passes once the marks are gone.

---

## 6. Web

### 6.1 `packages/api` (types regenerated in 11.1; functions by their steps)

- `src/shipping.ts` (11.10, all admin shipping calls, used by 11.10 and 11.11): `getShippingSettings`, `saveShippingSettings`, `saveShippingRules`, `getShippingConnection`, `startMelhorEnvioConnection`, `disconnectMelhorEnvio`, `quoteOrderShipping`, `listOrderShipments`, `addOrderTrackingCode`, `removeOrderTrackingCode`, `buyShippingLabel` (with `idempotencyKey()`), `printShippingLabel`, `cancelShippingLabel`, `sendShipmentMessage`; exported from `index.ts` (11.10 owns that line).
- `src/purchasing.ts` (11.11): `markSupplierOrderInTransit(id, version, tracking?)`, `setSupplierOrderTracking`.
- `src/orders.ts` (11.11): the terms' shipping fields and `advanceOrder`'s `shipment` pass through.
- `src/store.ts` (11.12): `quoteStoreShipping`; `quoteStoreOrder` and `placeStoreOrder` take the shipping fields.
- Tests next to each (`shipping.test.ts`, …) with MSW.

### 6.2 Admin (`web/apps/admin/src`)

Configurações is `features/settings` (one page with sections), so Envio is `features/settings/shipping/`, as Pagamento is `features/settings/payment/`.

| Area | Files | Step |
| --- | --- | --- |
| Configurações › Envio | `features/settings/shipping/ShippingSection.vue` (after Pagamento; Dono), `ConnectionCard.vue` (Conectar, state, account, balance, Reconectar, Desconectar), `OriginForm.vue`, `RulesEditor.vue`, `RuleFields.vue`, `store.ts` (`useShippingSettingsStore`), `originForm.ts`, `rulesForm.ts`, `callbackMessage.ts` (the `melhorEnvio` query → sentence), `testkit.ts` (MSW handlers from the contract), `shipping.test.ts`, `rules.test.ts`; `features/settings/views/SettingsView.vue` mounts the section and reads the query | 11.10 |
| Catálogo | `features/catalogo/components/PackageFields.vue` (four number fields, "Peso e medidas"), `ItemDrawer.vue` and `KitDrawer.vue` mount it, `itemForm.ts` and `kitForm.ts` carry `package`, `package.test.ts` | 11.10 |
| Pedidos: novo e alterar | `features/pedidos/components/ShippingQuotePanel.vue` ("Calcular frete", the options, "Os itens mudaram. Recalcular frete?"), `TermsFields.vue` mounts it under Entrega, `formStore.ts` / `orderForm.ts` carry the option and price, `QuoteSummary.vue` shows the carrier line, `shippingQuote.ts`, `shippingQuote.test.ts` | 11.11 |
| Pedido | `features/pedidos/components/ShipmentsPanel.vue` (Envio block: shipments, codes, `TrackingCode.vue`, events, label cost for the Dono, Comprar / Imprimir / Cancelar etiqueta, Informar código), `LabelDialog.vue` (CPF when needed, "Chave da nota fiscal"), `TrackingCodeDialog.vue`, `HandoverDialog.vue` (Transportadora + Código on Entrega), `shipmentStore.ts`, `historyText.ts` (two kinds), `shipments.test.ts`, `handover.test.ts` | 11.11 |
| Compras | `features/compras/components/InTransitDialog.vue` (new, replaces the plain confirm), `SupplierOrderLines.vue` / `views/SupplierOrderView.vue` / `components/EnviadasTab.vue` / `views/ReceberView.vue` show the code, `comprasTracking.test.ts` | 11.11 |
| Hoje | `features/hoje/components/NeedsYou.vue` (`carrier_posted`), `features/hoje/store.ts` (the Dono's reconnect entry from `getShippingSettings`), `hojeShipping.test.ts` | 11.11 (amendment A11: both Hoje entries in one step) |
| Shared | `src/components/TrackingCode.vue` ("Copiar código", "Abrir site da transportadora"; `clipboard.ts`, `openLink.ts`), `src/shippingLabels.ts` (event and state words, `Chega em até…`) | 11.11 creates; 11.10 may import only after 11.11 lands, so 11.10 does not use them |
| Fixtures | `src/testing/orders.ts` and `src/testing/today.ts` gain the new fields | 11.11 |

Phone (390 × 844): the options are a radio list of cards; ShipmentsPanel's actions go behind `ActionMenu` when there are three or more; dialogs are sheets with `enc-sheet-actions`. Playwright: `e2e/envio.spec.ts` + `e2e/phone-envio.spec.ts` (11.10, against MSW-free stack mocks as `*.mock.spec.ts` where the backend is not served yet), `e2e/pedidos-envio.spec.ts` + `e2e/phone-pedidos-envio.spec.ts` and `e2e/phone-compras-rastreio.spec.ts` (11.11).

### 6.3 Store (`web/apps/store`, `web/packages/storefront`) — step 11.12

| Area | Files |
| --- | --- |
| Calculator | `packages/storefront/src/components/ShippingCalculator.vue` (CEP field, "Calcular", the options or the messages; used on ItemDetail, KitDetail and in OrderSummary), `ShippingOptions.vue` (the checkout's radio list, with "Retirar na loja" outside it), `packages/storefront/src/shipping.ts` (`daysLine(n)`, `normalizeCep`), `shipping.test.ts` |
| Cart state | `apps/store/src/stores/shipping.ts` (Pinia: the CEP for the session, the last quote by cart key, the chosen option id; `sessionStorage` for the CEP only), `stores/cart.ts` sends `shipping` with the quote |
| Checkout | `features/checkout/views/CheckoutView.vue` (Entrega: the CEP fills from the calculator, the options, "Escolha uma opção de frete."), `checkoutForm.ts` (`shippingOptionId`), `SummaryView.vue` and `ConfirmationView.vue` (the frete line, "O frete não entra no sinal."), `checkout.test.ts` additions |
| Item and kit detail | `packages/storefront/src/components/ItemDetail.vue`, `KitDetail.vue` mount the calculator; `apps/store/src/features/monte-o-seu/itemDetail.test.ts`, `features/kits` tests |
| Tracking and Minhas encomendas | `packages/storefront/src/components/TrackingShipments.vue` (carrier, code, "Copiar código", "Abrir site da transportadora", the events), `apps/store/src/features/tracking/TrackingDetail.vue` mounts it (Minhas encomendas reuses TrackingDetail), `tracking.test.ts`, `minhas-encomendas/orders.test.ts` |
| Styles | every style (Padrão, Custom, Clássica, Esportiva) goes through the shared composition; the calculator uses only `--store-*` variables |
| MSW | `apps/store/src/testing/fixtures.ts` gains the quote and tracking fixtures |
| Playwright | `e2e/store-frete.mock.spec.ts`, `e2e/phone-store-frete.mock.spec.ts` (until 11.9 serves), then `e2e/m11-store-flow.ts` against the stack; a check that no `labelCost` or supplier code appears in any store answer |

---

## 7. File ownership by step

Steps run in parallel only on disjoint files. **Shared files** have one owner; everyone else describes the change they need.

| Shared file | Owner |
| --- | --- |
| `docs/api/openapi.yaml` | 11.1 writes it (main session); later contract fixes by the main session; 11.9 removes `x-unserved` |
| `web/packages/api/src/types/schema.d.ts` | regenerated by whoever changes `openapi.yaml` (main session), never by hand |
| `backend/internal/adapter/postgres/migrations/0030_shipping.sql` | 11.4 (Opus subagent; main session merges) |
| `backend/internal/adapter/http/router.go`, `router_store.go` | 11.9 (main session) |
| `backend/cmd/api/main.go` (+ `cmd/api/shipping.go`) | 11.9 (main session) |
| `backend/cmd/worker/*` | 11.9 |
| `backend/internal/adapter/http/respond/problem.go`, `ratelimit/ratelimit.go` | 11.9 |
| `backend/internal/domain/identity/permission.go` | 11.5 |
| `backend/internal/app/shared/tx.go` (Scope comment) | 11.5 |
| `backend/internal/domain/audit/catalogue.go` | 11.3 |
| `backend/test/integration/rls/` fence allow-list | 11.4 |
| `backend/internal/platform/config/` | 11.8 |
| `deploy/docker-compose*.yml`, `deploy/fakemelhorenvio.dev.Dockerfile` | 11.7 |
| `web/packages/api/src/index.ts`, `shipping.ts` | 11.10 |
| `web/apps/admin/src/testing/{orders,today}.ts`, `src/components/TrackingCode.vue`, `src/shippingLabels.ts` | 11.11 |
| `CLAUDE.md` glossary, `docs/architecture.md`, `deploy/README.md` | 11.13 (main session) |

| Step | Owns | Reads only |
| --- | --- | --- |
| 11.2 | `backend/internal/domain/shipping/**`; `domain/shared/{taxid,cep,email}.go` (+ tests) and the three callers' one-line switches in `domain/portal/pix.go`, `domain/customer/address.go`, `domain/identity/email.go`; `domain/shared/id.go` (`ShippingRuleID`, `ShipmentID`) | — |
| 11.3 | `domain/catalog/**`, `domain/order/**`, `domain/purchasing/**`, `domain/audit/**`, `internal/testkit/**` | `domain/shipping` |
| 11.4 | `migrations/0030_shipping.sql`, `test/integration/rls/m11_test.go`, the fence test's list | domain |
| 11.5 | `app/shipping/**`, `domain/identity/permission.go` (+ test), `app/shared/tx.go` comment, `test/contract/shippingports/{settings,connections,shipments,events}.go` (suites over the fakes; 11.8 runs them on Postgres) | domain |
| 11.6 | `app/order/**`, `app/storefront/**`, `app/catalog/**`, `app/purchasing/**`, `app/clientarea/**`, `adapter/inproc/**` | app/shipping (ports only) |
| 11.7 | `adapter/melhorenvio/**` (incl. `mefake/`), `cmd/fakemelhorenvio/**`, `test/contract/shippingports/provider.go`, `deploy/docker-compose*.yml`, `deploy/fakemelhorenvio.dev.Dockerfile` | app/shipping ports |
| 11.8 | `adapter/postgres/{shipping_repo.go, shipping_client_reads.go, shipping_stores.go, shipping_webhook.go, models/shipping.go}` and the column changes in `order_repo.go`, `order_client_reads.go`, `models/order.go`, `catalog_repo.go`, `models/catalog.go`, `purchasing_repo.go`, `models/purchasing.go`, `errors.go`; `adapter/redis/{shipping_oauth.go, shipping_budget.go}`; `platform/config/{shipping.go, payments.go (key-ring reader)}`; `test/integration/{postgres,redis}/shipping_test.go` | migration, app ports |
| 11.9 | `adapter/http/**`, `cmd/api/**`, `cmd/worker/**`, `test/e2e/shipping_test.go`, the `x-unserved` marks | everything |
| 11.10 | `web/apps/admin/src/features/settings/shipping/**`, `features/settings/views/SettingsView.vue`, `features/catalogo/**`, `web/packages/api/src/{shipping.ts, shipping.test.ts, index.ts}`, `web/e2e/{envio,phone-envio}*.spec.ts` | schema.d.ts |
| 11.11 | `web/apps/admin/src/features/{pedidos,compras,hoje}/**`, `src/components/TrackingCode.vue`, `src/shippingLabels.ts`, `src/testing/{orders,today}.ts`, `web/packages/api/src/{orders,purchasing}.ts` (+ tests), `web/e2e/{pedidos-envio,phone-pedidos-envio,phone-compras-rastreio}*.spec.ts` | `packages/api/src/shipping.ts` |
| 11.12 | `web/apps/store/**`, `web/packages/storefront/**`, `web/packages/api/src/store.ts` (+ test), `web/e2e/*store-frete*`, `web/e2e/m11-store-flow.ts` | schema.d.ts |
| 11.13 | docs only | — |
| 11.14 | `web/e2e/m11-*.ts` fixes, the plan's boxes, `docs/build-plan.md` | — |

`domain/order/history.go`'s kinds and `web/apps/admin/src/features/pedidos/historyText.ts` got their two new cases in 11.1 only so the contract's enum keeps the web build green; 11.11 owns the file from there.

---

## 8. Tests per step (summary)

| Step | Levels |
| --- | --- |
| 11.2 | domain tables and fuzz (section 1.2) |
| 11.3 | domain: the sinal without the frete (draft, frozen, store, after a payment), store frete from a choice, LinesKey and stale, hand-over by carrier for every preset workflow, tracking code, catalog packages, purchasing tracking; the audit catalogue migration test |
| 11.4 | `make test-integration`: RLS five + six cases for each new table, the fence, every function in every scope, the client view's columns, no tokens in the audit log, the store insert's frete rules; migration up, down, up |
| 11.5 | use cases with fakes (section 3.1); the port contract suites against the fakes |
| 11.6 | use cases with fakes (sections 3.2–3.8); inproc translation tests; the client-visibility field list |
| 11.7 | provider contract suite (fake and recorded `httptest`); signature tests; money parsing fuzz (`FuzzParseCents`); timeout and retry |
| 11.8 | contract suites on Postgres and Redis; cipher round trip, wrong key, rotation; config tests for every variable rule |
| 11.9 | handler tests against the contract (`checkContract`), problem codes, the callback's redirects and cookie, the webhook's signature and limits, `TestRouter_EveryRouteHasARule`, visibility, worker job tests, the API e2e |
| 11.10–11.12 | Vitest with MSW (query by role and text; two workflows where a badge shows), Playwright desktop and `phone` (390 × 844, `scrollWidth <= innerWidth`) |
| 11.14 | the whole flow on `make stack-up`; the sandbox run when credentials come |

---

## 9. Hand-offs and risks

- **Open sinal amounts change on deploy.** The deposit is computed, so an open admin order with a frete that still waits for its sinal shows a smaller sinal after this release (the frete leaves it). A frozen sinal stays. An open Asaas Cobrança asks the old amount; it is still at most the balance due, so a payment of it is recorded (the deposit is reached and the rest counts as balance). No data migration is needed; 11.6 adds `TestDeposit_OpenOrderAfterDeploy` to pin the behaviour.
- **The redirect URI to register is the admin's**, `https://admin.encomendo.com.br/api/v1/shipping/melhor-envio/callback` in production and `http://localhost:5173/api/v1/shipping/melhor-envio/callback` (the admin's Vite proxy) in development, not the API host the plan's table names. The webhook stays on the API host.
- **Unconfirmed Melhor Envio facts** live in two files (`domain/shipping/carriers_assumptions.go`, `adapter/melhorenvio/assumptions.go`): the signature encoding, the carriers' CPF need and tracking URLs, the insufficient-balance answer, the event names and their times' zone, the refresh token's 45 days, `out_for_delivery`'s source. 11.14 confirms each against the sandbox.
- **Label price vs frete.** A label bought days later may cost more or less than the frete charged; the owner sees both. Nothing reconciles them.
- **A store page scope could forge a Melhor Envio frete** that RLS cannot check (section 2.3); server code is the only writer of that scope.
- **Melhor Envio's terms and limits** are still unread (the plan's blocked list); `ProviderBudget`'s 600 per 10 minutes per store is a guess to revisit.

---

## 10. Amendments to ADR 0038

Decisions this design makes that the ADR does not settle. The main session folds them into the ADR.

- **A1. Who calls whom.** `app/order → app/shipping` only. Labels are bought through `app/order.BuyLabel` (it owns the order facts), print and cancel are `app/shipping`'s; a posted label reaches the order through the outbox event `shipping.shipment_posted` and `apporder.System.HandOverByCarrier` in the worker. No port runs from shipping to order.
- **A2. Five tables, one renamed.** `shipping_settings` holds the origin, "Declarar o valor dos produtos" and the table's version (the ADR's `shipping_origins`); `shipping_rules`, `shipping_connections`, `shipments`, `shipment_events` as planned. A label purchase makes one shipment per cart item (one per volume for Correios, J&T and Loggi), grouped by order and volume.
- **A3. The store page reads the origin through a function.** The fence's allow-list gains only `shipping_rules` (read) — and the package columns, on tables already allowed. The origin CEP, the switch and the access token come through `store_shipping_source()`, which takes no tenant argument (0021's rule "none takes a tenant"), not through `store_shipping_token(tenant)`.
- **A4. Webhook and worker lists.** The webhook stores events through `melhor_envio_webhook_event(...)`, owned by the existing `encomendo_webhook_fn` (it looks the label up and inserts the event in one call, like `asaas_webhook_event`); the worker applies them. The worker's due lists are column grants to `encomendo_platform` (0029's pattern), not a `shipping_connections_due` function.
- **A5. The OAuth state key is global** (`g:ott:shipping-oauth:{hash}`, like the Google nonce): the callback knows no store until the state is read; the value carries the tenant and user. The quote cache is tenant-prefixed.
- **A6. The callback is bound to the browser** by a `__Host-` cookie set when the connection starts, and so runs on the admin's origin: `MELHOR_ENVIO_REDIRECT_URL` = `ADMIN_ORIGIN` + `/api/v1/shipping/melhor-envio/callback`. Paths follow the API's `/api/v1` prefix (the ADR wrote `/v1/…`). The callback re-reads the user's role in that store and sets its own scope (added to ADR 0009's list).
- **A7. Rate rule names.** `store-freight` (60 per 10 minutes per IP) for the store page's frete quote, since `store-quote` already names Monte o seu's quote; `shipping-webhook` and `shipping-callback`; plus an app-level budget of Melhor Envio quotes per store (600 per 10 minutes) after which the store page gets the table only.
- **A8. Keys.** `SHIPPING_TOKEN_KEYS` and `SHIPPING_TOKEN_KEY_ID` (a key ring as `PAYMENT_ACCOUNT_KEYS`), not a single `SHIPPING_TOKEN_KEY`; the cipher is the existing `adapter/secretbox`, not a new `adapter/crypto`. Tokens are bound to the store and the slot.
- **A9. Declared value and the content declaration.** With "Declarar o valor dos produtos" off, the insurance value is zero in the quote and the label; the content declaration still lists each product's value, which the declaração de conteúdo needs.
- **A10. Problem codes.** New: `shipping_not_connected`, `shipping_reconnect`, `shipping_no_origin`, `shipping_balance`, `shipping_option_gone`, `shipping_quote_changed` (the admin's, with the new options; the store page keeps `store_quote_changed`), `label_state`, `shipment_state`.
- **A11. Supplier codes can be set later** (`PUT …/tracking`) while the pedido de compra is open, and both Hoje entries (reconnect, posted) are built in step 11.11, so 11.10 and 11.11 never edit `features/hoje` together.
- **A12. A store page delivery may still be "a combinar"** only when the quote at Place finds no option at all; with options, one must be chosen.
- **A13. Carrier rules live in code.** Tracking URLs, "needs the CPF" and "one volume per label" are a table in `domain/shipping` (confirmed in 11.14); a table rule's option has no carrier (the store's own delivery).
- **A14. The hand-over message.** "Marcar como entregue" with a code, and any shipment with a code, offer "Enviar código pelo WhatsApp" (a new `wa.me` message, `shipped`), which ADR 0038's "the wa.me message for a handed-over order carries the code" needed a home for.
- **A15. Package limits** are 1 g to 100 kg and 1 to 200 cm per side; a carrier that takes less drops its option.
- **A16. A dev fake.** `cmd/fakemelhorenvio` (dev compose profile `shipping`, Playwright and the API e2e) stands in for Melhor Envio while there are no sandbox credentials, as `cmd/fakeasaas` does for Asaas. With `MELHOR_ENVIO_ENABLED` off nothing of Melhor Envio runs.
- **A17. Hoje's layout.** Every Hoje entry starts with the order's number and customer, so ADR 0038's "Pedido P-0231 postado, mas ainda em {status}" reads there as "P-0231 {cliente} Postado, mas ainda em {status}."
- **A18. Multi-volume: the order is handed over when every live label is posted.** A label that becomes posted publishes `shipping.shipment_posted` only when every live (not cancelled) label of the order is posted, delivered or undelivered, so the first box of two never hands the order over; the event names the label that completed the order. A typed code alone still hands over as before (it never goes through this event). The event is unconfirmed while any live label's post is only noted (A19).
- **A19. A post confirmed later hands over then.** A label that became posted on an event Melhor Envio did not confirm (the store could not be asked) carries `shipments.post_unconfirmed`. The next word Melhor Envio itself gives (a confirmed webhook event of any kind but a cancellation, or the poll finding the label posted or later) clears the mark and publishes `shipping.shipment_posted` again with `Confirmed` true, so `HandOverByCarrier` moves the order then; it is idempotent for an order already handed over. A shipment already delivered while unconfirmed is no longer polled and is left to staff. A webhook body with no time of its own and no `data.updated_at` (an undelivered label may have none) is ignored (answered 200), never stamped with its receipt time, so a retry is never a second event; the poll supplies it. Applying events runs on a loop of its own in the worker, and `ApplyEvents` is serialized per store.
- **A20. The UF check applies to a new or changed address or choice.** H1's "the UF is the CEP's" is checked when an order is created, when a change sends an address that is new or differs from the order's, and when the change takes a frete option. A change that leaves the saved address and the option alone is never refused for the UF of an address saved before the check.
- **A21. The Android shell keeps Melhor Envio's connection pages in its WebView, without the bridge, and forgets them after.** The OAuth callback needs the binding cookie the connect call set in the WebView's cookie jar, so the authorize page and the login it leads to load in the WebView. ADR 0029's `allowNavigation` stays empty (the release guard in `app/build.gradle` and `scripts/android-shell-guard-test.sh` still require `[]`): Capacitor 8 makes every `allowNavigation` host an allowed origin of its `androidBridge` web message listener (`Bridge.setAllowedOriginRules`), which would let Melhor Envio's scripts call the App and SystemBars plugins. Instead `NavigationPolicy` returns `STAY_EXTERNAL` for a main-frame navigation that is https, port 443, on the exact host `melhorenvio.com.br` (plus `sandbox.melhorenvio.com.br` only in a debuggable build), when its normalized path is under `/oauth/`, or while the connection is under way (`MelhorEnvioFlow`: from that page until any other page starts), which covers the login pages and redirects the authorize page leads to. `LockedWebViewClient` answers `STAY_EXTERNAL` with `false` itself, never through `BridgeWebViewClient`/`Bridge.launchIntent`. Such a page has no bridge: the `androidBridge` listener's origin rules are only `https://localhost` and the admin URL, Capacitor's document-start script is bound to the admin origin, the local server proxies only the admin and `localhost` authorities, and `onPageStarted` drops every plugin listener (`Bridge.reset`). Frames of Melhor Envio are refused like any other frame. Any other Melhor Envio link from the admin ("Abrir o Melhor Envio", a label to print) opens in the system browser like any site. When an admin page starts after a Melhor Envio page (the callback, Back or any admin page), and at the first admin page of each launch, the shell expires every cookie `CookieManager` holds for the Melhor Envio URLs seen (host and parent domain, root and each path prefix; never `removeAllCookies`, which would end the admin session) and deletes those origins' web storage. The device walkthrough is pending: it must confirm that the login completes inside the WebView (Melhor Envio's login page has reCAPTCHA v2 enabled, and its frame is refused), that no other host is needed, and that the Melhor Envio cookies are gone after the connection.

---

## 11. Security review fixes (binding, 2026-12-03)

`tenancy-security-reviewer` reviewed this design before any code. Every point below overrides the sections it names; each step that owns the code builds it with a test.

- **H1. The UF comes from the CEP, never from the client** (§1.2 `Rule.Matches`, §3.2 Place, §2.3, §4.4). A rule matches on the UF derived from the CEP (`domain/shipping/cep_states.go`, the CEP range table per UF), never on a typed UF. On the store page and in the admin, an address whose UF differs from its CEP's UF is a `ValidationError` on `address.state` ("O estado não confere com o CEP."). `store_shipping_choice_ok` also checks that the rule's region covers `p_cep`, through a SQL `cep_uf(char(8))` built from the same table; `TestCEPStates_MatchesSQL` keeps the Go and SQL tables equal. Owners: 11.2 (table, matching), 11.3 (address check), 11.4 (SQL function and test), 11.6 (Place and admin).
- **M1. `Fingerprint` always includes `Cart.Value`**, "Declarar" on or off, because "Grátis acima de" depends on it (11.2).
- **M2. `buyShippingLabel` hashes the idempotency body with `recipientDocument` removed**, so no CPF can be brute-forced from `idempotency_keys.request_hash` (11.9; 11.6 if the hash is made in the app).
- **M3. `CompleteConnect` refuses (`OutcomeForbidden`) unless the store is active and the user and the membership are active**, with the same checks authn makes (11.5).
- **M4. Webhook events are confirmed before they act.** Before applying `posted`, `delivered`, `undelivered` or `cancelled` from a webhook, the worker confirms it with `Provider.OrderStatus`, as `charge.payment_seen` does. If the store is disconnected it records the event, does not hand the order over, and Hoje shows it (11.5, 11.9).
- **M5. Audit:** `account_email` is flagged owner-only (`Cost`) in the catalogue (11.3); `audit_row` also drops `%_key_id` columns, so `TestAuditLog_NoTokens` holds (11.4).
- **M6. The client view's grants are explicit** (11.4): `encomendo_store_fn` gets SELECT on `shipments` only for `tenant_id, id, order_id, carrier, carrier_name, tracking_code, service_name, state, posted_at, delivered_at, created_at`, and on `shipment_events` only for `tenant_id, shipment_id, kind, occurred_at, applied_at`, with policies shaped like 0021's `store_fn_read ON payments`. The RLS test asserts `has_column_privilege` is false for `label_cost_cents, provider_order_id, protocol, service_ref, created_by, lease_until`.
- **L1.** `PrintLabel`, `CancelLabel`, `RemoveTyped` and `Shipment` return `ErrNotFound` for a shipment of another order than the path's (11.5, 11.6).
- **L2.** `store_shipping_source` returns the access token only when `state = 'connected' AND access_expires_at > now()` (11.4).
- **L3.** The `RefusedError` mask also covers formatted CPF and CNPJ (`123.456.789-09`, `12.345.678/0001-90`) (11.7); in production the callback accepts only the `__Host-` cookie name, the development name only when `ADMIN_ORIGIN` is plain `http` (11.9).
