package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type stubCustomerProfileJudge struct {
	results  []*customerProfileJudgement
	calls    int
	prompts  []string
	requests []customerProfileJudgeRequest
}

func (s *stubCustomerProfileJudge) Judge(_ context.Context, req customerProfileJudgeRequest) (*customerProfileJudgement, error) {
	s.calls++
	s.requests = append(s.requests, req)
	s.prompts = append(s.prompts, req.SystemPrompt)
	if s.calls <= len(s.results) {
		return s.results[s.calls-1], nil
	}
	return &customerProfileJudgement{}, nil
}

func TestCustomerProfileJudgeUsesConfiguredModelForEveryAttempt(t *testing.T) {
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{
		{Tags: []customerProfileTag{{Tag: "客户"}}},
		{Tags: []customerProfileTag{{Tag: "关注价格"}}},
	}}
	svc := &CustomerProfileService{judge: judge}
	agent := &model.AIAgent{ID: 7, Name: "画像智能体", LLMModel: "profile-preferred-model"}
	_, _, err := svc.judgeWithFallback(context.Background(), agent, &model.CustomerProfileRule{}, &model.Customer{}, &model.MessageHub{}, "多少钱？")
	if err != nil {
		t.Fatal(err)
	}
	if len(judge.requests) != 2 {
		t.Fatalf("judge attempts = %d, want 2", len(judge.requests))
	}
	for attempt, request := range judge.requests {
		if got := request.dispatchRequest().Model; got != "profile-preferred-model" {
			t.Fatalf("attempt %d model = %q", attempt+1, got)
		}
	}
}

func TestCustomerProfileCleanTag(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{raw: "  #价格敏感 ", want: "价格敏感"},
		{raw: "行为:关注价格", want: "行为:关注价格"},
		{raw: "", want: ""},
		{raw: "客", want: ""},
		{raw: "12345", want: ""},
		{raw: "!!!", want: ""},
		{raw: "第一行\n第二行", want: ""},
		{raw: "这是一个超过二十个字符的标签名称用来验证长度上限会被拒绝掉", want: ""},
	}
	for _, c := range cases {
		if got := cleanProfileTag(c.raw); got != c.want {
			t.Errorf("cleanProfileTag(%q)=%q want %q", c.raw, got, c.want)
		}
	}
}

func TestCustomerProfileSanitizeTags(t *testing.T) {
	customer := &model.Customer{Name: "张三"}
	hub := &model.MessageHub{SenderName: "张三"}
	raw := []customerProfileTag{
		{Tag: "客户", Category: "demographic", Confidence: 0.9},
		{Tag: "活跃用户"},
		{Tag: "张三"},
		{Tag: "关注药物戒断", Category: "behavioral", Confidence: 0.9},
		{Tag: "担忧收入不稳定", Category: "psychographic", Confidence: 0.8},
		{Tag: "价格敏感", Category: "unknown", Confidence: 2},
		{Tag: "#价格敏感", Category: "behavioral", Confidence: 0.5},
		{Tag: "关注售后", Category: "transactional", Confidence: 0.8},
	}
	got := sanitizeProfileTags(raw, customer, hub)
	if len(got) != 2 {
		t.Fatalf("sanitizeProfileTags len=%d want 2: %+v", len(got), got)
	}
	if got[0].Tag != "价格敏感" || got[0].Category != "behavioral" || got[0].Confidence != 1 {
		t.Errorf("first tag=%+v", got[0])
	}
	if got[1].Tag != "关注售后" || got[1].Category != "transactional" {
		t.Errorf("second tag=%+v", got[1])
	}
}

func TestProfileTranscriptSignals(t *testing.T) {
	rule := &model.CustomerProfileRule{
		TagPool:          model.JSONStrings{"关注价格", "需求紧迫"},
		Keywords:         model.JSONStrings{"售后"},
		SemanticKeywords: model.JSONStrings{"预算"},
	}
	keywords, semantic := profileTranscriptSignals("你们这个价格多少钱？预算有点紧，售后也不满意", rule)
	if len(keywords) != 1 || keywords[0] != "售后" {
		t.Fatalf("关键词整理应只命中「售后」，实际 %+v", keywords)
	}
	joined := strings.Join(semantic, ",")
	for _, want := range []string{"预算", "关注价格"} {
		if !strings.Contains(joined, want) {
			t.Errorf("语义整理应命中 %q，实际 %+v", want, semantic)
		}
	}
	if strings.Contains(joined, "需求紧迫") {
		t.Errorf("对话无紧迫表达，不应命中「需求紧迫」，实际 %+v", semantic)
	}

	emptyKeywords, emptySemantic := profileTranscriptSignals("", rule)
	if len(emptyKeywords) != 0 || len(emptySemantic) != 0 {
		t.Fatalf("空对话不应产出候选，实际 %+v / %+v", emptyKeywords, emptySemantic)
	}
}

