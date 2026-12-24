package ragretrieval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

type retrievalObservationWriter interface {
	CreateObservation(context.Context, *model.KnowledgeSearchLog) error
}

type retrievalPhase struct {
	started, completed time.Time
	failed             bool
	// err 保留失败原因，随 retrieval_<phase> 轨迹节点落库。
	// 2026-11-29 E2E：embedding 失败只写 {"failed":true}，排障必须回捞进程日志，
	// 轨迹本身无法回答「为什么降级」。这里只存错误串（不含 query/文档内容）。
	err string
}

func (p *retrievalPhase) elapsed() *int64 {
	if p == nil {
		return nil
	}
	duration := p.completed.Sub(p.started).Milliseconds()
	return &duration
}

type retrievalOperation struct {
	started, completed                              time.Time
	embedding, vector, keyword, rrf, rerank, parent *retrievalPhase
}

// RetrievalObservationStats 显示观测覆盖损失，不把日志队列当业务可靠队列。
type RetrievalObservationStats struct {
	Persisted, Failed, Dropped, InFlight uint64
}

type retrievalObservationCounters struct {
	persisted, failed, dropped, inFlight atomic.Uint64
}

func (h *HybridSearcher) ObservationStats() RetrievalObservationStats {
	return RetrievalObservationStats{
		Persisted: h.observationCounts.persisted.Load(), Failed: h.observationCounts.failed.Load(),
		Dropped: h.observationCounts.dropped.Load(), InFlight: h.observationCounts.inFlight.Load(),
	}
}

func retrievalObservationContext(ctx context.Context) (context.Context, bool) {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return nil, false
	}
	id := tenant.WriteTenantID(ctx)
	if id == 0 {
		return nil, false
	}
	c := tracing.CarrierFromContext(ctx).Child()
	if c.TenantID != 0 && c.TenantID != id {
		return nil, false
	}
	c.TenantID = id
	// 缺少会话边界时不借用父载体的轮次；知识查询本身仍可按租户记录。
	if c.GroupCode == "" || c.AccountID == "" || c.ConversationID == "" {
		c.TurnID = ""
		c.AnswerAttempt = 0
	}
	return tracing.WithCarrier(tenant.OnlyTenant(context.Background(), id), c), true
}

func (h *HybridSearcher) observeSearch(ctx context.Context, query, productID string, topK, vectorCount, keywordCount, fusedCount, rerankCount int, operation retrievalOperation) {
	observedCtx, ok := retrievalObservationContext(ctx)
	if !ok {
		return
	}
	c := tracing.CarrierFromContext(observedCtx)
	hash := sha256.Sum256([]byte(query))
	row := &model.KnowledgeSearchLog{
		TenantID: c.TenantID, ProductID: productID, QueryHash: hex.EncodeToString(hash[:]), QueryChars: utf8.RuneCountInString(query),
		TraceID: c.TraceID, TurnID: c.TurnID, Channel: c.GroupCode, AccountID: c.AccountID, ConversationID: c.ConversationID, AnswerAttempt: c.AnswerAttempt,
		TimingVersion: tracing.TimingVersion, DurationMeasured: true, StartedAt: &operation.started, CompletedAt: &operation.completed,
		LatencyMs: int(operation.completed.Sub(operation.started).Milliseconds()), TopK: topK, ResultCount: fusedCount, Source: "hybrid",
		EmbeddingLatencyMs: operation.embedding.elapsed(), VectorLatencyMs: operation.vector.elapsed(), BM25LatencyMs: operation.keyword.elapsed(),
		RRFLatencyMs: operation.rrf.elapsed(), RerankLatencyMs: operation.rerank.elapsed(), ParentLatencyMs: operation.parent.elapsed(),
		VectorCount: vectorCount, BM25Count: keywordCount, FusedCount: fusedCount, RerankCount: rerankCount,
		EmbeddingFailed: phaseFailed(operation.embedding), VectorFailed: phaseFailed(operation.vector), BM25Failed: phaseFailed(operation.keyword), RerankFailed: phaseFailed(operation.rerank),
	}
	if fusedCount > 0 {
		row.Hit = 1
	}
	if h.observationWriter == nil && c.TraceID == "" {
		return
	}
	h.observationOnce.Do(func() { h.observationSlots = make(chan struct{}, 4) })
	select {
	case h.observationSlots <- struct{}{}:
	default:
		h.observationCounts.dropped.Add(1)
		logger.Ctx(observedCtx).Warn().Msg("retrieval observation capacity exhausted; coverage reduced")
		return
	}
	h.observationCounts.inFlight.Add(1)
	utils.SafeGo(observedCtx, "retrieval.observe", func(parent context.Context) {
		defer func() {
			// 先记失败、后减并发：反过来的话，外部一旦观察到 InFlight==0 就可能
			// 认为「这一轮已经结算完」，而 Failed 还没 +1（统计看到全零）。
			// 观测计数的顺序本身就是契约，不是实现细节。
			if recover() != nil {
				h.observationCounts.failed.Add(1)
				logger.Ctx(parent).Warn().Msg("retrieval observation write panicked; coverage reduced")
			}
			<-h.observationSlots
			h.observationCounts.inFlight.Add(^uint64(0))
		}()
		writeCtx, cancel := context.WithTimeout(parent, 2*time.Second)
		defer cancel()
		// 包括未初始化追踪sink时的兼容直写，也不能阻塞检索调用方。
		if err := recordRetrievalPhases(writeCtx, row, operation); err != nil {
			h.observationCounts.failed.Add(1)
			logger.Ctx(parent).Warn().Msg("retrieval phase observation failed; coverage reduced")
			return
		}
		if h.observationWriter == nil {
			return
		}
		if err := h.observationWriter.CreateObservation(writeCtx, row); err != nil {
			h.observationCounts.failed.Add(1)
			logger.Ctx(parent).Warn().Msg("retrieval observation write failed; coverage reduced")
			return
		}
		h.observationCounts.persisted.Add(1)
	})
}

