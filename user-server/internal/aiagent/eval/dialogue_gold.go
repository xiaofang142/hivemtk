package eval

// dialogue_gold.go T-P8-04：对话级 gold set 的类型、纯离线评分与运行器（LTC-15）。
//
// 为什么不用 Evaluator：它是单轮问答形状（candidate vs reference 一次打分），
// 装不下"一轮对话多回合 + 每回合期望动作"的对话级语义；
// 为什么不用 RagEvalRun：那是检索指标形状（recall/MRR/NDCG）。
// 本文件的评分只依赖 ChrFEvaluator（纯本地，无 LLM），CI 可跑。
//
// 评价维度（turn 级，只评 assistant 回合，user 回合是题面不参评）：
//  1. ChrF：候选回复 vs 标准回复的字符/词 n-gram F 分；
//  2. 关键词覆盖：MustContain 逐个 strings.Contains，空表 = 1.0；
//  3. 动作一致：候选 ExpectedAction == 标准 ExpectedAction，标准为空 = 跳过。
// composite = 0.5*chrf + 0.3*keycov + 0.2*action；动作跳过时按 /0.8 重归一。
//
// F-S065-02：reference 与 candidate 必须是两份独立输入。Turns 只作标准答案；
// Candidate 才是模型输出。没有 Candidate 时不评分、返回 fixture-selfcheck，
// 绝不能再把 Turns 同时当候选（那是 ChrF(text,text)=1 的恒等自评）。
// ReferenceIsBadCase 标记的样本（bad-case 回流，assistant 是已判坏的答案）
// 不进入任何评分聚合，避免把复述坏答案奖励成高分。

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"hivemtk-user/internal/model"
)

// DialogueTurnRoleUser / DialogueTurnRoleAssistant 回合角色。题面与作答的区分只看它。
const (
	DialogueTurnRoleUser      = "user"
	DialogueTurnRoleAssistant = "assistant"
)

// DialogueTurn 一次对话中的一个回合。
type DialogueTurn struct {
	Role           string `json:"role"`
	Text           string `json:"text"`
	ExpectedAction string `json:"expected_action,omitempty"`
	// ExpectedIntent 期望意图（P0-1 新增维度，可选）。非空时与候选回合的
	// ExpectedIntent 比对得 IntentHit；两相 transcript 都可带。
	ExpectedIntent string   `json:"expected_intent,omitempty"`
	MustContain    []string `json:"must_contain,omitempty"`
}

// DialogueSample 一条 gold 对话：标准 transcript + 候选 transcript（+ 可选退化对照）。
type DialogueSample struct {
	ID       string `json:"id"`
	Scene    string `json:"scene"`
	CaseID   string `json:"case_id,omitempty"`
	Label    string `json:"label,omitempty"`
	FixLayer string `json:"fix_layer,omitempty"`
	// Turns 标准 transcript（reference）。只作评分基准，绝不兼作 candidate。
	// Degraded 退化 transcript（与 Turns 等长对齐，user 回合原样，assistant 回合
	// 删关键词 + 翻动作，用于评测器反向对照）。Candidate 模型实际输出
	// （与 Turns 等长对齐）；为空 = 没有候选，本轮只能自检、不能产出评测分。
	Turns     []DialogueTurn `json:"turns"`
	Candidate []DialogueTurn `json:"candidate,omitempty"`
	Degraded  []DialogueTurn `json:"degraded,omitempty"`
	// ReferenceIsBadCase Turns 来自 bad-case 回流：assistant 是已判定为坏答案的
	// 生产输出，不是标准答案。此类样本不参与基线/退化任何聚合（否则会奖励复述
	// 坏答案），只保留来源可追溯性，等人工把它改写成真正的 reference。
	ReferenceIsBadCase bool `json:"reference_is_bad_case,omitempty"`
}

