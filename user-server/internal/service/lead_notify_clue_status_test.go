package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
)

type fakeClueStatusStore struct {
	available bool
	clue      *model.Clue
	getErr    error
	updates   []map[string]any
	updateErr error
}

func (f *fakeClueStatusStore) Available() bool { return f.available }

func (f *fakeClueStatusStore) GetByID(context.Context, string) (*model.Clue, error) {
	return f.clue, f.getErr
}

func (f *fakeClueStatusStore) UpdateByID(_ context.Context, _ string, updates map[string]any) error {
	f.updates = append(f.updates, updates)
	return f.updateErr
}

// 通知真实送达后，未推进过的线索要被推到 notified。
func TestMarkClueNotified_AdvancesNewClue(t *testing.T) {
	store := &fakeClueStatusStore{available: true, clue: &model.Clue{ID: "c1", Status: "new"}}
	svc := &LeadNotifyService{clues: store}
	svc.markClueNotified(context.Background(), "c1")
	if len(store.updates) != 1 || store.updates[0]["status"] != "notified" {
		t.Fatalf("new 线索应推进到 notified，实际=%v", store.updates)
	}
}

// 人工已推进到更高阶段（或终态）时绝不能覆盖——只升不降。
func TestMarkClueNotified_DoesNotOverrideAdvancedStatus(t *testing.T) {
	for _, status := range []string{"following", "qualified", "converted", "ignored", "invalid", "notified"} {
		store := &fakeClueStatusStore{available: true, clue: &model.Clue{ID: "c1", Status: status}}
		svc := &LeadNotifyService{clues: store}
		svc.markClueNotified(context.Background(), "c1")
		if len(store.updates) != 0 {
			t.Errorf("status=%s 不应被覆盖，实际写入=%v", status, store.updates)
		}
	}
}

// candidate 是 notified 之前的阶段，应被推进。
func TestMarkClueNotified_AdvancesCandidate(t *testing.T) {
	store := &fakeClueStatusStore{available: true, clue: &model.Clue{ID: "c1", Status: "candidate"}}
	svc := &LeadNotifyService{clues: store}
	svc.markClueNotified(context.Background(), "c1")
	if len(store.updates) != 1 {
		t.Fatalf("candidate 应推进，实际=%v", store.updates)
	}
}

// 没连库时必须安全跳过：默认构造返回非 nil 接口但内部 db 为 nil，
// 旧实现仅判 != nil，会继续调 GetByID 并在 nil *gorm.DB 上 panic。
func TestMarkClueNotified_SkipsWhenStoreUnavailable(t *testing.T) {
	store := &fakeClueStatusStore{available: false, clue: &model.Clue{ID: "c1", Status: "new"}}
	svc := &LeadNotifyService{clues: store}
	svc.markClueNotified(context.Background(), "c1")
	if len(store.updates) != 0 {
		t.Fatalf("仓储不可用时不应写库，实际=%v", store.updates)
	}
}

// 读失败与写失败都只留痕，不得把通知投递结果改成失败。
func TestMarkClueNotified_SwallowsStoreErrors(t *testing.T) {
	readFail := &fakeClueStatusStore{available: true, getErr: errors.New("boom")}
	(&LeadNotifyService{clues: readFail}).markClueNotified(context.Background(), "c1")
	if len(readFail.updates) != 0 {
		t.Fatalf("读失败后不应继续写")
	}

	writeFail := &fakeClueStatusStore{available: true, clue: &model.Clue{ID: "c1", Status: "new"}, updateErr: errors.New("boom")}
	(&LeadNotifyService{clues: writeFail}).markClueNotified(context.Background(), "c1")
	if len(writeFail.updates) != 1 {
		t.Fatalf("写失败也应尝试过")
	}
}

// 空 clueID 直接跳过，避免无意义查询。
func TestMarkClueNotified_SkipsEmptyClueID(t *testing.T) {
	store := &fakeClueStatusStore{available: true, clue: &model.Clue{ID: "c1", Status: "new"}}
	(&LeadNotifyService{clues: store}).markClueNotified(context.Background(), "   ")
	if len(store.updates) != 0 {
		t.Fatalf("空 clueID 不应写库")
	}
}

// 可重试判定只认结构化信号：400 参数错误哪怕文案里出现 rate limit 也不能重试，
// 否则周期会反复重放一条永远失败的请求，白烧上游配额。
func TestIsRetryableUpstreamError_StructuredSignalsOnly(t *testing.T) {
	retryable := []error{
		&llm.RateLimitError{StatusCode: 429},
		context.DeadlineExceeded,
		errors.New("LLM API error: status=502 body=bad gateway"),
		errors.New("LLM API error: status=503 body=unavailable"),
		errors.New("dial tcp: no such host"),
	}
	for _, err := range retryable {
		if !isRetryableUpstreamError(err) {
			t.Errorf("%v 应判为可重试", err)
		}
	}

	notRetryable := []error{
		errors.New(`LLM API error: status=400 body={"message":"invalid value for rate limit field"}`),
		errors.New("LLM API error: status=400 body=max_tokens too large"),
		errors.New("LLM API error: status=401 body=invalid api key"),
		errors.New("decode response: unexpected end of JSON"),
	}
	for _, err := range notRetryable {
		if isRetryableUpstreamError(err) {
			t.Errorf("%v 不应判为可重试", err)
		}
	}
}
