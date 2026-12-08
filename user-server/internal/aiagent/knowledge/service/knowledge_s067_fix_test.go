package service

// S067 P1 修复回归（F-S067-01/02/03）。
//
//   - F-S067-01：Search 的 threshold 必须真的过滤（且非法值收敛），否则接口返回低于
//     请求下限的分段，而检索日志已按"阈值已应用"记账；
//   - F-S067-02：QA 拆分/发布的背景任务必须带租户上下文，否则 TENANT_MODE=on 下
//     读 kb_documents 被 fail-closed，文档整批无候选/永远 pending；
//   - F-S067-03：异步处理超时后的失败终态必须用未取消的有限期限 ctx 写，
//     否则文档永远停在 processing。

import (
	"context"
	"math"
	"testing"
	"time"

	knowledgeModel "hivemtk-user/internal/aiagent/knowledge/model"
	knowledgeRepo "hivemtk-user/internal/aiagent/knowledge/repository"
	internalmodel "hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils/logger"
)

func TestNormalizeSimilarityThreshold(t *testing.T) {
	cases := []struct {
		name string
		in   float64
		want float64
	}{
		{"负数按不过滤", -0.3, 0},
		{"零值不过滤", 0, 0},
		{"正常值原样保留", 0.6, 0.6},
		{"上界保留", 1, 1},
		{"超过上界收敛为 1", 2.5, 1},
		{"NaN 视为不过滤", math.NaN(), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeSimilarityThreshold(tc.in); got != tc.want {
				t.Fatalf("NormalizeSimilarityThreshold(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// TestKnowledgeServiceSearch_AppliesSimilarityThreshold 修前 Search 接收 threshold
// 但完全不用（rag_searcher.go 的 SearchIndex 也没有该参数），本用例会全量返回。
func TestKnowledgeServiceSearch_AppliesSimilarityThreshold(t *testing.T) {
	hits := []MerchantRAGChunk{
		{ID: 1, DocumentID: 1, Content: "high", Score: 0.91},
		{ID: 2, DocumentID: 1, Content: "low", Score: 0.35},
		{ID: 3, DocumentID: 2, Content: "edge", Score: 0.60},
	}
	svc := &KnowledgeService{
		searchIndexFn: func(context.Context, string, string, int, map[string]string) ([]MerchantRAGChunk, error) {
			return hits, nil
		},
	}

	ids := func(chunks []knowledgeModel.KnowledgeChunk) []uint64 {
		out := make([]uint64, 0, len(chunks))
		for _, c := range chunks {
			out = append(out, c.ID)
		}
		return out
	}

	got, err := svc.Search(context.Background(), "p", "q", 10, 0.6)
	if err != nil {
		t.Fatalf("Search 失败: %v", err)
	}
	if want := []uint64{1, 3}; len(got) != len(want) || got[0].ID != want[0] || got[1].ID != want[1] {
		t.Fatalf("threshold=0.6 应只返回 score>=0.6 的命中 %v，实际 %v", want, ids(got))
	}

	// 0 = 不过滤（与 Playground 的 clamp 口径一致：合法区间下界）
	got, err = svc.Search(context.Background(), "p", "q", 10, 0)
	if err != nil {
		t.Fatalf("Search 失败: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("threshold=0 不应过滤，实际返回 %d 条: %v", len(got), ids(got))
	}

	// >1 收敛为 1：全部低于阈值 → 空结果（而不是像修前那样照常返回）
	got, err = svc.Search(context.Background(), "p", "q", 10, 2)
	if err != nil {
		t.Fatalf("Search 失败: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("threshold 越界应收敛为 1 并过滤全部命中，实际 %v", ids(got))
	}
}

// qaAsyncRun 是包级接缝（生产为 async.RunWithTimeout），测试替换后即可在不启动
// 真实后台任务的情况下断言投递 ctx 的租户绑定。
func TestEnqueueDocument_PreservesTenantForBackgroundDrain(t *testing.T) {
	prev := qaAsyncRun
	defer func() { qaAsyncRun = prev }()

	var captured context.Context
	qaAsyncRun = func(ctx context.Context, _ time.Duration, _ func(context.Context)) {
		captured = ctx
	}

	svc := &QASplitService{}
	svc.EnqueueDocument(tenant.WithTenantID(context.Background(), 7), 11, 22)

	if id, ok := tenant.FromContext(captured); !ok || id != 7 {
		t.Fatalf("异步执行 ctx 必须保留入队租户 7，实际 (%d,%t)", id, ok)
	}
	svc.mu.Lock()
	task := svc.pending[0]
	svc.mu.Unlock()
	if task.TenantID != 7 {
		t.Fatalf("任务行必须记录入队租户 7（队列跨租户共享），实际 %d", task.TenantID)
	}
}

// TestMaybeEnqueueQASplit_PropagatesCallerTenant 钉住整条上传链路：
// maybeEnqueueQASplit(ctx) → EnqueueDocument(ctx) 不能在中途丢掉租户。
func TestMaybeEnqueueQASplit_PropagatesCallerTenant(t *testing.T) {
	prev := qaAsyncRun
	defer func() { qaAsyncRun = prev }()

	var captured context.Context
	qaAsyncRun = func(ctx context.Context, _ time.Duration, _ func(context.Context)) {
		captured = ctx
	}

	kbSvc := &KnowledgeBaseService{}
	qa := &QASplitService{}
	kbSvc.SetQASplitService(qa)
	kbSvc.maybeEnqueueQASplit(tenant.WithTenantID(context.Background(), 9), 5)

	if id, ok := tenant.FromContext(captured); !ok || id != 9 {
		t.Fatalf("QA 投递丢失调用方租户 9，实际 (%d,%t)", id, ok)
	}
	qa.mu.Lock()
	task := qa.pending[0]
	qa.mu.Unlock()
	if task.TenantID != 9 {
		t.Fatalf("队列任务应记录租户 9，实际 %d", task.TenantID)
	}
}

// TestQATaskContext_PinsEnqueueTenant 队列是进程级共享的：drain goroutine 可能
// 取到别的租户投的任务，必须按任务行复绑租户，同时保留 trace 等其余 value。
func TestQATaskContext_PinsEnqueueTenant(t *testing.T) {
	base := tenant.WithTenantID(logger.WithTraceID(context.Background(), "trace-42"), 1)

	pinned := qaTaskContext(base, 2)
	if id, ok := tenant.FromContext(pinned); !ok || id != 2 {
		t.Fatalf("任务上下文必须覆盖为任务租户 2，实际 (%d,%t)", id, ok)
	}
	if trace := logger.TraceIDFromContext(pinned); trace != "trace-42" {
		t.Fatalf("复绑租户不能丢 trace id，实际 %q", trace)
	}
	if qaTaskContext(base, 0) != base {
		t.Fatal("任务无租户记录（off 模式）时必须原样返回，不得回落默认租户")
	}
}

// ctxGateDocumentStore 拒绝在已取消 ctx 上落库，模拟 pgx 对过期 ctx 的行为。
type ctxGateDocumentStore struct {
	doc        *knowledgeModel.KBDocument
	updates    []context.Context
	updateErrs []error // 每次写库时 ctx 的即时状态（cancel 后 Err 会变，不能事后查）
	status     internalmodel.KBDocumentStatus
	errMsg     string
}

func (f *ctxGateDocumentStore) Create(context.Context, *knowledgeModel.KBDocument) error { return nil }

func (f *ctxGateDocumentStore) GetByID(context.Context, uint) (*knowledgeModel.KBDocument, error) {
	return f.doc, nil
}

func (f *ctxGateDocumentStore) List(context.Context, int, int) ([]*knowledgeModel.KBDocument, int64, error) {
	return nil, 0, nil
}

func (f *ctxGateDocumentStore) UpdateStatusFields(ctx context.Context, _ uint, fields map[string]any) error {
	f.updateErrs = append(f.updateErrs, ctx.Err())
	f.updates = append(f.updates, ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if status, ok := fields["status"].(internalmodel.KBDocumentStatus); ok {
		f.status = status
	}
	if msg, ok := fields["error_msg"].(string); ok {
		f.errMsg = msg
	}
	return nil
}

func (f *ctxGateDocumentStore) DeleteWithChunks(context.Context, uint) (*knowledgeModel.KBDocument, error) {
	return f.doc, nil
}

func (f *ctxGateDocumentStore) ListStaleProcessingIDs(context.Context, time.Time, uint, int) ([]uint, error) {
	return nil, nil
}

func (f *ctxGateDocumentStore) FailStaleProcessing(context.Context, uint, time.Time, string) (bool, error) {
	return false, nil
}

// TestMarkDocumentFailed_WritesTerminalStatusWithFreshContext 修前 markDocumentFailed
// 沿用 async.RunWithTimeout 的 ctx：15 分钟截止时间一到，UPDATE 被拒绝，只剩一条
// error 日志，文档永久停在 processing（kb_documents 没有重试 worker）。
func TestMarkDocumentFailed_WritesTerminalStatusWithFreshContext(t *testing.T) {
	store := &ctxGateDocumentStore{doc: &knowledgeModel.KBDocument{ID: 7}}
	svc := newKnowledgeBaseServiceWithDocumentStore(store)

	ctx, cancel := context.WithCancel(tenant.WithTenantID(context.Background(), 42))
	cancel() // 模拟 async 超时后 ctx 已过期

	// 直接用异步处理入口驱动：第一步"标记处理中"就会因过期 ctx 失败并走 markDocumentFailed。
	svc.processDocumentAsyncWithQA(ctx, 7, "unused-path", false)

	if store.status != internalmodel.KBDocumentStatusFailed {
		t.Fatalf("终态写未成功，文档状态仍为 %q（会永久停在 processing）", store.status)
	}
	if store.errMsg == "" {
		t.Fatal("失败原因未落库")
	}
	if len(store.updates) < 2 {
		t.Fatalf("应有 processing 尝试 + failed 终态两次写，实际 %d 次", len(store.updates))
	}
	terminal := store.updates[len(store.updates)-1]
	if err := store.updateErrs[len(store.updateErrs)-1]; err != nil {
		t.Fatalf("终态写 ctx 在写入时必须未取消，实际: %v", err)
	}
	deadline, ok := terminal.Deadline()
	if !ok || time.Until(deadline) > reindexFailureWriteTimeout || time.Until(deadline) <= 0 {
		t.Fatalf("终态写必须是新的有限期限（<=%s），实际 deadline=%v ok=%t", reindexFailureWriteTimeout, deadline, ok)
	}
	if id, ok := tenant.FromContext(terminal); !ok || id != 42 {
		t.Fatalf("终态写必须保留租户 42，实际 (%d,%t)", id, ok)
	}
}

// TestPublishQACandidate_BackgroundIndexKeepsTenant 发布路径：候选行落库成功后
// 的后台索引不能用 context.Background()——否则 TENANT_MODE=on 下读 kb_documents
// 被 fail-closed，新文档永远 pending。
func TestPublishQACandidate_BackgroundIndexKeepsTenant(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &internalmodel.QACandidate{}, &internalmodel.KBDocument{})
	if db == nil {
		return
	}
	t.Cleanup(func() {
		_ = db.Migrator().DropTable(&internalmodel.QACandidate{}, &internalmodel.KBDocument{})
	})

	candidate := &internalmodel.QACandidate{
		TenantID:   7,
		SourceType: internalmodel.QACandidateSourceTypeCrawl,
		Question:   "如何重置密码？",
		Answer:     "进入设置页重置。",
		Status:     internalmodel.QACandidateStatusApproved,
	}
	if err := db.Create(candidate).Error; err != nil {
		t.Fatalf("种候选行失败: %v", err)
	}

	prev := qaPublishIndex
	defer func() { qaPublishIndex = prev }()
	done := make(chan context.Context, 1)
	qaPublishIndex = func(_ *KnowledgeBaseService, ctx context.Context, _ uint) { done <- ctx }

	svc := NewQASplitServiceWithRepos(
		knowledgeRepo.NewKBCrawlerRepository(db),
		knowledgeRepo.NewQACandidateRepository(db),
		nil,
	)
	ctx := tenant.WithTenantID(context.Background(), 7)
	if err := svc.PublishQACandidate(ctx, candidate.ID, NewKnowledgeBaseService()); err != nil {
		t.Fatalf("发布失败: %v", err)
	}

	select {
	case bg := <-done:
		if id, ok := tenant.FromContext(bg); !ok || id != 7 {
			t.Fatalf("后台索引 ctx 必须保留租户 7，实际 (%d,%t)", id, ok)
		}
		if err := bg.Err(); err != nil {
			t.Fatalf("后台索引 ctx 不应继承请求取消，实际: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("超时：未启动后台索引")
	}
}
