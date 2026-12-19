package llm

import (
	"sort"
	"testing"
)

func TestDispatcherListsReturnStableOrder(t *testing.T) {
	d := NewDispatcher(nil)
	providers := d.GetProviderList()
	if !sort.SliceIsSorted(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name }) {
		t.Fatalf("providers are not sorted by name")
	}
	routes := d.GetAllRoutes()
	if !sort.SliceIsSorted(routes, func(i, j int) bool { return routes[i].Scenario < routes[j].Scenario }) {
		t.Fatalf("routes are not sorted by scenario")
	}
	for i := 0; i < 20; i++ {
		if got := d.GetAllRoutes(); len(got) != len(routes) || (len(got) > 0 && got[0].Scenario != routes[0].Scenario) {
			t.Fatalf("routes order changed between calls")
		}
	}
}
