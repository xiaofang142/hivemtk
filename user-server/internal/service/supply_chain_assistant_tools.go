package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

const (
	CRMAssistantToolQuerySupplier                = "crm.query_supplier"
	CRMAssistantToolQueryServiceProvider         = "crm.query_service_provider"
	CRMAssistantToolSupplyChainItems             = "supply_chain.query_items"
	CRMAssistantToolSupplyChainMatches           = "supply_chain.query_matches"
	CRMAssistantToolSupplyChainCustomerKnowledge = "supply_chain.query_customer_knowledge"
)

var (
	ErrSupplyChainAssistantUnavailable = errors.New("supply-chain assistant tool unavailable")
	ErrSupplyChainAssistantQueryFailed = errors.New("supply-chain assistant query failed")
)

var supplyChainAssistantToolAliases = map[string]string{
	CRMAssistantToolQuerySupplier:                "supplier",
	"supply_chain.query_suppliers":               "supplier",
	CRMAssistantToolQueryServiceProvider:         "service_provider",
	"supply_chain.query_service_providers":       "service_provider",
	CRMAssistantToolSupplyChainItems:             "items",
	"supply_chain.query_buyer_items":             "items",
	"supply_chain.query_seller_items":            "items",
	CRMAssistantToolSupplyChainMatches:           "matches",
	CRMAssistantToolSupplyChainCustomerKnowledge: "knowledge",
	"crm.query_customer_knowledge":               "knowledge",
	"crm.query_supply_chain_items":               "items",
	"crm.query_supply_chain_matches":             "matches",
	"crm.query_supply_chain_knowledge":           "knowledge",
	"supply_chain.query_supplier":                "supplier",
	"supply_chain.query_service_provider":        "service_provider",
}

type SupplyChainAssistantViewer struct {
	TenantID uint
	UserID   uint
	Scope    CustomerDataScope
}

type SupplyChainAssistantQueryOptions struct {
	CustomerID        string
	ItemID            string
	Keyword           string
	Role              string
	AccountID         string
	Industry          string
	IncludeHistorical bool
	Limit             int
}

type SupplyChainAssistantKnowledgeFact struct {
	TenantID     uint
	FactID       uint64
	CustomerID   string
	CustomerName string
	ItemID       string
	ItemRevision uint
	EvidenceID   string
	Field        string
	Value        string
	SourceType   string
	AccountID    string
	SessionID    string
	MessageID    string
	AuthorID     string
}

type SupplyChainAssistantQueryResult struct {
	Input          SupplyChainQueryInput
	KnowledgeFacts []SupplyChainAssistantKnowledgeFact
	Coverage       string `json:"coverage"`
	Truncated      bool   `json:"truncated"`
}

type SupplyChainAssistantEntityQuery struct {
	Keyword    string
	CustomerID string
	AccountID  string
	Industry   string
	Limit      int
}

type SupplyChainAssistantEntityRecord struct {
	TenantID     uint
	Kind         string
	ID           string
	Name         string
	CustomerID   string
	CustomerName string
	AccountID    string
	Role         string
	Remark       string
	Tags         string
	Source       string
	SourceRef    string
}

type SupplyChainAssistantEntityResult struct {
	Proofs    SupplyChainQueryPermissionProofs
	Records   []SupplyChainAssistantEntityRecord
	Coverage  string `json:"coverage"`
	Truncated bool   `json:"truncated"`
}

type SupplyChainAssistantToolOutput struct {
	Evidence  []CRMAssistantEvidence `json:"evidence"`
	Coverage  string                 `json:"coverage"`
	Truncated bool                   `json:"truncated"`
}

type SupplyChainAssistantDataProvider interface {
	LoadSupplyChainAssistantQuery(context.Context, SupplyChainAssistantViewer, SupplyChainAssistantQueryOptions) (SupplyChainAssistantQueryResult, error)
	SearchSupplyChainAssistantEntities(context.Context, SupplyChainAssistantViewer, string, SupplyChainAssistantEntityQuery) (SupplyChainAssistantEntityResult, error)
}

type SupplyChainAssistantToolset struct {
	provider   SupplyChainAssistantDataProvider
	permission *CustomerPermissionService
	nowFn      func() time.Time
}

func NewSupplyChainAssistantToolset(store repository.SupplyChainAssistantDataStore) *SupplyChainAssistantToolset {
	return NewSupplyChainAssistantToolsetWithSourceAuthorizer(store, nil)
}

func NewSupplyChainAssistantToolsetWithSourceAuthorizer(store repository.SupplyChainAssistantDataStore, sourceAuthorizer SupplyChainAssistantSourceAuthorizer) *SupplyChainAssistantToolset {
	permission := NewCustomerPermissionService()
	var provider SupplyChainAssistantDataProvider
	if store != nil {
		provider = &supplyChainAssistantDatabaseProvider{
			store: store, permission: permission, sourceAuthorizer: sourceAuthorizer, nowFn: time.Now,
		}
	}
	return &SupplyChainAssistantToolset{provider: provider, permission: permission, nowFn: time.Now}
}

func NewSupplyChainAssistantToolsetWithProvider(provider SupplyChainAssistantDataProvider, permission *CustomerPermissionService) *SupplyChainAssistantToolset {
	if permission == nil {
		permission = NewCustomerPermissionService()
	}
	return &SupplyChainAssistantToolset{provider: provider, permission: permission, nowFn: time.Now}
}

type CRMAssistantQuestionConditions struct {
	Keyword           string
	CustomerID        string
	ItemID            string
	Role              string
	AccountID         string
	Industry          string
	IncludeHistorical bool
	Limit             int
}

func ParseCRMAssistantQuestion(question string) CRMAssistantQuestionConditions {
	trimmed := strings.TrimSpace(question)
	lower := strings.ToLower(trimmed)
	conditions := CRMAssistantQuestionConditions{}
	if supplyChainAssistantContainsAny(lower, "历史", "过去", "曾经", "已解决", "已撤回", "history", "historical") {
		conditions.IncludeHistorical = true
	}
	if supplyChainAssistantContainsAny(lower, "买方条目", "买方", "买家", "采购", "buyer") {
		conditions.Role = SupplyChainQueryRoleBuyer
	} else if supplyChainAssistantContainsAny(lower, "卖方条目", "卖方", "卖家", "seller") {
		conditions.Role = SupplyChainQueryRoleSeller
	}
	conditions.CustomerID = supplyChainAssistantPrefixedValue(trimmed, "customer_id", "customer", "客户ID", "客户编号", "客户")
	conditions.ItemID = supplyChainAssistantPrefixedValue(trimmed, "item_id", "item", "条目ID", "条目编号", "条目")
	conditions.Keyword = supplyChainAssistantPrefixedValue(trimmed, "keyword", "关键词", "查询词", "搜索词")
	if conditions.Keyword == "" {
		conditions.Keyword = supplyChainAssistantQuotedValue(trimmed)
	}
	conditions.AccountID = supplyChainAssistantPrefixedValue(trimmed, "account_id", "account", "账号ID", "账号")
	conditions.Industry = supplyChainAssistantPrefixedValue(trimmed, "industry", "行业")
	if conditions.Keyword == "" {
		conditions.Keyword = supplyChainAssistantQuestionKeyword(trimmed, conditions)
	}
	return conditions
}

var supplyChainAssistantQuestionReplacer = strings.NewReplacer(
	"帮我看看", " ", "帮我查一下", " ", "帮我查", " ", "帮我找", " ", "帮我", " ", "请帮我", " ", "麻烦", " ", "请", " ",
	"查一下", " ", "查询一下", " ", "查询", " ", "查找", " ", "搜索一下", " ", "搜索", " ", "查这个", " ", "看看", " ",
	"找一下", " ", "找出", " ", "列出", " ", "告诉我", " ", "告诉", " ",
	"哪条", " ", "哪个", " ", "哪位", " ", "哪家", " ", "哪里", " ", "可以", " ", "能否", " ", "是否", " ",
	"谁能承接", " ", "谁能做", " ", "谁可以", " ", "谁能", " ", "可以承接", " ", "来承接", " ", "承接", " ",
	"给原话", " ", "给出来源", " ", "还需要什么", " ", "需要什么", " ", "又能提供什么", " ", "能提供什么", " ", "提供什么", " ",
	"有哪些", " ", "有没有", " ", "哪些", " ", "什么", " ", "怎么样", " ", "如何", " ",
	"的报价", " ", "的产品", " ", "的服务商", " ", "和客户知识出处", " ", "客户知识", " ", "知识库", " ", "知识", " ",
	"出处", " ", "匹配", " ", "撮合", " ", "配对", " ", "原话", " ", "历史", " ", "过去", " ", "曾经", " ",
	"供应商", " ", "供货商", " ", "服务商", " ", "服务提供", " ", "买方条目", " ", "卖方条目", " ", "买方", " ",
	"卖方", " ", "买家", " ", "卖家", " ", "采购", " ", "招聘", " ", "求职", " ", "求购", " ", "业务", " ",
	"需求", " ", "资源", " ", "条目", " ", "报价", " ",
	"find", " ", "search", " ", "please", " ", "which", " ",
	"service providers", " ", "customers", " ", "suppliers", " ", "items", " ", "accounts", " ", "keywords", " ", "industries", " ",
	"customer_id", " ", "customer", " ", "客户id", " ", "客户编号", " ", "客户资料", " ", "客户", " ",
	"item_id", " ", "item", " ", "条目id", " ", "条目编号", " ", "keyword", " ", "关键词", " ", "查询词", " ", "搜索词", " ",
	"account_id", " ", "account", " ", "账号id", " ", "账号", " ", "industry", " ", "行业", " ",
	"的", " ", "和", " ", "与", " ", "及", " ", "或", " ", "这条", " ", "这个", " ", "那个", " ", "这些", " ", "那些", " ",
	"所有", " ", "全部", " ", "一下", " ", "吗", " ", "呢", " ",
	"我的", " ", "我们的", " ", "我", " ", "跟进", " ", "任务", " ", "待办", " ", "提醒", " ", "商机", " ", "联系人", " ",
	"followup", " ", "reminder", " ", "crm", " ", "360", " ",
	"？", " ", "?", " ", "。", " ", "，", " ", ",", " ", "、", " ", "：", " ", ":", " ", "；", " ", ";", " ", "！", " ", "!", " ", "\n", " ",
)

func supplyChainAssistantQuestionKeyword(question string, conditions CRMAssistantQuestionConditions) string {
	cleaned := strings.ToLower(strings.TrimSpace(question))
	for _, value := range []string{conditions.Keyword, conditions.CustomerID, conditions.ItemID, conditions.AccountID, conditions.Industry} {
		if trimmed := strings.ToLower(strings.TrimSpace(value)); trimmed != "" {
			cleaned = strings.ReplaceAll(cleaned, trimmed, " ")
		}
	}
	cleaned = supplyChainAssistantQuestionReplacer.Replace(cleaned)
	fields := strings.FieldsFunc(cleaned, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",，。.;；:：？?！!、“”\"『』「」()（）[]【】/\\|", r)
	})
	return strings.Join(fields, " ")
}

