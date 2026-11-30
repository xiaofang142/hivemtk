package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

// F-S032-04 回归：病毒扫描是 D-04 的强制控制，扫描器不可用/未配置地址时
// 必须拒绝上传，不能把「没扫」当成「干净」并在响应里回 virus_clean=true。

func forceSingleTenant(t *testing.T) {
	t.Helper()
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(prev) })
}

func forceMultiTenant(t *testing.T) {
	t.Helper()
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })
}

// stubUploadVirusScan 替换三个取值口：开关、扫描地址、扫描器实现。
func stubUploadVirusScan(t *testing.T, enabled bool, scanURL string, scan func([]byte, string) (bool, bool)) {
	t.Helper()
	origEnabled := resolveUploadVirusScanEnabled
	origURL := resolveUploadVirusScanURL
	origScan := scanUploadedFileForVirus
	resolveUploadVirusScanEnabled = func(context.Context) bool { return enabled }
	resolveUploadVirusScanURL = func(context.Context) string { return scanURL }
	if scan != nil {
		scanUploadedFileForVirus = scan
	}
	t.Cleanup(func() {
		resolveUploadVirusScanEnabled = origEnabled
		resolveUploadVirusScanURL = origURL
		scanUploadedFileForVirus = origScan
	})
}

func virusScanTestPNG() []byte {
	return []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
}

func TestUploadFile_VirusScanEnabledWithoutURLFailsClosed(t *testing.T) {
	forceSingleTenant(t)
	setupUploadTestDir(t)
	stubUploadVirusScan(t, true, "", nil)

	router := newUploadRouter(t)
	req := createUploadMultipartRequest(t, "file", "test.png", virusScanTestPNG())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("开了病毒扫描但没配地址应 503，实际 %d：%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "未配置扫描服务地址") {
		t.Fatalf("应说明是扫描服务未配置：%s", w.Body.String())
	}
}

func TestUploadFile_VirusScanUnavailableFailsClosed(t *testing.T) {
	forceSingleTenant(t)
	setupUploadTestDir(t)
	stubUploadVirusScan(t, true, "http://scanner.invalid/scan", func([]byte, string) (bool, bool) {
		return false, false // 扫描器不可达：既没扫到，也无判定
	})

	router := newUploadRouter(t)
	req := createUploadMultipartRequest(t, "file", "test.png", virusScanTestPNG())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("扫描器不可用应 503 fail-closed，实际 %d：%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "扫描服务不可用") {
		t.Fatalf("应明确扫描服务不可用：%s", w.Body.String())
	}
}

func TestUploadFile_VirusScanCleanAllowsUpload(t *testing.T) {
	forceSingleTenant(t)
	setupUploadTestDir(t)
	stubUploadVirusScan(t, true, "http://scanner.local/scan", func([]byte, string) (bool, bool) {
		return true, true
	})

	router := newUploadRouter(t)
	req := createUploadMultipartRequest(t, "file", "test.png", virusScanTestPNG())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("扫描通过应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"virus_scanned":true`) {
		t.Fatalf("响应应标记已扫描：%s", w.Body.String())
	}
}

func TestUploadFile_VirusScanInfectedRejected(t *testing.T) {
	forceSingleTenant(t)
	setupUploadTestDir(t)
	stubUploadVirusScan(t, true, "http://scanner.local/scan", func([]byte, string) (bool, bool) {
		return true, false
	})

	router := newUploadRouter(t)
	req := createUploadMultipartRequest(t, "file", "test.png", virusScanTestPNG())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("扫描到病毒应 400，实际 %d：%s", w.Code, w.Body.String())
	}
}

func TestUploadFile_MultiTenantWithoutScanRejects(t *testing.T) {
	forceMultiTenant(t)
	setupUploadTestDir(t)
	stubUploadVirusScan(t, false, "", nil)

	router := newUploadRouter(t)
	req := createUploadMultipartRequest(t, "file", "test.png", virusScanTestPNG())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("多租户未开扫描应 503，实际 %d：%s", w.Code, w.Body.String())
	}
}

func TestScanFileForVirus_Availability(t *testing.T) {
	// 生产扫描器出站受 SSRF 防线约束；本用例只验证「拿到扫描器响应后如何判定」，
	// 用测试缝模拟已通过校验的扫描器和本地 mock 客户端。
	origValidate := validateUploadVirusScanURL
	origClient := newUploadVirusScanHTTPClient
	validateUploadVirusScanURL = func(string) error { return nil }
	newUploadVirusScanHTTPClient = func() *http.Client { return http.DefaultClient }
	t.Cleanup(func() {
		validateUploadVirusScanURL = origValidate
		newUploadVirusScanHTTPClient = origClient
	})

	t.Run("clean 200", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("clean"))
		}))
		defer srv.Close()

		scanned, clean := scanFileForVirus([]byte("data"), srv.URL)
		if !scanned || !clean {
			t.Fatalf("200 应判定为已扫描且干净，got scanned=%v clean=%v", scanned, clean)
		}
	})

	t.Run("scanner 500 is unavailable not clean", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("backend down"))
		}))
		defer srv.Close()

		scanned, clean := scanFileForVirus([]byte("data"), srv.URL)
		if scanned || clean {
			t.Fatalf("500 无有效判定必须 scanned=false clean=false，got scanned=%v clean=%v", scanned, clean)
		}
	})

	t.Run("connection refused is unavailable", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := srv.URL
		srv.Close()

		scanned, clean := scanFileForVirus([]byte("data"), url)
		if scanned || clean {
			t.Fatalf("连接失败必须 scanned=false clean=false，got scanned=%v clean=%v", scanned, clean)
		}
	})
}

// TestScanFileForVirus_RejectsPrivateScannerURL 锁住生产 SSRF 防线：
// 上面的判定用例通过测试缝绕过出站校验，不能因此让私有/元数据地址在真实链路放行。
func TestScanFileForVirus_RejectsPrivateScannerURL(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:9/scan",
		"http://10.0.0.1/scan",
		"http://169.254.169.254/latest/meta-data",
	} {
		scanned, clean := scanFileForVirus([]byte("data"), raw)
		if scanned || clean {
			t.Fatalf("私有/元数据扫描地址 %s 必须按扫描不可用处理，got scanned=%v clean=%v", raw, scanned, clean)
		}
	}
}
