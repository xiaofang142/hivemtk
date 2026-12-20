package app

import (
	"context"
	"os"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

func TestParseSupplyChainWorkerTenantIDs(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    []uint
		wantErr bool
	}{
		{name: "single tenant", value: "18", want: []uint{18}},
		{name: "multiple tenants sorted and deduplicated", value: "27,18,27,2", want: []uint{2, 18, 27}},
		{name: "maximum uint32 tenant", value: "4294967295", want: []uint{4294967295}},
		{name: "empty scope", value: "", wantErr: true},
		{name: "empty token", value: "18,,27", wantErr: true},
		{name: "whitespace", value: "18, 27", wantErr: true},
		{name: "sign", value: "+18", wantErr: true},
		{name: "zero", value: "0", wantErr: true},
		{name: "uint32 overflow", value: "4294967296", wantErr: true},
		{name: "wildcard", value: "*", wantErr: true},
		{name: "non-decimal", value: "18a", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseSupplyChainWorkerTenantIDs(test.value)
			if (err != nil) != test.wantErr {
				t.Fatalf("parseSupplyChainWorkerTenantIDs(%q) error = %v, wantErr %t", test.value, err, test.wantErr)
			}
			if test.wantErr {
				return
			}
			if len(got) != len(test.want) {
				t.Fatalf("parseSupplyChainWorkerTenantIDs(%q) = %v, want %v", test.value, got, test.want)
			}
			for index, tenantID := range got {
				if tenantID != test.want[index] {
					t.Fatalf("parseSupplyChainWorkerTenantIDs(%q) = %v, want %v", test.value, got, test.want)
				}
			}
		})
	}
}

func TestSupplyChainWorkerRuntime_DisabledByDefault(t *testing.T) {
	t.Setenv("SUPPLY_CHAIN_EXTRACTION_ENABLED", "")
	t.Setenv("SUPPLY_CHAIN_EXTRACTION_MODEL_VERSION", "")
	t.Setenv("SUPPLY_CHAIN_MATCH_ENABLED", "")
	t.Setenv("SUPPLY_CHAIN_OUTBOX_ENABLED", "")
	t.Setenv("SUPPLY_CHAIN_WORKER_TENANT_IDS", "")
	if config := supplyChainWorkerRuntimeConfigFromEnv(); config.enabled || config.start || len(config.tenantIDs) != 0 {
		t.Fatalf("default worker config = %+v, want disabled", config)
	}
	if runtime := InitSupplyChainWorkerRuntime(nil); runtime != nil {
		t.Fatal("missing database must not start supply-chain worker runtime")
	}
	StopSupplyChainWorkerRuntime(nil)
}

func TestSupplyChainWorkerRuntimeConfig_FailsClosedWithoutTenantScope(t *testing.T) {
	tests := []struct {
		name              string
		extractionEnabled string
		matchEnabled      string
		outboxEnabled     string
		tenantIDs         string
		wantEnabled       bool
		wantTenantIDs     []uint
	}{
		{name: "all workers disabled ignores invalid scope", tenantIDs: "*"},
		{name: "extraction requires scope", extractionEnabled: "true", wantEnabled: true},
		{name: "match requires scope", matchEnabled: "true", wantEnabled: true},
		{name: "outbox requires scope", outboxEnabled: "true", wantEnabled: true},
		{name: "invalid scope disables enabled workers", matchEnabled: "true", tenantIDs: "18,*", wantEnabled: true},
		{name: "valid scope keeps enabled workers", outboxEnabled: "true", tenantIDs: "18", wantEnabled: true, wantTenantIDs: []uint{18}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("SUPPLY_CHAIN_EXTRACTION_ENABLED", test.extractionEnabled)
			t.Setenv("SUPPLY_CHAIN_MATCH_ENABLED", test.matchEnabled)
			t.Setenv("SUPPLY_CHAIN_OUTBOX_ENABLED", test.outboxEnabled)
			t.Setenv("SUPPLY_CHAIN_WORKER_TENANT_IDS", test.tenantIDs)
			config := supplyChainWorkerConfigFromValues(
				supplyChainWorkerEnvEnabled(test.extractionEnabled),
				supplyChainWorkerEnvEnabled(test.matchEnabled),
				supplyChainWorkerEnvEnabled(test.outboxEnabled),
				test.tenantIDs,
			)
			if config.enabled != test.wantEnabled {
				t.Fatalf("enabled = %t, want %t", config.enabled, test.wantEnabled)
			}
			if config.start != (test.wantEnabled && len(test.wantTenantIDs) > 0) {
				t.Fatalf("start = %t, want %t", config.start, test.wantEnabled && len(test.wantTenantIDs) > 0)
			}
			if len(config.tenantIDs) != len(test.wantTenantIDs) {
				t.Fatalf("tenantIDs = %v, want %v", config.tenantIDs, test.wantTenantIDs)
			}
			for index, tenantID := range config.tenantIDs {
				if tenantID != test.wantTenantIDs[index] {
					t.Fatalf("tenantIDs = %v, want %v", config.tenantIDs, test.wantTenantIDs)
				}
			}
		})
	}
}

