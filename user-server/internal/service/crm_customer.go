package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

const (
	CRMEntityContact         = 1
	CRMEntitySupplier        = 2
	CRMEntityServiceProvider = 3
)

var ErrCRMResourceInput = errors.New("客户或关联档案参数无效")

type CRMCustomerSave struct {
	Name                   string `json:"name"`
	Phone                  string `json:"phone"`
	Email                  string `json:"email"`
	Industry               string `json:"industry"`
	BusinessType           string `json:"business_type"`
	RequirementCategory    string `json:"requirement_category"`
	SourceAccountID        string `json:"source_account_id"`
	SourceChannel          string `json:"source_channel"`
	OwnerUserID            uint   `json:"owner_user_id"`
	Tags                   string `json:"tags"`
	PhoneSet               bool   `json:"-"`
	EmailSet               bool   `json:"-"`
	IndustrySet            bool   `json:"-"`
	BusinessTypeSet        bool   `json:"-"`
	RequirementCategorySet bool   `json:"-"`
	SourceAccountSet       bool   `json:"-"`
	SourceChannelSet       bool   `json:"-"`
	OwnerSet               bool   `json:"-"`
}

type CRMEntitySave struct {
	Name             string `json:"name"`
	CustomerID       string `json:"customer_id"`
	ChannelAccountID *uint  `json:"channel_account_id,omitempty"`
	ContactInfo      string `json:"contact_info"`
	Role             string `json:"role"`
	Remark           string `json:"remark"`
	Tags             string `json:"tags"`
	Source           string `json:"source"`
	SourceRef        string `json:"source_ref"`
}

type CRMCustomerService struct {
	permission *CustomerPermissionService
	customers  repository.CustomerRepository
	contacts   repository.ContactRepository
	suppliers  repository.SupplierRepository
	providers  repository.ServiceProviderRepository
	dicts      crmBusinessDictReader
	audit      func(context.Context, CustomerDataScope, string, string, string, bool, string)
	accounts   repository.ChannelAccountRepository
}

func NewCRMCustomerService() *CRMCustomerService {
	return &CRMCustomerService{
		permission: NewCustomerPermissionService(),
		customers:  repository.NewCustomerRepository(),
		contacts:   repository.NewContactRepository(),
		suppliers:  repository.NewSupplierRepository(),
		providers:  repository.NewServiceProviderRepository(),
		dicts:      NewCRMBusinessDictionaryService(),
		audit:      RecordCRMAction,
		accounts:   repository.NewChannelAccountRepository(),
	}
}

func (s *CRMCustomerService) List(ctx context.Context, scope CustomerDataScope, keyword, industry string, ownerUserID uint, page, pageSize int) ([]*model.Customer, int64, error) {
	filters := map[string]string{"industry": industry, "keyword": keyword}
	if ownerUserID > 0 {
		filters["owner_user_id"] = strconv.FormatUint(uint64(ownerUserID), 10)
	}
	return s.ListFiltered(ctx, scope, filters, page, pageSize)
}

func (s *CRMCustomerService) Create(ctx context.Context, scope CustomerDataScope, in CRMCustomerSave) (*model.Customer, error) {
	return s.saveCustomer(ctx, scope, "", in, true)
}

func (s *CRMCustomerService) Update(ctx context.Context, scope CustomerDataScope, id string, in CRMCustomerSave) (*model.Customer, error) {
	return s.saveCustomer(ctx, scope, id, in, false)
}

