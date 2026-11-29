// policy_input_test.go 策略写入的"0 与未提交"语义。
//
// 原缺陷：PolicyInput 用 int 承载数值，0 与"字段缺省"无法区分——
//   - temp_freeze_minutes / escalate_permanent 的 0（文档里的"关闭"）被 >0 判断吞掉，
//     运营永远关不掉自动冻结/永久升级；
//   - api_sample_rate 用 >=0 判断恒真，PUT 任何无关字段都会把抽样比例静默清零。
//
// 修复后：数值字段改为 *int，显式 0 落库、未提交保留原值，越界显式拒绝。
package service_test

import (
	"context"
	"testing"

	"hivemtk-user/internal/contentguard/matcher"
	"hivemtk-user/internal/contentguard/memory"
	"hivemtk-user/internal/contentguard/model"
	"hivemtk-user/internal/contentguard/service"
)

func policyInt(v int) *int { return &v }

func newPolicyRuntime(t *testing.T, p *model.GuardPolicy) *service.Runtime {
	t.Helper()
	store := memory.New()
	if p != nil {
		store.SetPolicy(*p)
	}
	return service.NewRuntime(store.Deps())
}

func TestSavePolicy_OmissionPreservesExistingValues(t *testing.T) {
	base := *service.DefaultPolicy(model.SubjectUser)
	base.APISampleRate = 30
	base.APIEnabled = true
	base.TempFreezeMinutes = 90
	base.EscalatePermanent = 4
	base.WindowMinutes = 180
	rt := newPolicyRuntime(t, &base)

	saved, err := rt.SavePolicy(context.Background(), service.PolicyInput{
		SubjectType:   model.SubjectUser,
		BlockSeverity: policyInt(2),
	})
	if err != nil {
		t.Fatalf("SavePolicy 报错：%v", err)
	}
	if saved.BlockSeverity != 2 {
		t.Fatalf("显式提交的 block_severity = %d，期望 2", saved.BlockSeverity)
	}
	// 旧实现里 APISampleRate 的 >=0 恒真：这次 PUT 会把 30 静默改成 0。
	if saved.APISampleRate != 30 || !saved.APIEnabled {
		t.Fatalf("未提交的抽样配置被覆盖：rate=%d enabled=%v，期望 30/true",
			saved.APISampleRate, saved.APIEnabled)
	}
	if saved.TempFreezeMinutes != 90 || saved.EscalatePermanent != 4 || saved.WindowMinutes != 180 {
		t.Fatalf("未提交的数值字段被覆盖：freeze=%d escalate=%d window=%d",
			saved.TempFreezeMinutes, saved.EscalatePermanent, saved.WindowMinutes)
	}
}

func TestSavePolicy_ExplicitZeroDisablesFreezeAndEscalation(t *testing.T) {
	rt := newPolicyRuntime(t, nil) // 无策略行 ⇒ 以出厂 user 策略为基线（冻结 24h / 3 次升级）

	saved, err := rt.SavePolicy(context.Background(), service.PolicyInput{
		SubjectType:       model.SubjectUser,
		TempFreezeMinutes: policyInt(0),
		EscalatePermanent: policyInt(0),
	})
	if err != nil {
		t.Fatalf("SavePolicy 报错：%v", err)
	}
	if saved.TempFreezeMinutes != 0 || saved.EscalatePermanent != 0 {
		t.Fatalf("显式 0 未落库：freeze=%d escalate=%d",
			saved.TempFreezeMinutes, saved.EscalatePermanent)
	}

	// 即使窗口内已经拦过很多次，也不能再冻结：0 的语义是"只拦当次内容"。
	d := service.Evaluate(saved, []matcher.Hit{{PatternID: 1, Word: "毒品", Severity: 3}}, 10)
	if d.Verdict != model.VerdictBlock {
		t.Fatalf("sev3 仍应 block，得 %s", d.Verdict)
	}
	if d.FreezeLevel != "" {
		t.Fatalf("关闭冻结后不得给出冻结档，得 %q", d.FreezeLevel)
	}
}

func TestSavePolicy_ExplicitZeroSampleRateDisablesSampling(t *testing.T) {
	base := *service.DefaultPolicy(model.SubjectUser)
	base.APISampleRate = 30
	base.APIEnabled = true
	rt := newPolicyRuntime(t, &base)

	saved, err := rt.SavePolicy(context.Background(), service.PolicyInput{
		SubjectType:   model.SubjectUser,
		APISampleRate: policyInt(0),
	})
	if err != nil {
		t.Fatalf("SavePolicy 报错：%v", err)
	}
	if saved.APISampleRate != 0 {
		t.Fatalf("显式 0 抽样比例 = %d，期望 0（关闭外部审核）", saved.APISampleRate)
	}
	if !saved.APIEnabled {
		t.Fatal("未提交 api_enabled 时应保留原值 true")
	}
	if service.ShouldSampleAPI(saved, "digest") {
		t.Fatal("抽样比例为 0 时不得调用外部审核")
	}
}

func TestSavePolicy_RejectsOutOfRangeValues(t *testing.T) {
	base := *service.DefaultPolicy(model.SubjectUser)
	base.APISampleRate = 30
	rt := newPolicyRuntime(t, &base)
	ctx := context.Background()

	cases := []struct {
		name string
		in   service.PolicyInput
	}{
		{"block_severity=0", service.PolicyInput{SubjectType: model.SubjectUser, BlockSeverity: policyInt(0)}},
		{"block_severity=4", service.PolicyInput{SubjectType: model.SubjectUser, BlockSeverity: policyInt(4)}},
		{"review_severity=0", service.PolicyInput{SubjectType: model.SubjectUser, ReviewSeverity: policyInt(0)}},
		{"escalate_permanent=-1", service.PolicyInput{SubjectType: model.SubjectUser, EscalatePermanent: policyInt(-1)}},
		{"temp_freeze_minutes=-1", service.PolicyInput{SubjectType: model.SubjectUser, TempFreezeMinutes: policyInt(-1)}},
		{"window_minutes=0", service.PolicyInput{SubjectType: model.SubjectUser, WindowMinutes: policyInt(0)}},
		{"api_sample_rate=-1", service.PolicyInput{SubjectType: model.SubjectUser, APISampleRate: policyInt(-1)}},
		{"api_sample_rate=101", service.PolicyInput{SubjectType: model.SubjectUser, APISampleRate: policyInt(101)}},
	}
	for _, tc := range cases {
		if _, err := rt.SavePolicy(ctx, tc.in); err == nil {
			t.Fatalf("%s：越界值必须被拒绝（静默夹取会让运营以为改成功了）", tc.name)
		}
	}

	// 拒绝之后库里的策略不得被改动。
	rows, err := rt.ListPolicies(ctx)
	if err != nil {
		t.Fatalf("ListPolicies 报错：%v", err)
	}
	for _, row := range rows {
		if row.SubjectType != model.SubjectUser {
			continue
		}
		if row.APISampleRate != 30 {
			t.Fatalf("非法请求改动了存量策略：api_sample_rate = %d，期望 30", row.APISampleRate)
		}
	}
}
