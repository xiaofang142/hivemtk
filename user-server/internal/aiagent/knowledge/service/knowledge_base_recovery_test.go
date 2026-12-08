package service

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	knowledgeModel "hivemtk-user/internal/aiagent/knowledge/model"
)

type sweepDocumentStore struct {
	processing map[uint]time.Time
	failed     map[uint]string
	failErrors map[uint]error
}

func newSweepDocumentStore() *sweepDocumentStore {
	return &sweepDocumentStore{
		processing: map[uint]time.Time{},
		failed:     map[uint]string{},
		failErrors: map[uint]error{},
	}
}

func (s *sweepDocumentStore) Create(context.Context, *knowledgeModel.KBDocument) error { return nil }

func (s *sweepDocumentStore) GetByID(context.Context, uint) (*knowledgeModel.KBDocument, error) {
	return nil, nil
}

func (s *sweepDocumentStore) List(context.Context, int, int) ([]*knowledgeModel.KBDocument, int64, error) {
	return nil, 0, nil
}

func (s *sweepDocumentStore) UpdateStatusFields(context.Context, uint, map[string]any) error {
	return nil
}

func (s *sweepDocumentStore) DeleteWithChunks(context.Context, uint) (*knowledgeModel.KBDocument, error) {
	return nil, nil
}

func (s *sweepDocumentStore) ListStaleProcessingIDs(_ context.Context, cutoff time.Time, afterID uint, limit int) ([]uint, error) {
	ids := make([]uint, 0, len(s.processing))
	for id, updatedAt := range s.processing {
		if id > afterID && updatedAt.Before(cutoff) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

func (s *sweepDocumentStore) FailStaleProcessing(_ context.Context, id uint, cutoff time.Time, errMsg string) (bool, error) {
	if err := s.failErrors[id]; err != nil {
		return false, err
	}
	updatedAt, ok := s.processing[id]
	if !ok || !updatedAt.Before(cutoff) {
		return false, nil
	}
	delete(s.processing, id)
	s.failed[id] = errMsg
	return true, nil
}

type sweepConfigReader struct {
	timeout time.Duration
}

func (sweepConfigReader) GetInt(context.Context, string, string, int) int { return 0 }

func (sweepConfigReader) GetFloat(context.Context, string, string, float64) float64 { return 0 }

func (sweepConfigReader) GetBool(context.Context, string, string, bool) bool { return false }

func (r sweepConfigReader) GetDuration(_ context.Context, group, key string, fallback time.Duration) time.Duration {
	if group == "knowledge" && key == "async_processing_timeout" {
		return r.timeout
	}
	return fallback
}

func TestSweepStaleProcessingDocuments_MarksOnlyExpiredProcessing(t *testing.T) {
	now := time.Now()
	store := newSweepDocumentStore()
	store.processing[1] = now.Add(-40 * time.Minute)
	store.processing[2] = now.Add(-5 * time.Minute)
	store.processing[3] = now.Add(-35 * time.Minute)
	store.processing[4] = now.Add(-25 * time.Minute)
	svc := newKnowledgeBaseServiceWithDocumentStore(store)

	marked, err := svc.SweepStaleProcessingDocuments(context.Background())
	if err != nil {
		t.Fatalf("扫描: %v", err)
	}
	if marked != 2 {
		t.Fatalf("默认 15 分钟预算下应收敛 2 篇，实际 %d", marked)
	}
	for _, id := range []uint{1, 3} {
		if store.failed[id] == "" {
			t.Fatalf("文档 %d 应有失败原因", id)
		}
	}
	for _, id := range []uint{2, 4} {
		if _, ok := store.processing[id]; !ok {
			t.Fatalf("未超过两倍预算的文档 %d 不得被收敛", id)
		}
	}
}

func TestSweepStaleProcessingDocuments_ThresholdFollowsConfiguredTimeout(t *testing.T) {
	previous := globalReader
	SetConfigReader(sweepConfigReader{timeout: 10 * time.Minute})
	t.Cleanup(func() { SetConfigReader(previous) })

	store := newSweepDocumentStore()
	store.processing[9] = time.Now().Add(-25 * time.Minute)
	svc := newKnowledgeBaseServiceWithDocumentStore(store)

	marked, err := svc.SweepStaleProcessingDocuments(context.Background())
	if err != nil {
		t.Fatalf("扫描: %v", err)
	}
	if marked != 1 {
		t.Fatalf("10 分钟预算下 25 分钟无进展应收敛，实际 %d", marked)
	}
}

func TestSweepStaleProcessingDocuments_PaginatesAllRows(t *testing.T) {
	store := newSweepDocumentStore()
	now := time.Now()
	for id := uint(1); id <= 250; id++ {
		store.processing[id] = now.Add(-time.Hour)
	}
	svc := newKnowledgeBaseServiceWithDocumentStore(store)

	marked, err := svc.SweepStaleProcessingDocuments(context.Background())
	if err != nil {
		t.Fatalf("扫描: %v", err)
	}
	if marked != 250 || len(store.failed) != 250 {
		t.Fatalf("应跨批次收敛全部 250 篇，实际 marked=%d failed=%d", marked, len(store.failed))
	}
}

func TestSweepStaleProcessingDocuments_ContinuesAfterRowError(t *testing.T) {
	store := newSweepDocumentStore()
	now := time.Now()
	store.processing[1] = now.Add(-time.Hour)
	store.processing[2] = now.Add(-time.Hour)
	store.failErrors[2] = errors.New("写库失败")
	svc := newKnowledgeBaseServiceWithDocumentStore(store)

	marked, err := svc.SweepStaleProcessingDocuments(context.Background())
	if err == nil {
		t.Fatal("单行写库失败必须上报")
	}
	if marked != 1 || store.failed[1] == "" {
		t.Fatalf("单行失败不应阻断其余文档，实际 marked=%d failed=%v", marked, store.failed)
	}
	if _, ok := store.processing[2]; !ok {
		t.Fatal("写库失败的文档应保留处理中，等待下轮重试")
	}
}

func TestSweepStaleProcessingDocuments_RequiresStore(t *testing.T) {
	svc := newKnowledgeBaseServiceWithDocumentStore(nil)

	marked, err := svc.SweepStaleProcessingDocuments(context.Background())
	if err == nil {
		t.Fatal("仓储未装配必须报错")
	}
	if marked != 0 {
		t.Fatalf("仓储未装配不得收敛任何文档，实际 %d", marked)
	}
}

var _ kbDocumentStore = (*sweepDocumentStore)(nil)