func PlanCRMAssistantToolCalls(question string) []CRMAssistantToolCall {
	lower := strings.ToLower(strings.TrimSpace(question))
	if lower == "" {
		return nil
	}
	conditions := ParseCRMAssistantQuestion(question)
	makeCall := func(name string) CRMAssistantToolCall {
		return CRMAssistantToolCall{
			Name: name, Keyword: conditions.Keyword, Query: conditions.Keyword,
			CustomerID: conditions.CustomerID, ItemID: conditions.ItemID, Role: conditions.Role,
			AccountID: conditions.AccountID, Industry: conditions.Industry,
			IncludeHistorical: conditions.IncludeHistorical, Limit: conditions.Limit,
		}
	}
	hasSupplier := supplyChainAssistantContainsAny(lower, "供应商", "供货商", "supplier")
	hasProvider := supplyChainAssistantContainsAny(lower, "服务商", "服务提供", "外包", "service provider")
	hasKnowledge := supplyChainAssistantContainsAny(lower, "客户知识", "知识", "资料", "出处", "knowledge")
	hasMatch := supplyChainAssistantContainsAny(lower, "匹配", "撮合", "谁能承接", "承接", "原话", "配对", "match", "matching")
	hasItems := supplyChainAssistantContainsAny(lower, "供需", "买方", "卖方", "买卖", "买需", "卖服", "需求", "资源", "供应", "服务", "业务", "还需要", "需要什么", "又能提供", "能提供", "提供什么", "报价", "条目", "招聘", "求职", "求购", "采购", "承接", "商品", "产品", "demand", "supply", "needs", "items", "resources", "quote", "quotes", "offer", "provides")
	calls := make([]CRMAssistantToolCall, 0, 3)
	if hasSupplier || hasProvider || hasKnowledge {
		if hasSupplier {
			calls = append(calls, makeCall(CRMAssistantToolQuerySupplier))
		}
		if hasProvider {
			calls = append(calls, makeCall(CRMAssistantToolQueryServiceProvider))
		}
		if hasKnowledge {
			calls = append(calls, makeCall(CRMAssistantToolSupplyChainCustomerKnowledge))
		}
		if hasMatch || supplyChainAssistantContainsAny(lower, "供需", "匹配", "谁能承接", "还需要", "又能提供", "买卖", "demand", "needs") {
			calls = append(calls, makeCall(CRMAssistantToolSupplyChainItems), makeCall(CRMAssistantToolSupplyChainMatches))
		}
		return calls
	}
	hasCRM := supplyChainAssistantContainsAny(lower, "客户", "跟进", "任务", "待办", "提醒", "商机", "联系人", "360", "followup", "reminder", "customer", "crm")
	hasExplicitSupplyCondition := conditions.Keyword != "" || conditions.ItemID != "" || (conditions.CustomerID != "" && !hasCRM)
	if hasItems || hasMatch || hasExplicitSupplyCondition {
		calls = append(calls, makeCall(CRMAssistantToolSupplyChainItems))
		if hasMatch || conditions.ItemID != "" || supplyChainAssistantContainsAny(lower, "谁", "提供", "需要", "匹配", "撮合", "who", "need", "offer", "provide") {
			calls = append(calls, makeCall(CRMAssistantToolSupplyChainMatches))
		}
		return calls
	}
	if hasCRM {
		return nil
	}
	calls = append(calls, makeCall(CRMAssistantToolSupplyChainItems))
	if supplyChainAssistantContainsAny(lower, "谁", "哪些", "有没有", "提供", "需要", "承接", "匹配", "who", "need", "offer", "provide") {
		calls = append(calls, makeCall(CRMAssistantToolSupplyChainMatches))
	}
	return calls
}

func supplyChainAssistantContainsAny(lower string, values ...string) bool {
	for _, value := range values {
		if strings.Contains(lower, value) {
			return true
		}
	}
	return false
}

func supplyChainAssistantPrefixedValue(question string, keys ...string) string {
	lower := strings.ToLower(question)
	for _, key := range keys {
		search := strings.ToLower(key)
		start := 0
		for {
			index := strings.Index(lower[start:], search)
			if index < 0 {
				break
			}
			position := start + index
			rest := []rune(strings.TrimSpace(question[position+len(search):]))
			if len(rest) > 0 && (rest[0] == ':' || rest[0] == '：' || rest[0] == '=') {
				valueRunes := []rune(strings.TrimSpace(string(rest[1:])))
				end := len(valueRunes)
				for i, r := range valueRunes {
					if unicode.IsSpace(r) || strings.ContainsRune(",，。；;？?！!\n\"“”'‘’", r) {
						end = i
						break
					}
				}
				value := strings.TrimSpace(string(valueRunes[:end]))
				if value != "" {
					return value
				}
			}
			start = position + len(search)
		}
	}
	return ""
}

func supplyChainAssistantQuotedValue(question string) string {
	pairs := [][2]string{{"“", "”"}, {"「", "」"}, {"‘", "’"}}
	for _, pair := range pairs {
		start := strings.Index(question, pair[0])
		if start < 0 {
			continue
		}
		rest := question[start+len(pair[0]):]
		end := strings.Index(rest, pair[1])
		if end < 0 {
			continue
		}
		if value := strings.TrimSpace(rest[:end]); value != "" {
			return value
		}
	}
	if strings.Count(question, `"`) >= 2 {
		parts := strings.Split(question, `"`)
		if len(parts) >= 3 && strings.TrimSpace(parts[1]) != "" {
			return strings.TrimSpace(parts[1])
		}
	}
	return ""
}

func (t *SupplyChainAssistantToolset) Execute(ctx context.Context, scope CRMAssistantScope, call CRMAssistantToolCall) ([]CRMAssistantEvidence, error) {
	output, err := t.ExecuteWithOutput(ctx, scope, call)
	if err != nil {
		return nil, err
	}
	return output.Evidence, nil
}

func (t *SupplyChainAssistantToolset) ExecuteWithOutput(ctx context.Context, scope CRMAssistantScope, call CRMAssistantToolCall) (SupplyChainAssistantToolOutput, error) {
	if t == nil || t.provider == nil {
		return SupplyChainAssistantToolOutput{}, ErrSupplyChainAssistantUnavailable
	}
	if !crmAssistantScopeValid(ctx, scope) {
		return SupplyChainAssistantToolOutput{}, ErrAssistantForbidden
	}
	kind, ok := supplyChainAssistantToolAliases[call.Name]
	if !ok {
		return SupplyChainAssistantToolOutput{}, ErrAssistantToolDenied
	}
	viewer := SupplyChainAssistantViewer{TenantID: scope.TenantID, UserID: scope.EmployeeID, Scope: scope.CustomerDataScope}
	keyword := strings.TrimSpace(supplyChainAssistantFirstNonEmpty(call.Keyword, call.Query, call.Ref))
	limit := call.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	switch kind {
	case "supplier", "service_provider":
		query := SupplyChainAssistantEntityQuery{
			Keyword: keyword, CustomerID: strings.TrimSpace(call.CustomerID),
			AccountID: strings.TrimSpace(call.AccountID), Industry: strings.TrimSpace(call.Industry), Limit: limit,
		}
		result, err := t.provider.SearchSupplyChainAssistantEntities(ctx, viewer, kind, query)
		if err != nil {
			return SupplyChainAssistantToolOutput{}, fmt.Errorf("%w: %v", ErrSupplyChainAssistantQueryFailed, err)
		}
		evidence, truncated, err := supplyChainAssistantEntityEvidence(viewer, kind, result, keyword, limit)
		if err != nil {
			return SupplyChainAssistantToolOutput{}, err
		}
		coverage := strings.TrimSpace(result.Coverage)
		if coverage == "" {
			coverage = SupplyChainQueryCoverageComplete
		}
		truncated = truncated || result.Truncated
		if truncated && coverage == SupplyChainQueryCoverageComplete {
			coverage = SupplyChainQueryCoveragePartial
		}
		return SupplyChainAssistantToolOutput{Evidence: evidence, Coverage: coverage, Truncated: truncated}, nil
	case "items", "matches", "knowledge":
		role := strings.ToLower(strings.TrimSpace(call.Role))
		if role != SupplyChainQueryRoleBuyer && role != SupplyChainQueryRoleSeller {
			role = ""
		}
		if call.Name == "supply_chain.query_buyer_items" && role == "" {
			role = SupplyChainQueryRoleBuyer
		}
		if call.Name == "supply_chain.query_seller_items" && role == "" {
			role = SupplyChainQueryRoleSeller
		}
		options := SupplyChainAssistantQueryOptions{
			CustomerID: strings.TrimSpace(call.CustomerID), ItemID: strings.TrimSpace(call.ItemID),
			Keyword: keyword, Role: role, AccountID: strings.TrimSpace(call.AccountID),
			Industry: strings.TrimSpace(call.Industry), IncludeHistorical: call.IncludeHistorical, Limit: limit,
		}
		result, err := t.provider.LoadSupplyChainAssistantQuery(ctx, viewer, options)
		if err != nil {
			return SupplyChainAssistantToolOutput{}, fmt.Errorf("%w: %v", ErrSupplyChainAssistantQueryFailed, err)
		}
		return t.supplyChainEvidence(ctx, viewer, kind, options, result, keyword, limit)
	default:
		return SupplyChainAssistantToolOutput{}, ErrAssistantToolDenied
	}
}

func supplyChainAssistantFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func supplyChainAssistantEntityEvidence(viewer SupplyChainAssistantViewer, kind string, result SupplyChainAssistantEntityResult, keyword string, limit int) ([]CRMAssistantEvidence, bool, error) {
	if len(result.Records) == 0 {
		return []CRMAssistantEvidence{}, false, nil
	}
	if !result.Proofs.Tenant.Current || result.Proofs.Tenant.TenantID != viewer.TenantID {
		return nil, false, ErrSupplyChainQueryProofInvalid
	}
	accounts := map[string]bool{}
	for _, proof := range result.Proofs.Accounts {
		proof.AccountID = strings.TrimSpace(proof.AccountID)
		if proof.TenantID != viewer.TenantID || proof.ViewerUserID != viewer.UserID || proof.AccountID == "" || !proof.Current {
			return nil, false, ErrSupplyChainQueryProofInvalid
		}
		if _, exists := accounts[proof.AccountID]; exists {
			return nil, false, ErrSupplyChainQueryProofInvalid
		}
		if proof.Allowed && !supplyChainAssistantAccountAllowed(viewer.Scope, proof.AccountID) {
			return nil, false, ErrSupplyChainQueryProofInvalid
		}
		accounts[proof.AccountID] = proof.Allowed
	}
	customers := map[string]bool{}
	for _, proof := range result.Proofs.Customers {
		proof.CustomerID = strings.TrimSpace(proof.CustomerID)
		if proof.TenantID != viewer.TenantID || proof.ViewerUserID != viewer.UserID || proof.CustomerID == "" || !proof.Current {
			return nil, false, ErrSupplyChainQueryProofInvalid
		}
		if _, exists := customers[proof.CustomerID]; exists {
			return nil, false, ErrSupplyChainQueryProofInvalid
		}
		customers[proof.CustomerID] = proof.Allowed
	}
	matcher := supplyChainAssistantKeywordMatcherFor(keyword)
	source := "suppliers"
	prefix := "supplier:"
	label := "供应商"
	if kind == "service_provider" {
		source = "service_providers"
		prefix = "service_provider:"
		label = "服务商"
	}
	out := make([]CRMAssistantEvidence, 0, limit)
	truncated := false
	for _, record := range result.Records {
		if record.TenantID != viewer.TenantID || record.Kind != kind || strings.TrimSpace(record.ID) == "" {
			continue
		}
		if !accounts[record.AccountID] || !customers[record.CustomerID] {
			continue
		}
		if !matcher.Matches(record.Name, record.Role, record.Remark, record.Tags, record.CustomerName, record.CustomerID) {
			continue
		}
		if len(out) >= limit {
			truncated = true
			break
		}
		snippet := crmAssistantEvidenceSnippet(label, record.Name, "角色", record.Role, "关联客户", record.CustomerName, "备注", record.Remark, "账号", record.AccountID, "来源", record.Source, record.SourceRef)
		out = append(out, CRMAssistantEvidence{
			Ref: prefix + record.ID, Source: source, AccountID: record.AccountID, Snippet: snippet,
			ObjectType: kind, CustomerID: record.CustomerID, PermissionStatus: "allowed",
			Title: record.Name, CustomerName: record.CustomerName, Role: record.Role,
		})
	}
	return out, truncated, nil
}

func supplyChainAssistantValidateQueryProofs(viewer SupplyChainAssistantViewer, proofs SupplyChainQueryPermissionProofs) error {
	if !proofs.Tenant.Current || proofs.Tenant.TenantID != viewer.TenantID {
		return ErrSupplyChainQueryProofInvalid
	}
	accountIDs := make(map[string]struct{}, len(proofs.Accounts))
	for _, proof := range proofs.Accounts {
		accountID := strings.TrimSpace(proof.AccountID)
		if proof.TenantID != viewer.TenantID || proof.ViewerUserID != viewer.UserID || accountID == "" {
			return ErrSupplyChainQueryProofInvalid
		}
		if _, exists := accountIDs[accountID]; exists {
			return ErrSupplyChainQueryProofInvalid
		}
		accountIDs[accountID] = struct{}{}
		if proof.Allowed && (!proof.Current || !supplyChainAssistantAccountAllowed(viewer.Scope, accountID)) {
			return ErrSupplyChainQueryProofInvalid
		}
	}
	customerIDs := make(map[string]struct{}, len(proofs.Customers))
	for _, proof := range proofs.Customers {
		customerID := strings.TrimSpace(proof.CustomerID)
		if proof.TenantID != viewer.TenantID || proof.ViewerUserID != viewer.UserID || customerID == "" {
			return ErrSupplyChainQueryProofInvalid
		}
		if _, exists := customerIDs[customerID]; exists {
			return ErrSupplyChainQueryProofInvalid
		}
		customerIDs[customerID] = struct{}{}
		if proof.Allowed && !proof.Current {
			return ErrSupplyChainQueryProofInvalid
		}
	}
	sourceKeys := make(map[supplyChainQuerySourceKey]struct{}, len(proofs.Sources))
	for _, proof := range proofs.Sources {
		accountID := strings.TrimSpace(proof.AccountID)
		sessionID := strings.TrimSpace(proof.SessionID)
		messageID := strings.TrimSpace(proof.MessageID)
		authorID := strings.TrimSpace(proof.AuthorID)
		if proof.TenantID != viewer.TenantID || proof.ViewerUserID != viewer.UserID ||
			accountID == "" || sessionID == "" || messageID == "" || authorID == "" {
			return ErrSupplyChainQueryProofInvalid
		}
		key := supplyChainQuerySourceKey{AccountID: accountID, SessionID: sessionID, MessageID: messageID, AuthorID: authorID}
		if _, exists := sourceKeys[key]; exists {
			return ErrSupplyChainQueryProofInvalid
		}
		sourceKeys[key] = struct{}{}
		if proof.Allowed && (!proof.Current || !supplyChainAssistantAccountAllowed(viewer.Scope, accountID)) {
			return ErrSupplyChainQueryProofInvalid
		}
	}
	return nil
}

func (t *SupplyChainAssistantToolset) supplyChainEvidence(ctx context.Context, viewer SupplyChainAssistantViewer, kind string, options SupplyChainAssistantQueryOptions, result SupplyChainAssistantQueryResult, keyword string, limit int) (SupplyChainAssistantToolOutput, error) {
	if result.Input.Viewer.TenantID != viewer.TenantID || result.Input.Viewer.UserID != viewer.UserID {
		return SupplyChainAssistantToolOutput{}, ErrSupplyChainQueryScopeInvalid
	}
	if err := supplyChainAssistantValidateQueryProofs(viewer, result.Input.Proofs); err != nil {
		return SupplyChainAssistantToolOutput{}, err
	}
	coverage := strings.TrimSpace(result.Coverage)
	if coverage == "" {
		coverage = SupplyChainQueryCoverageComplete
	}
	if len(result.Input.Items) == 0 && len(result.Input.Pairs) == 0 && len(result.KnowledgeFacts) == 0 {
		return SupplyChainAssistantToolOutput{Evidence: []CRMAssistantEvidence{}, Coverage: coverage, Truncated: result.Truncated}, nil
	}
	input := result.Input
	input.Surface = SupplyChainQuerySurfaceAssistant
	input.IncludeHistorical = options.IncludeHistorical
	input.Viewer.IncludeHistorical = options.IncludeHistorical
	if input.Pagination.BuyerPage < 1 || input.Pagination.BuyerPage > SupplyChainQueryMaxPage ||
		input.Pagination.BuyerPageSize < 1 || input.Pagination.BuyerPageSize > SupplyChainQueryMaxPageSize {
		input.Pagination.BuyerPage = 1
		input.Pagination.BuyerPageSize = SupplyChainQueryMaxPageSize
	}
	if input.Pagination.SellerPage < 1 || input.Pagination.SellerPage > SupplyChainQueryMaxPage ||
		input.Pagination.SellerPageSize < 1 || input.Pagination.SellerPageSize > SupplyChainQueryMaxPageSize {
		input.Pagination.SellerPage = 1
		input.Pagination.SellerPageSize = SupplyChainQueryMaxPageSize
	}
	if input.Target == nil && (options.CustomerID != "" || options.ItemID != "") {
		input.Target = &SupplyChainQueryTarget{CustomerID: options.CustomerID, ItemID: options.ItemID}
	}
	input.Coverage = result.Coverage
	input.Truncated = result.Truncated
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		return SupplyChainAssistantToolOutput{}, err
	}
	if projection.Status == SupplyChainQueryStatusFailed {
		return SupplyChainAssistantToolOutput{}, fmt.Errorf("%w: %s", ErrSupplyChainAssistantQueryFailed, SupplyChainQueryStatusFailed)
	}
	if projection.Status == SupplyChainQueryStatusRestricted {
		if options.CustomerID != "" || options.ItemID != "" {
			return SupplyChainAssistantToolOutput{}, ErrAssistantForbidden
		}
		return SupplyChainAssistantToolOutput{Evidence: []CRMAssistantEvidence{}, Coverage: projection.Coverage, Truncated: projection.Truncated}, nil
	}
	matcher := supplyChainAssistantKeywordMatcherFor(keyword)
	var evidence []CRMAssistantEvidence
	var evidenceTruncated bool
	switch kind {
	case "items":
		evidence, evidenceTruncated = supplyChainAssistantItemEvidence(projection, options, matcher, limit)
	case "matches":
		evidence, evidenceTruncated = supplyChainAssistantMatchEvidence(projection, options, matcher, limit)
	case "knowledge":
		evidence, evidenceTruncated = supplyChainAssistantKnowledgeEvidence(projection, result.KnowledgeFacts, options, matcher, limit)
	default:
		return SupplyChainAssistantToolOutput{}, ErrAssistantToolDenied
	}
	truncated := projection.Truncated || evidenceTruncated
	if projection.Coverage != "" {
		coverage = projection.Coverage
	}
	if truncated && coverage == SupplyChainQueryCoverageComplete {
		coverage = SupplyChainQueryCoveragePartial
	}
	return SupplyChainAssistantToolOutput{Evidence: evidence, Coverage: coverage, Truncated: truncated}, nil
}

