package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func (s *CustomerDedupeService) canMergeCustomer(ctx context.Context, scope CustomerDataScope, customer *model.Customer) bool {
	if customer == nil || customer.CRMProjected || customer.MergedIntoID != "" || customer.DeletedAt.Valid || scope.UserID == 0 || s.permission == nil {
		return false
	}
	if !s.permission.AllowsWrite(scope, customer.SourceAccountID, customer.Industry, custOwnerID(0, customer)) {
		return false
	}
	origins, err := repository.CRMCustomerOrigins(ctx, customer)
	if err != nil || len(origins) == 0 {
		return false
	}
	for i := range origins {
		origin := &origins[i]
		if !s.permission.AllowsWrite(scope, origin.SourceAccountID, origin.Industry, custOwnerID(0, origin)) {
			return false
		}
	}
	return true
}

func (s *CustomerDedupeService) authorizeMergeLinks(ctx context.Context, scope CustomerDataScope, primary, secondary *model.Customer, relations *repository.CRMMergeRelations) error {
	if scope.AllAccounts {
		return nil
	}
	accounts, err := repository.LockCRMMergeAccounts(ctx, primary, secondary)
	if err != nil {
		return err
	}
	for _, company := range relations.Companies {
		if company.SourceAccountID != "" {
			accounts = append(accounts, repository.CRMMergeAccount{CustomerID: company.CustomerID, AccountID: company.SourceAccountID})
		}
	}
	for _, channel := range relations.Channels {
		if channel.AccountID != "" && channel.OneID == secondary.UnifiedID {
			accounts = append(accounts, repository.CRMMergeAccount{CustomerID: secondary.ID, AccountID: channel.AccountID})
		}
	}
	verified := make(map[repository.CRMMergeAccount]bool)
	for _, customer := range []*model.Customer{primary, secondary} {
		origins, err := repository.CRMCustomerOrigins(ctx, customer)
		if err != nil {
			return err
		}
		for _, origin := range origins {
			verified[repository.CRMMergeAccount{CustomerID: customer.ID, AccountID: dedupeAccount(scope, origin.SourceAccountID)}] = true
		}
	}
	for _, link := range accounts {
		link.AccountID = dedupeAccount(scope, link.AccountID)
		if verified[link] {
			continue
		}
		customer := secondary
		if link.CustomerID == primary.ID {
			customer = primary
		}
		if !s.permission.AllowsWrite(scope, link.AccountID, customer.Industry, custOwnerID(0, customer)) {
			return ErrCRMCustomerForbidden
		}
		verified[link] = true
	}
	return nil
}

func (s *CustomerDedupeService) Merge(ctx context.Context, scope CustomerDataScope, primaryID, secondaryID, _ string, reason, _ string) (merged *model.Customer, err error) {
	if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) || scope.UserID == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	actor := OperatorFromContext(ctx)
	if actor.UserID == 0 {
		actor = Operator{UserID: scope.UserID, Username: scope.OperatorName}
	}
	if actor.Username == "" {
		actor.Username = fmt.Sprintf("user-%d", actor.UserID)
	}
	ctx = WithOperator(ctx, actor)
	primaryID, secondaryID = strings.TrimSpace(primaryID), strings.TrimSpace(secondaryID)
	defer func() {
		RecordCRMAction(ctx, scope, "customer_merge", "customer", primaryID, err == nil, "manual")
	}()
	if primaryID == "" || secondaryID == "" || primaryID == secondaryID {
		return nil, ErrDedupeInvalidRequest
	}
	err = s.customers.WithTransaction(ctx, func(txCtx context.Context) error {
		primary, secondary, err := s.customers.LockMergeCustomers(txCtx, primaryID, secondaryID)
		if err != nil {
			return err
		}
		if !s.canMergeCustomer(txCtx, scope, primary) {
			return ErrCRMCustomerForbidden
		}
		if secondary == nil {
			old, err := repository.FindCRMMergeCustomer(txCtx, secondaryID)
			if err != nil || old.MergedIntoID != primaryID || !old.DeletedAt.Valid {
				return ErrCRMCustomerForbidden
			}
			merged = primary
			return nil
		}
		if !s.canMergeCustomer(txCtx, scope, secondary) {
			return ErrCRMCustomerForbidden
		}
		relations, err := repository.LoadCRMMergeRelations(txCtx, primary, secondary)
		if err != nil {
			return err
		}
		if err := s.authorizeMergeLinks(txCtx, scope, primary, secondary, relations); err != nil {
			return err
		}
		mergeID := fmt.Sprintf("cm_%d", time.Now().UnixNano())
		snapshot, err := s.buildMergeImpactSnapshot(txCtx, primary, secondary, mergeID)
		if err != nil {
			return fmt.Errorf("生成合并影响快照失败: %w", err)
		}
		snapshot.Relations.CRM = relations
		customerService := &CustomerService{repo: s.customers}
		if err := customerService.mergeLockedCustomers(txCtx, primary, secondary, relations); err != nil {
			return err
		}
		merged, err = s.scoped.GetByIDScoped(txCtx, primaryID)
		if err != nil {
			return err
		}
		snapshot.ConcurrencyVersion = merged.UpdatedAt.UTC().Format(time.RFC3339Nano)
		original, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		return s.mergeRepo.Create(txCtx, &model.CustomerMerge{
			MergeID: mergeID, OneID: merged.UnifiedID, PrimaryID: primaryID, SecondaryID: secondaryID,
			Action: "manual", Source: "crm/manual", RuleName: fmt.Sprintf("rule_v%d", snapshot.RuleVersion),
			Reason: reason, OriginalValues: string(original), OperatorID: actor.UserID, OperatorName: actor.Username,
		})
	})
	if err != nil {
		return nil, err
	}
	return merged, nil
}

