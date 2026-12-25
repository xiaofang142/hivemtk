package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrCustomerCSVOnly       = errors.New("仅支持客户 CSV 文件，请将 Excel 工作簿另存为 UTF-8 CSV")
	ErrCustomerCSVInvalid    = errors.New("请检查 CSV 编码、表头、引号和内容，最多 10 MB、10000 行")
	ErrCustomerImportMapping = errors.New("请检查去重策略及字段映射，表头与目标字段须一一对应")
	ErrCustomerImportState   = errors.New("导入任务当前状态不可执行")
)

func CustomerTransferSupported(entity, format, filename string) bool {
	entity, format = strings.ToLower(strings.TrimSpace(entity)), strings.ToLower(strings.TrimSpace(format))
	if entity != "" && entity != "customer" {
		return false
	}
	switch format {
	case "", "csv":
		return filename == "" || strings.EqualFold(filepath.Ext(filename), ".csv")
	case "json":
		return filename == "" || strings.EqualFold(filepath.Ext(filename), ".json") || strings.EqualFold(filepath.Ext(filename), ".csv")
	}
	return false
}

func (s *CustomerImportJobService) PrecheckCustomerCSV(ctx context.Context, scope CustomerDataScope, fileName string, reader io.Reader, entity, strategy, mapping string, dicts crmBusinessDictReader) (*ImportPrecheckReport, error) {
	return s.precheckCustomerCSV(ctx, scope, fileName, reader, entity, strategy, mapping, dicts, false)
}

func (s *CustomerImportJobService) precheckCustomerCSV(ctx context.Context, scope CustomerDataScope, fileName string, reader io.Reader, entity, strategy, mapping string, dicts crmBusinessDictReader, allowHeaderOnly bool) (*ImportPrecheckReport, error) {
	if scope.UserID == 0 || tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) {
		return nil, ErrImportJobForbidden
	}
	guard := &importRowGuard{scope: scope, actorID: scope.UserID, permission: s.permission, companyRepo: s.companyRepo, dictionaries: dicts}
	report, err := s.precheck(ctx, guard, fileName, reader, entity, strategy, mapping, allowHeaderOnly)
	if err != nil {
		RecordCRMAction(ctx, scope, "customer_import_precheck", "customer_import_job", "", false, "csv")
		return nil, err
	}
	RecordCRMAction(ctx, scope, "customer_import_precheck", "customer_import_job", report.JobID, report.InvalidRows == 0,
		fmt.Sprintf("csv total=%d valid=%d duplicate=%d invalid=%d denied=%d strategy=%s", report.TotalRows, report.ValidRows, report.DuplicateRows, report.InvalidRows, report.DeniedRows, report.DedupStrategy))
	return report, nil
}

func customerImportAliases() map[string]string {
	aliases := map[string]string{"姓名": "name", "客户名": "name", "电话": "phone", "负责人": "owner_user_id", "来源账号": "source_account_id", "标签": "tags", "画像标签": "profile_tags", "公司": "company_id", "company": "company_id"}
	for _, column := range customerImportColumns {
		aliases[normalizeImportHeader(column.Label)] = column.Field
	}
	return aliases
}

func customerImportHeaders(headers []string, mapping map[string]string) (map[string]string, error) {
	fields, err := importFields([][]string{headers}, mapping)
	if err != nil {
		return nil, err
	}
	return resolvedImportMapping(headers, fields), nil
}

func resolvedImportMapping(headers, fields []string) map[string]string {
	columns := make(map[string]string, len(fields))
	for index, header := range headers {
		columns[normalizeImportHeader(header)] = fields[index]
	}
	return columns
}

func customerImportRecord(headers []string, columns map[string]string, row []string) map[string]string {
	if len(row) != len(headers) {
		return nil
	}
	fields := make([]string, len(headers))
	for index, header := range headers {
		fields[index] = columns[normalizeImportHeader(header)]
	}
	return mapRow(fields, row)
}

type importDictionaryCache struct {
	reader crmBusinessDictReader
	items  map[string][]model.Dictionary
}

func (cache *importDictionaryCache) GetDictionary(ctx context.Context, parent string) ([]model.Dictionary, []model.DictionaryTransition, error) {
	if items, ok := cache.items[parent]; ok {
		return items, nil, nil
	}
	items, _, err := cache.reader.GetDictionary(ctx, parent)
	if err == nil {
		cache.items[parent] = items
	}
	return items, nil, err
}

