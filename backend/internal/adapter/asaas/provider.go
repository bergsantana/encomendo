package asaas

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// CreateAccount opens a subaccount with the parent key, registering the
// webhook and the site in the same call (ADR 0039 section 1). Asaas shows
// the account's key once, at accessToken.apiKey or, in older answers, at the
// root. An answer without a key is an error that still returns the ids, so a
// caller can log which account to fix by hand.
func (cl *Client) CreateAccount(ctx context.Context, in charge.AccountInput) (charge.CreatedAccount, error) {
	req := accountRequest{
		Name: in.Name, Email: in.Email, CPFCNPJ: in.CPFCNPJ.Reveal(), CompanyType: in.CompanyType,
		Phone: in.Phone, MobilePhone: in.MobilePhone, IncomeValue: FormatCents(in.IncomeCents),
		Address: in.Street, AddressNum: in.Number, Complement: in.Complement, Province: in.District,
		PostalCode: in.PostalCode, Site: in.Site,
		Webhooks: []webhookRequest{{
			Name: webhookName, URL: in.WebhookURL, Email: in.WebhookEmail, Enabled: true, Interrupted: false,
			APIVersion: webhookAPIVer, AuthToken: in.WebhookToken.Reveal(), SendType: webhookSendType, Events: HandledEvents(),
		}},
	}
	if !in.BirthDate.IsZero() {
		req.BirthDate = in.BirthDate.Format(dateLayout)
	}
	var out accountResponse
	if err := cl.do(ctx, call{method: http.MethodPost, path: "/accounts", key: cl.parentKey, body: req, out: &out}); err != nil {
		var refused *charge.RefusedError
		if errors.As(err, &refused) && documentTaken(refused) {
			refused.DocumentTaken = true
		}
		return charge.CreatedAccount{}, err
	}
	created := charge.CreatedAccount{ProviderAccountID: out.ID, WalletID: out.WalletID}
	key := out.APIKey
	if out.AccessToken != nil && out.AccessToken.APIKey != "" {
		key = out.AccessToken.APIKey
	}
	if key == "" || out.ID == "" || out.WalletID == "" {
		return created, errors.New("asaas: the account answer lacks its id, wallet or key")
	}
	created.APIKey = charge.NewSecret(key)
	return created, nil
}

// AccountStatus reads GET /myAccount/status with the store's key.
func (cl *Client) AccountStatus(ctx context.Context, key charge.Secret) (charge.AccountStatus, error) {
	var raw struct {
		General         string `json:"general"`
		CommercialInfo  string `json:"commercialInfo"`
		BankAccountInfo string `json:"bankAccountInfo"`
		Documentation   string `json:"documentation"`
	}
	if err := cl.do(ctx, call{method: http.MethodGet, path: "/myAccount/status", key: key, out: &raw}); err != nil {
		return charge.AccountStatus{}, err
	}
	return charge.AccountStatus{
		State:   accountStateFor(raw.General, raw.CommercialInfo, raw.BankAccountInfo, raw.Documentation),
		General: raw.General, Commercial: raw.CommercialInfo, BankAccount: raw.BankAccountInfo, Documentation: raw.Documentation,
	}, nil
}

