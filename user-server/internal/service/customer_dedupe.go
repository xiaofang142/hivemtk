package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/dbstate"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type DuplicateCandidate struct {
	LeftID          string   `json:"left_id"`
	RightID         string   `json:"right_id"`
	LeftName        string   `json:"left_name"`
	RightName       string   `json:"right_name"`
	LeftAccountID   string   `json:"left_account_id"`
	RightAccountID  string   `json:"right_account_id"`
	LeftCustomerID  string   `json:"left_customer_id,omitempty"`
	RightCustomerID string   `json:"right_customer_id,omitempty"`
	LeftRole        string   `json:"left_role,omitempty"`
	RightRole       string   `json:"right_role,omitempty"`
	Score           int      `json:"score"`
	Rule            string   `json:"rule"`
	Action          string   `json:"action"`
	Reason          string   `json:"reason"`
	EntityType      string   `json:"entity_type,omitempty"`
	RightEntityType string   `json:"right_entity_type,omitempty"`
	Field           string   `json:"field,omitempty"`
	Conflicts       []string `json:"conflicts"`
	CanMerge        bool     `json:"can_merge"`
	Unsupported     string   `json:"unsupported,omitempty"`
}

const (
	DedupeEntityContact         = "Contact"
	DedupeEntitySupplier        = "Supplier"
	DedupeEntityServiceProvider = "ServiceProvider"
	defaultDedupeMaxCustomers   = 5000
	defaultDedupeNameThreshold  = 85
	dedupePageSize              = 500
	dedupeCandidateLimit        = 1000
)

var (
	ErrUnsupportedDedupeEntity = errors.New("不支持该查重类型")
	ErrDedupeScanChanged       = errors.New("查重范围已变化，请重新扫描")
	ErrDedupeInvalidRequest    = errors.New("查重参数错误")
	dedupeEntityTypes          = []string{DedupeEntityContact, DedupeEntitySupplier, DedupeEntityServiceProvider}
)

type DedupeEntityScanOptions struct {
	Scope         CustomerDataScope
	EntityTypes   []string
	NameThreshold int
}

type DedupeScanOptions struct {
	MaxCustomers    int
	NameThreshold   int
	SameAccountOnly bool
	Scope           CustomerDataScope
	EntityTypes     []string
	Cursor          string
}

type DedupeScanResult struct {
	List         []DuplicateCandidate `json:"list"`
	Total        int                  `json:"total"`
	Scanned      int                  `json:"scanned"`
	VisibleTotal int64                `json:"visible_total"`
	HasMore      bool                 `json:"has_more"`
	NextCursor   string               `json:"next_cursor,omitempty"`
}

type dedupeCursor struct {
	Customers int
	Earlier   int
	Later     int
	Partial   bool
	Digest    string
}

type CustomerDedupeService struct {
	customers   repository.CustomerRepository
	scoped      repository.CRMCustomerRepository
	permission  *CustomerPermissionService
	ruleSvc     *OneIDMergeRuleService
	mergeRepo   repository.CustomerMergeRepository
	contacts    repository.ContactRepository
	suppliers   repository.SupplierRepository
	providers   repository.ServiceProviderRepository
	undoApplier MergeUndoApplier
	consentRepo *repository.ContactConsentRepository
}

func NewCustomerDedupeService() *CustomerDedupeService {
	return &CustomerDedupeService{
		customers:   repository.NewCustomerRepository(),
		scoped:      repository.NewCRMCustomerRepository(),
		permission:  NewCustomerPermissionService(),
		ruleSvc:     NewOneIDMergeRuleService(),
		mergeRepo:   repository.NewCustomerMergeRepository(),
		contacts:    repository.NewContactRepository(),
		suppliers:   repository.NewSupplierRepository(),
		providers:   repository.NewServiceProviderRepository(),
		consentRepo: repository.NewContactConsentRepository(dbstate.Get()),
	}
}

func (s *CustomerDedupeService) FindDuplicates(ctx context.Context, opts DedupeScanOptions) ([]DuplicateCandidate, error) {
	result, err := s.Scan(ctx, opts)
	if err != nil {
		return nil, err
	}
	return result.List, nil
}

func (s *CustomerDedupeService) FindEntitiesDuplicates(ctx context.Context, opts DedupeEntityScanOptions) ([]DuplicateCandidate, error) {
	if len(opts.EntityTypes) == 0 {
		opts.EntityTypes = dedupeEntityTypes
	}
	for _, kind := range opts.EntityTypes {
		if !slices.Contains(dedupeEntityTypes, kind) {
			return []DuplicateCandidate{{Action: "unsupported", EntityType: kind, Unsupported: kind, Reason: ErrUnsupportedDedupeEntity.Error()}}, nil
		}
	}
	return s.FindDuplicates(ctx, DedupeScanOptions{Scope: opts.Scope, EntityTypes: opts.EntityTypes, NameThreshold: opts.NameThreshold})
}

