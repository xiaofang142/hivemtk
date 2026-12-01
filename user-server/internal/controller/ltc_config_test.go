package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestLTCConfigView_ShowsBothLocksAndMountCount(t *testing.T) {
	cfg := &service.LTCConfig{
		Enabled:       true,
		StagesEnabled: service.LTCStages{}.With(service.LTCStageQuote),
		Thresholds:    service.DefaultLTCConfig().Thresholds,
		Source:        service.SourceLTC,
	}
	view := ltcConfigView(cfg, map[service.LTCStage]int{service.LTCStageQuote: 2})

	status, _ := view["stage_status"].([]gin.H)
	if len(status) != len(service.LTCKnownStages) {
		t.Fatalf("stage_status 有 %d 项，期望 %d（六阶段每一项都要能单独看见生效与否）", len(status), len(service.LTCKnownStages))
	}
	var actives []string
	for _, row := range status {
		if on, _ := row["active"].(bool); on {
			actives = append(actives, row["stage"].(string))
		}
		if r, _ := row["reason"].(string); r == "" {
			t.Errorf("阶段 %v 没给出生效/未生效的原因", row["stage"])
		}
	}
	if len(actives) != 1 || actives[0] != string(service.LTCStageQuote) {
		t.Errorf("生效集合=%v，期望恰好 [quote]", actives)
	}
	if got := view["guarded_total"]; got != 2 {
		t.Errorf("guarded_total=%v，期望 2", got)
	}
	if hints := strings.Join(view["reading_hints"].([]string), "|"); strings.Contains(hints, "没有任何路由") {
		t.Errorf("已经挂了 2 条路由，reading_hint 还在说「没有任何路由」：%s", hints)
	}
}

func TestLTCConfigView_ShowsRolloutModeAndCohort(t *testing.T) {
	cfg := service.DefaultLTCConfig()
	cfg.ReachRollout = service.ReachRollout{
		Mode:      service.ReachRolloutWhitelist,
		Whitelist: []string{"sms:13800000000", "one:u-42"},
	}
	view := ltcConfigView(cfg, nil)

	section, _ := view["reach_rollout"].(gin.H)
	if section == nil {
		t.Fatalf("缺 reach_rollout 这一节（PUT 收得下、GET 却不回显）：%v", view["reach_rollout"])
	}
	if mode, _ := section["mode"].(service.ReachRolloutMode); mode != service.ReachRolloutWhitelist {
		t.Errorf("mode=%v，期望 %s", section["mode"], service.ReachRolloutWhitelist)
	}
	list, _ := section["whitelist"].([]string)
	if len(list) != 2 {
		t.Fatalf("whitelist=%v，期望原样给出 2 条（整份替换的写入口必须读得回上一份）", section["whitelist"])
	}
	if n, _ := section["whitelist_entries"].(int); n != 2 {
		t.Errorf("whitelist_entries=%v, want 2", section["whitelist_entries"])
	}
	blob, _ := json.Marshal(section)
	if s := string(blob); strings.Contains(s, "拦") || strings.Contains(s, "生效") {
		t.Errorf("配置视图里不该断言生效与否（那是 /agent/tools/reach-gate 的口径）：%s", s)
	}
}

func TestLTCConfigView_ZeroMountedSaysItOutLoud(t *testing.T) {
	view := ltcConfigView(service.DefaultLTCConfig(), middleware.LTCGuardedRoutes())
	if view["source"] != service.SourceDefault {
		t.Errorf("source=%v，默认读应是 %s", view["source"], service.SourceDefault)
	}
	guarded, _ := view["guarded_routes"].(map[string]int)
	if len(guarded) != len(service.LTCKnownStages) {
		t.Fatalf("guarded_routes 有 %d 键，期望六阶段各一键（缺键会被前端渲染成 undefined 而不是 0）", len(guarded))
	}
	hints := strings.Join(view["reading_hints"].([]string), "|")
	if !strings.Contains(hints, "shadow 态挂载") || !strings.Contains(hints, "不会真的拦") {
		t.Errorf("shadow 挂载态必须说清「挂了但不拦」：%s", hints)
	}
	if guarded[string(service.LTCStageQuote)] != 0 {
		t.Logf("【读数】本进程 quote 闸门登记数=%d（装配后应为 1；单测进程未跑 setupQuoteRoutes 时为 0）",
			guarded[string(service.LTCStageQuote)])
	}
}

func TestLTCConfigView_DegradedReadKeepsFaultVisible(t *testing.T) {
	cfg := service.DefaultLTCConfig()
	cfg.Degraded = true
	cfg.DegradeReason = "读取 ltc.config 失败：connection reset"
	view := ltcConfigView(cfg, nil)
	if r, _ := view["degrade_reason"].(string); !strings.Contains(r, "服务日志") || strings.Contains(r, "connection reset") {
		t.Errorf("degrade_reason=%v，应提示故障与排查位置并隐藏底层错误", view["degrade_reason"])
	}
	if on, _ := view["enabled"].(bool); on {
		t.Error("降级读把 enabled 渲染成 true")
	}
	status, _ := view["stage_status"].([]gin.H)
	for _, row := range status {
		if row["reason"] != service.LTCReasonDegraded {
			t.Errorf("阶段 %v 的 reason=%v，degraded 时六档都该是 %s", row["stage"], row["reason"], service.LTCReasonDegraded)
		}
	}
}

func TestLTCConfigPut_BodyReadErrorDoesNotLeak(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.PUT("/config", NewLTCConfigController().Put)
	req := httptest.NewRequest(http.MethodPut, "/config", iotest.ErrReader(errors.New("audit-private-body-failure")))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("读取失败状态码=%d，期望 400：%s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON：%v", err)
	}
	if body["message"] != "读取请求体失败" || strings.Contains(w.Body.String(), "audit-private-body-failure") {
		t.Fatalf("读取失败应隐藏内部错误，实际响应：%s", w.Body.String())
	}
}
