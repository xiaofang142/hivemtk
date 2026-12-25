package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var (
	ErrSupplyChainQueryScopeInvalid     = errors.New("supply-chain query repository scope invalid")
	ErrSupplyChainQueryDataInvalid      = errors.New("supply-chain query data invalid")
	ErrSupplyChainQueryProofUnavailable = errors.New("supply-chain query proof unavailable")
	ErrSupplyChainQueryProofInvalid     = errors.New("supply-chain query proof invalid")
)

type SupplyChainQueryDataRequest struct {
	ViewerUserID             uint
	AccountIDs               []string
	AccountID                string
	CustomerID               string
	ItemID                   string
	Role                     string
	Status                   string
	MessageID                string
	IncludeHistorical        bool
	IncludeMatchCounterparts bool
}

type SupplyChainQueryTenantProof struct {
	TenantID uint
	Current  bool
}

type SupplyChainQueryAccountProof struct {
	TenantID     uint
	ViewerUserID uint
	AccountID    string
	Current      bool
	Allowed      bool
}

type SupplyChainQueryCustomerProof struct {
	TenantID     uint
	ViewerUserID uint
	CustomerID   string
	Current      bool
	Allowed      bool
}

type SupplyChainQuerySourceProof struct {
	TenantID     uint
	ViewerUserID uint
	AccountID    string
	SessionID    string
	MessageID    string
	AuthorID     string
	Current      bool
	Allowed      bool
}

type SupplyChainQueryProofSet struct {
	Tenant    SupplyChainQueryTenantProof
	Accounts  []SupplyChainQueryAccountProof
	Customers []SupplyChainQueryCustomerProof
	Sources   []SupplyChainQuerySourceProof
}

type SupplyChainQuerySourceReference struct {
	AccountID string
	SessionID string
	MessageID string
	AuthorID  string
}

type SupplyChainQueryProofRequest struct {
	TenantID     uint
	ViewerUserID uint
	AccountIDs   []string
	CustomerIDs  []string
	Sources      []SupplyChainQuerySourceReference
}

type SupplyChainQueryProofProvider interface {
	LoadSupplyChainQueryProofs(context.Context, SupplyChainQueryProofRequest) (SupplyChainQueryProofSet, error)
}

type SupplyChainQueryDataEvidence struct {
	EvidenceID        string
	SourceType        string
	SourceAccountID   string
	SourceAccountName string
	SessionID         string
	MessageID         string
	AuthorID          string
	AuthorName        string
	SupportedField    string
	OccurredAt        *time.Time
	Excerpt           string
}

type SupplyChainQueryDataItem struct {
	ItemID              string
	CustomerID          string
	CustomerName        string
	Role                string
	SourceAccountID     string
	SourceAccountName   string
	Title               string
	ProductServiceType  string
	Specification       string
	Price               string
	PriceMin            string
	PriceMax            string
	Currency            string
	Unit                string
	Location            string
	ValidFrom           *time.Time
	ValidUntil          *time.Time
	Historical          bool
	Status              string
	CurrentRevision     uint
	SubstantiveRevision uint
	ContextOnly         bool
	Evidence            []SupplyChainQueryDataEvidence
}

func (item SupplyChainQueryDataItem) GetSupplyChainItemRevisionPointers() (uint, uint) {
	return item.CurrentRevision, item.SubstantiveRevision
}

type SupplyChainQueryDataPair struct {
	PairID       string
	BuyerItemID  string
	SellerItemID string
}

type SupplyChainQueryDataTask struct {
	TenantID uint
	Status   string
}

type SupplyChainQueryData struct {
	TenantID uint
	Items    []SupplyChainQueryDataItem
	Pairs    []SupplyChainQueryDataPair
	Task     SupplyChainQueryDataTask
	Proofs   SupplyChainQueryProofSet
}

type SupplyChainQueryDataProvider struct {
	database      *gorm.DB
	proofProvider SupplyChainQueryProofProvider
}

func NewSupplyChainQueryDataProviderWithDB(database *gorm.DB, proofProvider SupplyChainQueryProofProvider) *SupplyChainQueryDataProvider {
	return &SupplyChainQueryDataProvider{database: database, proofProvider: proofProvider}
}

func (provider *SupplyChainQueryDataProvider) LoadSupplyChainQueryData(ctx context.Context, tenantID uint, request SupplyChainQueryDataRequest) (*SupplyChainQueryData, error) {
	if !validSupplyChainQueryDataScope(provider, ctx, tenantID, request) {
		return nil, ErrSupplyChainQueryScopeInvalid
	}
	if provider.proofProvider == nil {
		return nil, ErrSupplyChainQueryProofUnavailable
	}
	role := strings.TrimSpace(request.Role)
	status := strings.TrimSpace(request.Status)
	if (role != "" && role != model.SupplyChainRoleBuyer && role != model.SupplyChainRoleSeller) || (status != "" && !validSupplyChainQueryItemStatus(status)) {
		return nil, ErrSupplyChainQueryDataInvalid
	}
	accountID := strings.TrimSpace(request.AccountID)
	accountAliases := []string(nil)
	if accountID != "" {
		resolvedAliases, aliasErr := provider.resolveSupplyChainQueryAccountAliases(ctx, tenantID, accountID)
		if aliasErr != nil {
			return nil, aliasErr
		}
		accountAliases = resolvedAliases
	}
	customerID := strings.TrimSpace(request.CustomerID)
	itemID := strings.TrimSpace(request.ItemID)
	items, err := provider.loadSupplyChainQueryItems(ctx, tenantID, request.AccountIDs, role, status, accountAliases, customerID, itemID, request.IncludeHistorical)
	if err != nil {
		return nil, err
	}
	if request.IncludeMatchCounterparts || role != "" || status != "" {
		items, err = provider.appendSupplyChainQueryMatchCounterpartItems(ctx, tenantID, request.AccountIDs, items, request.IncludeHistorical)
		if err != nil {
			return nil, err
		}
	}
	itemMap := make(map[string]SupplyChainQueryDataItem, len(items))
	for index := range items {
		itemMap[items[index].ItemID] = items[index]
	}
	if err := provider.attachSupplyChainQueryRevisionDetails(ctx, tenantID, items); err != nil {
		return nil, err
	}
	items, err = provider.attachSupplyChainQueryCustomerNames(ctx, tenantID, items)
	if err != nil {
		return nil, err
	}
	if err := provider.attachSupplyChainQueryEvidence(ctx, tenantID, items); err != nil {
		return nil, err
	}
	if err := provider.attachSupplyChainQueryEvidenceLabels(ctx, tenantID, items); err != nil {
		return nil, err
	}
	if err := provider.attachSupplyChainQueryAccountNames(ctx, tenantID, items); err != nil {
		return nil, err
	}
	for index := range items {
		itemMap[items[index].ItemID] = items[index]
	}
	pairs, err := provider.loadSupplyChainQueryPairs(ctx, tenantID, items, itemMap)
	if err != nil {
		return nil, err
	}
	task, err := provider.loadSupplyChainQueryTask(ctx, tenantID, request, accountAliases)
	if err != nil {
		return nil, err
	}
	proofRequest := buildSupplyChainQueryProofRequest(tenantID, request.ViewerUserID, items)
	proofCustomerID := customerID
	if customerID != "" {
		if resolved, resolveErr := resolveSupplyChainCustomerByIDLookup(ctx, provider.database, tenantID, customerID); resolveErr == nil && resolved != nil {
			proofCustomerID = resolved.ID
		}
	}
	if proofCustomerID != "" {
		found := false
		for _, existingCustomerID := range proofRequest.CustomerIDs {
			if existingCustomerID == proofCustomerID {
				found = true
				break
			}
		}
		if !found {
			proofRequest.CustomerIDs = append(proofRequest.CustomerIDs, proofCustomerID)
			sort.Strings(proofRequest.CustomerIDs)
		}
	}
	proofs, err := provider.proofProvider.LoadSupplyChainQueryProofs(ctx, proofRequest)
	if err != nil {
		return nil, errors.Join(ErrSupplyChainQueryProofUnavailable, err)
	}
	if err := validateSupplyChainQueryProofs(tenantID, request.ViewerUserID, proofs); err != nil {
		return nil, err
	}
	return &SupplyChainQueryData{
		TenantID: tenantID, Items: items, Pairs: pairs, Task: task, Proofs: proofs,
	}, nil
}

