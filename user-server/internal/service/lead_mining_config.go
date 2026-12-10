package service

import "hivemtk-user/internal/model"

const leadMiningMinimumIntentScore = 50

func leadMinIntentScore(configured int) int {
	if configured < leadMiningMinimumIntentScore {
		return leadMiningMinimumIntentScore
	}
	if configured > 100 {
		return 100
	}
	return configured
}

func leadMiningConfigFromSnapshot(snapshot *LeadMiningConfigSnapshot) *model.LeadMiningConfig {
	config := &model.LeadMiningConfig{MinIntentScore: leadMiningMinimumIntentScore}
	if snapshot == nil {
		return config
	}
	config.Enabled = snapshot.Enabled
	config.Scope = snapshot.RuleScope
	config.Keywords = append(model.JSONStrings(nil), snapshot.Keywords...)
	config.Model = snapshot.Model
	return config
}