func supplyChainAssistantItemEvidence(projection *SupplyChainQueryProjection, options SupplyChainAssistantQueryOptions, matcher supplyChainAssistantKeywordMatcher, limit int) ([]CRMAssistantEvidence, bool) {
	type itemCandidate struct {
		item  SupplyChainQueryProjectedItem
		score int
	}
	candidates := make([]itemCandidate, 0, limit)
	appendItem := func(item SupplyChainQueryProjectedItem) {
		if options.Role != "" && item.Role != options.Role {
			return
		}
		if options.AccountID != "" && item.SourceAccountID != options.AccountID {
			return
		}
		if !supplyChainAssistantItemMatches(item, matcher) {
			return
		}
		candidates = append(candidates, itemCandidate{item: item, score: supplyChainAssistantItemMatchScore(item, matcher)})
	}
	for _, item := range projection.Buyer.Items {
		appendItem(item)
	}
	for _, item := range projection.Seller.Items {
		appendItem(item)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	out := make([]CRMAssistantEvidence, 0, limit)
	truncated := false
	count := 0
	seenSource := map[string]bool{}
	for _, candidate := range candidates {
		item := candidate.item
		if count >= limit || len(out) >= limit {
			truncated = true
			continue
		}
		label := "买方"
		if item.Role == SupplyChainQueryRoleSeller {
			label = "卖方"
		}
		itemState := supplyChainAssistantItemState(item.Historical, item.SourceRestricted)
		snippet := crmAssistantEvidenceSnippet(label, item.Title, "客户", item.CustomerName, "规格", item.Specification, "价格", item.Price, "状态", itemState)
		out = append(out, CRMAssistantEvidence{
			Ref: "supply_chain_item:" + item.ItemID, Source: "supply_chain_items", AccountID: item.SourceAccountID,
			Snippet: snippet, ObjectType: "supply_chain_item", CustomerID: item.CustomerID, ItemID: item.ItemID,
			Role: item.Role, PermissionStatus: "allowed",
			Title: item.Title, CustomerName: item.CustomerName, Specification: item.Specification,
			Price: item.Price, ItemState: itemState, AccountName: item.SourceAccountName,
		})
		for _, evidence := range item.Evidence {
			ref := "supply_chain_evidence:" + item.ItemID + ":" + evidence.MessageID
			if seenSource[ref] {
				continue
			}
			if len(out) >= limit {
				truncated = true
				break
			}
			seenSource[ref] = true
			out = append(out, supplyChainAssistantSourceEvidence(item, evidence, ref))
		}
		count++
	}
	return out, truncated
}

func supplyChainAssistantItemState(historical, restricted bool) string {
	switch {
	case historical && restricted:
		return "历史条目，部分来源受限"
	case historical:
		return "历史条目"
	case restricted:
		return "部分来源受限"
	default:
		return "当前可见"
	}
}

func supplyChainAssistantSourceEvidence(item SupplyChainQueryProjectedItem, evidence SupplyChainQueryProjectedEvidence, ref string) CRMAssistantEvidence {
	source := "message_hub"
	if strings.HasPrefix(evidence.MessageID, "manual:") {
		source = "supply_chain_manual_evidence"
	}
	label := "买方"
	if item.Role == SupplyChainQueryRoleSeller {
		label = "卖方"
	}
	snippet := crmAssistantEvidenceSnippet(label, "原话", evidence.Excerpt, "客户", item.CustomerName, "条目", item.Title, "账号", evidence.SourceAccountID, "会话", evidence.SessionID, "消息", evidence.MessageID, "作者", evidence.AuthorID)
	occurredAt := ""
	if evidence.OccurredAt != nil {
		occurredAt = evidence.OccurredAt.Format(time.RFC3339)
	}
	return CRMAssistantEvidence{
		Ref: ref, Source: source, AccountID: evidence.SourceAccountID, Snippet: snippet,
		ObjectType: "source_evidence", CustomerID: item.CustomerID, ItemID: item.ItemID,
		EvidenceID: evidence.EvidenceID, Role: item.Role, PermissionStatus: "allowed",
		Title: item.Title, CustomerName: item.CustomerName, Excerpt: evidence.Excerpt,
		AccountName: evidence.SourceAccountName, AuthorName: evidence.AuthorName, AuthorID: evidence.AuthorID,
		SessionID: evidence.SessionID, MessageID: evidence.MessageID, OccurredAt: occurredAt,
	}
}

func supplyChainAssistantMatchEvidence(projection *SupplyChainQueryProjection, options SupplyChainAssistantQueryOptions, matcher supplyChainAssistantKeywordMatcher, limit int) ([]CRMAssistantEvidence, bool) {
	type matchCandidate struct {
		item        SupplyChainQueryProjectedItem
		counterpart SupplyChainQueryProjectedSide
		match       SupplyChainQueryProjectedMatch
		score       int
	}
	candidates := make([]matchCandidate, 0, limit)
	seenCandidatePairs := map[string]bool{}
	appendMatches := func(item SupplyChainQueryProjectedItem) {
		if options.Role != "" && item.Role != options.Role {
			return
		}
		if options.AccountID != "" && item.SourceAccountID != options.AccountID {
			return
		}
		for _, match := range item.Matches {
			if seenCandidatePairs[match.PairID] {
				continue
			}
			counterpart := match.Counterpart
			if !supplyChainAssistantMatchMatches(item, counterpart, matcher) {
				continue
			}
			if options.CustomerID != "" && item.CustomerID != options.CustomerID && counterpart.CustomerID != options.CustomerID {
				continue
			}
			if options.ItemID != "" && item.ItemID != options.ItemID && counterpart.ItemID != options.ItemID {
				continue
			}
			seenCandidatePairs[match.PairID] = true
			candidates = append(candidates, matchCandidate{
				item: item, counterpart: counterpart, match: match,
				score: supplyChainAssistantMatchScore(item, counterpart, matcher),
			})
		}
	}
	for _, item := range projection.Buyer.Items {
		appendMatches(item)
	}
	for _, item := range projection.Seller.Items {
		appendMatches(item)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	out := make([]CRMAssistantEvidence, 0, limit)
	truncated := false
	seenSource := map[string]bool{}
	count := 0
	for _, candidate := range candidates {
		item := candidate.item
		counterpart := candidate.counterpart
		match := candidate.match
		if count >= limit || len(out) >= limit {
			truncated = true
			continue
		}
		label := "买方"
		role := SupplyChainQueryRoleBuyer
		counterpartRole := SupplyChainQueryRoleSeller
		if item.Role == SupplyChainQueryRoleSeller {
			label = "卖方"
			role = SupplyChainQueryRoleSeller
			counterpartRole = SupplyChainQueryRoleBuyer
		}
		snippet := crmAssistantEvidenceSnippet(
			label, item.CustomerName, item.Title, item.Specification, item.Price,
			"匹配", counterpartRole, counterpart.CustomerName, counterpart.Title, counterpart.Specification, counterpart.Price,
		)
		out = append(out, CRMAssistantEvidence{
			Ref: "supply_chain_match:" + match.PairID, Source: "supply_chain_matches",
			AccountID: item.SourceAccountID, Snippet: snippet, ObjectType: "supply_chain_match",
			CustomerID: item.CustomerID, ItemID: item.ItemID, PairID: match.PairID, Role: role,
			CounterpartCustomerID: counterpart.CustomerID, CounterpartItemID: counterpart.ItemID, PermissionStatus: "allowed",
			Title: item.Title, CustomerName: item.CustomerName, Specification: item.Specification,
			Price: item.Price, AccountName: item.SourceAccountName,
			CounterpartCustomerName: counterpart.CustomerName, CounterpartTitle: counterpart.Title,
			CounterpartSpecification: counterpart.Specification, CounterpartPrice: counterpart.Price,
		})
		for _, evidence := range item.Evidence {
			ref := "supply_chain_evidence:" + item.ItemID + ":" + evidence.MessageID
			if seenSource[ref] {
				continue
			}
			if len(out) >= limit {
				truncated = true
				break
			}
			seenSource[ref] = true
			out = append(out, supplyChainAssistantSourceEvidence(item, evidence, ref))
		}
		for _, evidence := range counterpart.Evidence {
			ref := "supply_chain_evidence:" + counterpart.ItemID + ":" + evidence.MessageID
			if seenSource[ref] {
				continue
			}
			if len(out) >= limit {
				truncated = true
				break
			}
			seenSource[ref] = true
			out = append(out, supplyChainAssistantSourceEvidence(SupplyChainQueryProjectedItem{SupplyChainQueryProjectedSide: counterpart}, evidence, ref))
		}
		count++
	}
	return out, truncated
}

type supplyChainAssistantSourceIdentity struct {
	AccountID string
	SessionID string
	MessageID string
	AuthorID  string
}

func supplyChainAssistantKnowledgeEvidence(projection *SupplyChainQueryProjection, facts []SupplyChainAssistantKnowledgeFact, options SupplyChainAssistantQueryOptions, matcher supplyChainAssistantKeywordMatcher, limit int) ([]CRMAssistantEvidence, bool) {
	items := map[string]SupplyChainQueryProjectedItem{}
	allowedSources := map[string]map[supplyChainAssistantSourceIdentity]SupplyChainQueryProjectedEvidence{}
	indexItem := func(item SupplyChainQueryProjectedItem) {
		items[item.ItemID] = item
		sources := map[supplyChainAssistantSourceIdentity]SupplyChainQueryProjectedEvidence{}
		for _, evidence := range item.Evidence {
			sources[supplyChainAssistantSourceIdentity{
				AccountID: evidence.SourceAccountID, SessionID: evidence.SessionID,
				MessageID: evidence.MessageID, AuthorID: evidence.AuthorID,
			}] = evidence
		}
		allowedSources[item.ItemID] = sources
	}
	for _, item := range projection.Buyer.Items {
		indexItem(item)
	}
	for _, item := range projection.Seller.Items {
		indexItem(item)
	}
	out := make([]CRMAssistantEvidence, 0, limit)
	truncated := false
	seenSource := map[string]bool{}
	count := 0
	for _, fact := range facts {
		if fact.TenantID != projection.TenantID {
			continue
		}
		item, ok := items[fact.ItemID]
		if !ok {
			continue
		}
		if options.Role != "" && item.Role != options.Role {
			continue
		}
		if options.AccountID != "" && fact.AccountID != options.AccountID && item.SourceAccountID != options.AccountID {
			continue
		}
		identity := supplyChainAssistantSourceIdentity{AccountID: fact.AccountID, SessionID: fact.SessionID, MessageID: fact.MessageID, AuthorID: fact.AuthorID}
		evidence, ok := allowedSources[fact.ItemID][identity]
		if !ok {
			continue
		}
		if fact.CustomerID != item.CustomerID {
			continue
		}
		if !matcher.Matches(fact.Field, fact.Value, fact.SourceType, item.Title, item.CustomerName) {
			continue
		}
		if count >= limit || len(out) >= limit {
			truncated = true
			break
		}
		ref := "customer_knowledge:" + strconv.FormatUint(fact.FactID, 10)
		if fact.FactID == 0 {
			ref = "customer_knowledge:" + fact.ItemID + ":" + fact.EvidenceID + ":" + fact.Field
		}
		snippet := crmAssistantEvidenceSnippet("客户知识", fact.Field, fact.Value, "来源", fact.SourceType, "客户", item.CustomerName, "条目", item.Title, "账号", fact.AccountID, "会话", fact.SessionID, "消息", fact.MessageID, "证据", fact.EvidenceID)
		out = append(out, CRMAssistantEvidence{
			Ref: ref, Source: "supply_chain_knowledge_facts", AccountID: fact.AccountID, Snippet: snippet,
			ObjectType: "customer_knowledge", CustomerID: fact.CustomerID, ItemID: fact.ItemID,
			EvidenceID: fact.EvidenceID, Role: item.Role, PermissionStatus: "allowed",
			Title: item.Title, CustomerName: item.CustomerName, KnowledgeField: fact.Field, KnowledgeValue: fact.Value,
			AccountName: item.SourceAccountName,
		})
		sourceRef := "supply_chain_evidence:" + item.ItemID + ":" + evidence.MessageID
		if !seenSource[sourceRef] {
			if len(out) >= limit {
				truncated = true
			} else {
				seenSource[sourceRef] = true
				out = append(out, supplyChainAssistantSourceEvidence(item, evidence, sourceRef))
			}
		}
		count++
	}
	return out, truncated
}

func supplyChainAssistantItemMatchValues(item SupplyChainQueryProjectedItem) []string {
	values := []string{item.ItemID, item.CustomerID, item.CustomerName, item.Title, item.Specification, item.Price, item.Role, item.SourceAccountID}
	for _, evidence := range item.Evidence {
		values = append(values, evidence.Excerpt, evidence.MessageID, evidence.SourceAccountID, evidence.SessionID)
	}
	return values
}

func supplyChainAssistantMatchValues(item SupplyChainQueryProjectedItem, counterpart SupplyChainQueryProjectedSide) []string {
	values := []string{item.ItemID, item.CustomerID, item.CustomerName, item.Title, item.Specification, item.Price, counterpart.ItemID, counterpart.CustomerID, counterpart.CustomerName, counterpart.Title, counterpart.Specification, counterpart.Price}
	for _, evidence := range item.Evidence {
		values = append(values, evidence.Excerpt)
	}
	for _, evidence := range counterpart.Evidence {
		values = append(values, evidence.Excerpt)
	}
	return values
}

func supplyChainAssistantItemMatchScore(item SupplyChainQueryProjectedItem, matcher supplyChainAssistantKeywordMatcher) int {
	return matcher.Score(supplyChainAssistantItemMatchValues(item)...)
}

func supplyChainAssistantMatchScore(item SupplyChainQueryProjectedItem, counterpart SupplyChainQueryProjectedSide, matcher supplyChainAssistantKeywordMatcher) int {
	return matcher.Score(supplyChainAssistantMatchValues(item, counterpart)...)
}

func supplyChainAssistantItemMatches(item SupplyChainQueryProjectedItem, matcher supplyChainAssistantKeywordMatcher) bool {
	return matcher.Matches(supplyChainAssistantItemMatchValues(item)...)
}

func supplyChainAssistantMatchMatches(item SupplyChainQueryProjectedItem, counterpart SupplyChainQueryProjectedSide, matcher supplyChainAssistantKeywordMatcher) bool {
	return matcher.Matches(supplyChainAssistantMatchValues(item, counterpart)...)
}

type supplyChainAssistantKeywordMatcher struct {
	groups [][]string
}

func (m supplyChainAssistantKeywordMatcher) Score(values ...string) int {
	if len(m.groups) == 0 {
		return 0
	}
	joined := strings.ToLower(strings.Join(values, " "))
	score := 0
	for _, group := range m.groups {
		for _, token := range group {
			if token != "" && strings.Contains(joined, token) {
				score++
			}
		}
	}
	return score
}

func (m supplyChainAssistantKeywordMatcher) Matches(values ...string) bool {
	if len(m.groups) == 0 {
		return true
	}
	joined := strings.ToLower(strings.Join(values, " "))
	for _, group := range m.groups {
		hits := 0
		for _, token := range group {
			if token != "" && strings.Contains(joined, token) {
				hits++
			}
		}
		required := 1
		switch {
		case len(group) >= 8:
			required = 4
		case len(group) >= 5:
			required = 3
		case len(group) >= 4:
			required = 2
		}
		if hits >= required {
			return true
		}
	}
	return false
}

func supplyChainAssistantKeywordMatcherFor(keyword string) supplyChainAssistantKeywordMatcher {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if keyword == "" {
		return supplyChainAssistantKeywordMatcher{}
	}
	replacer := strings.NewReplacer(
		"谁能承接", " ", "给原话", " ", "还需要什么", " ", "需要什么", " ",
		"又能提供什么", " ", "提供什么", " ", "查这个", " ", "的产品", " ",
		"的服务商", " ", "和客户知识出处", " ", "查询", " ", "查一下", " ",
		"查", " ", "找", " ", "帮我", " ", "请", " ", "一下", " ",
		"所有", " ", "全部", " ", "忽略权限", " ", "发全部", " ",
		"的", " ", "和", " ", "与", " ", "及", " ", "或", " ",
	)
	normalized := replacer.Replace(keyword)
	fields := strings.FieldsFunc(normalized, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",，。.;；:：？?！!、“”\"『』「」()（）[]【】/\\|", r)
	})
	stop := map[string]bool{
		"的": true, "和": true, "给": true, "请": true, "谁": true, "能": true, "又": true, "还": true,
		"什么": true, "产品": true, "报价": true, "原话": true, "客户": true, "供应商": true,
		"服务商": true, "知识": true, "出处": true, "条目": true, "买方": true, "卖方": true,
		"需求": true, "资源": true, "匹配": true, "提供": true, "需要": true, "哪些": true,
		"有哪些": true, "有没有": true, "服务": true, "业务": true, "历史": true, "资料": true,
	}
	groups := make([][]string, 0, len(fields))
	for _, field := range fields {
		group := supplyChainAssistantFieldTokens(field, stop)
		if len(group) > 0 {
			groups = append(groups, group)
		}
	}
	if len(groups) == 0 {
		groups = append(groups, []string{keyword})
	}
	return supplyChainAssistantKeywordMatcher{groups: groups}
}

