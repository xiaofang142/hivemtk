package app

import (
	"os"
	"strings"
	"testing"

	"hivemtk-user/internal/service"
)

func TestSupplyChainWorkerRuntime_DisabledByDefault(t *testing.T) {
	t.Setenv("SUPPLY_CHAIN_EXTRACTION_ENABLED", "")
	t.Setenv("SUPPLY_CHAIN_EXTRACTION_MODEL_VERSION", "")
	t.Setenv("SUPPLY_CHAIN_MATCH_ENABLED", "")
	t.Setenv("SUPPLY_CHAIN_OUTBOX_ENABLED", "")
	if runtime := InitSupplyChainWorkerRuntime(nil); runtime != nil {
		t.Fatal("missing database must not start supply-chain worker runtime")
	}
	StopSupplyChainWorkerRuntime(nil)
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