func validSupplyChainQueryDataScope(provider *SupplyChainQueryDataProvider, ctx context.Context, tenantID uint, request SupplyChainQueryDataRequest) bool {
	if provider == nil || provider.database == nil || ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 || request.ViewerUserID == 0 {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID != 0 && contextTenantID == tenantID
}

func validSupplyChainQueryItemStatus(status string) bool {
	switch status {
	case "review_required", "active", "paused", "fulfilled", "withdrawn", "expired", "archived":
		return true
	default:
		return false
	}
}

func (provider *SupplyChainQueryDataProvider) ResolveQueryCustomerID(ctx context.Context, tenantID uint, customerID string) (string, error) {
	customerID = strings.TrimSpace(customerID)
	if customerID == "" || provider == nil || provider.database == nil {
		return customerID, nil
	}
	customer, err := resolveSupplyChainCustomerByIDLookup(ctx, provider.database, tenantID, customerID)
	if err == nil && customer != nil {
		return customer.ID, nil
	}
	if err != nil {
		if errors.Is(err, ErrSupplyChainCustomerDeleted) || errors.Is(err, ErrSupplyChainCustomerResolutionInvalid) {
			return "", errors.Join(ErrSupplyChainQueryDataInvalid, err)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) && !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) {
			return "", err
		}
	}
	var items []model.SupplyChainItem
	if err := provider.database.WithContext(ctx).
		Where("tenant_id = ? AND customer_id = ?", tenantID, customerID).
		Order("id ASC").Limit(20).Find(&items).Error; err != nil {
		return "", err
	}
	for _, item := range items {
		resolved, resolveErr := resolveSupplyChainCustomerForItem(ctx, provider.database, tenantID, item.ID, item.CustomerID, item.SourceAccountID)
		if resolveErr == nil && resolved != nil {
			return resolved.ID, nil
		}
		if resolveErr != nil {
			if errors.Is(resolveErr, ErrSupplyChainCustomerDeleted) || errors.Is(resolveErr, ErrSupplyChainCustomerResolutionInvalid) {
				return "", errors.Join(ErrSupplyChainQueryDataInvalid, resolveErr)
			}
			if !errors.Is(resolveErr, ErrSupplyChainNotificationDetailForbidden) && !errors.Is(resolveErr, gorm.ErrRecordNotFound) {
				return "", resolveErr
			}
		}
	}
	return customerID, nil
}

func (provider *SupplyChainQueryDataProvider) resolveSupplyChainQueryAccountAliases(ctx context.Context, tenantID uint, accountID string) ([]string, error) {
	accountID = strings.TrimSpace(accountID)
	aliases := []string{accountID}
	if provider == nil || provider.database == nil || tenantID == 0 || accountID == "" {
		return aliases, nil
	}
	boundCtx := context.WithValue(ctx, txContextKey{}, provider.database.WithContext(ctx))
	accountRepository := NewChannelAccountRepositoryWithDB(provider.database)
	var account *model.ChannelAccount
	if parsed, parseErr := strconv.ParseUint(accountID, 10, strconv.IntSize); parseErr == nil && parsed > 0 && strconv.FormatUint(parsed, 10) == accountID {
		accounts, err := accountRepository.GetByIDs(boundCtx, tenantID, []uint{uint(parsed)})
		if err != nil {
			return nil, err
		}
		if len(accounts) != 1 || accounts[0].TenantID != tenantID || accounts[0].ID != uint(parsed) {
			return aliases, nil
		}
		account = &accounts[0]
	} else {
		loaded, err := accountRepository.GetByIdentifyCode(boundCtx, accountID)
		if errors.Is(err, ErrAmbiguousIdentifyCode) {
			return aliases, nil
		}
		if err != nil {
			return nil, err
		}
		if loaded == nil || loaded.TenantID != tenantID {
			return aliases, nil
		}
		account = loaded
	}
	reader, ok := accountRepository.(CRMAccountReferenceReader)
	if !ok {
		return aliases, nil
	}
	references, err := reader.GetCRMSourceReferences(boundCtx, tenantID, []uint{account.ID})
	if err != nil {
		return nil, err
	}
	for _, reference := range references[account.ID] {
		reference = strings.TrimSpace(reference)
		if reference != "" {
			aliases = append(aliases, reference)
		}
	}
	return uniqueSupplyChainQueryStrings(aliases), nil
}