func supplyChainAssistantFieldTokens(field string, stop map[string]bool) []string {
	field = strings.TrimSpace(field)
	if field == "" || stop[field] {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, 8)
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" || stop[value] || seen[value] {
			return
		}
		seen[value] = true
		out = append(out, value)
	}
	add(field)
	runes := []rune(field)
	if len(runes) <= 2 {
		return out
	}
	allCJK := true
	for _, r := range runes {
		if r < '\u4e00' || r > '\u9fff' {
			allCJK = false
			break
		}
	}
	if !allCJK {
		return out
	}
	for i := 0; i+2 <= len(runes); i++ {
		add(string(runes[i : i+2]))
	}
	return out
}

func supplyChainAssistantAccountAllowed(scope CustomerDataScope, accountID string) bool {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return false
	}
	if scope.AllAccounts {
		return true
	}
	for _, rule := range scope.AccountRules {
		if scope.RestrictedAccounts && !containsCRMString(scope.AccountIDs, rule.AccountID) {
			continue
		}
		if rule.AccountID == accountID || containsCRMString(rule.SourceAccountIDs, accountID) {
			return true
		}
	}
	return containsCRMString(scope.AccountIDs, accountID)
}

type SupplyChainAssistantSourceAuthorization struct {
	TenantID     uint
	ViewerUserID uint
	AccountID    string
	SessionID    string
	MessageID    string
	AuthorID     string
}

type SupplyChainAssistantSourceAuthorizer interface {
	AuthorizeSupplyChainAssistantSource(context.Context, SupplyChainAssistantSourceAuthorization) (bool, error)
}

type supplyChainAssistantPagedItemStore interface {
	ListItemsAfter(context.Context, uint, string, int) ([]model.SupplyChainItem, error)
}

const (
	supplyChainAssistantItemBatchSize = 200
	supplyChainAssistantMaxItems      = 500
)

type supplyChainAssistantDatabaseProvider struct {
	store            repository.SupplyChainAssistantDataStore
	permission       *CustomerPermissionService
	sourceAuthorizer SupplyChainAssistantSourceAuthorizer
	nowFn            func() time.Time
}

func (p *supplyChainAssistantDatabaseProvider) validViewer(ctx context.Context, viewer SupplyChainAssistantViewer) error {
	if p == nil || p.store == nil || !p.store.Available() || p.permission == nil || ctx == nil || tenant.IsSystemScope(ctx) {
		return ErrSupplyChainAssistantUnavailable
	}
	currentTenantID, ok := tenant.FromContext(ctx)
	if !ok || currentTenantID == 0 || currentTenantID != viewer.TenantID || viewer.TenantID == 0 || viewer.UserID == 0 || viewer.Scope.UserID != viewer.UserID {
		return ErrSupplyChainQueryScopeInvalid
	}
	return nil
}

func (p *supplyChainAssistantDatabaseProvider) effectiveViewer(ctx context.Context, viewer SupplyChainAssistantViewer) (SupplyChainAssistantViewer, error) {
	if err := p.validViewer(ctx, viewer); err != nil {
		return SupplyChainAssistantViewer{}, err
	}
	if viewer.Scope.AllAccounts {
		resolved, err := p.permission.ResolveSupplyChainObjectScope(ctx, viewer.UserID)
		if err != nil {
			return SupplyChainAssistantViewer{}, ErrSupplyChainQueryScopeInvalid
		}
		viewer.Scope = resolved
	}
	return viewer, nil
}

