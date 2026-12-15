package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func xcrmSearchFixture(t *testing.T) (*gorm.DB, context.Context, CustomerDataScope) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Company{}, &model.CustomerCompanyRelation{}, &model.Contact{}, &model.Supplier{}, &model.ServiceProvider{}, &model.CustomerMerge{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	customers := []model.Customer{
		{TenantID: 7, ID: "a1", UnifiedID: "a1", Name: "甲", SourceAccountID: "11", Industry: "物流", SourceMessageID: "m1"},
		{TenantID: 7, ID: "a2", UnifiedID: "a2", Name: "乙", SourceAccountID: "11", Industry: "物流"},
		{TenantID: 7, ID: "b1", UnifiedID: "b1", Name: "丙", SourceAccountID: "12", Industry: "家居"},
		{TenantID: 7, ID: "a3", UnifiedID: "a3", Name: "串行业", SourceAccountID: "11", Industry: "家居"},
		{TenantID: 8, ID: "other", UnifiedID: "other", Name: "串租户", SourceAccountID: "11", Industry: "物流"},
	}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&customers).Error; err != nil {
		t.Fatal(err)
	}
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"11", "12"}, AccountRules: []CustomerAccountRule{
		{AccountID: "11", Industries: []string{"物流"}}, {AccountID: "12", Industries: []string{"家居"}},
	}}
	return database.WithContext(ctx), ctx, scope
}