// AccountFees reads the account's own card rates (check 6). A 403, a 404 or
// an answer with no card section is charge.ErrUnsupported.
func (cl *Client) AccountFees(ctx context.Context, key charge.Secret) (charge.Fees, error) {
	var out struct {
		Payment struct {
			CreditCard *struct {
				Operation       money   `json:"operationValue"`
				One             percent `json:"oneInstallmentPercentage"`
				UpToSix         percent `json:"upToSixInstallmentsPercentage"`
				UpToTwelve      percent `json:"upToTwelveInstallmentsPercentage"`
				DiscountOne     percent `json:"discountOneInstallmentPercentage"`
				DiscountSix     percent `json:"discountUpToSixInstallmentsPercentage"`
				DiscountTwelve  percent `json:"discountUpToTwelveInstallmentsPercentage"`
				DiscountExpires string  `json:"discountExpiration"`
			} `json:"creditCard"`
		} `json:"payment"`
		Anticipation struct {
			CreditCard *struct {
				Detached    percent `json:"detachedMonthlyFeeValue"`
				Installment percent `json:"installmentMonthlyFeeValue"`
			} `json:"creditCard"`
		} `json:"anticipation"`
	}
	err := cl.do(ctx, call{method: http.MethodGet, path: "/myAccount/fees", key: key, out: &out})
	if errors.Is(err, charge.ErrNotFound) || errors.Is(err, charge.ErrProviderUnauthorized) {
		// A key that cannot read fees is not a key that is wrong: other
		// calls tell that apart, so here it only means "not available".
		return charge.Fees{}, fmt.Errorf("account fees: %w", charge.ErrUnsupported)
	}
	if err != nil {
		return charge.Fees{}, err
	}
	cc := out.Payment.CreditCard
	if cc == nil || (cc.One.bp == 0 && cc.UpToSix.bp == 0 && cc.UpToTwelve.bp == 0) {
		return charge.Fees{}, fmt.Errorf("account fees: no card rates in the answer: %w", charge.ErrUnsupported)
	}
	fees := charge.Fees{CardFixedCents: cc.Operation.cents, CardOneBP: cc.One.bp, CardUpToSixBP: cc.UpToSix.bp, CardUpToTwelveBP: cc.UpToTwelve.bp}
	if a := out.Anticipation.CreditCard; a != nil {
		fees.AnticipationOneBP, fees.AnticipationInstallmentBP = a.Detached.bp, a.Installment.bp
	}
	if until, perr := parseTime(cc.DiscountExpires); perr == nil && !until.IsZero() && cl.now().Before(until) && cc.DiscountOne.bp > 0 {
		fees.CardOneBP, fees.CardUpToSixBP, fees.CardUpToTwelveBP = cc.DiscountOne.bp, cc.DiscountSix.bp, cc.DiscountTwelve.bp
	}
	return fees, nil
}

type anticipationBody struct {
	Enabled bool `json:"creditCardAutomaticEnabled"`
}

// Anticipation reads whether automatic anticipation is on (check 7).
func (cl *Client) Anticipation(ctx context.Context, key charge.Secret) (bool, error) {
	var out anticipationBody
	err := cl.do(ctx, call{method: http.MethodGet, path: "/anticipations/configurations", key: key, out: &out})
	return out.Enabled, unsupportedOnAbsence("anticipation", err)
}

// SetAnticipation turns automatic anticipation on or off (check 7).
func (cl *Client) SetAnticipation(ctx context.Context, key charge.Secret, enabled bool) (bool, error) {
	var out anticipationBody
	err := cl.do(ctx, call{method: http.MethodPut, path: "/anticipations/configurations", key: key, body: anticipationBody{Enabled: enabled}, out: &out})
	return out.Enabled, unsupportedOnAbsence("set anticipation", err)
}

// unsupportedOnAbsence turns a 403 or 404 on an optional endpoint into
// charge.ErrUnsupported.
func unsupportedOnAbsence(what string, err error) error {
	if errors.Is(err, charge.ErrNotFound) || errors.Is(err, charge.ErrProviderUnauthorized) {
		return fmt.Errorf("%s: %w", what, charge.ErrUnsupported)
	}
	return err
}

// CreateCustomer registers the payer (check 1) and returns Asaas's id. The
// document is sent and never kept.
func (cl *Client) CreateCustomer(ctx context.Context, key charge.Secret, in charge.CustomerInput) (string, error) {
	if customerDocumentRequired && in.CPFCNPJ.IsZero() {
		return "", &charge.RefusedError{Reasons: []string{"informe o CPF ou CNPJ de quem paga"}, Codes: []string{"missing_document"}}
	}
	var out struct {
		ID string `json:"id"`
	}
	req := customerRequest{Name: in.Name, CPFCNPJ: in.CPFCNPJ.Reveal(), Email: in.Email}
	if err := cl.do(ctx, call{method: http.MethodPost, path: "/customers", key: key, body: req, out: &out}); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("asaas create customer: %w: the answer has no id", charge.ErrProviderUnavailable)
	}
	return out.ID, nil
}

