package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
)

func TestDialogueMemoryContext_RejectsBlankSession(t *testing.T) {
	service, database := newMemoryService(t)
	for _, sessionID := range []string{"", " \t "} {
		if result, err := service.BuildContext(context.Background(), sessionID, "user"); err == nil || result != "" {
			t.Errorf("空会话应拒绝构建上下文，实际 %q，错误 %v", result, err)
		}
	}
	var count int64
	if err := database.Model(&model.DialogueMemory{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("空查询不应创建任何记忆，实际 %d，错误 %v", count, err)
	}
}

func TestDialogueMemoryContext_PropagatesReadFailure(t *testing.T) {
	service, _ := newMemoryService(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result, err := service.BuildContext(ctx, "session", "user"); err == nil || result != "" {
		t.Fatalf("读取取消后应返回错误，实际 %q，错误 %v", result, err)
	}
}
