package bridge

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/pkg/tenant"
)

func localDeliveryContext(t *testing.T, ctx context.Context, account, msgType, denial string) context.Context {
	return localBridgeDeliveryContext(t, ctx, "douyin_shop", account, msgType, denial)
}

func localBridgeDeliveryContext(t *testing.T, ctx context.Context, product, account, msgType, denial string) context.Context {
	t.Helper()
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		t.Fatal("本地正例必须显式提供普通租户")
	}
	key := capregistry.CellKey{TenantID: tenantID, ShopID: "local-history-shop", Product: product, Region: "CN", Action: "message." + msgType + ".send", Carrier: capregistry.ModeBridge}
	definition, ok := capregistry.FindCellDefinition(key.Product, key.Region, key.Action, key.Carrier)
	if !ok {
		t.Fatalf("本地正例必须使用真实登记格，实际 %+v", key)
	}
	binding := capregistry.SubmissionBinding{Source: capregistry.SubmissionSourceBridge, Platform: key.Product, ResourceID: account, Key: key}
	expires := time.Now().Add(time.Hour)
	evidence := capregistry.CellEvidence{TenantID: key.TenantID, ShopID: key.ShopID, Product: key.Product, Region: key.Region, Action: key.Action, Carrier: key.Carrier, ConnectionState: capregistry.ConnectionReady, Scopes: definition.RequiredScopes, Version: definition.ContractVersion, DocumentationVersion: definition.DocumentationVersion, ExpiresAt: &expires, Evidence: []capregistry.EvidenceRecord{{Kind: capregistry.EvidenceDocumentation}, {Kind: capregistry.EvidenceImplementation}, {Kind: capregistry.EvidenceRuntime}}}
	if denial == "mapping" {
		return ctx
	}
	ctx = capregistry.WithSubmissionBinding(ctx, binding)
	if denial == "evidence" {
		return ctx
	}
	switch denial {
	case "revoked":
		evidence.Revoked = true
	case "expired":
		expired := time.Now().Add(-time.Second)
		evidence.ExpiresAt = &expired
	case "contract":
		evidence.Version = "stale"
	case "documentation":
		evidence.DocumentationVersion = "stale"
	}
	return capregistry.WithCellEvidence(ctx, evidence)
}
