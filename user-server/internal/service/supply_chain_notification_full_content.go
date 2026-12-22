package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func supplyChainCleanContentText(value string) string {
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\x00", "")
	return strings.TrimSpace(value)
}

func supplyChainFormatCustomerProfile(
	roleLabel string,
	customer *model.Customer,
	tags []repository.SupplyChainNotificationCustomerTag,
	account *repository.SupplyChainNotificationAccountContext,
) string {
	lines := []string{roleLabel}
	add := func(label string, value string) {
		value = supplyChainCleanContentText(value)
		if value != "" {
			lines = append(lines, label+"："+value)
		}
	}
	add("客户ID", customer.ID)
	add("统一ID", customer.UnifiedID)
	add("客户名", customer.Name)
	add("电话", customer.Phone)
	add("邮箱", customer.Email)
	add("WhatsApp", customer.WhatsAppPhone)
	add("微信号", customer.WechatOpenID)
	add("个人微信", customer.PersonalWXOpenID)
	add("飞书OpenID", customer.FeishuOpenID)
	add("企业微信外部联系人", customer.WeComExternalID)
	add("抖音OpenID", customer.DouyinOpenID)
	add("TikTok", customer.TikTokOpenID)
	add("快手", customer.KuaishouOpenID)
	add("小红书", customer.XiaohongshuID)
	add("闲鱼", customer.XianyuID)
	add("QQ", customer.QQOpenID)
	if customer.TelegramChatID != 0 {
		add("TelegramChatID", strconv.FormatInt(customer.TelegramChatID, 10))
	}
	add("Telegram用户名", customer.TelegramUsername)
	add("来源渠道", customer.SourceChannel)
	add("来源账号", customer.SourceAccountID)
	add("来源会话", customer.SourceConversationID)
	add("来源消息", customer.SourceMessageID)
	add("行业", customer.Industry)
	add("业务类型", customer.BusinessType)
	add("需求分类", customer.RequirementCategory)
	if customer.RFMScore != 0 {
		add("RFM评分", strconv.Itoa(customer.RFMScore))
	}
	add("流失风险", customer.ChurnRisk)
	if customer.OwnerAgentID != nil {
		add("归属智能体ID", strconv.FormatUint(uint64(*customer.OwnerAgentID), 10))
	}
	if customer.CompanyID != nil {
		add("公司ID", strconv.FormatInt(*customer.CompanyID, 10))
	}
	if customer.OwnerUserID != nil {
		add("负责人ID", strconv.FormatUint(uint64(*customer.OwnerUserID), 10))
	}
	if customer.FirstTouchAt != nil && !customer.FirstTouchAt.IsZero() {
		add("首次触达时间", customer.FirstTouchAt.UTC().Format(time.RFC3339))
	}
	if customer.LastTouchAt != nil && !customer.LastTouchAt.IsZero() {
		add("最近触达时间", customer.LastTouchAt.UTC().Format(time.RFC3339))
	}
	if flattened := supplyChainFlattenJSONStable(customer.CustomAttributes); flattened != "无" {
		add("自定义属性", flattened)
	}
	if customer.Tags != "" && customer.Tags != "[]" {
		if rawTags := model.GetCustomerTags(customer); len(rawTags) > 0 {
			add("客户标签列表", strings.Join(rawTags, "、"))
		}
	}
	if len(tags) > 0 {
		tagParts := make([]string, 0, len(tags))
		for _, tag := range tags {
			name := supplyChainCleanContentText(tag.Name)
			if name == "" {
				continue
			}
			category := supplyChainCleanContentText(tag.Category)
			source := supplyChainCleanContentText(tag.Source)
			tagParts = append(tagParts, fmt.Sprintf("%s（分类=%s，来源=%s）", name, category, source))
		}
		if len(tagParts) > 0 {
			add("客户标签", strings.Join(tagParts, "；"))
		}
	}
	if account != nil {
		accountID := strings.TrimSpace(account.Binding.ChannelAccountID)
		if accountID == "" && account.Account.ID != 0 {
			accountID = strconv.FormatUint(uint64(account.Account.ID), 10)
		}
		accountName := supplyChainCleanContentText(account.Account.Name)
		if accountName == "" {
			accountName = accountID
		}
		add("渠道账号名", accountName)
		add("渠道", account.ChannelCode)
		add("渠道账号ID", accountID)
	}
	return strings.Join(lines, "\n")
}

