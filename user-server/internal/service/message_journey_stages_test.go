package service

import (
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

// 旅程分段的判定必须能在不连库的情况下验：口径写错的后果是"看着全绿、
// 实际链路早断了"，这种错无法靠读数本身发现。

func TestJourneyStage_BusWithoutEligibleIsDegraded(t *testing.T) {
	stage := buildBusStage(100, 0, 0)
	if stage.Status != model.JourneyStageStatusDegraded {
		t.Fatalf("有消息但无可分析条目应判 degraded，实际 %s", stage.Status)
	}
	if len(stage.Gaps) == 0 {
		t.Fatal("degraded 段必须给出具体缺口，否则页面上只剩一个颜色")
	}
}

func TestJourneyStage_BusEmptyWhenNoMessage(t *testing.T) {
	stage := buildBusStage(0, 0, 0)
	if stage.Status != model.JourneyStageStatusEmpty {
		t.Fatalf("没有消息应判 empty（不是故障），实际 %s", stage.Status)
	}
}

func TestJourneyStage_ReplyBlockedWhenNoReply(t *testing.T) {
	stage := buildReplyStage(100, 0, 0, 0)
	if stage.Status != model.JourneyStageStatusBlocked {
		t.Fatalf("有入站无任何回复应判 blocked，实际 %s", stage.Status)
	}
}

func TestJourneyStage_ReplyDegradedOnPartialDelivery(t *testing.T) {
	stage := buildReplyStage(100, 10, 7, 1200)
	if stage.Status != model.JourneyStageStatusDegraded {
		t.Fatalf("回复有生成但未全部送达应判 degraded，实际 %s", stage.Status)
	}
	if stage.Stuck != 3 {
		t.Fatalf("未送达应是 3 条，实际 %d", stage.Stuck)
	}
}

func TestJourneyStage_DiscoveryBlockedWithNoJudgement(t *testing.T) {
	stage := buildDiscoveryStage(50, 0, 0, 0, 0, nil)
	if stage.Status != model.JourneyStageStatusBlocked {
		t.Fatalf("有可分析消息但零判定应判 blocked，实际 %s", stage.Status)
	}
}

func TestJourneyStage_DiscoveryHealthyWithJudgements(t *testing.T) {
	stage := buildDiscoveryStage(50, 20, 0, 0, 0, nil)
	if stage.Status != model.JourneyStageStatusHealthy {
		t.Fatalf("判定正常完成应判 healthy，实际 %s", stage.Status)
	}
}

func TestJourneyStage_DiscoveryBlockedExposesPipelineStuck(t *testing.T) {
	stage := buildDiscoveryStage(50, 0, 0, 80, 12, []model.JourneyReasonCount{{Reason: "frozen", Count: 80}})
	if stage.Status != model.JourneyStageStatusBlocked {
		t.Fatalf("判定全卡住应判 blocked，实际 %s", stage.Status)
	}
	joined := stage.Detail + " " + strings.Join(stage.Gaps, " ")
	if !strings.Contains(joined, "证据冻结") {
		t.Fatalf("缺口里要能看到真实停在哪一步（frozen 应翻成「证据冻结」），实际 %q", joined)
	}
}

func TestJourneyStage_DiscoveryDegradedWhenBacklogRemains(t *testing.T) {
	stage := buildDiscoveryStage(1000, 40, 0, 2000, 0, []model.JourneyReasonCount{{Reason: "pending", Count: 2000}})
	if stage.Status != model.JourneyStageStatusDegraded {
		t.Fatalf("判定在产出但有积压应判 degraded（吞吐问题，不是故障），实际 %s", stage.Status)
	}
	if stage.Stuck != 2000 {
		t.Fatalf("积压条数要如实显示，实际 %d", stage.Stuck)
	}
}

func TestJourneyStage_ReplyBlockedWhenNothingDelivered(t *testing.T) {
	stage := buildReplyStage(5000, 176, 0, 0)
	if stage.Status != model.JourneyStageStatusBlocked {
		t.Fatalf("回复全部未送达应判 blocked，实际 %s", stage.Status)
	}
	if stage.Output != 0 {
		t.Fatalf("没有送达时输出必须是 0，实际 %d", stage.Output)
	}
	joined := strings.Join(stage.Gaps, " ")
	if !strings.Contains(joined, "浏览器扩展") {
		t.Fatalf("回复全未送达时必须提示桥接扩展这一真实前提，否则会被误判成模型故障：%q", joined)
	}
}

func TestJourneyStage_NotifyBlockedWhenClueWithoutRoute(t *testing.T) {
	stage := buildNotifyStage(5, 0, 0)
	if stage.Status != model.JourneyStageStatusBlocked {
		t.Fatalf("有线索但没有通知应判 blocked，实际 %s", stage.Status)
	}
}

func TestJourneyStage_NotifyEmptyWithoutClue(t *testing.T) {
	stage := buildNotifyStage(0, 0, 0)
	if stage.Status != model.JourneyStageStatusEmpty {
		t.Fatalf("没有线索就不需要通知，应判 empty，实际 %s", stage.Status)
	}
}

func TestJourneyQuality_RatesUseFeedbackAndDeliveryDenominators(t *testing.T) {
	q := buildJourneyQuality(100, 20, 20, 3, 10, 40, 30, 800, nil)
	if q.FalsePosRate != 30 {
		t.Fatalf("误报率应按已反馈数做分母（3/10=30%%），实际 %v", q.FalsePosRate)
	}
	if q.ReplyRate != 75 {
		t.Fatalf("回复成功率应按尝试数做分母（30/40=75%%），实际 %v", q.ReplyRate)
	}
}

func TestJourneyWindow_BoundsAndDefault(t *testing.T) {
	if JourneyDefaultHours != 24 {
		t.Fatal("默认窗口必须是 24 小时，否则面板与「今天」的直觉不符")
	}
	if JourneyMinWindowHours != 1 || JourneyMaxWindowHours != 24*30 {
		t.Fatal("窗口边界被改动：过短样本不稳、过长会把已修好的故障留在面板上")
	}
}

// 积压必须进 stuck，而且判定要如实降级：线上曾因聚合排序用 `ORDER BY count`
// （count 既是别名又是关键字）导致 Scan 吞错返回空，3900 条积压显示成 0。
func TestJourneyStage_DiscoveryBacklogIsNeverSilentlyZero(t *testing.T) {
	stage := buildDiscoveryStage(5000, 52, 0, 3910, 15, []model.JourneyReasonCount{
		{Reason: "pending", Count: 3628},
		{Reason: "frozen", Count: 282},
	})
	if stage.Stuck != 3910 {
		t.Fatalf("积压条数必须如实透出，实际 %d", stage.Stuck)
	}
	if stage.Status != model.JourneyStageStatusDegraded {
		t.Fatalf("有判定产出但积压严重应判 degraded，实际 %s", stage.Status)
	}
	joined := strings.Join(stage.Gaps, " ")
	for _, want := range []string{"已入队未开始判定", "证据冻结"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺口缺少 %q，实际 %q", want, joined)
		}
	}
}