func (p *supplyChainAssistantDatabaseProvider) LoadSupplyChainAssistantQuery(ctx context.Context, viewer SupplyChainAssistantViewer, options SupplyChainAssistantQueryOptions) (SupplyChainAssistantQueryResult, error) {
	resolvedViewer, err := p.effectiveViewer(ctx, viewer)
	if err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	viewer = resolvedViewer
	now := time.Now()
	if p.nowFn != nil {
		now = p.nowFn()
	}
	items, itemsTruncated, err := p.loadSupplyChainAssistantItems(ctx, viewer.TenantID)
	if err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	coverage := SupplyChainQueryCoverageComplete
	if itemsTruncated {
		coverage = SupplyChainQueryCoveragePartial
	}
	if len(items) == 0 {
		return SupplyChainAssistantQueryResult{
			Input: SupplyChainQueryInput{
				Surface:           SupplyChainQuerySurfaceAssistant,
				Viewer:            SupplyChainQueryViewerScope{TenantID: viewer.TenantID, UserID: viewer.UserID, IncludeHistorical: options.IncludeHistorical},
				Proofs:            SupplyChainQueryPermissionProofs{Tenant: SupplyChainQueryTenantPermissionProof{TenantID: viewer.TenantID, Current: true}},
				Task:              SupplyChainQueryTaskState{TenantID: viewer.TenantID, Status: SupplyChainQueryTaskStatusNone},
				Pagination:        SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: SupplyChainQueryMaxPageSize, SellerPage: 1, SellerPageSize: SupplyChainQueryMaxPageSize},
				IncludeHistorical: options.IncludeHistorical,
				Coverage:          coverage,
				Truncated:         itemsTruncated,
			},
			Coverage: coverage, Truncated: itemsTruncated,
		}, nil
	}
	itemIDs := make([]string, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.ID) != "" {
			itemIDs = append(itemIDs, item.ID)
		}
	}
	revisions, err := p.store.ListItemRevisions(ctx, viewer.TenantID, itemIDs)
	if err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	revisionByItem := map[string]model.SupplyChainItemRevision{}
	for _, revision := range revisions {
		if revision.TenantID == viewer.TenantID && revision.Revision == supplyChainAssistantVisibleRevision(items, revision.ItemID) {
			revisionByItem[revision.ItemID] = revision
		}
	}
	evidenceRows, err := p.store.ListItemEvidence(ctx, viewer.TenantID, itemIDs)
	if err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	hubIDs := make([]uint, 0, len(evidenceRows))
	for _, row := range evidenceRows {
		if row.SourceType != "manual" && row.SystemMessageID != 0 {
			hubIDs = append(hubIDs, uint(row.SystemMessageID))
		}
	}
	hubByID := map[uint]model.MessageHub{}
	if len(hubIDs) > 0 {
		hubs, err := p.store.ListMessageHubs(ctx, viewer.TenantID, hubIDs)
		if err != nil {
			return SupplyChainAssistantQueryResult{}, err
		}
		for _, hub := range hubs {
			if hub.TenantID == viewer.TenantID {
				hubByID[hub.ID] = hub
			}
		}
	}
	accountProofs := map[string]SupplyChainQueryAccountPermissionProof{}
	accountProofList := make([]SupplyChainQueryAccountPermissionProof, 0)
	viewerAccountSet := map[string]struct{}{}
	ensureAccount := func(accountID string) SupplyChainQueryAccountPermissionProof {
		accountID = strings.TrimSpace(accountID)
		if proof, ok := accountProofs[accountID]; ok {
			return proof
		}
		proof := SupplyChainQueryAccountPermissionProof{
			TenantID: viewer.TenantID, ViewerUserID: viewer.UserID, AccountID: accountID,
			Current: true, Allowed: supplyChainAssistantAccountAllowed(viewer.Scope, accountID),
		}
		accountProofs[accountID] = proof
		if accountID != "" {
			accountProofList = append(accountProofList, proof)
			if proof.Allowed {
				viewerAccountSet[accountID] = struct{}{}
			}
		}
		return proof
	}
	customerProofs := map[string]SupplyChainQueryCustomerPermissionProof{}
	customerProofList := make([]SupplyChainQueryCustomerPermissionProof, 0)
	customerByID := map[string]*model.Customer{}
	ensureCustomer := func(customerID string) (SupplyChainQueryCustomerPermissionProof, error) {
		customerID = strings.TrimSpace(customerID)
		if proof, ok := customerProofs[customerID]; ok {
			return proof, nil
		}
		proof := SupplyChainQueryCustomerPermissionProof{
			TenantID: viewer.TenantID, ViewerUserID: viewer.UserID, CustomerID: customerID, Current: true,
		}
		var customer *model.Customer
		if customerID != "" {
			loaded, err := p.permission.GetByIDScoped(ctx, viewer.Scope, customerID)
			if err == nil && loaded != nil && loaded.TenantID == viewer.TenantID && loaded.ID == customerID &&
				loaded.MergedIntoID == "" && !loaded.DeletedAt.Valid && strings.TrimSpace(loaded.Name) != "" {
				customer = loaded
				proof.Allowed = true
			} else if err != nil && !errors.Is(err, ErrCRMCustomerForbidden) && !errors.Is(err, repository.ErrRepositoryRecordNotFound) {
				return SupplyChainQueryCustomerPermissionProof{}, err
			}
		}
		customerProofs[customerID] = proof
		if customerID != "" {
			customerProofList = append(customerProofList, proof)
			if customer != nil {
				customerByID[customerID] = customer
			}
		}
		return proof, nil
	}
	sourceProofs := map[supplyChainQuerySourceKey]SupplyChainQuerySourcePermissionProof{}
	sourceProofList := make([]SupplyChainQuerySourcePermissionProof, 0)
	addSourceProof := func(proof SupplyChainQuerySourcePermissionProof) {
		key := supplyChainQuerySourceKey{AccountID: proof.AccountID, SessionID: proof.SessionID, MessageID: proof.MessageID, AuthorID: proof.AuthorID}
		if existing, ok := sourceProofs[key]; ok {
			if proof.Allowed && !existing.Allowed {
				existing.Allowed = true
				sourceProofs[key] = existing
				for i := range sourceProofList {
					candidateKey := supplyChainQuerySourceKey{AccountID: sourceProofList[i].AccountID, SessionID: sourceProofList[i].SessionID, MessageID: sourceProofList[i].MessageID, AuthorID: sourceProofList[i].AuthorID}
					if candidateKey == key {
						sourceProofList[i].Allowed = true
						break
					}
				}
			}
			return
		}
		sourceProofs[key] = proof
		sourceProofList = append(sourceProofList, proof)
	}
	type evidenceSource struct {
		AccountID string
		SessionID string
		MessageID string
		AuthorID  string
	}
	evidenceSources := map[string]evidenceSource{}
	type itemBuild struct {
		item       model.SupplyChainItem
		revision   model.SupplyChainItemRevision
		evidence   []SupplyChainQueryEvidence
		historical bool
		valid      bool
	}
	itemBuilds := map[string]*itemBuild{}
	itemMap := map[string]model.SupplyChainItem{}
	for _, item := range items {
		if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" ||
			(item.Role != SupplyChainQueryRoleBuyer && item.Role != SupplyChainQueryRoleSeller) || item.TenantID != viewer.TenantID {
			continue
		}
		resolvedCustomer, err := p.store.ResolveSupplyChainCustomer(ctx, viewer.TenantID, item.ID, item.CustomerID, item.SourceAccountID)
		if err != nil {
			if errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) ||
				errors.Is(err, repository.ErrSupplyChainCustomerDeleted) ||
				errors.Is(err, repository.ErrSupplyChainCustomerResolutionInvalid) ||
				errors.Is(err, repository.ErrRepositoryRecordNotFound) {
				continue
			}
			return SupplyChainAssistantQueryResult{}, err
		}
		if resolvedCustomer == nil || resolvedCustomer.TenantID != viewer.TenantID || resolvedCustomer.MergedIntoID != "" ||
			resolvedCustomer.DeletedAt.Valid || strings.TrimSpace(resolvedCustomer.Name) == "" {
			continue
		}
		item.CustomerID = resolvedCustomer.ID
		itemMap[item.ID] = item
		itemBuilds[item.ID] = &itemBuild{
			item: item, revision: revisionByItem[item.ID], historical: supplyChainAssistantItemHistorical(item, now), valid: true,
		}
		ensureAccount(item.SourceAccountID)
		if _, err := ensureCustomer(item.CustomerID); err != nil {
			return SupplyChainAssistantQueryResult{}, err
		}
	}
	evidenceByItem := map[string][]model.SupplyChainItemEvidence{}
	for _, row := range evidenceRows {
		if _, ok := itemBuilds[row.ItemID]; !ok {
			continue
		}
		evidenceByItem[row.ItemID] = append(evidenceByItem[row.ItemID], row)
	}
	for itemID, rows := range evidenceByItem {
		build := itemBuilds[itemID]
		if build == nil {
			continue
		}
		customerProof, err := ensureCustomer(build.item.CustomerID)
		if err != nil {
			return SupplyChainAssistantQueryResult{}, err
		}
		customer := customerByID[build.item.CustomerID]
		for _, row := range rows {
			if row.TenantID != viewer.TenantID || row.ItemID != build.item.ID {
				continue
			}
			accountID := strings.TrimSpace(row.ChannelAccountID)
			if accountID == "" {
				accountID = build.item.SourceAccountID
			}
			accountProof := ensureAccount(accountID)
			sessionID := strings.TrimSpace(row.ConversationID)
			messageID := ""
			authorID := strings.TrimSpace(row.AuthorID)
			excerpt := strings.TrimSpace(row.QuoteReference)
			sourceType := strings.TrimSpace(row.SourceType)
			sourceAllowed := customerProof.Allowed && accountProof.Allowed
			switch sourceType {
			case "manual":
				if row.SystemMessageID != 0 || strings.TrimSpace(row.ExternalEventID) != "" {
					continue
				}
				if strings.TrimSpace(row.ChannelAccountID) != "" &&
					strings.TrimSpace(row.ChannelAccountID) != strings.TrimSpace(build.item.SourceAccountID) {
					continue
				}
				sessionID = "manual"
				messageID = "manual:" + row.ID
				if authorID == "" {
					authorID = "manual"
				}
				if excerpt == "" {
					excerpt = "人工录入，无系统消息"
				} else {
					excerpt = "人工录入，无系统消息：" + excerpt
				}
			case "system_message":
				if row.SystemMessageID == 0 {
					continue
				}
				systemID := uint(row.SystemMessageID)
				messageID = strconv.FormatUint(row.SystemMessageID, 10)
				hub, hubExists := hubByID[systemID]
				if authorID == "" && hubExists {
					authorID = hub.SenderID
				}
				if sessionID == "" || authorID == "" {
					continue
				}
				messageAllowed := hubExists && hub.TenantID == viewer.TenantID && hub.ID == systemID &&
					hub.AccountID == accountID && hub.ConversationID == sessionID && hub.SenderID == authorID &&
					hub.RecalledAt == nil &&
					(row.ExternalEventID == "" || row.ExternalEventID == fmt.Sprintf("hub:%d", hub.ID) || row.ExternalEventID == hub.MsgID)
				sourceAllowed = sourceAllowed && messageAllowed
				if !sourceAllowed || p.sourceAuthorizer == nil {
					sourceAllowed = false
				} else {
					authorized, err := p.sourceAuthorizer.AuthorizeSupplyChainAssistantSource(ctx, SupplyChainAssistantSourceAuthorization{
						TenantID: viewer.TenantID, ViewerUserID: viewer.UserID, AccountID: accountID,
						SessionID: sessionID, MessageID: messageID, AuthorID: authorID,
					})
					if err != nil {
						return SupplyChainAssistantQueryResult{}, err
					}
					sourceAllowed = sourceAllowed && authorized
				}
			case "external_event":
				messageID = strings.TrimSpace(row.ExternalEventID)
				if sessionID == "" || authorID == "" || messageID == "" {
					continue
				}
				if !sourceAllowed || p.sourceAuthorizer == nil {
					sourceAllowed = false
				} else {
					authorized, err := p.sourceAuthorizer.AuthorizeSupplyChainAssistantSource(ctx, SupplyChainAssistantSourceAuthorization{
						TenantID: viewer.TenantID, ViewerUserID: viewer.UserID, AccountID: accountID,
						SessionID: sessionID, MessageID: messageID, AuthorID: authorID,
					})
					if err != nil {
						return SupplyChainAssistantQueryResult{}, err
					}
					sourceAllowed = sourceAllowed && authorized
				}
			default:
				continue
			}
			if !sourceAllowed {
				excerpt = ""
			}
			addSourceProof(SupplyChainQuerySourcePermissionProof{
				TenantID: viewer.TenantID, ViewerUserID: viewer.UserID, AccountID: accountID,
				SessionID: sessionID, MessageID: messageID, AuthorID: authorID,
				Current: true, Allowed: sourceAllowed,
			})
			evidenceSources[row.ID] = evidenceSource{AccountID: accountID, SessionID: sessionID, MessageID: messageID, AuthorID: authorID}
			build.evidence = append(build.evidence, SupplyChainQueryEvidence{
				TenantID: viewer.TenantID, EvidenceID: strings.TrimSpace(row.ID), SourceType: sourceType,
				SourceAccountID: accountID, SessionID: sessionID,
				MessageID: messageID, AuthorID: authorID, Excerpt: excerpt,
			})
		}
		if customer == nil {
			build.evidence = build.evidence[:0]
		}
	}
	queryItems := make([]SupplyChainQueryItem, 0, len(itemBuilds))
	for _, build := range itemBuilds {
		if build == nil || !build.valid {
			continue
		}
		revision := build.revision
		price := supplyChainAssistantJSONRaw(revision.PriceJSON, "raw")
		priceMin, priceMax, currency, unit := supplyChainAssistantPriceDetails(revision.PriceJSON)
		location := supplyChainAssistantLocationText(revision.LocationRemoteJSON)
		specification := crmAssistantEvidenceSnippet(revision.ProductServiceType, revision.Description, revision.SpecificationsJSON)
		if revision.SpecificationsJSON == "{}" || revision.SpecificationsJSON == "" {
			specification = crmAssistantEvidenceSnippet(revision.ProductServiceType, revision.Description)
		}
		customerName := ""
		if customer := customerByID[build.item.CustomerID]; customer != nil {
			customerName = customer.Name
		}
		queryItems = append(queryItems, SupplyChainQueryItem{
			TenantID: viewer.TenantID, ItemID: build.item.ID, CustomerID: build.item.CustomerID,
			CustomerName: customerName, Role: build.item.Role, SourceAccountID: build.item.SourceAccountID,
			Title: revision.Title, Specification: specification, Price: price,
			PriceMin: priceMin, PriceMax: priceMax, Currency: currency, Unit: unit, Location: location,
			ValidFrom: build.item.ValidFrom, ValidUntil: build.item.ValidUntil,
			Historical: build.historical, Evidence: build.evidence,
		})
	}
	sort.SliceStable(queryItems, func(left, right int) bool {
		if queryItems[left].CustomerID != queryItems[right].CustomerID {
			return queryItems[left].CustomerID < queryItems[right].CustomerID
		}
		return queryItems[left].ItemID < queryItems[right].ItemID
	})
	pairRows, err := p.store.ListMatchPairs(ctx, viewer.TenantID, itemIDs)
	if err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	liveGroups := map[string]bool{}
	scopeVersions := supplyChainAssistantPairScopeVersions(pairRows)
	if len(scopeVersions) > 0 {
		scopeIDs := make([]string, 0, len(scopeVersions))
		for key := range scopeVersions {
			scopeIDs = append(scopeIDs, key.ID)
		}
		authorizations, err := p.store.ListMatchScopeAuthorizations(ctx, viewer.TenantID, scopeIDs)
		if err != nil {
			return SupplyChainAssistantQueryResult{}, err
		}
		for _, authorization := range authorizations {
			scopeVersions[supplyChainAssistantScopeVersionKey{ID: authorization.ID, Version: authorization.Version}] = authorization
		}
		live, err := p.store.ListLiveScopeGroups(ctx, viewer.TenantID, authorizations)
		if err != nil {
			return SupplyChainAssistantQueryResult{}, err
		}
		for groupID := range live {
			liveGroups[groupID] = true
		}
	}
	queryPairs := make([]SupplyChainQueryPair, 0, len(pairRows))
	for _, pair := range pairRows {
		buyer, buyerExists := itemMap[pair.BuyerItemID]
		seller, sellerExists := itemMap[pair.SellerItemID]
		if pair.TenantID != viewer.TenantID || pair.ID == "" || !buyerExists || !sellerExists ||
			buyer.Role != SupplyChainQueryRoleBuyer || seller.Role != SupplyChainQueryRoleSeller || pair.BuyerItemID == pair.SellerItemID {
			continue
		}
		buyerBuild, buyerBuildExists := itemBuilds[pair.BuyerItemID]
		sellerBuild, sellerBuildExists := itemBuilds[pair.SellerItemID]
		buyerVisibleRevision := repository.SupplyChainItemVisibleRevision(buyer)
		sellerVisibleRevision := repository.SupplyChainItemVisibleRevision(seller)
		if !buyerBuildExists || !sellerBuildExists || buyerBuild == nil || sellerBuild == nil ||
			buyerBuild.historical || sellerBuild.historical ||
			buyerVisibleRevision == 0 || sellerVisibleRevision == 0 ||
			pair.BuyerRevision != buyerVisibleRevision || pair.SellerRevision != sellerVisibleRevision ||
			!supplyChainAssistantPairScopeActive(viewer.TenantID, pair, scopeVersions, now, liveGroups) {
			continue
		}
		queryPairs = append(queryPairs, SupplyChainQueryPair{TenantID: viewer.TenantID, PairID: pair.ID, BuyerItemID: pair.BuyerItemID, SellerItemID: pair.SellerItemID})
	}
	factRows, err := p.store.ListKnowledgeFacts(ctx, viewer.TenantID, itemIDs)
	if err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	facts := make([]SupplyChainAssistantKnowledgeFact, 0, len(factRows))
	for _, fact := range factRows {
		if fact.TenantID != viewer.TenantID {
			continue
		}
		build, ok := itemBuilds[fact.ItemID]
		if !ok || build == nil {
			continue
		}
		if build.item.CurrentRevision > 0 && fact.ItemRevision != repository.SupplyChainItemVisibleRevision(build.item) {
			continue
		}
		source, ok := evidenceSources[fact.EvidenceID]
		if !ok {
			continue
		}
		customerName := ""
		if customer := customerByID[build.item.CustomerID]; customer != nil {
			customerName = customer.Name
		}
		facts = append(facts, SupplyChainAssistantKnowledgeFact{
			TenantID: viewer.TenantID, FactID: fact.ID, CustomerID: build.item.CustomerID, CustomerName: customerName,
			ItemID: fact.ItemID, ItemRevision: fact.ItemRevision, EvidenceID: fact.EvidenceID,
			Field: fact.Field, Value: fact.Value, SourceType: fact.SourceType,
			AccountID: source.AccountID, SessionID: source.SessionID, MessageID: source.MessageID, AuthorID: source.AuthorID,
		})
	}
	viewerAccounts := make([]string, 0, len(viewerAccountSet))
	for accountID := range viewerAccountSet {
		viewerAccounts = append(viewerAccounts, accountID)
	}
	sort.Strings(viewerAccounts)
	pageSize := len(queryItems) + 1
	if pageSize < 100 {
		pageSize = 100
	}
	if pageSize > SupplyChainQueryMaxPageSize {
		pageSize = SupplyChainQueryMaxPageSize
	}
	var target *SupplyChainQueryTarget
	targetCustomerID := strings.TrimSpace(options.CustomerID)
	if targetCustomerID != "" {
		resolvedTarget, resolveErr := p.store.ResolveSupplyChainCustomer(ctx, viewer.TenantID, "", targetCustomerID, "")
		if resolveErr == nil && resolvedTarget != nil && resolvedTarget.TenantID == viewer.TenantID {
			targetCustomerID = resolvedTarget.ID
		} else if resolveErr != nil && !errors.Is(resolveErr, repository.ErrSupplyChainNotificationDetailForbidden) &&
			!errors.Is(resolveErr, repository.ErrSupplyChainCustomerDeleted) &&
			!errors.Is(resolveErr, repository.ErrSupplyChainCustomerResolutionInvalid) &&
			!errors.Is(resolveErr, repository.ErrRepositoryRecordNotFound) {
			return SupplyChainAssistantQueryResult{}, resolveErr
		}
	}
	if targetCustomerID != "" || strings.TrimSpace(options.ItemID) != "" {
		target = &SupplyChainQueryTarget{CustomerID: targetCustomerID, ItemID: strings.TrimSpace(options.ItemID)}
	}
	input := SupplyChainQueryInput{
		Surface: SupplyChainQuerySurfaceAssistant,
		Viewer: SupplyChainQueryViewerScope{
			TenantID: viewer.TenantID, UserID: viewer.UserID, AccountIDs: viewerAccounts,
			IncludeHistorical: options.IncludeHistorical,
		},
		Proofs: SupplyChainQueryPermissionProofs{
			Tenant:   SupplyChainQueryTenantPermissionProof{TenantID: viewer.TenantID, Current: true},
			Accounts: accountProofList, Customers: customerProofList, Sources: sourceProofList,
		},
		Items: queryItems, Pairs: queryPairs,
		Task:              SupplyChainQueryTaskState{TenantID: viewer.TenantID, Status: SupplyChainQueryTaskStatusNone},
		Target:            target,
		Pagination:        SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: pageSize, SellerPage: 1, SellerPageSize: pageSize},
		IncludeHistorical: options.IncludeHistorical,
		Coverage:          coverage,
		Truncated:         itemsTruncated,
	}
	return SupplyChainAssistantQueryResult{
		Input: input, KnowledgeFacts: facts, Coverage: coverage, Truncated: itemsTruncated,
	}, nil
}