func supplyChainFormatContentItems(
	title string,
	items []repository.SupplyChainNotificationContentItem,
	omitted int,
) string {
	lines := []string{fmt.Sprintf("%s（展示 %d 条）", title, len(items))}
	for index, contentItem := range items {
		item := contentItem.Item
		revision := contentItem.Revision
		entryLabel := fmt.Sprintf("[%d] 当前有效条目", index+1)
		if index == 0 {
			entryLabel = fmt.Sprintf("[%d] 配对定版条目", index+1)
		}
		lines = append(lines, entryLabel)
		add := func(label string, value string) {
			value = supplyChainCleanContentText(value)
			if value != "" {
				lines = append(lines, label+"："+value)
			}
		}
		add("条目ID", item.ID)
		add("角色", item.Role)
		add("宿主类型", item.PrincipalType)
		add("状态", item.Status)
		visibleRevision := repository.SupplyChainItemVisibleRevision(item)
		add("当前版本", strconv.FormatUint(uint64(item.CurrentRevision), 10))
		add("实质版本", strconv.FormatUint(uint64(item.SubstantiveRevision), 10))
		add("可见版本", strconv.FormatUint(uint64(visibleRevision), 10))
		add("条目版本", strconv.FormatUint(uint64(revision.Revision), 10))
		if item.ValidFrom != nil && !item.ValidFrom.IsZero() {
			add("生效时间", item.ValidFrom.UTC().Format(time.RFC3339))
		}
		if item.ValidUntil != nil && !item.ValidUntil.IsZero() {
			add("失效时间", item.ValidUntil.UTC().Format(time.RFC3339))
		}
		add("来源账号ID", item.SourceAccountID)
		if contentItem.Account != nil {
			accountName := supplyChainCleanContentText(contentItem.Account.Account.Name)
			if accountName == "" {
				accountName = strings.TrimSpace(item.SourceAccountID)
			}
			add("渠道账号名", accountName)
			add("渠道", contentItem.Account.ChannelCode)
		}
		add("标题", revision.Title)
		add("产品服务类型", revision.ProductServiceType)
		add("描述", revision.Description)
		add("规格参数", supplyChainFlattenJSONStable(revision.SpecificationsJSON))
		add("数量交付", supplyChainFlattenJSONStable(revision.QuantityDeliveryJSON))
		add("价格", supplyChainFlattenJSONStable(revision.PriceJSON))
		add("时间窗口", supplyChainFlattenJSONStable(revision.TimeWindowJSON))
		add("地点与远程", supplyChainFlattenJSONStable(revision.LocationRemoteJSON))
		add("约束条件", supplyChainFlattenJSONStable(revision.ConstraintsJSON))
		add("状态原因", revision.StatusReason)
		if len(contentItem.Evidence) == 0 {
			lines = append(lines, "来源证据：无")
		} else {
			lines = append(lines, fmt.Sprintf("来源证据（%d 条）：", len(contentItem.Evidence)))
		}
		for evidenceIndex, evidence := range contentItem.Evidence {
			messageID := strings.TrimSpace(evidence.ExternalEventID)
			if strings.TrimSpace(evidence.SourceType) == "system_message" && evidence.SystemMessageID > 0 {
				messageID = strconv.FormatUint(evidence.SystemMessageID, 10)
			}
			evidenceLine := fmt.Sprintf(
				"  证据[%d]：证据ID=%s；来源类型=%s；账号=%s；会话=%s；消息=%s；作者=%s；时间=%s；支持字段=%s；摘录=%s",
				evidenceIndex+1,
				supplyChainCleanContentText(evidence.ID),
				supplyChainCleanContentText(evidence.SourceType),
				supplyChainCleanContentText(evidence.ChannelAccountID),
				supplyChainCleanContentText(evidence.ConversationID),
				supplyChainCleanContentText(messageID),
				supplyChainCleanContentText(evidence.AuthorID),
				evidence.OccurredAt.UTC().Format(time.RFC3339),
				supplyChainCleanContentText(evidence.SupportedField),
				supplyChainCleanContentText(evidence.QuoteReference),
			)
			lines = append(lines, evidenceLine)
		}
	}
	if omitted > 0 {
		lines = append(lines, fmt.Sprintf("说明：当前有效条目总数为 %d 条，已明确省略 %d 条未展示。", len(items)+omitted, omitted))
	}
	return strings.Join(lines, "\n")
}

