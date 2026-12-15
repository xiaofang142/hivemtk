//go:build integration

package service

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCustomerJourneyTags_ManualEditsSurviveRefreshAndReanalysis(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerSession{}, &model.CustomerTagAssignment{},
		&model.UserTag{}, &model.CustomerCompanyRelation{}, &model.CustomerRFM{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	customer := &model.Customer{TenantID: 7, UnifiedID: "visitor:41:demo", SourceAccountID: "41", SourceChannel: "web_embed"}
	require.NoError(t, customers.Create(ctx, customer))
	profile := &CustomerProfileService{custRepo: customers, assignmentRepo: repository.NewCustomerTagAssignmentRepository()}
	manual := NewUserTagService()
	price := customerProfileTag{Tag: "关注价格", Category: "behavioral", Confidence: 0.9}
	require.NoError(t, profile.persistTags(ctx, customer, []customerProfileTag{price}))

	refresh := func(stage string, expectedManual, expectedProfile, expectedVisible []string) {
		t.Helper()
		editable, err := NewUserTagService().GetUserTags(ctx, customer.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, expectedManual, editable, "%s只有人工来源可删除", stage)
		view := NewCustomer360Service(nil)
		detail, err := view.GetCustomer360ByCustomerIDScoped(ctx, CustomerDataScope{AllAccounts: true}, customer.ID)
		require.NoError(t, err)
		require.NotNil(t, detail)
		require.NotNil(t, detail.UserProfile)
		assert.ElementsMatch(t, expectedProfile, detail.UserProfile.Tags, "%s画像应保留独立的只读标签", stage)
		visible, err := view.CustomerTagsByKey(ctx, customer.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, expectedVisible, visible, "%s刷新应同时展示两种来源，同名标签只显示一次", stage)
		merged, profileTags, manualTags, err := view.CustomerTagSourcesByKey(ctx, customer.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, expectedVisible, merged)
		assert.ElementsMatch(t, expectedProfile, profileTags, "%s画像来源应完整保留", stage)
		assert.ElementsMatch(t, expectedManual, manualTags, "%s人工来源应独立可编辑", stage)
	}

	added, err := manual.AddUserTag(ctx, customer.ID, "待跟进")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"待跟进"}, added, "添加结果应只包含人工标签")
	refresh("新增人工标签后", []string{"待跟进"}, []string{"关注价格"}, []string{"关注价格", "待跟进"})
	added, err = manual.AddUserTag(ctx, customer.ID, price.Tag)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"待跟进", "关注价格"}, added)
	refresh("人工确认同名画像后", []string{"待跟进", "关注价格"}, []string{"关注价格"}, []string{"关注价格", "待跟进"})
	remaining, err := manual.RemoveUserTag(ctx, customer.ID, price.Tag)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"待跟进"}, remaining)
	refresh("移除同名人工来源后", []string{"待跟进"}, []string{"关注价格"}, []string{"关注价格", "待跟进"})

	require.NoError(t, profile.persistTags(ctx, customer, []customerProfileTag{
		price, {Tag: "批量采购", Category: "transactional", Confidence: 0.8},
	}))
	refresh("再次画像后", []string{"待跟进"}, []string{"关注价格", "批量采购"}, []string{"关注价格", "批量采购", "待跟进"})
	remaining, err = manual.RemoveUserTag(ctx, customer.ID, "待跟进")
	require.NoError(t, err)
	require.Empty(t, remaining)
	refresh("删除最后一个人工标签后", []string{}, []string{"关注价格", "批量采购"}, []string{"关注价格", "批量采购"})
}

func TestCustomerJourneyTags_ManualOnlyRefreshIsTenantScoped(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerSession{}, &model.CustomerTagAssignment{}, &model.UserTag{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customer := &model.Customer{TenantID: 7, UnifiedID: "visitor:41:demo", SourceAccountID: "41", SourceChannel: "web_embed"}
	require.NoError(t, repository.NewCustomerRepository().Create(ctx, customer))
	manual := NewUserTagService()
	_, err := manual.AddUserTag(ctx, customer.ID, "预约周五回访")
	require.NoError(t, err)
	_, err = manual.AddUserTag(tenant.OnlyTenant(t.Context(), 8), customer.ID, "其他租户的备注")
	require.NoError(t, err)
	visible, err := NewCustomer360Service(nil).CustomerTagsByKey(ctx, customer.ID)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"预约周五回访"}, visible, "无画像时应仅展示本租户同一客户的人工标签")
}
