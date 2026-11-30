package service

// F-S074-01：Confirm 必须校验确认人非 0，且客户类草稿的动作目标不能偏离草稿实体。
// 这些用例用 fake repo + 不会触达 DB 的 action type，纯内存完成。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type fakeInsightDraftRepoForGuard struct {
	repository.AIInsightDraftRepository // 嵌入接口：只覆盖 Confirm 用到的两个方法
	draft                              *model.AIInsightDraft
}

func (f *fakeInsightDraftRepoForGuard) GetByDraftID(context.Context, string) (*model.AIInsightDraft, error) {
	cp := *f.draft
	return &cp, nil
}

func (f *fakeInsightDraftRepoForGuard) UpdateReview(context.Context, string, string, *uint, string, string) error {
	return nil
}

func s074ConfirmDraft(customerID string) *model.AIInsightDraft {
	action, _ := json.Marshal(map[string]any{
		"type":        "unsupported_probe", // 非写动作：守卫被删时 Confirm 会成功返回，便于 mutation 自检
		"customer_id": customerID,
	})
	return &model.AIInsightDraft{
		DraftID:            "d-s074",
		Status:             "draft",
		EntityType:         "customer",
		EntityID:           "cust-1",
		EvidenceJSON:       json.RawMessage(`[{"type":"customer_profile","ref":"cust-1"}]`),
		ProposedActionJSON: action,
	}
}

func TestInsightDraftConfirmGuardRejectsZeroConfirmer(t *testing.T) {
	svc := &AIInsightDraftService{repo: &fakeInsightDraftRepoForGuard{draft: s074ConfirmDraft("cust-1")}}

	res, err := svc.Confirm(context.Background(), "d-s074", 0, "note")
	if err == nil || !strings.Contains(err.Error(), "缺少确认人") {
		t.Fatalf("confirmedBy=0 必须被拒绝，实际 res=%+v err=%v", res, err)
	}
}

func TestInsightDraftConfirmGuardRejectsMismatchedActionCustomer(t *testing.T) {
	svc := &AIInsightDraftService{repo: &fakeInsightDraftRepoForGuard{draft: s074ConfirmDraft("cust-2")}}

	res, err := svc.Confirm(context.Background(), "d-s074", 9, "note")
	if err == nil || !strings.Contains(err.Error(), "动作客户与草稿实体不一致") {
		t.Fatalf("动作客户偏离草稿实体必须被拒绝，实际 res=%+v err=%v", res, err)
	}
}

func TestInsightDraftConfirmGuardAllowsMatchingActionCustomer(t *testing.T) {
	svc := &AIInsightDraftService{repo: &fakeInsightDraftRepoForGuard{draft: s074ConfirmDraft("cust-1")}}

	res, err := svc.Confirm(context.Background(), "d-s074", 9, "note")
	if err != nil {
		t.Fatalf("一致且确认人有效时应进入 applyAction，实际: %v", err)
	}
	if res == nil || res.Applied {
		t.Fatalf("unsupported_probe 不应产生写回，实际: %+v", res)
	}
}
