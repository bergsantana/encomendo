package ads

import (
	"strings"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The radius of an Area, in kilometres, and the longest city text.
const (
	MinRadiusKm = 1
	MaxRadiusKm = 80

	maxCityKeyLength  = 64
	maxCityNameLength = 120
)

// Point is a place on the map in decimal degrees. Coordinates are not money,
// so floats are fine here.
type Point struct{ Lat, Lng float64 }

// Area is where an ad is shown: a city and a radius around it. The city key
// is the one Meta's targeting search answered, so Meta always knows it.
type Area struct {
	cityKey  string
	name     string
	region   string
	radiusKm int
	centre   Point
	hasPoint bool
}

// NewArea returns an Area. cityKey is Meta's key for the city and name its
// display name (both trimmed, at most 64 and 120 characters). radiusKm must
// be 1 to 80. centre is optional: when set, the ad targets a circle at those
// coordinates instead of the whole city, and they must be real latitude and
// longitude. It returns a ValidationError on "area" fields otherwise.
func NewArea(cityKey, name string, radiusKm int, centre *Point) (Area, error) {
	key, keyErr := checkText(textRule{"area.cityKey", cityKey, maxCityKeyLength,
		"Escolha uma cidade.", "A chave da cidade é longa demais."})
	n, nameErr := checkText(textRule{"area.name", name, maxCityNameLength,
		"Escolha uma cidade.", "O nome da cidade é longo demais."})
	var radiusErr, centreErr error
	if radiusKm < MinRadiusKm || radiusKm > MaxRadiusKm {
		radiusErr = fieldError("area.radiusKm", "O raio vai de 1 a 80 km.")
	}
	if centre != nil && !validPoint(*centre) {
		centreErr = fieldError("area.centre", "As coordenadas são inválidas.")
	}
	if err := shared.MergeValidation(keyErr, nameErr, radiusErr, centreErr); err != nil {
		return Area{}, err
	}
	a := Area{cityKey: key, name: n, radiusKm: radiusKm}
	if centre != nil {
		a.centre, a.hasPoint = *centre, true
	}
	return a, nil
}

func validPoint(p Point) bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lng >= -180 && p.Lng <= 180
}

// WithRegion returns a with the city's region (the state, as Meta names it
// and the picker showed it; never sent to Meta). The region is trimmed and
// may be empty. It returns a ValidationError on "area.region" when it is
// longer than 80 characters or holds a control character.
func (a Area) WithRegion(region string) (Area, error) {
	r := strings.TrimSpace(region)
	if utf8.RuneCountInString(r) > maxRegionLength || !cleanText(r, false) {
		return Area{}, fieldError("area.region", "O estado da cidade é inválido.")
	}
	a.region = r
	return a, nil
}

// Region returns the city's region as the picker showed it, or "".
func (a Area) Region() string { return a.region }

// CityKey returns Meta's key for the city.
func (a Area) CityKey() string { return a.cityKey }

// Name returns the city's display name.
func (a Area) Name() string { return a.name }

// RadiusKm returns the radius in kilometres.
func (a Area) RadiusKm() int { return a.radiusKm }

// Centre returns the coordinates and whether they were set.
func (a Area) Centre() (Point, bool) { return a.centre, a.hasPoint }

// IsZero reports whether a is the unset value.
func (a Area) IsZero() bool { return a.cityKey == "" }
