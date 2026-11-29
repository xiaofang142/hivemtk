package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCappedBufferWriter_CapsAndReportsFull(t *testing.T) {
	w := &cappedBufferWriter{cap: 8}
	n, err := w.Write([]byte("0123456789"))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 10 {
		t.Fatalf("must report full length written; got %d", n)
	}
	got := w.Bytes()
	if len(got) != 8 {
		t.Fatalf("cap violated: len=%d want 8", len(got))
	}
	if string(got) != "01234567" {
		t.Fatalf("wrong prefix kept: %q", string(got))
	}
}

func TestCappedBufferWriter_MultipleWritesCap(t *testing.T) {
	w := &cappedBufferWriter{cap: 5}
	_, _ = w.Write([]byte("ab"))
	_, _ = w.Write([]byte("cd"))
	_, _ = w.Write([]byte("efgh"))
	if string(w.Bytes()) != "abcde" {
		t.Fatalf("want abcde got %q", string(w.Bytes()))
	}
	if len(w.Bytes()) != 5 {
		t.Fatalf("len want 5 got %d", len(w.Bytes()))
	}
}

// TestAPIInteractionLogger_FullBodyDeliveredViaTee 关键回归：
// handler 必须仍收到完整请求体（TeeReader 不截断），即便 body 远超日志 cap。
func TestAPIInteractionLogger_FullBodyDeliveredViaTee(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(APIInteractionLogger())
	r.POST("/api/echo", func(c *gin.Context) {
		b, _ := io.ReadAll(c.Request.Body)
		c.String(http.StatusOK, string(b))
	})

	big := strings.Repeat("x", 1*1024*1024)
	req := httptest.NewRequest(http.MethodPost, "/api/echo", strings.NewReader(big))
	req.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", w.Code)
	}
	if w.Body.String() != big {
		t.Fatalf("handler did not receive full body (len=%d want=%d)", w.Body.Len(), len(big))
	}
}

// TestAPIInteractionLogger_SmallBodyCaptured 小 JSON body 应被捕获并经脱敏/截断逻辑处理，
// 且 handler 仍能正常读取。
func TestAPIInteractionLogger_SmallBodyCaptured(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(APIInteractionLogger())
	r.POST("/api/login", func(c *gin.Context) {
		b, _ := io.ReadAll(c.Request.Body)
		c.JSON(http.StatusOK, gin.H{"echo_len": len(b)})
	})

	payload := `{"username":"alice","password":"secret123"}`
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", w.Code)
	}
}

// ===== MA-02：响应体落日志口径（≥400 才记 + 内容级脱敏）=====

// TestAPIInteractionLogger_ResponsePIIMasked 负例（红转绿锚点）：
// 含手机号的错误响应落日志时必须呈掩码形态；2xx 响应体一律不记。
func TestAPIInteractionLogger_ResponsePIIMasked(t *testing.T) {
	// ≥400：内容级脱敏生效（手机号 138****7777 形态）。
	got := apiLogResponseSnapshot(500, `{"message":"customer 13812345678 not found","phone":"13900001111"}`)
	if !strings.Contains(got, "138****5678") {
		t.Errorf("内容级手机号未掩码: %q", got)
	}
	if !strings.Contains(got, "***REDACTED***") {
		t.Errorf("phone 键级未掩码: %q", got)
	}
	if strings.Contains(got, "13812345678") || strings.Contains(got, "13900001111") {
		t.Errorf("完整手机号泄漏进日志: %q", got)
	}
	// <400：不记（最小化口径）。
	if s := apiLogResponseSnapshot(200, `{"phone":"13812345678","name":"alice"}`); s != "" {
		t.Errorf("2xx 响应体不应落日志，实际: %q", s)
	}
	if s := apiLogResponseSnapshot(302, `{"phone":"13812345678"}`); s != "" {
		t.Errorf("3xx 响应体不应落日志，实际: %q", s)
	}
}

// TestAPIInteractionLogger_SensitiveKeyList 钉住键级清单扩张（MA-02 判据之一）：
// phone/mobile/email 键名请求体落日志时键级掩码生效。
func TestAPIInteractionLogger_SensitiveKeyList(t *testing.T) {
	for _, k := range []string{"phone", "mobile", "email", "phone_no"} {
		if _, ok := apiLogSensitiveKeys[k]; !ok {
			t.Errorf("apiLogSensitiveKeys 缺 %q（MA-02 键级清单）", k)
		}
	}
}

// ===== F-S037-02：非 JSON / 超限请求体绝不落原始前缀 =====

func newAPILogBodyContext(t *testing.T, contentType string) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/probe", nil)
	if contentType != "" {
		c.Request.Header.Set("Content-Type", contentType)
	}
	return c
}