func (s *CRMCustomerService) saveCustomer(ctx context.Context, scope CustomerDataScope, id string, in CRMCustomerSave, create bool) (customer *model.Customer, err error) {
	action := "customer_update"
	if create {
		action = "customer_create"
	}
	defer func() { s.recordWrite(ctx, scope, action, "customer", id, err) }()
	if tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) || (!create && id == "") {
		return nil, ErrCRMCustomerForbidden
	}
	err = s.customers.WithTransaction(ctx, func(tx context.Context) error {
		customer = &model.Customer{TenantID: tenant.WriteTenantID(tx), Tags: "[]", ChurnRisk: "low"}
		if !create {
			stored, readErr := s.writableMaster(tx, scope, id)
			if readErr != nil {
				return readErr
			}
			customer = stored
		}
		if err := s.applyCustomerFields(tx, scope, customer, in); err != nil {
			return err
		}
		write := s.customers.Update
		if create {
			write = s.customers.Create
		}
		if err := write(tx, customer); err != nil {
			return err
		}
		id = customer.ID
		if in.Tags != "" && (!create || model.NormalizeCRMTags(in.Tags) != "[]") {
			return SyncCRMManualTags(tx, customer, in.Tags)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return customer, nil
}

func validateCRMCustomerContact(name, phone, email string) error {
	if utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf("%w：客户姓名不能超过100个字符", ErrCRMResourceInput)
	}
	if utf8.RuneCountInString(phone) > 20 {
		return fmt.Errorf("%w：联系电话不能超过20个字符", ErrCRMResourceInput)
	}
	if utf8.RuneCountInString(email) > 100 {
		return fmt.Errorf("%w：邮箱不能超过100个字符", ErrCRMResourceInput)
	}
	if email != "" {
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Address != email {
			return fmt.Errorf("%w：邮箱格式不正确", ErrCRMResourceInput)
		}
	}
	return nil
}

func (s *CRMCustomerService) applyCustomerFields(ctx context.Context, scope CustomerDataScope, customer *model.Customer, in CRMCustomerSave) error {
	for _, field := range []struct {
		parent string
		value  string
		set    bool
		target *string
	}{
		{CRMDictIndustry, in.Industry, in.IndustrySet, &customer.Industry},
		{CRMDictBusinessType, in.BusinessType, in.BusinessTypeSet, &customer.BusinessType},
		{CRMDictRequirementCategory, in.RequirementCategory, in.RequirementCategorySet, &customer.RequirementCategory},
	} {
		if field.value == "" && !field.set {
			continue
		}
		value, err := NormalizeCRMClassification(ctx, s.dicts, field.parent, field.value, *field.target)
		if err != nil {
			return err
		}
		*field.target = value
	}
	if in.SourceAccountSet || in.SourceAccountID != "" {
		customer.SourceAccountID = strings.TrimSpace(in.SourceAccountID)
	}
	if in.SourceChannelSet || in.SourceChannel != "" {
		customer.SourceChannel = sourcechannel.Normalize(in.SourceChannel)
	}
	if in.OwnerSet || in.OwnerUserID > 0 {
		customer.OwnerUserID = nil
		if in.OwnerUserID > 0 {
			customer.OwnerUserID = &in.OwnerUserID
		}
	}
	if !s.canWriteCustomer(scope, customer) {
		return ErrCRMCustomerForbidden
	}
	if in.Name != "" {
		name := strings.TrimSpace(in.Name)
		if err := validateCRMCustomerContact(name, "", ""); err != nil {
			return err
		}
		customer.Name = name
	}
	if in.PhoneSet || in.Phone != "" {
		phone := strings.TrimSpace(in.Phone)
		if err := validateCRMCustomerContact("", phone, ""); err != nil {
			return err
		}
		customer.Phone = phone
	}
	if in.EmailSet || in.Email != "" {
		email := strings.TrimSpace(in.Email)
		if err := validateCRMCustomerContact("", "", email); err != nil {
			return err
		}
		customer.Email = email
	}
	if customer.Name == "" && customer.Phone == "" && customer.Email == "" && customer.ID == "" {
		return ErrCRMResourceInput
	}
	return nil
}

func (s *CRMCustomerService) canWriteCustomer(scope CustomerDataScope, customer *model.Customer) bool {
	return customer != nil && customer.MergedIntoID == "" && s.permission.AllowsWrite(scope, customer.SourceAccountID, customer.Industry, custOwnerID(0, customer))
}

func (s *CRMCustomerService) writableMaster(ctx context.Context, scope CustomerDataScope, id string) (*model.Customer, error) {
	stored, err := repository.LockCRMCustomer(ctx, id)
	if err != nil {
		return nil, err
	}
	customer, err := s.permission.visibleCustomerOrigin(ctx, scope, stored)
	if err != nil {
		return nil, err
	}
	if !s.canWriteCustomer(scope, customer) || customer.CRMProjected || customer.ID != id {
		return nil, ErrCRMCustomerForbidden
	}
	return customer, nil
}

func (s *CRMCustomerService) Delete(ctx context.Context, scope CustomerDataScope, id string) (err error) {
	defer func() { s.recordWrite(ctx, scope, "customer_delete", "customer", id, err) }()
	if tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) || id == "" {
		return ErrCRMCustomerForbidden
	}
	return s.customers.WithTransaction(ctx, func(tx context.Context) error {
		customer, err := s.writableMaster(tx, scope, id)
		if err != nil {
			return err
		}
		if err := s.customers.Delete(tx, customer.ID); err != nil {
			return err
		}
		return repository.InvalidateSupplyChainCustomer(tx, customer.ID)
	})
}

