package service

import "hivemtk-user/internal/model"

// leadMiningMinimumIntentScore 线索意向分的历史最低口径。
// 判定链路已不再分流（判定为线索即入库通知），但规则快照签名仍引用此值，
// 移除会改变缓存键，因此保留常量本身。
const leadMiningMinimumIntentScore = 50

func leadMiningConfigFromSnapshot(snapshot *LeadMiningConfigSnapshot) *model.LeadMiningConfig {
	config := &model.LeadMiningConfig{}
	if snapshot == nil {
		return config
	}
	config.Enabled = snapshot.Enabled
	config.Scope = snapshot.RuleScope
	config.Keywords = append(model.JSONStrings(nil), snapshot.Keywords...)
	config.Model = snapshot.Model
	config.MinIntentScore = snapshot.MinIntentScore
	return config
}
