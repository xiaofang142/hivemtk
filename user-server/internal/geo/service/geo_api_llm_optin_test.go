package service_test

import (
	"sync"
	"testing"
)

func TestGeoAPIRequireLLM_RequiresExplicitOptIn(t *testing.T) {
	previousAvailable := llmAvailable
	llmProbeOnce = sync.Once{}
	llmProbeOnce.Do(func() {})
	llmAvailable = true
	t.Cleanup(func() {
		llmAvailable = previousAvailable
		llmProbeOnce = sync.Once{}
	})

	for _, testCase := range []struct {
		name     string
		optIn    string
		wantSkip bool
	}{
		{name: "empty", wantSkip: true},
		{name: "disabled", optIn: "0", wantSkip: true},
		{name: "boolean", optIn: "true", wantSkip: true},
		{name: "whitespace", optIn: " 1 ", wantSkip: true},
		{name: "explicit", optIn: "1"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("REAL_LLM_GEO_TESTS", testCase.optIn)
			var skipped bool
			t.Run("require", func(t *testing.T) {
				defer func() { skipped = t.Skipped() }()
				requireLLM(t)
			})
			if skipped != testCase.wantSkip {
				t.Fatalf("requireLLM skipped = %v, want %v for opt-in %q", skipped, testCase.wantSkip, testCase.optIn)
			}
		})
	}
}