func (s *CustomerDedupeService) Scan(ctx context.Context, opts DedupeScanOptions) (*DedupeScanResult, error) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || opts.Scope.UserID == 0 || s.permission == nil {
		return nil, ErrCRMCustomerForbidden
	}
	if opts.MaxCustomers < 0 || opts.MaxCustomers > 50000 || opts.NameThreshold < 0 || opts.NameThreshold > 100 {
		return nil, ErrDedupeInvalidRequest
	}
	if opts.MaxCustomers == 0 {
		opts.MaxCustomers = defaultDedupeMaxCustomers
	}
	if opts.NameThreshold == 0 {
		opts.NameThreshold = defaultDedupeNameThreshold
	}
	for _, kind := range opts.EntityTypes {
		if !slices.Contains(dedupeEntityTypes, kind) {
			return nil, ErrUnsupportedDedupeEntity
		}
	}
	var cursor dedupeCursor
	if opts.Cursor != "" {
		encoded, err := base64.RawURLEncoding.DecodeString(opts.Cursor)
		if err != nil || json.Unmarshal(encoded, &cursor) != nil || cursor.Customers < 0 || cursor.Later < 0 || cursor.Earlier < 0 || cursor.Digest == "" || cursor.Customers > int(^uint(0)>>1)-opts.MaxCustomers {
			return nil, ErrDedupeInvalidRequest
		}
	}
	rules, err := s.ruleSvc.GetRules(ctx)
	if err != nil {
		return nil, err
	}
	result := &DedupeScanResult{List: []DuplicateCandidate{}}
	input := sha256.New()
	encoder := json.NewEncoder(input)
	if err := encoder.Encode([]any{tenantID, opts.Scope.UserID, opts.EntityTypes, opts.SameAccountOnly, opts.NameThreshold, rules.Version}); err != nil {
		return nil, err
	}
	digest := func() string { return base64.RawURLEncoding.EncodeToString(input.Sum(nil)) }
	resultLimit := cursor.Customers + opts.MaxCustomers
	var records []dedupeRecord
	for page := 1; result.Scanned < resultLimit; page++ {
		batch, total, err := s.permission.ListScoped(ctx, opts.Scope, repository.CustomerScopeFilter{Page: page, PageSize: dedupePageSize, ExcludeMerged: true})
		if err != nil {
			return nil, err
		}
		if (page > 1 && total != result.VisibleTotal) || (opts.Cursor != "" && int64(cursor.Customers) >= total) {
			return nil, ErrDedupeScanChanged
		}
		if page == 1 {
			if err := encoder.Encode(total); err != nil {
				return nil, err
			}
		}
		result.VisibleTotal = total
		batch = batch[:min(len(batch), resultLimit-result.Scanned)]
		batchRecords, err := s.dedupeRecords(ctx, opts, batch)
		if err != nil {
			return nil, err
		}
		for _, customer := range batch {
			resuming := result.Scanned == cursor.Customers && cursor.Digest != ""
			if resuming && !cursor.Partial && cursor.Digest != digest() {
				return nil, ErrDedupeScanChanged
			}
			current := batchRecords[customer.ID]
			if err := encoder.Encode([]any{customer.ID, customer.UpdatedAt, current}); err != nil {
				return nil, err
			}
			if resuming && cursor.Partial && (cursor.Digest != digest() || cursor.Later >= len(current) || cursor.Earlier >= len(records)+cursor.Later) {
				return nil, ErrDedupeScanChanged
			}
			if result.Scanned < cursor.Customers {
				records = append(records, current...)
				result.Scanned++
				continue
			}
			for later, record := range current {
				if later >= cursor.Later {
					for earlier := cursor.Earlier; earlier < len(records); earlier++ {
						if earlier%512 == 0 && ctx.Err() != nil {
							return nil, ctx.Err()
						}
						pair, matched := dedupeMatch(records[earlier], record, rules, opts)
						if !matched {
							continue
						}
						if len(result.List) == dedupeCandidateLimit {
							return result.finish(dedupeCursor{Customers: result.Scanned, Earlier: earlier, Later: later, Partial: true, Digest: digest()})
						}
						result.List = append(result.List, pair)
					}
					cursor.Earlier = 0
				}
				records = append(records, record)
			}
			cursor.Later = 0
			result.Scanned++
		}
		if int64(result.Scanned) == total {
			break
		}
		if len(batch) == 0 {
			return nil, ErrDedupeScanChanged
		}
	}
	if int64(result.Scanned) < result.VisibleTotal {
		return result.finish(dedupeCursor{Customers: result.Scanned, Digest: digest()})
	}
	return result.finish(dedupeCursor{})
}

