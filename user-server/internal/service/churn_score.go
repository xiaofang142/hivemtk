package service

const (
	ChurnBandHealthy  = "healthy"
	ChurnBandWatch    = "watch"
	ChurnBandHighRisk = "high_risk"
)

type ChurnInput struct {
	RFMScore          float64
	MsgSlope30d       float64
	NegSentRatio      float64
	ReplyDelayProlong float64
}

func churnClamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func ChurnScore(in ChurnInput) float64 {
	return 40*churnClamp01(in.RFMScore) +
		25*churnClamp01(in.MsgSlope30d) +
		20*churnClamp01(in.NegSentRatio) +
		15*churnClamp01(in.ReplyDelayProlong)
}

func ChurnBand(score float64) string {
	if score > 70 {
		return ChurnBandHighRisk
	}
	if score >= 40 {
		return ChurnBandWatch
	}
	return ChurnBandHealthy
}
