package service

import (
	"strings"
	"testing"
	"time"
)

func TestAIReplyQuietHoursDefaultDisabled(t *testing.T) {
	fn := loadAIReplyQuietHoursFn()
	if fn == nil {
		t.Fatal("默认安静时段判定函数不得为空")
	}
	for _, hour := range []int{0, 3, 6, 23} {
		at := time.Date(2026, 12, 16, hour, 30, 0, 0, cstZone)
		if fn(at) {
			t.Fatalf("服务端默认不得再因时刻 %s 延迟 AI 回复", at.Format(time.RFC3339))
		}
	}
}

func TestNextSendRetryAtIgnoresNightWindow(t *testing.T) {
	now := time.Date(2026, 12, 16, 23, 30, 0, 0, cstZone)
	got := nextSendRetryAt(now, 0, nil)
	if want := now.Add(60 * time.Second); !got.Equal(want) {
		t.Fatalf("发送重试不得顺延到次日窗口，期望 %s 实际 %s", want.Format(time.RFC3339), got.Format(time.RFC3339))
	}
}

func TestDefaultParamDefsNoServerQuietHoursKeys(t *testing.T) {
	forbidden := map[string]bool{
		"webhook.ai_quiet_hours_start":      true,
		"webhook.ai_quiet_hours_end":        true,
		"agent_llm.ai_quiet_hours_disabled": true,
		"reach.quiet_hours_start":           true,
		"reach.quiet_hours_end":             true,
		"reach.quiet_hours_disabled":        true,
	}
	for _, def := range DefaultParamDefs() {
		key := strings.ToLower(def.Group + "." + def.Key)
		if forbidden[key] {
			t.Fatalf("默认参数种子仍暴露服务端安静时段配置：%s", key)
		}
	}
}