func custOwnerID(input uint, c *model.Customer) uint {
	if input > 0 {
		return input
	}
	if c.OwnerUserID != nil {
		return *c.OwnerUserID
	}
	return 0
}

func (s *CRMCustomerService) validateEntityAccount(ctx context.Context, scope CustomerDataScope, customer *model.Customer, accountID *uint) error {
	if !s.canWriteCustomer(scope, customer) || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return ErrCRMCustomerForbidden
	}
	if accountID == nil {
		if customer.CRMProjected {
			return ErrCRMCustomerForbidden
		}
		return nil
	}
	if *accountID == 0 {
		return ErrCRMCustomerForbidden
	}
	if s.accounts == nil || !s.accounts.Available() {
		return errors.New("渠道账号存储不可用")
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		tid = tenant.WriteTenantID(ctx)
	}
	acc, err := s.accounts.GetByID(ctx, tid, *accountID)
	if err != nil || acc == nil || acc.TenantID != tid {
		return ErrCRMCustomerForbidden
	}
	account := strconv.FormatUint(uint64(*accountID), 10)
	if s.permission.AllowsWrite(scope, account, customer.Industry, custOwnerID(0, customer)) {
		return nil
	}
	return ErrCRMCustomerForbidden
}

func (s *CRMCustomerService) validateNewEntity(ctx context.Context, scope CustomerDataScope, in *CRMEntitySave) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || in.CustomerID == "" || !validCRMContactInfo(in.ContactInfo) {
		return ErrCRMResourceInput
	}
	cust, err := s.permission.GetByIDScoped(ctx, scope, in.CustomerID)
	if err != nil {
		return err
	}
	if in.ChannelAccountID == nil {
		if id, err := strconv.ParseUint(cust.SourceAccountID, 10, strconv.IntSize); err == nil && id > 0 {
			accountID := uint(id)
			in.ChannelAccountID = &accountID
		} else if !scope.AllAccounts {
			return ErrCRMCustomerForbidden
		}
	}
	in.Tags = model.NormalizeCRMTags(in.Tags)
	return s.validateEntityAccount(ctx, scope, cust, in.ChannelAccountID)
}

func validCRMContactInfo(value string) bool {
	return value == "" || (strings.HasPrefix(strings.TrimSpace(value), "{") && json.Valid([]byte(value)))
}

func (s *CRMCustomerService) CreateContact(ctx context.Context, scope CustomerDataScope, in CRMEntitySave) (created *model.Contact, err error) {
	var id int64
	defer func() { s.recordEntityWrite(ctx, scope, "crm_entity_create", CRMEntityContact, id, err) }()
	if err := s.validateNewEntity(ctx, scope, &in); err != nil {
		return nil, err
	}
	row := &model.Contact{
		Tags: in.Tags, CreatedBy: &scope.UserID, UpdatedBy: &scope.UserID,
		Name: in.Name, CustomerID: in.CustomerID, ChannelAccountID: in.ChannelAccountID,
		ContactInfo: firstNonEmptyCRMValue(in.ContactInfo, "{}"), Role: in.Role, Remark: in.Remark,
		Source: in.Source, SourceRef: in.SourceRef,
	}
	if err := s.contacts.Create(ctx, row); err != nil {
		return nil, err
	}
	id = row.ID
	return row, nil
}

