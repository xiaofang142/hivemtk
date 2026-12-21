package repository_test

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainVisibleRevisionBoundaries(t *testing.T) {
	testCases := []struct {
		name        string
		current     uint
		substantive uint
		want        uint
	}{
		{name: "substantive unset", current: 3, substantive: 0, want: 3},
		{name: "non-substantive revision", current: 2, substantive: 1, want: 1},
		{name: "substantive equals current", current: 3, substantive: 3, want: 3},
		{name: "substantive beyond current", current: 2, substantive: 5, want: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := repository.SupplyChainVisibleRevision(testCase.current, testCase.substantive); got != testCase.want {
				t.Fatalf("visible revision=%d want=%d", got, testCase.want)
			}
			item := model.SupplyChainItem{CurrentRevision: testCase.current, SubstantiveRevision: testCase.substantive}
			if got := repository.SupplyChainItemVisibleRevision(item); got != testCase.want {
				t.Fatalf("item visible revision=%d want=%d", got, testCase.want)
			}
		})
	}
}