func supplyChainFormatMatchSummary(pair model.SupplyChainMatchPair, scope *model.SupplyChainMatchScopeAuthorization) string {
	lines := []string{"匹配结论"}
	add := func(label string, value string) {
		value = supplyChainCleanContentText(value)
		if value != "" {
			lines = append(lines, label+"："+value)
		}
	}
	add("配对ID", pair.ID)
	add("配对状态", pair.Status)
	add("匹配分类", pair.FitClass)
	add("资格结论", supplyChainFlattenJSONStable(pair.QualificationJSON))
	add("价格说明", pair.PriceReason)
	if pair.MatchScopeID != nil {
		add("匹配范围ID", *pair.MatchScopeID)
	}
	if pair.MatchScopeVersion != nil {
		add("匹配范围版本", strconv.FormatUint(uint64(*pair.MatchScopeVersion), 10))
	}
	if scope != nil {
		add("授权通知组", scope.GrantedToGroupID)
		add("授权组版本", strconv.FormatUint(uint64(scope.GroupVersion), 10))
		if scope.AgentID > 0 {
			add("授权智能体ID", strconv.FormatUint(scope.AgentID, 10))
		}
		add("授权范围账号", supplyChainFlattenJSONStable(scope.AccountIDsJSON))
	}
	add("匹配数量", "1")
	return strings.Join(lines, "\n")
}

const (
	supplyChainCompactLeadMaxRunes      = 260
	supplyChainCompactLeadFieldMaxRunes = 120
)

func supplyChainFormatCompactLead(
	roleLabel string,
	customer *model.Customer,
	account *repository.SupplyChainNotificationAccountContext,
	listLabel string,
	revision model.SupplyChainItemRevision,
) string {
	lines := []string{roleLabel}
	add := func(label string, value string) {
		value = supplyChainCompactText(value, supplyChainCompactLeadFieldMaxRunes)
		if value != "" && value != "无" {
			lines = append(lines, label+"："+value)
		}
	}
	if customer != nil {
		add("客户", customer.Name)
	}
	if account != nil {
		channel := strings.TrimSpace(account.ChannelName)
		if channel == "" {
			channel = strings.TrimSpace(account.ChannelCode)
		}
		add("渠道", channel)
		add("账号", account.Account.Name)
	}
	lines = append(lines, listLabel+"：")
	add("标题", revision.Title)
	add("规格", supplyChainCompactFormatSpecifications(revision.SpecificationsJSON))
	add("数量", supplyChainCompactFormatQuantity(revision.QuantityDeliveryJSON))
	add("价格", supplyChainCompactFormatPrice(revision.PriceJSON))
	add("时间", supplyChainCompactFormatTimeWindow(revision.TimeWindowJSON))
	add("地点", supplyChainCompactFormatLocationRemote(revision.LocationRemoteJSON))
	add("约束", supplyChainCompactFormatConstraints(revision.ConstraintsJSON))
	return supplyChainFitCompactLines(lines, supplyChainCompactLeadMaxRunes)
}

func supplyChainFitCompactLines(lines []string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(strings.Join(lines, "\n")) <= maxRunes {
		return strings.Join(lines, "\n")
	}
	kept := make([]string, 0, len(lines))
	used := 0
	for _, line := range lines {
		needed := utf8.RuneCountInString(line)
		if len(kept) > 0 {
			needed++
		}
		if used+needed <= maxRunes {
			kept = append(kept, line)
			used += needed
			continue
		}
		remaining := maxRunes - used
		if len(kept) > 0 {
			remaining--
		}
		if remaining >= 8 {
			runes := []rune(line)
			kept = append(kept, strings.TrimSpace(string(runes[:remaining-1]))+"…")
		}
		break
	}
	return strings.Join(kept, "\n")
}

