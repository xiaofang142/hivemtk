package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/secrets"
)

// TestSecretsBootFailurePolicy（F-S113-02）缺 MASTER_KEY 时的启动姿态：
//   - 生产（APP_ENV 未声明或 production）一律拒绝启动，不再提示 GIN_MODE=debug；
//   - 仅显式开发环境允许明文降级；
//   - 但开发环境若同时开着 GIN_MODE=debug 也拒绝——debug 会安装伪造的商户
//     OAuth provider / capability 校验器，并把带参数的 SQL 写进日志，
//     不能拿它当「缺主密钥」的临时开关。
func TestSecretsBootFailurePolicy(t *testing.T) {
	missing := errors.New("secrets: MASTER_KEY is missing or shorter than 32 bytes (got len=0)")
	cases := []struct {
		name     string
		dev      bool
		ginMode  string
		wantFail bool
	}{
		{"生产缺主密钥", false, "release", true},
		{"生产缺主密钥且 GIN_MODE=debug", false, "debug", true},
		{"显式开发环境、release", true, "release", false},
		{"开发环境但 GIN_MODE=debug", true, "debug", true},
		{"开发环境 GIN_MODE 大小写/空白", true, " Debug ", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := secretsBootFailure(missing, tc.dev, tc.ginMode)
			if tc.wantFail && msg == "" {
				t.Fatal("应拒绝启动，实际放行")
			}
			if !tc.wantFail && msg != "" {
				t.Fatalf("应允许显式开发降级，实际拒绝: %s", msg)
			}
			if strings.Contains(msg, "可临时降级") || strings.Contains(msg, "临时降级") {
				t.Fatalf("错误提示仍在推荐降级路径（F-S113-02）: %s", msg)
			}
		})
	}

	// 主密钥正常时任何环境都不应拒绝
	if msg := secretsBootFailure(nil, false, "debug"); msg != "" {
		t.Fatalf("MASTER_KEY 已就绪时不得拒绝启动: %s", msg)
	}
}

// TestSecretsFailClosedWhenOnlyGinModeDebug（F-S113-02 验证命令）：
// 未声明 APP_ENV/HIVEMTK_ENV、仅设置 GIN_MODE=debug 时，IsDevelopmentEnv() 的历史
// 回落仍判为开发姿态，但缺 MASTER_KEY 必须 fail-closed——否则「生产漏配主密钥 +
// 照着旧提示开 debug」会同时打开伪造治理实现与 SQL 参数日志。
func TestSecretsFailClosedWhenOnlyGinModeDebug(t *testing.T) {
	for _, k := range []string{"APP_ENV", "HIVEMTK_ENV"} {
		t.Setenv(k, "")
	}
	t.Setenv("GIN_MODE", "debug")
	if !config.IsDevelopmentEnv() {
		t.Fatal("前置口径失效：未声明 APP_ENV/HIVEMTK_ENV 时 GIN_MODE=debug 应回落为开发姿态")
	}
	msg := secretsBootFailure(secrets.ErrMasterKeyMissing, config.IsDevelopmentEnv(), os.Getenv("GIN_MODE"))
	if msg == "" {
		t.Fatal("仅凭 GIN_MODE=debug 不得放行缺主密钥启动（debug 会禁用治理并泄露 SQL 参数）")
	}
	if !strings.Contains(msg, "GIN_MODE=debug") {
		t.Fatalf("拒绝原因应点名 GIN_MODE=debug 的危险，实际: %s", msg)
	}
}

// TestDatabasePasswordPreflight（F-S113-01）连库前口令预检必须与 db.InitDB 的
// 解析顺序一致：config.yaml password / DB_USER+DB_APP_PASSWORD / POSTGRES_PASSWORD
// 三条来源任一存在即放行，全缺才判缺失（由 requireDatabasePassword 给出清晰 fatal）。
func TestDatabasePasswordPreflight(t *testing.T) {
	for _, k := range []string{"POSTGRES_PASSWORD", "DB_USER", "DB_APP_PASSWORD"} {
		t.Setenv(k, "")
	}
	cfg := config.AppConfig{}

	if !databasePasswordMissing(cfg) {
		t.Fatal("三条来源全空时必须判缺失，否则 db.InitDB 会 panic")
	}
	cfg.Database.Postgres.Password = "from-config"
	if databasePasswordMissing(cfg) {
		t.Fatal("config.yaml 已保留 password 时不应判缺失")
	}
	cfg.Database.Postgres.Password = ""

	t.Setenv("DB_USER", "app")
	if !databasePasswordMissing(cfg) {
		t.Fatal("只设 DB_USER 而未设 DB_APP_PASSWORD 时仍缺口令")
	}
	t.Setenv("DB_APP_PASSWORD", "app-pass")
	if databasePasswordMissing(cfg) {
		t.Fatal("DB_USER+DB_APP_PASSWORD 齐备时不应判缺失")
	}

	t.Setenv("DB_USER", "")
	t.Setenv("DB_APP_PASSWORD", "")
	t.Setenv("POSTGRES_PASSWORD", "super-pass")
	if databasePasswordMissing(cfg) {
		t.Fatal("POSTGRES_PASSWORD 已设置时不应判缺失")
	}
}
