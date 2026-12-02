package service

import (
	"fmt"
	"strings"
)

func groupCustomerUnifiedID(tenantID uint, platform, accountID, groupID string) string {
	return fmt.Sprintf("grp:%d:%s:%s:%s", tenantID,
		strings.ToLower(strings.TrimSpace(platform)),
		strings.TrimSpace(accountID),
		strings.TrimSpace(groupID))
}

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
