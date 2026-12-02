package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/channelbus"
)

// 直接执行真实 handler，防止只校验 Content-Length 而漏掉实际流大小。
func TestGatewayBodyLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const limit = 4 << 20
	heartbeat := fmt.Sprintf(`{"schema_version":%q,"action":"heartbeat"}`, channelbus.SchemaVersion)
	for _, size := range []int{limit - 1, limit, limit + 1} {
		for _, lengthMode := range []string{"known", "unknown", "understated"} {
			t.Run(fmt.Sprintf("size=%d/content_length=%s", size, lengthMode), func(t *testing.T) {
				body := heartbeat + strings.Repeat(" ", size-len(heartbeat))
				req := httptest.NewRequest(http.MethodPost, "/gateway", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				switch lengthMode {
				case "unknown":
					req.ContentLength = -1
				case "understated":
					req.ContentLength = 1
				}
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = req
				(&BridgeIngestHandler{}).HandleGateway(c)

				wantCode, wantStatus := http.StatusOK, "ok"
				if size > limit {
					wantCode, wantStatus = http.StatusBadRequest, "error"
				}
				if w.Code != wantCode {
					t.Fatalf("HTTP status = %d, want %d; body=%s", w.Code, wantCode, w.Body.String())
				}
				var result map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if result["status"] != wantStatus {
					t.Fatalf("status = %v, want %s", result["status"], wantStatus)
				}
				if size <= limit && result["action"] != "heartbeat" {
					t.Errorf("accepted body did not reach heartbeat handler: %v", result)
				}
				if size > limit && result["message"] != "invalid json body" {
					t.Errorf("oversized body was not rejected at body reader: %v", result)
				}
			})
		}
	}
}