func supplyChainQueryCustomerStoredAliases(ctx context.Context, database *gorm.DB, tenantID uint, customerIDs []string) ([]string, error) {
	ids := uniqueSupplyChainQueryStrings(customerIDs)
	if database == nil || tenantID == 0 || len(ids) == 0 {
		return nil, nil
	}
	var customers []model.Customer
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id IN ?", tenantID, ids).Find(&customers).Error; err != nil {
		return nil, err
	}
	aliases := make([]string, 0, len(customers))
	for _, customer := range customers {
		platform := strings.TrimSpace(customer.SourceChannel)
		accountID := strings.TrimSpace(customer.SourceAccountID)
		conversationID := strings.TrimSpace(customer.SourceConversationID)
		messageID := strings.TrimSpace(customer.SourceMessageID)
		if platform == "" || accountID == "" || conversationID == "" || messageID == "" {
			continue
		}
		var hub model.MessageHub
		err := database.WithContext(ctx).
			Scopes(sourceChannelMessageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND msg_id = ?", tenantID, accountID, conversationID, messageID).
			Take(&hub).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if senderID := strings.TrimSpace(hub.SenderID); senderID != "" {
			aliases = append(aliases, senderID)
		}
	}
	return uniqueSupplyChainQueryStrings(aliases), nil
}

func (provider *SupplyChainQueryDataProvider) loadSupplyChainQueryItems(
	ctx context.Context,
	tenantID uint,
	accountIDs []string,
	role string,
	status string,
	accountAliases []string,
	customerID string,
	itemID string,
	includeHistorical bool,
) ([]SupplyChainQueryDataItem, error) {
	scopedAccounts := uniqueSupplyChainQueryStrings(accountIDs)
	if len(scopedAccounts) == 0 {
		return []SupplyChainQueryDataItem{}, nil
	}
	query := provider.database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ?", tenantID).
		Where("source_account_id IN ?", scopedAccounts)
	if role != "" {
		query = query.Where("role = ?", role)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if len(accountAliases) > 0 {
		query = query.Where("source_account_id IN ?", accountAliases)
	}
	if customerID != "" {
		customerIDs := []string{customerID}
		customer, err := resolveSupplyChainCustomerByIDLookup(ctx, provider.database, tenantID, customerID)
		if err == nil && customer != nil {
			originIDs, originErr := supplyChainCustomerOriginIDs(ctx, provider.database, tenantID, customer.ID)
			if originErr != nil {
				return nil, originErr
			}
			customerIDs = append(customerIDs, customer.ID)
			customerIDs = append(customerIDs, originIDs...)
			unifiedID := strings.TrimSpace(customer.UnifiedID)
			if unifiedID != "" {
				customerIDs = append(customerIDs, unifiedID)
				if index := strings.Index(unifiedID, ":"); index >= 0 && index+1 < len(unifiedID) {
					customerIDs = append(customerIDs, unifiedID[index+1:])
				}
			}
			storedAliases, aliasErr := supplyChainQueryCustomerStoredAliases(ctx, provider.database, tenantID, append([]string{customer.ID}, originIDs...))
			if aliasErr != nil {
				return nil, aliasErr
			}
			customerIDs = append(customerIDs, storedAliases...)
		} else if err != nil {
			if errors.Is(err, ErrSupplyChainCustomerDeleted) {
				return []SupplyChainQueryDataItem{}, nil
			}
			if errors.Is(err, ErrSupplyChainCustomerResolutionInvalid) {
				return nil, errors.Join(ErrSupplyChainQueryDataInvalid, err)
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) && !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) {
				return nil, err
			}
		}
		query = query.Where("customer_id IN ?", uniqueSupplyChainQueryStrings(customerIDs))
	}
	if itemID != "" {
		query = query.Where("id = ?", itemID)
	}
	var rows []model.SupplyChainItem
	if err := query.Order("customer_id ASC").Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	items := make([]SupplyChainQueryDataItem, 0, len(rows))
	for _, row := range rows {
		historical := supplyChainQueryItemHistorical(row, now)
		if historical && !includeHistorical {
			continue
		}
		items = append(items, SupplyChainQueryDataItem{
			ItemID: row.ID, CustomerID: row.CustomerID, Role: row.Role, SourceAccountID: row.SourceAccountID,
			Location: "", ValidFrom: row.ValidFrom, ValidUntil: row.ValidUntil,
			Historical: historical, Status: row.Status, CurrentRevision: row.CurrentRevision,
			SubstantiveRevision: row.SubstantiveRevision,
			Evidence:            []SupplyChainQueryDataEvidence{},
		})
	}
	return items, nil
}

func supplyChainQueryItemHistorical(item model.SupplyChainItem, now time.Time) bool {
	switch item.Status {
	case "review_required", model.SupplyChainStatusActive, "paused":
	default:
		return true
	}
	if item.ValidUntil != nil && !now.Before(*item.ValidUntil) {
		return true
	}
	if item.ValidFrom != nil && now.Before(*item.ValidFrom) {
		return true
	}
	return false
}

func (provider *SupplyChainQueryDataProvider) appendSupplyChainQueryMatchCounterpartItems(
	ctx context.Context,
	tenantID uint,
	accountIDs []string,
	items []SupplyChainQueryDataItem,
	includeHistorical bool,
) ([]SupplyChainQueryDataItem, error) {
	if len(items) == 0 {
		return items, nil
	}
	scopedAccounts := uniqueSupplyChainQueryStrings(accountIDs)
	if len(scopedAccounts) == 0 {
		return items, nil
	}
	existing := make(map[string]bool, len(items))
	itemIDs := make([]string, 0, len(items))
	for _, item := range items {
		existing[item.ItemID] = true
		itemIDs = append(itemIDs, item.ItemID)
	}
	var pairs []model.SupplyChainMatchPair
	if err := provider.database.WithContext(ctx).
		Where("tenant_id = ? AND invalidated_at IS NULL AND status IN ?", tenantID, []string{"notified", "accepted"}).
		Where("(buyer_item_id IN ? OR seller_item_id IN ?)", itemIDs, itemIDs).
		Order("id ASC").
		Find(&pairs).Error; err != nil {
		return nil, err
	}
	neededIDs := make([]string, 0)
	for _, pair := range pairs {
		for _, itemID := range []string{pair.BuyerItemID, pair.SellerItemID} {
			itemID = strings.TrimSpace(itemID)
			if itemID != "" && !existing[itemID] {
				existing[itemID] = true
				neededIDs = append(neededIDs, itemID)
			}
		}
	}
	if len(neededIDs) == 0 {
		return items, nil
	}
	var rows []model.SupplyChainItem
	if err := provider.database.WithContext(ctx).
		Where("tenant_id = ? AND id IN ? AND source_account_id IN ?", tenantID, neededIDs, scopedAccounts).
		Order("customer_id ASC").Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	for _, row := range rows {
		historical := supplyChainQueryItemHistorical(row, now)
		if historical && !includeHistorical {
			continue
		}
		items = append(items, SupplyChainQueryDataItem{
			ItemID: row.ID, CustomerID: row.CustomerID, Role: row.Role, SourceAccountID: row.SourceAccountID,
			Location: "", ValidFrom: row.ValidFrom, ValidUntil: row.ValidUntil,
			Historical: historical, Status: row.Status, CurrentRevision: row.CurrentRevision,
			SubstantiveRevision: row.SubstantiveRevision, ContextOnly: true,
			Evidence: []SupplyChainQueryDataEvidence{},
		})
	}
	return items, nil
}