type customerImportBatch struct {
	jobs            *CustomerImportJobService
	guard           *importRowGuard
	dictionaries    importDictionaryCache
	strategy, jobID string
	preview         map[string]*model.Customer
	legacyJSON      bool
}

type customerRowOutcome struct {
	duplicate, denied, failed, skipped bool
	issue                              ImportPrecheckRowError
}

func newCustomerImportBatch(jobs *CustomerImportJobService, guard *importRowGuard, strategy, jobID string) *customerImportBatch {
	if guard == nil {
		guard = &importRowGuard{scope: CustomerDataScope{RestrictedAccounts: true}, permission: jobs.permission, companyRepo: jobs.companyRepo}
	}
	reader := guard.dictionaries
	if reader == nil {
		reader = NewCRMBusinessDictionaryService()
	}
	return &customerImportBatch{jobs: jobs, guard: guard, dictionaries: importDictionaryCache{reader: reader, items: make(map[string][]model.Dictionary)}, strategy: strategy, jobID: jobID, preview: make(map[string]*model.Customer)}
}

func customerIdentityKeys(customer *model.Customer) []string {
	identifiers := []string{customer.Phone, strings.ToLower(customer.Email), customer.WechatOpenID, customer.DouyinOpenID, customer.XiaohongshuID, customer.WhatsAppPhone}
	if customer.TelegramChatID != 0 {
		identifiers = append(identifiers, strconv.FormatInt(customer.TelegramChatID, 10))
	}
	var keys []string
	for index, identifier := range identifiers {
		if identifier != "" {
			keys = append(keys, strconv.Itoa(index)+":"+identifier)
		}
	}
	return keys
}

func customerImportAllowed(guard *importRowGuard, current *model.Customer) bool {
	origins := strings.TrimSpace(current.CRMOrigins)
	if current.CRMProjected || current.MergedIntoID != "" || (!guard.scope.AllAccounts && origins != "" && origins != "[]") {
		return false
	}
	var owner uint
	if current.OwnerUserID != nil {
		owner = *current.OwnerUserID
	}
	return guard.permission != nil && guard.permission.AllowsWrite(guard.scope, current.SourceAccountID, current.Industry, owner)
}