func (s *CustomerDedupeService) ListMergeAudit(ctx context.Context, scope CustomerDataScope, customerID string) ([]*model.CustomerMerge, error) {
	if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) || scope.UserID == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	customer, err := repository.FindCRMMergeCustomer(ctx, customerID)
	if err != nil {
		return nil, ErrCRMCustomerForbidden
	}
	if customer.MergedIntoID != "" {
		customer, err = s.scoped.GetByIDScoped(ctx, customer.MergedIntoID)
		if err != nil {
			return nil, ErrCRMCustomerForbidden
		}
	}
	if !s.permission.CanAccess(scope, customer) {
		return nil, ErrCRMCustomerForbidden
	}
	origins, err := repository.CRMCustomerOrigins(ctx, customer)
	if err != nil {
		return nil, err
	}
	visible := make(map[string]bool)
	ids := make([]string, 0, len(origins))
	for i := range origins {
		if !s.permission.CanAccess(scope, &origins[i]) {
			return nil, ErrCRMCustomerForbidden
		}
		if !visible[origins[i].ID] {
			ids = append(ids, origins[i].ID)
			visible[origins[i].ID] = true
		}
	}
	if !visible[customerID] && !scope.AllAccounts {
		return nil, ErrCRMCustomerForbidden
	}
	rows, err := repository.ListCRMMergeHistory(ctx, ids)
	if err != nil || scope.AllAccounts {
		return rows, err
	}
	allowed := make([]*model.CustomerMerge, 0, len(rows))
	for _, row := range rows {
		if visible[row.PrimaryID] && visible[row.SecondaryID] {
			row.OriginalValues, row.Reason, row.OneID = "", "", ""
			allowed = append(allowed, row)
		}
	}
	return allowed, nil
}

func (s *CustomerDedupeService) writeAudit(ctx context.Context, primaryID, _, _, _ string) {
	RecordCRMAction(ctx, CustomerDataScope{UserID: OperatorFromContext(ctx).UserID}, "customer_merge_undo", "customer", primaryID, true, "undo")
}