func TestSupplyChainWorkerRuntimeConfig_AcceptsExtractionEnabledSpelling(t *testing.T) {
	t.Setenv("SUPPLY_CHAIN_EXTRACTION_ENABLED", " Enabled ")
	t.Setenv("SUPPLY_CHAIN_MATCH_ENABLED", "")
	t.Setenv("SUPPLY_CHAIN_OUTBOX_ENABLED", "")
	t.Setenv("SUPPLY_CHAIN_WORKER_TENANT_IDS", "18")

	config := supplyChainWorkerRuntimeConfigFromEnv()
	if !config.enabled || !config.start || len(config.tenantIDs) != 1 || config.tenantIDs[0] != 18 {
		t.Fatalf("worker config = %+v, want extraction enabled for tenant 18", config)
	}
}

func TestSupplyChainWorkerRuntime_RunOnceUsesOnlyAllowlistedTenantCycles(t *testing.T) {
	configuredTenantIDs, err := parseSupplyChainWorkerTenantIDs("27,18,27,2")
	if err != nil {
		t.Fatal(err)
	}
	var processedTenantIDs []uint
	runtime := &SupplyChainWorkerRuntime{tenantIDs: configuredTenantIDs}
	runtime.runTenantCycle = func(ctx context.Context, tenantID uint) {
		contextTenantID, ok := tenant.FromContext(ctx)
		if !ok || contextTenantID != tenantID {
			t.Fatalf("tenant context = %d, present=%t; want tenant %d", contextTenantID, ok, tenantID)
		}
		processedTenantIDs = append(processedTenantIDs, contextTenantID)
	}
	runtime.runOnce(context.Background())

	if len(processedTenantIDs) != len(configuredTenantIDs) {
		t.Fatalf("worker cycles = %v, want only configured tenants %v", processedTenantIDs, configuredTenantIDs)
	}
	for index, tenantID := range processedTenantIDs {
		if tenantID != configuredTenantIDs[index] {
			t.Fatalf("worker cycles = %v, want only configured tenants %v", processedTenantIDs, configuredTenantIDs)
		}
	}
}

func TestSupplyChainWorkerRuntime_IsWiredWithMainAndDefaultOff(t *testing.T) {
	mainSource, err := os.ReadFile("../../cmd/api/main.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(mainSource)
	setup := strings.Index(body, "router.Setup(r, db.GetDB())")
	init := strings.Index(body, "app.InitSupplyChainWorkerRuntime(")
	stop := strings.Index(body, "app.StopSupplyChainWorkerRuntime(")
	if setup < 0 || init <= setup || stop <= init {
		t.Fatal("supply-chain workers must start after router setup and register shutdown")
	}
	workerSource, err := os.ReadFile("supply_chain_worker_wiring.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(workerSource), "SUPPLY_CHAIN_MATCH_ENABLED") || !strings.Contains(string(workerSource), "SUPPLY_CHAIN_OUTBOX_ENABLED") {
		t.Fatal("match and outbox workers must remain explicitly gated")
	}
	gate := strings.Index(string(workerSource), "if outboxEnabled {")
	dispatcher := strings.Index(string(workerSource), "NewSupplyChainOutboxDispatcher(")
	if gate < 0 || dispatcher <= gate {
		t.Fatal("outbox worker must not be enabled unconditionally")
	}
	if !strings.Contains(string(workerSource), "SUPPLY_CHAIN_OUTBOX_SEND_ENABLED") {
		t.Fatal("production notification sender must remain explicitly gated")
	}
}

func TestSupplyChainOutboxSenderConfigFromEnv_DefaultClosedAndAllowlisted(t *testing.T) {
	t.Setenv("SUPPLY_CHAIN_OUTBOX_SEND_ENABLED", "")
	t.Setenv("SUPPLY_CHAIN_OUTBOX_CHANNELS", "wecom,in_app")
	if config := supplyChainOutboxSenderConfigFromEnv(nil); config.Enabled || config.Transport != nil {
		t.Fatal("outbox sender must default closed without explicit enable flag")
	}
	t.Setenv("SUPPLY_CHAIN_OUTBOX_SEND_ENABLED", "true")
	t.Setenv("SUPPLY_CHAIN_OUTBOX_CHANNELS", "unsupported, ")
	if config := supplyChainOutboxSenderConfigFromEnv(nil); config.Enabled || config.Transport != nil {
		t.Fatal("outbox sender must stay closed without supported allowlisted channels")
	}
	t.Setenv("SUPPLY_CHAIN_OUTBOX_CHANNELS", "in_app,unsupported")
	config := supplyChainOutboxSenderConfigFromEnv(nil)
	if !config.Enabled || config.Transport == nil || !config.Channels[service.SupplyChainNotificationChannelInApp] || config.Channels[service.SupplyChainNotificationTemplateChannel("unsupported")] {
		t.Fatalf("expected only allowlisted supported channel enabled, config=%+v", config)
	}
}
