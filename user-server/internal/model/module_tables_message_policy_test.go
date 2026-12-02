package model

import "testing"

func TestAccountMessagePolicyTables_ModuleOwnership(t *testing.T) {
	for table, owner := range map[string]string{
		"platform_channel_accounts": "core",
		"lead_analysis_scopes":      "customer",
		"lead_analysis_receipts":    "customer",
		"lead_analysis_cycles":      "customer",
		"lead_analysis_effects":     "customer",
	} {
		t.Run(table, func(t *testing.T) {
			if actual := OwnerOfTable(table); actual != owner {
				t.Fatalf("table %s: expected owner %s, got %q", table, owner, actual)
			}
		})
	}
}
