package respond

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// Stable problem codes. Clients branch on these, never on titles or details.
// docs/api/openapi.yaml lists every one in the Problem schema.
const (
	CodeInvalid          = "invalid"
	CodeNotFound         = "not_found"
	CodeConflict         = "conflict"
	CodeForbidden        = "forbidden"
	CodeInternal         = "internal"
	CodeNotReady         = "not_ready"
	CodeMethodNotAllowed = "method_not_allowed"

	// The codes of staff sessions (ADR 0010) and of the team (ADR 0011).
	CodeUnauthenticated    = "unauthenticated"
	CodeInvalidCredentials = "invalid_credentials" //nolint:gosec // G101: a problem code, not a credential
	CodeTenantRequired     = "tenant_required"
	CodeVersionConflict    = "version_conflict"
	CodeRateLimited        = "rate_limited"
	CodeEmailTaken         = "email_taken"
	CodeSlugTaken          = "slug_taken"
	CodeAlreadyMember      = "already_member"
	CodeInvalidCode        = "invalid_code"
	CodeEmailUnavailable   = "email_unavailable"
	// CodeTenantSuspended is a suspended store (ADR 0022).
	CodeTenantSuspended = "tenant_suspended"
	// CodeTenantUnpaid is a store suspended for not paying Encomendo (ADR
	// 0049 section 8).
	CodeTenantUnpaid = "tenant_unpaid"
	// CodeOwnsUnpaidStore is a new store asked for by the Dono of an unpaid
	// one (ADR 0049 C28).
	CodeOwnsUnpaidStore = "owns_unpaid_store"

	// The codes of the catalog (ADRs 0025 and 0028).
	CodeNameTaken        = "name_taken"
	CodeCategoryInUse    = "category_in_use"
	CodeItemInKit        = "item_in_kit"
	CodeItemArchived     = "item_archived"
	CodePhotoLimit       = "photo_limit"
	CodePhotoInvalid     = "photo_invalid"
	CodePhotoNotUploaded = "photo_not_uploaded"

	// The codes of customers, orders and status workflows (ADR 0030).
	CodeInvalidTransition = "invalid_transition"
	// CodeShippedNotApplicable: only a carrier order passes through the
	// shipped phase ("Enviado", ADR 0041).
	CodeShippedNotApplicable = "shipped_not_applicable"
	CodeGuardFailed          = "guard_failed"
	CodeOrderNotEditable     = "order_not_editable"
	CodeOrderClosed          = "order_closed"
	CodeApprovalRequired     = "approval_required"
	CodePaymentExceedsDue    = "payment_exceeds_due"
	CodeInvalidItemMove      = "invalid_item_move"
	CodeNoBackupSupplier     = "no_backup_supplier"
	// CodeItemMovedByPurchasing: a bought item moves through Compras and
	// Receber itens, not the order screen (ADR 0031).
	CodeItemMovedByPurchasing = "item_moved_by_purchasing"
	// CodeItemMovedByProduction: with Produção on, an in-house item moves
	// on the production board; on the order only ready → installed (ADR
	// 0032).
	CodeItemMovedByProduction = "item_moved_by_production"
	CodeItemUnavailable       = "item_unavailable"
	CodePhoneTaken            = "phone_taken"
	CodeWorkflowNotFound      = "workflow_not_found"
	CodeIdempotencyKeyMissing = "idempotency_key_required"
	CodeIdempotencyKeyReused  = "idempotency_key_reused"

	// The codes of Compras and Receber itens (ADR 0031). Photo refusals of a
	// receipt reuse the catalog's codes.
	CodeItemNotToBuy          = "item_not_to_buy"
	CodeSupplierOrderReceived = "supplier_order_received"
	CodeLineClosed            = "line_closed"
	// The codes of restock lines and "Guardar no estoque" (ADR 0032).
	CodeRestockPending    = "restock_pending"
	CodeNoMainSupplier    = "no_main_supplier"
	CodeCannotKeepInStock = "cannot_keep_in_stock"

	// The codes of Estoque and Produção (ADR 0032).
	CodeStockDisabled      = "stock_disabled"
	CodeProductionDisabled = "production_disabled"
	CodeNotEnoughStock     = "not_enough_stock"
	CodeStockMoved         = "stock_moved"
	CodeStageInUse         = "stage_in_use"
	CodeAlreadyAssigned    = "already_assigned"
	CodeNotAssignee        = "not_assignee"
	CodeLastStage          = "last_stage"
	CodeNotLastStage       = "not_last_stage"

	// The codes of the store page and client accounts (ADR 0033).
	CodeStoreNotFound         = "store_not_found"
	CodeCodeExpired           = "code_expired"
	CodeCodeAttempts          = "code_attempts"
	CodeGoogleInvalid         = "google_invalid"
	CodeGoogleEmailUnverified = "google_email_unverified"
	CodeGoogleNeedsEmailCode  = "google_needs_email_code"
	CodeStoreNotPublished     = "store_not_published"
	CodeTrackingNotFound      = "tracking_not_found"
	CodeNotOnStore            = "not_on_store"
	CodeStoreQuoteChanged     = "store_quote_changed"
	CodeClaimedByOther        = "claimed_by_other"
	CodeNotLinked             = "not_linked"
	CodeNothingPublished      = "nothing_published"

	// CodeAwaitingCheckoutPayment: the order waits for its client's payment
	// at checkout; only cancelling, "Liberar sem o pagamento" and a new
	// link are accepted (ADR 0046 choice J).
	CodeAwaitingCheckoutPayment = "awaiting_checkout_payment"

	// CodeOnlinePaymentOnly: a payment by hand on a store page order, which
	// is paid only through Asaas (ADR 0048 choice C).
	CodeOnlinePaymentOnly = "online_payment_only"
	// CodeStoreNotTakingOrders: the store page can't take an order now,
	// online payments are off or the store's account is not approved (ADR
	// 0048 answer 4).
	CodeStoreNotTakingOrders = "store_not_taking_orders"
)

