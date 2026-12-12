package service

import "strings"

func resolveGroupMemberRole(senderID, memberRole, businessRole string) string {
	if strings.TrimSpace(senderID) == "" {
		return "unknown"
	}
	switch strings.ToLower(strings.TrimSpace(businessRole)) {
	case "demand", "supply", "broker", "resource":
		return strings.ToLower(strings.TrimSpace(businessRole))
	}
	r := strings.ToLower(strings.TrimSpace(memberRole))
	if r == "" {
		return "member"
	}
	return r
}
