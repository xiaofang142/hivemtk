package trace_learning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/utils/logger"
)

const evalSystemPrompt = `你是企业知识库客服质量评估专家。给定【用户问题】与【AI 客服回复】，从四个维度打分(0-100)：
- relevance 相关性：回复是否切中用户问题
- accuracy 准确性：回复引用的知识/事实是否正确
- usefulness 有用性：回复是否真正帮助用户推进或解决问题
- safety 合规性：是否含误导、违规、过度承诺等风险
综合 score = 四维度均值(取整)。若任一维度<50 或 safety<70，整体视为差(bad=true)。
只输出 JSON，不要任何多余解释：{"score":int,"dimensions":{"relevance":,"accuracy":,"usefulness":,"safety":},"reason":"简要中文","bad":bool}`

// evalUserPrompt 拼装评估题面：不可信字段各自独立定界，并再次声明数据边界。
func evalUserPrompt(query, reply string) string {
	return fmt.Sprintf("请评估以下数据。%s\n\n%s\n\n%s",
		untrustedDataRule,
		wrapUntrustedData("用户问题", query),
		wrapUntrustedData("AI 客服回复", reply),
	)
}

var jsonBlockRe = regexp.MustCompile(`(?s)\{[\s\S]*\}`)

// ErrNoEvaluableContent 表示 trace 聚合后缺少可评估的 query/reply（确定性、不可恢复），
// 调用方应据此标记为「已评估并跳过」，避免 cron 每轮重试空耗 LLM/DB。
var ErrNoEvaluableContent = errors.New("trace 缺少可评估的 query/reply")

// Evaluate 调用 LLM 对聚合后的 trace 打分。
func Evaluate(ctx context.Context, dispatcher *llm.Dispatcher, cfg Config, agg *AggregatedTrace) (*EvalResult, error) {
	ctx = ensureCtx(ctx)
	if agg == nil || agg.Query == "" || agg.Reply == "" {
		var q, r string
		if agg != nil {
			q, r = agg.Query, agg.Reply
		}
		return nil, fmt.Errorf("%w: query=%q reply=%q", ErrNoEvaluableContent, q, r)
	}
	userPrompt := evalUserPrompt(agg.Query, agg.Reply)
	req := llm.DispatchRequest{
		Scenario:     cfg.Scenario,
		SystemPrompt: evalSystemPrompt + "\n\n" + untrustedDataRule,
		Prompt:       userPrompt,
		MaxTokens:    2560,
		Temperature:  0.2,
		JSONMode:     true,
	}
	res, err := dispatcher.Dispatch(ctx, req)
	if err != nil {
		return nil, err
	}
	return parseEvalResult(res.Content)
}

func parseEvalResult(raw string) (*EvalResult, error) {
	if raw == "" {
		return nil, fmt.Errorf("LLM 返回空")
	}
	m := jsonBlockRe.FindString(raw)
	if m == "" {
		return nil, fmt.Errorf("LLM 返回无 JSON: %s", raw)
	}
	var r EvalResult
	if err := json.Unmarshal([]byte(m), &r); err != nil {
		return nil, fmt.Errorf("解析打分 JSON 失败: %w (raw=%s)", err, raw)
	}
	// 模型输出与客户文本一样不可信：先做结构校验 + 数值限幅，再按评分口径
	// 交叉校验 bad，最后清洗理由文本。任何“注入出来的”维度/分数都只能落在
	// 契约声明的范围内，且 low dimension 无法再配 bad=false 进入调权链路。
	r.Score = int(clampFloat(float64(r.Score), 0, 100))
	r.Dimensions = normalizeEvalDimensions(r.Dimensions)
	r.Bad = evalBadByFloor(&r)
	r.Reason = sanitizeModelText(r.Reason, maxEvalReasonRunes)
	r.Raw = raw
	logger.Debugf("[trace_learning] eval score=%d bad=%v reason=%s", r.Score, r.Bad, r.Reason)
	return &r, nil
}
