package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/agent/tooluse"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestDiscoveredToolDistinguishesBusinessFailureFromDisconnect(t *testing.T) {
	withTestTransport(t)
	upstream := tooluse.NewToolRegistry()
	upstream.MustRegister(&mockTool{name: "find-lead", executeFn: func(context.Context, map[string]any) (tooluse.ToolResult, error) {
		return tooluse.ToolResult{}, errors.New("missing criteria " + strings.Repeat("x", 400) + "hidden tail")
	}})
	server := httptest.NewServer(NewHTTPHandler(upstream))
	t.Cleanup(server.Close)
	registry := tooluse.NewToolRegistry()
	registered, err := DiscoverAndRegister(t.Context(), ClientConfig{Name: "Lead-Index", Endpoint: server.URL}, registry)
	if err != nil || registered != 1 {
		t.Fatalf("发现工具数 %d，错误 %v", registered, err)
	}
	tool, err := registry.Get("mcp_lead_index_find_lead")
	if err != nil {
		t.Fatal(err)
	}
	result, err := tool.Execute(t.Context(), nil)
	if err != nil || result.Success || !strings.Contains(result.Error, "missing criteria") || strings.Contains(result.Error, "hidden tail") {
		t.Fatalf("工具业务失败应保留原因并截断长消息，结果 %+v，错误 %v", result, err)
	}
	server.Close()
	result, err = tool.Execute(t.Context(), nil)
	if err == nil || result.Success || result.Error == "" {
		t.Fatalf("连接中断应返回调用错误，结果 %+v，错误 %v", result, err)
	}
}

func TestFailedToolListingDoesNotReplaceExistingTool(t *testing.T) {
	withTestTransport(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(HeaderMcpSessionID) == "listing" {
			_, _ = w.Write([]byte("invalid tool list"))
			return
		}
		w.Header().Set(HeaderMcpSessionID, "listing")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05"}}`))
	}))
	t.Cleanup(server.Close)
	registry := tooluse.NewToolRegistry()
	existing := &mockTool{name: "mcp_index_lookup"}
	registry.MustRegister(existing)
	registered, err := DiscoverAndRegister(t.Context(), ClientConfig{Name: "index", Endpoint: server.URL}, registry)
	if err == nil || registered != 0 || !strings.Contains(err.Error(), "JSON-RPC") {
		t.Fatalf("错误工具列表不应注册，数量 %d，错误 %v", registered, err)
	}
	if current, err := registry.Get(existing.Name()); err != nil || current != existing {
		t.Fatalf("重新发现失败后原工具不可用，错误 %v", err)
	}
}

func TestMCPHTTPHandlerRejectsNonPostRequests(t *testing.T) {
	response := httptest.NewRecorder()
	NewHTTPHandler(tooluse.NewToolRegistry()).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if response.Code != http.StatusMethodNotAllowed || response.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("状态 %d，允许方法 %q", response.Code, response.Header().Get("Allow"))
	}
}

func TestConfiguredServersIsolateUnavailableEndpointAndPersistSyncResult(t *testing.T) {
	withTestTransport(t)
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(broken.Close)
	healthy := fakeMCPServer(t, 0)
	t.Cleanup(healthy.Close)
	ctx := tenant.WithTenantID(t.Context(), 1)
	db := testutil.NewTestDB(t, &model.MCPServer{}, &model.AIToolConfig{})
	rows := []model.MCPServer{
		{TenantID: 1, Name: "offline", Endpoint: broken.URL, Enabled: true},
		{TenantID: 1, Name: "healthy", Endpoint: healthy.URL, Enabled: true},
	}
	if err := db.WithContext(ctx).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	registry := tooluse.NewToolRegistry()
	authority := repository.NewToolRuntimeRepositoryWithDB(db)
	servers, tools := LoadConfiguredServers(ctx, db, registry, authority)
	if servers != 1 || tools != 1 {
		t.Fatalf("可用服务 %d，工具 %d", servers, tools)
	}
	if _, err := registry.Get("mcp_healthy_fs_read"); err != nil {
		t.Fatal(err)
	}
	var synced []model.MCPServer
	if err := db.WithContext(ctx).Order("id").Find(&synced).Error; err != nil || len(synced) != 2 {
		t.Fatalf("同步记录 %d，错误 %v", len(synced), err)
	}
	if synced[0].LastStatus != "error" || synced[0].LastError == "" || synced[0].ToolCount != 0 || synced[0].LastSyncedAt == nil {
		t.Fatal("不可用服务缺少失败记录")
	}
	if synced[1].LastStatus != "ok" || synced[1].LastError != "" || synced[1].ToolCount != 1 || synced[1].LastSyncedAt == nil {
		t.Fatal("可用服务同步记录不完整")
	}
}
