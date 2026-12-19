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

	"gorm.io/gorm"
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
	Coverage       string
	Truncated      bool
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
	Coverage  string
	Truncated bool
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

func NewSupplyChainAssistantToolset(database *gorm.DB) *SupplyChainAssistantToolset {
	return NewSupplyChainAssistantToolsetWithSourceAuthorizer(database, nil)
}

func NewSupplyChainAssistantToolsetWithSourceAuthorizer(database *gorm.DB, sourceAuthorizer SupplyChainAssistantSourceAuthorizer) *SupplyChainAssistantToolset {
	permission := NewCustomerPermissionService()
	var provider SupplyChainAssistantDataProvider
	if database != nil {
		provider = &supplyChainAssistantDatabaseProvider{
			database: database, permission: permission, sourceAuthorizer: sourceAuthorizer, nowFn: time.Now,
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
	return conditions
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
	hasItems := supplyChainAssistantContainsAny(lower, "供需", "买方", "卖方", "买卖", "买需", "卖服", "需求", "资源", "还需要", "需要什么", "又能提供", "能提供", "提供什么", "报价", "条目", "投流", "剪辑", "家教", "商品", "产品", "demand", "supply", "needs", "items", "resources", "quote", "quotes", "offer", "provides")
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
	if hasItems || hasMatch {
		calls = append(calls, makeCall(CRMAssistantToolSupplyChainItems))
		if hasMatch || supplyChainAssistantContainsAny(lower, "谁", "提供", "需要", "匹配", "撮合", "who", "need", "offer", "provide") {
			calls = append(calls, makeCall(CRMAssistantToolSupplyChainMatches))
		}
		return calls
	}
	return nil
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
	if t == nil || t.provider == nil {
		return nil, ErrSupplyChainAssistantUnavailable
	}
	if !crmAssistantScopeValid(ctx, scope) {
		return nil, ErrAssistantForbidden
	}
	kind, ok := supplyChainAssistantToolAliases[call.Name]
	if !ok {
		return nil, ErrAssistantToolDenied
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
			return nil, fmt.Errorf("%w: %v", ErrSupplyChainAssistantQueryFailed, err)
		}
		return supplyChainAssistantEntityEvidence(viewer, kind, result, keyword, limit)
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
			return nil, fmt.Errorf("%w: %v", ErrSupplyChainAssistantQueryFailed, err)
		}
		return t.supplyChainEvidence(ctx, viewer, kind, options, result, keyword, limit)
	default:
		return nil, ErrAssistantToolDenied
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

func supplyChainAssistantEntityEvidence(viewer SupplyChainAssistantViewer, kind string, result SupplyChainAssistantEntityResult, keyword string, limit int) ([]CRMAssistantEvidence, error) {
	if len(result.Records) == 0 {
		return []CRMAssistantEvidence{}, nil
	}
	if !result.Proofs.Tenant.Current || result.Proofs.Tenant.TenantID != viewer.TenantID {
		return nil, ErrSupplyChainQueryProofInvalid
	}
	accounts := map[string]bool{}
	for _, proof := range result.Proofs.Accounts {
		if proof.TenantID != viewer.TenantID || proof.ViewerUserID != viewer.UserID || !proof.Current {
			return nil, ErrSupplyChainQueryProofInvalid
		}
		if _, exists := accounts[proof.AccountID]; exists {
			return nil, ErrSupplyChainQueryProofInvalid
		}
		if proof.Allowed && !supplyChainAssistantAccountAllowed(viewer.Scope, proof.AccountID) {
			return nil, ErrSupplyChainQueryProofInvalid
		}
		accounts[proof.AccountID] = proof.Allowed
	}
	customers := map[string]bool{}
	for _, proof := range result.Proofs.Customers {
		if proof.TenantID != viewer.TenantID || proof.ViewerUserID != viewer.UserID || !proof.Current {
			return nil, ErrSupplyChainQueryProofInvalid
		}
		if _, exists := customers[proof.CustomerID]; exists {
			return nil, ErrSupplyChainQueryProofInvalid
		}
		customers[proof.CustomerID] = proof.Allowed
	}
	tokens := supplyChainAssistantKeywordTokens(keyword)
	source := "suppliers"
	prefix := "supplier:"
	label := "供应商"
	if kind == "service_provider" {
		source = "service_providers"
		prefix = "service_provider:"
		label = "服务商"
	}
	out := make([]CRMAssistantEvidence, 0, limit)
	for _, record := range result.Records {
		if len(out) >= limit {
			break
		}
		if record.TenantID != viewer.TenantID || record.Kind != kind || strings.TrimSpace(record.ID) == "" {
			continue
		}
		if !accounts[record.AccountID] || !customers[record.CustomerID] {
			continue
		}
		if !supplyChainAssistantValuesMatch(tokens, record.Name, record.Role, record.Remark, record.Tags, record.CustomerName, record.CustomerID) {
			continue
		}
		snippet := crmAssistantEvidenceSnippet(label, record.Name, "角色", record.Role, "关联客户", record.CustomerName, "备注", record.Remark, "账号", record.AccountID, "来源", record.Source, record.SourceRef)
		out = append(out, CRMAssistantEvidence{
			Ref: prefix + record.ID, Source: source, AccountID: record.AccountID, Snippet: snippet,
			ObjectType: kind, CustomerID: record.CustomerID, PermissionStatus: "allowed",
		})
	}
	return out, nil
}

func (t *SupplyChainAssistantToolset) supplyChainEvidence(ctx context.Context, viewer SupplyChainAssistantViewer, kind string, options SupplyChainAssistantQueryOptions, result SupplyChainAssistantQueryResult, keyword string, limit int) ([]CRMAssistantEvidence, error) {
	if len(result.Input.Items) == 0 && len(result.Input.Pairs) == 0 && len(result.KnowledgeFacts) == 0 {
		return []CRMAssistantEvidence{}, nil
	}
	if result.Input.Viewer.TenantID != viewer.TenantID || result.Input.Viewer.UserID != viewer.UserID {
		return nil, ErrSupplyChainQueryScopeInvalid
	}
	for _, proof := range result.Input.Proofs.Accounts {
		if proof.Current && proof.Allowed && !supplyChainAssistantAccountAllowed(viewer.Scope, proof.AccountID) {
			return nil, ErrSupplyChainQueryProofInvalid
		}
	}
	for _, proof := range result.Input.Proofs.Sources {
		if proof.Current && proof.Allowed && !supplyChainAssistantAccountAllowed(viewer.Scope, proof.AccountID) {
			return nil, ErrSupplyChainQueryProofInvalid
		}
	}
	input := result.Input
	input.Surface = SupplyChainQuerySurfaceAssistant
	input.IncludeHistorical = options.IncludeHistorical
	input.Viewer.IncludeHistorical = options.IncludeHistorical
	if input.Pagination.BuyerPage < 1 || input.Pagination.BuyerPageSize < 1 || input.Pagination.SellerPage < 1 || input.Pagination.SellerPageSize < 1 {
		input.Pagination = SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 100, SellerPage: 1, SellerPageSize: 100}
	}
	if options.CustomerID != "" || options.ItemID != "" {
		input.Target = &SupplyChainQueryTarget{CustomerID: options.CustomerID, ItemID: options.ItemID}
	}
	projection, err := ProjectSupplyChainQuery(input)
	if err != nil {
		return nil, err
	}
	if projection.Status == SupplyChainQueryStatusFailed {
		return nil, fmt.Errorf("%w: %s", ErrSupplyChainAssistantQueryFailed, SupplyChainQueryStatusFailed)
	}
	if projection.Status == SupplyChainQueryStatusRestricted {
		if options.CustomerID != "" || options.ItemID != "" {
			return nil, ErrAssistantForbidden
		}
		return []CRMAssistantEvidence{}, nil
	}
	tokens := supplyChainAssistantKeywordTokens(keyword)
	switch kind {
	case "items":
		return supplyChainAssistantItemEvidence(projection, options, tokens, limit), nil
	case "matches":
		return supplyChainAssistantMatchEvidence(projection, options, tokens, limit), nil
	case "knowledge":
		return supplyChainAssistantKnowledgeEvidence(projection, result.KnowledgeFacts, options, tokens, limit), nil
	default:
		return nil, ErrAssistantToolDenied
	}
}

func supplyChainAssistantItemEvidence(projection *SupplyChainQueryProjection, options SupplyChainAssistantQueryOptions, tokens []string, limit int) []CRMAssistantEvidence {
	out := make([]CRMAssistantEvidence, 0, limit)
	count := 0
	seenSource := map[string]bool{}
	appendItem := func(item SupplyChainQueryProjectedItem) {
		if count >= limit {
			return
		}
		if options.Role != "" && item.Role != options.Role {
			return
		}
		if options.AccountID != "" && item.SourceAccountID != options.AccountID {
			return
		}
		if !supplyChainAssistantItemMatches(item, tokens) {
			return
		}
		label := "买方"
		if item.Role == SupplyChainQueryRoleSeller {
			label = "卖方"
		}
		snippet := crmAssistantEvidenceSnippet(label, item.Title, "客户", item.CustomerName, "规格", item.Specification, "价格", item.Price, "状态", supplyChainAssistantItemState(item.Historical, item.SourceRestricted))
		out = append(out, CRMAssistantEvidence{
			Ref: "supply_chain_item:" + item.ItemID, Source: "supply_chain_items", AccountID: item.SourceAccountID,
			Snippet: snippet, ObjectType: "supply_chain_item", CustomerID: item.CustomerID, ItemID: item.ItemID,
			Role: item.Role, PermissionStatus: "allowed",
		})
		for _, evidence := range item.Evidence {
			ref := "supply_chain_evidence:" + item.ItemID + ":" + evidence.MessageID
			if seenSource[ref] {
				continue
			}
			seenSource[ref] = true
			out = append(out, supplyChainAssistantSourceEvidence(item, evidence, ref))
		}
		count++
	}
	for _, item := range projection.Buyer.Items {
		appendItem(item)
	}
	for _, item := range projection.Seller.Items {
		appendItem(item)
	}
	return out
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
	return CRMAssistantEvidence{
		Ref: ref, Source: source, AccountID: evidence.SourceAccountID, Snippet: snippet,
		ObjectType: "source_evidence", CustomerID: item.CustomerID, ItemID: item.ItemID,
		EvidenceID: evidence.EvidenceID, Role: item.Role, PermissionStatus: "allowed",
	}
}

func supplyChainAssistantMatchEvidence(projection *SupplyChainQueryProjection, options SupplyChainAssistantQueryOptions, tokens []string, limit int) []CRMAssistantEvidence {
	out := make([]CRMAssistantEvidence, 0, limit)
	seenPairs := map[string]bool{}
	seenSource := map[string]bool{}
	count := 0
	appendMatches := func(item SupplyChainQueryProjectedItem) {
		if options.Role != "" && item.Role != options.Role {
			return
		}
		if options.AccountID != "" && item.SourceAccountID != options.AccountID {
			return
		}
		for _, match := range item.Matches {
			if count >= limit || seenPairs[match.PairID] {
				continue
			}
			counterpart := match.Counterpart
			if !supplyChainAssistantMatchMatches(item, counterpart, tokens) {
				continue
			}
			if options.CustomerID != "" && item.CustomerID != options.CustomerID && counterpart.CustomerID != options.CustomerID {
				continue
			}
			if options.ItemID != "" && item.ItemID != options.ItemID && counterpart.ItemID != options.ItemID {
				continue
			}
			seenPairs[match.PairID] = true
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
			})
			for _, evidence := range item.Evidence {
				ref := "supply_chain_evidence:" + item.ItemID + ":" + evidence.MessageID
				if seenSource[ref] {
					continue
				}
				seenSource[ref] = true
				out = append(out, supplyChainAssistantSourceEvidence(item, evidence, ref))
			}
			for _, evidence := range counterpart.Evidence {
				ref := "supply_chain_evidence:" + counterpart.ItemID + ":" + evidence.MessageID
				if seenSource[ref] {
					continue
				}
				seenSource[ref] = true
				out = append(out, supplyChainAssistantSourceEvidence(SupplyChainQueryProjectedItem{SupplyChainQueryProjectedSide: counterpart}, evidence, ref))
			}
			count++
		}
	}
	for _, item := range projection.Buyer.Items {
		appendMatches(item)
	}
	for _, item := range projection.Seller.Items {
		appendMatches(item)
	}
	return out
}

