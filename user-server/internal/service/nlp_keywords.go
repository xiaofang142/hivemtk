package service

import "strings"

var NLPKeywords = struct {
	Transfer []string
	Explicit []string
	Urgent   []string
}{
	Transfer: []string{
		"转人工", "转接人工", "人工客服", "真人客服", "找人工",
		"找客服", "人工服务", "真人", "找人",
	},
	Explicit: []string{
		"转人工", "人工客服", "找人工", "真人客服", "转接人工",
		"real agent", "human agent", "transfer to human",
	},
	Urgent: []string{
		"投诉", "举报", "曝光", "315", "消协", "工商局",
		"紧急", "着急", "马上", "立刻", "赶紧", "快点",
		"骗子", "假货", "垃圾", "再也不买",
		"退钱", "退款", "赔钱", "赔偿",
	},
}

const negationWindow = 6

var negationWords = []string{"不用", "别", "无需", "不需要", "不想"}

func hasNegationBefore(lower string, idx int) bool {
	if idx <= 0 {
		return false
	}
	prefix := []rune(lower[:idx])
	lo := len(prefix) - negationWindow
	if lo < 0 {
		lo = 0
	}
	window := string(prefix[lo:])
	for _, n := range negationWords {
		if strings.Contains(window, n) {
			return true
		}
	}
	return false
}

func matchKeywords(content string, kws []string) bool {
	if content == "" {
		return false
	}
	lower := strings.ToLower(content)
	for _, kw := range kws {
		kwLower := strings.ToLower(kw)
		off := 0
		for {
			i := strings.Index(lower[off:], kwLower)
			if i < 0 {
				break
			}
			abs := off + i
			if !hasNegationBefore(lower, abs) {
				return true
			}
			off = abs + len(kwLower)
			if off >= len(lower) {
				break
			}
		}
	}
	return false
}

func MatchTransferKeywords(content string) bool {
	return matchKeywords(content, NLPKeywords.Transfer)
}

func MatchExplicitKeywords(content string) bool {
	return matchKeywords(content, NLPKeywords.Explicit)
}

func MatchUrgentKeywords(content string) bool {
	return matchKeywords(content, NLPKeywords.Urgent)
}