func supplyChainCompactText(value string, maxRunes int) string {
	value = strings.Join(strings.Fields(strings.ReplaceAll(value, "\x00", "")), " ")
	value = strings.TrimSpace(value)
	if maxRunes <= 0 || utf8.RuneCountInString(value) <= maxRunes {
		return value
	}
	runes := []rune(value)
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}

func supplyChainCompactDecodeJSON(raw string) (any, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return nil, false
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}
	return value, true
}

func supplyChainCompactObject(raw string) (map[string]any, bool) {
	value, ok := supplyChainCompactDecodeJSON(raw)
	if !ok {
		return nil, false
	}
	object, ok := value.(map[string]any)
	return object, ok
}

func supplyChainCompactStringField(object map[string]any, keys ...string) string {
	for _, key := range keys {
		raw, exists := object[key]
		if !exists {
			continue
		}
		if text, ok := raw.(string); ok {
			if cleaned := supplyChainCompactText(text, 0); cleaned != "" {
				return cleaned
			}
		}
	}
	return ""
}

func supplyChainCompactScalarField(object map[string]any, keys ...string) string {
	for _, key := range keys {
		raw, exists := object[key]
		if !exists {
			continue
		}
		switch typed := raw.(type) {
		case string:
			if cleaned := supplyChainCompactText(typed, 0); cleaned != "" {
				return cleaned
			}
		case json.Number:
			if text := typed.String(); text != "" {
				return text
			}
		case float64:
			return strconv.FormatFloat(typed, 'f', -1, 64)
		}
	}
	return ""
}

func supplyChainCompactRawFallback(raw string) string {
	value, ok := supplyChainCompactDecodeJSON(raw)
	if ok {
		return supplyChainCompactJSONText("", value)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	return supplyChainCompactText(raw, 0)
}

func supplyChainCompactFlattenJSON(raw string) string {
	return supplyChainCompactRawFallback(raw)
}

func supplyChainCompactFormatSpecifications(raw string) string {
	return supplyChainCompactRawFallback(raw)
}

func supplyChainCompactJSONText(prefix string, value any) string {
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			if supplyChainCompactJSONKeySkipped(key) {
				continue
			}
			if supplyChainCompactJSONKeyUnwrapped(key) {
				if rendered := supplyChainCompactJSONText(prefix, typed[key]); rendered != "" {
					parts = append(parts, rendered)
				}
				continue
			}
			label := supplyChainCompactJSONKeyLabel(key)
			nextPrefix := label
			if prefix != "" {
				nextPrefix = prefix + "." + label
			}
			if rendered := supplyChainCompactJSONKeyValue(nextPrefix, key, typed[key]); rendered != "" {
				parts = append(parts, rendered)
			}
		}
		return strings.Join(parts, "；")
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if rendered := supplyChainCompactJSONText("", item); rendered != "" {
				items = append(items, rendered)
			}
		}
		joined := strings.Join(items, "、")
		if joined == "" {
			return ""
		}
		if prefix == "" {
			return joined
		}
		return prefix + "：" + joined
	case string:
		cleaned := supplyChainCompactText(typed, 0)
		if cleaned == "" {
			return ""
		}
		if prefix == "" {
			return cleaned
		}
		return prefix + "：" + cleaned
	case json.Number:
		text := typed.String()
		if text == "" {
			return ""
		}
		if prefix == "" {
			return text
		}
		return prefix + "：" + text
	case float64:
		text := strconv.FormatFloat(typed, 'f', -1, 64)
		if prefix == "" {
			return text
		}
		return prefix + "：" + text
	case bool:
		if prefix == "" {
			return ""
		}
		if typed {
			return prefix + "：是"
		}
		return prefix + "：否"
	default:
		return ""
	}
}