func (provider *SupplyChainQueryDataProvider) attachSupplyChainQueryRevisionDetails(ctx context.Context, tenantID uint, items []SupplyChainQueryDataItem) error {
	if len(items) == 0 {
		return nil
	}
	itemIDs := make([]string, 0, len(items))
	for _, item := range items {
		itemIDs = append(itemIDs, item.ItemID)
	}
	var revisions []model.SupplyChainItemRevision
	if err := provider.database.WithContext(ctx).
		Where("tenant_id = ? AND item_id IN ?", tenantID, itemIDs).
		Order("item_id ASC").Order("revision DESC").
		Find(&revisions).Error; err != nil {
		return err
	}
	selected := make(map[string]model.SupplyChainItemRevision, len(items))
	for _, revision := range revisions {
		item, exists := itemMapByID(items, revision.ItemID)
		if !exists || revision.Revision != SupplyChainVisibleRevision(item.CurrentRevision, item.SubstantiveRevision) {
			continue
		}
		selected[revision.ItemID] = revision
	}
	for index := range items {
		revision, exists := selected[items[index].ItemID]
		if !exists {
			continue
		}
		items[index].Title = revision.Title
		items[index].ProductServiceType = strings.TrimSpace(revision.ProductServiceType)
		items[index].Specification = supplyChainQuerySpecificationText(revision)
		items[index].Price = supplyChainQueryPriceText(revision.PriceJSON)
		items[index].PriceMin, items[index].PriceMax, items[index].Currency, items[index].Unit = supplyChainQueryPriceDetails(revision.PriceJSON)
		items[index].Location = supplyChainQueryLocationText(revision.LocationRemoteJSON)
	}
	return nil
}

func supplyChainQueryLocationText(rawJSON string) string {
	raw := strings.TrimSpace(rawJSON)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	var decoded map[string]any
	if json.Unmarshal([]byte(raw), &decoded) != nil {
		return raw
	}
	if location, ok := decoded["location"].(string); ok && strings.TrimSpace(location) != "" {
		return strings.TrimSpace(location)
	}
	return supplyChainProjectionFlattenJSON(decoded)
}

func itemMapByID(items []SupplyChainQueryDataItem, itemID string) (SupplyChainQueryDataItem, bool) {
	for _, item := range items {
		if item.ItemID == itemID {
			return item, true
		}
	}
	return SupplyChainQueryDataItem{}, false
}

func supplyChainQuerySpecificationText(revision model.SupplyChainItemRevision) string {
	raw := strings.TrimSpace(revision.SpecificationsJSON)
	if raw != "" && raw != "{}" && raw != "null" {
		var decoded map[string]any
		if json.Unmarshal([]byte(raw), &decoded) == nil {
			if value, ok := decoded["raw"].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
		return raw
	}
	if strings.TrimSpace(revision.ProductServiceType) != "" {
		return strings.TrimSpace(revision.ProductServiceType)
	}
	return strings.TrimSpace(revision.Description)
}

func supplyChainQueryPriceText(rawJSON string) string {
	raw := strings.TrimSpace(rawJSON)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	var decoded map[string]any
	if json.Unmarshal([]byte(raw), &decoded) == nil {
		if value, ok := decoded["raw"].(string); ok {
			return strings.TrimSpace(value)
		}
	}
	return raw
}

func supplyChainQueryPriceDetails(rawJSON string) (string, string, string, string) {
	var fields map[string]any
	decoder := json.NewDecoder(strings.NewReader(rawJSON))
	decoder.UseNumber()
	if decoder.Decode(&fields) != nil {
		return "", "", "", ""
	}
	minimum := supplyChainQueryJSONScalar(fields["min_amount"])
	maximum := supplyChainQueryJSONScalar(fields["max_amount"])
	if amount := supplyChainQueryJSONScalar(fields["amount"]); amount != "" {
		if minimum == "" {
			minimum = amount
		}
		if maximum == "" {
			maximum = amount
		}
	}
	return minimum, maximum, supplyChainQueryJSONScalar(fields["currency"]), supplyChainQueryJSONScalar(fields["unit"])
}

func supplyChainQueryJSONScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

func (provider *SupplyChainQueryDataProvider) attachSupplyChainQueryCustomerNames(ctx context.Context, tenantID uint, items []SupplyChainQueryDataItem) ([]SupplyChainQueryDataItem, error) {
	customerIDs := uniqueSupplyChainQueryStrings(func() []string {
		values := make([]string, 0, len(items))
		for _, item := range items {
			values = append(values, item.CustomerID)
		}
		return values
	}())
	var customers []model.Customer
	if len(customerIDs) > 0 {
		if err := provider.database.WithContext(ctx).
			Where("tenant_id = ? AND id IN ?", tenantID, customerIDs).
			Find(&customers).Error; err != nil {
			return nil, err
		}
	}
	names := make(map[string]string, len(customers))
	for _, customer := range customers {
		names[customer.ID] = customer.Name
	}
	result := make([]SupplyChainQueryDataItem, 0, len(items))
	for _, item := range items {
		name := names[item.CustomerID]
		if strings.TrimSpace(item.CustomerID) != "" {
			customer, err := resolveSupplyChainCustomerForItem(ctx, provider.database, tenantID, item.ItemID, item.CustomerID, item.SourceAccountID)
			if err == nil && customer != nil {
				item.CustomerID = customer.ID
				name = customer.Name
			} else if err != nil {
				if errors.Is(err, ErrSupplyChainCustomerDeleted) || errors.Is(err, ErrSupplyChainCustomerResolutionInvalid) {
					continue
				}
				if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) && !errors.Is(err, gorm.ErrRecordNotFound) {
					return nil, err
				}
			}
		}
		item.CustomerName = name
		result = append(result, item)
	}
	return result, nil
}