// StatusClientClosedRequest is the status logged for a request whose client
// went away before the answer, nginx's 499. Nobody reads it; it keeps such
// requests out of the server-failure counts (ADR 0019).
const StatusClientClosedRequest = 499

// RetryAfterUnavailable is the wait every 503 not_ready asks for: long
// enough for a busy password hasher to free a slot (ADR 0019), short enough
// that a person retrying does not notice.
const RetryAfterUnavailable = 5 * time.Second

// HeaderRetryAfter carries the wait, in whole seconds, on 429 and 503.
const HeaderRetryAfter = "Retry-After"

// Problem is an RFC 9457 problem details body with Encomendo's stable code.
type Problem struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Code     string       `json:"code"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty"`
	Errors   []FieldIssue `json:"errors,omitempty"`
	// References name the rows behind item_in_kit and item_archived.
	References []Reference `json:"references,omitempty"`
	// Guard names the guard that did not hold, with guard_failed only.
	Guard string `json:"guard,omitempty"`
	// AttemptsLeft is, with invalid_code on a client sign-in code, the tries
	// left before code_attempts; a pointer, because 0 is an answer.
	AttemptsLeft *int `json:"attemptsLeft,omitempty"`
	// Email and GoogleLink come with google_needs_email_code only: where the
	// code went, and the opaque token that finishes the linking.
	Email      string `json:"email,omitempty"`
	GoogleLink string `json:"googleLink,omitempty"`
	// Quote comes with store_quote_changed only: the new total, sinal and
	// ready-by date, as the store page's quote answers them (dto.StoreQuote).
	Quote any `json:"quote,omitempty"`
	// ShippingQuote comes with shipping_quote_changed only: the frete options
	// as they are now (dto.ShippingQuote).
	ShippingQuote any `json:"shippingQuote,omitempty"`
	// RetryAt comes with budget_change_limit only: when Meta allows the
	// next budget change (ADR 0043).
	RetryAt *time.Time `json:"retryAt,omitempty"`
	// AudiencePreview comes with audience_changed only: the campaign's new
	// count and cost (dto.AudiencePreview; ADR 0043, phase 5).
	AudiencePreview any `json:"audiencePreview,omitempty"`
	// OpenItems comes with account_in_use only: what keeps the store's Asaas
	// account in use (ADR 0047).
	OpenItems []OpenItem `json:"openItems,omitempty"`

	// retryAfter is the wait a 429 carries in Retry-After, when the error
	// that caused it knows one.
	retryAfter time.Duration
}

// Reference is one row a refusal names: a kit that holds an item, or an
// archived item a kit holds.
type Reference struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FieldIssue is one invalid field in a 400 response.
type FieldIssue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error writes the problem response for err. Known domain errors keep their
// meaning; anything else becomes a 500 whose detail is never sent to the
// client, only logged.
//
// A request whose client has gone (its context is canceled) comes first,
// whatever err matches, and gets StatusClientClosedRequest and no body: the
// Postgres TxManager reports a commit that failed after the client left as
// both the context's error and the commit's, and that is the client
// leaving, not a conflict (ADR 0019). Only an error that is the
// cancellation itself is logged at debug. Any other is logged as usual, so
// a failure on work that outlives the request, such as a logout's revoke,
// still reaches an operator.
//
// Every 401 carries WWW-Authenticate: Bearer, and every 503 not_ready
// carries Retry-After, which the apps show (ADR 0013).
func Error(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	writeError(w, r, log, problemFor(err), err)
}