func supplyChainCompactJSONKeyValue(prefix string, key string, value any) string {
	normalized := strings.ToLower(strings.TrimSpace(key))
	normalized = strings.ReplaceAll(normalized, "_", "")
	normalized = strings.ReplaceAll(normalized, "-", "")
	text, isString := value.(string)
	if isString {
		switch normalized {
		case "deliverymode", "mode":
			if label := supplyChainCompactDeliveryModeLabel(text); label != "" {
				return prefix + "：" + label
			}
			return ""
		case "billingperiod", "billingbasis":
			if label := supplyChainCompactBillingPeriodLabel(text); label != "" {
				return prefix + "：" + label
			}
			return ""
		}
	}
	return supplyChainCompactJSONText(prefix, value)
}

func supplyChainCompactJSONKeySkipped(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	normalized = strings.ReplaceAll(normalized, "_", "")
	normalized = strings.ReplaceAll(normalized, "-", "")
	if strings.HasSuffix(normalized, "unknown") {
		return true
	}
	switch normalized {
	case "id", "itemid", "customerid", "pairid", "evidenceid", "accountid", "sessionid",
		"conversationid", "messageid", "authorid", "tenantid", "agentid", "bindingid",
		"userid", "unifiedid", "sourceaccountid", "sourceconversationid", "sourcemessageid",
		"extractiontaskid", "role", "status", "version", "revision", "tags", "tagsource",
		"statusreason", "kind", "principalrelation", "principaltype":
		return true
	default:
		return false
	}
}

func supplyChainCompactJSONKeyUnwrapped(key string) bool {
	return strings.EqualFold(strings.TrimSpace(key), "raw")
}

func supplyChainCompactJSONKeyLabel(key string) string {
	normalized := strings.ToLower(strings.TrimSpace(key))
	normalized = strings.ReplaceAll(normalized, "_", "")
	normalized = strings.ReplaceAll(normalized, "-", "")
	switch normalized {
	case "location":
		return "地点"
	case "deliverymode":
		return "交付方式"
	case "remote":
		return "远程"
	case "quantity":
		return "数量"
	case "minquantity":
		return "最少数量"
	case "maxquantity":
		return "最多数量"
	case "amount":
		return "金额"
	case "minamount":
		return "最低"
	case "maxamount":
		return "最高"
	case "currency":
		return "币种"
	case "unit":
		return "单位"
	case "billingperiod":
		return "计费周期"
	case "billingbasis":
		return "计费"
	case "preferences":
		return "偏好"
	case "attributes":
		return "属性"
	case "hardconstraints":
		return "硬性约束"
	case "start":
		return "开始"
	case "end":
		return "结束"
	default:
		return key
	}
}

func supplyChainCompactKnownCurrencyLabel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "cny", "rmb", "人民币", "人民币元", "元人民币", "元", "块", "¥", "￥":
		return "元"
	case "usd", "美元", "美金", "$":
		return "美元"
	case "eur", "欧元", "€":
		return "欧元"
	case "gbp", "英镑", "£":
		return "英镑"
	case "jpy", "日元", "日圆", "円":
		return "日元"
	case "hkd", "港币", "港元":
		return "港元"
	default:
		return ""
	}
}

func supplyChainCompactBillingPeriodLabel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "one_time":
		return ""
	case "hour":
		return "小时"
	case "session":
		return "节"
	case "day":
		return "天"
	case "week":
		return "周"
	case "month":
		return "月"
	case "year":
		return "年"
	case "project":
		return "项目"
	default:
		return supplyChainCompactText(value, 0)
	}
}

func supplyChainCompactBillingPeriodKnown(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "one_time", "hour", "session", "day", "week", "month", "year", "project":
		return true
	default:
		return false
	}
}

func supplyChainCompactDeliveryModeLabel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "onsite_required", "onsite_only":
		return "线下"
	case "remote_allowed":
		return "可线上"
	case "remote_only":
		return "仅线上"
	default:
		return ""
	}
}

func supplyChainCompactAmountValue(value string) string {
	value = supplyChainCompactText(value, 0)
	if value == "" {
		return ""
	}
	if strings.Contains(value, ".") {
		trimmed := strings.TrimRight(value, "0")
		trimmed = strings.TrimRight(trimmed, ".")
		if trimmed != "" {
			return trimmed
		}
	}
	return value
}

