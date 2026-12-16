package llm

import "testing"

func TestNewLogEntryBillingSource(t *testing.T) {
	tests := []struct {
		name     string
		provider *ProviderConfig
		want     string
	}{
		{name: "platform provider", provider: &ProviderConfig{Name: "platform-sensenova-t18", Source: LLMProviderSourcePlatform}, want: LLMProviderSourcePlatform},
		{name: "self provider", provider: &ProviderConfig{Name: "merchant-sensenova-t18", Source: LLMProviderSourceSelf}, want: LLMProviderSourceSelf},
		{name: "default provider", provider: &ProviderConfig{Name: "default"}, want: LLMProviderSourceSelf},
		{name: "nil provider", provider: nil, want: LLMProviderSourceSelf},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := NewLogEntry(ScenarioFriendlyChat, tt.provider, "m", 1, 1, 2, 0, 1, true, "", false, false, "", "ok", SourceDispatch)
			if entry.BillingSource != tt.want {
				t.Fatalf("billing source = %q, want %q", entry.BillingSource, tt.want)
			}
		})
	}
}