// StoreError is Error for the store page, tracking, client sign-in and
// client area routes: the same mapping, written as the closed StoreProblem
// of docs/api/openapi.yaml, so no references or guard ever reach a client,
// whatever error comes back (security review of 7.1).
func StoreError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	p := problemFor(err)
	p.References, p.Guard, p.OpenItems = nil, "", nil
	if p.Code == CodeProviderRefused || p.Code == CodeProviderKeyRejected {
		// Asaas's own reasons, and the state of the store's account, are the
		// owner's: the client reads only that the payment could not open.
		p = Problem{Status: http.StatusServiceUnavailable, Code: CodeProviderUnavailable, Title: appcharge.MsgPaymentUnavailable}
	}
	writeError(w, r, log, p, err)
}

// StoreNotFound answers 404 store_not_found: the Host names no store, a
// reserved name, or a suspended store (ADR 0033). The wording is the store
// page's (docs/product/design-document.md, Milestone 7 screens).
func StoreNotFound(w http.ResponseWriter, r *http.Request) {
	Write(w, Problem{
		Status: http.StatusNotFound, Code: CodeStoreNotFound, Title: "Loja não encontrada.", Instance: instanceOf(r),
	})
}

// writeError writes p, the problem of err.
func writeError(w http.ResponseWriter, r *http.Request, log *slog.Logger, p Problem, err error) {
	ctx := r.Context()
	if errors.Is(ctx.Err(), context.Canceled) {
		if errors.Is(err, context.Canceled) {
			log.DebugContext(ctx, "request canceled by the client", "err", err)
		} else {
			logProblem(ctx, log, p, err)
		}
		w.WriteHeader(StatusClientClosedRequest)
		return
	}
	logProblem(ctx, log, p, err)
	switch p.Code {
	case CodeUnauthenticated, CodeInvalidCredentials:
		w.Header().Set("WWW-Authenticate", "Bearer")
	case CodeNotReady, CodeProviderUnavailable:
		setRetryAfter(w, RetryAfterUnavailable)
	case CodeRateLimited:
		// Every 429 carries Retry-After, at least 1 (ADR 0013).
		setRetryAfter(w, p.retryAfter)
	}
	p.Instance = instanceOf(r)
	Write(w, p)
}

// trackingPrefix starts the paths that carry a tracking token.
const trackingPrefix = "/api/v1/store/track/"

// webhookPrefix starts the paths that carry a store's Asaas webhook
// reference (ADR 0039).
const webhookPrefix = "/api/v1/webhooks/asaas/"

// instanceOf is the problem's instance: the request path, except on the
// tracking routes, where the path holds the order's secret token, and on
// the Asaas webhook, where it holds the store's account reference: there
// the instance names the route instead, so no error report that records
// problem bodies ever stores a token or a reference (ADRs 0033 and 0039).
func instanceOf(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, webhookPrefix) {
		return webhookPrefix + "{accountRef}"
	}
	rest, ok := strings.CutPrefix(r.URL.Path, trackingPrefix)
	if !ok {
		return r.URL.Path
	}
	// Only the route's own tail is kept, so the token and anything else in
	// the path never reach an error report.
	for _, tail := range trackingTails {
		if strings.HasSuffix(rest, "/"+tail) {
			return trackingPrefix + "{token}/" + tail
		}
	}
	return trackingPrefix + "{token}"
}

// trackingTails are the operations under a tracking token, longest first:
// the claim and the online payment's (ADR 0039).
var trackingTails = []string{"payment/check", "payment/card", "payment/pix", "payment", "claim"}

// RateLimited answers 429 rate_limited after a limit refused the request.
// Retry-After is wait in whole seconds, rounded up and at least 1, because
// every 429 must carry it and the apps show it (ADR 0013).
func RateLimited(w http.ResponseWriter, r *http.Request, wait time.Duration) {
	setRetryAfter(w, wait)
	Write(w, Problem{
		Status: http.StatusTooManyRequests, Code: CodeRateLimited, Title: "Muitas tentativas.", Instance: instanceOf(r),
	})
}