func (provider *SupplyChainQueryDataProvider) attachSupplyChainQueryEvidence(ctx context.Context, tenantID uint, items []SupplyChainQueryDataItem) error {
	if len(items) == 0 {
		return nil
	}
	indexByID := make(map[string]int, len(items))
	itemIDs := make([]string, 0, len(items))
	for index, item := range items {
		indexByID[item.ItemID] = index
		itemIDs = append(itemIDs, item.ItemID)
	}
	var rows []model.SupplyChainItemEvidence
	if err := provider.database.WithContext(ctx).
		Where("tenant_id = ? AND item_id IN ?", tenantID, itemIDs).
		Order("item_id ASC").Order("item_revision ASC").Order("occurred_at ASC").Order("id ASC").
		Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		index, exists := indexByID[row.ItemID]
		if !exists {
			continue
		}
		item := items[index]
		if item.CurrentRevision > 0 && row.ItemRevision > item.CurrentRevision {
			continue
		}
		evidence, ok := supplyChainQueryDataEvidenceFromRow(item, row)
		if !ok {
			continue
		}
		items[index].Evidence = append(items[index].Evidence, evidence)
	}
	return nil
}

func (provider *SupplyChainQueryDataProvider) attachSupplyChainQueryEvidenceLabels(ctx context.Context, tenantID uint, items []SupplyChainQueryDataItem) error {
	if len(items) == 0 || provider == nil || provider.database == nil || !provider.database.Migrator().HasTable(&model.MessageHub{}) {
		return nil
	}
	hubIDs := make([]uint64, 0)
	seen := make(map[uint64]struct{})
	for _, item := range items {
		for _, evidence := range item.Evidence {
			if strings.TrimSpace(evidence.SourceType) != "system_message" {
				continue
			}
			parsed, err := strconv.ParseUint(strings.TrimSpace(evidence.MessageID), 10, 64)
			if err != nil || parsed == 0 {
				continue
			}
			if _, exists := seen[parsed]; exists {
				continue
			}
			seen[parsed] = struct{}{}
			hubIDs = append(hubIDs, parsed)
		}
	}
	if len(hubIDs) == 0 {
		return nil
	}
	var hubs []model.MessageHub
	if err := provider.database.WithContext(ctx).
		Where("tenant_id = ? AND id IN ?", tenantID, hubIDs).
		Find(&hubs).Error; err != nil {
		return err
	}
	hubsByID := make(map[uint64]model.MessageHub, len(hubs))
	for _, hub := range hubs {
		if hub.TenantID == tenantID && hub.ID != 0 {
			hubsByID[uint64(hub.ID)] = hub
		}
	}
	for itemIndex := range items {
		for evidenceIndex := range items[itemIndex].Evidence {
			evidence := &items[itemIndex].Evidence[evidenceIndex]
			if strings.TrimSpace(evidence.SourceType) != "system_message" {
				continue
			}
			parsed, err := strconv.ParseUint(strings.TrimSpace(evidence.MessageID), 10, 64)
			if err != nil {
				continue
			}
			hub, exists := hubsByID[parsed]
			if !exists {
				continue
			}
			if name := strings.TrimSpace(hub.SenderName); name != "" {
				evidence.AuthorName = name
			}
			if evidence.OccurredAt == nil {
				if hub.OccurredAt != nil {
					occurred := *hub.OccurredAt
					evidence.OccurredAt = &occurred
				} else if !hub.CreatedAt.IsZero() {
					occurred := hub.CreatedAt
					evidence.OccurredAt = &occurred
				}
			}
		}
	}
	return nil
}

func (provider *SupplyChainQueryDataProvider) attachSupplyChainQueryAccountNames(ctx context.Context, tenantID uint, items []SupplyChainQueryDataItem) error {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	accountIDs := make([]uint, 0)
	for _, item := range items {
		ids := []string{item.SourceAccountID}
		for _, evidence := range item.Evidence {
			ids = append(ids, evidence.SourceAccountID)
		}
		for _, accountID := range ids {
			accountID = strings.TrimSpace(accountID)
			if accountID == "" {
				continue
			}
			if _, exists := seen[accountID]; exists {
				continue
			}
			seen[accountID] = struct{}{}
			parsed, err := strconv.ParseUint(accountID, 10, 32)
			if err == nil && parsed > 0 {
				accountIDs = append(accountIDs, uint(parsed))
			}
		}
	}
	names := make(map[string]string, len(accountIDs))
	if len(accountIDs) > 0 {
		var accounts []model.ChannelAccount
		if err := provider.database.WithContext(ctx).
			Where("tenant_id = ? AND id IN ?", tenantID, accountIDs).
			Find(&accounts).Error; err != nil {
			return err
		}
		for _, account := range accounts {
			if account.TenantID != tenantID || account.ID == 0 {
				continue
			}
			if name := strings.TrimSpace(account.Name); name != "" {
				names[strconv.FormatUint(uint64(account.ID), 10)] = name
			}
		}
	}
	for index := range items {
		items[index].SourceAccountName = names[strings.TrimSpace(items[index].SourceAccountID)]
		for evidenceIndex := range items[index].Evidence {
			evidenceID := strings.TrimSpace(items[index].Evidence[evidenceIndex].SourceAccountID)
			items[index].Evidence[evidenceIndex].SourceAccountName = names[evidenceID]
		}
	}
	return nil
}

