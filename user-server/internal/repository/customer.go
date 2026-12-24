package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	_utils "hivemtk-user/internal/pkg/utils"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type txContextKey struct{}

func dbFromCtx(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok && tx != nil {
		return tx
	}
	return _db.GetDB().WithContext(ctx)
}

// CustomerRepository defines the interface for customer data access
type CustomerRepository interface {
	Create(ctx context.Context, customer *model.Customer) error
	GetByID(ctx context.Context, id string) (*model.Customer, error)
	GetByUnifiedID(ctx context.Context, unifiedID string) (*model.Customer, error)
	GetByPhone(ctx context.Context, phone string) (*model.Customer, error)
	GetByEmail(ctx context.Context, email string) (*model.Customer, error)
	GetByWechatOpenID(ctx context.Context, openID string) (*model.Customer, error)
	GetByDouyinOpenID(ctx context.Context, openID string) (*model.Customer, error)
	Update(ctx context.Context, customer *model.Customer) error
	Delete(ctx context.Context, id string) error
	List(ctx context.Context, page, limit int, keyword string) ([]*model.Customer, int64, error)
	// ListKeyset 使用 keyset（cursor）分页读取客户列表。
	// cursor 为空表示首页；返回的 nextCursor 为空表示已到末页。
	ListKeyset(ctx context.Context, cursor string, limit int, keyword string) ([]*model.Customer, int64, string, error)
	FindByIdentity(ctx context.Context, phone, email, wechatOpenID, douyinOpenID, xiaohongshuID string) (*model.Customer, error)
	FindByIdentityAll(ctx context.Context, phone, email, wechatOpenID, douyinOpenID, xiaohongshuID string) ([]*model.Customer, error)
	CountNotEmpty(ctx context.Context, fieldName string) (int64, error)
	CountMultiIdentity(ctx context.Context) (int64, error)
	ListByIDs(ctx context.Context, ids []string) (map[string]*model.Customer, error)
	GetByXiaohongshuID(ctx context.Context, xhsID string) (*model.Customer, error)
	SearchByFilter(ctx context.Context, filter CustomerSearchFilter) (items []*model.Customer, total int64, err error)
	ReassignSessionOneID(ctx context.Context, oldOneID, newOneID string) error

	ReassignOneID(ctx context.Context, table, oldOneID, newOneID string) error

	ReassignDNCOneID(ctx context.Context, oldOneID, newOneID string) error

	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
	LockMergeCustomers(ctx context.Context, primaryID, secondaryID string) (*model.Customer, *model.Customer, error)
	LinkConsentIdentities(ctx context.Context, leftOneID, rightOneID string) error
}

// CustomerTagWriter 是 CustomerRepository 的原子标签写入窄切片。
//
// 刻意不并入 CustomerRepository：该接口已有大量测试桩实现（同 CRMCustomerRepository
// 口径），扩接口会连锁改桩；AutoTagger 通过类型断言取用本能力。
type CustomerTagWriter interface {
	// ApplyTagChange 在行锁保护下把 add/remove 增量合并进最新 tags 并写回，
	// 返回合并后的最终标签。客户不存在（含并发软删）返回 gorm.ErrRecordNotFound，
	// 绝不回退 INSERT。
	ApplyTagChange(ctx context.Context, customerID string, add, remove []string) ([]string, error)
}

// CustomerSearchFilter 客户搜索过滤条件（CustomerRepository.SearchByFilter 入参）
//
// 字段语义对应 customer.segment 工具的 args：
//   - Tag: tags::jsonb @> '["tag"]' 匹配（PostgreSQL JSON 数组包含）
//   - RFMMin/RFMMax: rfm_score 范围（含两端）
//   - ChurnRisk: churn_risk 等值匹配（low/medium/high）
//   - CreatedAfter/CreatedBefore: created_at 范围（RFC3339 字符串）
//   - Page/PageSize: 分页参数（1-based，PageSize 上限 100）
type CustomerSearchFilter struct {
	Tag           string
	RFMMin        int
	RFMMax        int
	HasRFMMin     bool
	HasRFMMax     bool
	ChurnRisk     string
	CreatedAfter  string
	CreatedBefore string
	Page          int
	PageSize      int
}

