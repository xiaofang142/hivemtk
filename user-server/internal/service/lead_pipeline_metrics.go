package service

type LeadPipelineMetrics struct {
	MessagesIngest      int64
	TasksAnalyzed       int64
	NoSignal            int64
	Failed              int64
	Candidates          int64
	ValidLeads          int64
	EventsSubmitted     int64
	RecipientDeliveries int64
}

func rateBPS(numerator, denominator int64) int64 {
	if denominator <= 0 {
		return -1
	}
	return numerator * 10000 / denominator
}

func (m LeadPipelineMetrics) AnalysisRateBPS() int64 {
	return rateBPS(m.TasksAnalyzed, m.MessagesIngest)
}

func (m LeadPipelineMetrics) ValidRateBPS() int64 { return rateBPS(m.ValidLeads, m.TasksAnalyzed) }

func (m LeadPipelineMetrics) DeliveryPerEventBPS() int64 {
	return rateBPS(m.RecipientDeliveries, m.EventsSubmitted)
}
