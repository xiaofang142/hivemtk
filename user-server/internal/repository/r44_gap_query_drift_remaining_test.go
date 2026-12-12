package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestRemainingStatDrift_EmailSMTPUsesExistingColumnsAndTenant(t *testing.T) {
	database := newRemainingStatDriftDB(t, &model.EmailSmtp{})
	ctx := tenant.WithTenantID(context.Background(), 871)
	foreignCtx := tenant.WithTenantID(context.Background(), 872)
	for _, fixture := range []struct {
		ctx      context.Context
		server   string
		username string
	}{
		{ctx, "smtp-a.example.test", "a@example.test"},
		{ctx, "smtp-b.example.test", "b@example.test"},
		{foreignCtx, "smtp-foreign.example.test", "foreign@example.test"},
	} {
		if err := database.WithContext(fixture.ctx).Create(&model.EmailSmtp{
			Server: fixture.server, Username: fixture.username, Password: "must-not-be-returned",
		}).Error; err != nil {
			t.Fatalf("写入 SMTP 配置失败: %v", err)
		}
	}
	repo := NewEmailGapRepoWithDB(database)
	rows, err := repo.ListSMTPServers(ctx)
	if err != nil {
		t.Fatalf("真实 SMTP 模型不含 deleted_at，查询必须成功: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("仅应返回本租户的两项 SMTP 配置，实际 %+v", rows)
	}
	wantUsers := map[string]string{"smtp-a.example.test": "a@example.test", "smtp-b.example.test": "b@example.test"}
	for _, row := range rows {
		if expected, ok := wantUsers[row.Host]; !ok || expected != row.User {
			t.Fatalf("SMTP server/username 映射错误或泄漏其他租户，实际 %+v", row)
		}
		delete(wantUsers, row.Host)
	}
	if len(wantUsers) != 0 {
		t.Fatalf("缺少 SMTP 配置: %+v", wantUsers)
	}
	if _, err := repo.ListSMTPServers(context.Background()); err == nil {
		t.Fatal("缺少租户上下文时必须返回错误")
	}
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.ListSMTPServers(canceledCtx); err == nil {
		t.Fatal("查询取消不能伪装为空配置列表")
	}
}
