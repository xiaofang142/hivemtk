package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestPersistGroupMemberTagsDistributesToMembers(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.MessageHub{})
	ctx := tenant.OnlyTenant(context.Background(), 1)

	members := []struct {
		senderID, name, sourceAccount string
	}{
		{"u-owner", "触发者", "10"},
		{"u-a", "成员A", "10"},
		{"u-b", "成员B", "10"},
		{"u-other", "异号成员", "11"},
		{"u-unknown", "待核对成员", ""},
	}
	for _, member := range members {
		cust := &model.Customer{TenantID: 1, Name: member.name, UnifiedID: "personal_wx:" + member.senderID,
			SourceChannel: "personal_wx", SourceAccountID: member.sourceAccount,
			Tags: `["inbound"]`, ChurnRisk: "low"}
		if err := database.Create(cust).Error; err != nil {
			t.Fatalf("seed customer %s: %v", member.senderID, err)
		}
		hubRow := &model.MessageHub{TenantID: 1, Platform: "personal_wx", AccountID: "10",
			ConversationID: "conv-1", GroupID: "conv-1", IsGroup: true, Direction: "inbound",
			MsgID: "msg-" + member.senderID, SenderID: member.senderID, SenderName: member.name, Content: "在吗"}
		if err := database.Create(hubRow).Error; err != nil {
			t.Fatalf("seed hub %s: %v", member.senderID, err)
		}
	}

	svc := &CustomerProfileService{
		hubRepo:        repository.NewMessageHubRepository(),
		custRepo:       repository.NewCustomerRepository(),
		assignmentRepo: repository.NewCustomerTagAssignmentRepository(),
	}
	hub := &model.MessageHub{TenantID: 1, Platform: "personal_wx", AccountID: "10",
		ConversationID: "conv-1", GroupID: "conv-1", IsGroup: true,
		SenderID: "u-owner", SenderName: "触发者",
		Extra: model.JSONMap{"group_name": "年末成都催婚交友群"}}

	owner := &model.Customer{}
	if err := database.Where("unified_id = ?", "personal_wx:u-owner").First(owner).Error; err != nil {
		t.Fatalf("load owner: %v", err)
	}
	svc.persistGroupMemberTags(ctx, 1, hub, owner.ID)

	var assignments []model.CustomerTagAssignment
	if err := database.Where("category = ?", "group").Find(&assignments).Error; err != nil {
		t.Fatalf("load assignments: %v", err)
	}
	if len(assignments) == 0 {
		t.Fatal("群语境标签应写入群内其他成员")
	}
	got := map[string]bool{}
	for _, item := range assignments {
		got[item.CustomerID] = true
		if item.Tag != "群:交友" {
			t.Errorf("催婚交友群应产出「群:交友」，实际 %s", item.Tag)
		}
	}
	if got[owner.ID] {
		t.Error("触发者已有个人画像，不应重复写群语境标签")
	}
	for _, member := range members[1:] {
		var cust model.Customer
		if err := database.Where("unified_id = ?", "personal_wx:"+member.senderID).First(&cust).Error; err != nil {
			t.Fatalf("load %s: %v", member.senderID, err)
		}
		if got[cust.ID] != (member.sourceAccount == hub.AccountID) {
			t.Errorf("群成员 %s 的标签与来源账号 %q 不符", member.senderID, member.sourceAccount)
		}
		if member.sourceAccount != hub.AccountID && cust.Tags != `["inbound"]` {
			t.Errorf("其他账号或来源不明的客户 %s 的标签被修改", member.senderID)
		}
	}
}
