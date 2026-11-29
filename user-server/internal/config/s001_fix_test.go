package config

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"
)

// ---------- F-S001-09：结构校验 ----------

func validAppConfigForTest() AppConfig {
	return AppConfig{
		Database: DatabaseConfig{
			Type: DBTypePostgres,
			Postgres: PostgresConfig{
				Host: "127.0.0.1", Port: 8202, User: "admin", DBName: "user_db", SSLMode: "disable",
			},
		},
		VectorDatabase: VectorDatabaseConfig{PGVector: PGVectorConfig{Table: "knowledge_embeddings", Dimension: 1024}},
		Inference:      DefaultInferenceConfig(),
	}
}

func TestAppConfigValidate(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("HIVEMTK_ENV", "")
	t.Setenv("GIN_MODE", "release")

	cases := []struct {
		name    string
		mutate  func(*AppConfig)
		wantSub string
	}{
		{name: "valid", mutate: func(*AppConfig) {}},
		{name: "missing database section", mutate: func(c *AppConfig) { c.Database = DatabaseConfig{} }, wantSub: "database.postgres.host"},
		{name: "port zero", mutate: func(c *AppConfig) { c.Database.Postgres.Port = 0 }, wantSub: "1..65535"},
		{name: "port too large", mutate: func(c *AppConfig) { c.Database.Postgres.Port = 70000 }, wantSub: "1..65535"},
		{name: "empty dbname", mutate: func(c *AppConfig) { c.Database.Postgres.DBName = "" }, wantSub: "dbname"},
		{name: "bad sslmode", mutate: func(c *AppConfig) { c.Database.Postgres.SSLMode = "kinda" }, wantSub: "sslmode"},
		{name: "negative pool", mutate: func(c *AppConfig) { c.Database.Pool.MaxOpenConns = -1 }, wantSub: "不能为负"},
		{name: "unknown inference mode", mutate: func(c *AppConfig) { c.Inference.Embedding.Mode = "bogus" }, wantSub: "mode="},
		{name: "dimension mismatch", mutate: func(c *AppConfig) { c.VectorDatabase.PGVector.Dimension = 768 }, wantSub: "不一致"},
		{name: "negative temperature", mutate: func(c *AppConfig) { c.Inference.LLM.Temperature = -0.1 }, wantSub: "temperature"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validAppConfigForTest()
			tc.mutate(&cfg)
			err := cfg.Validate()
			if tc.wantSub == "" {
				if err != nil {
					t.Fatalf("valid config rejected: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q does not contain %q", err, tc.wantSub)
			}
		})
	}
}

// ---------- F-S001-07：明文密钥卫生 ----------

func TestValidateRejectsPlaintextSecretsOutsideDevelopment(t *testing.T) {
	t.Setenv("GIN_MODE", "release")
	t.Setenv("HIVEMTK_ENV", "")
	t.Setenv("APP_ENV", "production")

	cfg := validAppConfigForTest()
	const leak = "SUPERSECRETVALUE-123"
	cfg.Database.Postgres.Password = leak
	cfg.Inference.LLM.APIKey = leak
	cfg.Inference.LLM.CloudProviders = []InferenceCloudProviderConfig{{Name: "p", APIKey: leak}}

	err := cfg.Validate()
	if err == nil {
		t.Fatal("production config with plaintext secrets must fail validation")
	}
	for _, field := range []string{"database.postgres.password", "inference.llm.api_key", "cloud_providers[0].api_key"} {
		if !strings.Contains(err.Error(), field) {
			t.Errorf("error does not name field %s: %v", field, err)
		}
	}
	if strings.Contains(err.Error(), leak) {
		t.Fatal("validation error leaked the secret value")
	}

	t.Setenv("APP_ENV", "development")
	if err := cfg.Validate(); err != nil {
		t.Fatalf("development must only warn, got error: %v", err)
	}
	if got := len(cfg.plaintextSecretFields()); got != 3 {
		t.Fatalf("plaintextSecretFields()=%d, want 3", got)
	}
}

// ---------- F-S001-05：平台 secret 最小长度 ----------

func TestValidatePlatformSecret(t *testing.T) {
	t.Setenv("GIN_MODE", "release")
	cases := []struct {
		name    string
		secret  string
		appEnv  string
		wantErr bool
	}{
		{name: "empty", secret: "", wantErr: true},
		{name: "whitespace only", secret: "   ", wantErr: true},
		{name: "1 byte production", secret: "x", appEnv: "production", wantErr: true},
		{name: "31 byte production", secret: strings.Repeat("a", 31), appEnv: "production", wantErr: true},
		{name: "32 byte production", secret: strings.Repeat("a", 32), appEnv: "production"},
		{name: "31 byte development", secret: strings.Repeat("a", 31), appEnv: "development"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_ENV", tc.appEnv)
			t.Setenv("HIVEMTK_ENV", "")
			err := validatePlatformSecret(tc.secret)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validatePlatformSecret(len=%d, env=%q) err=%v, wantErr=%v", len(tc.secret), tc.appEnv, err, tc.wantErr)
			}
		})
	}
}

