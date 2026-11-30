package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 源码守卫：account_namespace 的字面量必须与 service 包常量一致。
//
// 为什么需要这条：channelbot 与 channelgw 两个包**不能** import service
// （会形成循环依赖），只能写字面量。一旦 service 里改了常量值，那两个包
// 会静默失配 —— 消息落到 shouldTriggerAIForUnifiedIngress 的 legacy
// 混合回落分支，行为取决于「account_id 能否 ParseUint」这种偶然条件。
//
// 所以：能引常量的地方必须引常量（本测试正向检查），
// 不能引的地方必须字面量相同（本测试反向检查）。
func TestSourceGuard_AccountNamespaceConsistency(t *testing.T) {
	// 1) service 包内不得再出现硬编码（应使用 AccountNamespaceChannel 等常量）
	svcFiles, _ := filepath.Glob("*.go")
	for _, f := range svcFiles {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读 %s 失败: %v", f, err)
		}
		body := string(src)
		for _, hard := range []string{
			`"account_namespace": "channel"`,
			`"account_namespace": "platform"`,
			`extra["account_namespace"] = "channel"`,
			`extra["account_namespace"] = "platform"`,
		} {
			if strings.Contains(body, hard) {
				t.Errorf("%s 仍有硬编码 %s：应改用 AccountNamespaceChannel/Platform", f, hard)
			}
		}
	}

	// 2) 无法 import service 的包：字面量必须与常量值一致
	crossPkg := map[string]string{
		"../channelgw/protocol.go": `"account_namespace": "channel"`,
		"../channelbot/qq/qq.go":   `event.Extra["account_namespace"] = "platform"`,
	}
	for rel, want := range crossPkg {
		src, err := os.ReadFile(rel)
		if err != nil {
			t.Errorf("读 %s 失败: %v", rel, err)
			continue
		}
		body := string(src)
		if !strings.Contains(body, want) {
			t.Errorf("%s 的 account_namespace 字面量与 service 常量不一致（期望含 %s）；"+
				"跨包硬编码必须与常量值同步", rel, want)
		}
	}

	// 3) 常量值本身锁定
	if AccountNamespaceChannel != "channel" {
		t.Errorf("AccountNamespaceChannel 值变了（%q），跨包硬编码需要同步修改",
			AccountNamespaceChannel)
	}
	if AccountNamespacePlatform != "platform" {
		t.Errorf("AccountNamespacePlatform 值变了（%q），跨包硬编码需要同步修改",
			AccountNamespacePlatform)
	}
}
