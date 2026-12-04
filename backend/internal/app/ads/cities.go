package ads

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// MaxCities is the most cities a search answers (docs/api/openapi.yaml,
// MetaCities).
const MaxCities = 10

// stateNames are Brazil's states by UF, as Meta names them: the store's own
// city is matched in Meta's answer by its name and its state.
var stateNames = map[string]string{
	"AC": "Acre", "AL": "Alagoas", "AP": "Amapá", "AM": "Amazonas", "BA": "Bahia", "CE": "Ceará",
	"DF": "Distrito Federal", "ES": "Espírito Santo", "GO": "Goiás", "MA": "Maranhão", "MT": "Mato Grosso",
	"MS": "Mato Grosso do Sul", "MG": "Minas Gerais", "PA": "Pará", "PB": "Paraíba", "PR": "Paraná",
	"PE": "Pernambuco", "PI": "Piauí", "RJ": "Rio de Janeiro", "RN": "Rio Grande do Norte",
	"RS": "Rio Grande do Sul", "RO": "Rondônia", "RR": "Roraima", "SC": "Santa Catarina", "SP": "São Paulo",
	"SE": "Sergipe", "TO": "Tocantins",
}

// Cities is the "Região" picker (ads:manage, META_ENABLED or ErrMetaOff).
// With a query of 2 to 100 characters it answers Meta's search, at most
// MaxCities, best first; a shorter or longer one is a ValidationError on
// "q". With none it answers the store's own city, matched in Meta's search
// by the name and state of Configurações › Envio › Endereço de envio: one
// city, or none when the store has no address or Meta finds no match. It
// returns the connection's errors and Meta's otherwise.
func (s *Service) Cities(ctx context.Context, query string) ([]City, error) {
	if _, err := s.manager(ctx); err != nil {
		return nil, err
	}
	q := strings.TrimSpace(query)
	if n := utf8.RuneCountInString(q); query != "" && (n < 2 || n > 100) {
		return nil, invalid("q", "Digite de 2 a 100 letras.")
	}
	l, err := s.connected(ctx)
	if err != nil {
		return nil, err
	}
	if q != "" {
		return s.search(ctx, l, q)
	}
	return s.ownCity(ctx, l)
}

func (s *Service) search(ctx context.Context, l linked, q string) ([]City, error) {
	cities, err := s.d.Locator.SearchCities(ctx, l.access, q, MaxCities)
	if err != nil {
		return nil, s.metaFailed(ctx, l.conn, fmt.Errorf("search the cities: %w", err))
	}
	if len(cities) > MaxCities {
		cities = cities[:MaxCities]
	}
	return orEmpty(cities), nil
}

// ownCity finds the store's city in Meta's search.
func (s *Service) ownCity(ctx context.Context, l linked) ([]City, error) {
	city, uf, err := s.d.Store.City(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the store's address: %w", err)
	}
	state, known := stateNames[strings.ToUpper(uf)]
	if !known || utf8.RuneCountInString(city) < 2 {
		return []City{}, nil
	}
	found, err := s.search(ctx, l, city)
	if err != nil {
		return nil, err
	}
	for _, c := range found {
		if fold(c.Name) == fold(city) && fold(c.Region) == fold(state) {
			return []City{c}, nil
		}
	}
	return []City{}, nil
}

// fold is s lower-cased, trimmed and without accents, so "São Paulo"
// matches "sao paulo".
func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, strings.ToLower(strings.TrimSpace(s)))
	if err != nil {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return out
}