type customerRepository struct{}

// NewCustomerRepository creates a new CustomerRepository instance
func NewCustomerRepository() CustomerRepository {
	return &customerRepository{}
}

// LockMergeCustomers 在合并事务内按稳定顺序锁定客户，避免并发合并使用陈旧身份。
func (r *customerRepository) LockMergeCustomers(ctx context.Context, primaryID, secondaryID string) (*model.Customer, *model.Customer, error) {
	tx, ok := ctx.Value(txContextKey{}).(*gorm.DB)
	if !ok || tx == nil {
		return nil, nil, errors.New("客户合并必须在事务内执行")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return nil, nil, errors.New("客户合并缺少租户上下文")
	}
	var customers []*model.Customer
	if err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id IN ?", tenantID, []string{primaryID, secondaryID}).
		Order("id ASC").Find(&customers).Error; err != nil {
		return nil, nil, err
	}
	var primary, secondary *model.Customer
	for _, customer := range customers {
		if customer.ID == primaryID {
			primary = customer
		}
		if customer.ID == secondaryID {
			secondary = customer
		}
	}
	return primary, secondary, nil
}

// LinkConsentIdentities 与客户合并共用事务，只追加身份关联，原事实保持不变。
func (r *customerRepository) LinkConsentIdentities(ctx context.Context, leftOneID, rightOneID string) error {
	tx, ok := ctx.Value(txContextKey{}).(*gorm.DB)
	if !ok || tx == nil {
		return errors.New("同意身份关联必须在客户合并事务内执行")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return errors.New("同意身份关联缺少租户上下文")
	}
	if leftOneID == "" || rightOneID == "" || leftOneID == rightOneID {
		return nil
	}
	if leftOneID > rightOneID {
		leftOneID, rightOneID = rightOneID, leftOneID
	}
	link := model.ContactConsentIdentityLink{TenantID: tenantID, LeftOneID: leftOneID, RightOneID: rightOneID}
	return tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&link).Error
}

func (r *customerRepository) Create(ctx context.Context, customer *model.Customer) error {
	return dbFromCtx(ctx).Create(customer).Error
}