// DialogueTurnScore 单回合分数。
type DialogueTurnScore struct {
	Index         int     `json:"index"`
	Chrf          float64 `json:"chrf"`
	KeyCoverage   float64 `json:"key_coverage"`
	ActionMatch   bool    `json:"action_match"`
	ActionSkipped bool    `json:"action_skipped"`
	IntentHit     bool    `json:"intent_hit"`
	// IntentSkipped 该回合无期望意图标注（IntentHitRate 分母不含它）。
	IntentSkipped bool    `json:"intent_skipped"`
	Composite     float64 `json:"composite"`
}

// DialogueSampleScore 单样本分数。
type DialogueSampleScore struct {
	SampleID string `json:"sample_id"`
	// Scored false 表示该样本没有参与评分（无 candidate / bad-case reference /
	// 无 degraded 对照）。SkipReason 给出机器可读原因。
	Scored     bool                `json:"scored"`
	SkipReason string              `json:"skip_reason,omitempty"`
	Turns      []DialogueTurnScore `json:"turns,omitempty"`
	Composite  float64             `json:"composite"`
}

// DialogueGoldResult 一次评测运行的汇总。
type DialogueGoldResult struct {
	// Mode 本次运行性质（见 model.DialogueEvalMode*）：
	//   - candidate：至少一条真实候选参与评分，可作为评测读数；
	//   - fixture-selfcheck：没有候选，未产生任何评分；不得当评测分落库；
	//   - fixture-degraded-control：fixture 合成的错误候选，是评测器对照。
	Mode string `json:"mode"`
	// SampleCount 实际参评样本数（有 candidate 的样本）。
	SampleCount int `json:"sample_count"`
	// SkippedSampleCount 被跳过的样本数（无 candidate / bad-case / 无对照）。
	SkippedSampleCount int     `json:"skipped_sample_count"`
	CompositeAvg       float64 `json:"composite_avg"`
	KeyCoverageAvg     float64 `json:"key_coverage_avg"`
	ActionMatchRate    float64 `json:"action_match_rate"`
	// IntentHitRate 期望意图命中均分（P0-1 新增；无标注回合不计分母，无任何标注=1.0）。
	IntentHitRate float64               `json:"intent_hit_rate"`
	ChrfAvg       float64               `json:"chrf_avg"`
	Samples       []DialogueSampleScore `json:"samples"`
}

// ScoreDialogueTurn 评一个 assistant 回合：cand 是被测输出（真实 candidate 或
// degraded 对照），ref 是标准回合。两者必须来自独立 transcript；本函数不负责
// 生成候选，调用方也不得把 ref 原样传成 cand。ExpectedIntent 非空时参与 intent_hit
// 判定（P0-1：意图命中独立于动作一致，覆盖"回复像但判错意图"的失败形态）。
func ScoreDialogueTurn(chrf *ChrFEvaluator, cand, ref DialogueTurn) DialogueTurnScore {
	out := DialogueTurnScore{}
	out.Chrf = chrf.Score(cand.Text, ref.Text)
	out.KeyCoverage = keyCoverage(cand.Text, ref.MustContain)
	if strings.TrimSpace(ref.ExpectedAction) == "" {
		out.ActionSkipped = true
	} else {
		out.ActionMatch = strings.TrimSpace(cand.ExpectedAction) == strings.TrimSpace(ref.ExpectedAction)
	}
	if strings.TrimSpace(ref.ExpectedIntent) != "" {
		out.IntentSkipped = false
		out.IntentHit = strings.TrimSpace(cand.ExpectedIntent) == strings.TrimSpace(ref.ExpectedIntent)
	} else {
		out.IntentSkipped = true
	}
	actionScore := 0.0
	if out.ActionMatch {
		actionScore = 1.0
	}
	if out.ActionSkipped {
		out.Composite = (0.5*out.Chrf + 0.3*out.KeyCoverage) / 0.8
	} else {
		out.Composite = 0.5*out.Chrf + 0.3*out.KeyCoverage + 0.2*actionScore
	}
	return out
}

func keyCoverage(text string, must []string) float64 {
	if len(must) == 0 {
		return 1.0
	}
	hit := 0
	for _, k := range must {
		if k != "" && strings.Contains(text, k) {
			hit++
		}
	}
	return float64(hit) / float64(len(must))
}

