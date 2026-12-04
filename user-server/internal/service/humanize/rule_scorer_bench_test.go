package humanize

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
)

var benchReplies = []struct {
	name    string
	reply   string
	intent  string
	message string
}{
	{
		name:    "短自然回复",
		reply:   "嗯嗯，可以的，您看这个套餐比较适合您~",
		intent:  "pricing_inquiry",
		message: "多少钱",
	},
	{
		name:    "中等业务回复",
		reply:   "好的，我帮您看下哈，根据您刚才说的需求，其实我们的标准版就够用了，月付 199，一年下来比月付省 400 多。要不我先帮您开个试用？",
		intent:  "pricing_inquiry",
		message: "你们这个套餐多少钱",
	},
	{
		name:    "长回复+AI痕迹",
		reply:   "首先，我理解您的担忧。其次，作为一款致力于提供卓越服务的解决方案，我们的产品具备以下核心优势：第一，全方位的功能覆盖；第二，专业的技术支持；第三，值得信赖的品牌保证。综上所述，我们坚信本产品能够完美满足您的需求。建议您立即注册体验，开启智能化之旅。",
		intent:  "objection_price",
		message: "感觉有点贵啊",
	},
	{
		name:    "500字长文",
		reply:   strings.Repeat("嗯好的，我帮您看下哈。这个功能我们之前也帮很多客户配置过，", 10) + "您放心。",
		intent:  "feature_demo",
		message: "能详细讲下这个功能怎么用吗",
	},
	{
		name:    "纯机器腔",
		reply:   "根据您的查询，我已检索到相关信息。该产品具备以下特性：1. 高效；2. 稳定；3. 安全。请问您是否需要进行进一步的咨询？",
		intent:  "general",
		message: "你好",
	},
	{
		name:    "含emoji和语气词",
		reply:   "哈哈，没问题哒～ 您看这样行不？先试用 3 天，合适再续费，OK 的哈？😊",
		intent:  "trial_request",
		message: "想先试试",
	},
}

func BenchmarkRuleScorer_RuleOnly(b *testing.B) {
	s := NewRuleScorer()
	sample := benchReplies[1]

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		input := &dto.HumanizeEvalInput{
			AIReply:         sample.reply,
			Intent:          sample.intent,
			CustomerMessage: sample.message,
		}
		ctx := context.Background()
		_, err := s.Evaluate(ctx, input)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRuleScorer_AllSamples(b *testing.B) {
	s := NewRuleScorer()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx := context.Background()
		for _, sample := range benchReplies {
			input := &dto.HumanizeEvalInput{
				AIReply:         sample.reply,
				Intent:          sample.intent,
				CustomerMessage: sample.message,
			}
			_, _ = s.Evaluate(ctx, input)
		}
	}
}

func BenchmarkRuleScorer_Parallel(b *testing.B) {
	s := NewRuleScorer()
	sample := benchReplies[1]

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		ctx := context.Background()
		for pb.Next() {
			input := &dto.HumanizeEvalInput{
				AIReply:         sample.reply,
				Intent:          sample.intent,
				CustomerMessage: sample.message,
			}
			_, _ = s.Evaluate(ctx, input)
		}
	})
}
