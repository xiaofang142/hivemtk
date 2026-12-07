package repository

import (
	"context"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func setupTenantDB(t *testing.T) {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
}

// community_groups：租户1 22 条，接口返回 26（泄漏 4）。
func TestCommunityRepository_GetGroups_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.CommunityGroup{})
	repo := NewCommunityRepository(db)
	ctxA := tenant.WithTenantID(context.Background(), 711)
	ctxB := tenant.WithTenantID(context.Background(), 712)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.CommunityGroup{
			ID: "own-g" + strconv.Itoa(i), Name: "本租户群" + strconv.Itoa(i),
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 5; i++ {
		if err := db.WithContext(ctxB).Create(&model.CommunityGroup{
			ID: "oth-g" + strconv.Itoa(i), Name: "他租户群" + strconv.Itoa(i),
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.GetGroups(ctxA, 1, 20, "")
	if err != nil {
		t.Fatalf("GetGroups: %v", err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("total=%d rows=%d, want 2（本租户 2 群，他租户 5 群不应出现）", total, len(list))
	}
	for _, g := range list {
		if g.TenantID != 711 {
			t.Fatalf("串租户：tenant_id=%d name=%s", g.TenantID, g.Name)
		}
	}
}

// intent_records：租户1 986 条，接口返回 990（泄漏 4）。
func TestIntentRecordRepository_ListPaged_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.IntentRecord{})
	repo := NewIntentRecordRepository()
	ctxA := tenant.WithTenantID(context.Background(), 721)
	ctxB := tenant.WithTenantID(context.Background(), 722)

	for i := 0; i < 3; i++ {
		if err := db.WithContext(ctxA).Create(&model.IntentRecord{
				SessionID: "own-sess-" + strconv.Itoa(i), CustomerID: "own-" + strconv.Itoa(i), RawText: "本租户原文", IntentType: "query", Confidence: 0.9, Method: "rule", Source: "test",
			}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 7; i++ {
		if err := db.WithContext(ctxB).Create(&model.IntentRecord{
				SessionID: "oth-sess-" + strconv.Itoa(i), CustomerID: "oth-" + strconv.Itoa(i), RawText: "他租户原文", IntentType: "query", Confidence: 0.9, Method: "rule", Source: "test",
			}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.ListPaged(ctxA, "", "", 1, 20)
	if err != nil {
		t.Fatalf("ListPaged: %v", err)
	}
	if total != 3 || len(list) != 3 {
		t.Fatalf("total=%d rows=%d, want 3", total, len(list))
	}
	for _, r := range list {
		if r.TenantID != 721 {
			t.Fatalf("串租户：tenant_id=%d customer=%s", r.TenantID, r.CustomerID)
		}
	}
}

// ai_agents：租户1 22 条，接口返回 23（泄漏 1）。
func TestAIAgentRepository_List_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.AIAgent{})
	repo := NewAIAgentRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 731)
	ctxB := tenant.WithTenantID(context.Background(), 732)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.AIAgent{
			Name: "本租户智能体" + strconv.Itoa(i), AgentCode: "own-code-" + strconv.Itoa(i), Status: 1,
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 4; i++ {
		if err := db.WithContext(ctxB).Create(&model.AIAgent{
			Name: "他租户智能体" + strconv.Itoa(i), AgentCode: "oth-code-" + strconv.Itoa(i), Status: 1,
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, err := repo.List(ctxA, "", -1, "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("List=%d, want 2", len(list))
	}
	for _, a := range list {
		if a.TenantID != 731 {
			t.Fatalf("串租户：tenant_id=%d name=%s", a.TenantID, a.Name)
		}
	}
}

// feishu_accounts：租户1 16 条，接口返回 18（泄漏 2）；同模式四个账号仓储。
func TestFeishuAccountRepository_GetAll_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.FeishuAccount{})
	repo := NewFeishuAccountRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 741)
	ctxB := tenant.WithTenantID(context.Background(), 742)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.FeishuAccount{
			AppID: "own-app-" + strconv.Itoa(i), AppSecret: "s",
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 3; i++ {
		if err := db.WithContext(ctxB).Create(&model.FeishuAccount{
			AppID: "oth-app-" + strconv.Itoa(i), AppSecret: "s",
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	accs, err := repo.GetAll(ctxA)
	if err != nil {
		t.Fatalf("GetAll: %v", err)
	}
	if len(accs) != 2 {
		t.Fatalf("GetAll=%d, want 2（本租户 2 个账号，他租户 3 个不应出现）", len(accs))
	}
	for _, a := range accs {
		if a.TenantID != 741 {
			t.Fatalf("串租户：tenant_id=%d app_id=%s", a.TenantID, a.AppID)
		}
	}
}

// inbox_conversations：租户1 343 条，接口返回 345（泄漏 2）。
func TestInboxConversationRepository_ListByQuery_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.InboxConversation{})
	repo := NewInboxConversationRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 751)
	ctxB := tenant.WithTenantID(context.Background(), 752)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.InboxConversation{
			Platform: "wecom", AccountID: "own-acc-" + strconv.Itoa(i),
			CustomerID: "own-cust-" + strconv.Itoa(i),
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 5; i++ {
		if err := db.WithContext(ctxB).Create(&model.InboxConversation{
			Platform: "wecom", AccountID: "oth-acc-" + strconv.Itoa(i),
			CustomerID: "oth-cust-" + strconv.Itoa(i),
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.ListByQuery(ctxA, InboxConversationQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListByQuery: %v", err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("total=%d rows=%d, want 2", total, len(list))
	}
	for _, c := range list {
		if c.TenantID != 751 {
			t.Fatalf("串租户：tenant_id=%d customer=%s", c.TenantID, c.CustomerID)
		}
	}
}

// session_tags：租户1 24 条，接口返回 26（泄漏 2）。
func TestSessionTagRepository_GetByMerchant_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.SessionTag{})
	repo := &SessionTagRepository{db: db}
	ctxA := tenant.WithTenantID(context.Background(), 761)
	ctxB := tenant.WithTenantID(context.Background(), 762)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.SessionTag{
			Name: "本租户标签" + strconv.Itoa(i), Code: "own-code-" + strconv.Itoa(i),
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 4; i++ {
		if err := db.WithContext(ctxB).Create(&model.SessionTag{
			Name: "他租户标签" + strconv.Itoa(i), Code: "oth-code-" + strconv.Itoa(i),
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	tags, err := repo.GetByMerchant(ctxA)
	if err != nil {
		t.Fatalf("GetByMerchant: %v", err)
	}
	if len(tags) != 2 {
		t.Fatalf("GetByMerchant=%d, want 2（本租户 2 个，他租户 4 个不应出现）", len(tags))
	}
	for _, tg := range tags {
		if tg.TenantID != 761 {
			t.Fatalf("串租户：tenant_id=%d name=%s", tg.TenantID, tg.Name)
		}
	}
}

// quick_replies：租户1 22 条，接口返回 25（泄漏 3）。
func TestQuickReplyRepository_GetCategories_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.QuickReply{})
	repo := &QuickReplyRepository{db: db}
	ctxA := tenant.WithTenantID(context.Background(), 771)
	ctxB := tenant.WithTenantID(context.Background(), 772)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.QuickReply{
			Content: "本租户回复" + strconv.Itoa(i), Category: "own-cat-" + strconv.Itoa(i), IsPublic: true,
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 5; i++ {
		if err := db.WithContext(ctxB).Create(&model.QuickReply{
			Content: "他租户回复" + strconv.Itoa(i), Category: "oth-cat-" + strconv.Itoa(i), IsPublic: true,
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	// GetByMerchant 才是列表接口（GetCategories 只喂分类下拉）
	publics, err := repo.GetByMerchant(ctxA, "")
	if err != nil {
		t.Fatalf("GetByMerchant: %v", err)
	}
	if len(publics) != 2 {
		t.Fatalf("GetByMerchant=%d, want 2（本租户 2 条，他租户 5 条不应出现）", len(publics))
	}
	for _, rp := range publics {
		if rp.TenantID != 771 {
			t.Fatalf("串租户：tenant_id=%d content=%s", rp.TenantID, rp.Content)
		}
	}

	cats, err := repo.GetCategories(ctxA)
	if err != nil {
		t.Fatalf("GetCategories: %v", err)
	}
	if len(cats) != 2 {
		t.Fatalf("GetCategories=%d 个分类，want 2（本租户 2 类，他租户 5 类不应出现）: %v", len(cats), cats)
	}
	for _, c := range cats {
		if c[:3] == "oth" {
			t.Fatalf("串租户：返回了他租户分类 %q", c)
		}
	}
}

// customer_rfm：租户1 146 条，接口返回 148（泄漏 2）。
func TestCustomerRFMRepository_ListBySegment_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.CustomerRFM{})
	repo := NewCustomerRFMRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 781)
	ctxB := tenant.WithTenantID(context.Background(), 782)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.CustomerRFM{
			CustomerID: "own-" + strconv.Itoa(i), Segment: "高价值",
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 4; i++ {
		if err := db.WithContext(ctxB).Create(&model.CustomerRFM{
			CustomerID: "oth-" + strconv.Itoa(i), Segment: "高价值",
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.ListBySegment(ctxA, "", 1, 20)
	if err != nil {
		t.Fatalf("ListBySegment: %v", err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("total=%d rows=%d, want 2", total, len(list))
	}
	for _, rf := range list {
		if rf.TenantID != 781 {
			t.Fatalf("串租户：tenant_id=%d customer=%s", rf.TenantID, rf.CustomerID)
		}
	}

	// 分段统计同样必须只算本租户：跨租户会让「高价值」客户数虚高。
	stats, err := repo.CountBySegment(ctxA)
	if err != nil {
		t.Fatalf("CountBySegment: %v", err)
	}
	if stats["高价值"] != 2 {
		t.Fatalf("高价值=%d, want 2（本租户 2 人，他租户 4 人不应计入）", stats["高价值"])
	}
}

// agent_statuses：租户1 13 条，接口返回 16（泄漏 3）。
func TestAgentStatusRepository_ListsAreTenantScoped(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.AgentStatus{})
	repo := NewAgentStatusRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 791)
	ctxB := tenant.WithTenantID(context.Background(), 792)

	for i := 0; i < 2; i++ {
		if err := db.WithContext(ctxA).Create(&model.AgentStatus{
			AgentID: uint(100 + i), Status: "offline",
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 4; i++ {
		if err := db.WithContext(ctxB).Create(&model.AgentStatus{
			AgentID: uint(200 + i), Status: "offline",
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	all, err := repo.ListAllAgents(ctxA)
	if err != nil {
		t.Fatalf("ListAllAgents: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("ListAllAgents=%d, want 2（本租户 2 个坐席，他租户 4 个不应出现）", len(all))
	}
	for _, a := range all {
		if a.TenantID != 791 {
			t.Fatalf("串租户：tenant_id=%d agent_id=%d", a.TenantID, a.AgentID)
		}
	}
}

// wecom_accounts：租户1 1 条，接口返回 3（泄漏 2）。
func TestWeComAccountRepository_GetByMerchant_IsolatesTenant(t *testing.T) {
	setupTenantDB(t)
	db := testutil.NewTestDB(t, &model.WeComAccount{})
	repo := &WeComAccountRepository{db: db}
	ctxA := tenant.WithTenantID(context.Background(), 811)
	ctxB := tenant.WithTenantID(context.Background(), 812)

	if err := db.WithContext(ctxA).Create(&model.WeComAccount{
		CorpID: "own-corp", AgentID: 1,
	}).Error; err != nil {
		t.Fatalf("create A: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := db.WithContext(ctxB).Create(&model.WeComAccount{
			CorpID: "oth-corp-" + strconv.Itoa(i), AgentID: 2,
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	accs, err := repo.GetByMerchant(ctxA)
	if err != nil {
		t.Fatalf("GetByMerchant: %v", err)
	}
	if len(accs) != 1 {
		t.Fatalf("GetByMerchant=%d, want 1（本租户 1 个，他租户 3 个不应出现）", len(accs))
	}
	if accs[0].TenantID != 811 {
		t.Fatalf("串租户：tenant_id=%d corp=%s", accs[0].TenantID, accs[0].CorpID)
	}
}
