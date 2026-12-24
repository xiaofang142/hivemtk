package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestAgentQualitySampleQuotaAllocationAndSeed(t *testing.T) {
	quotas := AllocateAgentQualityQuotas(map[string]int64{"a": 800, "b": 200}, nil, nil, 100)
	if quotas["a"] != 80 || quotas["b"] != 20 {
		t.Fatalf("比例配额错误: %+v", quotas)
	}
	small := AllocateAgentQualityQuotas(map[string]int64{"a": 0, "b": 5}, nil, nil, 100)
	if small["a"] != 0 || small["b"] != 5 {
		t.Fatalf("样本不足应全查: %+v", small)
	}
	expanded := AllocateAgentQualityQuotas(map[string]int64{"a": 4, "b": 4, "c": 4, "d": 4}, nil, nil, 2)
	for _, layer := range []string{"a", "b", "c", "d"} {
		if expanded[layer] != 1 {
			t.Fatalf("层数超过最低样本量应扩样: %+v", expanded)
		}
	}
	withFullCheck := AllocateAgentQualityQuotas(map[string]int64{"hit": 10, "a": 300, "b": 700}, nil, map[string]bool{"hit": true}, 100)
	if withFullCheck["hit"] != 10 || withFullCheck["a"] != 30 || withFullCheck["b"] != 70 {
		t.Fatalf("全查层与抽样层混用错误: %+v", withFullCheck)
	}
	candidates := []model.AgentQualitySampleCandidate{}
	for index := 0; index < 800; index++ {
		candidates = append(candidates, model.AgentQualitySampleCandidate{ObjectType: "decision", ObjectID: "a-" + strconvInt(index), Module: model.AgentQualityModuleReply, Layer: "reply_answered", AccountID: 42})
	}
	for index := 0; index < 200; index++ {
		candidates = append(candidates, model.AgentQualitySampleCandidate{ObjectType: "decision", ObjectID: "b-" + strconvInt(index), Module: model.AgentQualityModuleReply, Layer: "reply_silent", AccountID: 42})
	}
	options := AgentQualitySampleOptions{WindowKey: "2026-W51", WindowStart: time.Unix(1700000000, 0).UTC(), WindowEnd: time.Unix(1700604800, 0).UTC(), Module: model.AgentQualityModuleReply, Seed: "seed-1", AuditAt: time.Unix(1700605000, 0).UTC()}
	first, summary, err := BuildAgentQualitySamplePlan(candidates, options)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Population != 1000 || summary.Selected != 100 || summary.Blind != 10 {
		t.Fatalf("计划汇总错误: %+v", summary)
	}
	answered := summary.Layers["reply_answered"]
	silent := summary.Layers["reply_silent"]
	if answered.SampleSize != 80 || silent.SampleSize != 20 || answered.PopulationSize != 800 || answered.InclusionProbabilityFault() {
		t.Fatalf("分层计划错误: answered=%+v silent=%+v", answered, silent)
	}
	for _, row := range first {
		if row.Selected && (row.InclusionProbability != float64(row.SampleSize)/float64(row.PopulationSize) || row.SampleKey == "" || row.Seed != "seed-1") {
			t.Fatalf("入选行元数据错误: %+v", row)
		}
		if row.Blind && !row.Selected {
			t.Fatalf("盲评样本必须入选: %+v", row)
		}
	}
	if summary.Layers["reply_answered"].Weight != 10 || summary.Layers["reply_silent"].Weight != 10 {
		t.Fatalf("层权重错误: %+v", summary.Layers)
	}
	second, _, err := BuildAgentQualitySamplePlan(candidates, options)
	if err != nil {
		t.Fatal(err)
	}
	for index := range first {
		if first[index].ObjectID != second[index].ObjectID || first[index].SampleKey != second[index].SampleKey || first[index].Selected != second[index].Selected || first[index].Blind != second[index].Blind {
			t.Fatalf("相同种子结果不稳定: %+v / %+v", first[index], second[index])
		}
	}
	options.Seed = "seed-2"
	third, _, err := BuildAgentQualitySamplePlan(candidates, options)
	if err != nil {
		t.Fatal(err)
	}
	firstSelected := map[string]bool{}
	thirdSelected := map[string]bool{}
	for _, row := range first {
		if row.Selected {
			firstSelected[row.ObjectID] = true
		}
	}
	for _, row := range third {
		if row.Selected {
			thirdSelected[row.ObjectID] = true
		}
	}
	changed := 0
	for id := range firstSelected {
		if !thirdSelected[id] {
			changed++
		}
	}
	if changed == 0 {
		t.Fatal("更换种子后样本不应完全相同")
	}
	blindCount := 0
	for _, row := range first {
		if row.Blind {
			blindCount++
			if row.BlindProbability <= 0 || row.BlindProbability > 0.2 {
				t.Fatalf("盲评概率错误: %+v", row)
			}
		}
	}
	if blindCount != 10 {
		t.Fatalf("盲评样本应为每层 10%% 向上取整: %d", blindCount)
	}
}