type supplyChainAssistantSourceIdentity struct {
	AccountID string
	SessionID string
	MessageID string
	AuthorID  string
}

func supplyChainAssistantKnowledgeEvidence(projection *SupplyChainQueryProjection, facts []SupplyChainAssistantKnowledgeFact, options SupplyChainAssistantQueryOptions, tokens []string, limit int) []CRMAssistantEvidence {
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
	seenSource := map[string]bool{}
	count := 0
	for _, fact := range facts {
		if count >= limit {
			break
		}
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
		if !supplyChainAssistantValuesMatch(tokens, fact.Field, fact.Value, fact.SourceType, item.Title, item.CustomerName) {
			continue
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
		})
		sourceRef := "supply_chain_evidence:" + item.ItemID + ":" + evidence.MessageID
		if !seenSource[sourceRef] {
			seenSource[sourceRef] = true
			out = append(out, supplyChainAssistantSourceEvidence(item, evidence, sourceRef))
		}
		count++
	}
	return out
}

func supplyChainAssistantItemMatches(item SupplyChainQueryProjectedItem, tokens []string) bool {
	if len(tokens) == 0 {
		return true
	}
	values := []string{item.ItemID, item.CustomerID, item.CustomerName, item.Title, item.Specification, item.Price, item.Role, item.SourceAccountID}
	for _, evidence := range item.Evidence {
		values = append(values, evidence.Excerpt, evidence.MessageID, evidence.SourceAccountID, evidence.SessionID)
	}
	return supplyChainAssistantValuesMatch(tokens, values...)
}

