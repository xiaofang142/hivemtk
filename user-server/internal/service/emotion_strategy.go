package service

type EmotionType string

const (
	EmotionNeutral   EmotionType = "neutral"
	EmotionAnger     EmotionType = "anger"
	EmotionAnxiety   EmotionType = "anxiety"
	EmotionSatisfied EmotionType = "satisfied"
)

var emotionKeywords = struct {
	Anger     []string
	Anxiety   []string
	Satisfied []string
}{
	Anger: []string{
		"投诉", "举报", "曝光", "315", "消协", "工商局",
		"骗子", "假货", "垃圾", "再也不买",
		"退钱", "退款", "赔钱", "赔偿",
	},
	Anxiety: []string{
		"紧急", "着急", "马上", "立刻", "赶紧", "快点",
	},
	Satisfied: []string{
		"很满意", "太好了", "非常好", "靠谱", "五星好评", "推荐朋友",
	},
}

func ClassifyEmotion(content string) EmotionType {
	if matchKeywords(content, emotionKeywords.Anger) {
		return EmotionAnger
	}
	if matchKeywords(content, emotionKeywords.Anxiety) {
		return EmotionAnxiety
	}
	if matchKeywords(content, emotionKeywords.Satisfied) {
		return EmotionSatisfied
	}
	return EmotionNeutral
}

type EmotionStrategy struct {
	TransferToHuman bool
	TransferReason  string
	ReplyHint       string
}

func StrategyForEmotion(e EmotionType) EmotionStrategy {
	switch e {
	case EmotionAnger:
		return EmotionStrategy{
			TransferToHuman: true,
			TransferReason:  "检测到强烈不满或投诉情绪，转高级客服优先补偿处理",
		}
	case EmotionAnxiety:
		return EmotionStrategy{
			ReplyHint: "客户处于焦虑等待状态：回复必须明确当前处理进度、下一步动作与预计完成时间，避免空泛安抚。",
		}
	case EmotionSatisfied:
		return EmotionStrategy{
			ReplyHint: "客户表现出满意情绪：可自然邀请其推荐给朋友或留下评价，语气克制、点到为止不强推。",
		}
	default:
		return EmotionStrategy{}
	}
}