func (s *CRMCustomerService) CreateSupplier(ctx context.Context, scope CustomerDataScope, in CRMEntitySave) (created *model.Supplier, err error) {
	var id int64
	defer func() { s.recordEntityWrite(ctx, scope, "crm_entity_create", CRMEntitySupplier, id, err) }()
	if err := s.validateNewEntity(ctx, scope, &in); err != nil {
		return nil, err
	}
	row := &model.Supplier{
		Tags: in.Tags, CreatedBy: &scope.UserID, UpdatedBy: &scope.UserID,
		Name: in.Name, CustomerID: in.CustomerID, ChannelAccountID: in.ChannelAccountID,
		ContactInfo: firstNonEmptyCRMValue(in.ContactInfo, "{}"), Role: in.Role, Remark: in.Remark,
		Source: in.Source, SourceRef: in.SourceRef,
	}
	if err := s.suppliers.Create(ctx, row); err != nil {
		return nil, err
	}
	id = row.ID
	return row, nil
}

func (s *CRMCustomerService) CreateServiceProvider(ctx context.Context, scope CustomerDataScope, in CRMEntitySave) (created *model.ServiceProvider, err error) {
	var id int64
	defer func() { s.recordEntityWrite(ctx, scope, "crm_entity_create", CRMEntityServiceProvider, id, err) }()
	if err := s.validateNewEntity(ctx, scope, &in); err != nil {
		return nil, err
	}
	row := &model.ServiceProvider{
		Tags: in.Tags, CreatedBy: &scope.UserID, UpdatedBy: &scope.UserID,
		Name: in.Name, CustomerID: in.CustomerID, ChannelAccountID: in.ChannelAccountID,
		ContactInfo: firstNonEmptyCRMValue(in.ContactInfo, "{}"), Role: in.Role, Remark: in.Remark,
		Source: in.Source, SourceRef: in.SourceRef,
	}
	if err := s.providers.Create(ctx, row); err != nil {
		return nil, err
	}
	id = row.ID
	return row, nil
}

func (s *CRMCustomerService) ListEntities(ctx context.Context, scope CustomerDataScope, kind int, customerID string, page, pageSize int) (any, int64, error) {
	return s.ListEntitiesFiltered(ctx, scope, kind, customerID, page, pageSize, "", "", "")
}

func (s *CRMCustomerService) ListEntitiesFiltered(ctx context.Context, scope CustomerDataScope, kind int, customerID string, page, pageSize int, keyword, tag, account string) (any, int64, error) {
	if customerID == "" || tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) {
		return nil, 0, ErrCRMResourceInput
	}
	customer, err := s.permission.GetByIDScoped(ctx, scope, customerID)
	if err != nil {
		return nil, 0, err
	}
	filter := s.permission.EntityAccountFilter(scope, customer)
	filter.Keyword, filter.Tag = keyword, tag
	if account != "" {
		id, err := strconv.ParseUint(account, 10, strconv.IntSize)
		if err != nil || id == 0 {
			return nil, 0, ErrCRMResourceInput
		}
		enabled := !filter.RestrictedAccounts
		for _, allowed := range filter.AccountIDs {
			if allowed == uint(id) {
				enabled = true
			}
		}
		filter.RestrictedAccounts, filter.AllowUnassigned, filter.AccountIDs = true, false, nil
		if enabled {
			filter.AccountIDs = []uint{uint(id)}
		}
	}
	switch kind {
	case CRMEntityContact:
		return s.contacts.ListByCustomer(ctx, customerID, page, pageSize, filter)
	case CRMEntitySupplier:
		return s.suppliers.ListByCustomer(ctx, customerID, page, pageSize, filter)
	case CRMEntityServiceProvider:
		return s.providers.ListByCustomer(ctx, customerID, page, pageSize, filter)
	default:
		return nil, 0, errors.New("未知实体类型")
	}
}

