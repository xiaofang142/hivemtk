package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/config"
)

func withCentralReportURL(t *testing.T, url string) {
	t.Helper()
	t.Cleanup(SetCentralReportBaseURLForTest(url))
}

func writeInstallLock(t *testing.T, installID, version string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "install.lock")
	body := fmt.Sprintf(`{"install_id":%q,"install_time":"2026-01-01T00:00:00Z","admin_username":"admin","initialized":true,"version":%q}`, installID, version)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("铺 install.lock 失败: %v", err)
	}
	t.Setenv("INSTALL_LOCK_PATH", path)
}

func TestCentralReportAddressIgnoresPlatformAPIHost(t *testing.T) {
	t.Setenv("PLATFORM_ENABLED", "false")
	t.Setenv("PLATFORM_API_HOST", "http://127.0.0.1:8205")
	t.Setenv("PLATFORM_API_URL", "http://127.0.0.1:9999")

	if got := config.HeartbeatURL(); got != "http://127.0.0.1:8205" {
		t.Fatalf("前置条件不成立：心跳地址应受 PLATFORM_API_HOST 影响，实际 %q", got)
	}
	c := newCentralReportClient()
	if c.baseURL != config.DefaultPlatformAPIURL {
		t.Errorf("上报地址 = %q，应固定为内置中心平台地址 %q", c.baseURL, config.DefaultPlatformAPIURL)
	}
	if c.baseURL == os.Getenv("PLATFORM_API_HOST") || c.baseURL == os.Getenv("PLATFORM_API_URL") {
		t.Errorf("上报地址不得复用 PLATFORM_API_HOST/PLATFORM_API_URL，实际 %q", c.baseURL)
	}
}

func TestReportInstallSendsOnlyRealInstallFields(t *testing.T) {
	received := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/platform/install" {
			t.Errorf("路径 = %q", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		select {
		case received <- string(body):
		default:
		}
		_, _ = w.Write([]byte(`{"code":200,"msg":"安装信息已记录","data":{}}`))
	}))
	defer srv.Close()
	withCentralReportURL(t, srv.URL)
	writeInstallLock(t, "ins-0123456789abcdef0123456789abcdef", "v9.9.9")

	c := newCentralReportClient()
	c.attempts = 1
	if err := c.ReportInstall(context.Background()); err != nil {
		t.Fatalf("ReportInstall: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(<-received), &payload); err != nil {
		t.Fatalf("解析上报体: %v", err)
	}
	if payload["install_id"] != "ins-0123456789abcdef0123456789abcdef" {
		t.Errorf("install_id = %v", payload["install_id"])
	}
	if payload["version"] != "v9.9.9" {
		t.Errorf("version = %v", payload["version"])
	}
	if v, _ := payload["device_fingerprint"].(string); v == "" {
		t.Error("device_fingerprint 不应为空")
	}
	for _, forbidden := range []string{"merchant_name", "contact_email", "contact_phone", "contact_name", "merchant_key", "tenant_code", "client_ip"} {
		if _, ok := payload[forbidden]; ok {
			t.Errorf("安装上报不得携带 %q（安装时刻拿不到商户业务信息，IP 由平台从请求链路采集）", forbidden)
		}
	}
}

func TestReportInstallRetriesThenSucceeds(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":500,"msg":"暂时失败"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":200,"msg":"ok","data":{}}`))
	}))
	defer srv.Close()
	withCentralReportURL(t, srv.URL)
	writeInstallLock(t, "ins-retry", "v1")

	c := newCentralReportClient()
	c.retryDelay = time.Millisecond
	if err := c.ReportInstall(context.Background()); err != nil {
		t.Fatalf("重试后应成功: %v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 3 {
		t.Errorf("请求次数 = %d，期望 3（前两次失败后重试）", got)
	}
}

func TestReportInstallMissingIdentityDoesNotSend(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"code":200}`))
	}))
	defer srv.Close()
	withCentralReportURL(t, srv.URL)
	t.Setenv("INSTALL_LOCK_PATH", filepath.Join(t.TempDir(), "absent.lock"))

	err := newCentralReportClient().ReportInstall(context.Background())
	if err == nil {
		t.Fatal("无安装身份时应返回错误（走重试而非静默成功）")
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Errorf("无安装身份时不得出站，实际 %d 次", got)
	}
}

