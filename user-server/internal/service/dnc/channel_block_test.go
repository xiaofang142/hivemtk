package dnc

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestPhoneOptOutAppliesOnceAcrossResolvedChannels(t *testing.T) {
	db := testutil.NewTestDB(t, &model.CustomerDoNotContact{})
	service := NewDoNotContactService(repository.NewCustomerDoNotContactRepository(db))
	ctx := tenant.WithTenantID(t.Context(), 1)
	service.SetPhoneResolver(func(_ context.Context, phone string) string {
		if phone == "10000000001" {
			return "synthetic-contact"
		}
		return ""
	})
	service.SetEmailResolver(func(_ context.Context, email string) string {
		if email == "contact@example.invalid" {
			return "synthetic-contact"
		}
		return ""
	})
	for _, phone := range []string{"+86 100 0000 0001", "10000000001"} {
		if err := service.BlockFromPhone(ctx, phone, ""); err != nil {
			t.Fatal(err)
		}
	}
	contact := service.ResolveOneIDForChannel(ctx, "email", " email:Contact@EXAMPLE.invalid ")
	if contact != "synthetic-contact" {
		t.Fatalf("邮件未关联到退订客户 %q", contact)
	}
	blocks, err := service.ListBlocks(ctx, contact)
	if err != nil || len(blocks) != 1 || blocks[0].GroupCode != model.DoNotContactChannelAll || blocks[0].Source != model.DNCSourceManual {
		t.Fatalf("退订记录 %v，错误 %v", blocks, err)
	}
	blocked, err := service.IsBlockedStrict(ctx, contact, "email")
	if err != nil || !blocked || !service.IsBlocked(ctx, contact, "sms") {
		t.Fatalf("跨渠道退订未生效，错误 %v", err)
	}
	if err := service.Unblock(ctx, contact, model.DoNotContactChannelAll); err != nil {
		t.Fatal(err)
	}
	if service.IsBlocked(ctx, contact, "email") {
		t.Fatal("解除后仍被拦截")
	}
	if key := service.ResolveOneIDForChannel(ctx, "sms", "+86 10000000002"); key != "phone:10000000002" {
		t.Fatalf("未关联号码键 %q", key)
	}
	if key := service.ResolveOneIDForChannel(ctx, "email", "email:Other@example.invalid"); key != "email:other@example.invalid" {
		t.Fatalf("未关联邮件键 %q", key)
	}
}

func TestUnknownChannelCannotWriteOrDeleteDoNotContact(t *testing.T) {
	db := testutil.NewTestDB(t, &model.CustomerDoNotContact{})
	service := NewDoNotContactService(repository.NewCustomerDoNotContactRepository(db))
	ctx := tenant.WithTenantID(t.Context(), 1)
	if err := service.Block(ctx, "synthetic-contact", "unknown-channel", ""); err == nil {
		t.Fatal("未知渠道不得写入退订")
	}
	var count int64
	if err := db.Model(&model.CustomerDoNotContact{}).Where("one_id = ?", "synthetic-contact").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("未知渠道不得落库为全局退订，实际 %d 行", count)
	}
	if err := service.Block(ctx, "synthetic-contact", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := service.IsBlockedStrict(ctx, "synthetic-contact", "unknown-channel"); err == nil {
		t.Fatal("未知渠道退订查询必须显式失败")
	}
	if !service.IsBlocked(ctx, "synthetic-contact", "unknown-channel") {
		t.Fatal("未知渠道退订查询失败应按已拦截处理")
	}
	if err := service.Unblock(ctx, "synthetic-contact", "unknown-channel"); err == nil {
		t.Fatal("未知渠道不得解除退订")
	}
	blocks, err := service.ListBlocks(ctx, "synthetic-contact")
	if err != nil || len(blocks) != 1 || blocks[0].GroupCode != model.DoNotContactChannelAll {
		t.Fatalf("未知渠道解除退订不得删除全局行，blocks=%v err=%v", blocks, err)
	}
}
