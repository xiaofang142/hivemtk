package main

import (
	"strings"
	"testing"

	"hivemtk-user/internal/secrets"
)

// TestEncodeProviderAPIKeyEncryptsAtRest（F-S113-04）geo-run 写入 llm_providers 的
// API Key 必须是 enc:v1 密文，且已有密文输入保持原样（重跑幂等）；MASTER_KEY 缺失时
// 必须拒绝写入，绝不能退回明文——明文会覆盖服务写路径产出的密文，并随备份、副本与
// GORM SQL 日志扩散。
func TestEncodeProviderAPIKeyEncryptsAtRest(t *testing.T) {
	secrets.ResetForTest()
	t.Cleanup(secrets.ResetForTest)
	t.Setenv("MASTER_KEY", strings.Repeat("k", 32))
	if err := secrets.InitFromEnv(); err != nil {
		t.Fatalf("secrets.InitFromEnv: %v", err)
	}

	stored, err := encodeProviderAPIKey("sk-deepseek-plain")
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}
	if !secrets.IsCiphertextFormat(stored) {
		t.Fatalf("落库值必须是 enc:v1 密文，实际 %q", stored)
	}
	if strings.Contains(stored, "sk-deepseek-plain") {
		t.Fatal("密文不得包含明文片段")
	}
	plain, err := secrets.DecryptString(stored)
	if err != nil {
		t.Fatalf("解密落库值失败: %v", err)
	}
	if plain != "sk-deepseek-plain" {
		t.Fatalf("解密结果 = %q，期望原始明文", plain)
	}

	// 已加密输入（例如从密钥管理注入密文）原样保留，不得二次加密。
	again, err := encodeProviderAPIKey(stored)
	if err != nil {
		t.Fatalf("已加密输入不应失败: %v", err)
	}
	if again != stored {
		t.Fatalf("已加密输入被改写: %q -> %q", stored, again)
	}

	// 空值不是合法 provider key（调用方本来就跳过空 env）。
	if _, err := encodeProviderAPIKey(""); err == nil {
		t.Fatal("空 API Key 应返回错误")
	}

	// MASTER_KEY 缺失：拒绝写入明文。
	secrets.ResetForTest()
	t.Setenv("MASTER_KEY", "")
	if _, err := encodeProviderAPIKey("sk-plain"); err == nil {
		t.Fatal("MASTER_KEY 缺失时必须拒绝写入，不得明文落库")
	}
}