func TestCustomerProfileTranscript(t *testing.T) {
	hub := &model.MessageHub{
		SenderID: "u1", SenderName: "张三", Content: "在吗",
		IsGroup: true, Extra: model.JSONMap{"group_name": "甲乙交流群"},
	}
	messages := []HistoryMessage{
		{ContextMessage: agentcontext.ContextMessage{Role: "user", Direction: "inbound", SenderID: "u1", SenderName: "张三", Content: "这个多少钱"}},
		{ContextMessage: agentcontext.ContextMessage{Role: "assistant", Direction: "outbound", SenderName: "客服小王", Content: "99 元"}},
		{ContextMessage: agentcontext.ContextMessage{Role: "user", Direction: "inbound", SenderID: "u2", SenderName: "u2", Content: "我也想问"}},
	}
	got := buildProfileTranscript(messages, hub)
	for _, want := range []string{"张三：这个多少钱", "客服小王（我方）：99 元"} {
		if !strings.Contains(got, want) {
			t.Errorf("transcript missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "甲乙交流群") {
		t.Errorf("画像对话上下文不得携带群名推断线索:\n%s", got)
	}
	if strings.Contains(got, "我也想问") {
		t.Errorf("群画像不得把其他群成员发言归因给当前客户:\n%s", got)
	}
	fallback := buildProfileTranscript(nil, &model.MessageHub{SenderName: "张三", Content: "在吗"})
	if fallback != "对话记录：\n张三：在吗" {
		t.Errorf("fallback transcript=%q", fallback)
	}
}

func TestCustomerProfileMergeTagsJSON(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		add  []string
		want string
	}{
		{name: "empty", raw: "", add: []string{"价格敏感"}, want: `["价格敏感"]`},
		{name: "json dedupe", raw: `["价格敏感","老客户"]`, add: []string{"价格敏感", "关注售后"}, want: `["价格敏感","老客户","关注售后"]`},
		{name: "legacy csv", raw: "A, B", add: []string{"C"}, want: `["A","B","C"]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			set := collectCRMTags(&model.Customer{Tags: c.raw}, nil, nil)
			change := crmTagChange{source: customerProfileSource}
			for _, tag := range c.add {
				change.add = append(change.add, customerProfileTag{Tag: tag})
			}
			change.apply(&set)
			view := set.view()
			if got, err := SerializeTags(view.Tags); err != nil || got != c.want || len(view.ProfileTags) != len(c.add) {
				t.Errorf("merged=%q want=%q profile=%q err=%v", got, c.want, view.ProfileTags, err)
			}
		})
	}
}

func TestCustomerProfileExtraString(t *testing.T) {
	extra := model.JSONMap{"group_name": "群名", "count": 3}
	if got := profileExtraString(extra, "group_name"); got != "群名" {
		t.Errorf("string value=%q", got)
	}
	if got := profileExtraString(extra, "count"); got != "" {
		t.Errorf("non-string value=%q", got)
	}
	if got := profileExtraString(nil, "group_name"); got != "" {
		t.Errorf("nil map=%q", got)
	}
}

func TestCustomerProfileJudgeFallback(t *testing.T) {
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{
		{Tags: []customerProfileTag{{Tag: "客户"}}},
		{Tags: []customerProfileTag{{Tag: "关注价格"}}},
	}}
	svc := &CustomerProfileService{judge: judge}
	agent := &model.AIAgent{ID: 7, Name: "画像智能体"}
	rule := &model.CustomerProfileRule{TagPool: model.JSONStrings{"价格"}}
	hub := &model.MessageHub{SenderName: "张三"}
	_, tags, err := svc.judgeWithFallback(context.Background(), agent, rule, &model.Customer{Name: "张三"}, hub, "多少钱？")
	if err != nil {
		t.Fatal(err)
	}
	if judge.calls != 2 {
		t.Fatalf("judge calls=%d want 2", judge.calls)
	}
	if strings.Contains(judge.prompts[1], "必须输出至少一个") || !strings.Contains(judge.prompts[1], "空数组") {
		t.Errorf("修正无效标签时仍应允许空结果: %q", judge.prompts[1])
	}
	if len(tags) == 0 {
		t.Fatal("重试成功后应产出标签")
	}
	for _, tag := range tags {
		if _, generic := genericProfileTags[tag.Tag]; generic {
			t.Errorf("产出了泛化标签 %q", tag.Tag)
		}
	}
}

func TestCustomerProfileJudgeSensitiveTagsBecomeNoSignal(t *testing.T) {
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{{
		Tags:    []customerProfileTag{{Tag: "关注药物戒断"}, {Tag: "长期服药史"}},
		Summary: "仅讨论用药话题",
	}}}
	service := &CustomerProfileService{judge: judge}
	judgement, tags, err := service.judgeWithFallback(t.Context(), &model.AIAgent{ID: 7}, nil, &model.Customer{}, &model.MessageHub{}, "最近在减药")
	if err != nil || len(tags) != 0 || judge.calls != 1 {
		t.Fatalf("敏感标签应作为 no_signal 处理，错误 %v，标签 %v，调用 %d", err, tags, judge.calls)
	}
	if judgement == nil || judgement.Summary != "对话包含敏感属性内容，已过滤" {
		t.Fatalf("敏感摘要应被过滤，实际 %+v", judgement)
	}
}

func TestCustomerProfileHistoryWindow(t *testing.T) {
	group := profileHistoryWindow(&model.MessageHub{IsGroup: true, ConversationID: "c1", SenderID: "u1"}, "g1")
	if group.ConversationID != "g1" || group.StablePeerID != "" {
		t.Errorf("group window=%+v", group)
	}
	withConversation := profileHistoryWindow(&model.MessageHub{ConversationID: "c1", SenderID: "u1"}, "c1")
	if withConversation.ConversationID != "c1" || withConversation.StablePeerID != "" {
		t.Errorf("private conversation window=%+v", withConversation)
	}
	withoutConversation := profileHistoryWindow(&model.MessageHub{SenderID: "u1"}, "sender:u1")
	if withoutConversation.ConversationID != "" || withoutConversation.StablePeerID != "u1" {
		t.Errorf("private sender window=%+v", withoutConversation)
	}
}

func TestAccountMessageGate_ProfilePolicy(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	account := &model.ChannelAccount{
		ID: 41, TenantID: 7, Status: 1, CustomerProfileAgentID: uintPtr(6),
		GroupProfileEnabled: true, GroupProfileMessageThreshold: 500,
		PrivateProfileEnabled: true, PrivateProfileMessageThreshold: 50,
	}
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return account, nil
	}}
	for _, tc := range []struct {
		name      string
		isGroup   bool
		threshold int
	}{
		{name: "group", isGroup: true, threshold: 500},
		{name: "private", threshold: 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decision, err := gate.Decide(ctx, AccountMessageScope{
				Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "41", IsGroup: tc.isGroup,
			}, AccountMessageProfile)
			if err != nil || !decision.Enabled || decision.Threshold != tc.threshold || decision.AgentID != 6 {
				t.Fatalf("decision=%+v err=%v want enabled threshold=%d agent=6", decision, err, tc.threshold)
			}
		})
	}
	account.CustomerProfileAgentID = nil
	if decision, _ := gate.Decide(ctx, AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "41"}, AccountMessageProfile); decision.Enabled {
		t.Fatal("profile module must stay disabled without an agent binding")
	}
}

func TestCustomerProfileJudgementUnmarshal(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		tags    []string
		summary string
	}{
		{
			name:    "object with object tags",
			raw:     `{"tags":[{"tag":"关注价格","category":"behavioral","confidence":0.8}],"summary":"价格敏感"}`,
			tags:    []string{"关注价格"},
			summary: "价格敏感",
		},
		{
			name: "object with string tags and aliases",
			raw:  `{"tags":["售后关注",{"name":"购买意向","type":"transactional","score":0.7}]}`,
			tags: []string{"售后关注", "购买意向"},
		},
		{
			name: "top level array",
			raw:  `[{"label":"需求紧迫","confidence":0.6},"关注竞品"]`,
			tags: []string{"需求紧迫", "关注竞品"},
		},
		{
			name: "object with string confidence and chinese keys",
			raw:  `{"tags":[{"标签":"关注售后","类别":"behavioral","置信度":"0.9"}]}`,
			tags: []string{"关注售后"},
		},
		{
			name: "comma separated string tags",
			raw:  `{"tags":"价格敏感,售后关注"}`,
			tags: []string{"价格敏感", "售后关注"},
		},
		{
			name: "tag confidence map",
			raw:  `{"tags":{"价格敏感":0.8}}`,
			tags: []string{"价格敏感"},
		},
		{
			name: "chinese tags key",
			raw:  `{"标签":["关注售后"]}`,
			tags: []string{"关注售后"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got customerProfileJudgement
			if err := json.Unmarshal([]byte(tc.raw), &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if got.Summary != tc.summary {
				t.Fatalf("summary = %q, want %q", got.Summary, tc.summary)
			}
			if len(got.Tags) != len(tc.tags) {
				t.Fatalf("tags = %#v, want %v", got.Tags, tc.tags)
			}
			for i, tag := range got.Tags {
				if tag.Tag != tc.tags[i] {
					t.Fatalf("tag[%d] = %q, want %q", i, tag.Tag, tc.tags[i])
				}
			}
		})
	}
}