func supplyChainQueryDataEvidenceFromRow(item SupplyChainQueryDataItem, row model.SupplyChainItemEvidence) (SupplyChainQueryDataEvidence, bool) {
	sourceType := strings.TrimSpace(row.SourceType)
	quote := strings.TrimSpace(row.QuoteReference)
	switch sourceType {
	case "manual":
		if row.SystemMessageID != 0 || strings.TrimSpace(row.ExternalEventID) != "" {
			return SupplyChainQueryDataEvidence{}, false
		}
		channelAccountID := strings.TrimSpace(row.ChannelAccountID)
		if channelAccountID != "" && channelAccountID != strings.TrimSpace(item.SourceAccountID) {
			return SupplyChainQueryDataEvidence{}, false
		}
		if channelAccountID == "" {
			channelAccountID = strings.TrimSpace(item.SourceAccountID)
		}
		authorID := strings.TrimSpace(row.AuthorID)
		if authorID == "" {
			authorID = "manual"
		}
		if channelAccountID == "" {
			return SupplyChainQueryDataEvidence{}, false
		}
		if quote == "" {
			quote = "人工录入，无系统消息"
		}
		return SupplyChainQueryDataEvidence{
			EvidenceID: strings.TrimSpace(row.ID), SourceType: "manual",
			SourceAccountID: channelAccountID, SessionID: "manual",
			MessageID: "manual:" + strings.TrimSpace(row.ID), AuthorID: authorID,
			SupportedField: strings.TrimSpace(row.SupportedField), OccurredAt: supplyChainQueryEvidenceOccurredAt(row), Excerpt: quote,
		}, true
	case "system_message":
		if row.SystemMessageID == 0 {
			return SupplyChainQueryDataEvidence{}, false
		}
		sourceAccountID := strings.TrimSpace(row.ChannelAccountID)
		sessionID := strings.TrimSpace(row.ConversationID)
		authorID := strings.TrimSpace(row.AuthorID)
		if sourceAccountID == "" || sessionID == "" || authorID == "" {
			return SupplyChainQueryDataEvidence{}, false
		}
		return SupplyChainQueryDataEvidence{
			EvidenceID: strings.TrimSpace(row.ID), SourceType: "system_message",
			SourceAccountID: sourceAccountID, SessionID: sessionID,
			MessageID: strconv.FormatUint(row.SystemMessageID, 10), AuthorID: authorID,
			SupportedField: strings.TrimSpace(row.SupportedField), OccurredAt: supplyChainQueryEvidenceOccurredAt(row), Excerpt: quote,
		}, true
	case "external_event":
		sourceAccountID := strings.TrimSpace(row.ChannelAccountID)
		sessionID := strings.TrimSpace(row.ConversationID)
		authorID := strings.TrimSpace(row.AuthorID)
		messageID := strings.TrimSpace(row.ExternalEventID)
		if sourceAccountID == "" || sessionID == "" || authorID == "" || messageID == "" {
			return SupplyChainQueryDataEvidence{}, false
		}
		return SupplyChainQueryDataEvidence{
			EvidenceID: strings.TrimSpace(row.ID), SourceType: "external_event",
			SourceAccountID: sourceAccountID, SessionID: sessionID,
			MessageID: messageID, AuthorID: authorID,
			SupportedField: strings.TrimSpace(row.SupportedField), OccurredAt: supplyChainQueryEvidenceOccurredAt(row), Excerpt: quote,
		}, true
	default:
		return SupplyChainQueryDataEvidence{}, false
	}
}

func supplyChainQueryEvidenceOccurredAt(row model.SupplyChainItemEvidence) *time.Time {
	if row.OccurredAt.IsZero() {
		return nil
	}
	occurred := row.OccurredAt
	return &occurred
}

func (provider *SupplyChainQueryDataProvider) loadSupplyChainQueryPairs(
	ctx context.Context,
	tenantID uint,
	items []SupplyChainQueryDataItem,
	itemMap map[string]SupplyChainQueryDataItem,
) ([]SupplyChainQueryDataPair, error) {
	if len(items) == 0 {
		return []SupplyChainQueryDataPair{}, nil
	}
	itemIDs := make([]string, 0, len(items))
	for _, item := range items {
		itemIDs = append(itemIDs, item.ItemID)
	}
	var rows []model.SupplyChainMatchPair
	if err := provider.database.WithContext(ctx).
		Where("tenant_id = ? AND buyer_item_id IN ? AND seller_item_id IN ?", tenantID, itemIDs, itemIDs).
		Where("invalidated_at IS NULL AND status IN ?", []string{"notified", "accepted"}).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	scopeVersions := supplyChainPairScopeVersions(rows)
	liveGroups := map[string]bool{}
	if len(scopeVersions) > 0 {
		var authorizations []model.SupplyChainMatchScopeAuthorization
		scopeIDs := make([]string, 0, len(scopeVersions))
		for scopeKey := range scopeVersions {
			scopeIDs = append(scopeIDs, scopeKey.ID)
		}
		authorizations, err := provider.loadSupplyChainScopeAuthorizations(ctx, tenantID, scopeIDs)
		if err != nil {
			return nil, err
		}
		for _, authorization := range authorizations {
			scopeVersions[supplyChainScopeVersionKey{ID: authorization.ID, Version: authorization.Version}] = authorization
		}
		liveGroups, err = supplyChainLiveScopeGroups(ctx, provider.database, tenantID, authorizations)
		if err != nil {
			return nil, err
		}
	}
	pairs := make([]SupplyChainQueryDataPair, 0, len(rows))
	for _, row := range rows {
		buyer, buyerExists := itemMap[row.BuyerItemID]
		seller, sellerExists := itemMap[row.SellerItemID]
		if !buyerExists || !sellerExists || buyer.Role != model.SupplyChainRoleBuyer || seller.Role != model.SupplyChainRoleSeller ||
			row.BuyerItemID == row.SellerItemID || buyer.Historical || seller.Historical ||
			buyer.CurrentRevision == 0 || seller.CurrentRevision == 0 ||
			row.BuyerRevision != SupplyChainVisibleRevision(buyer.CurrentRevision, buyer.SubstantiveRevision) ||
			row.SellerRevision != SupplyChainVisibleRevision(seller.CurrentRevision, seller.SubstantiveRevision) {
			continue
		}
		pairScopeActive := supplyChainPairScopeActive(tenantID, row, scopeVersions, now, liveGroups)
		if !pairScopeActive && row.MatchScopeID != nil && row.MatchScopeVersion != nil {
			scope, exists := scopeVersions[supplyChainScopeVersionKey{ID: strings.TrimSpace(*row.MatchScopeID), Version: *row.MatchScopeVersion}]
			if exists && scope.AgentID == 0 && !liveGroups[strings.TrimSpace(scope.GrantedToGroupID)] &&
				IsSupplyChainAutoGroupIDForTenant(tenantID, scope.GrantedToGroupID) {
				legacyCurrent, legacyErr := supplyChainLegacyScopeCurrentForAccounts(
					ctx, provider.database, tenantID, scope, buyer.SourceAccountID, seller.SourceAccountID,
				)
				if legacyErr != nil {
					return nil, legacyErr
				}
				if legacyCurrent && supplyChainPairScopeActive(tenantID, row, scopeVersions, now, map[string]bool{scope.GrantedToGroupID: true}) {
					pairScopeActive = true
				}
			}
		}
		if !pairScopeActive {
			continue
		}
		pairs = append(pairs, SupplyChainQueryDataPair{PairID: row.ID, BuyerItemID: row.BuyerItemID, SellerItemID: row.SellerItemID})
	}
	return pairs, nil
}