func recordRetrievalPhases(ctx context.Context, row *model.KnowledgeSearchLog, operation retrievalOperation) error {
	if row.TraceID == "" || row.Channel == "" || row.AccountID == "" || row.ConversationID == "" {
		return nil
	}
	for _, step := range []struct {
		name  string
		phase *retrievalPhase
	}{
		{name: "embedding", phase: operation.embedding}, {name: "vector", phase: operation.vector},
		{name: "keyword", phase: operation.keyword}, {name: "rrf", phase: operation.rrf},
		{name: "rerank", phase: operation.rerank}, {name: "parent", phase: operation.parent},
	} {
		if step.phase == nil {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		status := tracing.StatusOk
		abnormal, errText := "", ""
		if step.phase.failed {
			status = tracing.StatusAbnormal
			abnormal = "retrieval_" + step.name + "_failed"
			errText = capRetrievalTraceError(step.phase.err)
		}
		output := map[string]any{"failed": step.phase.failed}
		if errText != "" {
			output["error"] = errText
		}
		if err := tracing.RecordNodeContext(ctx, tracing.NodeSpan{
			Node: "retrieval_" + step.name, NodeOrder: 2,
			StartedAt: &step.phase.started, CompletedAt: &step.phase.completed,
			DurationMeasured: true, DurationMs: *step.phase.elapsed(), Status: status,
			Abnormal: abnormal,
			Error:    errText,
			Input:    map[string]any{"query_hash": row.QueryHash, "product_id": row.ProductID},
			Output:   output,
		}); err != nil {
			return err
		}
	}
	return nil
}

func phaseFailed(phase *retrievalPhase) bool { return phase != nil && phase.failed }

// capRetrievalTraceError 把阶段错误收敛成可落库的单行短文本：
// 上游 HTTP 错误可能带整段响应体/多行栈，原样写 message_trace 会放大表体积；
// 换行也会破坏按行排障。只保留前 500 字节，按 UTF-8 边界截断。
func capRetrievalTraceError(s string) string {
	s = redactRetrievalTraceError(s)
	s = strings.TrimSpace(strings.NewReplacer(string(rune(13)), " ", string(rune(10)), " ").Replace(s))
	if len(s) <= 500 {
		return s
	}
	cut := 500
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// 轨迹错误可能来自上游 HTTP 客户端，包含完整 URL/请求头/响应体；只截断不脱敏
// 会把 api_key/token/Bearer 等写进长期保留的 message_trace。这里先做最小集合脱敏。
var (
	reTraceBasic        = regexp.MustCompile(`(?i)basic\s+[A-Za-z0-9+/=]+`)
	reTraceAuthHeader   = regexp.MustCompile(`(?i)(authorization|proxy-authorization)\s*:\s*[^\r\n]+`)
	reTraceCookieHeader = regexp.MustCompile(`(?i)(cookie|set-cookie)\s*:\s*[^\r\n]+`)
	reTraceBearer       = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-+/=]+`)
	reTraceSK           = regexp.MustCompile(`sk-[A-Za-z0-9._\-]{6,}`)
	reTraceURLUser      = regexp.MustCompile(`(?i)(https?://)[^/@\s]+@`)
	reTraceKV           = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_])(api[_-]?key|access[_-]?token|client[_-]?secret|refresh_token|id_token|token|secret|password|passwd|pwd|key|apikey|x-api-key|session|cookie)=([^&\s"'{}]+)`)
	reTraceJSONKV       = regexp.MustCompile(`(?i)"(api[_-]?key|access[_-]?token|client[_-]?secret|refresh_token|id_token|token|secret|password|passwd|pwd|key|apikey|x-api-key|session|cookie)"\s*:\s*"[^"]*"`)
	reTraceQuotedKV     = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_])(api[_-]?key|access[_-]?token|client[_-]?secret|refresh_token|id_token|token|secret|password|passwd|pwd|key|apikey|x-api-key|session|cookie)=("[^"]*"|'[^']*')`)
)

func redactRetrievalTraceError(s string) string {
	s = reTraceAuthHeader.ReplaceAllString(s, "${1}: [REDACTED]")
	s = reTraceCookieHeader.ReplaceAllString(s, "${1}: [REDACTED]")
	s = reTraceBasic.ReplaceAllString(s, "Basic [REDACTED]")
	s = reTraceBearer.ReplaceAllString(s, "Bearer [REDACTED]")
	s = reTraceURLUser.ReplaceAllString(s, "${1}[REDACTED]@")
	s = reTraceSK.ReplaceAllString(s, "sk-[REDACTED]")
	s = reTraceKV.ReplaceAllString(s, "${1}${2}=[REDACTED]")
	s = reTraceQuotedKV.ReplaceAllString(s, "${1}${2}=[REDACTED]")
	s = reTraceJSONKV.ReplaceAllString(s, `"${1}":"[REDACTED]"`)
	return s
}