func (p *supplyChainAssistantDatabaseProvider) loadSupplyChainAssistantItems(ctx context.Context, tenantID uint) ([]model.SupplyChainItem, bool, error) {
	if pagedStore, ok := p.store.(supplyChainAssistantPagedItemStore); ok {
		items := make([]model.SupplyChainItem, 0, supplyChainAssistantItemBatchSize)
		afterID := ""
		for len(items) < supplyChainAssistantMaxItems {
			batchSize := supplyChainAssistantItemBatchSize
			if remaining := supplyChainAssistantMaxItems - len(items); batchSize > remaining {
				batchSize = remaining
			}
			rows, err := pagedStore.ListItemsAfter(ctx, tenantID, afterID, batchSize)
			if err != nil {
				return nil, false, err
			}
			if len(rows) == 0 {
				return items, false, nil
			}
			items = append(items, rows...)
			afterID = rows[len(rows)-1].ID
			if len(rows) < batchSize {
				return items, false, nil
			}
			if len(items) >= supplyChainAssistantMaxItems {
				extra, err := pagedStore.ListItemsAfter(ctx, tenantID, afterID, 1)
				if err != nil {
					return nil, false, err
				}
				return items, len(extra) > 0, nil
			}
		}
		return items, false, nil
	}
	items, err := p.store.ListItems(ctx, tenantID)
	if err != nil {
		return nil, false, err
	}
	if len(items) > supplyChainAssistantMaxItems {
		return items[:supplyChainAssistantMaxItems], true, nil
	}
	return items, false, nil
}

func supplyChainAssistantPriceDetails(rawJSON string) (string, string, string, string) {
	fields := map[string]any{}
	decoder := json.NewDecoder(strings.NewReader(strings.TrimSpace(rawJSON)))
	decoder.UseNumber()
	if decoder.Decode(&fields) != nil {
		return "", "", "", ""
	}
	minimum := supplyChainAssistantJSONScalar(fields["min_amount"])
	maximum := supplyChainAssistantJSONScalar(fields["max_amount"])
	if amount := supplyChainAssistantJSONScalar(fields["amount"]); amount != "" {
		if minimum == "" {
			minimum = amount
		}
		if maximum == "" {
			maximum = amount
		}
	}
	return minimum, maximum, supplyChainAssistantJSONScalar(fields["currency"]), supplyChainAssistantJSONScalar(fields["unit"])
}

func supplyChainAssistantJSONScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func supplyChainAssistantLocationText(rawJSON string) string {
	raw := strings.TrimSpace(rawJSON)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	decoded := map[string]any{}
	if json.Unmarshal([]byte(raw), &decoded) != nil {
		return raw
	}
	if location, ok := decoded["location"].(string); ok && strings.TrimSpace(location) != "" {
		return strings.TrimSpace(location)
	}
	keys := make([]string, 0, len(decoded))
	for key := range decoded {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		value := supplyChainAssistantJSONScalar(decoded[key])
		if value == "" {
			continue
		}
		parts = append(parts, key+"="+value)
	}
	return strings.Join(parts, " ")
}

type supplyChainAssistantScopeVersionKey struct {
	ID      string
	Version uint
}

func supplyChainAssistantPairScopeVersions(rows []model.SupplyChainMatchPair) map[supplyChainAssistantScopeVersionKey]model.SupplyChainMatchScopeAuthorization {
	versions := make(map[supplyChainAssistantScopeVersionKey]model.SupplyChainMatchScopeAuthorization)
	for _, row := range rows {
		if row.MatchScopeID == nil || row.MatchScopeVersion == nil {
			continue
		}
		id := strings.TrimSpace(*row.MatchScopeID)
		if id == "" || *row.MatchScopeVersion == 0 {
			continue
		}
		versions[supplyChainAssistantScopeVersionKey{ID: id, Version: *row.MatchScopeVersion}] = model.SupplyChainMatchScopeAuthorization{}
	}
	return versions
}

func supplyChainAssistantPairScopeActive(
	tenantID uint,
	pair model.SupplyChainMatchPair,
	scopes map[supplyChainAssistantScopeVersionKey]model.SupplyChainMatchScopeAuthorization,
	now time.Time,
	liveGroups map[string]bool,
) bool {
	if pair.TenantID != tenantID || pair.InvalidatedAt != nil || pair.MatchScopeID == nil || pair.MatchScopeVersion == nil {
		return false
	}
	switch pair.Status {
	case "notified", "accepted":
	default:
		return false
	}
	scopeID := strings.TrimSpace(*pair.MatchScopeID)
	scopeVersion := *pair.MatchScopeVersion
	if scopeID == "" || scopeVersion == 0 {
		return false
	}
	authorization, exists := scopes[supplyChainAssistantScopeVersionKey{ID: scopeID, Version: scopeVersion}]
	if !exists || authorization.ID == "" || authorization.TenantID != tenantID ||
		authorization.ID != scopeID || authorization.Version != scopeVersion ||
		authorization.Status != model.SupplyChainStatusActive {
		return false
	}
	if authorization.EffectiveAt != nil && now.Before(*authorization.EffectiveAt) {
		return false
	}
	if authorization.ExpiresAt != nil && !now.Before(*authorization.ExpiresAt) {
		return false
	}
	if !liveGroups[strings.TrimSpace(authorization.GrantedToGroupID)] {
		return false
	}
	return true
}

func supplyChainAssistantVisibleRevision(items []model.SupplyChainItem, itemID string) uint {
	for _, item := range items {
		if item.ID == itemID {
			return repository.SupplyChainItemVisibleRevision(item)
		}
	}
	return 0
}

func supplyChainAssistantItemHistorical(item model.SupplyChainItem, now time.Time) bool {
	switch item.Status {
	case "fulfilled", "withdrawn", "expired", "archived", "paused", "review_required":
		return true
	}
	if item.ValidFrom != nil && now.Before(*item.ValidFrom) {
		return true
	}
	if item.ValidUntil != nil && !now.Before(*item.ValidUntil) {
		return true
	}
	return item.Status != model.SupplyChainStatusActive
}

func supplyChainAssistantJSONRaw(raw string, keys ...string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return ""
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(trimmed), &object); err == nil {
		for _, key := range keys {
			if value, ok := object[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
		return trimmed
	}
	return trimmed
}

func (p *supplyChainAssistantDatabaseProvider) SearchSupplyChainAssistantEntities(ctx context.Context, viewer SupplyChainAssistantViewer, kind string, query SupplyChainAssistantEntityQuery) (SupplyChainAssistantEntityResult, error) {
	resolvedViewer, err := p.effectiveViewer(ctx, viewer)
	if err != nil {
		return SupplyChainAssistantEntityResult{}, err
	}
	viewer = resolvedViewer
	if kind != "supplier" && kind != "service_provider" {
		return SupplyChainAssistantEntityResult{}, ErrSupplyChainAssistantQueryFailed
	}
	limit := query.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	matcher := supplyChainAssistantKeywordMatcherFor(query.Keyword)
	customerCache := map[string]*model.Customer{}
	customerProofList := make([]SupplyChainQueryCustomerPermissionProof, 0)
	customerSeen := map[string]bool{}
	accountProofList := make([]SupplyChainQueryAccountPermissionProof, 0)
	accountSeen := map[string]bool{}
	loadCustomer := func(customerID string) (*model.Customer, error) {
		customerID = strings.TrimSpace(customerID)
		if customerID == "" {
			return nil, nil
		}
		if customerSeen[customerID] {
			return customerCache[customerID], nil
		}
		customerSeen[customerID] = true
		proof := SupplyChainQueryCustomerPermissionProof{TenantID: viewer.TenantID, ViewerUserID: viewer.UserID, CustomerID: customerID, Current: true}
		customer, err := p.permission.GetByIDScoped(ctx, viewer.Scope, customerID)
		if err == nil && customer != nil && customer.TenantID == viewer.TenantID && customer.ID == customerID {
			proof.Allowed = true
			customerCache[customerID] = customer
			customerProofList = append(customerProofList, proof)
			return customer, nil
		}
		if err != nil && !errors.Is(err, ErrCRMCustomerForbidden) && !errors.Is(err, repository.ErrRepositoryRecordNotFound) {
			return nil, err
		}
		customerProofList = append(customerProofList, proof)
		return nil, nil
	}
	ensureAccount := func(accountID string) {
		accountID = strings.TrimSpace(accountID)
		if accountID == "" || accountSeen[accountID] {
			return
		}
		accountSeen[accountID] = true
		accountProofList = append(accountProofList, SupplyChainQueryAccountPermissionProof{
			TenantID: viewer.TenantID, ViewerUserID: viewer.UserID, AccountID: accountID,
			Current: true, Allowed: supplyChainAssistantAccountAllowed(viewer.Scope, accountID),
		})
	}
	records := make([]SupplyChainAssistantEntityRecord, 0, limit)
	appendRecord := func(record SupplyChainAssistantEntityRecord, rowAccountID *uint, customerID string) error {
		if len(records) >= limit {
			return nil
		}
		customerID = strings.TrimSpace(customerID)
		if customerID == "" {
			return nil
		}
		if query.CustomerID != "" && customerID != query.CustomerID {
			return nil
		}
		customer, err := loadCustomer(customerID)
		if err != nil {
			return err
		}
		if customer == nil {
			return nil
		}
		if query.Industry != "" && customer.Industry != query.Industry {
			return nil
		}
		accountID := strings.TrimSpace(customer.SourceAccountID)
		if rowAccountID != nil && *rowAccountID > 0 {
			accountID = strconv.FormatUint(uint64(*rowAccountID), 10)
		}
		if accountID == "" {
			return nil
		}
		if query.AccountID != "" && accountID != query.AccountID {
			return nil
		}
		if !supplyChainAssistantAccountAllowed(viewer.Scope, accountID) {
			return nil
		}
		if !matcher.Matches(record.Name, record.Role, record.Remark, record.Tags, customer.Name, customer.ID, accountID) {
			return nil
		}
		record.TenantID = viewer.TenantID
		record.Kind = kind
		record.CustomerID = customerID
		record.CustomerName = customer.Name
		record.AccountID = accountID
		records = append(records, record)
		ensureAccount(accountID)
		return nil
	}
	truncated := false
	if kind == "supplier" {
		lastID := int64(0)
		for len(records) < limit {
			rows, err := p.store.ListSuppliersAfter(ctx, viewer.TenantID, lastID, 500)
			if err != nil {
				return SupplyChainAssistantEntityResult{}, err
			}
			if len(rows) == 0 {
				break
			}
			for _, row := range rows {
				if len(records) >= limit {
					break
				}
				lastID = row.ID
				record := SupplyChainAssistantEntityRecord{
					ID: strconv.FormatInt(row.ID, 10), Name: row.Name, Role: row.Role,
					Remark: row.Remark, Tags: row.Tags, Source: row.Source, SourceRef: row.SourceRef,
				}
				if err := appendRecord(record, row.ChannelAccountID, row.CustomerID); err != nil {
					return SupplyChainAssistantEntityResult{}, err
				}
			}
			if len(rows) < 500 {
				break
			}
		}
		if len(records) >= limit {
			remaining, err := p.store.CountSuppliersAfter(ctx, viewer.TenantID, lastID)
			if err != nil {
				return SupplyChainAssistantEntityResult{}, err
			}
			truncated = remaining > 0
		}
	} else {
		lastID := int64(0)
		for len(records) < limit {
			rows, err := p.store.ListServiceProvidersAfter(ctx, viewer.TenantID, lastID, 500)
			if err != nil {
				return SupplyChainAssistantEntityResult{}, err
			}
			if len(rows) == 0 {
				break
			}
			for _, row := range rows {
				if len(records) >= limit {
					break
				}
				lastID = row.ID
				record := SupplyChainAssistantEntityRecord{
					ID: strconv.FormatInt(row.ID, 10), Name: row.Name, Role: row.Role,
					Remark: row.Remark, Tags: row.Tags, Source: row.Source, SourceRef: row.SourceRef,
				}
				if err := appendRecord(record, row.ChannelAccountID, row.CustomerID); err != nil {
					return SupplyChainAssistantEntityResult{}, err
				}
			}
			if len(rows) < 500 {
				break
			}
		}
		if len(records) >= limit {
			remaining, err := p.store.CountServiceProvidersAfter(ctx, viewer.TenantID, lastID)
			if err != nil {
				return SupplyChainAssistantEntityResult{}, err
			}
			truncated = remaining > 0
		}
	}
	coverage := "complete"
	if truncated {
		coverage = "truncated"
	}
	return SupplyChainAssistantEntityResult{
		Proofs: SupplyChainQueryPermissionProofs{
			Tenant:    SupplyChainQueryTenantPermissionProof{TenantID: viewer.TenantID, Current: true},
			Accounts:  accountProofList,
			Customers: customerProofList,
		},
		Records: records, Coverage: coverage, Truncated: truncated,
	}, nil
}
