package repository

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ClueRepository interface {
	Create(ctx context.Context, user *model.Clue) error
	BatchCreateWithDedup(ctx context.Context, clues []*model.Clue) (successCount, skipCount int64, err error)
	GetByID(ctx context.Context, id string) (*model.Clue, error)
	// GetByIDs 按主键批量取线索（群发按选中 ID 精确取人；不按线索类型过滤，
	// 前端选择器列的是全类型线索，按类型过滤会把其它来源的选中项静默丢掉）。
	GetByIDs(ctx context.Context, ids []string) ([]*model.Clue, error)
	GetClueList(ctx context.Context, page int, limit int) ([]*model.Clue, int64, error)
	Delete(ctx context.Context, id string) error
	GetClueStatistics(ctx context.Context) ([]map[string]any, error)
	GetClueStatisticsWithRange(ctx context.Context, start, end int64) ([]map[string]any, error)
	// GetClueStatisticsFiltered 按来源账号集合聚合；accounts=nil 全量，空切片返回全零。
	GetClueStatisticsFiltered(ctx context.Context, start, end int64, accounts []string) ([]map[string]any, error)
	GetLeadMiningStats(ctx context.Context) (map[string]any, error)
	GetLeadMiningStatsWithRange(ctx context.Context, start, end int64) (map[string]any, error)
	// GetLeadMiningStatsScoped 按员工可见来源账号聚合；accounts=nil 表示管理员全量，
	// 空切片表示受限且无授权（返回全零统计，不查库、不回退全量）。
	GetLeadMiningStatsScoped(ctx context.Context, accounts []string) (map[string]any, error)
	// GetLeadMiningStatsScopedWithRange 受限员工按来源账号 + 时间窗聚合。
	GetLeadMiningStatsScopedWithRange(ctx context.Context, start, end int64, accounts []string) (map[string]any, error)
	GetClueAllList(ctx context.Context, clueType int64) ([]*model.Clue, int64, error)
	GetWhatsappClues(ctx context.Context) ([]*model.Clue, int64, error)
	ExistsByTypeAndAccount(ctx context.Context, clueType int64, account string) (bool, error)
	FindByTypeAndAccount(ctx context.Context, clueType int64, account string) (*model.Clue, error)
	UpdateByID(ctx context.Context, id string, updates map[string]any) error
	ListByAccounts(ctx context.Context, accounts []string) ([]*model.Clue, error)
	BatchUpdateInTx(ctx context.Context, ids []string, updates map[string]any) (int, error)
	ListWithQuery(ctx context.Context, q ClueQuery, page, limit int) ([]*model.Clue, int64, error)
	CountWithQuery(ctx context.Context, q ClueQuery) (int64, error)
}

type clueRepo struct {
	db *gorm.DB
}

// clueDedupChunkSize 批量导入去重查询的分块大小（每块 200 个 (type, account)）。
const clueDedupChunkSize = 200

// NewClueRepositoryWithDB 用调用方注入的连接构造仓储（DI 装配点：router / app wiring）。
// NewClueRepositoryDefault 默认构造（全局句柄）。
func NewClueRepositoryDefault() ClueRepository {
	return NewClueRepositoryWithDB(GetDB())
}

func NewClueRepositoryWithDB(db *gorm.DB) ClueRepository {
	return &clueRepo{db: db}
}

// NewClueRepositoryShared 以 WebhookEventRepository 的连接构造（AV-04c 批次7）。
//
// webhook 懒装配接缝：原先 service 从 eventRepo.GetDB() 取句柄再传进来，句柄在
// service 层过手。改为仓储层共享构造；来源仓储缺句柄时返回 nil 接口值，
// 保持「无库不建仓」的懒装配语义（nil 由调用方照旧判空）。
func NewClueRepositoryShared(evRepo *WebhookEventRepository) ClueRepository {
	if evRepo == nil || evRepo.db == nil {
		return nil
	}
	return NewClueRepositoryWithDB(evRepo.db)
}

