package mefake

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The services the fake quotes, as the sandbox has them: two of Correios and
// one of Jadlog.
type service struct {
	id          int
	name        string
	company     int
	companyName string
	// base, perZone and perKg are in cents; a quote is
	// base + perZone*zone + perKg*(whole kilograms beyond the first).
	base, perZone, perKg int64
	days                 func(zone int) int
	maxGrams             int
	needsDocument        bool
}

var services = []service{
	{id: 1, name: "PAC", company: 1, companyName: "Correios", base: 1500, perZone: 400, perKg: 300,
		days: func(z int) int { return 5 + z }, maxGrams: 30000},
	{id: 2, name: "SEDEX", company: 1, companyName: "Correios", base: 2500, perZone: 700, perKg: 500,
		days: func(z int) int { return 2 + z/2 }, maxGrams: 30000},
	{id: 3, name: ".Package", company: 2, companyName: "Jadlog", base: 1800, perZone: 450, perKg: 350,
		days: func(z int) int { return 4 + z }, maxGrams: 100000, needsDocument: true},
}

func serviceByID(id int) (service, bool) {
	for _, s := range services {
		if s.id == id {
			return s, true
		}
	}
	return service{}, false
}

// zoneOf is how far apart two CEPs are, as the distance between their first
// digits (0 to 9): Brazil's CEP regions run from the capital of São Paulo
// outwards, which is near enough for a fake.
func zoneOf(from, to string) int {
	if from == "" || to == "" {
		return 0
	}
	d := int(from[0]) - int(to[0])
	if d < 0 {
		d = -d
	}
	return d
}

// priceCents is a service's price for a shipment of grams between two CEPs.
func (sv service) priceCents(from, to string, grams int) int64 {
	kilos := int64((grams + 999) / 1000)
	extra := max(kilos-1, 0)
	return sv.base + sv.perZone*int64(zoneOf(from, to)) + sv.perKg*extra
}

// unavailable says why a service does not reach the CEP, or "" when it does.
// The fake makes Jadlog skip the CEPs that start with 99, and every service
// refuse a parcel above its limit, so the adapter's "drop what errors" path is
// exercised.
func (sv service) unavailable(to string, grams int) string {
	switch {
	case sv.id == 3 && strings.HasPrefix(to, "99"):
		return "Serviço indisponível para o CEP informado."
	case grams > sv.maxGrams:
		return "O peso excede o limite do serviço."
	}
	return ""
}

type calcProduct struct {
	ID       string      `json:"id"`
	Width    json.Number `json:"width"`
	Height   json.Number `json:"height"`
	Length   json.Number `json:"length"`
	Weight   json.Number `json:"weight"`
	Quantity int         `json:"quantity"`
}

type calcRequest struct {
	From struct {
		PostalCode string `json:"postal_code"`
	} `json:"from"`
	To struct {
		PostalCode string `json:"postal_code"`
	} `json:"to"`
	Products []calcProduct `json:"products"`
	Services string        `json:"services"`
}

// calculate quotes every service, or those named in services, with the
// account's price as custom_price; one service named is answered as that
// option alone. A service that cannot serve the parcel is an entry with an
// error and no price, as Melhor Envio answers.
func (s *Server) calculate(w http.ResponseWriter, r *http.Request, _ *account) {
	var in calcRequest
	if !readJSON(w, r, &in) {
		return
	}
	from, ok1 := shared.NormalizeCEP(in.From.PostalCode)
	to, ok2 := shared.NormalizeCEP(in.To.PostalCode)
	if !ok1 || !ok2 || len(in.Products) == 0 {
		refuse(w, "The given data was invalid.", map[string][]string{"to.postal_code": {"O CEP é obrigatório."}})
		return
	}
	box, ok := packOf(in.Products)
	if !ok {
		refuse(w, "The given data was invalid.", map[string][]string{"products": {"Informe peso e medidas de cada produto."}})
		return
	}
	want := wanted(in.Services)
	out := make([]map[string]any, 0, len(services))
	for _, sv := range services {
		if len(want) > 0 && !want[sv.id] {
			continue
		}
		out = append(out, quoteEntry(sv, from, to, box))
	}
	// One service asked is answered with that option alone, an object, as
	// Melhor Envio does (seen on the sandbox, 2026-12-04).
	if len(want) == 1 && len(out) == 1 {
		writeJSON(w, http.StatusOK, out[0])
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func wanted(list string) map[int]bool {
	out := map[int]bool{}
	for _, f := range strings.Split(list, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out[n] = true
		}
	}
	return out
}

// pack is the one box the fake puts every parcel in: the weights add, the
// heights stack and the other sides are the largest.
type pack struct {
	grams, height, width, length int
	products                     []map[string]any
}

func packOf(products []calcProduct) (pack, bool) {
	var b pack
	for _, p := range products {
		g, e1 := melhorenvio.KgToGrams(p.Weight.String())
		h, e2 := melhorenvio.CmCeil(p.Height.String())
		w, e3 := melhorenvio.CmCeil(p.Width.String())
		l, e4 := melhorenvio.CmCeil(p.Length.String())
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || p.Quantity < 1 || g < 1 {
			return pack{}, false
		}
		b.grams += g * p.Quantity
		b.height += h * p.Quantity
		b.width, b.length = max(b.width, w), max(b.length, l)
		b.products = append(b.products, map[string]any{"id": p.ID, "quantity": p.Quantity})
	}
	return b, true
}

func quoteEntry(sv service, from, to string, b pack) map[string]any {
	company := map[string]any{"id": sv.company, "name": sv.companyName, "picture": ""}
	if why := sv.unavailable(to, b.grams); why != "" {
		return map[string]any{"id": sv.id, "name": sv.name, "error": why, "company": company}
	}
	custom := sv.priceCents(from, to, b.grams)
	list := custom + custom/10 // the list price is 10 % above the account's
	days := sv.days(zoneOf(from, to))
	return map[string]any{
		"id": sv.id, "name": sv.name, "currency": "R$", "company": company,
		"price": reais(list), "custom_price": reais(custom), "discount": reais(list - custom),
		"delivery_time": days + 1, "custom_delivery_time": days,
		"delivery_range":        map[string]int{"min": days, "max": days + 1},
		"custom_delivery_range": map[string]int{"min": max(days-1, 1), "max": days},
		"packages": []map[string]any{{
			"price": reais(custom), "format": "box", "weight": melhorenvio.GramsToKg(b.grams),
			"dimensions": map[string]int{"height": b.height, "width": b.width, "length": b.length},
			"products":   b.products,
		}},
	}
}