func supplyChainCompactFormatPrice(raw string) string {
	object, ok := supplyChainCompactObject(raw)
	if !ok {
		return supplyChainCompactRawFallback(raw)
	}
	if rawText := supplyChainCompactStringField(object, "raw"); rawText != "" {
		return rawText
	}
	kind := strings.ToLower(supplyChainCompactScalarField(object, "kind"))
	if kind == "" {
		kind = strings.ToLower(supplyChainCompactScalarField(object, "status"))
	}
	prefix := ""
	switch kind {
	case "budget":
		prefix = "预算"
	case "quote", "quoted":
		prefix = "报价"
	case "negotiable":
		prefix = "面议"
	case "free":
		prefix = "免费"
	default:
		prefix = ""
	}
	rawCurrency := supplyChainCompactScalarField(object, "currency")
	currency := supplyChainCompactKnownCurrencyLabel(rawCurrency)
	if currency == "" {
		currency = supplyChainCompactText(rawCurrency, 0)
	}
	unit := supplyChainCompactText(supplyChainCompactScalarField(object, "unit"), 0)
	if unitLabel := supplyChainCompactKnownCurrencyLabel(unit); unitLabel != "" {
		if currency == "" {
			currency = unitLabel
		}
		unit = ""
	}
	period := supplyChainCompactBillingPeriodLabel(supplyChainCompactScalarField(object, "billing_period"))
	if period == "" {
		if rawBasis := supplyChainCompactScalarField(object, "billing_basis"); supplyChainCompactBillingPeriodKnown(rawBasis) {
			period = supplyChainCompactBillingPeriodLabel(rawBasis)
		}
	}
	amount := supplyChainCompactAmountValue(supplyChainCompactScalarField(object, "amount"))
	minAmount := supplyChainCompactAmountValue(supplyChainCompactScalarField(object, "min_amount"))
	maxAmount := supplyChainCompactAmountValue(supplyChainCompactScalarField(object, "max_amount"))
	amountPart := ""
	switch {
	case amount != "":
		amountPart = amount + currency
	case minAmount != "" && maxAmount != "":
		if minAmount == maxAmount {
			amountPart = minAmount + currency
		} else {
			amountPart = "最低" + minAmount + currency + "，最高" + maxAmount + currency
		}
	case minAmount != "":
		amountPart = "最低" + minAmount + currency
	case maxAmount != "":
		amountPart = "最高" + maxAmount + currency
	}
	if amountPart == "" {
		return prefix
	}
	denominator := ""
	if unit != "" && unit != currency {
		denominator = unit
	}
	if period != "" && period != currency && period != unit {
		if denominator == "" {
			denominator = period
		} else {
			denominator += "/" + period
		}
	}
	suffix := ""
	if denominator != "" {
		suffix = "/" + denominator
	}
	return prefix + amountPart + suffix
}

func supplyChainCompactTimeValue(value string) string {
	value = supplyChainCompactText(value, 0)
	if value == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}
	if parsed.Hour() == 0 && parsed.Minute() == 0 && parsed.Second() == 0 && parsed.Nanosecond() == 0 {
		return parsed.Format("2006-01-02")
	}
	return parsed.Format("2006-01-02 15:04")
}

func supplyChainCompactFormatTimeWindow(raw string) string {
	object, ok := supplyChainCompactObject(raw)
	if !ok {
		return supplyChainCompactRawFallback(raw)
	}
	if rawText := supplyChainCompactStringField(object, "raw"); rawText != "" {
		return rawText
	}
	if unknown, ok := object["unknown"].(bool); ok && unknown {
		return ""
	}
	start := supplyChainCompactTimeValue(supplyChainCompactScalarField(object, "start"))
	end := supplyChainCompactTimeValue(supplyChainCompactScalarField(object, "end"))
	switch {
	case start != "" && end != "" && start == end:
		return start
	case start != "" && end != "":
		return start + "至" + end
	case start != "":
		return start
	default:
		return end
	}
}

