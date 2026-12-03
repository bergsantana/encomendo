package shipping

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestParsePackage(t *testing.T) {
	t.Parallel()

	const partial = "Preencha peso, altura, largura e comprimento, ou deixe todos em branco."
	tests := []struct {
		name  string
		in    PackageInput
		field string // "" when the package is valid or absent
		want  string
	}{
		{name: "valid", in: PackageInput{ptr(500), ptr(10), ptr(20), ptr(30)}},
		{name: "limits", in: PackageInput{ptr(MaxWeightGrams), ptr(MaxSideCm), ptr(1), ptr(1)}},
		{name: "none", in: PackageInput{}},
		{name: "only weight", in: PackageInput{WeightGrams: ptr(500)}, field: "package", want: partial},
		{name: "three of four", in: PackageInput{ptr(500), ptr(10), ptr(20), nil}, field: "package", want: partial},
		{name: "weight zero", in: PackageInput{ptr(0), ptr(10), ptr(20), ptr(30)}, field: "package.weightGrams", want: "Use um peso de 1 g a 100 kg."},
		{name: "weight negative", in: PackageInput{ptr(-5), ptr(10), ptr(20), ptr(30)}, field: "package.weightGrams", want: "Use um peso de 1 g a 100 kg."},
		{name: "weight too big", in: PackageInput{ptr(MaxWeightGrams + 1), ptr(10), ptr(20), ptr(30)}, field: "package.weightGrams", want: "Use um peso de 1 g a 100 kg."},
		{name: "height zero", in: PackageInput{ptr(500), ptr(0), ptr(20), ptr(30)}, field: "package.heightCm", want: "Use de 1 a 200 cm."},
		{name: "width too big", in: PackageInput{ptr(500), ptr(10), ptr(201), ptr(30)}, field: "package.widthCm", want: "Use de 1 a 200 cm."},
		{name: "length negative", in: PackageInput{ptr(500), ptr(10), ptr(20), ptr(-1)}, field: "package.lengthCm", want: "Use de 1 a 200 cm."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParsePackage(tt.in, "package")
			if tt.field != "" {
				assertField(t, err, tt.field, tt.want)
				if got != nil {
					t.Errorf("package = %v with an error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			if (got == nil) != (tt.in.WeightGrams == nil) {
				t.Errorf("package = %v for input %+v", got, tt.in)
			}
		})
	}
}

func TestParsePackage_ListsEveryBadField(t *testing.T) {
	t.Parallel()

	_, err := ParsePackage(PackageInput{ptr(0), ptr(0), ptr(201), ptr(30)}, "kit.package")
	got := fieldMessages(t, err)
	for _, f := range []string{"kit.package.weightGrams", "kit.package.heightCm", "kit.package.widthCm"} {
		if got[f] == "" {
			t.Errorf("no error on %s: %v", f, got)
		}
	}
	if got["kit.package.lengthCm"] != "" {
		t.Errorf("length is valid but got %q", got["kit.package.lengthCm"])
	}
}

func TestRestorePackage(t *testing.T) {
	t.Parallel()

	p, err := RestorePackage(500, 10, 20, 30)
	if err != nil || p.WeightGrams() != 500 || p.HeightCm() != 10 || p.WidthCm() != 20 || p.LengthCm() != 30 || p.IsZero() {
		t.Fatalf("RestorePackage = %+v, %v", p, err)
	}
	for _, bad := range [][4]int{{0, 1, 1, 1}, {1, 0, 1, 1}, {1, 1, 201, 1}, {1, 1, 1, -1}, {MaxWeightGrams + 1, 1, 1, 1}} {
		if _, err := RestorePackage(bad[0], bad[1], bad[2], bad[3]); !errors.Is(err, ErrInvalidPackage) || !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("RestorePackage(%v) = %v, want ErrInvalidPackage", bad, err)
		}
	}
	if !(Package{}).IsZero() {
		t.Error("the zero Package is not zero")
	}
}

// FuzzParsePackage checks that a package that parses always restores, and
// that any other input is a validation error and never a panic.
func FuzzParsePackage(f *testing.F) {
	f.Add(500, 10, 20, 30)
	f.Add(0, -1, 201, 100000)
	f.Fuzz(func(t *testing.T, w, h, wd, l int) {
		p, err := ParsePackage(PackageInput{&w, &h, &wd, &l}, "p")
		if err != nil {
			if !errors.Is(err, shared.ErrInvalid) {
				t.Fatalf("error %v is not a validation error", err)
			}
			return
		}
		if _, err := RestorePackage(p.WeightGrams(), p.HeightCm(), p.WidthCm(), p.LengthCm()); err != nil {
			t.Fatalf("a parsed package does not restore: %v", err)
		}
	})
}