// TestRedactJSON_NonJSONBodyOmitted 红转绿锚点：表单体里的 password/Authorization
// 以及 PII 一律不落日志；此前 unmarshal 失败分支会原样返回 string(b)。
func TestRedactJSON_NonJSONBodyOmitted(t *testing.T) {
	form := "username=alice&password=form-s3cr3t&Authorization=Bearer+tok_live_123&phone=13812345678&email=a%40b.com"
	got := redactJSON([]byte(form), apiLogReqBodyCap)
	for _, secret := range []string{"form-s3cr3t", "tok_live_123", "13812345678", "a@b.com", "alice"} {
		if strings.Contains(got, secret) {
			t.Errorf("非 JSON 体泄漏 %q：%q", secret, got)
		}
	}
	if !strings.Contains(got, "omitted") {
		t.Errorf("非 JSON 体应整体省略并标注原因，got %q", got)
	}

	// Authorization 头风格的裸文本（不是 JSON）同样不得落原文。
	raw := "Authorization: Bearer header-tok-999\nX-Api-Key: key-abc"
	got = redactJSON([]byte(raw), apiLogReqBodyCap)
	if strings.Contains(got, "header-tok-999") || strings.Contains(got, "key-abc") {
		t.Errorf("Authorization/API key 原文泄漏：%q", got)
	}
}

// TestRedactJSON_TruncatedBodyOmitted 覆盖 8 KiB cap 边界：cappedBufferWriter 截断后
// 是半份 JSON（unmarshal 必失败），此前会原样返回前缀；现在必须整段省略。
func TestRedactJSON_TruncatedBodyOmitted(t *testing.T) {
	big := `{"password":"` + strings.Repeat("p", apiLogReqBodyCap) + `","customer":"张三"}`
	got := redactJSON([]byte(big), apiLogReqBodyCap)
	if strings.Contains(got, "pppp") || strings.Contains(got, "张三") {
		t.Errorf("超 cap 的 JSON 落出了原始前缀：%q", got[:min(len(got), 120)])
	}
	if !strings.Contains(got, "omitted") {
		t.Errorf("超 cap 的 JSON 应省略，got %q", got)
	}
}

// TestAPIInteractionLogger_RequestBodySnapshot 覆盖中间件实际使用的入口：
// 只对 application/json 记录脱敏后的 JSON；表单与超限 JSON 只记元数据。
func TestAPIInteractionLogger_RequestBodySnapshot(t *testing.T) {
	t.Run("small JSON redacted", func(t *testing.T) {
		c := newAPILogBodyContext(t, "application/json; charset=utf-8")
		w := &cappedBufferWriter{cap: apiLogReqBodyCap}
		_, _ = w.Write([]byte(`{"username":"alice","password":"json-s3cr3t","phone":"13812345678"}`))
		got := apiLogRequestBodySnapshot(c, w)
		if strings.Contains(got, "json-s3cr3t") || strings.Contains(got, "13812345678") {
			t.Errorf("JSON 请求体敏感值未脱敏：%q", got)
		}
		if !strings.Contains(got, "***REDACTED***") || !strings.Contains(got, "alice") {
			t.Errorf("JSON 请求体应保留非敏感字段并掩码敏感键：%q", got)
		}
	})

	t.Run("form body omitted", func(t *testing.T) {
		c := newAPILogBodyContext(t, "application/x-www-form-urlencoded")
		w := &cappedBufferWriter{cap: apiLogReqBodyCap}
		_, _ = w.Write([]byte("login=alice&password=form-s3cr3t&token=abc123"))
		got := apiLogRequestBodySnapshot(c, w)
		for _, secret := range []string{"form-s3cr3t", "abc123", "alice"} {
			if strings.Contains(got, secret) {
				t.Errorf("表单体泄漏 %q：%q", secret, got)
			}
		}
		if !strings.Contains(got, "application/x-www-form-urlencoded") {
			t.Errorf("省略时应保留 Content-Type 便于排障，got %q", got)
		}
	})

	t.Run("oversized JSON omitted", func(t *testing.T) {
		c := newAPILogBodyContext(t, "application/json")
		w := &cappedBufferWriter{cap: apiLogReqBodyCap}
		_, _ = w.Write([]byte(`{"token":"` + strings.Repeat("t", apiLogReqBodyCap) + `"}`))
		got := apiLogRequestBodySnapshot(c, w)
		if strings.Contains(got, "tttt") {
			t.Errorf("超限 JSON 落出了原始前缀：%q", got[:min(len(got), 120)])
		}
		if !strings.Contains(got, "exceeds") {
			t.Errorf("超限 JSON 应标注 cap，got %q", got)
		}
	})
}