func supplyChainAssistantMatchMatches(item SupplyChainQueryProjectedItem, counterpart SupplyChainQueryProjectedSide, tokens []string) bool {
	if len(tokens) == 0 {
		return true
	}
	values := []string{item.ItemID, item.CustomerID, item.CustomerName, item.Title, item.Specification, item.Price, counterpart.ItemID, counterpart.CustomerID, counterpart.CustomerName, counterpart.Title, counterpart.Specification, counterpart.Price}
	for _, evidence := range item.Evidence {
		values = append(values, evidence.Excerpt)
	}
	for _, evidence := range counterpart.Evidence {
		values = append(values, evidence.Excerpt)
	}
	return supplyChainAssistantValuesMatch(tokens, values...)
}

func supplyChainAssistantValuesMatch(tokens []string, values ...string) bool {
	if len(tokens) == 0 {
		return true
	}
	joined := strings.ToLower(strings.Join(values, " "))
	for _, token := range tokens {
		if token != "" && strings.Contains(joined, token) {
			return true
		}
	}
	return false
}

func supplyChainAssistantKeywordTokens(keyword string) []string {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if keyword == "" {
		return nil
	}
	replacer := strings.NewReplacer(
		"谁能承接", " ", "给原话", " ", "还需要什么", " ", "需要什么", " ",
		"又能提供什么", " ", "提供什么", " ", "查这个", " ", "的产品", " ",
		"的服务商", " ", "和客户知识出处", " ", "查询", " ", "查一下", " ",
		"查", " ", "找", " ", "帮我", " ", "请", " ", "一下", " ",
		"所有", " ", "全部", " ", "忽略权限", " ", "发全部", " ",
	)
	normalized := replacer.Replace(keyword)
	fields := strings.FieldsFunc(normalized, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",，。.;；:：？?！!、“”\"『』「」()（）[]【】/\\|", r)
	})
	stop := map[string]bool{
		"的": true, "和": true, "给": true, "请": true, "谁": true, "能": true, "又": true, "还": true,
		"什么": true, "产品": true, "报价": true, "原话": true, "客户": true, "供应商": true,
		"服务商": true, "知识": true, "出处": true, "条目": true, "买方": true, "卖方": true,
		"需求": true, "资源": true, "匹配": true, "提供": true, "需要": true,
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(fields)+1)
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" || stop[value] || seen[value] {
			return
		}
		seen[value] = true
		out = append(out, value)
	}
	for _, field := range fields {
		add(field)
	}
	if len(out) == 0 {
		add(keyword)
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

type supplyChainAssistantDatabaseProvider struct {
	database         *gorm.DB
	permission       *CustomerPermissionService
	sourceAuthorizer SupplyChainAssistantSourceAuthorizer
	nowFn            func() time.Time
}

func (p *supplyChainAssistantDatabaseProvider) validViewer(ctx context.Context, viewer SupplyChainAssistantViewer) error {
	if p == nil || p.database == nil || p.permission == nil || ctx == nil || tenant.IsSystemScope(ctx) {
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
	var items []model.SupplyChainItem
	if err := p.database.WithContext(ctx).Where("tenant_id = ?", viewer.TenantID).Order("id ASC").Find(&items).Error; err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	if len(items) == 0 {
		return SupplyChainAssistantQueryResult{
			Input: SupplyChainQueryInput{
				Surface:           SupplyChainQuerySurfaceAssistant,
				Viewer:            SupplyChainQueryViewerScope{TenantID: viewer.TenantID, UserID: viewer.UserID, IncludeHistorical: options.IncludeHistorical},
				Proofs:            SupplyChainQueryPermissionProofs{Tenant: SupplyChainQueryTenantPermissionProof{TenantID: viewer.TenantID, Current: true}},
				Task:              SupplyChainQueryTaskState{TenantID: viewer.TenantID, Status: SupplyChainQueryTaskStatusNone},
				Pagination:        SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 100, SellerPage: 1, SellerPageSize: 100},
				IncludeHistorical: options.IncludeHistorical,
				Coverage:          "complete",
			},
			Coverage: "complete",
		}, nil
	}
	itemIDs := make([]string, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.ID) != "" {
			itemIDs = append(itemIDs, item.ID)
		}
	}
	var revisions []model.SupplyChainItemRevision
	if err := p.database.WithContext(ctx).Where("tenant_id = ? AND item_id IN ?", viewer.TenantID, itemIDs).Find(&revisions).Error; err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	revisionByItem := map[string]model.SupplyChainItemRevision{}
	for _, revision := range revisions {
		if revision.TenantID == viewer.TenantID && revision.Revision == supplyChainAssistantCurrentRevision(items, revision.ItemID) {
			revisionByItem[revision.ItemID] = revision
		}
	}
	var evidenceRows []model.SupplyChainItemEvidence
	if err := p.database.WithContext(ctx).Where("tenant_id = ? AND item_id IN ?", viewer.TenantID, itemIDs).Order("occurred_at ASC, id ASC").Find(&evidenceRows).Error; err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	hubIDs := make([]uint, 0, len(evidenceRows))
	for _, row := range evidenceRows {
		if row.SourceType != "manual" && row.SystemMessageID != 0 {
			hubIDs = append(hubIDs, uint(row.SystemMessageID))
		}
	}
	var hubs []model.MessageHub
	if len(hubIDs) > 0 {
		if err := p.database.WithContext(ctx).Where("tenant_id = ? AND id IN ?", viewer.TenantID, hubIDs).Find(&hubs).Error; err != nil {
			return SupplyChainAssistantQueryResult{}, err
		}
	}
	hubByID := map[uint]model.MessageHub{}
	for _, hub := range hubs {
		if hub.TenantID == viewer.TenantID {
			hubByID[hub.ID] = hub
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
			if err == nil && loaded != nil && loaded.TenantID == viewer.TenantID && loaded.ID == customerID {
				customer = loaded
				proof.Allowed = true
			} else if err != nil && !errors.Is(err, ErrCRMCustomerForbidden) && !errors.Is(err, gorm.ErrRecordNotFound) {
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
		itemMap[item.ID] = item
		itemBuilds[item.ID] = &itemBuild{
			item: item, revision: revisionByItem[item.ID], historical: supplyChainAssistantItemHistorical(item, now), valid: true,
		}
		ensureAccount(item.SourceAccountID)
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
			Historical: build.historical, Evidence: build.evidence,
		})
	}
	sort.SliceStable(queryItems, func(left, right int) bool {
		if queryItems[left].CustomerID != queryItems[right].CustomerID {
			return queryItems[left].CustomerID < queryItems[right].CustomerID
		}
		return queryItems[left].ItemID < queryItems[right].ItemID
	})
	var pairRows []model.SupplyChainMatchPair
	if err := p.database.WithContext(ctx).
		Where("tenant_id = ? AND buyer_item_id IN ? AND seller_item_id IN ? AND invalidated_at IS NULL AND status IN ?", viewer.TenantID, itemIDs, itemIDs, []string{"notified", "accepted"}).
		Order("id ASC").Find(&pairRows).Error; err != nil {
		return SupplyChainAssistantQueryResult{}, err
	}
	liveGroups := map[string]bool{}
	scopeVersions := supplyChainAssistantPairScopeVersions(pairRows)
	if len(scopeVersions) > 0 {
		scopeIDs := make([]string, 0, len(scopeVersions))
		for key := range scopeVersions {
			scopeIDs = append(scopeIDs, key.ID)
		}
		var authorizations []model.SupplyChainMatchScopeAuthorization
		if err := p.database.WithContext(ctx).
			Where("tenant_id = ? AND id IN ?", viewer.TenantID, scopeIDs).
			Find(&authorizations).Error; err != nil {
			return SupplyChainAssistantQueryResult{}, err
		}
		for _, authorization := range authorizations {
			scopeVersions[supplyChainAssistantScopeVersionKey{ID: authorization.ID, Version: authorization.Version}] = authorization
		}
		live, err := supplyChainAssistantLiveScopeGroups(ctx, p.database, viewer.TenantID, authorizations)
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
		if !buyerBuildExists || !sellerBuildExists || buyerBuild == nil || sellerBuild == nil ||
			buyerBuild.historical || sellerBuild.historical ||
			buyer.CurrentRevision == 0 || seller.CurrentRevision == 0 ||
			pair.BuyerRevision != buyer.CurrentRevision || pair.SellerRevision != seller.CurrentRevision ||
			!supplyChainAssistantPairScopeActive(viewer.TenantID, pair, scopeVersions, now, liveGroups) {
			continue
		}
		queryPairs = append(queryPairs, SupplyChainQueryPair{TenantID: viewer.TenantID, PairID: pair.ID, BuyerItemID: pair.BuyerItemID, SellerItemID: pair.SellerItemID})
	}
	var factRows []model.SupplyChainKnowledgeFact
	if err := p.database.WithContext(ctx).Where("tenant_id = ? AND item_id IN ?", viewer.TenantID, itemIDs).Order("id ASC").Find(&factRows).Error; err != nil {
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
		if build.item.CurrentRevision > 0 && fact.ItemRevision != build.item.CurrentRevision {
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
			TenantID: viewer.TenantID, FactID: fact.ID, CustomerID: fact.CustomerID, CustomerName: customerName,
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
	var target *SupplyChainQueryTarget
	if strings.TrimSpace(options.CustomerID) != "" || strings.TrimSpace(options.ItemID) != "" {
		target = &SupplyChainQueryTarget{CustomerID: strings.TrimSpace(options.CustomerID), ItemID: strings.TrimSpace(options.ItemID)}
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
		Coverage:          "complete",
	}
	return SupplyChainAssistantQueryResult{
		Input: input, KnowledgeFacts: facts, Coverage: "complete", Truncated: false,
	}, nil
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

// supplyChainAssistantLiveScopeGroups reports which scope group IDs still have
// a live binding chain: an enabled binding pinned at the scope's group version
// whose agent is active and whose channel account is enabled. Missing group IDs
// make dependent pairs fail closed.
func supplyChainAssistantLiveScopeGroups(ctx context.Context, database *gorm.DB, tenantID uint, authorizations []model.SupplyChainMatchScopeAuthorization) (map[string]bool, error) {
	type groupVersionKey struct {
		groupID  string
		groupVer uint
	}
	required := make(map[groupVersionKey]bool)
	for _, authorization := range authorizations {
		if strings.TrimSpace(authorization.GrantedToGroupID) == "" || authorization.GroupVersion == 0 {
			continue
		}
		required[groupVersionKey{groupID: strings.TrimSpace(authorization.GrantedToGroupID), groupVer: authorization.GroupVersion}] = true
	}
	live := make(map[string]bool, len(required))
	if len(required) == 0 || database == nil || tenantID == 0 {
		return live, nil
	}
	groupIDs := make([]string, 0, len(required))
	for key := range required {
		groupIDs = append(groupIDs, key.groupID)
	}
	var bindings []model.SupplyChainAccountBinding
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND account_group_id IN ? AND enabled = ?", tenantID, groupIDs, true).
		Find(&bindings).Error; err != nil {
		return nil, err
	}
	if len(bindings) == 0 {
		return live, nil
	}
	agentIDs := make([]uint64, 0, len(bindings))
	for _, binding := range bindings {
		agentIDs = append(agentIDs, binding.AgentID)
	}
	var agents []model.SupplyChainAgent
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND id IN ? AND status = ?", tenantID, agentIDs, model.SupplyChainStatusActive).
		Find(&agents).Error; err != nil {
		return nil, err
	}
	activeAgents := make(map[uint64]bool, len(agents))
	for _, agent := range agents {
		if agent.Version == 0 {
			continue
		}
		activeAgents[agent.ID] = true
	}
	channelAccountIDs := make([]uint, 0, len(bindings))
	for _, binding := range bindings {
		if !activeAgents[binding.AgentID] {
			continue
		}
		if parsed, err := strconv.ParseUint(strings.TrimSpace(binding.ChannelAccountID), 10, 32); err == nil && parsed > 0 {
			channelAccountIDs = append(channelAccountIDs, uint(parsed))
		}
	}
	enabledAccounts := map[uint]bool{}
	if len(channelAccountIDs) > 0 {
		var accounts []model.ChannelAccount
		if err := database.WithContext(ctx).
			Where("tenant_id = ? AND id IN ? AND status = ?", tenantID, channelAccountIDs, 1).
			Find(&accounts).Error; err != nil {
			return nil, err
		}
		for _, account := range accounts {
			enabledAccounts[account.ID] = true
		}
	}
	for _, binding := range bindings {
		if !activeAgents[binding.AgentID] {
			continue
		}
		parsed, err := strconv.ParseUint(strings.TrimSpace(binding.ChannelAccountID), 10, 32)
		if err != nil || parsed == 0 || !enabledAccounts[uint(parsed)] {
			continue
		}
		key := groupVersionKey{groupID: strings.TrimSpace(binding.AccountGroupID), groupVer: binding.AccountGroupVersion}
		if required[key] {
			live[key.groupID] = true
		}
	}
	return live, nil
}

func supplyChainAssistantCurrentRevision(items []model.SupplyChainItem, itemID string) uint {
	for _, item := range items {
		if item.ID == itemID {
			return item.CurrentRevision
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
	tokens := supplyChainAssistantKeywordTokens(query.Keyword)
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
		if err != nil && !errors.Is(err, ErrCRMCustomerForbidden) && !errors.Is(err, gorm.ErrRecordNotFound) {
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
		if !supplyChainAssistantValuesMatch(tokens, record.Name, record.Role, record.Remark, record.Tags, customer.Name, customer.ID, accountID) {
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
			var rows []model.Supplier
			if err := p.database.WithContext(ctx).Where("tenant_id = ? AND deleted_at IS NULL AND id > ?", viewer.TenantID, lastID).Order("id ASC").Limit(500).Find(&rows).Error; err != nil {
				return SupplyChainAssistantEntityResult{}, err
			}
			if len(rows) == 0 {
				break
			}
			for _, row := range rows {
				lastID = row.ID
				if len(records) >= limit {
					break
				}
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
			var remaining int64
			if err := p.database.WithContext(ctx).Model(&model.Supplier{}).Where("tenant_id = ? AND deleted_at IS NULL AND id > ?", viewer.TenantID, lastID).Count(&remaining).Error; err != nil {
				return SupplyChainAssistantEntityResult{}, err
			}
			truncated = remaining > 0
		}
	} else {
		lastID := int64(0)
		for len(records) < limit {
			var rows []model.ServiceProvider
			if err := p.database.WithContext(ctx).Where("tenant_id = ? AND deleted_at IS NULL AND id > ?", viewer.TenantID, lastID).Order("id ASC").Limit(500).Find(&rows).Error; err != nil {
				return SupplyChainAssistantEntityResult{}, err
			}
			if len(rows) == 0 {
				break
			}
			for _, row := range rows {
				lastID = row.ID
				if len(records) >= limit {
					break
				}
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
			var remaining int64
			if err := p.database.WithContext(ctx).Model(&model.ServiceProvider{}).Where("tenant_id = ? AND deleted_at IS NULL AND id > ?", viewer.TenantID, lastID).Count(&remaining).Error; err != nil {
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