// DialogueGoldPhase 评测相。Candidate 相评真实模型输出（s.Candidate）；
// DegradedControl 相评 fixture 合成的错误答案（s.Degraded）——后者只证明评测器
// 会掉分，不是模型质量读数。
type DialogueGoldPhase string

const (
	DialogueGoldPhaseCandidate       DialogueGoldPhase = model.DialogueEvalModeCandidate
	DialogueGoldPhaseDegradedControl DialogueGoldPhase = model.DialogueEvalModeDegradedControl
)

// RunDialogueGold 跑一批样本。Candidate 相只评 s.Candidate；没有 candidate 的样本
// 被跳过并计入 SkippedSampleCount，全部跳过的结果是 Mode=fixture-selfcheck
// （所有分数为 0，不产生恒 1.0 自评）。DegradedControl 相同：只评 s.Degraded。
//
// 长度/角色不一致直接报错，不静默截断（截断会把 fixture 腐烂藏起来）。
// ReferenceIsBadCase 样本无论哪一相一律跳过——它的 Turns 是坏答案，不是标准答案。
func RunDialogueGold(chrf *ChrFEvaluator, samples []DialogueSample, phase DialogueGoldPhase) (DialogueGoldResult, error) {
	out := DialogueGoldResult{Mode: model.DialogueEvalModeSelfCheck}
	if phase != DialogueGoldPhaseCandidate && phase != DialogueGoldPhaseDegradedControl {
		return out, fmt.Errorf("dialogue gold: 未知评测相 %q", phase)
	}
	actionHit, actionTotal := 0, 0
	intentHit, intentTotal := 0, 0
	for _, s := range samples {
		ss := DialogueSampleScore{SampleID: s.ID}
		if s.ReferenceIsBadCase {
			ss.SkipReason = "reference_is_bad_case"
			out.SkippedSampleCount++
			out.Samples = append(out.Samples, ss)
			continue
		}
		transcript, skipReason, err := dialogueCandidateTranscript(s, phase)
		if err != nil {
			return out, err
		}
		if skipReason != "" {
			ss.SkipReason = skipReason
			out.SkippedSampleCount++
			out.Samples = append(out.Samples, ss)
			continue
		}
		for i, ref := range s.Turns {
			if ref.Role != DialogueTurnRoleAssistant {
				continue
			}
			ts := ScoreDialogueTurn(chrf, transcript[i], ref)
			ts.Index = i
			ss.Turns = append(ss.Turns, ts)
			out.ChrfAvg += ts.Chrf
			out.KeyCoverageAvg += ts.KeyCoverage
			if !ts.ActionSkipped {
				actionTotal++
				if ts.ActionMatch {
					actionHit++
				}
			}
			if !ts.IntentSkipped {
				intentTotal++
				if ts.IntentHit {
					intentHit++
				}
			}
		}
		if len(ss.Turns) == 0 {
			ss.SkipReason = "no_assistant_turn"
			out.SkippedSampleCount++
			out.Samples = append(out.Samples, ss)
			continue
		}
		ss.Scored = true
		sum := 0.0
		for _, ts := range ss.Turns {
			sum += ts.Composite
		}
		ss.Composite = sum / float64(len(ss.Turns))
		out.CompositeAvg += ss.Composite
		out.SampleCount++
		out.Samples = append(out.Samples, ss)
	}
	if out.SampleCount > 0 {
		out.CompositeAvg /= float64(out.SampleCount)
		out.Mode = string(phase)
	}
	turns := 0
	for _, ss := range out.Samples {
		if ss.Scored {
			turns += len(ss.Turns)
		}
	}
	if turns > 0 {
		out.ChrfAvg /= float64(turns)
		out.KeyCoverageAvg /= float64(turns)
	}
	if actionTotal > 0 {
		out.ActionMatchRate = float64(actionHit) / float64(actionTotal)
	} else if out.SampleCount > 0 {
		out.ActionMatchRate = 1.0
	}
	if intentTotal > 0 {
		out.IntentHitRate = float64(intentHit) / float64(intentTotal)
	} else if out.SampleCount > 0 {
		out.IntentHitRate = 1.0
	}
	return out, nil
}

