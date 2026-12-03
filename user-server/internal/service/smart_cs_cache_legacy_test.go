package service

import "context"

func (o *SmartCSOrchestrator) lookupFAQAnswerCache(ctx context.Context, kbID, promptVersion string, vec []float32, result *HandleResult) (*HandleResult, bool) {
	return o.lookupFAQAnswerCacheAtThreshold(ctx, kbID, promptVersion, vec, result, o.confidenceThreshold)
}
