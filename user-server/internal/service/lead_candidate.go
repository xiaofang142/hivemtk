package service

import (
	"strings"
)

// classifyLeadStatus 决定线索入库状态。
//
// 线索智能体的职责是「发现线索并通知员工」，不是给线索评分排队。
// 因此判定为线索（is_lead=true）即入库为 new 并触发通知，不再以分数阈值或
// 证据完整性作为分水岭：LLM 说这是线索，员工就该看到它，由人跟进判断价值。
// 非线索返回空串，不建线索。
func classifyLeadStatus(jd *LeadJudgement) string {
	if jd == nil || !jd.IsLead {
		return ""
	}
	return "new"
}

// leadStatusRank 线索状态优先级：数字越大越靠后（已推进），只升不降。
// 覆盖前端/后端全部枚举值，避免白名单漏项导致已转化线索被打回。
func leadStatusRank(status string) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "candidate":
		return 0
	case "new":
		return 1
	case "notified":
		return 2
	case "following":
		return 3
	case "qualified":
		return 4
	case "converted", "won":
		return 5
	case "ignored", "invalid", "lost":
		return 6
	default:
		return 1
	}
}

// promoteStatus 计算更新后的线索状态：只升级不降级（D14）。
// 已通知/跟进/转化/终态保持原状态，不被自动判定改写。
func promoteStatus(current string, jd *LeadJudgement) string {
	next := classifyLeadStatus(jd)
	if next == "" {
		return current
	}
	if leadStatusRank(current) >= leadStatusRank(next) {
		return current
	}
	return next
}
