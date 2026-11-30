package controller

// task_navigation_err_test.go — F-S058-02 / T-P1-0112：导航策略的 HTTP 结论必须是 400。
//
// 两个哨兵值分开映射但同归 400：
//   - ErrInvalidURL：URL 本身不可用（file://、user:pass@、空主机…）；
//   - ErrPrivateDestination：语法合法但目标落在本机/内网/链路本地/云元数据。
//
// 500 会把「你填的地址不允许」伪装成服务端故障，前端既无法把焦点放回 URL 字段，
// 用户也会去重试而不是改地址。这里锁死这两个类别的 HTTP 码与文案透传。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	basvc "hivemtk-user/internal/browser_automation/service"

	"github.com/gin-gonic/gin"
)

type navigationErrBody struct {
	Code    any    `json:"code"`
	Message string `json:"message"`
}

func runNavigationErr(t *testing.T, err error) (int, navigationErrBody) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/browser-automation/tasks", nil)
	taskErrToResponse(ctx, err)
	var body navigationErrBody
	if e := json.Unmarshal(w.Body.Bytes(), &body); e != nil {
		t.Fatalf("响应体不是合法 JSON（%v）: %s", e, w.Body.String())
	}
	return w.Code, body
}

func TestTaskNavigationPolicyErrorsMapTo400(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want []string
	}{
		{
			name: "URL 语法非法",
			err:  fmt.Errorf("包裹一层: %w", basvc.ErrInvalidURL),
			want: []string{"http/https"},
		},
		{
			name: "私网目的地",
			err: fmt.Errorf("任务起始 URL 不可用: %w: 127.0.0.1（拒绝内网/保留地址）",
				basvc.ErrPrivateDestination),
			want: []string{"内网", "BROWSER_ALLOW_PRIVATE_HOSTS"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := runNavigationErr(t, tc.err)
			if code != http.StatusBadRequest {
				t.Fatalf("导航策略拒绝必须回 400，实得 %d（500 会把用户输入错伪装成服务端故障）", code)
			}
			if body.Message == "" {
				t.Fatal("错误文案丢失：用户不知道该改地址还是找运维")
			}
			for _, part := range tc.want {
				if !strings.Contains(body.Message, part) {
					t.Errorf("文案缺 %q（用户要靠它决定改哪里）: %s", part, body.Message)
				}
			}
		})
	}
	// 两类必须可区分：私网目的地不能被折回「仅支持 http/https」——那会让人以为协议写错了。
	_, privateBody := runNavigationErr(t, basvc.ErrPrivateDestination)
	if strings.Contains(privateBody.Message, "url 仅支持 http/https 协议") {
		t.Errorf("私网目的地被错误归成协议错误: %s", privateBody.Message)
	}
}