// dialogueCandidateTranscript 取出本相要评的候选 transcript。返回空 skipReason
// 表示可评；返回 error 表示样本结构已经坏了（长度/角色不对齐），不能静默评分。
func dialogueCandidateTranscript(s DialogueSample, phase DialogueGoldPhase) ([]DialogueTurn, string, error) {
	var cand []DialogueTurn
	switch phase {
	case DialogueGoldPhaseCandidate:
		if len(s.Candidate) == 0 {
			return nil, "no_candidate", nil
		}
		cand = s.Candidate
	case DialogueGoldPhaseDegradedControl:
		if len(s.Degraded) == 0 {
			return nil, "no_degraded_control", nil
		}
		cand = s.Degraded
	default:
		return nil, "", fmt.Errorf("dialogue gold: 未知评测相 %q", phase)
	}
	if len(cand) != len(s.Turns) {
		return nil, "", fmt.Errorf("dialogue gold: 样本 %s 候选长度 %d 与标准 %d 不一致",
			s.ID, len(cand), len(s.Turns))
	}
	for i := range s.Turns {
		if cand[i].Role != s.Turns[i].Role {
			return nil, "", fmt.Errorf("dialogue gold: 样本 %s 候选第 %d 回合 role=%q 与标准 %q 不一致",
				s.ID, i, cand[i].Role, s.Turns[i].Role)
		}
	}
	return cand, "", nil
}

// BadCaseToDialogueSample 把一条 bad-case 导出转成 gold 样本（T-P8-03 → T-P8-04 的送料口）。
//
// bad-case 是单轮形状（一问一答），转出来是单 assistant 回合样本；但 assistant
// 文本是**已判定为坏答案**的生产输出（F-S065-02 二阶缺陷），所以：
//   - ReferenceIsBadCase=true：不得进入任何评分聚合，避免奖励复述坏答案；
//   - Candidate 为空：它不是模型候选，只是坏答案样本，不能自评；
//   - 动作期望未知（置空 = 评分跳过动作维），关键词表为空。
//
// LabelNote 是标准答案的注脚，收进 Label 供人工复核，不进自动评分。
// 这类样本目前只做「待人工改写 reference」的队列；人工把 assistant 改成正确
// reference 后才应清掉标记进入评测。
func BadCaseToDialogueSample(b *model.BadCase) DialogueSample {
	if b == nil {
		return DialogueSample{}
	}
	return DialogueSample{
		ID:       "badcase-" + b.ID,
		Scene:    "badcase",
		CaseID:   b.ID,
		Label:    b.Label,
		FixLayer: b.FixLayer,
		// Turns 里的 assistant 是坏答案，不是标准答案。
		ReferenceIsBadCase: true,
		Turns: []DialogueTurn{
			{Role: DialogueTurnRoleUser, Text: b.QueryText},
			{Role: DialogueTurnRoleAssistant, Text: b.AnswerText},
		},
	}
}

// LoadDialogueGold 从 JSON 文件读样本集。
func LoadDialogueGold(path string) ([]DialogueSample, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("dialogue gold: 读 %s 失败：%w", path, err)
	}
	var samples []DialogueSample
	if err := json.Unmarshal(raw, &samples); err != nil {
		return nil, fmt.Errorf("dialogue gold: 解析 %s 失败：%w", path, err)
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("dialogue gold: %s 为空", path)
	}
	return samples, nil
}

// ToRunRecord 把一次运行汇总转成入库行。Details 压逐样本明细，反向掉分定位到样本靠它。
func (r DialogueGoldResult) ToRunRecord(name string) model.DialogueEvalRun {
	details, _ := json.Marshal(r.Samples)
	return model.DialogueEvalRun{
		Name:            name,
		Mode:            r.Mode,
		SampleCount:     r.SampleCount,
		CompositeAvg:    r.CompositeAvg,
		KeyCoverageAvg:  r.KeyCoverageAvg,
		ActionMatchRate: r.ActionMatchRate,
		ChrfAvg:         r.ChrfAvg,
		Details:         string(details),
	}
}