func TestXCRM12CompanyCountsAndDetailsFollowSameLiveSources(t *testing.T) {
	database, ctx, scope := xcrmSearchFixture(t)
	company := &model.Company{TenantID: 7, Name: "合作公司"}
	if err := database.Create(company).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a1", "a2", "b1"} {
		if err := database.Create(&model.CustomerCompanyRelation{TenantID: 7, CompanyID: company.ID, CustomerID: id, IsPrimary: id == "b1"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	search := func() *CRMIndustryCrossResult {
		t.Helper()
		result, err := NewCRM360Service().CrossIndustrySearchWithEntities(ctx, 7, scope, "合作", "", []string{"company"}, 1, 20)
		if err != nil || !result.PerType[0].Available {
			t.Fatalf("检索公司失败 %v %+v", err, result)
		}
		return result
	}
	if result := search(); result.Total != 1 || len(result.Items) != 1 || len(result.CrossTab) != 2 || result.CrossTab[0].Count != 1 || result.CrossTab[1].Count != 1 {
		t.Errorf("公司应跨账号去重且每账号仅计一次 %+v", result)
	}
	scope.AccountIDs = []string{"11"}
	if result := search(); result.Total != 1 || len(result.Items) != 1 || result.Items[0].SourceAccountID != "11" || result.Items[0].CustomerID == "b1" || result.Items[0].Industry != "物流" {
		t.Errorf("主关系无权限时只能投影本账号 %+v", result)
	}
	if err := database.Model(&model.CustomerCompanyRelation{}).Where("tenant_id = ? AND company_id = ? AND customer_id IN ?", 7, company.ID, []string{"a1", "a2"}).Update("deleted_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	if result := search(); result.Total != 0 || len(result.Items) != 0 || len(result.CrossTab) != 0 {
		t.Errorf("解除关系后明细及统计应同时消失 %+v", result)
	}
}

func TestXCRM13SearchContentPaginationAndIsolation(t *testing.T) {
	database, ctx, scope := xcrmSearchFixture(t)
	a, b := uint(11), uint(12)
	deleted := time.Now()
	providers := []model.ServiceProvider{
		{TenantID: 7, CustomerID: "a1", Name: "别的账号", ChannelAccountID: &b, Role: "海外仓"},
		{TenantID: 7, CustomerID: "a1", Name: "已删除", ChannelAccountID: &a, Remark: "海外仓", DeletedAt: &deleted},
		{TenantID: 7, CustomerID: "a3", Name: "错行业", ChannelAccountID: &a, Remark: "海外仓"},
	}
	for i := 0; i < 51; i++ {
		providers = append(providers, model.ServiceProvider{TenantID: 7, CustomerID: "a1", Name: fmt.Sprintf("仓储%d", i), ChannelAccountID: &a, Remark: "海外仓服务"})
	}
	if err := database.Create(&providers).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.Supplier{TenantID: 7, CustomerID: "a1", Name: "甲", ChannelAccountID: &a, Role: "海外仓包装供货"}).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCRM360Service()
	result, err := svc.CrossIndustrySearchWithEntities(ctx, 7, scope, "海外仓", "", []string{"service_provider", "supplier", "invalid", "supplier"}, 2, 50)
	if err != nil || result.Total != 52 || len(result.Items) != 1 || result.Items[0].Name != "仓储0" || len(result.PerType) != 3 || result.PerType[2].Available || len(result.CrossTab) != 1 || result.CrossTab[0].Count != 52 {
		t.Fatalf("内容检索应保留成功分类的第51条和全量统计，排除越权及重复项 %v %+v", err, result)
	}
	scope.Industries = []string{"物流"}
	result, err = svc.CrossIndustrySearchWithEntities(ctx, 7, scope, "", "家居", []string{"customer"}, 1, 50)
	if err != nil || result.Total != 0 || len(result.CrossTab) != 0 {
		t.Fatalf("请求行业不能覆盖授权行业 %v %+v", err, result)
	}
}

func TestXCRM16VisibleContactPaginationAndFailures(t *testing.T) {
	database, ctx, scope := xcrmSearchFixture(t)
	a, b := uint(11), uint(12)
	contacts := []model.Contact{{TenantID: 7, CustomerID: "a1", Name: "越权联系人", ChannelAccountID: &b}}
	for i := 0; i < 51; i++ {
		contacts = append(contacts, model.Contact{TenantID: 7, CustomerID: "a1", Name: fmt.Sprintf("联系人%d", i), ChannelAccountID: &a})
	}
	if err := database.Create(&contacts).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCRM360Service()
	view, err := svc.View(ctx, scope, "a1", CRM360ViewOptions{Page: 2, PageSize: 50})
	if err != nil || !view.SubStates["contacts"].Available || view.SubStates["contacts"].Total != 51 || len(view.Contacts) != 1 || view.Contacts[0].Name != "联系人0" || view.Profile == nil || view.Profile.BasicInfo.UserName != "甲" {
		t.Fatalf("末页应展示最后一位可见联系人及受权主档 %v %+v", err, view)
	}
	scope.AccountIDs = []string{"12"}
	if view, err := svc.View(ctx, scope, "a1"); !errors.Is(err, ErrCRMCustomerForbidden) || view != nil {
		t.Fatalf("撤权后旧链接不得泄漏信息 %v %+v", err, view)
	}
	failure, _ := json.Marshal(crm360SubState(1, 50, 555, errors.New("SQLSTATE 内部错误")))
	if strings.Contains(string(failure), "SQLSTATE") || strings.Contains(string(failure), "555") {
		t.Fatalf("依赖失败不得返回内部错误或数量 %s", failure)
	}
}

func TestXCRM12MergedSourcesKeepCustomerAndResourceAttribution(t *testing.T) {
	database, ctx, scope := xcrmSearchFixture(t)
	origins := []model.Customer{
		{TenantID: 7, ID: "b1", Name: "不可见主档", SourceAccountID: "12", Industry: "家居", SourceMessageID: "private"},
		{TenantID: 7, ID: "a1", Name: "可见副档", SourceAccountID: "11", Industry: "物流", BusinessType: "direct_sales", RequirementCategory: "sample", SourceMessageID: "m1", Tags: `["精选"]`},
	}
	encoded, err := json.Marshal(origins)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", 7, "b1").Update("crm_origins", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", 7, "a1").Update("merged_into_id", "b1").Error; err != nil {
		t.Fatal(err)
	}
	a, b := uint(11), uint(12)
	contacts := []model.Contact{
		{TenantID: 7, CustomerID: "b1", Name: "甲联系人", ChannelAccountID: &a, Tags: `["精选"]`},
		{TenantID: 7, CustomerID: "b1", Name: "不可见联系人", ChannelAccountID: &b, Tags: `["精选"]`},
		{TenantID: 7, CustomerID: "b1", Name: "无来源联系人", Tags: `["精选"]`},
	}
	if err := database.Create(&contacts).Error; err != nil {
		t.Fatal(err)
	}
	company := &model.Company{TenantID: 7, Name: "可见公司", Tags: `["精选"]`}
	if err := database.Create(company).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.CustomerCompanyRelation{TenantID: 7, CompanyID: company.ID, CustomerID: "b1", SourceAccountID: "11"}).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCRM360Service()
	adminView, err := svc.View(ctx, CustomerDataScope{UserID: 1, AllAccounts: true}, "b1", CRM360ViewOptions{Section: "contacts"})
	if err != nil || len(adminView.Contacts) != 3 || adminView.SubStates["contacts"].Total != 3 {
		t.Fatalf("管理员未指定来源时应能回查全部三位联系人，包括无来源联系人 %v %+v", err, adminView)
	}
	options := CRMIndustrySearchOptions{SourceAccountID: "11", BusinessType: "direct_sales", RequirementCategory: "sample", Tag: "精选"}
	result, err := svc.CrossIndustrySearchWithEntities(ctx, 7, scope, "", "物流", []string{"customer", "contact", "company"}, 1, 50, options)
	if err != nil || result.Total != 3 || len(result.Items) != 3 || result.Items[0].ID != "b1" || result.Items[0].Name != "可见副档" || len(result.CrossTab) != 1 || result.CrossTab[0].Count != 3 {
		t.Fatalf("按来源及业务条件检索应排除无归属、其他账号及合并副档 %v %+v", err, result)
	}
	view, err := svc.View(ctx, scope, "b1", CRM360ViewOptions{SourceAccountID: "11"})
	if err != nil || len(view.Companies) != 1 || len(view.Contacts) != 1 || len(view.Sources) != 1 || view.Source.MessageID != "m1" {
		t.Fatalf("360和检索应指向同一来源 %v %+v", err, view)
	}
	public, err := json.Marshal(view)
	if err != nil || strings.Contains(string(public), "不可见") || strings.Contains(string(public), "private") {
		t.Fatalf("不应返回其他来源的内容 %v %s", err, public)
	}
	scope.AccountIDs = []string{"11"}
	options.SourceAccountID = "12"
	denied, err := svc.CrossIndustrySearchWithEntities(ctx, 7, scope, "", "", []string{"customer"}, 1, 50, options)
	if err != nil || denied.PerType[0].Status != "out_of_scope" || len(denied.Items) != 0 || len(denied.CrossTab) != 0 {
		t.Fatalf("指定越权账号后应只返回权限状态 %v %+v", err, denied)
	}
	if _, err := svc.CrossIndustrySearch(ctx, 8, scope, "", "", 1, 20); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("租户参数与上下文不一致时应拒绝 %v", err)
	}
}

