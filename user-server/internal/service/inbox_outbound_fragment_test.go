package service

import "testing"

// TestOutboundFragmentDetection_CoversRealCorruption 用 2026-12-07 线上小红书实际落库的
// 四条污染样本守卫碎片判定：长度 72/74/80/97、结尾是打乱字符，本质是同一段回复。
func TestOutboundFragmentDetection_CoversRealCorruption(t *testing.T) {
	original := "AI 智能体帮你 7×24 接待客户：① 挂你的知识库答题 ② 自动识别客户意向 ③ 按 SOP 自动跟进 你想让它先接待哪个渠道的私信？"
	fragments := []string{
		"AI 智能体帮你 7×24 接待客户：① 挂你的知识库答题 ② 自动识别客户意向 ③ 按 SOP 自动跟进 你想让它先接待哪个渠道的私信？OP知识库想让它向 P 的 自动接待哪知② ① 挂先接待",
		"AI 智能体帮你 7×24 接待客户：① 挂你的知识库答题 ② 自动识别客户意向 ③ 按 SOP 自动跟进 你想让它先接待哪个渠道的私信？ 个渠",
		"AI 智能体帮你 7×24 接待客户：① 挂你的知识库答题 ② 自动识别客户意向 ③ 按 SOP 自动跟进 你想让它先接待哪个渠道的私信？动向S你 识别客 OP",
	}
	for i, frag := range fragments {
		if !outboundContentIsFragment(original, frag) {
			t.Fatalf("碎片 %d 未被识别为原回复的碎片: %q", i, frag)
		}
	}
}

// TestOutboundFragmentDetection_KeepsGenuineDifferentMessages 真正不同的消息不能被误杀。
func TestOutboundFragmentDetection_KeepsGenuineDifferentMessages(t *testing.T) {
	original := "AI 智能体帮你 7×24 接待客户：挂你的知识库答题"
	others := []string{
		"当前没有在线客服，您的诉求已记录，客服上线后会第一时间回复您",
		"已为您生成 6 大典型场景卡片，您对哪一类最感兴趣？",
		"好的",
		"稍等我看一下",
	}
	for i, o := range others {
		if outboundContentIsFragment(original, o) {
			t.Fatalf("无关消息 %d 被误判为碎片: %q", i, o)
		}
	}
}

// TestOutboundFragmentDetection_ShortTextExempt 过短正文不参与判定，避免误伤正常重复发言。
func TestOutboundFragmentDetection_ShortTextExempt(t *testing.T) {
	if outboundContentIsFragment("好的收到谢谢", "好的") {
		t.Fatalf("短文本不应判为碎片（阈值 %d 字）", leadNotifyFragmentMinRunes)
	}
}

// TestOutboundFragmentDetection_PrefixPlusGarbage 守卫线上实际形态：客户端截一段
// 原文前缀后再拼乱序尾巴（"…按 SOP 自动 按SOP"），既非纯前缀也非纯重排。
func TestOutboundFragmentDetection_PrefixPlusGarbage(t *testing.T) {
	base := "AI 智能体帮你 7×24 接待客户：挂你的知识库答题 自动识别客户意向 按 SOP 自动跟进 你想让它先接待哪个渠道的私信？"
	corrupt := "AI 智能体帮你 7×24 接待客户：挂你的知识库答题 自动识别客户意向 按 SOP 自动 按SOP"
	if !outboundContentIsFragment(base, corrupt) {
		t.Fatalf("前缀+乱码尾巴形态未被识别为碎片: %q", corrupt)
	}
}

// TestOutboundFragmentDetection_NoFalsePositiveOnSharedPrefix 两段不同的话偶然共享
// 开头几个字不能被误杀（要求探针长度达到阈值且占多数）。
func TestOutboundFragmentDetection_NoFalsePositiveOnSharedPrefix(t *testing.T) {
	a := "好的，我这边已经帮您登记了需求，稍后会有同事联系您确认细节"
	b := "好的，请问您方便留一个电话吗？我们安排顾问跟您对接具体方案"
	if outboundContentIsFragment(a, b) {
		t.Fatal("共享开场白的两个不同回复不应判为碎片")
	}
}
