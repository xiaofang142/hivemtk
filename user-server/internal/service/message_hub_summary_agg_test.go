package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func setupSummaryTestDB(t *testing.T) *gorm.DB {
	return testutil.NewTestDB(t,
		&model.MessageHub{},
		&model.MsgHourlySummary{},
		&model.AggregationWatermark{},
	)
}

func newAggSvc(database *gorm.DB, batchSize int) *MessageHubSummaryAggregationService {
	svc := NewMessageHubSummaryAggregationService(repository.NewMessageHubSummaryRepository(database))
	if batchSize > 0 {
		svc.batchSize = batchSize
	}
	return svc
}

func hubRow(platform, conv string, isAI bool, direction string, at time.Time) *model.MessageHub {
	return &model.MessageHub{
		GroupCode:      platform,
		MsgID:          conv + "-" + platform + "-" + at.Format("150405.000000000"),
		AccountID:      "acc1",
		Direction:      direction,
		Status:         "done",
		MsgType:        "text",
		ConversationID: conv,
		IsAIReply:      isAI,
		SentAt:         at,
		CreatedAt:      at,
	}
}

func TestHubSummaryAgg_IncrementalCorrectness(t *testing.T) {
	database := setupSummaryTestDB(t)
	ctx := context.Background()
	h0 := time.Now().Truncate(time.Hour).Add(-2 * time.Hour)

	rows := []*model.MessageHub{
		hubRow("whatsapp", "conv-1", false, "inbound", h0.Add(5*time.Minute)),
		hubRow("whatsapp", "conv-1", true, "outbound", h0.Add(6*time.Minute)),
		hubRow("whatsapp", "conv-2", false, "outbound", h0.Add(7*time.Minute)),
		hubRow("telegram", "conv-3", false, "inbound", h0.Add(65*time.Minute)),
	}
	if err := database.Create(&rows).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	svc := newAggSvc(database, 0)
	n, err := svc.RunOnce(ctx)
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if n != int64(len(rows)) {
		t.Fatalf("consumed = %d, want %d", n, len(rows))
	}

	var summaries []model.MsgHourlySummary
	if err := database.Order("hour_bucket, group_code").Find(&summaries).Error; err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 2 {
		t.Fatalf("summary rows = %d, want 2 (whatsapp/telegram 两维度)", len(summaries))
	}

	wa := summaries[0]
	tg := summaries[1]
	if wa.GroupCode != "whatsapp" || tg.GroupCode != "telegram" {
		t.Fatalf("platform order wrong: %s / %s", wa.GroupCode, tg.GroupCode)
	}
	if wa.SessionCount != 2 || wa.AICount != 1 || wa.HumanCount != 1 || wa.MessageCount != 3 {
		t.Errorf("whatsapp bucket wrong: %+v", wa)
	}
	if tg.SessionCount != 1 || tg.AICount != 0 || tg.HumanCount != 0 || tg.MessageCount != 1 {
		t.Errorf("telegram bucket wrong: %+v", tg)
	}

	wm, err := newAggSvc(database, 0).RunOnce(ctx)
	if err != nil || wm != 0 {
		var record model.AggregationWatermark
		if err := database.Where("source = ?", model.SummarySourceMessageHub).First(&record).Error; err != nil {
			t.Fatal(err)
		}
		if record.LastEventID != int64(rows[len(rows)-1].ID) {
			t.Errorf("watermark = %d, want %d", record.LastEventID, rows[len(rows)-1].ID)
		}
	}
}

func TestHubSummaryAgg_IdempotentRerun(t *testing.T) {
	database := setupSummaryTestDB(t)
	ctx := context.Background()
	h0 := time.Now().Truncate(time.Hour).Add(-1 * time.Hour)

	rows := []*model.MessageHub{
		hubRow("wechat", "c1", true, "outbound", h0.Add(10*time.Minute)),
		hubRow("wechat", "c1", true, "outbound", h0.Add(11*time.Minute)),
	}
	if err := database.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	svc := newAggSvc(database, 0)
	if _, err := svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		if _, err := svc.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}

	var s model.MsgHourlySummary
	if err := database.First(&s).Error; err != nil {
		t.Fatal(err)
	}
	if s.MessageCount != 2 || s.SessionCount != 1 || s.AICount != 2 {
		t.Errorf("幂等性破坏: %+v", s)
	}
}