// Write sends p as application/problem+json.
func Write(w http.ResponseWriter, p Problem) {
	if p.Type == "" {
		p.Type = "about:blank"
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	// The status line is already sent; a failed write means the client left.
	_ = json.NewEncoder(w).Encode(p)
}

// setRetryAfter writes d in whole seconds, rounded up, and never below 1:
// "Retry-After: 0" would invite an immediate retry loop.
func setRetryAfter(w http.ResponseWriter, d time.Duration) {
	secs := d / time.Second
	if d%time.Second > 0 {
		secs++
	}
	w.Header().Set(HeaderRetryAfter, strconv.FormatInt(max(int64(secs), 1), 10))
}

// logProblem logs what an operator must see: every 5xx with its error, and
// a scope mismatch. ErrScopeMismatch stays a 403 because a client can cause
// it (a staff token sent to a store host), but it can also mean a
// middleware runs in the wrong order, so it is logged at warn (ADR 0009).
func logProblem(ctx context.Context, log *slog.Logger, p Problem, err error) {
	switch {
	case p.Status == http.StatusInternalServerError:
		log.ErrorContext(ctx, "request failed", "err", err)
	case p.Status == http.StatusServiceUnavailable:
		log.WarnContext(ctx, "request could not be served now", "err", err)
	case errors.Is(err, authz.ErrScopeMismatch):
		log.WarnContext(ctx, "request scope does not match the caller", "err", err)
	}
}

// problemFor maps err, most specific match first. The order matters where
// one sentinel matches another: ErrInvalidCredentials matches
// ErrUnauthenticated, ErrTenantRequired matches ErrForbidden, and a commit
// that failed after the request's deadline matches both
// context.DeadlineExceeded and the commit's error, where the deadline wins.
// An outage comes before any refusal, because a failure is never a 401
// (ADR 0013). A cancellation the client did not cause is the server's own
// doing: a 500.
func problemFor(err error) Problem {
	if !errors.Is(err, context.Canceled) {
		if p, ok := chargeProblemFor(err); ok {
			return p
		}
		if p, ok := shippingProblemFor(err); ok {
			return p
		}
		if p, ok := adsProblemFor(err); ok {
			return p
		}
		if p, ok := leadsProblemFor(err); ok {
			return p
		}
		if p, ok := campaignsProblemFor(err); ok {
			return p
		}
		if p, ok := billingProblemFor(err); ok {
			return p
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		return Problem{Status: http.StatusInternalServerError, Code: CodeInternal, Title: "Erro interno"}
	case errors.Is(err, apptenancy.ErrEmailUnavailable):
		return Problem{
			Status: http.StatusServiceUnavailable, Code: CodeEmailUnavailable,
			Title: `O convite foi salvo, mas o e-mail não saiu. Use "Reenviar" para tentar de novo.`,
		}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, shared.ErrUnavailable):
		return Problem{
			Status: http.StatusServiceUnavailable, Code: CodeNotReady,
			Title: "O servidor não respondeu. Tente de novo em instantes.",
		}
	}
	// Client sign-in's refusals come before the sentinels they match
	// (ErrConflict, ErrInvalid), each with its own code and fields.
	if p, ok := clientSignInFor(err); ok {
		return p
	}
	return sentinelFor(err)
}

// sentinelFor maps err by the shared and contexts' sentinels it matches,
// in problemFor's order.
func sentinelFor(err error) Problem {
	switch {
	case errors.Is(err, identity.ErrInvalidCredentials):
		return Problem{Status: http.StatusUnauthorized, Code: CodeInvalidCredentials, Title: "E-mail ou senha incorretos."}
	case errors.Is(err, shared.ErrUnauthenticated):
		return Problem{Status: http.StatusUnauthorized, Code: CodeUnauthenticated, Title: "Sessão inválida. Entre de novo."}
	case errors.Is(err, authz.ErrTenantRequired):
		return Problem{Status: http.StatusForbidden, Code: CodeTenantRequired, Title: "Escolha a loja."}
	case errors.Is(err, tenancy.ErrTenantSuspended):
		// The wording the user chose (docs/product/design-document.md).
		return Problem{Status: http.StatusForbidden, Code: CodeTenantSuspended, Title: "Esta loja está suspensa. Fale com o suporte do Encomendo."}
	case errors.Is(err, tenancy.ErrTenantUnpaid):
		// The wording of ADR 0049 section 13: it says nothing of the bill's
		// amount, and the Dono gets it too off the routes that work while
		// unpaid.
		return Problem{Status: http.StatusForbidden, Code: CodeTenantUnpaid, Title: "Esta loja está suspensa por falta de pagamento do Encomendo."}
	case errors.Is(err, billing.ErrFeatureNotInPlan):
		// It matches ErrForbidden; the plan's own code lets the web show the
		// upsell (ADR 0049 section 13).
		return Problem{Status: http.StatusForbidden, Code: "plan_feature_unavailable", Title: "Disponível nos planos Profissional e Avançado."}
	case errors.Is(err, production.ErrNotAssignee):
		// It matches ErrForbidden, but the caller may produce: the refusal is
		// about this job's state (it is someone else's), so it is a 409 that
		// comes before the generic 403 (docs/api/openapi.yaml, ProductionConflict).
		return Problem{Status: http.StatusConflict, Code: CodeNotAssignee, Title: "Só quem é o responsável pode largar este trabalho."}
	case errors.Is(err, shared.ErrForbidden):
		return Problem{Status: http.StatusForbidden, Code: CodeForbidden, Title: "Acesso negado"}
	case errors.Is(err, shared.ErrConflict):
		if p, ok := stockConflictFor(err); ok {
			return p
		}
		return conflictFor(err)
	case errors.Is(err, production.ErrStageInUse):
		// It matches ErrInvalid (and carries the field message), but the
		// contract makes it a 409 about the state of the board.
		return stageInUseFor(err)
	case errors.Is(err, shared.ErrInvalid):
		return invalidFor(err)
	case errors.Is(err, tenancy.ErrWorkflowNotFound):
		return Problem{Status: http.StatusNotFound, Code: CodeWorkflowNotFound, Title: "Esta lista de status não existe."}
	case errors.Is(err, shared.ErrNotFound):
		return notFoundFor(err)
	default:
		if p, ok := orderRefusalFor(err); ok {
			return p
		}
		return Problem{Status: http.StatusInternalServerError, Code: CodeInternal, Title: "Erro interno"}
	}
}

// guardTitles are the pt-BR titles of the phase guards of Advance
// (docs/plans/m4-code-design.md section 5.3).
var guardTitles = map[order.Guard]string{
	order.GuardDepositUnpaid: "O sinal ainda não foi pago. Registre o sinal ou libere o pedido sem ele.",
	order.GuardItemsNotReady: "Nem todos os itens chegaram e foram conferidos.",
	order.GuardBalanceUnpaid: "Falta receber o saldo deste pedido.",
	// ADR 0041: a carrier order ships with a code and is handed over once
	// the tracking says delivered, or by the owner or an admin.
	order.GuardTrackingCodeMissing: "Informe o código de rastreio ou compre a etiqueta antes de enviar o pedido.",
	order.GuardNotDelivered:        "O rastreio ainda não confirmou a entrega. O dono ou um admin pode marcar como entregue.",
}

// orderRefusalFor maps the order domain's refusals that do not match a
// shared sentinel: each is a 409 with a code of its own. The second result
// is false for any other error.
func orderRefusalFor(err error) (Problem, bool) {
	refuse := func(code, title string) (Problem, bool) {
		return Problem{Status: http.StatusConflict, Code: code, Title: title}, true
	}
	var ge *order.GuardError
	var na *order.ShippedNotApplicableError
	var below *apporder.BelowMinimumError
	switch {
	case errors.As(err, &below):
		// A store page cart below the minimum (ADR 0046 answer 6): a 400 with
		// the quote as it is now, under the code ADR 0039 gave the online
		// minimum.
		return Problem{
			Status: http.StatusBadRequest, Code: CodeBelowMinimum, Title: "O pedido mínimo é " + below.Quote.Minimum.PtBR() + ".",
			Quote: dto.NewStoreQuote(below.Quote),
		}, true
	case errors.Is(err, order.ErrAwaitingCheckout):
		return refuse(CodeAwaitingCheckoutPayment, "Este pedido aguarda o pagamento do cliente. Libere sem o pagamento ou cancele.")
	case errors.As(err, &ge):
		p, _ := refuse(CodeGuardFailed, guardTitles[ge.Guard])
		p.Guard = string(ge.Guard)
		return p, true
	case errors.As(err, &na):
		// The status name comes from the order's own workflow (rule 9).
		return refuse(CodeShippedNotApplicable, "Só pedidos com frete por transportadora passam por "+na.Status.Label+".")
	case errors.Is(err, order.ErrNotEditable):
		return refuse(CodeOrderNotEditable, "Este pedido já está em montagem e não pode mais ser alterado.")
	case errors.Is(err, order.ErrOrderClosed):
		return refuse(CodeOrderClosed, "Este pedido já foi entregue ou cancelado.")
	case errors.Is(err, order.ErrItemMovedByPurchasing):
		return refuse(CodeItemMovedByPurchasing, "Este item é movido por Compras. Use Compras ou Receber itens.")
	case errors.Is(err, order.ErrItemMovedByProduction):
		return refuse(CodeItemMovedByProduction, "Este item é movido pela Produção. Use o quadro de Produção.")
	case errors.Is(err, order.ErrInvalidItemMove):
		return refuse(CodeInvalidItemMove, "Este item não pode ir para esta situação.")
	case errors.Is(err, order.ErrNoBackupSupplier):
		return refuse(CodeNoBackupSupplier, "Este item não tem fornecedor reserva ou já foi comprado.")
	}
	return Problem{}, false
}

// errItemUnavailable marks an archived item or kit met while pricing an
// order: the same refusal as item_archived in the catalog, but with the
// code of an order route.
var errItemUnavailable = errors.New("an item or kit of the order is archived")

// ItemUnavailable returns err marked so that an archived item or kit
// (catalog.ErrItemArchived) is answered item_unavailable instead of
// item_archived, which stays the catalog's code. Order handlers apply it to
// every error they answer; any other error comes back unchanged.
func ItemUnavailable(err error) error {
	if !errors.Is(err, catalog.ErrItemArchived) {
		return err
	}
	return fmt.Errorf("%w: %w", errItemUnavailable, err)
}

// conflictFor maps an error matching shared.ErrConflict. Titles use the
// wording of docs/product/design-document.md, which the apps fall back to.
func conflictFor(err error) Problem {
	p := Problem{Status: http.StatusConflict, Code: CodeConflict, Title: "Conflito"}
	switch {
	case errors.Is(err, shared.ErrVersionConflict):
		p.Code, p.Title = CodeVersionConflict, "Alguém salvou antes de você. Recarregue e faça a mudança de novo."
	case errors.Is(err, catalog.ErrNameTaken):
		p.Code, p.Title = CodeNameTaken, "Já existe um registro com este nome. Escolha outro."
	case errors.Is(err, catalog.ErrCategoryInUse):
		p.Code, p.Title = CodeCategoryInUse, "Há itens nesta categoria. Mude os itens de categoria antes de apagá-la."
	case errors.Is(err, catalog.ErrPhotoLimit):
		// 8 photos: the most an item or kit holds (ADR 0025).
		p.Code, p.Title = CodePhotoLimit, "Este registro já tem 8 fotos. Remova uma para enviar outra."
	case errors.Is(err, catalog.ErrItemInKit):
		p.Code, p.Title = CodeItemInKit, "Este item está em kits. Tire o item dos kits antes de arquivá-lo."
		p.References = referencesOf(err)
	case errors.Is(err, errItemUnavailable):
		p.Code, p.Title = CodeItemUnavailable, "Um item ou kit do pedido está arquivado. Troque ou restaure o item."
		p.References = referencesOf(err)
	case errors.Is(err, catalog.ErrItemArchived):
		p.Code, p.Title = CodeItemArchived, "Há itens arquivados no kit. Troque ou restaure os itens."
		p.References = referencesOf(err)
	case errors.Is(err, order.ErrInvalidTransition):
		p.Code, p.Title = CodeInvalidTransition, "Este pedido não pode ir para este status."
	case errors.Is(err, order.ErrOnlineOnly):
		// The wording of the design document, "Asaas como única forma de
		// pagamento" (ADR 0048).
		p.Code, p.Title = CodeOnlinePaymentOnly, "Pedidos da página da loja são pagos só pelo Asaas. Use Cobrar pelo Asaas."
	case errors.Is(err, apporder.ErrStoreNotTakingOrders):
		p.Code, p.Title = CodeStoreNotTakingOrders, "Esta loja ainda não recebe pedidos pelo site."
	case errors.Is(err, apppurchasing.ErrItemNotToBuy):
		p.Code, p.Title = CodeItemNotToBuy, "Algum item não está mais em A comprar para este fornecedor. Recarregue a lista."
	case errors.Is(err, purchasing.ErrSupplierOrderReceived):
		p.Code, p.Title = CodeSupplierOrderReceived, "Este pedido de compra já teve itens recebidos e não pode ser desfeito."
	case errors.Is(err, purchasing.ErrLineClosed), errors.Is(err, purchasing.ErrUndone), errors.Is(err, purchasing.ErrNothingOpen):
		p.Code, p.Title = CodeLineClosed, "Este item já foi recebido, cancelado ou não precisa mais de aviso."
	case errors.Is(err, appshared.ErrIdempotencyKeyReused):
		// 422, not 409: the request is understood but this key belongs to
		// another one (ADR 0030). It comes before any generic conflict.
		p.Status, p.Code, p.Title = http.StatusUnprocessableEntity, CodeIdempotencyKeyReused, "Esta chave já foi usada em outro pedido."
	case errors.Is(err, appshared.ErrIdempotencyKeyInFlight):
		p.Title = "Esta ação ainda está sendo feita. Tente de novo em instantes."
	default:
		accountConflictFor(err, &p)
	}
	return p
}

// accountConflictFor fills p for the conflicts of customers, accounts and
// stores, and then those of the store page; it leaves p as it is for any
// other error.
func accountConflictFor(err error, p *Problem) {
	switch {
	case errors.Is(err, appcustomer.ErrPhoneTaken):
		p.Code, p.Title = CodePhoneTaken, "Já existe um cliente com este WhatsApp."
	case errors.Is(err, identity.ErrEmailTaken):
		p.Code, p.Title = CodeEmailTaken, "Já existe uma conta com este e-mail."
	case errors.Is(err, tenancy.ErrSlugTaken):
		p.Code, p.Title = CodeSlugTaken, "Este link já está em uso. Escolha outro."
	case errors.Is(err, tenancy.ErrOwnsUnpaidStore):
		// The wording of the design document ("Planos e assinatura").
		p.Code, p.Title = CodeOwnsUnpaidStore, titleOwnsUnpaidStore
	case errors.Is(err, tenancy.ErrAlreadyMember):
		p.Code, p.Title = CodeAlreadyMember, "Esta pessoa já faz parte da equipe."
	default:
		portalConflictFor(err, p)
	}
}

// portalConflictFor fills p for the conflicts of the store page and its
// portal (ADR 0033), and leaves it as it is for any other error.
func portalConflictFor(err error, p *Problem) {
	var changed *apporder.QuoteChangedError
	switch {
	case errors.As(err, &changed):
		p.Code, p.Title = CodeStoreQuoteChanged, "O valor ou a data mudou. Confira o novo pedido."
		p.Quote = dto.NewStoreQuote(changed.Quote)
	case errors.Is(err, order.ErrClaimedByOther):
		p.Code, p.Title = CodeClaimedByOther, "Este pedido já está na conta de outra pessoa. Fale com a loja."
	case errors.Is(err, order.ErrNotLinked):
		p.Code, p.Title = CodeNotLinked, "Este pedido não está na conta de nenhum cliente."
	case errors.Is(err, portal.ErrNothingPublished):
		p.Code, p.Title = CodeNothingPublished, "Marque ao menos um item ou kit No portal antes de publicar."
	}
}

// notFoundFor maps an error matching shared.ErrNotFound: the store page's
// own refusals have a code each, every other one is not_found.
func notFoundFor(err error) Problem {
	p := Problem{Status: http.StatusNotFound, Code: CodeNotFound, Title: "Não encontrado"}
	var line *appcatalog.NotOnStoreError
	switch {
	case errors.Is(err, storefront.ErrNotPublished):
		p.Code, p.Title = CodeStoreNotPublished, "Loja em preparação."
	case errors.Is(err, apporder.ErrTrackingNotFound):
		p.Code, p.Title = CodeTrackingNotFound, "Não encontramos este pedido. Confira o link."
	case errors.As(err, &line):
		p.Code, p.Title = CodeNotOnStore, "Este item ou kit não está mais disponível na loja."
		p.Errors = []FieldIssue{{Field: line.Field(), Message: "Não está mais disponível."}}
	case errors.Is(err, appcatalog.ErrNotOnStore):
		p.Code, p.Title = CodeNotOnStore, "Este item ou kit não está mais disponível na loja."
	}
	return p
}

// stockReferencesOf lists the stock items a refused Contagem names. The error
// carries their ids only, so the name is empty, which the contract allows.
func stockReferencesOf(err error) []Reference {
	var moved *appinventory.StockMoved
	if !errors.As(err, &moved) {
		return nil
	}
	out := make([]Reference, 0, len(moved.IDs))
	for _, id := range moved.IDs {
		out = append(out, Reference{ID: id.String()})
	}
	return out
}

// stageInUseFor answers a stage list that drops a stage holding jobs.
func stageInUseFor(err error) Problem {
	p := Problem{Status: http.StatusConflict, Code: CodeStageInUse, Title: "Há trabalhos nesta etapa. Mova-os antes de remover a etapa."}
	var inUse *production.StageInUseError
	if errors.As(err, &inUse) {
		p.References = []Reference{{ID: inUse.Stage.String(), Name: inUse.Name}}
	}
	var ve *shared.ValidationError
	if errors.As(err, &ve) {
		for _, f := range ve.Fields {
			p.Errors = append(p.Errors, FieldIssue{Field: f.Field, Message: f.Message})
		}
	}
	return p
}

// stockConflictFor maps the conflicts of Estoque and Produção (ADR 0032),
// each of which also matches shared.ErrConflict. The second result is false
// for any other error.
func stockConflictFor(err error) (Problem, bool) {
	p := Problem{Status: http.StatusConflict}
	switch {
	case errors.Is(err, appinventory.ErrStockDisabled):
		p.Code, p.Title = CodeStockDisabled, "O Estoque está desligado nesta loja. Ligue em Configurações."
	case errors.Is(err, appproduction.ErrProductionDisabled):
		p.Code, p.Title = CodeProductionDisabled, "A Produção própria está desligada nesta loja. Ligue em Configurações."
	case errors.Is(err, apppurchasing.ErrRestockPending):
		p.Code, p.Title = CodeRestockPending, "Este item já tem uma reposição em A comprar."
	case errors.Is(err, apppurchasing.ErrNoMainSupplier):
		p.Code, p.Title = CodeNoMainSupplier, "Este item não tem fornecedor principal. Escolha um fornecedor no catálogo."
	case errors.Is(err, apppurchasing.ErrCannotKeepInStock):
		p.Code, p.Title = CodeCannotKeepInStock, "Este item não pode ser guardado no estoque."
	case errors.Is(err, inventory.ErrNotEnoughStock):
		p.Code, p.Title = CodeNotEnoughStock, "Não há essa quantidade em estoque."
	case errors.Is(err, appinventory.ErrStockMoved):
		p.Code, p.Title = CodeStockMoved, "O estoque mudou desde que você contou. Recarregue e confira de novo."
		p.References = stockReferencesOf(err)
	case errors.Is(err, production.ErrLastStage):
		p.Code, p.Title = CodeLastStage, "Este trabalho já está na última etapa. Conclua o trabalho."
	case errors.Is(err, production.ErrNotLastStage):
		p.Code, p.Title = CodeNotLastStage, "Só a última etapa pode ser concluída."
	case errors.Is(err, production.ErrAlreadyAssigned):
		p.Code, p.Title = CodeAlreadyAssigned, "Outra pessoa já pegou este trabalho."
	case errors.Is(err, production.ErrInvalidMove):
		p.Code, p.Title = CodeInvalidItemMove, "Este item não pode ir para esta situação."
	default:
		return Problem{}, false
	}
	return p, true
}

// referencesOf lists the rows an appcatalog.RefusalError names, nil for an
// error that names none.
func referencesOf(err error) []Reference {
	var re *appcatalog.RefusalError
	if !errors.As(err, &re) {
		return nil
	}
	out := make([]Reference, 0, len(re.References))
	for _, ref := range re.References {
		out = append(out, Reference{ID: ref.ID.String(), Name: ref.Name})
	}
	return out
}

// invalidFor maps an error matching shared.ErrInvalid. The photo refusals
// come first: they match ErrInvalid but have codes of their own. Any other
// error lists the fields of a *shared.ValidationError.
func invalidFor(err error) Problem {
	switch {
	case errors.Is(err, catalog.ErrPhotoInvalid):
		return Problem{
			Status: http.StatusBadRequest, Code: CodePhotoInvalid,
			// 10 MB and the three types: what ConfirmPhoto accepts (ADR 0024).
			Title: "A foto precisa ser JPEG, PNG ou WebP, com até 10 MB.",
		}
	case errors.Is(err, catalog.ErrPhotoNotUploaded), errors.Is(err, purchasing.ErrPhotoKey), errors.Is(err, portal.ErrInvalidPhotoKey):
		// A receipt's key that is not this store's is told apart from a
		// missing upload by no one (docs/api/openapi.yaml, PhotoRefused).
		return Problem{
			Status: http.StatusBadRequest, Code: CodePhotoNotUploaded,
			Title: "A foto não foi enviada. Tente de novo.",
		}
	}
	if p, ok := orderInvalidFor(err); ok {
		return p
	}
	if errors.Is(err, identity.ErrInvalidCode) {
		return Problem{
			Status: http.StatusBadRequest, Code: CodeInvalidCode,
			Title: "Código errado ou vencido. Confira o e-mail ou peça um novo código.",
		}
	}
	p := Problem{Status: http.StatusBadRequest, Code: CodeInvalid, Title: "Dados inválidos"}
	var ve *shared.ValidationError
	if errors.As(err, &ve) {
		for _, f := range ve.Fields {
			p.Errors = append(p.Errors, FieldIssue{Field: f.Field, Message: f.Message})
		}
	}
	return p
}

// orderInvalidFor maps the 400 refusals of orders that have a code of their
// own. The second result is false for any other error.
func orderInvalidFor(err error) (Problem, bool) {
	refuse := func(code, title string) (Problem, bool) {
		return Problem{Status: http.StatusBadRequest, Code: code, Title: title}, true
	}
	switch {
	case errors.Is(err, order.ErrApprovalRequired):
		return refuse(CodeApprovalRequired, "Confirme que o cliente aprovou a mudança.")
	case errors.Is(err, order.ErrPaymentExceedsDue):
		return refuse(CodePaymentExceedsDue, "O valor passa do que falta pagar.")
	case errors.Is(err, apporder.ErrIdempotencyKeyRequired), errors.Is(err, apppurchasing.ErrIdempotencyKeyRequired),
		errors.Is(err, appinventory.ErrIdempotencyKeyRequired):
		return refuse(CodeIdempotencyKeyMissing, "Falta o cabeçalho Idempotency-Key.")
	}
	return Problem{}, false
}