func (plan AgentQualityLayerPlan) InclusionProbabilityFault() bool {
	return plan.PopulationSize <= 0 || plan.SampleSize > plan.PopulationSize
}

func strconvInt(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func TestAgentQualitySampleImmutableAndMutablePopulation(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 77)
	db := testutil.NewTestDB(t, &model.AgentQualitySample{}).WithContext(ctx)
	repo := repository.NewAgentQualitySampleRepository(db)
	audit := time.Unix(1700605000, 0).UTC()
	windowStart := time.Unix(1700000000, 0).UTC()
	windowEnd := time.Unix(1700604800, 0).UTC()
	options := AgentQualitySampleOptions{
		WindowKey: "2026-W51", WindowStart: windowStart, WindowEnd: windowEnd,
		Module: model.AgentQualityModuleReply, Seed: "fixed-seed", AuditAt: audit,
		Layers: map[string]AgentQualitySampleLayerRule{"reply_answered": {}}, TotalTarget: 2,
	}
	candidates := []model.AgentQualitySampleCandidate{}
	for _, id := range []string{"d-1", "d-2", "d-3"} {
		candidates = append(candidates, model.AgentQualitySampleCandidate{ObjectType: "decision", ObjectID: id, Module: model.AgentQualityModuleReply, Layer: "reply_answered", AccountID: 42, GroupCode: "qq", Scene: "answer"})
	}
	rows, _, err := BuildAgentQualitySamplePlan(candidates, options)
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := repo.SaveSamples(ctx, rows, false)
	if err != nil || inserted != 3 {
		t.Fatalf("首次保存: inserted=%d err=%v", inserted, err)
	}
	persisted, err := repo.ListWindowSamples(ctx, "2026-W51", model.AgentQualityModuleReply)
	if err != nil || len(persisted) != 3 {
		t.Fatalf("读取总体: %d %v", len(persisted), err)
	}
	original := map[string]model.AgentQualitySample{}
	for _, row := range persisted {
		original[row.ObjectID] = row
	}
	changedOptions := options
	changedOptions.Seed = "other-seed"
	candidates = append(candidates, model.AgentQualitySampleCandidate{ObjectType: "decision", ObjectID: "d-4", Module: model.AgentQualityModuleReply, Layer: "reply_answered", AccountID: 42, GroupCode: "qq", Scene: "answer"})
	rows, _, err = BuildAgentQualitySamplePlan(candidates, changedOptions)
	if err != nil {
		t.Fatal(err)
	}
	for index := range rows {
		rows[index].TenantID = 77
		rows[index].Scene = "mutated"
	}
	inserted, err = repo.SaveSamples(ctx, rows, false)
	if err != nil || inserted != 1 {
		t.Fatalf("不可变总体重跑只补缺行: inserted=%d err=%v", inserted, err)
	}
	persisted, err = repo.ListWindowSamples(ctx, "2026-W51", model.AgentQualityModuleReply)
	if err != nil || len(persisted) != 4 {
		t.Fatalf("补缺后总体: %d %v", len(persisted), err)
	}
	for _, row := range persisted {
		if previous, existed := original[row.ObjectID]; existed {
			if row.SampleKey != previous.SampleKey || row.Selected != previous.Selected || row.Scene != "answer" || row.PopulationSize != previous.PopulationSize || row.SampleSize != previous.SampleSize {
				t.Fatalf("不可变行被修改: before=%+v after=%+v", previous, row)
			}
		}
	}
	inserted, err = repo.SaveSamples(ctx, rows, true)
	if err != nil || inserted == 0 {
		t.Fatalf("可变总体更新失败: inserted=%d err=%v", inserted, err)
	}
	persisted, err = repo.ListWindowSamples(ctx, "2026-W51", model.AgentQualityModuleReply)
	if err != nil || len(persisted) != 4 {
		t.Fatalf("可变总体行数错误: %d %v", len(persisted), err)
	}
	for _, row := range persisted {
		if row.Scene != "mutated" || row.SampleSize != 2 || row.PopulationSize != 4 || row.PopulationMode != model.AgentQualityPopulationMutable {
			t.Fatalf("可变总体未更新: %+v", row)
		}
	}
}