func (provider *SupplyChainQueryDataProvider) loadSupplyChainScopeAuthorizations(ctx context.Context, tenantID uint, scopeIDs []string) ([]model.SupplyChainMatchScopeAuthorization, error) {
	var authorizations []model.SupplyChainMatchScopeAuthorization
	if err := provider.database.WithContext(ctx).
		Where("tenant_id = ? AND id IN ?", tenantID, scopeIDs).
		Find(&authorizations).Error; err != nil {
		return nil, err
	}
	return authorizations, nil
}

// supplyChainLiveScopeGroups reports which scope group IDs still have a live
// binding chain: an enabled binding pinned at the scope's group version whose
// agent is active and whose channel account is enabled. Missing group IDs make
// dependent pairs fail closed.
func supplyChainLiveScopeGroups(ctx context.Context, database *gorm.DB, tenantID uint, authorizations []model.SupplyChainMatchScopeAuthorization) (map[string]bool, error) {
	type groupVersionKey struct {
		GroupID  string
		GroupVer uint
	}
	required := make(map[groupVersionKey]bool)
	for _, authorization := range authorizations {
		if strings.TrimSpace(authorization.GrantedToGroupID) == "" || authorization.GroupVersion == 0 {
			continue
		}
		required[groupVersionKey{GroupID: strings.TrimSpace(authorization.GrantedToGroupID), GroupVer: authorization.GroupVersion}] = true
	}
	live := make(map[string]bool, len(required))
	if len(required) == 0 || database == nil || tenantID == 0 {
		return live, nil
	}
	groupIDs := make([]string, 0, len(required))
	for key := range required {
		groupIDs = append(groupIDs, key.GroupID)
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
		key := groupVersionKey{GroupID: strings.TrimSpace(binding.AccountGroupID), GroupVer: binding.AccountGroupVersion}
		if required[key] {
			live[key.GroupID] = true
		}
	}
	return live, nil
}

func supplyChainLegacyScopeCurrentForAccounts(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	authorization model.SupplyChainMatchScopeAuthorization,
	accountIDs ...string,
) (bool, error) {
	if database == nil || tenantID == 0 || authorization.AgentID != 0 || len(accountIDs) == 0 {
		return false, nil
	}
	authorized := make(map[string]struct{})
	var rawAccounts []string
	if err := json.Unmarshal([]byte(authorization.AccountIDsJSON), &rawAccounts); err != nil {
		return false, nil
	}
	for _, raw := range rawAccounts {
		if accountID, ok := canonicalSupplyChainAgentScopeAccountID(raw); ok {
			authorized[accountID] = struct{}{}
		}
	}
	canonicalAccountIDs := make([]string, 0, len(accountIDs))
	for _, raw := range accountIDs {
		accountID, ok := canonicalSupplyChainAgentScopeAccountID(raw)
		if !ok {
			return false, nil
		}
		if _, exists := authorized[accountID]; !exists {
			return false, nil
		}
		canonicalAccountIDs = append(canonicalAccountIDs, accountID)
	}
	var bindings []model.SupplyChainAccountBinding
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id IN ?", tenantID, canonicalAccountIDs).
		Find(&bindings).Error; err != nil {
		return false, err
	}
	if len(bindings) != len(canonicalAccountIDs) {
		return false, nil
	}
	for _, binding := range bindings {
		if binding.TenantID != tenantID || !binding.Enabled || binding.Version == 0 || binding.AgentID == 0 {
			return false, nil
		}
		if _, err := loadSupplyChainEnabledChannelAccount(database.WithContext(ctx), tenantID, binding.ChannelAccountID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return false, nil
			}
			return false, err
		}
		var agent model.SupplyChainAgent
		if err := database.WithContext(ctx).
			Where("tenant_id = ? AND id = ? AND status = ?", tenantID, binding.AgentID, model.SupplyChainStatusActive).
			First(&agent).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return false, nil
			}
			return false, err
		}
		if agent.TenantID != tenantID || agent.ID != binding.AgentID || agent.Version == 0 {
			return false, nil
		}
	}
	return true, nil
}

type supplyChainScopeVersionKey struct {
	ID      string
	Version uint
}

func supplyChainPairScopeVersions(rows []model.SupplyChainMatchPair) map[supplyChainScopeVersionKey]model.SupplyChainMatchScopeAuthorization {
	versions := make(map[supplyChainScopeVersionKey]model.SupplyChainMatchScopeAuthorization)
	for _, row := range rows {
		if row.MatchScopeID == nil || row.MatchScopeVersion == nil {
			continue
		}
		id := strings.TrimSpace(*row.MatchScopeID)
		if id == "" || *row.MatchScopeVersion == 0 {
			continue
		}
		versions[supplyChainScopeVersionKey{ID: id, Version: *row.MatchScopeVersion}] = model.SupplyChainMatchScopeAuthorization{}
	}
	return versions
}