func TestHubSummaryAgg_LateArrivalCorrected(t *testing.T) {
	database := setupSummaryTestDB(t)
	ctx := context.Background()
	h0 := time.Now().Truncate(time.Hour).Add(-3 * time.Hour)

	first := []*model.MessageHub{
		hubRow("whatsapp", "c1", false, "inbound", h0.Add(20*time.Minute)),
	}
	if err := database.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	svc := newAggSvc(database, 0)
	if _, err := svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	late := []*model.MessageHub{
		hubRow("whatsapp", "c9", false, "inbound", h0.Add(1*time.Minute)),
	}
	time.Sleep(10 * time.Millisecond)
	if err := database.Create(&late).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	var s model.MsgHourlySummary
	if err := database.First(&s).Error; err != nil {
		t.Fatal(err)
	}
	if s.SessionCount != 2 || s.MessageCount != 2 {
		t.Errorf("迟到事件未正确并入历史 bucket: %+v", s)
	}
}

func TestHubSummaryAgg_BatchLimitRespected(t *testing.T) {
	database := setupSummaryTestDB(t)
	ctx := context.Background()
	h0 := time.Now().Truncate(time.Hour).Add(-1 * time.Hour)

	rows := make([]*model.MessageHub, 0, 25)
	for i := 0; i < 25; i++ {
		rows = append(rows, hubRow("sms", fmt.Sprintf("cb-%d-%d", time.Now().UnixNano(), i), false, "inbound", h0.Add(time.Duration(i)*time.Second)))
	}
	if err := database.CreateInBatches(rows, 50).Error; err != nil {
		t.Fatal(err)
	}

	svc := newAggSvc(database, 10)
	n, err := svc.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 25 {
		t.Errorf("multi-batch consumed = %d, want 25", n)
	}
	var s model.MsgHourlySummary
	if err := database.First(&s).Error; err != nil {
		t.Fatal(err)
	}
	if s.MessageCount != 25 || s.SessionCount != 25 {
		t.Errorf("multi-batch aggregation wrong: %+v", s)
	}
}

func TestDashboardDoubleRead_FreshSummaryWins(t *testing.T) {
	database := setupSummaryTestDB(t)
	ctx := context.Background()
	now := time.Now()
	freshBucket := now.Truncate(time.Hour)

	if err := database.Create(&model.MsgHourlySummary{
		HourBucket: freshBucket, GroupCode: "whatsapp",
		SessionCount: 100, AICount: 60, HumanCount: 40, MessageCount: 500,
	}).Error; err != nil {
		t.Fatal(err)
	}

	rawRows := []*model.MessageHub{hubRow("whatsapp", "cx", false, "inbound", now.Add(-time.Minute))}
	if err := database.Create(rawRows).Error; err != nil {
		t.Fatal(err)
	}

	svc := NewDashboardStatsService()
	points := svc.CollectMessageVolume(ctx, 24)
	if len(points) != 1 {
		t.Fatalf("points = %d, want 1", len(points))
	}
	p := points[0]
	if p.Source != "summary" {
		t.Fatalf("fresh summary 应命中主路径, got source=%s", p.Source)
	}
	if p.MessageCount != 500 || p.SessionCount != 100 {
		t.Errorf("summary 数据错误: %+v", p)
	}
}

