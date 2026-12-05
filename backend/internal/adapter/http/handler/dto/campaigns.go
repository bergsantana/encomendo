package dto

import (
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// featureCoexistence is Embedded Signup's featureType for Meta's
// coexistence (WhatsAppSignup.featureType).
const featureCoexistence = "whatsapp_business_app_onboarding"

// WhatsAppSignup is the WhatsAppSignup schema: what FB.login needs. Nothing
// secret.
type WhatsAppSignup struct {
	AppID              string `json:"appId"`
	ConfigID           string `json:"configId"`
	APIVersion         string `json:"apiVersion"`
	State              string `json:"state"`
	FeatureType        string `json:"featureType,omitempty"`
	SessionInfoVersion string `json:"sessionInfoVersion"`
}

// NewWhatsAppSignup maps the signup's start; featureType only while
// coexistence is offered.
func NewWhatsAppSignup(v appcampaigns.SignupStart) WhatsAppSignup {
	out := WhatsAppSignup{
		AppID: v.AppID, ConfigID: v.ConfigID, APIVersion: v.APIVersion, State: v.State,
		SessionInfoVersion: v.SessionInfoVersion,
	}
	if out.SessionInfoVersion == "" {
		out.SessionInfoVersion = "3"
	}
	if v.Coexistence {
		out.FeatureType = featureCoexistence
	}
	return out
}

// metaDigits is the shape of the WhatsApp account and number ids the popup
// posts.
var metaDigits = regexp.MustCompile(`^[0-9]{1,30}$`)

// CompleteWhatsAppSignupRequest is the CompleteWhatsAppSignupRequest
// schema: what Meta's popup answered.
type CompleteWhatsAppSignupRequest struct {
	State         string `json:"state"`
	Code          string `json:"code"`
	WABAID        string `json:"wabaId"`
	PhoneNumberID string `json:"phoneNumberId"`
}

// Input returns the use case's input. The shapes are checked here; that
// Meta granted the ids is the use case's to check.
func (r CompleteWhatsAppSignupRequest) Input() (appcampaigns.SignupInput, error) {
	var issues []shared.FieldError
	if n := len(r.State); n < 1 || n > 128 {
		issues = append(issues, shared.FieldError{Field: "state", Message: "O tempo para conectar acabou. Tente de novo."})
	}
	if n := len(r.Code); n < 1 || n > 2048 {
		issues = append(issues, shared.FieldError{Field: "code", Message: "A Meta não respondeu a conexão. Tente de novo."})
	}
	if !metaDigits.MatchString(r.WABAID) {
		issues = append(issues, shared.FieldError{Field: "wabaId", Message: "A Meta não respondeu a conta do WhatsApp."})
	}
	if !metaDigits.MatchString(r.PhoneNumberID) {
		issues = append(issues, shared.FieldError{Field: "phoneNumberId", Message: "A Meta não respondeu o número."})
	}
	if len(issues) > 0 {
		return appcampaigns.SignupInput{}, shared.NewValidationError(issues...)
	}
	return appcampaigns.SignupInput{State: r.State, Code: r.Code, WABAID: r.WABAID, PhoneNumberID: r.PhoneNumberID}, nil
}

// NullableInt is an integer the contract writes null for 0: Meta's
// messaging limit, where none is no limit.
type NullableInt int

// MarshalJSON writes null for 0.
func (n NullableInt) MarshalJSON() ([]byte, error) {
	if n == 0 {
		return []byte("null"), nil
	}
	return []byte(strconv.Itoa(int(n))), nil
}

// WhatsAppAccount is the WhatsAppAccount schema. It never carries a token,
// a key id or Meta's ids of the account and number.
type WhatsAppAccount struct {
	State          string       `json:"state"`
	Phone          string       `json:"phone,omitempty"`
	DisplayName    string       `json:"displayName,omitempty"`
	NameStatus     string       `json:"nameStatus,omitempty"`
	Quality        string       `json:"quality,omitempty"`
	MessagingLimit *NullableInt `json:"messagingLimit,omitempty"`
	BillingReady   *bool        `json:"billingReady,omitempty"`
	Coexistence    *bool        `json:"coexistence,omitempty"`
	CostPerMessage shared.Money `json:"costPerMessage"`
	ConnectedAt    *time.Time   `json:"connectedAt,omitempty"`
	CheckedAt      *time.Time   `json:"checkedAt,omitempty"`
}

// NewWhatsAppAccount maps the account; with none only the state and the
// price per message.
func NewWhatsAppAccount(v appcampaigns.AccountView) WhatsAppAccount {
	out := WhatsAppAccount{State: string(v.State), CostPerMessage: v.CostPerMessage}
	if v.State == appcampaigns.AccountNone || v.State == "" {
		out.State = string(appcampaigns.AccountNone)
		return out
	}
	limit, coexistence := NullableInt(v.Info.MessagingLimit), v.Coexistence
	out.Phone, out.DisplayName = v.Info.Phone, v.Info.DisplayName
	out.NameStatus, out.Quality = string(v.Info.NameStatus), string(v.Info.Quality)
	out.MessagingLimit, out.Coexistence = &limit, &coexistence
	if v.Info.BillingReady != nil {
		ready := *v.Info.BillingReady
		out.BillingReady = &ready
	}
	out.ConnectedAt, out.CheckedAt = timeOrNil(v.ConnectedAt), timeOrNil(v.CheckedAt)
	return out
}

// NewsConsentRequest is the NewsConsentRequest schema.
type NewsConsentRequest struct {
	Subscribed *bool `json:"subscribed"`
}

// Value returns the request's choice, or a ValidationError when it is
// missing.
func (r NewsConsentRequest) Value() (bool, error) {
	if r.Subscribed == nil {
		return false, shared.NewValidationError(shared.FieldError{Field: "subscribed", Message: "Diga se a pessoa quer receber."})
	}
	return *r.Subscribed, nil
}

// NewsOrderRef is the OrderRef schema of an aceite's order.
type NewsOrderRef struct {
	OrderID     shared.OrderID `json:"orderId"`
	OrderNumber string         `json:"orderNumber"`
}

// NewsConsent is the NewsConsent schema: one aceite of the history.
type NewsConsent struct {
	Source      string        `json:"source"`
	GivenAt     time.Time     `json:"givenAt"`
	GivenBy     *Actor        `json:"givenBy,omitempty"`
	Order       *NewsOrderRef `json:"order,omitempty"`
	LeadID      *shared.ID    `json:"leadId,omitempty"`
	ClosedAt    *time.Time    `json:"closedAt,omitempty"`
	CloseSource string        `json:"closeSource,omitempty"`
	ClosedBy    *Actor        `json:"closedBy,omitempty"`
}

// NewsConsentState is the NewsConsentState schema; the history is never
// null.
type NewsConsentState struct {
	Subscribed bool          `json:"subscribed"`
	History    []NewsConsent `json:"history"`
}

// NewNewsConsentState maps the aceite of a number.
func NewNewsConsentState(v appcampaigns.NewsView) NewsConsentState {
	out := NewsConsentState{Subscribed: v.Subscribed, History: make([]NewsConsent, 0, len(v.History))}
	for _, c := range v.History {
		out.History = append(out.History, newNewsConsent(c))
	}
	return out
}

func newNewsConsent(c appcampaigns.ConsentView) NewsConsent {
	out := NewsConsent{
		Source: string(c.Source), GivenAt: c.GivenAt.UTC(), GivenBy: actorOrNil(c.GivenBy),
		ClosedAt: timeOrNil(c.ClosedAt), CloseSource: string(c.CloseSource), ClosedBy: actorOrNil(c.ClosedBy),
	}
	if c.Order != nil && !c.Order.ID.IsZero() {
		out.Order = &NewsOrderRef{OrderID: c.Order.ID, OrderNumber: order.Number(c.Order.Number).String()}
	}
	if !c.Lead.IsZero() {
		lead := c.Lead
		out.LeadID = &lead
	}
	return out
}

func actorOrNil(a *appcampaigns.Actor) *Actor {
	if a == nil {
		return nil
	}
	return &Actor{ID: a.ID, Name: a.Name}
}

func actorOf(a *appcampaigns.Actor) Actor {
	if a == nil {
		return Actor{}
	}
	return Actor{ID: a.ID, Name: a.Name}
}

// TemplateButtonInput is the TemplateButtonInput schema.
type TemplateButtonInput struct {
	Label  string        `json:"label"`
	Target AdTargetInput `json:"target"`
}

// NewMessageTemplateRequest is the NewMessageTemplateRequest schema: "Novo
// modelo".
type NewMessageTemplateRequest struct {
	Name   string               `json:"name"`
	Body   string               `json:"body"`
	Button *TemplateButtonInput `json:"button"`
}

// Input returns the use case's input with the request's Idempotency-Key.
// An unknown button target is refused here; the texts are the use case's.
func (r NewMessageTemplateRequest) Input(key appshared.IdempotencyKey) (appcampaigns.NewTemplateInput, error) {
	in := appcampaigns.NewTemplateInput{Key: key, Name: r.Name, Body: r.Body}
	if r.Button == nil {
		return in, nil
	}
	target, err := r.Button.Target.target()
	if err != nil {
		return appcampaigns.NewTemplateInput{}, adField("button.target", "Escolha para onde o botão leva.")
	}
	in.Button = &appcampaigns.ButtonInput{Label: r.Button.Label, Target: target}
	return in, nil
}

// TemplateButton is the TemplateButton schema.
type TemplateButton struct {
	Label  string   `json:"label"`
	Target AdTarget `json:"target"`
	URL    string   `json:"url"`
}

// MessageTemplate is the MessageTemplate schema. Staff data.
type MessageTemplate struct {
	ID              shared.ID       `json:"id"`
	Name            string          `json:"name"`
	MetaName        string          `json:"metaName"`
	Body            string          `json:"body"`
	Footer          string          `json:"footer"`
	Preview         string          `json:"preview"`
	UsesName        bool            `json:"usesName"`
	Button          *TemplateButton `json:"button,omitempty"`
	Status          string          `json:"status"`
	RejectionReason string          `json:"rejectionReason,omitempty"`
	OtherAccount    bool            `json:"otherAccount"`
	CreatedBy       *Actor          `json:"createdBy,omitempty"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
}

// NewMessageTemplate maps a template.
func NewMessageTemplate(v appcampaigns.TemplateView) MessageTemplate {
	out := MessageTemplate{
		ID: v.ID, Name: v.Name, MetaName: v.MetaName, Body: v.Body, Footer: v.Footer, Preview: v.Preview,
		UsesName: v.UsesName, Status: string(v.Status), RejectionReason: v.RejectionReason, OtherAccount: v.OtherAccount,
		CreatedBy: actorOrNil(v.CreatedBy), CreatedAt: v.CreatedAt.UTC(), UpdatedAt: v.UpdatedAt.UTC(),
	}
	if b := v.Button; b != nil {
		target := AdTarget{Kind: string(b.Target.Kind)}
		if !b.Target.ID.IsZero() {
			id := b.Target.ID
			target.ID = &id
		}
		out.Button = &TemplateButton{Label: b.Label, Target: target, URL: b.URL}
	}
	return out
}

// MessageTemplateList is the MessageTemplateList schema, never null.
type MessageTemplateList struct {
	Items []MessageTemplate `json:"items"`
}

// NewMessageTemplateList maps the templates.
func NewMessageTemplateList(list []appcampaigns.TemplateView) MessageTemplateList {
	out := MessageTemplateList{Items: make([]MessageTemplate, 0, len(list))}
	for _, v := range list {
		out.Items = append(out.Items, NewMessageTemplate(v))
	}
	return out
}

// CampaignAudience is the CampaignAudience schema, in a request and in an
// answer.
type CampaignAudience struct {
	Kind       string `json:"kind"`
	Days       *int   `json:"days,omitempty"`
	LeadStatus string `json:"leadStatus,omitempty"`
}

func (a CampaignAudience) audience() campaigns.Audience {
	out := campaigns.Audience{Kind: campaigns.AudienceKind(a.Kind), LeadStatus: leads.Status(a.LeadStatus)}
	if a.Days != nil {
		out.Days = *a.Days
	}
	return out
}

func newCampaignAudience(a campaigns.Audience) CampaignAudience {
	out := CampaignAudience{Kind: string(a.Kind), LeadStatus: string(a.LeadStatus)}
	if a.Days > 0 {
		days := a.Days
		out.Days = &days
	}
	return out
}

// AudiencePreviewRequest is the AudiencePreviewRequest schema.
type AudiencePreviewRequest struct {
	Audience   CampaignAudience `json:"audience"`
	TemplateID *shared.ID       `json:"templateId"`
}

// Input returns the use case's input; the audience's rules are the
// domain's.
func (r AudiencePreviewRequest) Input() (appcampaigns.PreviewInput, error) {
	in := appcampaigns.PreviewInput{Audience: r.Audience.audience()}
	if r.TemplateID != nil {
		in.Template = *r.TemplateID
	}
	return in, nil
}

// AudiencePreview is the AudiencePreview schema: the server's count and
// cost.
type AudiencePreview struct {
	InAudience     int          `json:"inAudience"`
	SkippedRecent  int          `json:"skippedRecent"`
	SkippedNoName  int          `json:"skippedNoName"`
	Recipients     int          `json:"recipients"`
	CostPerMessage shared.Money `json:"costPerMessage"`
	EstimatedCost  shared.Money `json:"estimatedCost"`
	MessagingLimit NullableInt  `json:"messagingLimit"`
	SendingDays    int          `json:"sendingDays"`
}

// NewAudiencePreview maps a count.
func NewAudiencePreview(v appcampaigns.PreviewView) AudiencePreview {
	return AudiencePreview{
		InAudience: v.Count.InAudience, SkippedRecent: v.Count.SkippedRecent, SkippedNoName: v.Count.SkippedNoName,
		Recipients: max(v.Count.Recipients(), 0), CostPerMessage: v.CostPerMessage, EstimatedCost: v.EstimatedCost,
		MessagingLimit: NullableInt(v.MessagingLimit), SendingDays: v.SendingDays,
	}
}

// CampaignFailures is the CampaignFailures schema.
type CampaignFailures struct {
	NotOnWhatsapp int `json:"notOnWhatsapp"`
	StoppedOffers int `json:"stoppedOffers"`
	MetaLimit     int `json:"metaLimit"`
	Other         int `json:"other"`
}

// CampaignResults is the CampaignResults schema: counts only, never who.
type CampaignResults struct {
	Recipients     int              `json:"recipients"`
	SkippedRecent  int              `json:"skippedRecent"`
	SkippedNoName  int              `json:"skippedNoName"`
	Waiting        int              `json:"waiting"`
	Sent           int              `json:"sent"`
	Delivered      int              `json:"delivered"`
	Read           int              `json:"read"`
	Failed         int              `json:"failed"`
	NotSent        int              `json:"notSent"`
	Stops          int              `json:"stops"`
	CostPerMessage shared.Money     `json:"costPerMessage"`
	EstimatedCost  shared.Money     `json:"estimatedCost"`
	Failures       CampaignFailures `json:"failures"`
	UpdatedAt      *time.Time       `json:"updatedAt,omitempty"`
}

func newCampaignResults(v *appcampaigns.ResultsView) *CampaignResults {
	if v == nil {
		return nil
	}
	return &CampaignResults{
		Recipients: max(v.Count.Recipients(), 0), SkippedRecent: v.Count.SkippedRecent, SkippedNoName: v.Count.SkippedNoName,
		Waiting: v.Waiting, Sent: v.Sent, Delivered: v.Delivered, Read: v.Read, Failed: v.Failed, NotSent: v.NotSent,
		Stops: v.Stops, CostPerMessage: v.CostPerMessage, EstimatedCost: v.EstimatedCost,
		Failures: CampaignFailures{
			NotOnWhatsapp: v.Failures.NotOnWhatsApp, StoppedOffers: v.Failures.StoppedOffers,
			MetaLimit: v.Failures.MetaLimit, Other: v.Failures.Other,
		},
		UpdatedAt: timeOrNil(v.UpdatedAt),
	}
}

// CampaignTemplateRef is the CampaignTemplateRef schema.
type CampaignTemplateRef struct {
	ID      shared.ID `json:"id"`
	Name    string    `json:"name"`
	Status  string    `json:"status"`
	Preview string    `json:"preview"`
}

// CampaignSummary is the CampaignSummary schema: one row of the list.
type CampaignSummary struct {
	ID         shared.ID           `json:"id"`
	Name       string              `json:"name"`
	Status     string              `json:"status"`
	Template   CampaignTemplateRef `json:"template"`
	Audience   CampaignAudience    `json:"audience"`
	Results    *CampaignResults    `json:"results,omitempty"`
	StartedAt  *time.Time          `json:"startedAt,omitempty"`
	FinishedAt *time.Time          `json:"finishedAt,omitempty"`
	CreatedAt  time.Time           `json:"createdAt"`
	Version    int                 `json:"version"`
}

// NewCampaignSummary maps a campaign for the list.
func NewCampaignSummary(v appcampaigns.CampaignView) CampaignSummary {
	return CampaignSummary{
		ID: v.ID, Name: v.Name, Status: string(v.Status),
		Template: CampaignTemplateRef{ID: v.Template.ID, Name: v.Template.Name, Status: string(v.Template.Status), Preview: v.Template.Preview},
		Audience: newCampaignAudience(v.Audience), Results: newCampaignResults(v.Results),
		StartedAt: timeOrNil(v.StartedAt), FinishedAt: timeOrNil(v.FinishedAt), CreatedAt: v.CreatedAt.UTC(), Version: v.Version,
	}
}

// Campaign is the Campaign schema: a draft with its count, or a started
// one with its results. Staff data; never a number.
type Campaign struct {
	CampaignSummary
	Preview      *AudiencePreview `json:"preview,omitempty"`
	Issue        string           `json:"issue,omitempty"`
	WaitReason   string           `json:"waitReason,omitempty"`
	SentSoFar    *int             `json:"sentSoFar,omitempty"`
	NextSendAt   *time.Time       `json:"nextSendAt,omitempty"`
	CancelReason string           `json:"cancelReason,omitempty"`
	CreatedBy    Actor            `json:"createdBy"`
	StartedBy    *Actor           `json:"startedBy,omitempty"`
	CancelledBy  *Actor           `json:"cancelledBy,omitempty"`
}

// NewCampaign maps one campaign. waitReason only with nextSendAt, and
// sentSoFar only while sending.
func NewCampaign(v appcampaigns.CampaignView) Campaign {
	out := Campaign{
		CampaignSummary: NewCampaignSummary(v), Issue: string(v.Issue), NextSendAt: timeOrNil(v.NextSendAt),
		CancelReason: string(v.CancelReason), CreatedBy: actorOf(v.CreatedBy), StartedBy: actorOrNil(v.StartedBy),
		CancelledBy: actorOrNil(v.CancelledBy),
	}
	if v.Preview != nil {
		p := NewAudiencePreview(*v.Preview)
		out.Preview = &p
	}
	if out.NextSendAt != nil {
		out.WaitReason = string(v.WaitReason)
	}
	if v.Status == campaigns.CampaignSending {
		n := v.SentSoFar
		out.SentSoFar = &n
	}
	return out
}

// CampaignRequest is the CampaignRequest schema: "Nova campanha".
type CampaignRequest struct {
	Name       string           `json:"name"`
	TemplateID *shared.ID       `json:"templateId"`
	Audience   CampaignAudience `json:"audience"`
}

// Input returns the use case's input; the texts are the domain's.
func (r CampaignRequest) Input() (appcampaigns.CampaignInput, error) {
	in := appcampaigns.CampaignInput{Name: r.Name, Audience: r.Audience.audience()}
	if r.TemplateID != nil {
		in.Template = *r.TemplateID
	}
	if utf8.RuneCountInString(r.Name) > 200 {
		return appcampaigns.CampaignInput{}, adField("name", "Dê um nome à campanha, com até 100 letras.")
	}
	return in, nil
}

// UpdateCampaignRequest is the UpdateCampaignRequest schema.
type UpdateCampaignRequest struct {
	CampaignRequest
	Version int `json:"version"`
}

// Input returns the use case's input for the draft id.
func (r UpdateCampaignRequest) Input(id shared.ID) (appcampaigns.UpdateInput, error) {
	in, err := r.CampaignRequest.Input()
	if err != nil {
		return appcampaigns.UpdateInput{}, err
	}
	if r.Version < 1 {
		return appcampaigns.UpdateInput{}, adField("version", "Recarregue a campanha.")
	}
	return appcampaigns.UpdateInput{ID: id, CampaignInput: in, Version: r.Version}, nil
}

// SendCampaignRequest is the SendCampaignRequest schema.
type SendCampaignRequest struct {
	Version            int `json:"version"`
	ExpectedRecipients int `json:"expectedRecipients"`
}

// Input returns the use case's input for the campaign id and key.
func (r SendCampaignRequest) Input(id shared.ID, key appshared.IdempotencyKey) (appcampaigns.SendInput, error) {
	var issues []shared.FieldError
	if r.Version < 1 {
		issues = append(issues, shared.FieldError{Field: "version", Message: "Recarregue a campanha."})
	}
	if r.ExpectedRecipients < 1 {
		issues = append(issues, shared.FieldError{Field: "expectedRecipients", Message: "Confira quantas pessoas vão receber."})
	}
	if len(issues) > 0 {
		return appcampaigns.SendInput{}, shared.NewValidationError(issues...)
	}
	return appcampaigns.SendInput{ID: id, Key: key, Version: r.Version, Expected: r.ExpectedRecipients}, nil
}