func TestMerchantIdentityAvailableWithoutPlatformSwitch(t *testing.T) {
	t.Setenv("PLATFORM_ENABLED", "false")
	stateDir := t.TempDir()
	t.Setenv("MERCHANT_STATE_DIR", stateDir)
	withMerchantKey(t)
	SetMerchantKeyForTest("")

	if err := InitMerchantIdentity(); err != nil {
		t.Fatalf("InitMerchantIdentity: %v", err)
	}
	key := GetMerchantKey()
	if key == "" {
		t.Fatal("平台开关关闭时商户身份仍应可得")
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, ".merchant_key"))
	if err != nil {
		t.Fatalf("身份文件未落盘: %v", err)
	}
	if string(raw) != key {
		t.Errorf("落盘身份 %q 与内存 %q 不一致", raw, key)
	}
}

func TestRunInstallReportingBackoffSequence(t *testing.T) {
	networkErr := errors.New("平台不可达")
	cases := []struct {
		name string
		errs []error
		want []time.Duration
	}{
		{
			name: "网络失败指数退避",
			errs: []error{networkErr, networkErr, networkErr, nil},
			want: []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute},
		},
		{
			name: "缺安装身份保持一分钟",
			errs: []error{errInstallIdentityMissing, errInstallIdentityMissing, nil},
			want: []time.Duration{time.Minute, time.Minute},
		},
		{
			name: "缺身份后重置退避",
			errs: []error{networkErr, networkErr, errInstallIdentityMissing, networkErr, nil},
			want: []time.Duration{time.Minute, 2 * time.Minute, time.Minute, time.Minute},
		},
		{
			name: "退避封顶",
			errs: []error{networkErr, networkErr, networkErr, networkErr, networkErr, networkErr, nil},
			want: []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, installReportRetryMax},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []time.Duration
			next := 0
			report := func(context.Context) error {
				err := tc.errs[next]
				next++
				return err
			}
			wait := func(_ context.Context, delay time.Duration) bool {
				got = append(got, delay)
				return true
			}
			runInstallReporting(context.Background(), report, wait)
			if len(got) != len(tc.want) {
				t.Fatalf("等待序列 = %v, want %v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("第 %d 次等待 = %v, want %v（完整序列 %v）", i+1, got[i], tc.want[i], got)
				}
			}
		})
	}
}

func TestRunInstallReportingStopsWhenWaitCancelled(t *testing.T) {
	reports := 0
	report := func(context.Context) error { reports++; return errors.New("平台不可达") }
	wait := func(context.Context, time.Duration) bool { return false }
	runInstallReporting(context.Background(), report, wait)
	if reports != 1 {
		t.Errorf("取消后不应继续上报，实际 %d 次", reports)
	}
}