// CreatePayment creates a Pix payment, a card payment in full, or a card in
// 2 to 12 installments (one Asaas installment, whose first payment is
// returned), each with the fee as a split. If Asaas refuses the successUrl,
// it is created again without it (check 4).
func (cl *Client) CreatePayment(ctx context.Context, key charge.Secret, in charge.PaymentInput) (charge.ProviderPayment, error) {
	req, err := cl.paymentRequest(in)
	if err != nil {
		return charge.ProviderPayment{}, err
	}
	p, err := cl.createPayment(ctx, key, req)
	var refused *charge.RefusedError
	if err != nil && req.Callback != nil && errors.As(err, &refused) && refusesCallback(refused) {
		req.Callback = nil
		p, err = cl.createPayment(ctx, key, req)
		p.ReturnDropped = err == nil
	}
	return p, err
}

func (cl *Client) createPayment(ctx context.Context, key charge.Secret, req paymentRequest) (charge.ProviderPayment, error) {
	var out paymentDTO
	if err := cl.do(ctx, call{method: http.MethodPost, path: "/payments", key: key, body: req, out: &out}); err != nil {
		return charge.ProviderPayment{}, err
	}
	return cl.payment(out)
}

func (cl *Client) paymentRequest(in charge.PaymentInput) (paymentRequest, error) {
	n := in.Installments
	if n < 1 {
		n = 1
	}
	req := paymentRequest{
		Customer: in.CustomerID, DueDate: dueDateFor(cl.now(), in.DueDate).Format(dateLayout),
		Description: in.Description, ExternalReference: in.ExternalReference,
	}
	switch in.Method {
	case charge.MethodPix:
		if n != 1 {
			return req, errors.New("asaas: a Pix payment has one installment")
		}
		req.BillingType = "PIX"
	case charge.MethodCard:
		req.BillingType = "CREDIT_CARD"
	default:
		return req, fmt.Errorf("asaas: unknown payment method %q", in.Method)
	}
	if n > 1 {
		req.InstallmentCount = n
		req.TotalValue = FormatCents(in.AmountCents)
	} else {
		req.Value = FormatCents(in.AmountCents)
	}
	if in.SuccessURL != "" {
		req.Callback = &callbackRequest{SuccessURL: in.SuccessURL, AutoRedirect: true}
	}
	split := splitRequest{WalletID: in.Split.WalletID, Description: in.Split.Description}
	switch splitFieldFor(n) {
	case splitTotalFixedValue:
		split.TotalFixedValue = FormatCents(in.Split.FeeCents)
	default:
		split.FixedValue = FormatCents(in.Split.FeeCents)
	}
	req.Split = []splitRequest{split}
	return req, nil
}

func (cl *Client) payment(d paymentDTO) (charge.ProviderPayment, error) {
	p, err := d.toPayment()
	if err != nil {
		return charge.ProviderPayment{}, fmt.Errorf("asaas: payment answer: %w: %w", charge.ErrProviderUnavailable, err)
	}
	if p.ID == "" {
		return charge.ProviderPayment{}, fmt.Errorf("asaas: payment answer: %w: no id", charge.ErrProviderUnavailable)
	}
	return p, nil
}

// PixCode reads the QR code and "copia e cola" text of a payment.
func (cl *Client) PixCode(ctx context.Context, key charge.Secret, paymentID string) (charge.PixCode, error) {
	var out struct {
		EncodedImage   string `json:"encodedImage"`
		Payload        string `json:"payload"`
		ExpirationDate string `json:"expirationDate"`
	}
	if err := cl.do(ctx, call{method: http.MethodGet, path: "/payments/" + url.PathEscape(paymentID) + "/pixQrCode", key: key, out: &out}); err != nil {
		return charge.PixCode{}, err
	}
	expires, err := parseTime(out.ExpirationDate)
	if err != nil || out.Payload == "" {
		return charge.PixCode{}, fmt.Errorf("asaas pix code: %w: unusable answer", charge.ErrProviderUnavailable)
	}
	return charge.PixCode{Payload: out.Payload, ImagePNGBase64: cleanImage(out.EncodedImage), ExpiresAt: expires}, nil
}

