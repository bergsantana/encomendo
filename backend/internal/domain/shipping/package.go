package shipping

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limits of a package: what any carrier Melhor Envio quotes could take at
// most. A carrier that takes less refuses it itself, and its option is left
// out of the quote (ADR 0038, amendment A15).
const (
	// MaxWeightGrams is 100 kg.
	MaxWeightGrams = 100_000
	// MaxSideCm is the longest a side may be, in centimetres.
	MaxSideCm = 200
)

const (
	msgPackagePartial = "Preencha peso, altura, largura e comprimento, ou deixe todos em branco."
	msgPackageWeight  = "Use um peso de 1 g a 100 kg."
	msgPackageSide    = "Use de 1 a 200 cm."
)

// Package is one product's box: weight in grams and the three sides in whole
// centimetres (ADR 0038). It is held by catalog.Item and, optionally,
// catalog.Kit ("Peso e medidas"). The zero Package is "no package".
type Package struct{ weight, height, width, length int }

// PackageInput is a form's four fields; all nil means no package.
type PackageInput struct{ WeightGrams, HeightCm, WidthCm, LengthCm *int }

// ParsePackage returns nil for an input with no field, a *Package for four
// valid fields, and a *shared.ValidationError on prefix (such as "package")
// otherwise:
//   - some fields and not others: prefix, "Preencha peso, altura, largura e
//     comprimento, ou deixe todos em branco.";
//   - prefix+".weightGrams" outside 1..MaxWeightGrams: "Use um peso de 1 g a
//     100 kg.";
//   - prefix+".heightCm", ".widthCm" or ".lengthCm" outside 1..MaxSideCm:
//     "Use de 1 a 200 cm.".
func ParsePackage(in PackageInput, prefix string) (*Package, error) {
	fields := []*int{in.WeightGrams, in.HeightCm, in.WidthCm, in.LengthCm}
	set := 0
	for _, f := range fields {
		if f != nil {
			set++
		}
	}
	switch set {
	case 0:
		return nil, nil // no package is a valid answer: the product simply has none
	case len(fields):
	default:
		return nil, fieldError(prefix, msgPackagePartial)
	}
	var errs []error
	if !within(*in.WeightGrams, MaxWeightGrams) {
		errs = append(errs, fieldError(prefix+".weightGrams", msgPackageWeight))
	}
	for _, side := range []struct {
		name string
		cm   int
	}{{"heightCm", *in.HeightCm}, {"widthCm", *in.WidthCm}, {"lengthCm", *in.LengthCm}} {
		if !within(side.cm, MaxSideCm) {
			errs = append(errs, fieldError(prefix+"."+side.name, msgPackageSide))
		}
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return nil, err
	}
	return &Package{weight: *in.WeightGrams, height: *in.HeightCm, width: *in.WidthCm, length: *in.LengthCm}, nil
}

// within reports whether n is in 1..max.
func within(n, max int) bool { return n >= 1 && n <= max }

// RestorePackage rebuilds a stored package. It returns ErrInvalidPackage when
// a value is outside the limits.
func RestorePackage(weightG, heightCm, widthCm, lengthCm int) (Package, error) {
	if !within(weightG, MaxWeightGrams) || !within(heightCm, MaxSideCm) || !within(widthCm, MaxSideCm) || !within(lengthCm, MaxSideCm) {
		return Package{}, fmt.Errorf("%dg %dx%dx%dcm: %w", weightG, heightCm, widthCm, lengthCm, ErrInvalidPackage)
	}
	return Package{weight: weightG, height: heightCm, width: widthCm, length: lengthCm}, nil
}

// WeightGrams returns the weight in grams.
func (p Package) WeightGrams() int { return p.weight }

// HeightCm returns the height in centimetres.
func (p Package) HeightCm() int { return p.height }

// WidthCm returns the width in centimetres.
func (p Package) WidthCm() int { return p.width }

// LengthCm returns the length in centimetres.
func (p Package) LengthCm() int { return p.length }

// IsZero reports whether p is the zero Package, "no package".
func (p Package) IsZero() bool { return p == Package{} }
