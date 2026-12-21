package service

import (
	"context"
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func newNotificationServiceForTest(repo *repository.NotificationRepository, readRepo *repository.NotificationReadRepository) *NotificationService {
	return &NotificationService{repo: repo, readRepo: readRepo}
}

func TestNotificationService_ListFiltersByEffectiveReadState(t *testing.T) {
	database := setupNoticeTestDB(t)
	repo, readRepo := newNoticeRepoForTest(t, database)
	svc := newNotificationServiceForTest(repo, readRepo)
	ctx := tenant.WithTenantID(context.Background(), 1)

	platformRead := &model.Notification{
		UserID: 0, Type: model.NotificationTypePlatformNotice,
		Title: "平台已读", Source: model.NotificationSourcePlatform, SourceMsgID: 201,
	}
	platformUnread := &model.Notification{
		UserID: 0, Type: model.NotificationTypePlatformNotice,
		Title: "平台未读", Source: model.NotificationSourcePlatform, SourceMsgID: 202,
	}
	if _, err := repo.UpsertFromPlatform(ctx, platformRead); err != nil {
		t.Fatalf("投递平台已读公告失败: %v", err)
	}
	if _, err := repo.UpsertFromPlatform(ctx, platformUnread); err != nil {
		t.Fatalf("投递平台未读公告失败: %v", err)
	}
	if err := readRepo.MarkRead(ctx, 1, platformRead.ID, 11); err != nil {
		t.Fatalf("写已读回执失败: %v", err)
	}

	localRead := &model.Notification{UserID: 0, Type: model.NotificationTypeInfo, Title: "本地已读", Source: model.NotificationSourceLocal, IsRead: true}
	localUnread := &model.Notification{UserID: 0, Type: model.NotificationTypeInfo, Title: "本地未读", Source: model.NotificationSourceLocal}
	for _, n := range []*model.Notification{localRead, localUnread} {
		if err := repo.Create(ctx, n); err != nil {
			t.Fatalf("写本地通知失败: %v", err)
		}
	}

	unreadResp, err := svc.List(ctx, NotificationListRequest{UserID: 11, Page: 1, Size: 20, IsRead: boolPtr(false)})
	if err != nil {
		t.Fatalf("查询未读列表失败: %v", err)
	}
	if unreadResp.Total != 2 || len(unreadResp.List) != 2 {
		t.Fatalf("未读列表应为 2 条（平台未读 + 本地未读），实际 total=%d list=%d", unreadResp.Total, len(unreadResp.List))
	}
	unreadTitles := map[string]bool{}
	for _, n := range unreadResp.List {
		unreadTitles[n.Title] = true
		if n.IsRead {
			t.Fatalf("未读列表出现已读通知: %s", n.Title)
		}
	}
	if !unreadTitles["平台未读"] || !unreadTitles["本地未读"] {
		t.Fatalf("未读列表内容不符合预期: %+v", unreadTitles)
	}

	readResp, err := svc.List(ctx, NotificationListRequest{UserID: 11, Page: 1, Size: 20, IsRead: boolPtr(true)})
	if err != nil {
		t.Fatalf("查询已读列表失败: %v", err)
	}
	if readResp.Total != 2 || len(readResp.List) != 2 {
		t.Fatalf("已读列表应为 2 条（平台已读 + 本地已读），实际 total=%d list=%d", readResp.Total, len(readResp.List))
	}
	readTitles := map[string]bool{}
	for _, n := range readResp.List {
		readTitles[n.Title] = true
		if !n.IsRead {
			t.Fatalf("已读列表出现未读通知: %s", n.Title)
		}
	}
	if !readTitles["平台已读"] || !readTitles["本地已读"] {
		t.Fatalf("已读列表内容不符合预期: %+v", readTitles)
	}

	otherUserUnread, err := svc.List(ctx, NotificationListRequest{UserID: 22, Page: 1, Size: 20, IsRead: boolPtr(false)})
	if err != nil {
		t.Fatalf("查询其他用户未读列表失败: %v", err)
	}
	if otherUserUnread.Total != 3 {
		t.Fatalf("其他用户未读应为 3 条（平台已读对他人仍是未读 + 平台未读 + 本地未读），实际 %d", otherUserUnread.Total)
	}
}

func TestNotificationService_ListReadFilterPagination(t *testing.T) {
	database := setupNoticeTestDB(t)
	repo, readRepo := newNoticeRepoForTest(t, database)
	svc := newNotificationServiceForTest(repo, readRepo)
	ctx := tenant.WithTenantID(context.Background(), 1)

	for i := 0; i < 5; i++ {
		n := &model.Notification{
			UserID: 0, Type: model.NotificationTypePlatformNotice,
			Title: fmt.Sprintf("公告-%d", i), Source: model.NotificationSourcePlatform, SourceMsgID: int64(300 + i),
		}
		if _, err := repo.UpsertFromPlatform(ctx, n); err != nil {
			t.Fatalf("投递公告 %d 失败: %v", i, err)
		}
		if i < 2 {
			if err := readRepo.MarkRead(ctx, 1, n.ID, 11); err != nil {
				t.Fatalf("写回执 %d 失败: %v", i, err)
			}
		}
	}

	seen := map[uint]bool{}
	for page := 1; page <= 2; page++ {
		resp, err := svc.List(ctx, NotificationListRequest{UserID: 11, Page: page, Size: 2, IsRead: boolPtr(false)})
		if err != nil {
			t.Fatalf("查询第 %d 页失败: %v", page, err)
		}
		if resp.Total != 3 {
			t.Fatalf("第 %d 页 total 应为 3，实际 %d", page, resp.Total)
		}
		wantLen := 2
		if page == 2 {
			wantLen = 1
		}
		if len(resp.List) != wantLen {
			t.Fatalf("第 %d 页应返回 %d 条，实际 %d", page, wantLen, len(resp.List))
		}
		for _, n := range resp.List {
			if n.IsRead {
				t.Fatalf("未读分页出现已读通知: %s", n.Title)
			}
			if seen[n.ID] {
				t.Fatalf("分页出现重复通知: %d", n.ID)
			}
			seen[n.ID] = true
		}
	}
	if len(seen) != 3 {
		t.Fatalf("两页合计应覆盖 3 条未读，实际 %d", len(seen))
	}
}

func TestNotificationService_MarkAllReadThenUnreadCountAndFilter(t *testing.T) {
	database := setupNoticeTestDB(t)
	repo, readRepo := newNoticeRepoForTest(t, database)
	svc := newNotificationServiceForTest(repo, readRepo)
	ctx := tenant.WithTenantID(context.Background(), 1)

	for i := 0; i < 5; i++ {
		n := &model.Notification{
			UserID: 0, Type: model.NotificationTypePlatformNotice,
			Title: fmt.Sprintf("平台公告-%d", i), Source: model.NotificationSourcePlatform, SourceMsgID: int64(1000 + i),
		}
		if _, err := repo.UpsertFromPlatform(ctx, n); err != nil {
			t.Fatalf("投递平台公告失败: %v", err)
		}
		if i < 2 {
			if err := readRepo.MarkRead(ctx, 1, n.ID, 11); err != nil {
				t.Fatalf("写回执失败: %v", err)
			}
		}
	}
	for i := 0; i < 3; i++ {
		n := &model.Notification{UserID: 0, Type: model.NotificationTypeInfo, Title: fmt.Sprintf("本地-%d", i), Source: model.NotificationSourceLocal}
		if err := repo.Create(ctx, n); err != nil {
			t.Fatalf("写本地通知失败: %v", err)
		}
	}

	unreadBefore, err := svc.CountUnread(ctx, 11)
	if err != nil {
		t.Fatalf("统计未读失败: %v", err)
	}
	if unreadBefore != 6 {
		t.Fatalf("标记前未读应为 6，实际 %d", unreadBefore)
	}

	marked, err := svc.MarkAllRead(ctx, 11)
	if err != nil {
		t.Fatalf("标记全部已读失败: %v", err)
	}
	if marked != 6 {
		t.Fatalf("标记数量应为 6，实际 %d", marked)
	}

	unreadAfter, err := svc.CountUnread(ctx, 11)
	if err != nil {
		t.Fatalf("统计未读失败: %v", err)
	}
	if unreadAfter != 0 {
		t.Fatalf("标记后未读应为 0，实际 %d", unreadAfter)
	}

	resp, err := svc.List(ctx, NotificationListRequest{UserID: 11, Page: 1, Size: 20, IsRead: boolPtr(false)})
	if err != nil {
		t.Fatalf("查询未读列表失败: %v", err)
	}
	if resp.Total != 0 || len(resp.List) != 0 {
		t.Fatalf("标记后未读列表应为空，实际 total=%d len=%d", resp.Total, len(resp.List))
	}
}
