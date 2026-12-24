package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

type leadOpportunityEffectFixture struct {
	database *gorm.DB
	ctx      context.Context
	identity LeadAnalysisIdentity
	cycles   LeadAnalysisCycleRepository
	cycleID  string
}

func newLeadOpportunityEffectFixture(t *testing.T) leadOpportunityEffectFixture {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{},
		&model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{}, &model.LeadMiningJudgement{}, &model.Opportunity{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(context.Background(), 7)
	identity := LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", AccountID: "41", Namespace: "platform", ConversationID: "group", IsGroup: true, Module: "lead"}
	hub := &model.MessageHub{TenantID: 7, GroupCode: "qq", AccountID: "41", MsgID: "opportunity-effect",
		SenderID: "speaker", Visibility: model.VisibilityPublic,
		Direction: "inbound", MsgType: "text", Content: "咨询报价", IsGroup: true, GroupID: "group", ConversationID: "group",
		Extra: model.JSONMap{"account_namespace": "platform", "analysis_eligible": true, "analysis_account_id": "91"}}
	if err := database.WithContext(ctx).Create(hub).Error; err != nil {
		t.Fatal(err)
	}
	cycles := NewLeadAnalysisCycleRepositoryWithDB(database)
	if err := cycles.Register(ctx, identity, int64(hub.ID)); err != nil {
		t.Fatal(err)
	}
	cycle, err := cycles.Claim(ctx, identity, 1, time.Minute, "{}")
	if err != nil || cycle == nil {
		t.Fatalf("领取真实持久化周期失败：cycle=%+v err=%v", cycle, err)
	}
	judgement := &model.LeadMiningJudgement{Matched: true, EvidenceComplete: true, ContextJSON: "{}", ResultJSON: "{}"}
	if err := cycles.Complete(ctx, identity, cycle.CycleID, cycle.LeaseToken, judgement, "{}"); err != nil {
		t.Fatal(err)
	}
	return leadOpportunityEffectFixture{database: database, ctx: ctx, identity: identity, cycles: cycles, cycleID: cycle.CycleID}
}

func leadOpportunityEffectRow() *model.Opportunity {
	return &model.Opportunity{TenantID: 7, ID: "opp_cycle_effect", Code: "OPP-CYCLE-EFFECT", ClueID: "clue-cycle-effect",
		CustomerID: "customer-cycle-effect", OwnerUserID: "sales-cycle-effect", Stage: model.OpportunityStageQualification,
		Status: model.OpportunityStatusOpen, Amount: 1000, Currency: model.OpportunityCurrencyDefault}
}

func assertLeadOpportunityEffectCounts(t *testing.T, fixture leadOpportunityEffectFixture, want int64) {
	t.Helper()
	var opportunities, logs, effects int64
	queries := []*gorm.DB{
		fixture.database.WithContext(fixture.ctx).Model(&model.Opportunity{}).Where("tenant_id = ? AND clue_id = ?", 7, "clue-cycle-effect").Count(&opportunities),
		fixture.database.WithContext(fixture.ctx).Model(&model.OperationLog{}).Where("tenant_id = ? AND resource_id = ?", 7, "clue-cycle-effect").Count(&logs),
		fixture.database.WithContext(fixture.ctx).Model(&model.LeadAnalysisEffect{}).Where("tenant_id = ? AND cycle_id = ? AND name = ?", 7, fixture.cycleID, "opportunity").Count(&effects),
	}
	for _, query := range queries {
		if query.Error != nil {
			t.Fatal(query.Error)
		}
	}
	if opportunities != want || logs != want || effects != want {
		t.Fatalf("商机、操作日志和检查点必须共同提交或回滚：opportunities=%d logs=%d effects=%d want=%d", opportunities, logs, effects, want)
	}
}

func TestLeadAnalysisOpportunityEffect_RollbackAndRetryWritesOnce(t *testing.T) {
	fixture := newLeadOpportunityEffectFixture(t)
	opportunities := NewOpportunityRepositoryWithDB(fixture.database)
	logs := NewOperationLogRepositoryWithDB(fixture.database)
	calls := 0
	write := func(ctx context.Context) error {
		calls++
		if err := opportunities.Insert(ctx, leadOpportunityEffectRow()); err != nil {
			return err
		}
		return logs.Create(ctx, &model.OperationLog{TenantID: 7, UserID: 0, Username: "lead-cycle", Action: "create",
			Module: "opportunity_convert", Resource: "opportunity", ResourceID: "clue-cycle-effect", Detail: "周期转化商机"})
	}
	failure := errors.New("forced failure after opportunity and audit writes")
	err := fixture.cycles.ApplyEffect(fixture.ctx, fixture.identity, fixture.cycleID, "opportunity", func(ctx context.Context) error {
		if err := write(ctx); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) || calls != 1 {
		t.Fatalf("必须执行两次写入后传播强制故障：calls=%d err=%v", calls, err)
	}
	assertLeadOpportunityEffectCounts(t, fixture, 0)
	opportunities = NewOpportunityRepositoryWithDB(fixture.database)
	logs = NewOperationLogRepositoryWithDB(fixture.database)
	fixture.cycles = NewLeadAnalysisCycleRepositoryWithDB(fixture.database)
	if err := fixture.cycles.ApplyEffect(fixture.ctx, fixture.identity, fixture.cycleID, "opportunity", write); err != nil {
		t.Fatalf("重建仓储后重试失败：%v", err)
	}
	assertLeadOpportunityEffectCounts(t, fixture, 1)
	fixture.cycles = NewLeadAnalysisCycleRepositoryWithDB(fixture.database)
	if err := fixture.cycles.ApplyEffect(fixture.ctx, fixture.identity, fixture.cycleID, "opportunity", write); err != nil {
		t.Fatalf("已提交副作用重放失败：%v", err)
	}
	if calls != 2 {
		t.Fatalf("失败和成功重试各执行一次，已提交检查点不得重放：calls=%d want=2", calls)
	}
	assertLeadOpportunityEffectCounts(t, fixture, 1)
	if err := fixture.cycles.FinishEffects(fixture.ctx, fixture.identity, fixture.cycleID, []string{"opportunity"}); err != nil {
		t.Fatal(err)
	}
	var cycle model.LeadAnalysisCycle
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND cycle_id = ?", 7, fixture.cycleID).Take(&cycle).Error; err != nil || cycle.Status != "completed" {
		t.Fatalf("商机检查点完成后周期必须结束：cycle=%+v err=%v", cycle, err)
	}
}

func TestLeadAnalysisOpportunityEffect_ConversionReadsUseTransaction(t *testing.T) {
	for _, tc := range []struct {
		name string
		read func(context.Context, OpportunityRepository, *model.Opportunity) error
	}{
		{name: "GetByClueID", read: func(ctx context.Context, repo OpportunityRepository, row *model.Opportunity) error {
			got, err := repo.GetByClueID(ctx, row.ClueID)
			if err != nil {
				return err
			}
			if got == nil || got.ID != row.ID || got.TenantID != 7 {
				return fmt.Errorf("同事务线索反查应读到新商机：got=%+v", got)
			}
			return nil
		}},
		{name: "ListByCustomer", read: func(ctx context.Context, repo OpportunityRepository, row *model.Opportunity) error {
			got, err := repo.ListByCustomer(ctx, row.CustomerID, model.OpportunityStatuses, 1, 0)
			if err != nil {
				return err
			}
			if len(got) != 1 || got[0].ID != row.ID || got[0].TenantID != 7 {
				return fmt.Errorf("同事务客户历史应读到新商机：got=%+v", got)
			}
			return nil
		}},
		{name: "OpenCountByOwner", read: func(ctx context.Context, repo OpportunityRepository, row *model.Opportunity) error {
			got, err := repo.OpenCountByOwner(ctx)
			if err != nil {
				return err
			}
			if len(got) != 1 || got[row.OwnerUserID] != 1 {
				return fmt.Errorf("同事务负责人负载应包含新商机：got=%+v", got)
			}
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newLeadOpportunityEffectFixture(t)
			repo := NewOpportunityRepositoryWithDB(fixture.database)
			failure := errors.New("rollback conversion read probe")
			err := fixture.cycles.ApplyEffect(fixture.ctx, fixture.identity, fixture.cycleID, "opportunity", func(ctx context.Context) error {
				row := leadOpportunityEffectRow()
				if err := dbFromCtx(ctx).Create(row).Error; err != nil {
					return err
				}
				if err := tc.read(ctx, repo, row); err != nil {
					return err
				}
				return failure
			})
			if !errors.Is(err, failure) {
				t.Fatalf("转化查询必须看见尚未提交的同事务写入：%v", err)
			}
			assertLeadOpportunityEffectCounts(t, fixture, 0)
		})
	}
}
