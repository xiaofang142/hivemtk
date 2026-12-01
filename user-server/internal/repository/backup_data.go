package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

type BackupDataRepository interface {
	DumpClues(ctx context.Context) (json.RawMessage, error)
	DumpUsers(ctx context.Context) (json.RawMessage, error)
	DumpShortLinks(ctx context.Context) (json.RawMessage, error)
	DumpTable(ctx context.Context, table string) (json.RawMessage, error)
	ClueExists(ctx context.Context, tenantID uint, id string) (bool, error)
	RestoreClue(ctx context.Context, row map[string]any) error
	UserExistsByUsername(ctx context.Context, tenantID uint, username string) (bool, error)
	RestoreUser(ctx context.Context, row map[string]any) error
	ShortLinkExistsByCode(ctx context.Context, tenantID uint, code string) (bool, error)
	RestoreShortLink(ctx context.Context, row map[string]any) error
	RestoreTable(ctx context.Context, tableName string, rows []map[string]any) error
}

type backupDataRepo struct {
	db *gorm.DB
}

func NewBackupDataRepository() BackupDataRepository {
	return &backupDataRepo{db: _db.GetDB()}
}

// NewBackupDataRepositoryWithDB 通过 *gorm.DB 创建(用于测试)
func NewBackupDataRepositoryWithDB(gormDB *gorm.DB) BackupDataRepository {
	return &backupDataRepo{db: gormDB}
}

// DumpClues 导出 clues 全列（F-S013-03）。
//
// 旧实现只投影 10 列：one_id/customer_id/status/lead_role/level/intent_score/
// evidence_json 等 20 余列在灾难恢复后全部丢失，线索降级为「新/unknown」空壳。
// 现在直接 SELECT * 取整行，恢复端按键写回；软删行不导出（Table() 没有模型
// 作用域，必须显式 `deleted_at IS NULL`，否则删除过的线索会被当成活行复活）。
//
// G-6：分批拉取，clues 全表单次 Find 会随数据增长变内存炸弹；批大小 1000。
// G-10 二次审核：offset 分页在导出窗口内有并发写入时会整窗漏行（窗口位移），
// 改 id 游标（clues.id 是 TEXT 业务键，PG 字典序与 ORDER BY 一致）不漏不重。
func (r *backupDataRepo) DumpClues(ctx context.Context) (json.RawMessage, error) {
	const batchSize = 1000
	var rows []map[string]any
	cursor := ""
	for {
		var batch []map[string]any
		q := r.db.WithContext(ctx).Table("clues").
			Where("deleted_at IS NULL").Order("id ASC").Limit(batchSize)
		if cursor != "" {
			q = q.Where("id > ?", cursor)
		}
		if err := q.Find(&batch).Error; err != nil {
			return nil, err
		}
		rows = append(rows, batch...)
		if len(batch) < batchSize {
			break
		}
		lastID, ok := backupCursor(batch)
		if !ok {
			return nil, fmt.Errorf("clues 的 id 列缺失或为空，无法游标分批")
		}
		cursor, _ = lastID.(string)
	}
	if rows == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(rows)
}

