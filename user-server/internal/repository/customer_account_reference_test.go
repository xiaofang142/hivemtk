package repository

import (
	"context"
	"reflect"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// CRM 来源引用只能归属唯一现存账号（一账号一码口径）。
//
// 断言四件事：
//  1. 账号自己的当前码可用作别名
//  2. 未过期的在途旧码可用（同一账号的上一代码，不引入歧义）
//  3. 已过期的在途旧码**不可用**（fail-closed）
//  4. 纯数字形式的码被拒绝（与账号 ID 同形，无法消歧）
func TestCRMAccountSourceReferences_CurrentInFlightAndExpired(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	ctx := edition.WithContext(tenant.WithSystemScope(context.Background()), edition.TypeCustom)

	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	accounts := []model.ChannelAccount{
		// A：当前码 + 未过期旧码 → 两个别名都可用
		{ID: 63001, TenantID: 63, ChannelID: 631, IdentifyCode: "a-current", PrevCode: "a-old", PrevValidUntil: &future, DataScope: "{}"},
		// B：旧码已过期 → 只剩当前码
		{ID: 63002, TenantID: 63, ChannelID: 632, IdentifyCode: "b-current", PrevCode: "b-expired", PrevValidUntil: &past, DataScope: "{}"},
		// C：识别码是纯数字 → 与账号 ID 同形，必须拒绝
		{ID: 63003, TenantID: 63, ChannelID: 633, IdentifyCode: "63003", DataScope: "{}"},
	}
	for _, id := range []uint{631, 632, 633} {
		if err := db.WithContext(ctx).Create(&model.Channel{
			ID: id, TenantID: 63, Code: "crm-ref-" + strconv.FormatUint(uint64(id), 10), Name: "CRM", Type: "web",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.WithContext(ctx).Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}

	repo := NewChannelAccountRepositoryWithDB(db).(CRMAccountReferenceReader)
	refs, err := repo.GetCRMSourceReferences(ctx, 63, []uint{63001, 63002, 63003, 63999})
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint][]string{
		63001: {"63001", "a-current", "a-old"},
		63002: {"63002", "b-current"},
		63003: {"63003"}, // 纯数字码被拒绝，只剩数字 ID
	}
	if !reflect.DeepEqual(refs, want) {
		t.Fatalf("来源引用不符合一账号一码口径，期望=%v 实际=%v", want, refs)
	}
}

// 跨租户同名码：别的租户账号持有同一个码时，不能把该码当作本租户账号的别名。
func TestCRMAccountSourceReferences_CrossTenantSameCodeRejected(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	ctx := edition.WithContext(tenant.WithSystemScope(context.Background()), edition.TypeCustom)

	future := time.Now().Add(time.Hour)
	rows := []model.ChannelAccount{
		{ID: 63001, TenantID: 63, ChannelID: 631, IdentifyCode: "shared-code", DataScope: "{}"},
		{ID: 64001, TenantID: 64, ChannelID: 641, IdentifyCode: "other-current-code", PrevCode: "shared-code", PrevValidUntil: &future, DataScope: "{}"},
	}
	for _, account := range rows {
		if err := db.WithContext(ctx).Create(&model.Channel{
			ID: account.ChannelID, TenantID: account.TenantID, Code: "xt-" + strconv.FormatUint(uint64(account.ChannelID), 10), Name: "CRM", Type: "web",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.WithContext(ctx).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	repo := NewChannelAccountRepositoryWithDB(db).(CRMAccountReferenceReader)
	refs, err := repo.GetCRMSourceReferences(ctx, 63, []uint{63001})
	if err != nil {
		t.Fatal(err)
	}
	// 同一个码被两个账号声明 → 歧义，别名不可用，只保留数字 ID
	if !reflect.DeepEqual(refs[63001], []string{"63001"}) {
		t.Fatalf("跨租户同码应被拒绝作别名，实际=%v", refs[63001])
	}
}

// 一账号一码：同渠道的两个账号必须各自拿到自己的码，不能共用。
// 这是本次改造的核心断言——旧渠道级码会让同渠道多账号共用一个码。
func TestCRMAccountSourceReferences_SameChannelAccountsDoNotShare(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	ctx := edition.WithContext(tenant.WithSystemScope(context.Background()), edition.TypeCustom)

	if err := db.WithContext(ctx).Create(&model.Channel{
		ID: 631, TenantID: 63, Code: "douyin", Name: "抖音", Type: "dm",
	}).Error; err != nil {
		t.Fatal(err)
	}
	// 同渠道下两个账号
	accounts := []model.ChannelAccount{
		{ID: 63001, TenantID: 63, ChannelID: 631, IdentifyCode: "code-acc-1", DataScope: "{}"},
		{ID: 63002, TenantID: 63, ChannelID: 631, IdentifyCode: "code-acc-2", DataScope: "{}"},
	}
	if err := db.WithContext(ctx).Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}

	repo := NewChannelAccountRepositoryWithDB(db).(CRMAccountReferenceReader)
	refs, err := repo.GetCRMSourceReferences(ctx, 63, []uint{63001, 63002})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(refs[63001], []string{"63001", "code-acc-1"}) {
		t.Errorf("账号 1 应拿到自己的码，实际=%v", refs[63001])
	}
	if !reflect.DeepEqual(refs[63002], []string{"63002", "code-acc-2"}) {
		t.Errorf("账号 2 应拿到自己的码，实际=%v", refs[63002])
	}
	// 反向断言：两个账号没有互相串号
	if refs[63001][1] == refs[63002][1] {
		t.Fatalf("同渠道两账号共享了同一个码（%q），违反一账号一码", refs[63001][1])
	}
}