func supplyChainPairScopeActive(
	tenantID uint,
	pair model.SupplyChainMatchPair,
	scopes map[supplyChainScopeVersionKey]model.SupplyChainMatchScopeAuthorization,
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
	authorization, exists := scopes[supplyChainScopeVersionKey{ID: scopeID, Version: scopeVersion}]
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

func (provider *SupplyChainQueryDataProvider) loadSupplyChainQueryTask(ctx context.Context, tenantID uint, request SupplyChainQueryDataRequest, accountAliases []string) (SupplyChainQueryDataTask, error) {
	accountIDs := uniqueSupplyChainQueryStrings(request.AccountIDs)
	if len(accountIDs) == 0 {
		return SupplyChainQueryDataTask{}, nil
	}
	query := provider.database.WithContext(ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND channel_account_id IN ?", tenantID, accountIDs)
	if len(accountAliases) > 0 {
		query = query.Where("channel_account_id IN ?", accountAliases)
	}
	if messageID := strings.TrimSpace(request.MessageID); messageID != "" {
		if numericID, err := strconv.ParseUint(messageID, 10, 64); err == nil && numericID > 0 {
			query = query.Where("system_message_id = ?", numericID)
		} else {
			return SupplyChainQueryDataTask{}, nil
		}
	}
	var task model.SupplyChainTask
	err := query.Order("updated_at DESC").Order("created_at DESC").Order("id DESC").First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return SupplyChainQueryDataTask{}, nil
	}
	if err != nil {
		return SupplyChainQueryDataTask{}, err
	}
	return SupplyChainQueryDataTask{TenantID: tenantID, Status: supplyChainQueryTaskStatus(task.Status)}, nil
}

func supplyChainQueryTaskStatus(status string) string {
	switch strings.TrimSpace(status) {
	case model.SupplyChainStatusPending:
		return "pending"
	case model.SupplyChainStatusRunning:
		return "running"
	case model.SupplyChainStatusFailed:
		return "failed"
	case model.SupplyChainStatusComplete:
		return "completed"
	default:
		return "none"
	}
}

func buildSupplyChainQueryProofRequest(tenantID uint, viewerUserID uint, items []SupplyChainQueryDataItem) SupplyChainQueryProofRequest {
	accountIDs := make([]string, 0)
	customerIDs := make([]string, 0)
	sources := make([]SupplyChainQuerySourceReference, 0)
	seenAccounts := make(map[string]struct{})
	seenCustomers := make(map[string]struct{})
	seenSources := make(map[SupplyChainQuerySourceReference]struct{})
	for _, item := range items {
		if item.SourceAccountID != "" {
			if _, exists := seenAccounts[item.SourceAccountID]; !exists {
				seenAccounts[item.SourceAccountID] = struct{}{}
				accountIDs = append(accountIDs, item.SourceAccountID)
			}
		}
		if item.CustomerID != "" {
			if _, exists := seenCustomers[item.CustomerID]; !exists {
				seenCustomers[item.CustomerID] = struct{}{}
				customerIDs = append(customerIDs, item.CustomerID)
			}
		}
		for _, evidence := range item.Evidence {
			if _, exists := seenAccounts[evidence.SourceAccountID]; !exists && evidence.SourceAccountID != "" {
				seenAccounts[evidence.SourceAccountID] = struct{}{}
				accountIDs = append(accountIDs, evidence.SourceAccountID)
			}
			if strings.EqualFold(strings.TrimSpace(evidence.SourceType), "manual") ||
				strings.HasPrefix(strings.TrimSpace(evidence.MessageID), "manual:") {
				continue
			}
			source := SupplyChainQuerySourceReference{
				AccountID: evidence.SourceAccountID, SessionID: evidence.SessionID,
				MessageID: evidence.MessageID, AuthorID: evidence.AuthorID,
			}
			if _, exists := seenSources[source]; !exists {
				seenSources[source] = struct{}{}
				sources = append(sources, source)
			}
		}
	}
	sort.Strings(accountIDs)
	sort.Strings(customerIDs)
	sort.Slice(sources, func(left, right int) bool {
		if sources[left].AccountID != sources[right].AccountID {
			return sources[left].AccountID < sources[right].AccountID
		}
		if sources[left].SessionID != sources[right].SessionID {
			return sources[left].SessionID < sources[right].SessionID
		}
		if sources[left].MessageID != sources[right].MessageID {
			return sources[left].MessageID < sources[right].MessageID
		}
		return sources[left].AuthorID < sources[right].AuthorID
	})
	return SupplyChainQueryProofRequest{
		TenantID: tenantID, ViewerUserID: viewerUserID, AccountIDs: accountIDs, CustomerIDs: customerIDs, Sources: sources,
	}
}

func validateSupplyChainQueryProofs(tenantID uint, viewerUserID uint, proofs SupplyChainQueryProofSet) error {
	if !proofs.Tenant.Current || proofs.Tenant.TenantID != tenantID {
		return ErrSupplyChainQueryProofInvalid
	}
	accountKeys := make(map[string]struct{}, len(proofs.Accounts))
	for _, proof := range proofs.Accounts {
		proof.AccountID = strings.TrimSpace(proof.AccountID)
		if proof.TenantID != tenantID || proof.ViewerUserID != viewerUserID || proof.AccountID == "" {
			return ErrSupplyChainQueryProofInvalid
		}
		if _, exists := accountKeys[proof.AccountID]; exists {
			return ErrSupplyChainQueryProofInvalid
		}
		accountKeys[proof.AccountID] = struct{}{}
	}
	customerKeys := make(map[string]struct{}, len(proofs.Customers))
	for _, proof := range proofs.Customers {
		proof.CustomerID = strings.TrimSpace(proof.CustomerID)
		if proof.TenantID != tenantID || proof.ViewerUserID != viewerUserID || proof.CustomerID == "" {
			return ErrSupplyChainQueryProofInvalid
		}
		if _, exists := customerKeys[proof.CustomerID]; exists {
			return ErrSupplyChainQueryProofInvalid
		}
		customerKeys[proof.CustomerID] = struct{}{}
	}
	sourceKeys := make(map[SupplyChainQuerySourceReference]struct{}, len(proofs.Sources))
	for _, proof := range proofs.Sources {
		source := SupplyChainQuerySourceReference{
			AccountID: strings.TrimSpace(proof.AccountID), SessionID: strings.TrimSpace(proof.SessionID),
			MessageID: strings.TrimSpace(proof.MessageID), AuthorID: strings.TrimSpace(proof.AuthorID),
		}
		if proof.TenantID != tenantID || proof.ViewerUserID != viewerUserID ||
			source.AccountID == "" || source.SessionID == "" || source.MessageID == "" || source.AuthorID == "" {
			return ErrSupplyChainQueryProofInvalid
		}
		if _, exists := sourceKeys[source]; exists {
			return ErrSupplyChainQueryProofInvalid
		}
		sourceKeys[source] = struct{}{}
	}
	return nil
}

func uniqueSupplyChainQueryStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	return unique
}