func supplyChainCompactFormatQuantity(raw string) string {
	object, ok := supplyChainCompactObject(raw)
	if !ok {
		return supplyChainCompactRawFallback(raw)
	}
	quantity := supplyChainCompactAmountValue(supplyChainCompactScalarField(object, "quantity"))
	minQuantity := supplyChainCompactAmountValue(supplyChainCompactScalarField(object, "min_quantity"))
	maxQuantity := supplyChainCompactAmountValue(supplyChainCompactScalarField(object, "max_quantity"))
	value := ""
	switch {
	case quantity != "":
		value = quantity
	case minQuantity != "" && maxQuantity != "":
		if minQuantity == maxQuantity {
			value = minQuantity
		} else {
			value = minQuantity + "-" + maxQuantity
		}
	case minQuantity != "":
		value = minQuantity
	case maxQuantity != "":
		value = maxQuantity
	default:
		if rawText := supplyChainCompactStringField(object, "raw"); rawText != "" {
			return rawText
		}
		return ""
	}
	if unit := supplyChainCompactText(supplyChainCompactScalarField(object, "unit"), 0); unit != "" {
		value += unit
	}
	return value
}

func supplyChainCompactFormatLocationRemote(raw string) string {
	object, ok := supplyChainCompactObject(raw)
	if !ok {
		return supplyChainCompactRawFallback(raw)
	}
	location := supplyChainCompactStringField(object, "location")
	rawMode := supplyChainCompactScalarField(object, "delivery_mode", "mode")
	if rawMode == "" {
		if remote, ok := object["remote"].(bool); ok && remote {
			rawMode = "remote_allowed"
		}
	}
	modeLabel := supplyChainCompactDeliveryModeLabel(rawMode)
	if location == "" {
		if rawText := supplyChainCompactStringField(object, "raw"); rawText != "" {
			return rawText
		}
	}
	switch {
	case location != "" && modeLabel != "":
		return location + "（" + modeLabel + "）"
	case location != "":
		return location
	default:
		return modeLabel
	}
}

func supplyChainCompactFormatConstraints(raw string) string {
	object, ok := supplyChainCompactObject(raw)
	if !ok {
		return supplyChainCompactRawFallback(raw)
	}
	parts := make([]string, 0)
	appendList := func(key string) {
		rawList, exists := object[key]
		if !exists {
			return
		}
		switch typed := rawList.(type) {
		case []any:
			for _, item := range typed {
				if text := supplyChainCompactText(supplyChainCompactJSONText("", item), 0); text != "" {
					parts = append(parts, text)
				}
			}
		case string:
			if text := supplyChainCompactText(typed, 0); text != "" {
				parts = append(parts, text)
			}
		}
	}
	for _, key := range []string{"preferences", "attributes", "hard_constraints"} {
		appendList(key)
	}
	if len(parts) > 0 {
		return strings.Join(parts, "、")
	}
	return supplyChainCompactStringField(object, "raw")
}

func supplyChainFlattenJSONStable(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return "无"
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return supplyChainCleanContentText(raw)
	}
	parts := make([]string, 0)
	supplyChainFlattenJSONValue("", value, &parts)
	if len(parts) == 0 {
		return "无"
	}
	return strings.Join(parts, "；")
}

func supplyChainFlattenJSONValue(prefix string, value any, parts *[]string) {
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			nextPrefix := key
			if prefix != "" {
				nextPrefix = prefix + "." + key
			}
			supplyChainFlattenJSONValue(nextPrefix, typed[key], parts)
		}
	case []any:
		for index, item := range typed {
			nextPrefix := fmt.Sprintf("[%d]", index)
			if prefix != "" {
				nextPrefix = fmt.Sprintf("%s[%d]", prefix, index)
			}
			supplyChainFlattenJSONValue(nextPrefix, item, parts)
		}
	case string:
		cleaned := supplyChainCleanContentText(typed)
		if cleaned != "" {
			if prefix == "" {
				*parts = append(*parts, cleaned)
			} else {
				*parts = append(*parts, prefix+"="+cleaned)
			}
		}
	case json.Number:
		if prefix == "" {
			*parts = append(*parts, typed.String())
		} else {
			*parts = append(*parts, prefix+"="+typed.String())
		}
	case float64:
		*parts = append(*parts, prefix+"="+strconv.FormatFloat(typed, 'f', -1, 64))
	case bool:
		*parts = append(*parts, prefix+"="+strconv.FormatBool(typed))
	case nil:
	}
}