func TestXCRM12ResourceNeedsBothCustomerAndResourceGrants(t *testing.T) {
	database, ctx, scope := xcrmSearchFixture(t)
	account := uint(12)
	provider := model.ServiceProvider{TenantID: 7, CustomerID: "a1", Name: "远航", ChannelAccountID: &account, Remark: "海外仓", SourceRef: "b-source"}
	if err := database.Create(&provider).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCRM360Service()
	search := func() *CRMIndustryCrossResult {
		t.Helper()
		result, err := svc.CrossIndustrySearchWithEntities(ctx, 7, scope, "海外仓", "物流", []string{"service_provider"}, 1, 20, CRMIndustrySearchOptions{SourceAccountID: "12"})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if result := search(); result.Total != 0 || len(result.CrossTab) != 0 {
		t.Fatalf("资源本身的行业未授权 %+v", result)
	}
	scope.AccountRules[1].Industries = []string{"物流"}
	if result := search(); result.Total != 1 || len(result.Items) != 1 || result.Items[0].SourceAccountID != "12" || result.Items[0].SourceRef != "b-source" || len(result.CrossTab) != 1 || result.CrossTab[0].SourceAccountID != "12" {
		t.Fatalf("双侧授权后应按资源自身账号检索、统计 %+v", result)
	}
	view, err := svc.View(ctx, scope, "a1")
	if err != nil || len(view.ServiceProviders) != 1 || view.SubStates["merge_history"].Status != "missing" {
		t.Fatalf("可见资源和空合并记录应与检索权限一致 %v %+v", err, view)
	}
	scope.AccountIDs = []string{"12"}
	if result := search(); result.Total != 0 || len(result.CrossTab) != 0 {
		t.Fatalf("撤销客户权限应同时移除资源和统计 %+v", result)
	}
}

func TestXCRM13CompanyAndContactPage51Links(t *testing.T) {
	database, ctx, scope := xcrmSearchFixture(t)
	account := uint(11)
	companies := make([]model.Company, 51)
	contacts := make([]model.Contact, 51)
	for index := range companies {
		companies[index] = model.Company{TenantID: 7, Name: fmt.Sprintf("贸易公司%d", index), Domain: "trade.example"}
		contacts[index] = model.Contact{TenantID: 7, CustomerID: "a1", Name: fmt.Sprintf("贸易联系人%d", index), ChannelAccountID: &account, SourceRef: "contact-ref"}
	}
	if err := database.Create(&companies).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&contacts).Error; err != nil {
		t.Fatal(err)
	}
	links := make([]model.CustomerCompanyRelation, len(companies))
	for index, company := range companies {
		links[index] = model.CustomerCompanyRelation{TenantID: 7, CompanyID: company.ID, CustomerID: "a1", SourceAccountID: "11", SourceRef: "company-ref"}
	}
	if err := database.Create(&links).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCRM360Service()
	result, err := svc.CrossIndustrySearchWithEntities(ctx, 7, scope, "贸易", "物流", []string{"company", "contact"}, 2, 50, CRMIndustrySearchOptions{SourceAccountID: "11"})
	if err != nil || result.Total != 102 || len(result.Items) != 2 || result.Items[0].Name != companies[0].Name || result.Items[0].SourceRef != "company-ref" || result.Items[1].Name != contacts[0].Name || result.Items[1].SourceRef != "contact-ref" {
		t.Fatalf("两类档案的末页应分别提供来源及详情 %v %+v", err, result)
	}
	company := result.Items[0]
	view, err := svc.View(ctx, scope, company.CustomerID, CRM360ViewOptions{SourceAccountID: company.SourceAccountID, Section: "companies", Page: 2, PageSize: 50})
	if err != nil || view.SubStates["companies"].Total != 51 || len(view.Companies) != 1 || view.Companies[0].ID != company.ID || view.Source.MessageID != "m1" || len(view.Contacts) != 0 {
		t.Fatalf("公司末页应从相同客户来源回查，按需加载 %v %+v", err, view)
	}
}