func TestLoadPlatformRejectsWeakSecretInProduction(t *testing.T) {
	t.Setenv("PLATFORM_ENABLED", "true")
	t.Setenv("PLATFORM_CONFIG_PATH", "")
	t.Setenv("PLATFORM_API_HOST", "")
	t.Setenv("PLATFORM_API_URL", "")
	t.Setenv("APP_ENV", "production")
	t.Setenv("HIVEMTK_ENV", "")
	t.Setenv("GIN_MODE", "release")
	withEmptyPlatformHostProvider(t)
	PlatformCfg = nil
	t.Cleanup(func() { PlatformCfg = nil })

	p := filepath.Join(t.TempDir(), "platform.yaml")
	if err := os.WriteFile(p, []byte("api_url: http://127.0.0.1:8205\nsecret: short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := LoadPlatform(p); err == nil {
		t.Fatal("production 下 5 字节 secret 必须报错")
	}
	if PlatformCfg != nil {
		t.Fatal("弱 secret 错误路径不得装配 PlatformCfg")
	}
}

// ---------- F-S001-06：WS origin 加载器与主配置同一条搜索链 ----------

func TestLoadAllowedWSOriginsUsesSharedSearchAndDefaultSyntax(t *testing.T) {
	t.Setenv("ALLOWED_WS_ORIGINS", "")
	// 必须真正 unset：expandEnvWithDefault 用 LookupEnv，空串也会顶掉默认值。
	old, had := os.LookupEnv("WS_TEST_ORIGIN")
	if err := os.Unsetenv("WS_TEST_ORIGIN"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("WS_TEST_ORIGIN", old)
		} else {
			_ = os.Unsetenv("WS_TEST_ORIGIN")
		}
	})
	t.Cleanup(ReloadAllowedWSOrigins)
	ReloadAllowedWSOrigins()

	root := t.TempDir()
	body := "platform:\n  allowed_ws_origins:\n    - \"${WS_TEST_ORIGIN:https://default.example}\"\n"
	if err := os.WriteFile(filepath.Join(root, "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "sub")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(child)

	got := GetAllowedWSOrigins()
	if len(got) != 1 || got[0] != "https://default.example" {
		t.Fatalf("parent-dir config + ${VAR:default} not honored: %v", got)
	}

	t.Setenv("WS_TEST_ORIGIN", "https://env.example")
	ReloadAllowedWSOrigins()
	if got := GetAllowedWSOrigins(); len(got) != 1 || got[0] != "https://env.example" {
		t.Fatalf("env override not honored: %v", got)
	}
}

// ---------- F-S001-13：替换代理 Transport 时关闭旧空闲连接 ----------

type closeNotifyConn struct {
	net.Conn
	once   sync.Once
	closed chan<- struct{}
}

func (c *closeNotifyConn) Close() error {
	c.once.Do(func() { c.closed <- struct{}{} })
	return c.Conn.Close()
}

func TestGetProxyTransportClosesReplacedTransport(t *testing.T) {
	prev := GetAppConfig()
	SetAppConfig(&AppConfig{})
	t.Cleanup(func() {
		SetAppConfig(&prev)
		proxyTransportMu.Lock()
		proxyTransport, proxyTransportKey = nil, ""
		proxyTransportMu.Unlock()
	})
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(k, "")
	}

	closed := make(chan struct{}, 1)
	clientConn, serverConn := net.Pipe()
	tr := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return &closeNotifyConn{Conn: clientConn, closed: closed}, nil
	}}
	proxyTransportMu.Lock()
	proxyTransport, proxyTransportKey = tr, "stale-test-transport"
	proxyTransportMu.Unlock()

	go func() {
		br := bufio.NewReader(serverConn)
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			if line == "\r\n" {
				break
			}
		}
		_, _ = io.WriteString(serverConn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	}()

	req, err := http.NewRequest(http.MethodGet, "http://example.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	_ = GetProxyTransport() // 分支键不同 ⇒ 必须替换并关闭旧实例的空闲连接
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("旧 Transport 的空闲连接未被关闭（CloseIdleConnections 未调用）")
	}
}

// ---------- F-S001-13：非法布尔 env 必须告警 ----------

func TestGetAdminConfigWarnsOnInvalidBoolEnv(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "admin-warn.log")
	logger.InitLogger(logger.LoggingConfig{Level: "warn", Format: "json", Output: "file", File: logPath})
	t.Cleanup(func() { logger.InitLogger(logger.DefaultConfig()) })

	clearEnv()
	t.Cleanup(clearEnv)
	t.Setenv("AUTO_LOGIN_ENABLED", "notabool")

	cfg := GetAdminConfig()
	if cfg.AutoLogin.Enabled {
		t.Fatal("invalid bool must not enable AutoLogin")
	}
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if !strings.Contains(string(b), "AUTO_LOGIN_ENABLED") || !strings.Contains(string(b), "notabool") {
		t.Fatalf("warning not logged, got: %s", string(b))
	}
}