func (batch *customerImportBatch) process(ctx context.Context, record map[string]string, row int, write bool) (customerRowOutcome, error) {
	reject := func(field, reason string, denied bool) (customerRowOutcome, error) {
		return customerRowOutcome{failed: true, denied: denied, issue: ImportPrecheckRowError{Row: row, Field: field, Message: reason}}, nil
	}
	if record == nil {
		return reject("", "CSV 列数与表头不一致", false)
	}
	if issues := validateCustomerFields(record, batch.legacyJSON); len(issues) > 0 {
		return reject("", strings.Join(issues, "，"), false)
	}
	for field, maxLength := range map[string]int{"name": 100, "phone": 20, "email": 100, "wechat_open_id": 64, "douyin_open_id": 128, "xiaohongshu_id": 64, "whatsapp_phone": 20, "source_channel": 32, "source_account_id": 64, "industry": 50, "business_type": 100, "requirement_category": 100} {
		if utf8.RuneCountInString(record[field]) > maxLength {
			return reject(field, "字段长度超出限制", false)
		}
	}
	for _, tag := range customerImportTags(record) {
		if utf8.RuneCountInString(tag) > 100 {
			return reject("tags", "标签长度超出限制", false)
		}
	}
	identity := buildCustomerFromRecord(record, tenant.WriteTenantID(ctx))
	matches, err := batch.jobs.repo.FindCustomerMatches(ctx, identity, write)
	if err != nil {
		return customerRowOutcome{}, err
	}
	if len(matches) > 1 {
		return reject("", "身份标识发生冲突，请人工核对", false)
	}
	var existing *model.Customer
	if len(matches) == 1 {
		existing = &matches[0]
	}
	if !write {
		for _, key := range customerIdentityKeys(identity) {
			if previous := batch.preview[key]; previous != nil {
				if existing != nil && existing != previous && (existing.ID == "" || existing.ID != previous.ID) {
					return reject("", "身份标识发生冲突，请人工核对", false)
				}
				existing = previous
			}
		}
	}
	customer := model.Customer{TenantID: tenant.WriteTenantID(ctx)}
	if existing != nil {
		if !customerImportAllowed(batch.guard, existing) {
			return reject("", "越权：无权更新该客户", true)
		}
		customer = *existing
	} else if batch.legacyJSON && record["owner_user_id"] == "" {
		owner := batch.guard.scope.OwnerUserID
		if batch.guard.scope.OnlyOwned {
			owner = batch.guard.actorID
		}
		if owner != 0 {
			customer.OwnerUserID = &owner
		}
	}
	for _, classification := range []struct{ field, parent, previous string }{{"industry", CRMDictIndustry, customer.Industry}, {"business_type", CRMDictBusinessType, customer.BusinessType}, {"requirement_category", CRMDictRequirementCategory, customer.RequirementCategory}} {
		value := record[classification.field]
		if value == "" || value == classification.previous {
			continue
		}
		item, err := crmClassificationItem(ctx, &batch.dictionaries, classification.parent, value)
		if err != nil && !errors.Is(err, ErrCRMClassification) {
			return customerRowOutcome{}, err
		}
		if err != nil || item.Code == "" || !item.Enabled {
			return reject(classification.field, "业务字典值不存在、已停用或存在歧义", false)
		}
		record[classification.field] = item.Code
	}
	applyCustomerRecord(&customer, record)
	final := map[string]string{"source_account_id": customer.SourceAccountID, "industry": customer.Industry, "company_id": record["company_id"]}
	if customer.OwnerUserID != nil {
		final["owner_user_id"] = strconv.FormatUint(uint64(*customer.OwnerUserID), 10)
	}
	if err := batch.guard.checkRow(ctx, final); err != nil {
		return reject("", "越权：无权导入该账号、行业、负责人或公司", true)
	}
	if record["owner_user_id"] != "" && customer.OwnerUserID != nil && *customer.OwnerUserID != batch.guard.actorID {
		owner, err := repository.NewSystemUserRepository().GetByID(ctx, *customer.OwnerUserID)
		if err != nil || owner == nil || !owner.Enabled || owner.TenantID != customer.TenantID {
			return reject("owner_user_id", "负责人不存在或不可用", false)
		}
	}
	outcome := customerRowOutcome{duplicate: existing != nil}
	if existing != nil {
		outcome.issue = ImportPrecheckRowError{Row: row, Message: "客户重复，将按策略处理：" + batch.strategy}
		switch batch.strategy {
		case "skip":
			outcome.skipped = true
			return outcome, nil
		case "error":
			outcome.failed = true
			return outcome, nil
		}
		if (existing.SourceAccountID != "" && customer.SourceAccountID != existing.SourceAccountID) || (existing.SourceChannel != "" && !sourcechannel.Matches(existing.SourceChannel, customer.SourceChannel)) {
			return reject("source_account_id", "客户来源不一致，请先核对来源并处理合并", false)
		}
	}
	if !write {
		if existing != nil {
			for _, key := range customerIdentityKeys(existing) {
				delete(batch.preview, key)
			}
		}
		for _, key := range customerIdentityKeys(&customer) {
			batch.preview[key] = &customer
		}
		return outcome, nil
	}
	if existing != nil {
		err = batch.jobs.custRepo.Update(ctx, &customer)
	} else {
		err = batch.jobs.custRepo.Create(ctx, &customer)
	}
	if err != nil {
		return outcome, err
	}
	if record["company_id"] != "" {
		relation := &model.CustomerCompanyRelation{TenantID: customer.TenantID, CustomerID: customer.ID, SourceAccountID: customer.SourceAccountID, CompanyID: *customer.CompanyID, RelationType: "primary", IsPrimary: true, Source: "import", SourceRef: batch.jobID}
		if err := batch.jobs.companyRepo.UpsertRelation(ctx, relation); err != nil {
			return outcome, err
		}
	}
	for _, tag := range customerImportTags(record) {
		assignment := &model.CustomerTagAssignment{TenantID: customer.TenantID, CustomerID: customer.ID, Tag: tag, Category: "import", Source: "import", Confidence: 1}
		if err := repository.NewCustomerTagAssignmentRepository().Upsert(ctx, assignment); err != nil {
			return outcome, err
		}
	}
	return outcome, nil
}

func (batch *customerImportBatch) write(ctx context.Context, record map[string]string, row int) customerRowOutcome {
	var outcome customerRowOutcome
	err := batch.jobs.custRepo.WithTransaction(ctx, func(tx context.Context) error {
		var err error
		outcome, err = batch.process(tx, record, row, true)
		return err
	})
	if err != nil {
		outcome.failed = true
		outcome.issue = ImportPrecheckRowError{Row: row, Message: "客户或关联数据写入失败，请检查数据后重试"}
		if errors.Is(err, context.DeadlineExceeded) {
			outcome.issue.Message = "客户或关联数据写入超时，请重试"
		}
	}
	return outcome
}
