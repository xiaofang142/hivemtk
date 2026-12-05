package service

func (poster *InboxConversationSummary) extractiveFallback(excerpts []inboxSummaryExcerpt, language, reason string) *InboxConversationSummary {
	poster.GenerationMode = "extractive"
	poster.FallbackReason = reason
	poster.Quotes = append([]inboxSummaryExcerpt(nil), excerpts[max(0, len(excerpts)-3):]...)
	poster.TextCount = len(poster.Quotes)
	poster.Overview = "AI 分析暂未生成。以下仅展示真实消息统计与最近的原文摘录，长消息已截取末尾。"
	poster.Headline = "原文摘录仅供回顾，不代表 AI 分析或完整聊天结论。"
	if language == "en" {
		poster.Overview = "AI analysis is unavailable. Showing message statistics and recent source excerpts only; long messages retain their ending."
		poster.Headline = "Source excerpts are for reference and do not represent AI analysis or conclusions about the full conversation."
	}
	return poster
}
