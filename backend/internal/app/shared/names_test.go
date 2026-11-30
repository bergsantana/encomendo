package shared_test

import (
	"slices"
	"sync"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
)

func TestComparePtBR_OrdersPortugueseNames(t *testing.T) {
	t.Parallel()
	want := []string{"abacaxi", "Ágata", "Água", "ana", "Ana", "Ângela", "avião", "Beto", "café", "Café", "Çedilha", "item 10", "item 2", "Zé", "zebra", "Zebra"}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, appshared.ComparePtBR)
	if !slices.Equal(got, want) {
		t.Errorf("sorted = %q, want %q", got, want)
	}
}

func TestComparePtBR_TiesOnlyOnIdenticalText(t *testing.T) {
	t.Parallel()
	if appshared.ComparePtBR("Ana", "Ana") != 0 {
		t.Error("identical names must tie")
	}
	if appshared.ComparePtBR("ana", "Ana") == 0 {
		t.Error("names that differ in case must not tie, so (name, id) is a strict order")
	}
}

func TestComparePtBR_IsSafeForConcurrentUse(t *testing.T) {
	t.Parallel()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				if appshared.ComparePtBR("Água", "Zebra") >= 0 {
					t.Error("Água must sort before Zebra")
					return
				}
			}
		}()
	}
	wg.Wait()
}
