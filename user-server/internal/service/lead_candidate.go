package service

import (
	"strings"
)

func classifyLeadStatus(jd *LeadJudgement) string {
	if leadVerdictUnavailable(jd) || !jd.IsLead {
		return ""
	}
	return "new"
}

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
