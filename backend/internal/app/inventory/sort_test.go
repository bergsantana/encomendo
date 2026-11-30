package inventory

import (
	"slices"
	"testing"
)

func TestSortViews_OrdersNamesAndChoicesInPtBR(t *testing.T) {
	t.Parallel()
	view := func(name string, labels ...string) StockItemView {
		v := StockItemView{Name: name}
		for _, l := range labels {
			v.Choices = append(v.Choices, ChoiceView{Label: l})
		}
		return v
	}
	views := []StockItemView{
		view("Zebra"), view("Água", "G"), view("água", "M"), view("Ágata"), view("Água", "Á"), view("abacaxi"), view("Água"),
	}
	sortViews(views, func(v StockItemView) StockItemView { return v })
	var got []string
	for _, v := range views {
		label := v.Name
		for _, c := range v.Choices {
			label += "/" + c.Label
		}
		got = append(got, label)
	}
	want := []string{"abacaxi", "Ágata", "água/M", "Água", "Água/Á", "Água/G", "Zebra"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}
