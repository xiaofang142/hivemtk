// live_code_tenant_test.go 活码域的租户契约。
//
// live_codes / live_code_qrs 不在 tenancyidx 显式登记表里，隔离 callback 不会替
// 它们注入谓词；这两个仓储必须自己在每条 SQL 上写 tenant_id，并在 on 模式漏绑 ctx
// 时 fail-closed。DB 用例刻意跑在 off 模式（callback 直通）并显式绑定租户，这样
// 拿掉仓储里的谓词就会红——不会靠 callback 的隐式过滤假通过。
package repository

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func TestLiveCodeWriteTenantID(t *testing.T) {
	oldMode := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(oldMode) })

	cases := []struct {
		name    string
		mode    tenant.Mode
		ctx     context.Context
		want    uint
		wantErr bool
	}{
		{
			name:    "on 模式无绑定必须报错",
			mode:    tenant.ModeOn,
			ctx:     context.Background(),
			wantErr: true,
		},
		{
			name: "on 模式绑定 7 用 7",
			mode: tenant.ModeOn,
			ctx:  tenant.WithTenantID(context.Background(), 7),
			want: 7,
		},
		{
			name: "off 模式无绑定回落默认租户",
			mode: tenant.ModeOff,
			ctx:  context.Background(),
			want: tenant.DefaultTenantID,
		},
		{
			name: "SystemScope 且有绑定仍用绑定值",
			mode: tenant.ModeOn,
			ctx:  tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 7)),
			want: 7,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tenant.SetMode(tc.mode)
			got, err := liveCodeWriteTenantID(tc.ctx)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("期望 fail-closed 报错，实际 err=nil tid=%d", got)
				}
				if got != 0 {
					t.Fatalf("报错时 tid=%d，期望 0", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("期望 tid=%d，实际报错: %v", tc.want, err)
			}
			if got != tc.want {
				t.Fatalf("tid=%d，期望 %d", got, tc.want)
			}
		})
	}
}

// liveCodeTenantTestDB 缺口令/实例不可达时如实 SKIP，不把环境问题伪造成测试失败。
func liveCodeTenantTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	if os.Getenv("POSTGRES_TEST_PASSWORD") == "" && os.Getenv("POSTGRES_PASSWORD") == "" {
		t.Skip("测试库口令未配置（POSTGRES_TEST_PASSWORD/POSTGRES_PASSWORD），DB 用例按设计跳过")
	}
	db := testutil.NewTestDBOrSkip(t,
		&model.LiveCode{}, &model.LiveCodeQR{}, &model.LiveCodeQRStat{}, &model.DomainPool{})
	if db == nil {
		t.Skip("PostgreSQL 测试库不可达，DB 用例按设计跳过")
	}
	return db
}

