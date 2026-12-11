package service

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"hivemtk-user/internal/dto"
)

const pureChitchatReplyPolicy = "\n\n【本轮回复边界：纯闲聊】\n只自然回应当前闲聊话题。不要主动推荐产品，不要追加部署、试用、购买、留资、联系方式或产品行动引导。人设中面向业务问题的产品介绍、依据和下一步格式在本轮不适用。"

func salesMessageIsPureChitchat(message string, intent *dto.RecognizeResult) bool {
	if intent == nil || intent.Confidence < .7 || strings.TrimSpace(message) == "" {
		return false
	}
	if intent.IntentType != IntentSocial && intent.IntentType != IntentGreeting {
		return false
	}
	for _, rule := range fineIntentRules {
		for _, subtype := range rule.minors {
			if subtype.minor != IntentMinorConsultGeneral && intent.IntentSubtype == subtype.minor {
				return false
			}
		}
	}
	for _, name := range []string{"product", "price", "quantity"} {
		if value := intent.Entities[name]; value != nil && strings.TrimSpace(fmt.Sprint(value)) != "" {
			return false
		}
	}
	return !salesMessageHasBusinessKeywords(message)
}

func salesMessageHasBusinessKeywords(message string) bool {
	message = strings.ToLower(message)
	for _, definition := range DefaultIntents {
		switch definition.Type {
		case IntentPriceInquiry, IntentObjectionPrice, IntentObjectionCompetitor,
			IntentPurchase, IntentAskProduct, IntentAskService, IntentAfterSale, IntentComplaint:
		default:
			continue
		}
		for _, keyword := range definition.Keywords {
			if utf8.RuneCountInString(keyword) < 2 || keyword == "怎么办" || keyword == "有问题" {
				continue
			}
			if strings.Contains(message, strings.ToLower(keyword)) {
				return true
			}
		}
	}
	for _, keyword := range []string{"部署", "安装", "接入", "配置", "报错", "协议", "授权", "备份", "deploy", "install", "pricing", "refund"} {
		if strings.Contains(message, keyword) {
			return true
		}
	}
	return false
}

func salesRequestWithChitchatPolicy(request *SalesRequest) *SalesRequest {
	requestCopy := *request
	configCopy := *request.Config
	configCopy.Persona += pureChitchatReplyPolicy
	requestCopy.Config = &configCopy
	return &requestCopy
}
