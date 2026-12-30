package repository

import (
	"context"
	"strconv"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

// SalesPersonaRepository 销冠能力画像聚合查询仓储。
// 查询为 PostgreSQL 原生 SQL（含窗口函数/EXTRACT EPOCH），仅 PG 上结果正确。
type SalesPersonaRepository struct {
	db *gorm.DB
}

func NewSalesPersonaRepository(db *gorm.DB) *SalesPersonaRepository {
	return &SalesPersonaRepository{db: db}
}

// NewSalesPersonaRepositoryDefault 默认构造（全局句柄；未装配时返回 nil，调用方按
// 「repo 未装配」处理——NewFAQRepositoryDefault 同款语义）。
//
// AV-04c 批次6：service/sales_persona.go 的构造期装配与 ensureReposFromDB 懒构造
// 原先都自己取 repository.GetDB()（service 直取 DB 句柄的宽口径），收口为本构造。
// 全局无句柄时返回 nil：懒构造侧保持「本轮回退、下轮再试」的原语义；全部 8 个
// 查询方法既有 r == nil || r.db == nil 守卫（fail-open 记零分），无库输出不变。
func NewSalesPersonaRepositoryDefault() *SalesPersonaRepository {
	if db := GetDB(); db != nil {
		return NewSalesPersonaRepository(db)
	}
	return nil
}

// ResponseSample 员工响应配对统计（真实样本）。
// Sample=0 表示窗口内没有「客户消息→该员工首答」的可配对样本，调用方须单独标识缺数据，
// 不得按零耗时评满分。
type ResponseSample struct {
	AvgSec float64
	Sample int64
}

// HumanResponseByStaff 统计窗口内「客户消息 → 该员工首答」的平均响应秒数与真实样本量。
//
// 归因口径（FA-42）：
//   - 会话必须属于该员工（customer_sessions.agent_id = staffID）；
//   - 客户消息 sender_type ∈ ('customer','user')，该员工回复 sender_type='agent'
//     且 sender_id = 员工ID字符串（见 customer_session_takeover.go 的 SendMessage 写法）；
//   - 按 created_at（而非插入序）排序后逐会话配对，乱序写入也能正确归因；
//   - 每条客户消息只与其后该员工的首条回复配对，其他员工/AI 回复不参与；
//   - 观察窗口 [start, end) 对消息 created_at 过滤，显式可复算。
func (r *SalesPersonaRepository) HumanResponseByStaff(ctx context.Context, staffID uint, start, end time.Time) (ResponseSample, error) {
	samples, err := r.HumanResponseByStaffs(ctx, []uint{staffID}, start, end)
	if err != nil {
		return ResponseSample{}, err
	}
	return samples[staffID], nil
}

type staffResponseMessageRow struct {
	AgentID    uint      `gorm:"column:agent_id"`
	SessionID  string    `gorm:"column:session_id"`
	SenderType string    `gorm:"column:sender_type"`
	SenderID   string    `gorm:"column:sender_id"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

func (r *SalesPersonaRepository) HumanResponseByStaffs(ctx context.Context, staffIDs []uint, start, end time.Time) (map[uint]ResponseSample, error) {
	if r == nil || r.db == nil || len(staffIDs) == 0 {
		return map[uint]ResponseSample{}, nil
	}
	var rows []staffResponseMessageRow
	if err := r.db.WithContext(ctx).Table("session_messages AS sm").
		Select("cs.agent_id AS agent_id, sm.session_id AS session_id, sm.sender_type AS sender_type, sm.sender_id AS sender_id, sm.created_at AS created_at").
		Joins("JOIN customer_sessions AS cs ON cs.session_id = sm.session_id").
		Where("cs.agent_id IN ? AND cs.created_at < ? AND cs.deleted_at IS NULL AND sm.created_at >= ? AND sm.created_at < ? AND sm.is_internal = ?", staffIDs, end, start, end, false).
		Order("sm.created_at ASC, sm.id ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	type personaPairKey struct {
		staffID   uint
		sessionID string
	}
	pending := make(map[personaPairKey]time.Time)
	totals := make(map[uint]float64)
	samples := make(map[uint]int64)
	for _, m := range rows {
		key := personaPairKey{staffID: m.AgentID, sessionID: m.SessionID}
		switch {
		case m.SenderType == "customer" || m.SenderType == "user":
			if _, ok := pending[key]; !ok {
				pending[key] = m.CreatedAt
			}
		case m.SenderType == "agent" && m.SenderID == strconv.FormatUint(uint64(m.AgentID), 10):
			if customerAt, ok := pending[key]; ok {
				totals[m.AgentID] += m.CreatedAt.Sub(customerAt).Seconds()
				samples[m.AgentID]++
				delete(pending, key)
			}
		}
	}
	out := make(map[uint]ResponseSample, len(samples))
	for staffID, sample := range samples {
		if sample > 0 {
			out[staffID] = ResponseSample{AvgSec: totals[staffID] / float64(sample), Sample: sample}
		}
	}
	return out, nil
}

type SessionOrderStats struct {
	Sessions int64
	Orders   int64
}

func (r *SalesPersonaRepository) SessionOrderCount(ctx context.Context, staffID uint, start, end time.Time) (int64, int64, error) {
	statsByStaff, err := r.SessionOrderCountsByStaffs(ctx, []uint{staffID}, start, end)
	if err != nil {
		return 0, 0, err
	}
	stats := statsByStaff[staffID]
	return stats.Sessions, stats.Orders, nil
}

type staffSessionAccountRow struct {
	AgentID   uint   `gorm:"column:agent_id"`
	AccountID string `gorm:"column:account_id"`
}

func (r *SalesPersonaRepository) SessionOrderCountsByStaffs(ctx context.Context, staffIDs []uint, start, end time.Time) (map[uint]SessionOrderStats, error) {
	if r == nil || r.db == nil || len(staffIDs) == 0 {
		return map[uint]SessionOrderStats{}, nil
	}
	var rows []staffSessionAccountRow
	if err := r.db.WithContext(ctx).Model(&model.CustomerSession{}).
		Select("agent_id, account_id").
		Where("agent_id IN ? AND created_at >= ? AND created_at < ?", staffIDs, start, end).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]SessionOrderStats, len(staffIDs))
	accountsByStaff := make(map[uint]map[string]bool, len(staffIDs))
	allAccountsSet := make(map[string]bool)
	for _, row := range rows {
		stats := out[row.AgentID]
		stats.Sessions++
		out[row.AgentID] = stats
		if accountsByStaff[row.AgentID] == nil {
			accountsByStaff[row.AgentID] = make(map[string]bool)
		}
		if !accountsByStaff[row.AgentID][row.AccountID] {
			accountsByStaff[row.AgentID][row.AccountID] = true
			allAccountsSet[row.AccountID] = true
		}
	}
	if len(allAccountsSet) == 0 {
		return out, nil
	}
	allAccounts := make([]string, 0, len(allAccountsSet))
	for account := range allAccountsSet {
		allAccounts = append(allAccounts, account)
	}
	orderCounts := make(map[string]int64)
	for _, chunk := range chunkPersonaStrings(allAccounts, salesPersonaQueryChunkSize) {
		var orderRows []struct {
			AccountID string `gorm:"column:account_id"`
			Count     int64  `gorm:"column:count"`
		}
		if err := r.db.WithContext(ctx).Table("order").
			Select("account_id, COUNT(*) AS count").
			Where("account_id IN ? AND create_time >= ? AND create_time < ?", chunk, start.Unix(), end.Unix()).
			Group("account_id").
			Scan(&orderRows).Error; err != nil {
			return nil, err
		}
		for _, row := range orderRows {
			orderCounts[row.AccountID] = row.Count
		}
	}
	for staffID, accounts := range accountsByStaff {
		stats := out[staffID]
		for account := range accounts {
			stats.Orders += orderCounts[account]
		}
		out[staffID] = stats
	}
	return out, nil
}

const salesPersonaQueryChunkSize = 500

func chunkPersonaStrings(values []string, size int) [][]string {
	if len(values) == 0 {
		return nil
	}
	chunks := make([][]string, 0, (len(values)+size-1)/size)
	for start := 0; start < len(values); start += size {
		end := start + size
		if end > len(values) {
			end = len(values)
		}
		chunks = append(chunks, values[start:end])
	}
	return chunks
}

type staffCountRow struct {
	StaffID uint  `gorm:"column:staff_id"`
	Count   int64 `gorm:"column:count"`
}

func (r *SalesPersonaRepository) CountSopExecutionsByStaff(ctx context.Context, staffID uint, start, end time.Time) (int64, error) {
	counts, err := r.CountSopExecutionsByStaffs(ctx, []uint{staffID}, start, end)
	if err != nil {
		return 0, err
	}
	return counts[staffID], nil
}

func (r *SalesPersonaRepository) CountSopExecutionsByStaffs(ctx context.Context, staffIDs []uint, start, end time.Time) (map[uint]int64, error) {
	if r == nil || r.db == nil || len(staffIDs) == 0 {
		return map[uint]int64{}, nil
	}
	var rows []staffCountRow
	if err := r.db.WithContext(ctx).Table("sop_executions AS se").
		Select("cs.agent_id AS staff_id, COUNT(*) AS count").
		Joins("JOIN customer_sessions AS cs ON se.session_id = cs.session_id").
		Where("cs.agent_id IN ? AND cs.created_at >= ? AND cs.created_at < ?", staffIDs, start, end).
		Group("cs.agent_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]int64, len(rows))
	for _, row := range rows {
		out[row.StaffID] = row.Count
	}
	return out, nil
}

func (r *SalesPersonaRepository) CountRagQueryLogsByUser(ctx context.Context, staffID uint, start, end time.Time) (int64, error) {
	counts, err := r.CountRagQueryLogsByUsers(ctx, []uint{staffID}, start, end)
	if err != nil {
		return 0, err
	}
	return counts[staffID], nil
}

func (r *SalesPersonaRepository) CountRagQueryLogsByUsers(ctx context.Context, staffIDs []uint, start, end time.Time) (map[uint]int64, error) {
	if r == nil || r.db == nil || len(staffIDs) == 0 {
		return map[uint]int64{}, nil
	}
	userIDs := make([]string, len(staffIDs))
	staffByUserID := make(map[string]uint, len(staffIDs))
	for i, staffID := range staffIDs {
		userID := strconv.FormatUint(uint64(staffID), 10)
		userIDs[i] = userID
		staffByUserID[userID] = staffID
	}
	var rows []struct {
		UserID string `gorm:"column:user_id"`
		Count  int64  `gorm:"column:count"`
	}
	if err := r.db.WithContext(ctx).Model(&model.RagSession{}).
		Select("user_id, COUNT(*) AS count").
		Where("user_id IN ? AND created_at >= ? AND created_at < ?", userIDs, start, end).
		Group("user_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]int64, len(rows))
	for _, row := range rows {
		if staffID, ok := staffByUserID[row.UserID]; ok {
			out[staffID] = row.Count
		}
	}
	return out, nil
}

func (r *SalesPersonaRepository) CountObjectionRecordsByStaff(ctx context.Context, staffID uint, start, end time.Time) (int64, error) {
	counts, err := r.CountObjectionRecordsByStaffs(ctx, []uint{staffID}, start, end)
	if err != nil {
		return 0, err
	}
	return counts[staffID], nil
}

func (r *SalesPersonaRepository) CountObjectionRecordsByStaffs(ctx context.Context, staffIDs []uint, start, end time.Time) (map[uint]int64, error) {
	if r == nil || r.db == nil || len(staffIDs) == 0 {
		return map[uint]int64{}, nil
	}
	var rows []staffCountRow
	if err := r.db.WithContext(ctx).Table("sop_exec_events AS se").
		Select("cs.agent_id AS staff_id, COUNT(*) AS count").
		Joins("JOIN sop_executions AS sx ON se.execution_id = sx.id").
		Joins("JOIN customer_sessions AS cs ON sx.session_id = cs.session_id").
		Where("se.node_type = ? AND cs.agent_id IN ? AND cs.created_at >= ? AND cs.created_at < ?", "objection", staffIDs, start, end).
		Group("cs.agent_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]int64, len(rows))
	for _, row := range rows {
		out[row.StaffID] = row.Count
	}
	return out, nil
}

type SatisfactionStats struct {
	Avg   float64
	Count int64
}

func (r *SalesPersonaRepository) SatisfactionByStaff(ctx context.Context, staffID uint, start, end time.Time) (*SatisfactionStats, error) {
	statsByStaff, err := r.SatisfactionByStaffs(ctx, []uint{staffID}, start, end)
	stats, ok := statsByStaff[staffID]
	if !ok {
		stats = SatisfactionStats{}
	}
	return &stats, err
}

type staffSatisfactionRow struct {
	StaffID uint    `gorm:"column:staff_id"`
	Avg     float64 `gorm:"column:avg"`
	Count   int64   `gorm:"column:count"`
}

func (r *SalesPersonaRepository) SatisfactionByStaffs(ctx context.Context, staffIDs []uint, start, end time.Time) (map[uint]SatisfactionStats, error) {
	if r == nil || r.db == nil || len(staffIDs) == 0 {
		return map[uint]SatisfactionStats{}, nil
	}
	var rows []staffSatisfactionRow
	if err := r.db.WithContext(ctx).Model(&model.CustomerSession{}).
		Select("agent_id AS staff_id, AVG(rating) AS avg, COUNT(rating) AS count").
		Where("agent_id IN ? AND rating > 0 AND created_at >= ? AND created_at < ?", staffIDs, start, end).
		Group("agent_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]SatisfactionStats, len(rows))
	for _, row := range rows {
		out[row.StaffID] = SatisfactionStats{Avg: row.Avg, Count: row.Count}
	}
	return out, nil
}

type SessionCloseStats struct {
	Total  int64
	Closed int64
}

func (r *SalesPersonaRepository) SessionCloseByStaff(ctx context.Context, staffID uint, start, end time.Time) (*SessionCloseStats, error) {
	statsByStaff, err := r.SessionCloseByStaffs(ctx, []uint{staffID}, start, end)
	stats, ok := statsByStaff[staffID]
	if !ok {
		stats = SessionCloseStats{}
	}
	return &stats, err
}

type staffSessionCloseRow struct {
	StaffID uint  `gorm:"column:staff_id"`
	Total   int64 `gorm:"column:total"`
	Closed  int64 `gorm:"column:closed"`
}

func (r *SalesPersonaRepository) SessionCloseByStaffs(ctx context.Context, staffIDs []uint, start, end time.Time) (map[uint]SessionCloseStats, error) {
	if r == nil || r.db == nil || len(staffIDs) == 0 {
		return map[uint]SessionCloseStats{}, nil
	}
	var rows []staffSessionCloseRow
	if err := r.db.WithContext(ctx).Model(&model.CustomerSession{}).
		Select("agent_id AS staff_id, COUNT(*) AS total, COUNT(*) FILTER (WHERE status = 'closed') AS closed").
		Where("agent_id IN ? AND created_at >= ? AND created_at < ?", staffIDs, start, end).
		Group("agent_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]SessionCloseStats, len(rows))
	for _, row := range rows {
		out[row.StaffID] = SessionCloseStats{Total: row.Total, Closed: row.Closed}
	}
	return out, nil
}

type StaffSessionCount struct {
	AgentID   uint   `gorm:"column:agent_id"`
	AgentName string `gorm:"column:agent_name"`
	Count     int64  `gorm:"column:count"`
}

func (r *SalesPersonaRepository) ListTopStaffsBySession(ctx context.Context) ([]StaffSessionCount, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var rows []StaffSessionCount
	err := r.db.WithContext(ctx).Model(&model.CustomerSession{}).
		Select("agent_id, MAX(agent_name) as agent_name, COUNT(*) as count").
		Where("agent_id > 0").
		Group("agent_id").
		Order("count DESC").
		Limit(50).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}