// Create 纯写入。去重判据属业务规则，由 service 层先查 ExistsByTypeAndAccount 再决定。
func (r *clueRepo) Create(ctx context.Context, clue *model.Clue) error {
	return r.dbFor(ctx).Create(clue).Error
}

func (r *clueRepo) dbFor(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *clueRepo) Available() bool { return r != nil && r.db != nil }

func (r *clueRepo) BatchCreateWithDedup(ctx context.Context, clues []*model.Clue) (successCount, skipCount int64, err error) {
	if len(clues) == 0 {
		return 0, 0, nil
	}

	// 空 account 不参与去重：空串会让同类型下所有「没有账号」的线索互相判重，
	// 批次里的第 2 条起会被当成重复丢掉。
	seen := make(map[string]struct{}, len(clues))
	deduped := make([]*model.Clue, 0, len(clues))
	for _, c := range clues {
		if strings.TrimSpace(c.Account) == "" {
			deduped = append(deduped, c)
			continue
		}
		key := fmt.Sprintf("%d|%s", c.Type, c.Account)
		if _, ok := seen[key]; ok {
			skipCount++
			continue
		}
		seen[key] = struct{}{}
		deduped = append(deduped, c)
	}

	type pair struct {
		Type    int64
		Account string
	}
	pairs := make([]pair, 0, len(deduped))
	for _, c := range deduped {
		if strings.TrimSpace(c.Account) == "" {
			continue
		}
		pairs = append(pairs, pair{Type: c.Type, Account: c.Account})
	}

	type resultRow struct {
		Type    int64
		Account string
	}
	existsSet := make(map[string]struct{})
	db := r.db.WithContext(ctx)
	// 分块查已存在的 (type, account)：一次导入上千行时，单条 OR 链会把 SQL 文本
	// 撑到几十万字符，PG 解析开销和占位符上限都会成为真问题。
	for start := 0; start < len(pairs); start += clueDedupChunkSize {
		end := start + clueDedupChunkSize
		if end > len(pairs) {
			end = len(pairs)
		}
		conds := db.Model(&model.Clue{})
		for i, p := range pairs[start:end] {
			if i == 0 {
				conds = conds.Where("(type = ? AND account = ?)", p.Type, p.Account)
			} else {
				conds = conds.Or("(type = ? AND account = ?)", p.Type, p.Account)
			}
		}
		var rows []resultRow
		if err := conds.Distinct("type, account").Find(&rows).Error; err != nil {
			return 0, 0, err
		}
		for _, r := range rows {
			existsSet[fmt.Sprintf("%d|%s", r.Type, r.Account)] = struct{}{}
		}
	}

	toInsert := make([]*model.Clue, 0, len(deduped))
	for _, c := range deduped {
		k := fmt.Sprintf("%d|%s", c.Type, c.Account)
		if _, ok := existsSet[k]; ok {
			skipCount++
			continue
		}
		toInsert = append(toInsert, c)
	}

	if len(toInsert) == 0 {
		return 0, skipCount, nil
	}

	// 写入用 ON CONFLICT ... DO NOTHING：上面的预扫只负责常规跳过计数，挡不住
	// READ COMMITTED 下的 TOCTOU —— 两个导入源同时看到「不存在」会各插一行。
	// 冲突目标必须逐列写出并带上部分索引的谓词（只写列名 PG 报 42P10）：
	// 库里是 uq_clue_tenant_type_account (tenant_id, type, account)
	// WHERE deleted_at IS NULL AND account <> ''（迁移 v3.118.0）。
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "tenant_id"},
			{Name: "type"},
			{Name: "account"},
		},
		TargetWhere: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "deleted_at IS NULL AND account <> ''"},
		}},
		DoNothing: true,
	}).CreateInBatches(toInsert, 100)
	if res.Error != nil {
		return 0, skipCount, res.Error
	}
	// RowsAffected 只算真正落库的行：被库级唯一兜底吞掉的（并发导入的另一侧刚写进去）
	// 计为跳过，success+skip 才与本批条数对得上，调用方的导入报数不会虚高。
	successCount = res.RowsAffected
	skipCount += int64(len(toInsert)) - successCount
	return successCount, skipCount, nil
}