func (result *DedupeScanResult) finish(cursor dedupeCursor) (*DedupeScanResult, error) {
	result.HasMore = cursor.Digest != ""
	if result.HasMore {
		raw, err := json.Marshal(cursor)
		if err != nil {
			return nil, err
		}
		result.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	result.Total = len(result.List)
	sort.SliceStable(result.List, func(i, j int) bool {
		if result.List[i].Score != result.List[j].Score {
			return result.List[i].Score > result.List[j].Score
		}
		return result.List[i].LeftID < result.List[j].LeftID
	})
	return result, nil
}

type dedupeRecord struct {
	ID, Name, AccountID, Kind, Role, CustomerID string
	Identity                                    map[string]string
	Writable                                    bool
	normalized                                  []rune
}

func (s *CustomerDedupeService) dedupeRecords(ctx context.Context, opts DedupeScanOptions, customers []*model.Customer) (map[string][]dedupeRecord, error) {
	byParent := make(map[string][]dedupeRecord, len(customers))
	parents := make(map[string]*model.Customer, len(customers))
	filters := make(map[string]repository.CRMEntityAccountFilter, len(customers))
	ids := make([]string, 0, len(customers))
	for _, customer := range customers {
		if len(opts.EntityTypes) == 0 {
			identity := customerIdentityMap(customer)
			for field, value := range identity {
				if value == "" {
					delete(identity, field)
				}
			}
			byParent[customer.ID] = []dedupeRecord{{ID: customer.ID, Name: customer.Name, AccountID: customer.SourceAccountID,
				Identity: identity, normalized: normalizeDedupeName(customer.Name), Writable: s.canMergeCustomer(ctx, opts.Scope, customer)}}
			continue
		}
		parents[customer.ID] = customer
		filters[customer.ID] = s.permission.EntityAccountFilter(opts.Scope, customer)
		ids = append(ids, customer.ID)
	}
	for _, kind := range dedupeEntityTypes {
		if !slices.Contains(opts.EntityTypes, kind) || len(ids) == 0 {
			continue
		}
		rows, err := repository.ListCRMDedupeEntities(ctx, ids, kind)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			customer := parents[row.CustomerID]
			if customer == nil {
				continue
			}
			accountID := customer.SourceAccountID
			if row.ChannelAccountID != nil {
				accountID = fmt.Sprint(*row.ChannelAccountID)
			}
			filter := filters[row.CustomerID]
			if filter.RestrictedAccounts && ((row.ChannelAccountID == nil && !filter.AllowUnassigned) || (row.ChannelAccountID != nil && !slices.Contains(filter.AccountIDs, *row.ChannelAccountID))) {
				continue
			}
			byParent[row.CustomerID] = append(byParent[row.CustomerID], dedupeRecord{Kind: kind, CustomerID: row.CustomerID,
				ID: fmt.Sprint(row.ID), Name: row.Name, AccountID: accountID, Role: row.Role,
				Identity: entityIdentityMap(row.ContactInfo), normalized: normalizeDedupeName(row.Name)})
		}
	}
	return byParent, nil
}

func dedupeAccount(scope CustomerDataScope, ref string) string {
	for _, rule := range scope.AccountRules {
		if slices.Contains(rule.SourceAccountIDs, ref) {
			return rule.AccountID
		}
	}
	return ref
}

func entityIdentityMap(contactInfo string) map[string]string {
	identities := make(map[string]string)
	var raw map[string]any
	if json.Unmarshal([]byte(contactInfo), &raw) != nil {
		return identities
	}
	for key, value := range raw {
		text, ok := value.(string)
		if !ok || text == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "phone", "mobile", "手机号", "电话":
			identities["phone"] = text
		case "email", "邮箱":
			identities["email"] = text
		case "unionid", "union_id":
			identities["unionid"] = text
		case "openid", "open_id":
			identities["openid"] = text
		case "wechat_open_id", "wechatopenid":
			identities["wechat_open_id"] = text
		case "douyin_open_id", "douyin_id":
			identities["douyin_open_id"], identities["douyin_id"] = text, text
		case "xiaohongshu_id":
			identities["xiaohongshu_id"] = text
		case "external_id", "externalid":
			identities["external_id"] = text
		}
	}
	return identities
}

