package service

import "strings"

var platformNoticeMarkers = []string{
	"对方关注或回复你之前",
	"最多只能发1条",
	"已连续聊天",
	"获得聊天状态",
	"暂不支持该消息类型",
	"请到手机端查看",
	"请到抖音手机端查看",
	"朋友验证",
	"消息已发出，但被对方拒收",
	"发送失败，请稍后重试",
}

func IsPlatformSystemNotice(content string) bool {
	norm := strings.Join(strings.Fields(content), "")
	if norm == "" {
		return false
	}
	for _, m := range platformNoticeMarkers {
		if strings.Contains(norm, m) {
			return true
		}
	}
	return false
}