func (r *clueRepo) GetByID(ctx context.Context, id string) (*model.Clue, error) {
	var clue model.Clue
	err := r.dbFor(ctx).Where("id = ?", id).First(&clue).Error
	if err != nil {
		return nil, err
	}
	return &clue, nil
}

// GetClueList 兼容分页接口（新版页面走 ListWithQuery）。
// page/limit 在这里归一：调用方传 page=0 会算出负 Offset，PG 直接报
// "OFFSET must not be negative"；limit=0 在 PG 是「不限制」，等于全表。
func (r *clueRepo) GetByIDs(ctx context.Context, ids []string) ([]*model.Clue, error) {
	if len(ids) == 0 {
		return []*model.Clue{}, nil
	}
	var clues []*model.Clue
	if err := r.db.WithContext(ctx).Where("id IN ?", ids).Find(&clues).Error; err != nil {
		return nil, err
	}
	return clues, nil
}

func (r *clueRepo) GetClueList(ctx context.Context, page int, limit int) ([]*model.Clue, int64, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	var cluelists []*model.Clue
	var total int64
	db := r.db.WithContext(ctx)
	err := db.Model(&model.Clue{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	// id 作为二级排序键：create_time 相同（同秒批量创建）时防止翻页边界重复/漏行。
	err = db.Order("create_time DESC, id ASC").Offset((page - 1) * limit).Limit(limit).Find(&cluelists).Error
	if err != nil {
		return nil, 0, err
	}
	return cluelists, total, err
}
func (r *clueRepo) Delete(ctx context.Context, id string) error {
	// 0 行必须报「不存在」：DELETE 成功但没有任何行被删，对调用方等于假成功
	// （A5/A6 一类）。上层 ErrorFromDB 会把 ErrRecordNotFound 映射成 404。
	res := r.db.WithContext(ctx).Where("id = ?", id).Delete(&model.Clue{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *clueRepo) GetClueStatistics(ctx context.Context) ([]map[string]any, error) {
	var statistics []map[string]any
	err := r.db.WithContext(ctx).Model(&model.Clue{}).
		Select("type AS type, COUNT(*) AS total, " +
			"SUM(CASE WHEN COALESCE(is_verify,0) >= 1 THEN 1 ELSE 0 END) AS verify_total").
		Where("deleted_at IS NULL").
		Group("type").
		Order("type").
		Scan(&statistics).Error
	return statistics, err
}

// GetClueStatisticsWithRange 按类型统计线索（带 create_time 时间窗）。
// start/end 为 unix 秒；任一为 0 表示不设该侧边界，与原 GetClueStatistics 行为一致。
// 服务端全量聚合，不设行数上限——避免前端拉列表自行聚合时的 10000 行静默截断。
func (r *clueRepo) GetClueStatisticsWithRange(ctx context.Context, start, end int64) ([]map[string]any, error) {
	return r.GetClueStatisticsFiltered(ctx, start, end, nil)
}

// GetClueStatisticsFiltered 按来源账号集合聚合类型统计。
// accounts=nil 全量；空切片是“受限但零授权”，返回空数组，不能回退全量。
func (r *clueRepo) GetClueStatisticsFiltered(ctx context.Context, start, end int64, accounts []string) ([]map[string]any, error) {
	var statistics []map[string]any
	if accounts != nil && len(accounts) == 0 {
		return []map[string]any{}, nil
	}
	tx := r.db.WithContext(ctx).Model(&model.Clue{}).
		Select("type AS type, COUNT(*) AS total, " +
			"SUM(CASE WHEN COALESCE(is_verify,0) >= 1 THEN 1 ELSE 0 END) AS verify_total").
		Where("deleted_at IS NULL")
	if accounts != nil {
		tx = tx.Where("source_account_id IN ?", accounts)
	}
	if start > 0 {
		tx = tx.Where("create_time >= ?", start)
	}
	if end > 0 {
		tx = tx.Where("create_time <= ?", end)
	}
	err := tx.Group("type").Order("type").Scan(&statistics).Error
	return statistics, err
}

func (r *clueRepo) GetLeadMiningStats(ctx context.Context) (map[string]any, error) {
	return r.leadMiningStats(ctx, 0, 0)
}

// GetLeadMiningStatsWithRange 六维聚合 + create_time 时间窗（unix 秒，0=不设边界）。
// 服务端全量聚合，替代前端拉列表自行聚合的 10000 行截断口径。
func (r *clueRepo) GetLeadMiningStatsWithRange(ctx context.Context, start, end int64) (map[string]any, error) {
	return r.leadMiningStats(ctx, start, end)
}

// GetLeadMiningStatsScoped 受限员工只能看到授权来源账号的聚合。
// accounts=nil 表示管理员全量；空切片是"有权限体系但一条授权都没有"，
// 必须回全零而不是全量——否则空授权等于全量泄露。
func (r *clueRepo) GetLeadMiningStatsScoped(ctx context.Context, accounts []string) (map[string]any, error) {
	return r.GetLeadMiningStatsScopedWithRange(ctx, 0, 0, accounts)
}

// GetLeadMiningStatsScopedWithRange 受限员工按来源账号 + 时间窗聚合。
func (r *clueRepo) GetLeadMiningStatsScopedWithRange(ctx context.Context, start, end int64, accounts []string) (map[string]any, error) {
	if accounts != nil && len(accounts) == 0 {
		return emptyLeadMiningStats(), nil
	}
	return r.leadMiningStatsFiltered(ctx, start, end, accounts)
}

func emptyLeadMiningStats() map[string]any {
	return map[string]any{
		"total":           int64(0),
		"truncated":       false,
		"by_type":         []map[string]any{},
		"by_lead_role":    []map[string]any{},
		"by_status":       []map[string]any{},
		"by_channel":      []map[string]any{},
		"by_conversation": []map[string]any{},
		"today_by_type":   []map[string]any{},
		"today_total":     int64(0),
		"month_total":     int64(0),
		"daily":           []map[string]any{},
	}
}

func (r *clueRepo) leadMiningStats(ctx context.Context, start, end int64) (map[string]any, error) {
	return r.leadMiningStatsFiltered(ctx, start, end, nil)
}

func (r *clueRepo) leadMiningStatsFiltered(ctx context.Context, start, end int64, accounts []string) (map[string]any, error) {
	db := r.db.WithContext(ctx).Model(&model.Clue{}).Where("deleted_at IS NULL")
	if start > 0 {
		db = db.Where("create_time >= ?", start)
	}
	if end > 0 {
		db = db.Where("create_time <= ?", end)
	}
	if accounts != nil {
		// 来源账号的权威列是 source_account_id（线索表的 account 是
		// platform:customer 统一客户键，不能拿来当账号 ACL）。
		db = db.Where("source_account_id IN ?", accounts)
	}
	var byRole []map[string]any
	if err := db.Session(&gorm.Session{}).Select("COALESCE(NULLIF(lead_role,''),'unknown') AS lead_role, COUNT(*) AS total").
		Group("COALESCE(NULLIF(lead_role,''),'unknown')").Scan(&byRole).Error; err != nil {
		return nil, err
	}
	var byStatus []map[string]any
	if err := db.Session(&gorm.Session{}).Select("COALESCE(NULLIF(status,''),'new') AS status, COUNT(*) AS total").
		Group("COALESCE(NULLIF(status,''),'new')").Scan(&byStatus).Error; err != nil {
		return nil, err
	}
	var rawByChannel []struct {
		SourceChannel string `gorm:"column:source_channel"`
		Total         int64  `gorm:"column:total"`
	}
	if err := db.Session(&gorm.Session{}).Select("COALESCE(NULLIF(BTRIM(source_channel),''),'unknown') AS source_channel, COUNT(*) AS total").
		Group("COALESCE(NULLIF(BTRIM(source_channel),''),'unknown')").Scan(&rawByChannel).Error; err != nil {
		return nil, err
	}
	channelTotals := make(map[string]int64)
	for _, row := range rawByChannel {
		key := "unknown"
		if trimmed := strings.TrimSpace(row.SourceChannel); trimmed != "" && !strings.EqualFold(trimmed, "unknown") {
			key = sourcechannel.GroupCode(trimmed)
			if key == "" {
				key = "unknown"
			}
		}
		channelTotals[key] += row.Total
	}
	channelKeys := make([]string, 0, len(channelTotals))
	for key := range channelTotals {
		channelKeys = append(channelKeys, key)
	}
	sort.Slice(channelKeys, func(i, j int) bool {
		if channelTotals[channelKeys[i]] != channelTotals[channelKeys[j]] {
			return channelTotals[channelKeys[i]] > channelTotals[channelKeys[j]]
		}
		return channelKeys[i] < channelKeys[j]
	})
	byChannel := make([]map[string]any, 0, min(len(channelKeys), 20))
	for index, key := range channelKeys {
		if index >= 20 {
			break
		}
		byChannel = append(byChannel, map[string]any{"source_channel": key, "total": channelTotals[key]})
	}
	var byConversation []map[string]any
	if err := db.Session(&gorm.Session{}).Select("CASE WHEN is_group THEN 'group' ELSE 'private' END AS conversation_type, COUNT(*) AS total").
		Group("CASE WHEN is_group THEN 'group' ELSE 'private' END").Scan(&byConversation).Error; err != nil {
		return nil, err
	}
	var byType []map[string]any
	if err := db.Session(&gorm.Session{}).Select("type AS type, COUNT(*) AS total, " +
		"SUM(CASE WHEN COALESCE(is_verify,0) >= 1 THEN 1 ELSE 0 END) AS verify_total").
		Group("type").Order("type").Scan(&byType).Error; err != nil {
		return nil, err
	}
	var total int64
	if err := db.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, err
	}
	loc, locErr := time.LoadLocation("Asia/Shanghai")
	if locErr != nil {
		loc = time.Local
	}
	now := time.Now().In(loc)
	year, month, day := now.Date()
	todayStart := time.Date(year, month, day, 0, 0, 0, 0, loc).Unix()
	monthStart := time.Date(year, month, 1, 0, 0, 0, 0, loc).Unix()
	trendStart := time.Date(year, month, day-29, 0, 0, 0, 0, loc).Unix()
	var todayByType []map[string]any
	if err := db.Session(&gorm.Session{}).Where("create_time >= ?", todayStart).
		Select("type AS type, COUNT(*) AS total").Group("type").Order("type").
		Scan(&todayByType).Error; err != nil {
		return nil, err
	}
	if todayByType == nil {
		todayByType = []map[string]any{}
	}
	var todayTotal int64
	if err := db.Session(&gorm.Session{}).Where("create_time >= ?", todayStart).Count(&todayTotal).Error; err != nil {
		return nil, err
	}
	var monthTotal int64
	if err := db.Session(&gorm.Session{}).Where("create_time >= ?", monthStart).Count(&monthTotal).Error; err != nil {
		return nil, err
	}
	var dailyRows []map[string]any
	if err := db.Session(&gorm.Session{}).Where("create_time >= ?", trendStart).
		Select("to_char(to_timestamp(create_time) AT TIME ZONE 'Asia/Shanghai','MM-DD') AS day, COUNT(*) AS total").
		Group("day").Scan(&dailyRows).Error; err != nil {
		return nil, err
	}
	dayCounts := make(map[string]int64, len(dailyRows))
	for _, row := range dailyRows {
		count, parseErr := strconv.ParseInt(fmt.Sprint(row["total"]), 10, 64)
		if parseErr != nil {
			continue
		}
		dayCounts[fmt.Sprint(row["day"])] = count
	}
	daily := make([]map[string]any, 0, 30)
	for offset := 29; offset >= 0; offset-- {
		key := now.AddDate(0, 0, -offset).Format("01-02")
		daily = append(daily, map[string]any{"day": key, "total": dayCounts[key]})
	}
	return map[string]any{
		"total":           total,
		"truncated":       false,
		"by_type":         byType,
		"by_lead_role":    byRole,
		"by_status":       byStatus,
		"by_channel":      byChannel,
		"by_conversation": byConversation,
		"today_by_type":   todayByType,
		"today_total":     todayTotal,
		"month_total":     monthTotal,
		"daily":           daily,
	}, nil
}

func (r *clueRepo) GetClueAllList(ctx context.Context, clueType int64) ([]*model.Clue, int64, error) {
	var cluelists []*model.Clue
	var total int64
	db := r.db.WithContext(ctx)
	err := db.Where("type = ?", clueType).Model(&model.Clue{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	// 无界兜底:默认 500,线索表持续增长后防全表载入;已达上限时调用方需分页重取(如群发场景需全量)
	q := db.Where("type = ?", clueType)
	q = applyListLimit(q, 500)
	err = q.Find(&cluelists).Error
	if err != nil {
		return nil, 0, err
	}
	return cluelists, total, nil
}

func (r *clueRepo) GetWhatsappClues(ctx context.Context) ([]*model.Clue, int64, error) {
	var cluelists []*model.Clue
	var total int64
	db := r.db.WithContext(ctx)
	err := db.Where("type IN (?)", []int64{5, 7}).Model(&model.Clue{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	// 无界兜底:默认 1000,WhatsApp 线索批量处理防全表载入;已达上限时调用方需分页重取
	wq := db.Where("type IN (?)", []int64{5, 7})
	wq = applyListLimit(wq, 1000)
	err = wq.Find(&cluelists).Error
	if err != nil {
		return nil, 0, err
	}
	return cluelists, total, nil
}

func (r *clueRepo) ExistsByTypeAndAccount(ctx context.Context, clueType int64, account string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.Clue{}).Where("type = ? and account = ?", clueType, account).Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *clueRepo) FindByTypeAndAccount(ctx context.Context, clueType int64, account string) (*model.Clue, error) {
	var clue model.Clue
	err := r.dbFor(ctx).Model(&model.Clue{}).Where("type = ? and account = ?", clueType, account).First(&clue).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &clue, nil
}

func (r *clueRepo) UpdateByID(ctx context.Context, id string, updates map[string]any) error {
	if id == "" {
		return errors.New("线索 ID 不能为空")
	}
	if len(updates) == 0 {
		return nil
	}
	result := r.dbFor(ctx).Model(&model.Clue{}).Where("id = ?", id).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("线索不存在或未更新")
	}
	return nil
}

// clueListByAccountsLimit ListByAccounts 单次取数上限。
// 调用方（customer-360）按「当前页客户」反查线索，键集本身有限；设上限只为挡住
// 上游把整表账号塞进来的调用，避免一次查询把线索表全量载入。
const clueListByAccountsLimit = 1000

func (r *clueRepo) ListByAccounts(ctx context.Context, accounts []string) ([]*model.Clue, error) {
	if len(accounts) == 0 {
		return nil, nil
	}
	unique := make([]string, 0, len(accounts))
	seen := make(map[string]struct{}, len(accounts))
	for _, a := range accounts {
		if a == "" {
			continue
		}
		if _, ok := seen[a]; ok {
			continue
		}
		seen[a] = struct{}{}
		unique = append(unique, a)
	}
	if len(unique) == 0 {
		return nil, nil
	}
	var clues []*model.Clue
	err := r.db.WithContext(ctx).
		Where("account IN ? OR name IN ?", unique, unique).
		Order("create_time DESC").
		Limit(clueListByAccountsLimit).
		Find(&clues).Error
	if err != nil {
		return nil, err
	}
	return clues, nil
}

// BatchUpdateInTx 逐条更新并返回**实际写入的行数**。
//
// 返回值口径是 RowsAffected 而不是请求数：命中 0 行（跨租户 id 被租户谓词挡掉就是
// 0 行）不许被算成成功；出错直接让事务回滚。
func (r *clueRepo) BatchUpdateInTx(ctx context.Context, ids []string, updates map[string]any) (int, error) {
	count := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, id := range ids {
			if id == "" {
				continue
			}
			res := tx.Model(&model.Clue{}).Where("id = ?", id).Updates(updates)
			if res.Error != nil {
				return res.Error
			}
			count += int(res.RowsAffected)
		}
		return nil
	})
	return count, err
}