func dedupeMatch(left, right dedupeRecord, rules *MergeRuleSet, opts DedupeScanOptions) (DuplicateCandidate, bool) {
	if opts.SameAccountOnly && (left.AccountID == "" || dedupeAccount(opts.Scope, left.AccountID) != dedupeAccount(opts.Scope, right.AccountID)) {
		return DuplicateCandidate{}, false
	}
	if left.Kind == right.Kind && left.ID == right.ID {
		return DuplicateCandidate{}, false
	}
	if dedupeAfter(left, right) {
		left, right = right, left
	}
	field, rule, score := dedupeIdentityMatch(rules, left.Identity, right.Identity)
	reason := "命中 OneID 规则，需人工确认"
	if score == 0 {
		score = normalizedSimilarity(left.normalized, right.normalized, opts.NameThreshold)
		if score < opts.NameThreshold {
			return DuplicateCandidate{}, false
		}
		field, rule = "name", "名称相似度"
		reason = fmt.Sprintf("名称相似度 %d ≥ 阈值 %d，需人工复核", score, opts.NameThreshold)
	}
	conflicts := []string{}
	for _, key := range []string{"phone", "email", "unionid", "douyin_open_id", "xiaohongshu_id", "external_id"} {
		if left.Identity[key] != "" && right.Identity[key] != "" && left.Identity[key] != right.Identity[key] {
			conflicts = append(conflicts, key)
		}
	}
	if left.Kind != right.Kind || left.Role != right.Role {
		conflicts = append(conflicts, "role")
		reason += "，业务角色不同，保留双方档案"
	}
	return DuplicateCandidate{LeftID: left.ID, LeftName: left.Name, LeftRole: left.Role, LeftAccountID: left.AccountID, LeftCustomerID: left.CustomerID,
		RightID: right.ID, RightName: right.Name, RightRole: right.Role, RightAccountID: right.AccountID, RightCustomerID: right.CustomerID,
		EntityType: left.Kind, RightEntityType: right.Kind, Field: field, Rule: rule, Score: score, Action: "review", Reason: reason,
		Conflicts: conflicts, CanMerge: left.Kind == "" && right.Kind == "" && left.Writable && right.Writable}, true
}

func dedupeAfter(left, right dedupeRecord) bool {
	if left.Kind != right.Kind {
		return slices.Index(dedupeEntityTypes, left.Kind) > slices.Index(dedupeEntityTypes, right.Kind)
	}
	if left.Kind != "" {
		first, _ := strconv.ParseInt(left.ID, 10, 64)
		second, _ := strconv.ParseInt(right.ID, 10, 64)
		return first > second
	}
	return left.ID > right.ID
}

func dedupeIdentityMatch(set *MergeRuleSet, left, right map[string]string) (string, string, int) {
	if len(left) == 0 || len(right) == 0 {
		return "", "", 0
	}
	for _, rules := range [][]MergeRule{set.BuiltIn, set.Custom} {
		for _, rule := range rules {
			if !rule.Enabled {
				continue
			}
			if hit, score := evaluateRule(left, right, rule); hit {
				if len(rule.Fields) == 0 {
					return rule.Field, rule.Name, score
				}
				if rule.Op == "" {
					rule.Op = "eq"
				}
				for _, field := range rule.Fields {
					if ruleScore(left[field], right[field], rule.Op) == score {
						return field, rule.Name, score
					}
				}
			}
		}
	}
	return "", "", 0
}

func NameSimilarityScore(a, b string) int {
	return normalizedSimilarity(normalizeDedupeName(a), normalizeDedupeName(b), 0)
}

func normalizeDedupeName(name string) []rune {
	return []rune(strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_', '.', ',', '(', ')':
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(name))))
}

func normalizedSimilarity(left, right []rune, threshold int) int {
	if len(left) == 0 || len(right) == 0 {
		return 0
	}
	length := max(len(left), len(right))
	maxDistance := length * (100 - threshold) / 100
	if length-min(len(left), len(right)) > maxDistance {
		return 0
	}
	for len(left) > 0 && len(right) > 0 && left[0] == right[0] {
		left, right = left[1:], right[1:]
	}
	if maxDistance == 0 && (len(left) != 0 || len(right) != 0) {
		return 0
	}
	for len(left) > 0 && len(right) > 0 && left[len(left)-1] == right[len(right)-1] {
		left, right = left[:len(left)-1], right[:len(right)-1]
	}
	previous := make([]int, len(right)+1)
	for j := range previous {
		previous[j] = j
	}
	for i, a := range left {
		diagonal, lowest := previous[0], i+1
		previous[0] = lowest
		for j, b := range right {
			cost := 0
			if a != b {
				cost = 1
			}
			diagonal, previous[j+1] = previous[j+1], min(min(previous[j]+1, previous[j+1]+1), diagonal+cost)
			lowest = min(lowest, previous[j+1])
		}
		if lowest > maxDistance {
			return 0
		}
	}
	return (length - previous[len(right)]) * 100 / length
}