func (s *CustomerService) mergeLockedCustomers(ctx context.Context, primary, secondary *model.Customer, relations *repository.CRMMergeRelations) error {
	if relations == nil {
		var err error
		relations, err = repository.LoadCRMMergeRelations(ctx, primary, secondary)
		if err != nil {
			return err
		}
	}
	if err := repository.SaveCRMOrigins(ctx, primary, secondary); err != nil {
		return err
	}
	if err := mergeCustomerFields(primary, secondary); err != nil {
		return err
	}
	if err := s.repo.LinkConsentIdentities(ctx, primary.UnifiedID, secondary.UnifiedID); err != nil {
		return fmt.Errorf("关联客户同意身份失败: %w", err)
	}
	if err := mergeCRMCompanies(ctx, primary, secondary, relations.Companies); err != nil {
		return err
	}
	if err := repository.ReassignCRMMergeTags(ctx, primary, secondary, relations); err != nil {
		return err
	}
	tags := model.ParseCRMTags(primary.Tags)
	for _, assignment := range relations.Tags {
		tags = append(tags, assignment.Tag)
	}
	for _, manual := range relations.ManualTags {
		tags = append(tags, manual.TagName)
	}
	if err := SetCustomerTags(primary, model.UniqueCRMTags(tags)); err != nil {
		return err
	}
	if err := s.repo.Update(ctx, primary); err != nil {
		return fmt.Errorf("更新主客户失败: %w", err)
	}
	if err := repository.ReassignCRMCustomerLinks(ctx, primary, secondary, relations); err != nil {
		return err
	}
	if secondary.UnifiedID != "" && secondary.UnifiedID != primary.UnifiedID {
		if err := s.repo.ReassignSessionOneID(ctx, secondary.UnifiedID, primary.UnifiedID); err != nil {
			return fmt.Errorf("迁移会话失败: %w", err)
		}
		if err := s.repo.ReassignDNCOneID(ctx, secondary.UnifiedID, primary.UnifiedID); err != nil {
			return fmt.Errorf("迁移 DNC 失败: %w", err)
		}
		if err := mergeCRMChannels(ctx, primary.UnifiedID, relations.Channels); err != nil {
			return err
		}
		for _, table := range []string{"customer_channels", "csat_surveys", "clues", "script_exposure_logs"} {
			if err := s.repo.ReassignOneID(ctx, table, secondary.UnifiedID, primary.UnifiedID); err != nil {
				return fmt.Errorf("迁移 %s 失败: %w", table, err)
			}
		}
	}
	if err := s.migrateCustomerEvents(ctx, secondary.ID, primary.ID); err != nil {
		return fmt.Errorf("迁移事件失败: %w", err)
	}
	if err := repository.SyncSupplyChainCustomerMerge(ctx, primary.ID, secondary.ID); err != nil {
		return fmt.Errorf("同步供应链客户合并失败: %w", err)
	}
	return s.repo.Delete(ctx, secondary.ID)
}

func mergeCRMCompanies(ctx context.Context, primary, secondary *model.Customer, rows []model.CustomerCompanyRelation) error {
	if len(rows) == 0 {
		if primary.CompanyID == nil {
			primary.CompanyID = secondary.CompanyID
		}
		return nil
	}
	type companyKey struct {
		id   int64
		role string
	}
	positions := make(map[companyKey]int)
	kept := make([]model.CustomerCompanyRelation, 0, len(rows))
	var removed []int64
	var selected *companyKey
	for _, customer := range []*model.Customer{primary, secondary} {
		for _, row := range rows {
			if row.CustomerID != customer.ID {
				continue
			}
			key := companyKey{row.CompanyID, row.RelationType}
			if row.IsPrimary && selected == nil {
				selected = &key
			}
			if _, exists := positions[key]; exists {
				removed = append(removed, row.ID)
				continue
			}
			if row.SourceAccountID == "" {
				row.SourceAccountID = customer.SourceAccountID
			}
			row.CustomerID, row.IsPrimary = primary.ID, false
			positions[key] = len(kept)
			kept = append(kept, row)
		}
	}
	primary.CompanyID = nil
	if selected != nil {
		kept[positions[*selected]].IsPrimary = true
		primary.CompanyID = &selected.id
	}
	return repository.ApplyCRMCompanyMerge(ctx, kept, removed)
}

func mergeCRMChannels(ctx context.Context, primaryOneID string, channels []model.CustomerChannel) error {
	byAccount := make(map[[2]string]model.CustomerChannel)
	var removed []uint
	for _, row := range channels {
		key := [2]string{row.GroupCode, row.AccountID}
		previous, exists := byAccount[key]
		if !exists {
			byAccount[key] = row
			continue
		}
		if previous.ChannelUserID == "" && row.ChannelUserID != "" || (previous.ChannelUserID == "") == (row.ChannelUserID == "") && row.OneID == primaryOneID {
			previous, row = row, previous
		}
		byAccount[key] = previous
		removed = append(removed, row.ID)
	}
	return repository.ApplyCRMChannelMerge(ctx, removed)
}
