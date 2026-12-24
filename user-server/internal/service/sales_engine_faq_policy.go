package service

import (
	"context"
	"strings"
	"unicode"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func faqFastQuestionSafe(question string) bool {
	return !MatchTransferKeywords(question) && !MatchExplicitKeywords(question) &&
		!MatchUrgentKeywords(question) && ClassifyEmotion(question) == EmotionNeutral
}

func normalizedFAQQuestion(question string) string {
	value := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, question)
	return strings.TrimRight(value, "?？。.!！")
}

func faqQuestionCovered(question, standard string) bool {
	q, s := normalizedFAQQuestion(question), normalizedFAQQuestion(standard)
	if q == "" || s == "" {
		return false
	}
	if q == s {
		return true
	}
	switch q {
	case "介绍下项目", "介绍一下项目", "介绍下产品", "介绍一下产品", "项目介绍", "产品介绍":
		return s == "hivemtk是什么" || s == "项目是什么" || s == "产品是什么"
	default:
		return false
	}
}

func (o *SmartCSOrchestrator) faqHasPriorAnswer(ctx context.Context, in *IncomingContext, session *model.CustomerSession) bool {
	if o.messageRepo == nil || in == nil || session == nil || session.SessionID == "" ||
		normalizeServiceGroupCode(session.GroupCode) != normalizeServiceGroupCode(in.GroupCode) || session.AccountID != in.AccountID {
		return true
	}
	tenantID, _ := tenant.FromContext(ctx)
	if tenantID == 0 {
		if tenant.IsMultiTenant() {
			return true
		}
		tenantID = tenant.DefaultTenantID
	}
	if session.TenantID != 0 && session.TenantID != tenantID {
		return true
	}
	rows, err := o.messageRepo.ListRecentDescBySessionID(ctx, session.SessionID, 20)
	if err != nil {
		return true
	}
	for _, row := range rows {
		if row.TenantID != tenantID {
			return true
		}
		if !row.IsInternal && strings.TrimSpace(row.Content) != "" &&
			(row.SenderType == "ai" || row.SenderType == "agent" || row.SenderType == "human") {
			return true
		}
	}
	return false
}
