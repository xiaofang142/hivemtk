package service

func aiGenerationFallbackDispositionReason(closed bool, err error, result *HandleResult) string {
	if closed {
		return ""
	}
	if err != nil {
		return "ai_failed"
	}
	if result == nil {
		return "ai_nil_result"
	}
	return ""
}
