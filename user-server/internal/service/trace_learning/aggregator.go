package trace_learning

import (
	"context"
	"encoding/json"

	"hivemtk-user/internal/pkg/utils/logger"

	"hivemtk-user/internal/repository"
)

func AggregateTrace(ctx context.Context, repo *repository.TraceLearningRepository, traceID string) (*AggregatedTrace, error) {
	ctx = ensureCtx(ctx)
	spans, err := repo.ListTraceSpans(ctx, traceID)
	if err != nil {
		return nil, err
	}
	if len(spans) == 0 {
		return nil, nil
	}
	agg := &AggregatedTrace{TraceID: traceID}
	for _, s := range spans {
		if agg.ConversationID == "" {
			agg.ConversationID = s.ConversationID
		}
		if agg.Channel == "" {
			agg.Channel = s.GroupCode
		}
		if s.Status == "abnormal" {
			agg.HasAbnormal = true
		}
		switch s.Node {
		case "ingest":
			agg.Query = extractContent(s.Input)
		case "ai_dispatch":
			out := map[string]any{}
			_ = json.Unmarshal([]byte(s.Output), &out)
			if r, ok := out["reply"].(string); ok {
				agg.Reply = r
			}
			if rc, ok := out["recalled_chunk_ids"].([]any); ok {
				for _, v := range rc {
					if id, ok := v.(string); ok && id != "" {
						agg.RecalledChunkIDs = append(agg.RecalledChunkIDs, id)
					}
				}
			}
		}
	}
	agg.RecalledChunkIDs = dedupeStrings(agg.RecalledChunkIDs)
	if agg.Query == "" && agg.ConversationID != "" {
		content, err := repo.RecentHubContent(ctx, agg.ConversationID, "inbound")
		if err != nil {
			logger.Warnf("[trace_learning] 兜底查询 inbound 失败 conv=%s: %v", agg.ConversationID, err)
		}
		agg.Query = content
	}
	if agg.Reply == "" && agg.ConversationID != "" {
		content, err := repo.RecentHubContent(ctx, agg.ConversationID, "outbound")
		if err != nil {
			logger.Warnf("[trace_learning] 兜底查询 outbound 失败 conv=%s: %v", agg.ConversationID, err)
		}
		agg.Reply = content
	}
	return agg, nil
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return in
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

func extractContent(input string) string {
	if input == "" {
		return ""
	}
	m := map[string]any{}
	if err := json.Unmarshal([]byte(input), &m); err != nil {
		return ""
	}
	if c, ok := m["content"].(string); ok {
		return c
	}
	return ""
}