type xcrmUnavailableCompanySearch struct {
	repository.CRMCrossSearchRepository
}

func (search xcrmUnavailableCompanySearch) ListScoped(ctx context.Context, filter repository.CRMCrossSearchFilter) ([]CRMIndustryCrossItem, int64, error) {
	if filter.EntityType == "company" {
		return []CRMIndustryCrossItem{{Name: "不可返回的公司"}}, 987, ErrCRMCustomerForbidden
	}
	return search.CRMCrossSearchRepository.ListScoped(ctx, filter)
}

func (search xcrmUnavailableCompanySearch) CountIndustryAccount(ctx context.Context, filter repository.CRMCrossSearchFilter) ([]CRMIndustryCrossRow, error) {
	if filter.EntityType == "contact" {
		return []CRMIndustryCrossRow{{Count: 777}}, errors.New("SQLSTATE 内部统计错误")
	}
	return search.CRMCrossSearchRepository.CountIndustryAccount(ctx, filter)
}

func TestXCRM16PartialFailuresDiscardRowsAndCounts(t *testing.T) {
	database, ctx, scope := xcrmSearchFixture(t)
	if err := database.Create(&model.Contact{TenantID: 7, CustomerID: "a1", Name: "未完成统计的联系人"}).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCRM360Service()
	svc.SetCrossSearchRepository(xcrmUnavailableCompanySearch{svc.cross})
	result, err := svc.CrossIndustrySearchWithEntities(ctx, 7, scope, "", "物流", []string{"company", "contact", "customer"}, 1, 50)
	if err != nil || len(result.PerType) != 3 || result.PerType[0].Status != "out_of_scope" || result.PerType[1].Status != "failed" || result.Total != 2 || len(result.Items) != 2 || len(result.CrossTab) != 1 || result.CrossTab[0].Count != 2 {
		t.Fatalf("单类失败只保留成功分类数据 %v %+v", err, result)
	}
	view, err := svc.View(ctx, scope, "a1")
	if err != nil || view.SubStates["companies"].Status != "out_of_scope" || len(view.Companies) != 0 || len(view.Contacts) != 1 {
		t.Fatalf("无权子列表不应保留名称和数量 %v %+v", err, view)
	}
	encoded, err := json.Marshal(result)
	if err != nil || strings.Contains(string(encoded), "不可返回") || strings.Contains(string(encoded), "未完成统计") || strings.Contains(string(encoded), "SQLSTATE") || strings.Contains(string(encoded), "987") || strings.Contains(string(encoded), "777") {
		t.Fatalf("失败分类不应含记录、数量或内部错误 %v %s", err, encoded)
	}
}

func TestXCRM12SearchAndViewUseCurrentAccountAliases(t *testing.T) {
	database, ctx, scope := xcrmSearchFixture(t)
	if err := database.Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", 7, "a1").Update("source_account_id", "code-a").Error; err != nil {
		t.Fatal(err)
	}
	account := uint(11)
	if err := database.Create(&model.Contact{TenantID: 7, CustomerID: "a1", Name: "可见联系人", ChannelAccountID: &account}).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCRM360Service()
	svc.permission.accountRepo = crmPermissionAccountsForTest()
	scope.AccountRules[0].SourceAccountIDs = []string{"11", "code-a"}
	for _, viewer := range []CustomerDataScope{scope, {UserID: 8, AllAccounts: true}} {
		result, err := svc.CrossIndustrySearchWithEntities(ctx, 7, viewer, "甲", "", []string{"customer"}, 1, 50, CRMIndustrySearchOptions{SourceAccountID: "11"})
		if err != nil || len(result.Items) != 1 || result.Items[0].ID != "a1" || len(result.CrossTab) != 1 {
			t.Fatalf("客户识别码和数字账号应可互查 %v %+v", err, result)
		}
		view, err := svc.View(ctx, viewer, "a1", CRM360ViewOptions{SourceAccountID: "11"})
		if err != nil || len(view.Contacts) != 1 || view.Source.AccountID != "code-a" {
			t.Fatalf("账号回查关联档案应使用相同识别码 %v %+v", err, view)
		}
	}
}
