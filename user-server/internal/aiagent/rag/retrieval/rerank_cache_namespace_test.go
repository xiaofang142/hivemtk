package ragretrieval

import (
	"context"
	"errors"
	"testing"
)

// F-S072-01：HybridReranker 先用 RRF 给所有候选重打分，若 RRF 分与 Cross-Encoder
// 分共用同一缓存键，CE 会全部命中缓存、永不调用 delegate（hybrid 退化为纯 RRF）。
// 本用例钉住"delegate 必须被调用且最终分数来自 CE 的 0..1 分域"。
func TestHybridRerank_CrossEncoderDelegateRuns(t *testing.T) {
	mock := newMockReranker(map[string]float64{
		"d1": 0.95,
		"d2": 0.20,
		"d3": 0.80,
	})
	r := NewHybridReranker(60, mock, nil)
	docs := []RetrievedDoc{
		{ID: "d1", Score: 0.9, Source: "vector"},
		{ID: "d2", Score: 0.85, Source: "vector"},
		{ID: "d3", Score: 0.7, Source: "bm25"},
	}

	ranked, err := r.Rerank(context.Background(), "q", docs, 3)
	if err != nil {
		t.Fatalf("hybrid: %v", err)
	}
	if mock.calls() == 0 {
		t.Fatal("Cross-Encoder delegate 从未被调用：RRF 预填的分数被 CE 当成自己的缓存命中")
	}
	if len(ranked) == 0 {
		t.Fatal("无结果")
	}
	if ranked[0].ID != "d1" {
		t.Fatalf("首位应为 CE 分最高的 d1，got %s", ranked[0].ID)
	}
	if ranked[0].Score < 0.5 {
		t.Fatalf("首位分数 %.4f 仍是 RRF 量级（~1/61），CE 分数未生效", ranked[0].Score)
	}
}

// CE 失败路径同样要求 delegate 真的被调到（否则注入的错误永远不可达）。
func TestHybridRerank_CrossEncoderErrorReachesDelegate(t *testing.T) {
	mock := newMockReranker(map[string]float64{"d1": 0.9})
	mock.setErr(errors.New("service unavailable"))
	r := NewHybridReranker(60, mock, nil)
	docs := []RetrievedDoc{
		{ID: "d1", Score: 0.9, Source: "vector"},
		{ID: "d2", Score: 0.5, Source: "vector"},
	}
	if _, err := r.Rerank(context.Background(), "q", docs, 2); err != nil {
		t.Fatalf("CE 失败应降级而不是报错：%v", err)
	}
	if mock.calls() == 0 {
		t.Fatal("注入的 CE 错误从未被触达：delegate 未被调用")
	}
}
