package repository

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenancyidx"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CRMMergeRelations struct {
	Companies  []model.CustomerCompanyRelation `json:"companies,omitempty"`
	Tags       []model.CustomerTagAssignment   `json:"tags,omitempty"`
	ManualTags []model.UserTag                 `json:"manual_tags,omitempty"`
	Channels   []model.CustomerChannel         `json:"channels,omitempty"`
	Counts     map[string]int64                `json:"counts"`
}

type CRMMergeAccount struct {
	CustomerID string
	AccountID  string
}

func LockCRMMergeAccounts(ctx context.Context, primary, secondary *model.Customer) ([]CRMMergeAccount, error) {
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return nil, err
	}
	linked := []CRMMergeAccount{}
	ids := []string{primary.ID, secondary.ID}
	for _, table := range []string{"contacts", "suppliers", "service_providers", "followup_records", "follow_up_reminders", "clues"} {
		if !tenancyidx.IsTenantTable(table) {
			continue
		}
		query := tx.Table(table).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND customer_id IN ?", tid, ids)
		if table != "follow_up_reminders" {
			query = query.Where("deleted_at IS NULL")
		}
		switch table {
		case "contacts", "suppliers", "service_providers":
			query = query.Select("customer_id, channel_account_id::text AS account_id").Where("channel_account_id IS NOT NULL")
		default:
			query = query.Select("customer_id, source_account_id AS account_id").Where("source_account_id <> ''")
		}
		var accounts []CRMMergeAccount
		if err := query.Order("id").Find(&accounts).Error; err != nil {
			return nil, err
		}
		linked = append(linked, accounts...)
	}
	if secondary.UnifiedID != "" {
		var accounts []string
		if err := tx.Model(&model.CustomerSession{}).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND one_id = ? AND account_id <> ''", tid, secondary.UnifiedID).Order("id").Pluck("account_id", &accounts).Error; err != nil {
			return nil, err
		}
		for _, ref := range accounts {
			linked = append(linked, CRMMergeAccount{CustomerID: secondary.ID, AccountID: ref})
		}
	}
	return linked, nil
}

func crmMergeTransaction(ctx context.Context) (*gorm.DB, uint, error) {
	tx, ok := ctx.Value(txContextKey{}).(*gorm.DB)
	tid := tenant.WriteTenantID(ctx)
	if !ok || tx == nil || tid == 0 {
		return nil, 0, errors.New("客户关系迁移缺少合并事务或租户")
	}
	return tx.WithContext(ctx), tid, nil
}

func CountCRMMergeRelations(ctx context.Context, customerID, oneID string) (events, sessions, dnc int64, err error) {
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	if err := tx.Model(&model.CustomerEvent{}).Where("tenant_id = ? AND customer_id = ?", tid, customerID).Count(&events).Error; err != nil || oneID == "" {
		return events, 0, 0, err
	}
	if err := tx.Model(&model.CustomerSession{}).Where("tenant_id = ? AND one_id = ?", tid, oneID).Count(&sessions).Error; err != nil {
		return 0, 0, 0, err
	}
	err = tx.Model(&model.CustomerDoNotContact{}).Where("tenant_id = ? AND one_id = ?", tid, oneID).Count(&dnc).Error
	return events, sessions, dnc, err
}

func crmMergeAccountIDs(ctx context.Context, tx *gorm.DB, tid uint, customers ...*model.Customer) (map[string]uint, error) {
	accounts := make(map[string]uint)
	var aliases []string
	for _, customer := range customers {
		ref := customer.SourceAccountID
		if ref == "" {
			continue
		}
		if id, err := strconv.ParseUint(ref, 10, strconv.IntSize); err == nil {
			if strconv.FormatUint(id, 10) == ref {
				accounts[ref] = uint(id)
			}
		} else {
			aliases = append(aliases, ref)
		}
	}
	if len(aliases) == 0 || !tenancyidx.IsTenantTable("channel_accounts") {
		return accounts, nil
	}
	var ids []uint
	if err := tx.Model(&model.ChannelAccount{}).Where("tenant_id = ?", tid).
		Where("identify_code IN ? OR (prev_code IN ? AND prev_valid_until > ?)", aliases, aliases, time.Now()).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	refs, err := (&channelAccountRepo{db: tx}).GetCRMSourceReferences(ctx, tid, ids)
	if err != nil {
		return nil, err
	}
	for id, names := range refs {
		for _, name := range names {
			accounts[name] = id
		}
	}
	return accounts, nil
}

func LoadCRMMergeRelations(ctx context.Context, primary, secondary *model.Customer) (*CRMMergeRelations, error) {
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return nil, err
	}
	rows := &CRMMergeRelations{Counts: make(map[string]int64)}
	ids := []string{primary.ID, secondary.ID}
	locked := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ?", tid).Order("id").Session(&gorm.Session{})
	if tenancyidx.IsTenantTable("customer_company_relations") {
		if err := locked.Where("customer_id IN ? AND deleted_at IS NULL", ids).Find(&rows.Companies).Error; err != nil {
			return nil, err
		}
	}
	if tenancyidx.IsTenantTable("customer_tag_assignments") {
		if err := locked.Where("customer_id IN ?", ids).Find(&rows.Tags).Error; err != nil {
			return nil, err
		}
	}
	if tenancyidx.IsTenantTable("user_tags") {
		if err := locked.Where("user_id IN ?", ids).Find(&rows.ManualTags).Error; err != nil {
			return nil, err
		}
	}
	if err := locked.Where("one_id <> '' AND one_id IN ?", []string{primary.UnifiedID, secondary.UnifiedID}).Find(&rows.Channels).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func ApplyCRMCompanyMerge(ctx context.Context, retained []model.CustomerCompanyRelation, removed []int64) error {
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return err
	}
	if len(removed) > 0 {
		if err := tx.Model(&model.CustomerCompanyRelation{}).Where("tenant_id = ? AND id IN ?", tid, removed).
			Updates(map[string]any{"deleted_at": time.Now(), "is_primary": false}).Error; err != nil {
			return err
		}
	}
	for _, relation := range retained {
		if err := tx.Model(&model.CustomerCompanyRelation{}).Where("tenant_id = ? AND id = ? AND deleted_at IS NULL", tid, relation.ID).
			Select("customer_id", "source_account_id", "is_primary").Updates(&relation).Error; err != nil {
			return err
		}
	}
	return nil
}

