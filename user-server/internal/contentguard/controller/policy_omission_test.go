// policy_omission_test.go 策略 PUT 的 JSON 省略语义（HTTP 层）。
//
// 指针字段打通后，请求体未出现的数值字段必须保持库里的原值；显式 0 必须落库。
// 这条在 controller 层再钉一次：service 层正确但 controller 用 int 绑定仍会丢信息。
package controller

import (
	"encoding/json"
	"net/http"
	"testing"

	"hivemtk-user/internal/contentguard/model"
)

func TestSavePolicy_OmittedNumericFieldPreservesStoredValue(t *testing.T) {
	e := newTestEnv(t)

	// 先写入抽样比例与冻结时长。
	e.mustOK(t, http.MethodPut, "/api/manage/content-guard/policies", map[string]any{
		"subject_type": model.SubjectUser, "api_sample_rate": 30, "temp_freeze_minutes": 120,
	})

	// 再只改 block_severity：api_sample_rate / temp_freeze_minutes 都未提交。
	env := e.mustOK(t, http.MethodPut, "/api/manage/content-guard/policies", map[string]any{
		"subject_type": model.SubjectUser, "block_severity": 2,
	})
	var saved model.GuardPolicy
	if err := json.Unmarshal(env.Data, &saved); err != nil {
		t.Fatalf("解析保存结果失败：%v", err)
	}
	if saved.APISampleRate != 30 {
		t.Fatalf("未提交 api_sample_rate 被重置为 %d，期望保留 30", saved.APISampleRate)
	}
	if saved.TempFreezeMinutes != 120 {
		t.Fatalf("未提交 temp_freeze_minutes 被重置为 %d，期望保留 120", saved.TempFreezeMinutes)
	}
	if saved.BlockSeverity != 2 {
		t.Fatalf("显式 block_severity = %d，期望 2", saved.BlockSeverity)
	}
}

func TestSavePolicy_ExplicitZeroDisablesFreeze(t *testing.T) {
	e := newTestEnv(t)

	env := e.mustOK(t, http.MethodPut, "/api/manage/content-guard/policies", map[string]any{
		"subject_type": model.SubjectUser, "temp_freeze_minutes": 0,
	})
	var saved model.GuardPolicy
	if err := json.Unmarshal(env.Data, &saved); err != nil {
		t.Fatalf("解析保存结果失败：%v", err)
	}
	if saved.TempFreezeMinutes != 0 {
		t.Fatalf("显式 0 未落库：temp_freeze_minutes = %d", saved.TempFreezeMinutes)
	}

	// 越界值必须被拒绝（业务码 4000），不能静默夹取。
	env = e.do(t, http.MethodPut, "/api/manage/content-guard/policies", map[string]any{
		"subject_type": model.SubjectUser, "api_sample_rate": 101,
	})
	if env.Code == 0 {
		t.Fatalf("api_sample_rate=101 应被拒绝，实际 code=%d", env.Code)
	}
}
