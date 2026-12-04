package dto

import (
	"time"
	"unicode/utf8"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MetaAuthorization is the MetaAuthorization schema: the dialog to open.
type MetaAuthorization struct {
	URL string `json:"url"`
}

// MetaAsset is the MetaAsset schema: a Page or a dataset.
type MetaAsset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MetaAdAccount is the MetaAdAccount schema.
type MetaAdAccount struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

// MetaConnection is the MetaConnection schema, read by every staff role. It
// never carries a token, a key id or the store's Meta business id.
type MetaConnection struct {
	State       string         `json:"state"`
	Page        *MetaAsset     `json:"page,omitempty"`
	AdAccount   *MetaAdAccount `json:"adAccount,omitempty"`
	Dataset     *MetaAsset     `json:"dataset,omitempty"`
	ConnectedAt *time.Time     `json:"connectedAt,omitempty"`
}

// NewMetaConnection maps the connection. With none only the state is
// written; the picks only once made.
func NewMetaConnection(v appads.ConnectionView) MetaConnection {
	out := MetaConnection{State: string(v.State)}
	if v.State == appads.StateNone {
		return out
	}
	out.ConnectedAt = timeOrNil(v.ConnectedAt)
	if c := v.Choice; !c.IsZero() {
		out.Page = &MetaAsset{ID: c.Page.ID, Name: c.Page.Name}
		out.AdAccount = &MetaAdAccount{ID: c.AdAccount.ID, Name: c.AdAccount.Name, Currency: c.AdAccount.Currency}
		out.Dataset = &MetaAsset{ID: c.Dataset.ID, Name: c.Dataset.Name}
	}
	return out
}

// MetaAssets is the MetaAssets schema: what the Dono can pick, never null.
type MetaAssets struct {
	Pages      []MetaAsset     `json:"pages"`
	AdAccounts []MetaAdAccount `json:"adAccounts"`
	Datasets   []MetaAsset     `json:"datasets"`
}

// NewMetaAssets maps the live lists.
func NewMetaAssets(v appads.AssetsView) MetaAssets {
	out := MetaAssets{Pages: assets(v.Pages), AdAccounts: make([]MetaAdAccount, 0, len(v.AdAccounts)), Datasets: assets(v.Datasets)}
	for _, a := range v.AdAccounts {
		out.AdAccounts = append(out.AdAccounts, MetaAdAccount{ID: a.ID, Name: a.Name, Currency: a.Currency})
	}
	return out
}

func assets(list []ads.Asset) []MetaAsset {
	out := make([]MetaAsset, 0, len(list))
	for _, a := range list {
		out = append(out, MetaAsset{ID: a.ID, Name: a.Name})
	}
	return out
}

// MetaAssetsChoice is the MetaAssetsChoice schema: the Dono's three picks.
type MetaAssetsChoice struct {
	PageID      string `json:"pageId"`
	AdAccountID string `json:"adAccountId"`
	DatasetID   string `json:"datasetId"`
}

// maxMetaID is the contract's longest Meta id.
const maxMetaID = 40

// Input returns the use case's input. Each id must have 1 to 40
// characters; whether Meta lists it is the use case's to say.
func (c MetaAssetsChoice) Input() (appads.ChooseInput, error) {
	var fields []shared.FieldError
	for _, f := range []struct{ name, value, message string }{
		{"pageId", c.PageID, "Escolha uma página."},
		{"adAccountId", c.AdAccountID, "Escolha uma conta de anúncios."},
		{"datasetId", c.DatasetID, "Escolha um conjunto de dados."},
	} {
		if n := utf8.RuneCountInString(f.value); n < 1 || n > maxMetaID {
			fields = append(fields, shared.FieldError{Field: f.name, Message: f.message})
		}
	}
	if len(fields) > 0 {
		return appads.ChooseInput{}, shared.NewValidationError(fields...)
	}
	return appads.ChooseInput{PageID: c.PageID, AdAccountID: c.AdAccountID, DatasetID: c.DatasetID}, nil
}