func ApplyCRMChannelMerge(ctx context.Context, discarded []uint) error {
	if len(discarded) == 0 {
		return nil
	}
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return err
	}
	return tx.Where("tenant_id = ? AND id IN ?", tid, discarded).Delete(&model.CustomerChannel{}).Error
}

func ReassignCRMMergeTags(ctx context.Context, primary, secondary *model.Customer, rows *CRMMergeRelations) error {
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return err
	}
	byName := make(map[string]*model.CustomerTagAssignment)
	manual := make(map[string]bool)
	for _, assignment := range rows.Tags {
		if assignment.CustomerID == primary.ID {
			byName[strings.ToLower(strings.TrimSpace(assignment.Tag))] = &assignment
		}
	}
	for _, assignment := range rows.Tags {
		if assignment.CustomerID != secondary.ID {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(assignment.Tag))
		if existing := byName[key]; existing != nil {
			MergeCRMTagAssignment(existing, &assignment)
			if err := saveCRMTagAssignment(tx, existing); err != nil {
				return err
			}
			if err := tx.Where("tenant_id = ? AND customer_id = ?", tid, secondary.ID).Delete(&assignment).Error; err != nil {
				return err
			}
			continue
		}
		if err := tx.Model(&assignment).Where("tenant_id = ? AND customer_id = ?", tid, secondary.ID).Update("customer_id", primary.ID).Error; err != nil {
			return err
		}
		assignment.CustomerID = primary.ID
		byName[key] = &assignment
	}
	for _, tag := range rows.ManualTags {
		if tag.UserID == primary.ID {
			manual[strings.ToLower(strings.TrimSpace(tag.TagName))] = true
		}
	}
	for _, tag := range rows.ManualTags {
		if tag.UserID == primary.ID {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(tag.TagName))
		query := tx.Model(&tag).Where("tenant_id = ? AND user_id = ?", tid, secondary.ID)
		if manual[key] {
			err = query.Delete(&tag).Error
		} else {
			err = query.Update("user_id", primary.ID).Error
			manual[key] = true
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func ReassignCRMCustomerLinks(ctx context.Context, primary, secondary *model.Customer, rows *CRMMergeRelations) error {
	tx, tid, err := crmMergeTransaction(ctx)
	if err != nil {
		return err
	}
	accounts, err := crmMergeAccountIDs(ctx, tx, tid, primary, secondary)
	if err != nil {
		return err
	}
	for _, table := range []string{"contacts", "suppliers", "service_providers", "followup_records", "follow_up_reminders", "clues", "script_exposure_logs", "opportunities"} {
		if !tenancyidx.IsTenantTable(table) {
			continue
		}
		for _, customer := range []*model.Customer{primary, secondary} {
			query := tx.Table(table).Where("tenant_id = ? AND customer_id = ?", tid, customer.ID)
			updates := make(map[string]any)
			if customer == secondary {
				updates["customer_id"] = primary.ID
			}
			switch table {
			case "contacts", "suppliers", "service_providers":
				query = query.Where("deleted_at IS NULL")
				if account := accounts[customer.SourceAccountID]; account != 0 {
					updates["channel_account_id"] = gorm.Expr("COALESCE(channel_account_id, ?)", account)
				}
			case "followup_records", "follow_up_reminders", "clues":
				if table != "follow_up_reminders" {
					query = query.Where("deleted_at IS NULL")
				}
				updates["source_account_id"] = gorm.Expr("COALESCE(NULLIF(source_account_id, ''), ?)", customer.SourceAccountID)
			case "opportunities":
				if customer.UnifiedID != "" {
					updates["one_id"] = gorm.Expr("COALESCE(NULLIF(one_id, ''), ?)", customer.UnifiedID)
				}
			}
			if len(updates) == 0 {
				continue
			}
			result := query.Updates(updates)
			if result.Error != nil {
				return result.Error
			}
			if customer == secondary {
				rows.Counts[table] = result.RowsAffected
			}
		}
	}
	if err := tx.Unscoped().Model(&model.Customer{}).Where("tenant_id = ? AND merged_into_id = ?", tid, secondary.ID).UpdateColumn("merged_into_id", primary.ID).Error; err != nil {
		return err
	}
	return tx.Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", tid, secondary.ID).UpdateColumn("merged_into_id", primary.ID).Error
}

func FindCRMMergeCustomer(ctx context.Context, id string) (*model.Customer, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || id == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var row model.Customer
	err := dbFromCtx(ctx).Unscoped().Where("tenant_id = ? AND id = ? AND (deleted_at IS NULL OR merged_into_id <> '')", tid, id).First(&row).Error
	return &row, err
}

func ListCRMMergeHistory(ctx context.Context, ids []string) ([]*model.CustomerMerge, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || len(ids) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var rows []*model.CustomerMerge
	err := dbFromCtx(ctx).Where("tenant_id = ? AND (primary_id IN ? OR secondary_id IN ?)", tid, ids, ids).
		Order("created_at DESC, id DESC").Limit(100).Find(&rows).Error
	return rows, err
}
