package melhorenvio

import "encoding/json"

// The JSON shapes of Melhor Envio's answers and requests, as the recorded
// answers in testdata/ show them. Prices and weights are decimal (strings or
// numbers), never float64.

type tokenRequest struct {
	GrantType    string `json:"grant_type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RedirectURI  string `json:"redirect_uri,omitempty"`
	Code         string `json:"code,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
}

type tokenResponse struct {
	ExpiresIn    int64  `json:"expires_in"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type accountResponse struct {
	FirstName string `json:"firstname"`
	LastName  string `json:"lastname"`
	Email     string `json:"email"`
}

type balanceResponse struct {
	Balance decimal `json:"balance"`
}

type address struct {
	PostalCode string `json:"postal_code"`
}

type calcProduct struct {
	ID             string      `json:"id"`
	Width          json.Number `json:"width"`
	Height         json.Number `json:"height"`
	Length         json.Number `json:"length"`
	Weight         json.Number `json:"weight"`
	InsuranceValue json.Number `json:"insurance_value"`
	Quantity       int         `json:"quantity"`
}

type calcOptions struct {
	Receipt bool `json:"receipt"`
	OwnHand bool `json:"own_hand"`
}

type calcRequest struct {
	From     address       `json:"from"`
	To       address       `json:"to"`
	Products []calcProduct `json:"products"`
	Options  calcOptions   `json:"options"`
	Services string        `json:"services,omitempty"`
}

type calcPackage struct {
	Dimensions struct {
		Height decimal `json:"height"`
		Width  decimal `json:"width"`
		Length decimal `json:"length"`
	} `json:"dimensions"`
	Weight   decimal `json:"weight"`
	Products []struct {
		ID       json.RawMessage `json:"id"`
		Quantity int             `json:"quantity"`
	} `json:"products"`
}

type calcRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type calcOption struct {
	ID                  json.RawMessage `json:"id"`
	Name                string          `json:"name"`
	Price               decimal         `json:"price"`
	CustomPrice         decimal         `json:"custom_price"`
	DeliveryTime        int             `json:"delivery_time"`
	CustomDeliveryTime  int             `json:"custom_delivery_time"`
	DeliveryRange       *calcRange      `json:"delivery_range"`
	CustomDeliveryRange *calcRange      `json:"custom_delivery_range"`
	Packages            []calcPackage   `json:"packages"`
	Company             struct {
		Name string `json:"name"`
	} `json:"company"`
	Error json.RawMessage `json:"error"`
}

type cartPerson struct {
	Name            string `json:"name"`
	Phone           string `json:"phone"`
	Email           string `json:"email"`
	Document        string `json:"document,omitempty"`
	CompanyDocument string `json:"company_document,omitempty"`
	Address         string `json:"address"`
	Complement      string `json:"complement,omitempty"`
	Number          string `json:"number"`
	District        string `json:"district"`
	City            string `json:"city"`
	CountryID       string `json:"country_id"`
	PostalCode      string `json:"postal_code"`
	StateAbbr       string `json:"state_abbr"`
}

type cartProduct struct {
	Name         string      `json:"name"`
	Quantity     int         `json:"quantity"`
	UnitaryValue json.Number `json:"unitary_value"`
}

type cartVolume struct {
	Height int         `json:"height"`
	Width  int         `json:"width"`
	Length int         `json:"length"`
	Weight json.Number `json:"weight"`
}

type cartTag struct {
	Tag string  `json:"tag"`
	URL *string `json:"url"`
}

type cartInvoice struct {
	Key string `json:"key"`
}

type cartOptions struct {
	InsuranceValue json.Number  `json:"insurance_value"`
	Receipt        bool         `json:"receipt"`
	OwnHand        bool         `json:"own_hand"`
	NonCommercial  bool         `json:"non_commercial"`
	Invoice        *cartInvoice `json:"invoice,omitempty"`
	Tags           []cartTag    `json:"tags"`
}

type cartRequest struct {
	Service  json.Number   `json:"service"`
	From     cartPerson    `json:"from"`
	To       cartPerson    `json:"to"`
	Products []cartProduct `json:"products"`
	Volumes  []cartVolume  `json:"volumes"`
	Options  cartOptions   `json:"options"`
}

type cartEntry struct {
	ID       string  `json:"id"`
	Protocol string  `json:"protocol"`
	Price    decimal `json:"price"`
	Status   string  `json:"status"`
	Tags     []struct {
		Tag string `json:"tag"`
	} `json:"tags"`
}

type cartPage struct {
	Data     []cartEntry `json:"data"`
	LastPage int         `json:"last_page"`
}

type idsRequest struct {
	Orders []string `json:"orders"`
}

type printRequest struct {
	Mode   string   `json:"mode"`
	Orders []string `json:"orders"`
}

type printResponse struct {
	URL string `json:"url"`
}

type cancelRequest struct {
	Order struct {
		ID          string `json:"id"`
		ReasonID    string `json:"reason_id"`
		Description string `json:"description"`
	} `json:"order"`
}

type orderResponse struct {
	Status      string `json:"status"`
	Tracking    string `json:"tracking"`
	PaidAt      stamp  `json:"paid_at"`
	GeneratedAt stamp  `json:"generated_at"`
	PostedAt    stamp  `json:"posted_at"`
	DeliveredAt stamp  `json:"delivered_at"`
	CanceledAt  stamp  `json:"canceled_at"`
}

// perOrder is the answer of generate and cancel: a map by order id whose
// entries say whether that order went through.
type perOrder struct {
	Status   *bool   `json:"status"`
	Canceled *bool   `json:"canceled"`
	Message  *string `json:"message"`
}