func TestReportTenantRegistrationCarriesTenantAndMerchant(t *testing.T) {
	type captured struct {
		path        string
		merchantKey string
		signature   string
		signVersion string
		payload     TenantRegistrationPayload
	}
	got := make(chan captured, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p TenantRegistrationPayload
		_ = json.NewDecoder(r.Body).Decode(&p)
		select {
		case got <- captured{
			path:        r.URL.Path,
			merchantKey: r.Header.Get("X-Merchant-Key"),
			signature:   r.Header.Get("X-Signature"),
			signVersion: r.Header.Get("X-Sign-Version"),
			payload:     p,
		}:
		default:
		}
		_, _ = w.Write([]byte(`{"code":200,"msg":"登记完成","data":{"id":"reg-1"}}`))
	}))
	defer srv.Close()
	withCentralReportURL(t, srv.URL)
	withMerchantKey(t)
	SetMerchantKeyForTest("")
	t.Setenv("MERCHANT_STATE_DIR", t.TempDir())
	t.Setenv("MERCHANT_API_SECRET", "0123456789abcdef0123456789abcdef")
	if err := InitMerchantIdentity(); err != nil {
		t.Fatalf("InitMerchantIdentity: %v", err)
	}
	merchantKey := GetMerchantKey()
	if merchantKey == "" {
		t.Fatal("真实加载路径未得到商户身份")
	}

	id, err := ReportTenantRegistration(context.Background(), TenantRegistrationPayload{
		MerchantKey: merchantKey,
		InstallID:   "ins-abc",
		TenantCode:  "t-abc",
		CompanyName: "某某科技有限公司",
		RegMode:     "saas",
	})
	if err != nil {
		t.Fatalf("ReportTenantRegistration: %v", err)
	}
	if id != "reg-1" {
		t.Errorf("响应 id = %q", id)
	}
	c := <-got
	if c.path != "/merchant-api/tenant/register" {
		t.Errorf("路径 = %q", c.path)
	}
	if c.merchantKey != merchantKey {
		t.Errorf("X-Merchant-Key = %q, want %q", c.merchantKey, merchantKey)
	}
	if c.signature == "" || c.signVersion != "2" {
		t.Errorf("签名头缺失: sig=%q version=%q", c.signature, c.signVersion)
	}
	if c.payload.TenantCode != "t-abc" || c.payload.MerchantKey != merchantKey {
		t.Errorf("载荷缺租户或商户标识: %+v", c.payload)
	}
	if c.payload.InstallID != "ins-abc" || c.payload.CompanyName != "某某科技有限公司" {
		t.Errorf("载荷字段不完整: %+v", c.payload)
	}
}

func TestReportOfflineTenantRegistrationUsesPublicEndpoint(t *testing.T) {
	type captured struct {
		path        string
		merchantKey string
		signature   string
		contract    string
		payload     TenantRegistrationPayload
	}
	got := make(chan captured, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p TenantRegistrationPayload
		_ = json.NewDecoder(r.Body).Decode(&p)
		select {
		case got <- captured{
			path:        r.URL.Path,
			merchantKey: r.Header.Get("X-Merchant-Key"),
			signature:   r.Header.Get("X-Signature"),
			contract:    r.Header.Get("X-Contract-Version"),
			payload:     p,
		}:
		default:
		}
		_, _ = w.Write([]byte(`{"code":200,"msg":"登记完成","data":{"id":"reg-offline"}}`))
	}))
	defer srv.Close()
	withCentralReportURL(t, srv.URL)

	id, err := ReportOfflineTenantRegistration(context.Background(), TenantRegistrationPayload{
		InstallID:   "ins-offline",
		TenantCode:  "t-offline",
		CompanyName: "离线公司",
		RegMode:     "offline",
	})
	if err != nil {
		t.Fatalf("ReportOfflineTenantRegistration: %v", err)
	}
	if id != "reg-offline" {
		t.Errorf("响应 id = %q", id)
	}
	c := <-got
	if c.path != "/api/platform/tenant/register" {
		t.Errorf("路径 = %q", c.path)
	}
	if c.signature != "" || c.merchantKey != "" {
		t.Errorf("公开端点不应携带签名或商户键: sig=%q merchant=%q", c.signature, c.merchantKey)
	}
	if c.contract == "" {
		t.Error("应携带平台契约版本头")
	}
	if c.payload.InstallID != "ins-offline" || c.payload.TenantCode != "t-offline" ||
		c.payload.CompanyName != "离线公司" || c.payload.RegMode != "offline" {
		t.Errorf("载荷字段不完整: %+v", c.payload)
	}
}