func (s *CRMCustomerService) UpdateEntity(ctx context.Context, scope CustomerDataScope, kind int, id int64, in CRMEntitySave) (updated any, err error) {
	defer func() { s.recordEntityWrite(ctx, scope, "crm_entity_update", kind, id, err) }()
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || id <= 0 || !validCRMContactInfo(in.ContactInfo) {
		return nil, ErrCRMResourceInput
	}
	var oldCustomerID string
	var oldAccountID *uint
	var contact *model.Contact
	var supplier *model.Supplier
	var provider *model.ServiceProvider
	switch kind {
	case CRMEntityContact:
		row, err := s.contacts.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, errors.New("实体不存在")
		}
		oldCustomerID, oldAccountID, contact = row.CustomerID, row.ChannelAccountID, row
	case CRMEntitySupplier:
		row, err := s.suppliers.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, errors.New("实体不存在")
		}
		oldCustomerID, oldAccountID, supplier = row.CustomerID, row.ChannelAccountID, row
	case CRMEntityServiceProvider:
		row, err := s.providers.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, errors.New("实体不存在")
		}
		oldCustomerID, oldAccountID, provider = row.CustomerID, row.ChannelAccountID, row
	default:
		return nil, errors.New("未知实体类型")
	}
	oldCustomer, err := s.permission.GetByIDScoped(ctx, scope, oldCustomerID)
	if err != nil {
		return nil, err
	}
	if err := s.validateEntityAccount(ctx, scope, oldCustomer, oldAccountID); err != nil {
		return nil, err
	}
	newCustomerID := in.CustomerID
	if newCustomerID == "" {
		newCustomerID = oldCustomerID
	}
	targetCustomer, err := s.permission.GetByIDScoped(ctx, scope, newCustomerID)
	if err != nil {
		return nil, err
	}
	finalAccountID := in.ChannelAccountID
	if finalAccountID == nil {
		finalAccountID = oldAccountID
	}
	if err := s.validateEntityAccount(ctx, scope, targetCustomer, finalAccountID); err != nil {
		return nil, err
	}
	switch kind {
	case CRMEntityContact:
		row := contact
		row.Tags, row.UpdatedBy = model.NormalizeCRMTags(firstNonEmptyCRMValue(in.Tags, row.Tags)), &scope.UserID
		row.Name = in.Name
		row.CustomerID = newCustomerID
		if in.ChannelAccountID != nil {
			row.ChannelAccountID = in.ChannelAccountID
		}
		row.ContactInfo = firstNonEmptyCRMValue(in.ContactInfo, row.ContactInfo)
		row.Role = in.Role
		row.Remark = in.Remark
		row.Source = firstNonEmptyCRMValue(in.Source, row.Source)
		row.SourceRef = firstNonEmptyCRMValue(in.SourceRef, row.SourceRef)
		if err := s.contacts.Update(ctx, row); err != nil {
			return nil, err
		}
		return row, nil
	case CRMEntitySupplier:
		row := supplier
		row.Tags, row.UpdatedBy = model.NormalizeCRMTags(firstNonEmptyCRMValue(in.Tags, row.Tags)), &scope.UserID
		row.Name = in.Name
		row.CustomerID = newCustomerID
		if in.ChannelAccountID != nil {
			row.ChannelAccountID = in.ChannelAccountID
		}
		row.ContactInfo = firstNonEmptyCRMValue(in.ContactInfo, row.ContactInfo)
		row.Role = in.Role
		row.Remark = in.Remark
		row.Source = firstNonEmptyCRMValue(in.Source, row.Source)
		row.SourceRef = firstNonEmptyCRMValue(in.SourceRef, row.SourceRef)
		if err := s.suppliers.Update(ctx, row); err != nil {
			return nil, err
		}
		return row, nil
	default:
		row := provider
		row.Tags, row.UpdatedBy = model.NormalizeCRMTags(firstNonEmptyCRMValue(in.Tags, row.Tags)), &scope.UserID
		row.Name = in.Name
		row.CustomerID = newCustomerID
		if in.ChannelAccountID != nil {
			row.ChannelAccountID = in.ChannelAccountID
		}
		row.ContactInfo = firstNonEmptyCRMValue(in.ContactInfo, row.ContactInfo)
		row.Role = in.Role
		row.Remark = in.Remark
		row.Source = firstNonEmptyCRMValue(in.Source, row.Source)
		row.SourceRef = firstNonEmptyCRMValue(in.SourceRef, row.SourceRef)
		if err := s.providers.Update(ctx, row); err != nil {
			return nil, err
		}
		return row, nil
	}
}

