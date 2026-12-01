package model

import "time"

// 运行模式（F-S065-02）。Mode 是本表区分「真实评测读数」与「fixture 自检/对照」的唯一
// 机器可读标记：只有 candidate 行是模型输出参与评分的读数，其余模式不得被发布门禁/
// dashboard 当作质量分。
const (
	// DialogueEvalModeCandidate 至少一条真实候选（模型输出）参与评分。
	DialogueEvalModeCandidate = "candidate"
	// DialogueEvalModeSelfCheck 没有任何候选，只验证 fixture/评测器结构；不落库为评测分。
	DialogueEvalModeSelfCheck = "fixture-selfcheck"
	// DialogueEvalModeDegradedControl fixture 合成的错误答案（退化对照），用于证明
	// 评测器会掉分，不是模型质量读数。
	DialogueEvalModeDegradedControl = "fixture-degraded-control"
	// DialogueEvalModeLegacy 迁移前历史行（Mode 为空且不是恒 1.0 自评）。
	DialogueEvalModeLegacy = "legacy"
	// DialogueEvalModeLegacySelfScore 迁移前由 reference 自评产生的恒 1.0 行。
	// 只做读取期标注，不修改库内历史值；消费方应把它当不可信读数。
	DialogueEvalModeLegacySelfScore = "legacy-selfscore"
)

// DialogueEvalRun 对话级 gold set 评测的一次运行记录（T-P8-04，LTC-15）。
//
// RagEvalRun（表 rag_eval_runs）是 RAG 检索指标形状（recall/MRR/NDCG），
// 装不下"一轮对话多回合 + 关键词覆盖 + 期望动作"这类对话级分数，
// 所以对话级基线另起一张表。这里的每一行 = 一次离线评测的汇总；
// 逐样本明细压在 Details（JSON），查"哪一轮掉分"读它，不另建明细表
// （样本数是个位数量级，明细拆表是过度设计）。
type DialogueEvalRun struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`

	// Name 本次运行名（惯例：gold-baseline-<日期> / gold-degraded-<日期>）。
	Name string `gorm:"type:varchar(128);index" json:"name"`

	// Mode 运行性质（见 DialogueEvalMode* 常量）。历史行迁移后为空，读取时由
	// service 标注 legacy / legacy-selfscore，不依赖回填 SQL。
	Mode string `gorm:"type:varchar(32);default:''" json:"mode,omitempty"`

	// Ephemeral 本次响应里的自检标记行：没有候选时只用于说明「未评测」，
	// 不写库（gorm:"-"），因此没有 ID。历史/正常行该字段始终为 false。
	Ephemeral bool `gorm:"-" json:"ephemeral,omitempty"`

	// SampleCount 参评样本数（fixture 里的对话条数）。
	SampleCount int `json:"sample_count"`

	// CompositeAvg 综合分均值（turn 级 composite 再按样本平均）。
	CompositeAvg float64 `gorm:"type:decimal(6,4);default:0" json:"composite_avg"`
	// KeyCoverageAvg 关键词覆盖率均值。
	KeyCoverageAvg float64 `gorm:"type:decimal(6,4);default:0" json:"key_coverage_avg"`
	// ActionMatchRate 期望动作一致率（只统计动作非空的回合）。
	ActionMatchRate float64 `gorm:"type:decimal(6,4);default:0" json:"action_match_rate"`
	// IntentHitRate 期望意图命中均分（P0-1 新增；无标注回合不计分母，全无标注=1.0）。
	IntentHitRate float64 `gorm:"type:decimal(6,4);default:0" json:"intent_hit_rate"`
	// ChrfAvg ChrF 均值。
	ChrfAvg float64 `gorm:"type:decimal(6,4);default:0" json:"chrf_avg"`

	// Details 逐样本明细 JSON（[]eval.DialogueSampleScore），反向掉分定位到样本靠它。
	Details string `gorm:"type:text" json:"details,omitempty"`

	CreatedAt time.Time `gorm:"autoCreateTime;index" json:"created_at"`
}

// TableName 对话级评测运行表。
func (DialogueEvalRun) TableName() string { return "dialogue_eval_runs" }