// GetPayment reads one payment.
func (cl *Client) GetPayment(ctx context.Context, key charge.Secret, paymentID string) (charge.ProviderPayment, error) {
	var out paymentDTO
	if err := cl.do(ctx, call{method: http.MethodGet, path: "/payments/" + url.PathEscape(paymentID), key: key, out: &out}); err != nil {
		return charge.ProviderPayment{}, err
	}
	return cl.payment(out)
}

// ListInstallmentPayments reads every payment of an installment, in
// installment order, page by page (check 5).
func (cl *Client) ListInstallmentPayments(ctx context.Context, key charge.Secret, installmentID string) ([]charge.ProviderPayment, error) {
	var all []charge.ProviderPayment
	for offset := 0; ; offset += installmentPageSize {
		var page listDTO
		q := url.Values{"offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(installmentPageSize)}}
		path := "/installments/" + url.PathEscape(installmentID) + "/payments"
		if err := cl.do(ctx, call{method: http.MethodGet, path: path, query: q, key: key, out: &page}); err != nil {
			return nil, err
		}
		for _, d := range page.Data {
			p, err := cl.payment(d)
			if err != nil {
				return nil, err
			}
			all = append(all, p)
		}
		if !page.HasMore || len(page.Data) == 0 {
			break
		}
	}
	sortByInstallment(all)
	return all, nil
}

func sortByInstallment(ps []charge.ProviderPayment) {
	slices.SortStableFunc(ps, func(a, b charge.ProviderPayment) int { return a.InstallmentNumber - b.InstallmentNumber })
}

// CancelPayment deletes a payment nobody paid.
func (cl *Client) CancelPayment(ctx context.Context, key charge.Secret, paymentID string) error {
	return cl.deleted(ctx, key, "/payments/"+url.PathEscape(paymentID))
}

// CancelInstallment deletes the unpaid payments of an installment.
func (cl *Client) CancelInstallment(ctx context.Context, key charge.Secret, installmentID string) error {
	return cl.deleted(ctx, key, "/installments/"+url.PathEscape(installmentID)+"/payments")
}

func (cl *Client) deleted(ctx context.Context, key charge.Secret, path string) error {
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if err := cl.do(ctx, call{method: http.MethodDelete, path: path, key: key, out: &out}); err != nil {
		return err
	}
	if !out.Deleted {
		return &charge.RefusedError{Reasons: []string{"o Asaas não removeu a cobrança"}}
	}
	return nil
}

// RefundPayment refunds a payment in full (AmountCents zero) or in part,
// giving back the splits named in in.SplitRefunds, and returns the payment
// with its refunds.
func (cl *Client) RefundPayment(ctx context.Context, key charge.Secret, paymentID string, in charge.RefundInput) (charge.ProviderPayment, error) {
	req := refundRequest{Description: in.Description}
	if in.AmountCents > 0 {
		req.Value = FormatCents(in.AmountCents)
	}
	for _, s := range in.SplitRefunds {
		req.SplitRefunds = append(req.SplitRefunds, splitRefundEntity{ID: s.SplitID, Value: FormatCents(s.AmountCents)})
	}
	var out paymentDTO
	if err := cl.do(ctx, call{method: http.MethodPost, path: "/payments/" + url.PathEscape(paymentID) + "/refund", key: key, body: req, out: &out}); err != nil {
		return charge.ProviderPayment{}, err
	}
	return cl.payment(out)
}

// RefundInstallment refunds a card installment, in full when AmountCents is
// zero. SplitRefunds are not sent: Asaas's installment refund takes only a
// value (check 3).
func (cl *Client) RefundInstallment(ctx context.Context, key charge.Secret, installmentID string, in charge.RefundInput) error {
	req := refundRequest{}
	if in.AmountCents > 0 {
		req.Value = FormatCents(in.AmountCents)
	}
	return cl.do(ctx, call{method: http.MethodPost, path: "/installments/" + url.PathEscape(installmentID) + "/refund", key: key, body: req})
}

// cleanImage drops what is not base64: a data: prefix, or the stray "=" the
// documentation's sample starts with.
func cleanImage(s string) string {
	if _, after, found := strings.Cut(s, "base64,"); found {
		s = after
	}
	return strings.TrimLeft(s, "=")
}
