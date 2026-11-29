package repository

import (
	"testing"

	"hivemtk-user/internal/model"
)

// 智能体专属 FAQ 与全局共享 FAQ 同层同强度时，专属答案必须优先：共享种子
// 靠历史 hit_count 压过专属知识，会让智能体答非所问（官网 E2E：问项目，
// 答平台介绍）。分数/置信度仍只在同范围条目之间决胜。
func TestScoreFAQCandidates_AgentBoundBeatsSharedOnSameStrength(t *testing.T) {
	enabled := true
	agentID := uint(42)
	shared := model.FAQEntry{
		ID: 1, Question: "HiveMTK 是什么", Answer: "平台通用介绍",
		Keywords: []string{"是什么", "介绍", "项目"}, Confidence: 0.95,
		HitCount: 787, Enabled: &enabled,
	}
	bound := model.FAQEntry{
		ID: 2, AgentID: &agentID, Question: "HiveMTK 是什么？", Answer: "本智能体专属答案",
		Keywords: []string{"是什么", "介绍", "项目"}, Confidence: 0.95,
		HitCount: 0, Enabled: &enabled,
	}

	ranked, err := ScoreFAQCandidates(nil, []model.FAQEntry{shared, bound}, "介绍下项目", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(ranked) != 2 {
		t.Fatalf("应命中两条，实际 %d", len(ranked))
	}
	if ranked[0].ID != bound.ID {
		t.Fatalf("同层同强度应优先智能体专属 FAQ，实际 top=%d（shared 排前）", ranked[0].ID)
	}
	if ranked[1].ID != shared.ID {
		t.Fatalf("共享 FAQ 应在专属之后，实际 %+v", ranked)
	}
}