// DumpUsers 整表导出：内部 keyset 分批（G-10 二次审核：caller 驱动的 offset 分页
// 在导出窗口内有并发写入时整窗漏行）。user 表 id 列是 TEXT（model.User string 主键），
// 与 clues 同为字典序游标，单查询即可。
func (r *backupDataRepo) DumpUsers(ctx context.Context) (json.RawMessage, error) {
	// FA-05：导出列与恢复列对齐——role/status/account_id/real_name 随备份走，
	// 恢复出的用户不再一律回落 role=user/status=1 默认值（管理员权限与
	// account_id 关联丢失）。
	type userRow struct {
		TenantID  uint   `json:"tenant_id"`
		ID        string `json:"id"`
		Username  string `json:"username"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
		Password  string `json:"password"`
		RealName  string `json:"real_name"`
		Role      string `json:"role"`
		Status    int    `json:"status"`
		AccountID string `json:"account_id"`
	}
	const batchSize = 1000
	rows := make([]userRow, 0, batchSize)
	cursor := ""
	for {
		var batch []userRow
		q := r.db.WithContext(ctx).Table("user").Order("id ASC").Limit(batchSize)
		if cursor != "" {
			q = q.Where("id > ?", cursor)
		}
		if err := q.Find(&batch).Error; err != nil {
			return nil, err
		}
		rows = append(rows, batch...)
		if len(batch) < batchSize {
			break
		}
		cursor = batch[len(batch)-1].ID
	}
	return json.Marshal(rows)
}

// DumpShortLinks 导出短链全列（F-S013-04）。
//
// 旧实现只带 tenant_id/id/short_code/original_url：恢复后 password、expire_time、
// status、domain_id 等全部回落列默认值 —— 带密码/已过期的链接变成公开永久链接，
// 这是恢复路径上的安全回退。改为 SELECT * 整行导出，恢复端按列写回。
func (r *backupDataRepo) DumpShortLinks(ctx context.Context) (json.RawMessage, error) {
	const batchSize = 1000
	var rows []map[string]any
	var cursor uint
	for {
		var batch []map[string]any
		q := r.db.WithContext(ctx).Table("short_links").Order("id ASC").Limit(batchSize)
		if cursor > 0 {
			q = q.Where("id > ?", cursor)
		}
		if err := q.Find(&batch).Error; err != nil {
			return nil, err
		}
		rows = append(rows, batch...)
		if len(batch) < batchSize {
			break
		}
		lastID, ok := backupCursor(batch)
		if !ok {
			return nil, fmt.Errorf("short_links 的 id 列缺失或为空，无法游标分批")
		}
		if n, ok := backupUint(lastID); ok {
			cursor = n
		}
	}
	if rows == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(rows)
}

// DumpTable 通用整表导出，白名单内 id 主键一律 keyset 分批（G-10 二次审核：
// 白名单含 message/customer_sessions/login_events 等增长型大表，「扩表均为
// 小表」的旧假设不成立；offset 分页另有并发窗口漏行问题，一并消除）。
// 单表大结果仍受签名 json.RawMessage 约束整体物化——与 DumpClues 同口径。
func (r *backupDataRepo) DumpTable(ctx context.Context, table string) (json.RawMessage, error) {
	if !allowedBackupTables[table] {
		return nil, fmt.Errorf("表 %s 不在备份白名单内", table)
	}
	const batchSize = 1000
	var rows []map[string]any
	var cursor any
	hasCursor := false
	for {
		var batch []map[string]any
		q := r.db.WithContext(ctx).Table(table).Order("id ASC").Limit(batchSize)
		if hasCursor {
			q = q.Where("id > ?", cursor)
		}
		if err := q.Find(&batch).Error; err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		rows = append(rows, batch...)
		if len(batch) < batchSize {
			break
		}
		lastID, ok := backupCursor(batch)
		if !ok {
			return nil, fmt.Errorf("表 %s 的 id 列缺失或为空，无法游标分批", table)
		}
		cursor = lastID
		hasCursor = true
	}
	if rows == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(rows)
}

func backupCursor(rows []map[string]any) (any, bool) {
	if len(rows) == 0 {
		return nil, false
	}
	id, ok := rows[len(rows)-1]["id"]
	if !ok || id == nil {
		return nil, false
	}
	if value, ok := id.(string); ok && value == "" {
		return nil, false
	}
	if value, ok := id.([]byte); ok && len(value) == 0 {
		return nil, false
	}
	return id, true
}

func (r *backupDataRepo) ClueExists(ctx context.Context, tenantID uint, id string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Table("clues").
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// RestoreClue 恢复一行完整线索（F-S013-03）：调用方传入导出时的整行 map，
// 所有列原样写回；带非空 deleted_at 的行不复活（导出端已过滤，这里兜底旧备份）。
// 同主键的软删行就地复活，避免 PK 冲突把整条线索挡在恢复之外。
func (r *backupDataRepo) RestoreClue(ctx context.Context, row map[string]any) error {
	if row == nil {
		return fmt.Errorf("线索行为空")
	}
	if v, ok := row["deleted_at"]; ok && v != nil {
		return nil
	}
	id, _ := row["id"].(string)
	if id == "" {
		return fmt.Errorf("线索行缺少 id")
	}
	values := make(map[string]any, len(row))
	for k, v := range row {
		if k == "deleted_at" || k == "id" {
			continue
		}
		values[k] = v
	}
	tenantID := backupRowTenantID(row)
	values["tenant_id"] = tenantID
	values["deleted_at"] = nil

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing model.Clue
		err := tx.Unscoped().Where("tenant_id = ? AND id = ?", tenantID, id).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tx.Table("clues").Create(row).Error
		}
		if err != nil {
			return err
		}
		if !existing.DeletedAt.Valid {
			return nil // 已存在且未删除：恢复是幂等的，不覆盖现场数据
		}
		return tx.Unscoped().Model(&model.Clue{}).
			Where("tenant_id = ? AND id = ?", tenantID, id).
			Updates(values).Error
	})
}

func (r *backupDataRepo) UserExistsByUsername(ctx context.Context, tenantID uint, username string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Table("user").
		Where("tenant_id = ? AND username = ?", tenantID, username).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *backupDataRepo) RestoreUser(ctx context.Context, row map[string]any) error {
	return r.db.WithContext(ctx).Table("user").Create(row).Error
}

func (r *backupDataRepo) ShortLinkExistsByCode(ctx context.Context, tenantID uint, code string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Table("short_links").
		Where("tenant_id = ? AND short_code = ?", tenantID, code).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// RestoreShortLink 恢复一行完整短链（F-S013-04）：password/expire_time/status/
// domain_id/title/description/click_count 全部来自导出整行，不再回落列默认值。
// 写入与序列推进（F-S076-02）在同一事务：short_links.id 是 serial，显式 id
// 恢复后必须补 setval，否则首个普通 INSERT 撞 23505。
func (r *backupDataRepo) RestoreShortLink(ctx context.Context, row map[string]any) error {
	if row == nil {
		return fmt.Errorf("短链行为空")
	}
	if code, _ := row["short_code"].(string); code == "" {
		return fmt.Errorf("短链行缺少 short_code")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("short_links").Create(row).Error; err != nil {
			return err
		}
		return advanceSequenceAfterRestore(tx, "short_links")
	})
}

// allowedBackupTables 备份/恢复白名单，key 为数据库真实表名。
// 与 service.backupExtraTables 同源（导出/恢复两端共用一份键→表清单），
// 任何一端新增表必须同步另一端，否则恢复端 fail-closed 探针会拦下残缺备份。
var allowedBackupTables = map[string]bool{
	"user_mfa":                true,
	"obs_config":              true,
	"email_accounts":          true,
	"email_jobs":              true,
	"customer_do_not_contact": true,
	"system_config":           true,
	"webhook_subscriptions":   true,
	"password_history":        true,
	"customer_sessions":       true,
	"message":                 true,
	"csat_surveys":            true,
	"customers":               true,
	"agent_statuses":          true,
	"alert_rules":             true,
	"automation_rules":        true,
	"bridge_accounts":         true,
	"operation_logs":          true,
	"login_events":            true,
	"security_alerts":         true,
	"password_reset_tokens":   true,
	// 无 "prompts" 表（stale 条目曾让全量备份导出 42P01 必败；与
	// service.backupExtraTables 同源删除，2026-11-12 API 实测定位）。
	"ai_agents":     true,
	"feature_flags": true,
}

// RestoreTable 恢复单表：DELETE 备份覆盖到的租户 + 逐行 Create 包在同一个事务里，
// 任一行失败整体回滚，绝不留下"清空了但没恢复完"的半恢复状态。
//
// DELETE 必须带租户范围：这里跑在 SystemScope 下，无 WHERE 的整表清空会连
// 备份未覆盖的租户一起清掉。备份来自旧版本时行内可能没有 tenant_id，
// 这类行按默认租户（1）归属，与 Create 落库时的列默认值一致。
func (r *backupDataRepo) RestoreTable(ctx context.Context, tableName string, rows []map[string]any) error {
	if !allowedBackupTables[tableName] {
		return fmt.Errorf("表 %s 不在恢复白名单内", tableName)
	}
	if len(rows) == 0 {
		return nil
	}

	tenantIDs := backupRowTenantIDs(rows)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table(tableName).
			Where("tenant_id IN ?", tenantIDs).
			Delete(nil).Error; err != nil {
			return fmt.Errorf("清空 %s 失败: %w", tableName, err)
		}
		for i, row := range rows {
			if err := tx.Table(tableName).Create(row).Error; err != nil {
				return fmt.Errorf("恢复 %s 第 %d 行失败: %w", tableName, i+1, err)
			}
		}
		// F-S076-02：显式主键写入不会推进序列，必须在同一事务里补 setval；
		// 失败即整体回滚，避免"恢复 completed、首次普通 INSERT 却撞 23505"。
		if err := advanceSequenceAfterRestore(tx, tableName); err != nil {
			return fmt.Errorf("推进 %s 主键序列失败: %w", tableName, err)
		}
		return nil
	})
}

// advanceSequenceAfterRestore 把表 id 列的自增序列推进到 MAX(id)+1（nextval 就取到该值）。
//
// 灾难恢复写入的是备份里的显式 id，序列停在 1；不推进的话恢复完成后第一次
// 普通 INSERT 会拿到已占用的 id 并报 23505 duplicate key，而恢复记录早已是
// completed。表名来自白名单/固定清单；pg_get_serial_sequence 对 uuid/text
// 主键、identity 之外的无序列列返回 NULL，此时跳过（不会误把文本 MAX 投进 setval）。
func advanceSequenceAfterRestore(tx *gorm.DB, tableName string) error {
	var seq sql.NullString
	if err := tx.Table("(VALUES (1)) AS _sequence_probe(value)").
		Select("pg_get_serial_sequence(?, 'id')", tableName).Scan(&seq).Error; err != nil {
		return err
	}
	if !seq.Valid || seq.String == "" {
		return nil
	}
	var maxID int64
	if err := tx.Table(tableName).Select("COALESCE(MAX(id), 0)").Scan(&maxID).Error; err != nil {
		return err
	}
	// 第三个参数 false：下一个 nextval 直接返回 MAX(id)+1；空表从 1 开始。
	var nextID int64
	return tx.Table("(VALUES (1)) AS _sequence_probe(value)").
		Select("setval(?::regclass, ?, false)", seq.String, maxID+1).Scan(&nextID).Error
}

// backupRowTenantIDs 收集备份行覆盖的租户集合；缺省归属默认租户。
func backupRowTenantIDs(rows []map[string]any) []uint {
	seen := map[uint]bool{}
	ids := make([]uint, 0, 1)
	for _, row := range rows {
		id := backupRowTenantID(row)
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func backupRowTenantID(row map[string]any) uint {
	for _, key := range []string{"tenant_id", "TenantID"} {
		if v, ok := row[key]; ok {
			if n, ok := backupUint(v); ok && n != 0 {
				return n
			}
		}
	}
	return 1
}

func backupUint(v any) (uint, bool) {
	switch n := v.(type) {
	case uint:
		return n, true
	case uint8:
		return uint(n), true
	case uint16:
		return uint(n), true
	case uint32:
		return uint(n), true
	case uint64:
		return uint(n), true
	case int:
		return uint(n), n >= 0
	case int32:
		return uint(n), n >= 0
	case int64:
		return uint(n), n >= 0
	case float64:
		return uint(n), n >= 0 && n == float64(uint(n))
	}
	return 0, false
}

var _ BackupDataRepository = (*backupDataRepo)(nil)