func TestAgentQualitySampleGenerateWeeklyWindow(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 321)
	db := testutil.NewTestDB(t,
		&model.AgentQualitySample{}, &model.MessageTrace{}, &model.LeadMiningJudgement{},
		&model.LeadNotifyOutbox{}, &model.ProfileTagEvidence{}, &model.AgentQualityReceipt{},
		&model.AgentQualityPolicy{},
	).WithContext(ctx)
	now := time.Now().UTC()
	windowStart := now.Add(-2 * time.Hour)
	windowEnd := now.Add(time.Hour)
	if err := db.Create(&model.MessageTrace{TenantID: 321, TraceID: "t-answered", GroupCode: "qq", AccountID: "42", Node: "ai_trigger_decision", Status: "completed", Output: `{"outcome":"answered"}`, CreatedAt: now.Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.MessageTrace{TenantID: 321, TraceID: "t-silent", GroupCode: "qq", AccountID: "42", Node: "ai_trigger_decision", Status: "skipped", Output: `{"outcome":"skipped","reason":"no_actionable_request"}`, CreatedAt: now.Add(-30 * time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.LeadMiningJudgement{TenantID: 321, JudgementID: "j-hit", GroupCode: "qq", ChannelAccountID: 42, Matched: true, IsClue: true, LeadRole: "demand", Qualification: "qualified", PolicyVersion: 4, EarliestEvidenceHubID: 501, CreatedAt: now.Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.LeadMiningJudgement{TenantID: 321, JudgementID: "j-miss", GroupCode: "qq", ChannelAccountID: 42, Matched: false, IsClue: false, LeadRole: "unknown", Qualification: "miss", PolicyVersion: 4, CreatedAt: now.Add(-50 * time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.LeadNotifyOutbox{TenantID: 321, IdempotencyKey: "notify-1", ClueID: "clue-1", EventID: "event-1", AccountID: 42, GroupCode: "feishu", PolicyVersion: 4, NextAttemptAt: now, CreatedAt: now.Add(-40 * time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ProfileTagEvidence{TenantID: 321, CustomerID: "cust-1", Tag: "游泳", GroupCode: "qq", AccountID: 42, AgentID: 10, ConversationID: "conv-1", TriggerHubID: 701, EvidenceHubID: 701, PolicyVersion: 5, EvidenceSHA256: strings.Repeat("a", 64), ProcessedAt: now.Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AgentQualityReceipt{TenantID: 321, HubID: 702, Module: model.AgentQualityModuleProfile, AccountID: 42, GroupCode: "qq", AgentID: 10, PolicyVersion: 5, Mode: "enforce", Eligibility: "eligible", Reason: "qualified", InitialPartition: "fresh", Partition: "fresh", ReceivedAt: now.Add(-time.Hour), ResultCode: "empty", EffectStatus: "none", CreatedAt: now.Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	service := NewAgentQualitySampleService(repository.NewAgentQualitySampleRepository(db), func(_ context.Context, userID uint) (CustomerDataScope, error) {
		return CustomerDataScope{UserID: userID, RestrictedAccounts: true, AllAccounts: userID == 1, AccountIDs: []string{"42"}}, nil
	})
	baseOptions := AgentQualitySampleOptions{WindowKey: "2026-W51", WindowStart: windowStart, WindowEnd: windowEnd, Seed: "weekly-seed"}
	replyOptions := baseOptions
	replyOptions.Module = model.AgentQualityModuleReply
	replyResult, err := service.GenerateWeeklySamples(ctx, 1, replyOptions)
	if err != nil {
		t.Fatal(err)
	}
	if replyResult.PopulationSize != 2 || replyResult.SelectedSize != 2 || replyResult.Inserted != 2 || replyResult.PopulationMode != model.AgentQualityPopulationImmutable {
		t.Fatalf("客服周抽样错误: %+v", replyResult)
	}
	if replyResult.Layers["reply_answered"].PopulationSize != 1 || replyResult.Layers["reply_silent"].PopulationSize != 1 {
		t.Fatalf("客服分层错误: %+v", replyResult.Layers)
	}
	leadOptions := baseOptions
	leadOptions.Module = model.AgentQualityModuleLead
	leadResult, err := service.GenerateWeeklySamples(ctx, 1, leadOptions)
	if err != nil {
		t.Fatal(err)
	}
	if leadResult.PopulationSize != 3 || leadResult.Layers["lead_hit"].PopulationSize != 1 || leadResult.Layers["lead_miss"].PopulationSize != 1 || leadResult.Layers["lead_notified"].PopulationSize != 1 || !leadResult.Layers["lead_hit"].FullCheck {
		t.Fatalf("线索周抽样错误: %+v", leadResult)
	}
	profileOptions := baseOptions
	profileOptions.Module = model.AgentQualityModuleProfile
	profileResult, err := service.GenerateWeeklySamples(ctx, 1, profileOptions)
	if err != nil {
		t.Fatal(err)
	}
	if profileResult.PopulationSize != 2 || profileResult.Layers["profile_tag"].PopulationSize != 1 || profileResult.Layers["profile_empty"].PopulationSize != 1 {
		t.Fatalf("画像周抽样错误: %+v", profileResult)
	}
	if err := db.Create(&model.MessageTrace{TenantID: 321, TraceID: "t-late", GroupCode: "qq", AccountID: "42", Node: "ai_trigger_decision", Status: "completed", Output: `{"outcome":"answered"}`, CreatedAt: now.Add(-10 * time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	rerun, err := service.GenerateWeeklySamples(ctx, 1, replyOptions)
	if err != nil {
		t.Fatal(err)
	}
	if rerun.Inserted != 1 || rerun.PopulationSize != 3 || len(rerun.Samples) != 3 {
		t.Fatalf("重跑同一窗口应只补缺行: %+v", rerun)
	}
	previous := map[string]model.AgentQualitySample{}
	for _, row := range replyResult.Samples {
		previous[row.ObjectID] = row
	}
	for _, row := range rerun.Samples {
		if old, exists := previous[row.ObjectType+":"+row.ObjectID]; exists {
			if row.SampleKey != old.SampleKey || row.SampleSize != old.SampleSize || row.PopulationSize != old.PopulationSize {
				t.Fatalf("重跑改变了已冻结总体行: old=%+v new=%+v", old, row)
			}
		}
	}
	if _, err := service.GenerateWeeklySamples(ctx, 2, replyOptions); err == nil {
		t.Fatal("无权限用户不应生成抽样")
	}
}