func (r *customerRepository) GetByID(ctx context.Context, id string) (*model.Customer, error) {
	var customer model.Customer
	if err := dbFromCtx(ctx).First(&customer, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &customer, nil
}

func (r *customerRepository) GetByUnifiedID(ctx context.Context, unifiedID string) (*model.Customer, error) {
	var customer model.Customer
	if err := dbFromCtx(ctx).First(&customer, "unified_id = ?", unifiedID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &customer, nil
}

func (r *customerRepository) GetByPhone(ctx context.Context, phone string) (*model.Customer, error) {
	var customer model.Customer
	if err := dbFromCtx(ctx).First(&customer, "phone = ?", phone).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &customer, nil
}

func (r *customerRepository) GetByEmail(ctx context.Context, email string) (*model.Customer, error) {
	var customer model.Customer
	if err := dbFromCtx(ctx).First(&customer, "email = ?", email).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &customer, nil
}

func (r *customerRepository) GetByWechatOpenID(ctx context.Context, openID string) (*model.Customer, error) {
	var customer model.Customer
	if err := dbFromCtx(ctx).First(&customer, "wechat_open_id = ?", openID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &customer, nil
}

func (r *customerRepository) GetByDouyinOpenID(ctx context.Context, openID string) (*model.Customer, error) {
	var customer model.Customer
	if err := dbFromCtx(ctx).First(&customer, "douyin_open_id = ?", openID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &customer, nil
}

// Update 整行回写客户主表（调用方先 Get 再改字段）。
//
// 走 saveWholeRow：客户已被合并删除、或 id 属于别的租户时，裸 Save 不是静默成功，
// 而是回退成 INSERT 凭空插一条新行；这里翻成 ErrRecordNotFound 由上层映射 404。
func (r *customerRepository) Update(ctx context.Context, customer *model.Customer) error {
	return saveWholeRow(dbFromCtx(ctx), customer)
}

// maxCustomerTagsPerCustomer 单客户标签上限。规则/事件驱动会持续追加标签，
// 没有上限时 tags 文本与按标签过滤的查询都会被无界增长拖垮；超限只丢新增，
// 既有标签原样保留（不破坏历史数据）。
const maxCustomerTagsPerCustomer = 200

// ApplyTagChange 原子增删客户标签（F-S076-01）。
//
// 旧实现是 GetByID → 改内存 → Update 整行回写：两个事件并发打标时后写覆盖先写，
// 标签静默丢失；整行回写还会覆盖并发修改的 RFM/负责人，并把读后被删除的客户复活。
// 这里改为锁行 + 单列 UPDATE，只写 tags：
//   - SELECT ... FOR UPDATE 锁住客户行，同一客户的并发打标串行化；
//   - 增删只作用于锁内读到的最新 tags，不再整行回写其他列；
//   - UPDATE 显式带 deleted_at IS NULL（GORM 软删条件也会附加），并发删除的客户
//     不会被写回/复活，命中 0 行按 gorm.ErrRecordNotFound 上报。
func (r *customerRepository) ApplyTagChange(ctx context.Context, customerID string, add, remove []string) ([]string, error) {
	if customerID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var final []string
	err := dbFromCtx(ctx).Transaction(func(tx *gorm.DB) error {
		var customer model.Customer
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", customerID).First(&customer).Error; err != nil {
			return err
		}
		merged := mergeCustomerTags(model.GetCustomerTags(&customer), add, remove)
		if err := model.SetCustomerTags(&customer, merged); err != nil {
			return err
		}
		res := tx.Model(&model.Customer{}).
			Where("id = ? AND deleted_at IS NULL", customerID).
			Update("tags", customer.Tags)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		final = merged
		return nil
	})
	if err != nil {
		return nil, err
	}
	return final, nil
}

// mergeCustomerTags 在现有标签上应用删除与新增：去重、忽略空串，新增按字典序
// 保证并发写出的结果稳定，超过上限后只丢弃新增。
func mergeCustomerTags(existing, add, remove []string) []string {
	removeSet := make(map[string]bool, len(remove))
	for _, tag := range remove {
		if tag != "" {
			removeSet[tag] = true
		}
	}
	seen := make(map[string]bool, len(existing)+len(add))
	merged := make([]string, 0, len(existing)+len(add))
	for _, tag := range existing {
		if tag == "" || removeSet[tag] || seen[tag] {
			continue
		}
		seen[tag] = true
		merged = append(merged, tag)
	}
	// 先删后加：同一标签既命中移除条件又命中规则时，以新增为准（与旧实现顺序一致）。
	addSorted := append([]string(nil), add...)
	sort.Strings(addSorted)
	for _, tag := range addSorted {
		if tag == "" || seen[tag] {
			continue
		}
		if len(merged) >= maxCustomerTagsPerCustomer {
			break
		}
		seen[tag] = true
		merged = append(merged, tag)
	}
	return merged
}

// Delete 软删除客户；命中 0 行即客户不存在（已删/别租户）。
func (r *customerRepository) Delete(ctx context.Context, id string) error {
	res := dbFromCtx(ctx).Delete(&model.Customer{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *customerRepository) List(ctx context.Context, page, limit int, keyword string) ([]*model.Customer, int64, error) {
	var customers []*model.Customer
	var total int64

	// page/limit 来自查询参数：page=0 会拼出负 OFFSET 让 PG 直接报错、
	// limit=0 会发成 LIMIT 0 让列表恒空，这里统一夹取。
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 20
	}

	offset := (page - 1) * limit
	q := dbFromCtx(ctx).Model(&model.Customer{})

	kw := strings.TrimSpace(keyword)
	if kw != "" {
		like := "%" + kw + "%"
		q = q.Where("phone LIKE ? OR email LIKE ? OR unified_id LIKE ?", like, like, like)
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if err := q.Offset(offset).Limit(limit).Order("created_at DESC, id DESC").Find(&customers).Error; err != nil {
		return nil, 0, err
	}

	return customers, total, nil
}

// ListBySourceScope filters customers by authorized business-account source IDs.
// When allAccounts is false and allowedIDs is empty, it returns an empty result
// (fail-closed). This is a concrete helper used by PR-5 scope wiring; it is not
// part of the CustomerRepository interface to keep the change backward compatible.
func (r *customerRepository) ListBySourceScope(ctx context.Context, page, limit int, keyword string, allowedIDs []string, allAccounts bool) ([]*model.Customer, int64, error) {
	if !allAccounts && len(allowedIDs) == 0 {
		return []*model.Customer{}, 0, nil
	}
	var customers []*model.Customer
	var total int64

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 20
	}

	offset := (page - 1) * limit
	q := dbFromCtx(ctx).Model(&model.Customer{})
	if !allAccounts {
		q = q.Where("source_account_id IN ?", allowedIDs)
	}

	kw := strings.TrimSpace(keyword)
	if kw != "" {
		like := "%" + kw + "%"
		q = q.Where("phone LIKE ? OR email LIKE ? OR unified_id LIKE ?", like, like, like)
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Offset(offset).Limit(limit).Order("created_at DESC, id DESC").Find(&customers).Error; err != nil {
		return nil, 0, err
	}
	return customers, total, nil
}

// ListKeyset 使用 keyset（cursor）分页读取客户列表。
//
// 排序统一为 created_at DESC, id DESC（复合游标）。customer.id 为 uuid 字符串，
// 因此游标使用 utils.EncodeStringIDCursor 编码 (created_at, id)，行值比较走
// (created_at, id) < (?, ?)。多取 1 条用于判断是否还有下一页。
func (r *customerRepository) ListKeyset(ctx context.Context, cursor string, limit int, keyword string) ([]*model.Customer, int64, string, error) {
	var customers []*model.Customer
	var total int64

	if limit <= 0 {
		limit = 20
	}

	q := dbFromCtx(ctx).Model(&model.Customer{})

	kw := strings.TrimSpace(keyword)
	if kw != "" {
		like := "%" + kw + "%"
		q = q.Where("phone LIKE ? OR email LIKE ? OR unified_id LIKE ?", like, like, like)
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, "", err
	}

	if cursor != "" {
		ts, id, ok := _utils.DecodeStringIDCursor(cursor)
		if !ok {
			return nil, 0, "", fmt.Errorf("invalid cursor: %s", cursor)
		}
		q = q.Where("(created_at, id) < (?, ?)", ts, id)
	}

	if err := q.Order("created_at DESC, id DESC").Limit(limit + 1).Find(&customers).Error; err != nil {
		return nil, 0, "", err
	}

	nextCursor := ""
	if len(customers) > limit {
		last := customers[limit-1]
		customers = customers[:limit]
		nextCursor = _utils.EncodeStringIDCursor(last.CreatedAt, last.ID)
	}

	return customers, total, nextCursor, nil
}

// ListKeysetBySourceScope is the scope-aware variant of ListKeyset.
// When allAccounts is false and allowedIDs is empty, it returns an empty result (fail-closed).
func (r *customerRepository) ListKeysetBySourceScope(ctx context.Context, cursor string, limit int, keyword string, allowedIDs []string, allAccounts bool) ([]*model.Customer, int64, string, error) {
	if !allAccounts && len(allowedIDs) == 0 {
		return []*model.Customer{}, 0, "", nil
	}
	var customers []*model.Customer
	var total int64

	if limit <= 0 {
		limit = 20
	}

	q := dbFromCtx(ctx).Model(&model.Customer{})
	if !allAccounts {
		q = q.Where("source_account_id IN ?", allowedIDs)
	}

	kw := strings.TrimSpace(keyword)
	if kw != "" {
		like := "%" + kw + "%"
		q = q.Where("phone LIKE ? OR email LIKE ? OR unified_id LIKE ?", like, like, like)
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, "", err
	}

	if cursor != "" {
		ts, id, ok := _utils.DecodeStringIDCursor(cursor)
		if !ok {
			return nil, 0, "", fmt.Errorf("invalid cursor: %s", cursor)
		}
		q = q.Where("(created_at, id) < (?, ?)", ts, id)
	}

	if err := q.Order("created_at DESC, id DESC").Limit(limit + 1).Find(&customers).Error; err != nil {
		return nil, 0, "", err
	}

	nextCursor := ""
	if len(customers) > limit {
		last := customers[limit-1]
		customers = customers[:limit]
		nextCursor = _utils.EncodeStringIDCursor(last.CreatedAt, last.ID)
	}

	return customers, total, nextCursor, nil
}

func (r *customerRepository) FindByIdentity(ctx context.Context, phone, email, wechatOpenID, douyinOpenID, xiaohongshuID string) (*model.Customer, error) {
	var customer model.Customer
	query := dbFromCtx(ctx)

	conditions := ""
	args := []any{}

	if phone != "" {
		conditions += "phone = ? OR "
		args = append(args, phone)
	}
	if email != "" {
		conditions += "email = ? OR "
		args = append(args, email)
	}
	if wechatOpenID != "" {
		conditions += "wechat_open_id = ? OR "
		args = append(args, wechatOpenID)
	}
	if douyinOpenID != "" {
		conditions += "douyin_open_id = ? OR "
		args = append(args, douyinOpenID)
	}
	if xiaohongshuID != "" {
		conditions += "xiaohongshu_id = ? OR "
		args = append(args, xiaohongshuID)
	}

	if conditions == "" {
		return nil, nil
	}

	conditions = conditions[:len(conditions)-4]

	if err := query.Where(conditions, args...).First(&customer).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return &customer, nil
}

func (r *customerRepository) FindByIdentityAll(ctx context.Context, phone, email, wechatOpenID, douyinOpenID, xiaohongshuID string) ([]*model.Customer, error) {
	query := dbFromCtx(ctx)

	conditions := ""
	args := []any{}

	if phone != "" {
		conditions += "phone = ? OR "
		args = append(args, phone)
	}
	if email != "" {
		conditions += "email = ? OR "
		args = append(args, email)
	}
	if wechatOpenID != "" {
		conditions += "wechat_open_id = ? OR "
		args = append(args, wechatOpenID)
	}
	if douyinOpenID != "" {
		conditions += "douyin_open_id = ? OR "
		args = append(args, douyinOpenID)
	}
	if xiaohongshuID != "" {
		conditions += "xiaohongshu_id = ? OR "
		args = append(args, xiaohongshuID)
	}

	if conditions == "" {
		return nil, nil
	}
	conditions = conditions[:len(conditions)-4]

	var customers []*model.Customer
	if err := query.Where(conditions, args...).Find(&customers).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return customers, nil
}

// CountAll 返回当前租户未删除客户总数。供客户旅程总览把“尚未进入旅程索引”
// 的客户补成陌生客户，避免总览读数远小于客户 360。
func (r *customerRepository) CountAll(ctx context.Context) (int64, error) {
	if _db.GetDB() == nil {
		return 0, errors.New("customer store unavailable")
	}
	var n int64
	if err := dbFromCtx(ctx).Model(&model.Customer{}).Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

func (r *customerRepository) CountNotEmpty(ctx context.Context, fieldName string) (int64, error) {
	if fieldName == "" {
		return 0, nil
	}
	var n int64
	allowed := map[string]bool{
		"phone":          true,
		"email":          true,
		"wechat_open_id": true,
		"douyin_open_id": true,
		"xiaohongshu_id": true,
	}
	if !allowed[fieldName] {
		return 0, nil
	}
	stmt := fieldName + " <> '' AND " + fieldName + " IS NOT NULL"
	if err := dbFromCtx(ctx).Model(&model.Customer{}).Where(stmt).Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

func (r *customerRepository) CountMultiIdentity(ctx context.Context) (int64, error) {
	expr := "(CASE WHEN phone IS NOT NULL AND phone <> '' THEN 1 ELSE 0 END) + " +
		"(CASE WHEN email IS NOT NULL AND email <> '' THEN 1 ELSE 0 END) + " +
		"(CASE WHEN wechat_open_id IS NOT NULL AND wechat_open_id <> '' THEN 1 ELSE 0 END) + " +
		"(CASE WHEN douyin_open_id IS NOT NULL AND douyin_open_id <> '' THEN 1 ELSE 0 END) + " +
		"(CASE WHEN xiaohongshu_id IS NOT NULL AND xiaohongshu_id <> '' THEN 1 ELSE 0 END)"
	var n int64
	if err := dbFromCtx(ctx).Model(&model.Customer{}).
		Where(expr + " >= 2").
		Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

func (r *customerRepository) ReassignSessionOneID(ctx context.Context, oldOneID, newOneID string) error {
	if oldOneID == "" || newOneID == "" || oldOneID == newOneID {
		return nil
	}
	return dbFromCtx(ctx).
		Table("customer_sessions").
		Where("tenant_id = ? AND one_id = ?", tenant.WriteTenantID(ctx), oldOneID).
		Update("one_id", newOneID).Error
}

func (r *customerRepository) ReassignOneID(ctx context.Context, table, oldOneID, newOneID string) error {
	if table == "" || oldOneID == "" || newOneID == "" || oldOneID == newOneID {
		return nil
	}
	return dbFromCtx(ctx).
		Table(table).
		Where("tenant_id = ? AND one_id = ?", tenant.WriteTenantID(ctx), oldOneID).
		Update("one_id", newOneID).Error
}

func (r *customerRepository) ReassignDNCOneID(ctx context.Context, oldOneID, newOneID string) error {
	if oldOneID == "" || newOneID == "" || oldOneID == newOneID {
		return nil
	}
	db := dbFromCtx(ctx)

	dupSubQuery := db.
		Table("customer_do_not_contact").
		Where("tenant_id = ? AND one_id = ?", tenant.WriteTenantID(ctx), oldOneID).
		Select("group_code")
	if err := db.
		Table("customer_do_not_contact").
		Where("tenant_id = ? AND one_id = ? AND group_code IN (?)", tenant.WriteTenantID(ctx), newOneID, dupSubQuery).
		Delete(nil).Error; err != nil {
		return fmt.Errorf("delete duplicate DNC rows: %w", err)
	}

	return db.
		Table("customer_do_not_contact").
		Where("tenant_id = ? AND one_id = ?", tenant.WriteTenantID(ctx), oldOneID).
		Update("one_id", newOneID).Error
}

func (r *customerRepository) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return dbFromCtx(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := context.WithValue(ctx, txContextKey{}, tx)
		return fn(txCtx)
	})
}

func (r *customerRepository) ListByIDs(ctx context.Context, ids []string) (map[string]*model.Customer, error) {
	result := make(map[string]*model.Customer, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result, nil
	}
	var customers []*model.Customer
	if err := dbFromCtx(ctx).Where("id IN ?", unique).Find(&customers).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	for _, c := range customers {
		result[c.ID] = c
	}
	return result, nil
}

func (r *customerRepository) GetByXiaohongshuID(ctx context.Context, xhsID string) (*model.Customer, error) {
	if xhsID == "" {
		return nil, nil
	}
	var customer model.Customer
	if err := dbFromCtx(ctx).Where("xiaohongshu_id = ?", xhsID).First(&customer).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &customer, nil
}

func (r *customerRepository) SearchByFilter(ctx context.Context, filter CustomerSearchFilter) ([]*model.Customer, int64, error) {
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	q := dbFromCtx(ctx).Model(&model.Customer{})

	if filter.Tag != "" {
		// 不能手拼 `["..."]`：JSON 字符串不允许裸控制字符（\n/\t/未配对代理），
		// 手写转义只处理 '"' 和 '\'，标签里带换行就会让 PG 以
		// 22P02 invalid input syntax for type json 拒掉整条分段查询。
		tagJSON, err := json.Marshal([]string{filter.Tag})
		if err != nil {
			return nil, 0, err
		}
		q = q.Where("tags::jsonb @> ?", string(tagJSON))
	}
	if filter.HasRFMMin {
		q = q.Where("rfm_score >= ?", filter.RFMMin)
	}
	if filter.HasRFMMax {
		q = q.Where("rfm_score <= ?", filter.RFMMax)
	}
	if filter.ChurnRisk != "" {
		q = q.Where("churn_risk = ?", filter.ChurnRisk)
	}
	if filter.CreatedAfter != "" {
		q = q.Where("created_at >= ?", filter.CreatedAfter)
	}
	if filter.CreatedBefore != "" {
		q = q.Where("created_at <= ?", filter.CreatedBefore)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	var customers []*model.Customer
	if err := q.Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(pageSize).
		Find(&customers).Error; err != nil {
		return nil, 0, err
	}
	return customers, total, nil
}
