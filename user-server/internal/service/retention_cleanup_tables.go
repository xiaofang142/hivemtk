package service

// retentionTableSpecs 返回保留清理规格；Days 闭包必须以字面键调 GetInt 且同行，
// 读取点门（scripts/check-config-param-readpoints.py）只认「同一行既有字面键又有
// Get*(」的形状，经变量拼装的键名对门不可见。

import (
	"context"

	geomodel "hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/model"
)

func retentionTableSpecs() []RetentionSpec {
	return []RetentionSpec{
		{
			Table: model.APILog{}.TableName(), Model: model.APILog{}, TimeCol: "created_at",
			DefaultDays: 30,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "api_logs_days", 30)
			},
		},
		{
			Table: model.LLMRoutingLog{}.TableName(), Model: model.LLMRoutingLog{}, TimeCol: "created_at",
			DefaultDays: 90, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "llm_routing_logs_days", 90)
			},
		},
		{
			Table: model.ToolCallAudit{}.TableName(), Model: model.ToolCallAudit{}, TimeCol: "created_at",
			DefaultDays: 90,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "tool_call_audits_days", 90)
			},
		},
		{
			Table: model.FeatureFlagEvalLog{}.TableName(), Model: model.FeatureFlagEvalLog{}, TimeCol: "created_at",
			DefaultDays: 30,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "feature_flag_eval_logs_days", 30)
			},
		},
		{
			Table: model.LayerDecisionLog{}.TableName(), Model: model.LayerDecisionLog{}, TimeCol: "created_at",
			DefaultDays: 30,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "layer_decision_logs_days", 30)
			},
		},
		{
			Table: model.HandoffDecisionRecord{}.TableName(), Model: model.HandoffDecisionRecord{}, TimeCol: "created_at",
			DefaultDays: 90,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "handoff_decisions_days", 90)
			},
		},
		{
			Table: model.TraceEvent{}.TableName(), Model: model.TraceEvent{}, TimeCol: "timestamp",
			DefaultDays: 7, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "trace_events_days", 7)
			},
		},
		{
			Table: geomodel.GeoCrawlerVisit{}.TableName(), Model: geomodel.GeoCrawlerVisit{}, TimeCol: "created_at",
			DefaultDays: 7, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "geo_crawler_visits_days", 7)
			},
		},
		{
			Table: model.LeadAnalysisCycle{}.TableName(), Model: model.LeadAnalysisCycle{}, TimeCol: "created_at",
			DefaultDays: 7, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "lead_analysis_cycles_days", 7)
			},
		},
		{
			Table: model.MessageTrace{}.TableName(), Model: model.MessageTrace{}, TimeCol: "created_at",
			DefaultDays: 7, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "message_trace_days", 7)
			},
		},
		{
			Table: model.LeadMiningJudgement{}.TableName(), Model: model.LeadMiningJudgement{}, TimeCol: "created_at",
			DefaultDays: 7, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "lead_mining_judgements_days", 7)
			},
		},
		{
			Table: model.AgentQualityReceipt{}.TableName(), Model: model.AgentQualityReceipt{}, TimeCol: "created_at",
			DefaultDays: 30, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "agent_quality_receipts_days", 30)
			},
		},
		{
			Table: model.LeadAnalysisReceipt{}.TableName(), Model: model.LeadAnalysisReceipt{}, TimeCol: "created_at",
			DefaultDays: 7, AutomaticDeletionApproved: true,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "lead_analysis_receipts_days", 7)
			},
		},
		{
			// PLT-01 读端已上线，180 天从宽定档（审计/对账长尾需要，2026-11-11 校准批裁决）。
			Table: model.PlatformLLMUsageRecord{}.TableName(), Model: model.PlatformLLMUsageRecord{}, TimeCol: "created_at",
			DefaultDays: 180,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "platform_llm_usage_records_days", 180)
			},
		},
		{
			// operation_logs 自动调度口径：repo.DeleteOldLogs 仍是手动端点
			// （controller/operation_log.go CleanLogs）的路径，本规格只补周期调度，
			// 人工端点与 repo 方法零改动。
			Table: model.OperationLog{}.TableName(), Model: model.OperationLog{}, TimeCol: "created_at",
			DefaultDays: 90,
			Days: func(ctx context.Context) int {
				return GlobalConfigParam().GetInt(ctx, "retention", "operation_logs_days", 90)
			},
		},
	}
}
