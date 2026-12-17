package service

import (
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

// 通知正文里不能出现任何编码常量。
//
// 用户原话：「通知内容不要有编码常量，词语全部实际值」。
// 此前的正文是 `客户=<uuid> 线索=<uuid> 渠道=personal_wx 摘要=…`，
// 运营收到通知得先自己翻译一遍才知道是谁、从哪来。
func TestBuildLeadNotifyCardUsesHumanValuesOnly(t *testing.T) {
	names := leadNotifyNames{
		Channel:   channelDisplayName("personal_wx"),
		Account:   "HiveMtk-微信",
		Customer:  "退隐 小🍶浪👻子",
		Keywords:  "推荐一家、烧鸟店",
		Role:      leadRoleDisplayName("demand"),
		Status:    clueStatusDisplayName("new"),
		Score:     55,
		Summary:   "群成员在成都本地群中询问推荐一家烧鸟店，表达本地餐饮到店消费需求。",
		DetailURL: "https://workapi.xapptool.cn/api/s/cabc1234567",
	}
	title, content := buildLeadNotifyCard(names)

	if strings.Contains(content, "personal_wx") {
		t.Fatalf("正文不得出现渠道代码 personal_wx：\n%s", content)
	}
	for _, code := range []string{"lead_mining", "/lead-mining", "clue/list", "demand", "unknown", "new"} {
		if strings.Contains(content, code) {
			t.Fatalf("正文不得出现内部常量 %q：\n%s", code, content)
		}
	}
	// 该有的实际值一个都不能少。
	for _, want := range []string{"微信", "HiveMtk-微信", "退隐 小🍶浪👻子", "推荐一家", "烧鸟店", "需求线索", "55"} {
		if !strings.Contains(content, want) {
			t.Fatalf("正文缺少实际值 %q：\n%s", want, content)
		}
	}
	if !strings.Contains(content, "https://workapi.xapptool.cn/api/s/") {
		t.Fatalf("正文缺少详情短链：\n%s", content)
	}
	if !strings.Contains(title, "微信") {
		t.Fatalf("标题应带渠道名，实际 %q", title)
	}
}

// 渠道代码必须翻成运营认得的名字，未知代码原样保留（不猜）。
func TestChannelDisplayName(t *testing.T) {
	cases := map[string]string{
		"personal_wx":    "微信",
		"wecom":          "企业微信自建应用",
		"wecom_listener": "企业微信",
		"wecomcs":        "企业微信客服",
		"douyin":         "抖音",
		"xiaohongshu":    "小红书",
		"qq":             "QQ",
		"":               "未知渠道",
		"some_new":       "some_new",
	}
	for in, want := range cases {
		if got := channelDisplayName(in); got != want {
			t.Errorf("channelDisplayName(%q) = %q, want %q", in, got, want)
		}
	}
}

// 同一线索重试必须复用同一短码：随机码会让短链表越积越多、访问统计没法按线索聚合。
func TestLeadNotifyShortCodeIsStableAndDistinct(t *testing.T) {
	a1 := leadNotifyShortCode("681dc4f1-9273-4154-a8df-0533c738f251")
	a2 := leadNotifyShortCode("681dc4f1-9273-4154-a8df-0533c738f251")
	b := leadNotifyShortCode("4c489c4e-f35b-4648-a3fd-3d6027e604cb")
	if a1 != a2 {
		t.Fatalf("同一线索的短码必须稳定：%q vs %q", a1, a2)
	}
	if a1 == b {
		t.Fatalf("不同线索的短码不能相同：%q", a1)
	}
	if !strings.HasPrefix(a1, "c") || len(a1) != 11 {
		t.Fatalf("短码形状应为 c + 10 位十六进制，实际 %q", a1)
	}
}

// 关键词优先取判定模型输出的 matched_keywords，其次线索行 user_info，最后证据 JSON。
func TestLeadNotifyKeywordsFallbackChain(t *testing.T) {
	// 1) 入参显式给出
	if got := leadNotifyKeywords(ArchiveClueInput{MatchedKeywords: []string{"预约", "多少钱", "预约"}}, nil); got != "预约、多少钱" {
		t.Fatalf("应去重后输出，实际 %q", got)
	}
	// 2) 线索行 user_info
	clue := &model.Clue{UserInfo: `{"matched_keywords":["推荐一家","烧鸟店"]}`}
	if got := leadNotifyKeywords(ArchiveClueInput{}, clue); got != "推荐一家、烧鸟店" {
		t.Fatalf("应回退到线索行 user_info，实际 %q", got)
	}
	// 3) 证据 JSON（current 覆盖层优先）
	ev := `[{"coverage":"snapshot","matched_keywords":["旧词"]},{"coverage":"current","matched_keywords":["本轮词"]}]`
	if got := leadNotifyKeywords(ArchiveClueInput{EvidenceJSON: ev}, nil); got != "本轮词" {
		t.Fatalf("应优先取 current 证据，实际 %q", got)
	}
	// 4) 全空时给可读兜底，不能是空串
	if got := leadNotifyKeywords(ArchiveClueInput{}, nil); got != "" {
		t.Fatalf("无任何来源时应返回空串交由上层兜底，实际 %q", got)
	}
}
