package service

import (
	"os"
	"regexp"
	"testing"
)

// TestRefluxEventTenantStatic 静态钉住：低置信回流入队时必须把请求 ctx 的租户
// 抄进 Event（异步消费端拿不到请求 ctx）。
func TestRefluxEventTenantStatic(t *testing.T) {
	src, err := os.ReadFile("smart_cs_orchestrator.go")
	if err != nil {
		t.Fatalf("read smart_cs_orchestrator.go: %v", err)
	}
	emit := regexp.MustCompile(`refluxCollector\.Emit\(reflux\.Event\{[\s\S]*?\n\s*\}\)`).FindString(string(src))
	if emit == "" {
		t.Fatal("未找到 refluxCollector.Emit(reflux.Event{...}) 调用点")
	}
	if !regexp.MustCompile(`TenantID:\s+tenant\.WriteTenantID\(ctx\)`).MatchString(emit) {
		t.Errorf("Emit 的 Event 必须带请求 ctx 租户，实际：\n%s", emit)
	}
}
