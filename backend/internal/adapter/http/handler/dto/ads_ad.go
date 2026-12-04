package dto

import (
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdTargetInput is the AdTargetInput schema: what to advertise.
type AdTargetInput struct {
	Kind string     `json:"kind"`
	ID   *shared.ID `json:"id,omitempty"`
}

// target returns the domain's target, or a ValidationError on "target"
// for an unknown kind, or an id where it is required or not allowed.
func (t AdTargetInput) target() (ads.Target, error) {
	out := ads.Target{Kind: ads.TargetKind(t.Kind)}
	if t.ID != nil {
		out.ID = *t.ID
	}
	if out.Validate() != nil {
		return ads.Target{}, adField("target", "Escolha o que anunciar.")
	}
	return out, nil
}

// AdPhotoInput is the AdPhotoInput schema.
type AdPhotoInput struct {
	Source  string          `json:"source"`
	PhotoID *shared.PhotoID `json:"photoId,omitempty"`
}

func (p AdPhotoInput) photo() (ads.Photo, error) {
	out := ads.Photo{Source: ads.PhotoSource(p.Source)}
	if p.PhotoID != nil {
		out.ID = *p.PhotoID
	}
	if out.Source != ads.PhotoCatalog && out.Source != ads.PhotoStoreCover {
		return ads.Photo{}, adField("photo", "Escolha uma foto.")
	}
	return out, nil
}

// AdLeadForm is the AdLeadForm schema, in a request and in an answer.
type AdLeadForm struct {
	AsksEmail bool `json:"asksEmail"`
	AsksOptIn bool `json:"asksOptIn"`
}

// AdArea is the AdArea schema, in a request and in an answer. Region is
// left out when the picker showed none.
type AdArea struct {
	CityKey  string `json:"cityKey"`
	CityName string `json:"cityName"`
	Region   string `json:"region,omitempty"`
	RadiusKm int    `json:"radiusKm"`
}

// AdSchedule is the AdSchedule schema; End is left out for an ad with no
// end date.
type AdSchedule struct {
	Start shared.CivilDate  `json:"start"`
	End   *shared.CivilDate `json:"end,omitempty"`
}

// NewAdRequest is the NewAdRequest schema: "Novo anúncio".
type NewAdRequest struct {
	Name           string        `json:"name"`
	Kind           string        `json:"kind"`
	Target         AdTargetInput `json:"target"`
	Photo          AdPhotoInput  `json:"photo"`
	Text           string        `json:"text"`
	Headline       string        `json:"headline"`
	WelcomeMessage string        `json:"welcomeMessage"`
	LeadForm       *AdLeadForm   `json:"leadForm"`
	DailyBudget    shared.Money  `json:"dailyBudget"`
	Area           AdArea        `json:"area"`
	Schedule       AdSchedule    `json:"schedule"`
}

// Input returns the use case's input with the request's Idempotency-Key.
// It refuses here what the domain cannot name a field for: an unknown kind,
// target or photo source, and a missing budget; the rest is the use case's
// to check (createAd's texts).
func (r NewAdRequest) Input(key appshared.IdempotencyKey) (appads.NewAdInput, error) {
	kind, kindErr := ads.ParseKind(r.Kind)
	if kindErr != nil {
		kindErr = adField("kind", "Escolha como as pessoas respondem.")
	}
	target, targetErr := r.Target.target()
	photo, photoErr := r.Photo.photo()
	var budgetErr error
	if r.DailyBudget.Currency() == "" {
		budgetErr = adField("dailyBudget", "Informe o orçamento por dia.")
	}
	if err := shared.MergeValidation(kindErr, targetErr, photoErr, budgetErr); err != nil {
		return appads.NewAdInput{}, err
	}
	in := appads.NewAdInput{
		Key: key, Kind: kind, Name: r.Name, Text: r.Text, Target: target, Photo: photo,
		Creative:    ads.Creative{Headline: r.Headline, WelcomeMessage: r.WelcomeMessage},
		DailyBudget: r.DailyBudget, Start: r.Schedule.Start,
		Area: appads.AreaInput{CityKey: r.Area.CityKey, CityName: r.Area.CityName, Region: r.Area.Region, RadiusKm: r.Area.RadiusKm},
	}
	if r.LeadForm != nil {
		in.Creative.LeadForm = &ads.LeadForm{AsksEmail: r.LeadForm.AsksEmail, AsksOptIn: r.LeadForm.AsksOptIn}
	}
	if r.Schedule.End != nil {
		in.End = *r.Schedule.End
	}
	return in, nil
}

// AdActionRequest is the AdActionRequest schema: Pausar, Retomar,
// Encerrar, Enviar para a Meta and Excluir rascunho, at the version read.
type AdActionRequest struct {
	Version *int `json:"version"`
}

// Input returns the action on the ad id.
func (r AdActionRequest) Input(id shared.ID) (appads.ActionInput, error) {
	v, err := adVersion(r.Version)
	if err != nil {
		return appads.ActionInput{}, err
	}
	return appads.ActionInput{ID: id, Version: v}, nil
}

// AdBudgetRequest is the AdBudgetRequest schema: "Mudar orçamento".
type AdBudgetRequest struct {
	DailyBudget shared.Money `json:"dailyBudget"`
	Version     *int         `json:"version"`
}

// Input returns the change of the ad id's budget.
func (r AdBudgetRequest) Input(id shared.ID) (appads.BudgetInput, error) {
	v, versionErr := adVersion(r.Version)
	var budgetErr error
	if r.DailyBudget.Currency() == "" {
		budgetErr = adField("dailyBudget", "Informe o orçamento por dia.")
	}
	if err := shared.MergeValidation(budgetErr, versionErr); err != nil {
		return appads.BudgetInput{}, err
	}
	return appads.BudgetInput{ID: id, Version: v, Daily: r.DailyBudget}, nil
}

// version reads a required version of 1 or more.
func adVersion(v *int) (int, error) {
	if v == nil || *v < 1 {
		return 0, adField("version", "Informe a versão do anúncio.")
	}
	return *v, nil
}

func adField(name, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: name, Message: message})
}

// AdTarget is the AdTarget schema: an item or kit with its id and current
// name; "Monte o seu" and the page with neither.
type AdTarget struct {
	Kind string     `json:"kind"`
	ID   *shared.ID `json:"id,omitempty"`
	Name string     `json:"name,omitempty"`
}

func newAdTarget(v appads.TargetView) AdTarget {
	out := AdTarget{Kind: string(v.Target.Kind), Name: v.Name}
	if !v.Target.ID.IsZero() {
		id := v.Target.ID
		out.ID = &id
	}
	return out
}

// AdPhoto is the AdPhoto schema; the URL and its expiry are left out once
// the photo is gone.
type AdPhoto struct {
	Source    string          `json:"source"`
	PhotoID   *shared.PhotoID `json:"photoId,omitempty"`
	URL       string          `json:"url,omitempty"`
	ExpiresAt *time.Time      `json:"expiresAt,omitempty"`
}

func newAdPhoto(v appads.PhotoView) AdPhoto {
	out := AdPhoto{Source: string(v.Photo.Source), URL: v.URL}
	if !v.Photo.ID.IsZero() {
		id := v.Photo.ID
		out.PhotoID = &id
	}
	if v.URL != "" {
		out.ExpiresAt = timeOrNil(v.ExpiresAt)
	}
	return out
}

func newAdSchedule(s ads.Schedule) AdSchedule {
	out := AdSchedule{Start: s.Start()}
	if s.HasEnd() {
		end := s.End()
		out.End = &end
	}
	return out
}
