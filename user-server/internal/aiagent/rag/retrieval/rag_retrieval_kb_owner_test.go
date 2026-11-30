package ragretrieval_test

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/agent/tooluse"
	ragretrieval "hivemtk-user/internal/aiagent/rag/retrieval"
	"hivemtk-user/internal/pkg/tenant"
)

type ownerTestVectorizer struct{ dim int }

func (v ownerTestVectorizer) EmbedText(text string) ([]float32, error) {
	if text == "" {
		return nil, fmt.Errorf("text cannot be empty")
	}
	vec := make([]float32, v.dim)
	val := float32(1.0 / math.Sqrt(float64(v.dim)))
	for i := range vec {
		vec[i] = val
	}
	return vec, nil
}

func (v ownerTestVectorizer) EmbedBatch(texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		vec, err := v.EmbedText(text)
		if err != nil {
			return nil, err
		}
		out[i] = vec
	}
	return out, nil
}

func (v ownerTestVectorizer) GetDimension() int { return v.dim }
func (v ownerTestVectorizer) ValidateEmbedding(embedding []float32) bool {
	return len(embedding) == v.dim
}

// TestRagRetrieval_SearchEnforcesKBOwnership F-S072-07：
// InMemoryStorage.GetKnowledgeBase 不按 OwnerID 过滤，Search 必须在读缓存/索引之前
// 自行校验归属：私有库仅本人可读，公开库任何调用方可读，身份缺失一律 fail-closed。
func TestRagRetrieval_SearchEnforcesKBOwnership(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	storage := ragretrieval.NewInMemoryStorage()
	service := ragretrieval.NewRagRetrievalService(
		ownerTestVectorizer{dim: 32},
		ragretrieval.NewInMemoryIndexManager(32),
		storage,
		ragretrieval.NewInMemoryCache(),
		&ragretrieval.RetrievalConfig{
			MaxQueryLength: 1000, DefaultTopK: 5, DefaultSimilarityThreshold: 0.1, MinSimilarityThreshold: 0.1,
			MaxChunkSize: 1000, DefaultChunkOverlap: 100, MaxDocLength: 10000, CacheTTL: time.Minute,
		},
	)

	ctxU1 := tooluse.WithToolContext(context.Background(), &tooluse.ToolContext{CallerID: "u1"})
	ctxU2 := tooluse.WithToolContext(context.Background(), &tooluse.ToolContext{CallerID: "u2"})
	ctxUID2 := tooluse.WithToolContext(context.Background(), &tooluse.ToolContext{UserID: 2})
	unbound := context.Background()

	for _, tc := range []struct {
		id       string
		ownerID  string
		isPublic bool
		ctx      context.Context
	}{
		{id: "kb_u1", ownerID: "u1", ctx: ctxU1},
		{id: "kb_u2", ownerID: "u2", ctx: ctxU2},
		{id: "kb_public", ownerID: "u1", isPublic: true, ctx: ctxU1},
		{id: "kb_uid2", ownerID: "2", ctx: ctxUID2},
		{id: "kb_noowner", ctx: ctxU1},
	} {
		if err := service.CreateKnowledgeBase(tc.ctx, ragretrieval.KnowledgeBaseInfo{
			ID: tc.id, OwnerID: tc.ownerID, IsPublic: tc.isPublic,
		}); err != nil {
			t.Fatalf("CreateKnowledgeBase(%s): %v", tc.id, err)
		}
		if err := service.IndexDocuments(tc.ctx, tc.id, []ragretrieval.Document{
			{ID: tc.id + "-doc", Content: "归属测试文档 " + tc.id},
		}); err != nil {
			t.Fatalf("IndexDocuments(%s): %v", tc.id, err)
		}
	}

	cases := []struct {
		name    string
		ctx     context.Context
		kbID    string
		wantErr bool
	}{
		{"本人读私有库", ctxU2, "kb_u2", false},
		{"猜 ID 读他人私有库", ctxU2, "kb_u1", true},
		{"读公开库", ctxU2, "kb_public", false},
		{"无身份读他人私有库", unbound, "kb_u1", true},
		{"无身份读无主私有库", unbound, "kb_noowner", true},
		{"无身份读公开库", unbound, "kb_public", false},
		{"UserID 数字串作为身份", ctxUID2, "kb_uid2", false},
		{"UserID 数字串不得读他人库", ctxUID2, "kb_u2", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.Search(tc.ctx, tc.kbID, "归属", ragretrieval.SearchParams{TopK: 5, SimilarityThreshold: 0.1})
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "access denied") {
					t.Fatalf("期望拒绝访问，实际 err=%v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("期望可读，实际 err=%v", err)
			}
		})
	}
}