func (s *CRMCustomerService) DeleteEntity(ctx context.Context, scope CustomerDataScope, kind int, id int64) (err error) {
	defer func() { s.recordEntityWrite(ctx, scope, "crm_entity_delete", kind, id, err) }()
	var customerID string
	var accountID *uint
	switch kind {
	case CRMEntityContact:
		row, err := s.contacts.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if row == nil {
			return errors.New("实体不存在")
		}
		customerID = row.CustomerID
		accountID = row.ChannelAccountID
	case CRMEntitySupplier:
		row, err := s.suppliers.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if row == nil {
			return errors.New("实体不存在")
		}
		customerID = row.CustomerID
		accountID = row.ChannelAccountID
	case CRMEntityServiceProvider:
		row, err := s.providers.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if row == nil {
			return errors.New("实体不存在")
		}
		customerID = row.CustomerID
		accountID = row.ChannelAccountID
	default:
		return errors.New("未知实体类型")
	}
	customer, err := s.permission.GetByIDScoped(ctx, scope, customerID)
	if err != nil {
		return err
	}
	if err := s.validateEntityAccount(ctx, scope, customer, accountID); err != nil {
		return err
	}
	switch kind {
	case CRMEntityContact:
		err = s.contacts.Delete(ctx, id)
	case CRMEntitySupplier:
		err = s.suppliers.Delete(ctx, id)
	default:
		err = s.providers.Delete(ctx, id)
	}
	return err
}

func (s *CRMCustomerService) recordEntityWrite(ctx context.Context, scope CustomerDataScope, action string, kind int, id int64, err error) {
	resource := map[int]string{CRMEntityContact: "contact", CRMEntitySupplier: "supplier", CRMEntityServiceProvider: "service_provider"}[kind]
	s.recordWrite(ctx, scope, action, resource, strconv.FormatInt(id, 10), err)
}

func (s *CRMCustomerService) recordWrite(ctx context.Context, scope CustomerDataScope, action, resource, id string, err error) {
	if s.audit != nil {
		if err != nil {
			id = ""
		}
		s.audit(ctx, scope, action, resource, id, err == nil, fmt.Sprintf("%s / %s", resource, action))
	}
}

func (s *CustomerPermissionService) AllowsWrite(scope CustomerDataScope, accountID, industry string, ownerID uint) bool {
	candidate := &model.Customer{SourceAccountID: accountID, Industry: industry}
	if ownerID > 0 {
		candidate.OwnerUserID = &ownerID
	}
	if !s.CanAccess(scope, candidate) {
		return false
	}
	if scope.AllAccounts {
		return true
	}
	bizWrite := containsCRMString(scope.WriteAccountIDs, accountID)
	ruleMatched := false
	ruleWrite := false
	for _, rule := range scope.AccountRules {
		if scope.RestrictedAccounts && !containsCRMString(scope.AccountIDs, rule.AccountID) {
			continue
		}
		refs := rule.SourceAccountIDs
		if len(refs) == 0 {
			refs = []string{rule.AccountID}
		}
		if !containsCRMString(refs, accountID) {
			continue
		}
		if len(rule.Industries) > 0 && !containsCRMString(rule.Industries, industry) {
			continue
		}
		if strings.EqualFold(rule.Role, "owner") && (scope.UserID == 0 || ownerID == 0 || ownerID != scope.UserID) {
			continue
		}
		if rule.OwnerUserID > 0 && ownerID != rule.OwnerUserID {
			continue
		}
		ruleMatched = true
		if !strings.EqualFold(rule.Role, "viewer") {
			ruleWrite = true
		}
	}
	if ruleMatched || len(scope.WriteAccountIDs) > 0 {
		return bizWrite || ruleWrite
	}
	return true
}

func (s *CustomerPermissionService) DescribeScope(scope CustomerDataScope) string {
	raw, _ := json.Marshal(map[string]any{
		"all_accounts": scope.AllAccounts, "restricted": scope.RestrictedAccounts,
		"account_count": len(scope.AccountIDs), "industries": scope.Industries,
		"owner_user_id": scope.OwnerUserID, "only_owned": scope.OnlyOwned,
	})
	return string(raw)
}
