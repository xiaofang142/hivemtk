package config

import (
	"os"
	"path/filepath"
	"testing"
)

// F-S001-03 回归：GetAppConfig 只在首次调用读取 config.yaml，之后命中缓存；
// SetAppConfig(nil) 清缓存后必须重新读取。
func TestGetAppConfigCachesUntilExplicitReset(t *testing.T) {
	SetAppConfig(nil)
	t.Cleanup(func() { SetAppConfig(nil) })

	path := filepath.Join(t.TempDir(), "config.yaml")
	write := func(port string) {
		body := "database:\n  postgres:\n    port: " + port + "\n"
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
	}
	t.Setenv("CONFIG_PATH", path)

	write("8202")
	if got := GetAppConfig().Database.Postgres.Port; got != 8202 {
		t.Fatalf("first load port = %d, want 8202", got)
	}

	// 文件已被改写，但缓存存在 ⇒ 仍返回首次读取的值。
	write("8232")
	if got := GetAppConfig().Database.Postgres.Port; got != 8202 {
		t.Fatalf("second call port = %d, want cached 8202", got)
	}

	// 显式重置后重新读文件。
	SetAppConfig(nil)
	if got := GetAppConfig().Database.Postgres.Port; got != 8232 {
		t.Fatalf("after reset port = %d, want 8232", got)
	}
}