func TestDashboardDoubleRead_StaleSummaryFallsBackToRaw(t *testing.T) {
	database := setupSummaryTestDB(t)
	ctx := context.Background()

	staleTime := time.Now().Add(-30 * time.Minute)
	summaryRow := &model.MsgHourlySummary{
		HourBucket: staleTime.Truncate(time.Hour), GroupCode: "whatsapp",
		SessionCount: 1, AICount: 0, HumanCount: 0, MessageCount: 1,
	}
	if err := database.Create(summaryRow).Error; err != nil {
		t.Fatal(err)
	}

	if err := database.Model(&model.MsgHourlySummary{}).
		Where("group_code = ?", "whatsapp").
		UpdateColumn("updated_at", staleTime).Error; err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	// 两条样本必须落在同一个小时桶内。原先取 now-2min / now-3min：整点后 3 分钟内会跨桶
	// （2026-09-19 16:02 全量门禁实测被拆成「15 点桶 1 条 + 16 点桶 1 条」），聚合结果
	// 变成两个点，用例每小时必红 3 分钟。按本文件既有约定钉到上一个整点小时内。
	anchor := now.Truncate(time.Hour).Add(-30 * time.Minute)
	rawRows := []*model.MessageHub{
		hubRow("telegram", "ct", true, "outbound", anchor),
		hubRow("telegram", "cu", false, "inbound", anchor.Add(-time.Minute)),
	}
	if err := database.Create(rawRows).Error; err != nil {
		t.Fatal(err)
	}

	svc := NewDashboardStatsService()
	points := svc.CollectMessageVolume(ctx, 24)
	if len(points) == 0 {
		t.Fatal("兜底路径无返回")
	}
	for _, p := range points {
		if p.Source != "raw" {
			t.Fatalf("陈旧 summary 必须回源 raw (X-8), got source=%s", p.Source)
		}
	}
	foundTG := false
	for _, p := range points {
		if p.GroupCode == "telegram" && p.MessageCount == 2 && p.SessionCount == 2 && p.AICount == 1 {
			foundTG = true
		}
	}
	if !foundTG {
		t.Errorf("raw 兜底聚合结果不符: %+v", points)
	}
}

func TestDashboardDoubleRead_EmptySummaryFallsBack(t *testing.T) {
	database := setupSummaryTestDB(t)
	ctx := context.Background()

	now := time.Now()
	if err := database.Create([]*model.MessageHub{
		hubRow("line", "cl", false, "inbound", now.Add(-5*time.Minute)),
	}).Error; err != nil {
		t.Fatal(err)
	}

	svc := NewDashboardStatsService()
	points := svc.CollectMessageVolume(ctx, 24)
	if len(points) != 1 || points[0].Source != "raw" {
		t.Fatalf("空 summary 应回源 raw: %+v", points)
	}
}

// 装配方式回归：cron 只能在 main 显式带 DB 启动。
//
// 这里的第一条断言（导入本包的二进制里 inst 必须还是 nil）是这一整条的牙齿：
// 只要有人把它挪回 init() 装配，任何 import 本包的测试/CLI 都会拉起一个后台协程，
// 而 init 拿不到 DB 只能传 nil ⇒ 每 5 分钟一行 "invalid db"、水位线永不推进
// （msg_hourly_summary 在实际进程里一次也没落过行，就是这个形状）。
func TestHubSummaryAggCronWiredExplicitly(t *testing.T) {
	if hubSummaryAggCronInst != nil {
		t.Fatal("导入本包就被装配了：init 副作用回来了，CLI/测试二进制会带一个哑 cron")
	}

	// 仓储缺失时不得装配：宁可不汇总，也不要一个只会报错的协程
	// （服务层已不再收 *gorm.DB："没拿到 DB"在装配点表现为仓储为 nil）
	StartMessageHubSummaryAggCron(nil)
	if hubSummaryAggCronInst != nil {
		t.Error("传 nil 仓储仍装配了 cron ⇒ 回到 invalid db 的死循环")
	}

	database := setupSummaryTestDB(t)
	StartMessageHubSummaryAggCron(repository.NewMessageHubSummaryRepository(database))
	cron := hubSummaryAggCronInst
	if cron == nil {
		t.Fatal("带 DB 启动后 cron 仍为 nil ⇒ 汇总表永远没有写入者")
	}
	if cron.svc == nil || cron.svc.repo == nil {
		t.Fatal("cron 的 svc/repo 未注入")
	}

	// 重复启动不得再起第二个：两个写入者会各自推进同一水位线，同一批行被累加两次
	StartMessageHubSummaryAggCron(repository.NewMessageHubSummaryRepository(database))
	if hubSummaryAggCronInst != cron {
		t.Error("二次启动换掉了 cron 实例 ⇒ 旧协程泄漏，两个写入者并存")
	}

	t.Cleanup(func() {
		StopMessageHubSummaryAggCron(context.Background())
		// 包级全局成对还原，否则同二进制里后跑的用例会看见已关闭的实例
		hubSummaryAggCronInst = nil
	})

	StopMessageHubSummaryAggCron(context.Background())
	select {
	case <-cron.stopCh:
	default:
		t.Error("Stop 后 stopCh 未关闭 ⇒ 退出时协程不会被收回")
	}
}