func TestLiveCodeRepositoryTenantIsolation(t *testing.T) {
	db := liveCodeTenantTestDB(t)
	oldMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff) // callback 直通，隔离只由仓储显式谓词提供
	t.Cleanup(func() { tenant.SetMode(oldMode) })

	ctx7 := tenant.WithTenantID(context.Background(), 7)
	sys := tenant.WithSystemScope(context.Background())

	seed := func(tid uint) *model.LiveCode {
		t.Helper()
		row := &model.LiveCode{
			TenantID: tid, Name: "Shared Name", ShortLink: "tenant-shared-link",
			ShortDomainID: 1, EntryDomainID: 1, LandingDomainID: 1,
			Status: 1, TotalClicks: 11,
		}
		if err := db.WithContext(sys).Create(row).Error; err != nil {
			t.Fatalf("预置租户 %d 活码失败: %v", tid, err)
		}
		return row
	}
	mine, theirs := seed(7), seed(8)

	physical := func(id string) model.LiveCode {
		t.Helper()
		var row model.LiveCode
		if err := db.WithContext(sys).Where("id = ?", id).First(&row).Error; err != nil {
			t.Fatalf("物理读取活码 %s 失败: %v", id, err)
		}
		return row
	}
	theirsBefore := physical(theirs.ID)
	unchanged := func(why string) {
		t.Helper()
		if got := physical(theirs.ID); !reflect.DeepEqual(got, theirsBefore) {
			t.Fatalf("%s ⇒ 租户 8 的行被改写：before=%+v after=%+v", why, theirsBefore, got)
		}
	}

	// 读侧：按 id / 短链 / 列表 / 可用列表都不能召回别租户的行。
	if _, err := NewLiveCodeRepository(db).GetByID(ctx7, theirs.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("跨租户 GetByID err=%v，期望 ErrRecordNotFound", err)
	}
	repo := NewLiveCodeRepository(db)
	got, err := repo.GetByID(ctx7, mine.ID)
	if err != nil || got.TenantID != 7 {
		t.Fatalf("本租户 GetByID 失败: got=%+v err=%v", got, err)
	}
	byLink, err := repo.GetByShortLink(ctx7, "tenant-shared-link")
	if err != nil || byLink.ID != mine.ID || byLink.TenantID != 7 {
		t.Fatalf("跨租户短链召回: got=%+v err=%v", byLink, err)
	}
	list, total, err := repo.GetList(ctx7, 1, 10, "Shared Name", "")
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != mine.ID {
		t.Fatalf("GetList 跨租户枚举: list=%+v total=%d err=%v", list, total, err)
	}
	available, err := repo.GetAvailableLiveCodes(ctx7)
	if err != nil || len(available) != 1 || available[0].ID != mine.ID {
		t.Fatalf("GetAvailableLiveCodes 跨租户枚举: list=%+v err=%v", available, err)
	}

	// 写侧：计数 / 整行更新 / 删除都不能落到别租户的行上。
	_ = repo.IncrementClicks(ctx7, theirs.ID)
	unchanged("IncrementClicks 跨租户")
	if err := repo.IncrementClicks(ctx7, mine.ID); err != nil {
		t.Fatalf("本租户 IncrementClicks 失败: %v", err)
	}
	spoof := theirsBefore
	spoof.Name = "hijacked"
	if err := repo.Update(ctx7, &spoof); err == nil {
		t.Fatal("跨租户 Update 返回 nil ⇒ 别租户的行被改写")
	}
	unchanged("Update 跨租户")
	own := physical(mine.ID)
	own.Name = "Renamed"
	if err := repo.Update(ctx7, &own); err != nil {
		t.Fatalf("本租户 Update 失败: %v", err)
	}
	if got := physical(mine.ID); got.Name != "Renamed" || got.TenantID != 7 {
		t.Fatalf("本租户 Update 没落库或把 tenant_id 改掉: %+v", got)
	}
	if err := repo.Delete(ctx7, theirs.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("跨租户 Delete err=%v，期望 ErrRecordNotFound", err)
	}
	unchanged("Delete 跨租户")
	if err := repo.Delete(ctx7, mine.ID); err != nil {
		t.Fatalf("本租户 Delete 失败: %v", err)
	}

	// QR 仓储同样按 qr_id 暴露写口，负例放在同一事务外验证。
	qr7 := &model.LiveCodeQR{TenantID: 7, LiveCodeID: mine.ID, QRType: "wechat", QRContent: "https://e/7", Status: 1}
	qr8 := &model.LiveCodeQR{TenantID: 8, LiveCodeID: theirs.ID, QRType: "wechat", QRContent: "https://e/8", Status: 1}
	for _, row := range []*model.LiveCodeQR{qr7, qr8} {
		if err := db.WithContext(sys).Create(row).Error; err != nil {
			t.Fatalf("预置二维码失败: %v", err)
		}
	}

	qrRepo := NewLiveCodeQRRepository(db)
	qrBefore := qrOf(t, db, sys, qr8.ID)
	if _, err := qrRepo.GetByID(ctx7, qr8.ID); err == nil {
		t.Fatal("跨租户 QR GetByID 成功 ⇒ 别租户二维码可读")
	}
	spoofQR := *qrBefore
	spoofQR.QRTitle = "hijacked"
	spoofQR.TenantID = 8
	if err := qrRepo.Update(ctx7, &spoofQR); err == nil {
		t.Fatal("跨租户 QR Update 返回 nil ⇒ 别租户二维码被改写")
	}
	qrUnchanged := func(why string) {
		t.Helper()
		if got := qrOf(t, db, sys, qr8.ID); !reflect.DeepEqual(*got, *qrBefore) {
			t.Fatalf("%s ⇒ 租户 8 的二维码被改写：before=%+v after=%+v", why, *qrBefore, got)
		}
	}
	qrUnchanged("QR Update 跨租户")
	if err := qrRepo.Delete(ctx7, qr8.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("跨租户 QR Delete err=%v，期望 ErrRecordNotFound", err)
	}
	qrUnchanged("QR Delete 跨租户")
	if _, err := qrRepo.GetByID(ctx7, qr7.ID); err != nil {
		t.Fatalf("本租户 QR GetByID 失败: %v", err)
	}
	created := &model.LiveCodeQR{TenantID: 8, LiveCodeID: mine.ID, QRType: "wechat", QRContent: "https://e/new", Status: 1}
	if err := qrRepo.Create(ctx7, created); err != nil || created.TenantID != 7 {
		t.Fatalf("QR Create 未钉住 ctx 租户: got=%+v err=%v", created, err)
	}
}

// qrOf 物理读回二维码（SystemScope 直通，不依赖仓储谓词）。
func qrOf(t *testing.T, db *gorm.DB, sys context.Context, id string) *model.LiveCodeQR {
	t.Helper()
	var row model.LiveCodeQR
	if err := db.WithContext(sys).Where("id = ?", id).First(&row).Error; err != nil {
		t.Fatalf("物理读取二维码 %s 失败: %v", id, err)
	}
	return &row
}
