package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

// AdapterAccountHealthService 企微账号健康度服务
type AdapterAccountHealthService struct {
	accountRepo *repository.AdapterAccountRepository
	healthRepo  *repository.AdapterAccountHealthRepository
}

// 常量定义
const (
	WeComHealthScoreNormal   = 100
	WeComHealthScoreWarning  = 70
	WeComHealthScoreCritical = 40
	WeComHealthScoreBanned   = 0

	WeComRiskNormal   = "normal"
	WeComRiskWarning  = "warning"
	WeComRiskCritical = "critical"
	WeComRiskBanned   = "banned"

	WeComLoginOnline  = "online"
	WeComLoginOffline = "offline"
	WeComLoginBanned  = "banned"

	// 配额与成功率两套三档阈值的 fallback 默认值（DB 驱动）。
	//
	// 运行时通过 GlobalConfigParam() 按 group=wecom 读 DB 参数，逐档对应
	// computeHealthScore 里的三档扣分。原先配额三档是 0.7 写死 + 0.9 读参数 +
	// 0.95 写死（后两档在 2d 被收敛成 max(0.95, quotaDegrade)），成功率三档
	// 50/80/95 全写死，参数中心只有一条 wecom.error_rate_degrade 表达不了递减分档
	// 而被标着「未接线」。
	//
	// 现在把每一档都变成独立参数：档位可配，递减关系由代码强制（见
	// runtimeWeComSuccessRateTiers / runtimeWeComQuotaTiers），运维不可能通过
	// 乱序填值把「更差的账号反而不扣分」这种事造出来。weecom.error_rate_degrade
	// 随之下架——它对应的是「错误率」，而代码判定用的是「成功率」，两者是互补数，
	// 拿一个当另一个用会得出方向相反的结论。
	WeComQuotaMinRateThreshold      = 0.7
	WeComQuotaDegradeThreshold      = 0.9
	WeComQuotaCriticalRateThreshold = 0.95
	// 成功率三档的单位是百分数（0-100），与 SuccessRate 字段同口径。
	WeComSuccessRateCriticalThreshold = 50.0
	WeComSuccessRateDegradeThreshold  = 80.0
	WeComSuccessRateWarnThreshold     = 95.0
)

// ParamGroupWeCom 是企微相关参数的组名，与种子里的 Group 字面量一致。
const ParamGroupWeCom = "wecom"

// runtimeWeComQuotaDegrade 单独读「配额降级」中间档，供只需要这一档的地方用
// （如判断「配额降级中」这个风险态）。要拿完整三档请用 runtimeWeComQuotaTiers。
func runtimeWeComQuotaDegrade(ctx context.Context) float64 {
	return GlobalConfigParam().GetFloat(ctx, ParamGroupWeCom, "quota_degrade", WeComQuotaDegradeThreshold)
}

// runtimeWeComQuotaTiers 返回配额三档阈值，已强制严格递增。
//
// 配额三档是 minRate < degrade < criticalRate，判定用 > 而非 >=：
// 配额用率恰好等于档位时不扣分（用满了才开始扣），这与原有行为一致。
// 任一档被配得比相邻档更宽松时夹回相邻档，而不是直接采用——因为判定是
// 顺序 if/else if 命中，配成 minRate=0.99/degrade=0.5 会让「用率 0.6」先落进
// 第一档扣 5 分，而「用率 0.99」反而落到最后一档扣 25 分，方向整个反过来。
func runtimeWeComQuotaTiers(ctx context.Context) (minRate, degrade, criticalRate float64) {
	minRate = clampRate01(GlobalConfigParam().GetFloat(ctx, ParamGroupWeCom, "quota_min_rate", WeComQuotaMinRateThreshold))
	degrade = clampRate01(GlobalConfigParam().GetFloat(ctx, ParamGroupWeCom, "quota_degrade", WeComQuotaDegradeThreshold))
	criticalRate = clampRate01(GlobalConfigParam().GetFloat(ctx, ParamGroupWeCom, "quota_critical_rate", WeComQuotaCriticalRateThreshold))
	if degrade <= minRate {
		degrade = minRate
	}
	if criticalRate <= degrade {
		criticalRate = degrade
	}
	return minRate, degrade, criticalRate
}

// runtimeWeComSuccessRateTiers 返回成功率三档阈值，已强制严格递增。
//
// 单位是**百分数**（0-100）而不是 0-1 比例——health_score 的调用方传进来的
// SuccessRate 就是百分数（见 model.AdapterAccountHealth.SuccessRate 与
// ReportHealthRequest），参数中心必须与它同口径，否则页面上填 0.8 会被
// code 读成「0.8% 成功率」，直接把账号打到 -30 档。
//
// 判定用 < 而非 <=：成功率恰好等于档位时不扣分（刚好算达标）。
// 递减方向的钳制理由同 runtimeWeComQuotaTiers。
// clampPercent 复用 system_monitor.go 里的同名函数，不另造一个。
func runtimeWeComSuccessRateTiers(ctx context.Context) (critical, degrade, warn float64) {
	critical = clampPercent(GlobalConfigParam().GetFloat(ctx, ParamGroupWeCom, "success_rate_critical", WeComSuccessRateCriticalThreshold))
	degrade = clampPercent(GlobalConfigParam().GetFloat(ctx, ParamGroupWeCom, "success_rate_degrade", WeComSuccessRateDegradeThreshold))
	warn = clampPercent(GlobalConfigParam().GetFloat(ctx, ParamGroupWeCom, "success_rate_warn", WeComSuccessRateWarnThreshold))
	if degrade >= warn {
		degrade = warn
	}
	if critical >= degrade {
		critical = degrade
	}
	return critical, degrade, warn
}

// clampRate01 把比例夹进 [0,1]。种子 Min/Max 已经限制了写入，但直写库、
// 历史数据、service 层守卫被绕过都可能送进越界值；比例越界会让所有账号
// 落进同一档或一档都不落。
func clampRate01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// 错误定义
var (
	ErrWeComAccountNotFound  = errors.New("account not found")
	ErrWeComInvalidAccountID = errors.New("invalid account_id")
	ErrWeComQuotaExceeded    = errors.New("daily quota exceeded")
	ErrWeComAccountBanned    = errors.New("account is banned")
	ErrWeComAccountOffline   = errors.New("account is offline")
	ErrWeComHealthNotFound   = errors.New("health record not found")
)

// NewAdapterAccountHealthService 创建账号健康度服务。
//
// 五层架构 §3.2：构造器不接 DB 句柄，两个仓储都用各自的全局构造器装配
// （repository.NewAdapterAccountRepository / NewAdapterAccountHealthRepository）。
func NewAdapterAccountHealthService() *AdapterAccountHealthService {
	return &AdapterAccountHealthService{
		accountRepo: repository.NewAdapterAccountRepository("wecom"),
		healthRepo:  repository.NewAdapterAccountHealthRepository(),
	}
}

// ReportHealthRequest 上报健康度
type ReportHealthRequest struct {
	AccountID   uint           `json:"account_id"`
	GroupCode   string         `json:"group_code"`
	LoginState  string         `json:"login_state"`
	QuotaUsed   int            `json:"quota_used"`
	QuotaTotal  int            `json:"quota_total"`
	SuccessRate float64        `json:"success_rate"`
	ErrorCount  int            `json:"error_count"`
	LastError   string         `json:"last_error"`
	Metrics     map[string]any `json:"metrics"`
}

// ReportHealth 上报账号健康度，自动计算健康分与风险等级
func (s *AdapterAccountHealthService) ReportHealth(ctx context.Context, req *ReportHealthRequest) (*model.AdapterAccountHealth, error) {
	if s.healthRepo == nil {
		return nil, fmt.Errorf("db is nil")
	}
	if req.AccountID == 0 {
		return nil, ErrWeComInvalidAccountID
	}
	groupCode := req.GroupCode
	if groupCode == "" {
		groupCode = "wecom"
	}

	quotaRate := 0.0
	if req.QuotaTotal > 0 {
		quotaRate = float64(req.QuotaUsed) / float64(req.QuotaTotal)
	}

	score := computeHealthScore(req.LoginState, quotaRate, req.SuccessRate, req.ErrorCount)

	risk := computeRiskLevel(score, req.LoginState)

	now := time.Now()
	rec := &model.AdapterAccountHealth{
		TenantID:       tenant.WriteTenantID(ctx),
		AccountID:      req.AccountID,
		GroupCode:      groupCode,
		HealthScore:    score,
		RiskLevel:      risk,
		LoginState:     req.LoginState,
		QuotaUsed:      req.QuotaUsed,
		QuotaTotal:     req.QuotaTotal,
		QuotaUsageRate: quotaRate * 100,
		SuccessRate:    req.SuccessRate,
		ErrorCount:     req.ErrorCount,
		LastError:      req.LastError,
		Metrics:        model.JSONMap(req.Metrics),
		ReportedAt:     now,
	}
	if rec.Metrics == nil {
		rec.Metrics = model.JSONMap{}
	}
	if err := s.healthRepo.Create(ctx, rec); err != nil {
		return nil, err
	}

	s.syncAccountState(ctx, req.AccountID, req.LoginState, score, risk, quotaRate, req.LastError)

	return rec, nil
}

// GetLatestHealth 获取最新健康度
func (s *AdapterAccountHealthService) GetLatestHealth(ctx context.Context, accountID uint) (*model.AdapterAccountHealth, error) {
	if s.healthRepo == nil {
		return nil, fmt.Errorf("db is nil")
	}
	rec, err := s.healthRepo.GetLatestByAccountID(ctx, accountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrWeComHealthNotFound
		}
		return nil, err
	}
	return rec, nil
}

// ListHealthHistory 列出健康度历史
func (s *AdapterAccountHealthService) ListHealthHistory(ctx context.Context, accountID uint, page, pageSize int) ([]model.AdapterAccountHealth, int64, error) {
	if s.healthRepo == nil {
		return nil, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	return s.healthRepo.ListByAccountIDPaged(ctx, accountID, page, pageSize)
}

// GetRiskAccounts 列出风险账号
func (s *AdapterAccountHealthService) GetRiskAccounts(ctx context.Context) ([]model.AdapterAccount, error) {
	if s.accountRepo == nil {
		return nil, nil
	}
	return s.accountRepo.FindByRiskLevels(ctx,
		[]string{WeComRiskWarning, WeComRiskCritical, WeComRiskBanned})
}

// SelectHealthyAccount 路由选号 - 选出最佳账号
//
// 三步降级策略（避免把"无健康账号"误报为业务错误）：
//  1. 优先返回健康账号（risk IN normal/warning 且 login_state NOT IN banned/offline）
//  2. 若无健康账号，降级返回任何已启用、未封禁的账号（status=1, login_state!=banned）
//  3. 完全没有可用账号才返回 ErrWeComAccountNotFound（交由 controller 做最终降级）
//
// 返回值签名不变（*model.AdapterAccount, error），controller 层只需区分 error 为 nil 还是 not nil。
func (s *AdapterAccountHealthService) SelectHealthyAccount(ctx context.Context) (*model.AdapterAccount, error) {
	if s.accountRepo == nil {
		return nil, fmt.Errorf("db is nil")
	}

	accounts, err := s.accountRepo.FindHealthyAccounts(ctx,
		[]string{WeComRiskNormal, WeComRiskWarning},
		[]string{WeComLoginBanned, WeComLoginOffline})
	if err != nil {
		return nil, err
	}

	if len(accounts) == 0 {

		active, err := s.accountRepo.FindActiveAccounts(ctx)
		if err != nil {
			return nil, err
		}
		if len(active) == 0 {

			return nil, ErrWeComAccountNotFound
		}

		return &active[0], nil
	}

	sort.SliceStable(accounts, func(i, j int) bool {
		scoreI := accountHealthFromModel(&accounts[i])
		scoreJ := accountHealthFromModel(&accounts[j])
		if scoreI != scoreJ {
			return scoreI > scoreJ
		}
		if accounts[i].Weight != accounts[j].Weight {
			return accounts[i].Weight > accounts[j].Weight
		}
		rateI := 1.0
		if accounts[i].DailyMsgQuota > 0 {
			rateI = float64(accounts[i].DailyMsgUsed) / float64(accounts[i].DailyMsgQuota)
		}
		rateJ := 1.0
		if accounts[j].DailyMsgQuota > 0 {
			rateJ = float64(accounts[j].DailyMsgUsed) / float64(accounts[j].DailyMsgQuota)
		}
		return rateI < rateJ
	})
	best := accounts[0]
	return &best, nil
}

// ConsumeQuota 消耗配额
//
// W-7 原子化：原「GetByID 读 used → 内存判断 → UpdateFields 写回 used+count」存在
// 读改写竞态（并发扣减互相覆盖导致超发）。现改为单条条件 UPDATE 原子校验+扣减
// （见 repository.ConsumeQuotaAtomic）；预检保留用于给出精确的错误语义
// （封禁/禁用/不存在），最终以 UPDATE 的 WHERE 条件为准，未命中视为配额不足。
func (s *AdapterAccountHealthService) ConsumeQuota(ctx context.Context, accountID uint, count int) error {
	if s.accountRepo == nil {
		return nil
	}
	if count <= 0 {
		return nil
	}
	acc, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return err
	}
	if acc.Status != 1 {
		return ErrWeComAccountBanned
	}
	if acc.LoginState == WeComLoginBanned {
		return ErrWeComAccountBanned
	}
	ok, err := s.accountRepo.ConsumeQuotaAtomic(ctx, accountID, count)
	if err != nil {
		return err
	}
	if !ok {
		return ErrWeComQuotaExceeded
	}
	return nil
}

// ResetDailyQuota 重置日配额（每日凌晨）
func (s *AdapterAccountHealthService) ResetDailyQuota(ctx context.Context) (int64, error) {
	if s.accountRepo == nil {
		return 0, nil
	}
	now := time.Now()
	return s.accountRepo.UpdateAllFields(ctx, map[string]any{
		"daily_msg_used": 0,
		"quota_reset_at": now,
	})
}

func (s *AdapterAccountHealthService) ResetAllDailyQuotas(ctx context.Context) (int64, error) {
	return s.ResetDailyQuota(ctx)
}

// AccountHealthSummary 账号健康概览
type AccountHealthSummary struct {
	TotalAccounts int                         `json:"total_accounts"`
	OnlineCount   int                         `json:"online_count"`
	OfflineCount  int                         `json:"offline_count"`
	BannedCount   int                         `json:"banned_count"`
	WarningCount  int                         `json:"warning_count"`
	CriticalCount int                         `json:"critical_count"`
	AvgScore      float64                     `json:"avg_score"`
	TotalQuota    int                         `json:"total_quota"`
	TotalUsed     int                         `json:"total_used"`
	Accounts      []AccountHealthSummaryEntry `json:"accounts"`
	RiskAccounts  []model.AdapterAccount      `json:"risk_accounts"`
}

// AccountHealthSummaryEntry 单账号健康概览
type AccountHealthSummaryEntry struct {
	AccountID      uint    `json:"account_id"`
	CorpID         string  `json:"corp_id"`
	LoginState     string  `json:"login_state"`
	RiskLevel      string  `json:"risk_level"`
	HealthScore    int     `json:"health_score"`
	QuotaUsageRate float64 `json:"quota_usage_rate"`
	SuccessRate    float64 `json:"success_rate"`
	TotalSent      int64   `json:"total_sent"`
	TotalReceived  int64   `json:"total_received"`
	ErrorCount     int     `json:"error_count"`
}

// GetHealthSummary 汇总账号健康度
func (s *AdapterAccountHealthService) GetHealthSummary(ctx context.Context) (*AccountHealthSummary, error) {
	if s.accountRepo == nil {
		return nil, fmt.Errorf("db is nil")
	}
	accounts, err := s.accountRepo.ListAllOrderByIDDesc(ctx)
	if err != nil {
		return nil, err
	}

	summary := &AccountHealthSummary{
		TotalAccounts: len(accounts),
	}
	if len(accounts) == 0 {
		return summary, nil
	}
	scoreSum := 0
	for _, a := range accounts {
		switch {
		case a.LoginState == WeComLoginBanned || a.RiskLevel == WeComRiskBanned:
			summary.BannedCount++
		case a.LoginState == WeComLoginOnline:
			summary.OnlineCount++
		default:
			summary.OfflineCount++
		}
		switch a.RiskLevel {
		case WeComRiskWarning:
			summary.WarningCount++
		case WeComRiskCritical:
			summary.CriticalCount++
		}
		summary.TotalQuota += a.DailyMsgQuota
		summary.TotalUsed += a.DailyMsgUsed
		scoreSum += a.Weight
		quotaRate := 0.0
		if a.DailyMsgQuota > 0 {
			quotaRate = float64(a.DailyMsgUsed) / float64(a.DailyMsgQuota)
		}
		summary.Accounts = append(summary.Accounts, AccountHealthSummaryEntry{
			AccountID:      a.ID,
			CorpID:         a.CorpID,
			LoginState:     a.LoginState,
			RiskLevel:      a.RiskLevel,
			HealthScore:    a.Weight,
			QuotaUsageRate: quotaRate,
			TotalSent:      a.TotalSent,
			TotalReceived:  a.TotalReceived,
			ErrorCount:     a.ErrorCount,
		})
	}
	summary.AvgScore = float64(scoreSum) / float64(len(accounts))

	riskAccounts, _ := s.GetRiskAccounts(ctx)
	summary.RiskAccounts = riskAccounts
	return summary, nil
}

func computeHealthScore(loginState string, quotaRate, successRate float64, errorCount int) int {
	score := 100
	if loginState == WeComLoginBanned {
		return WeComHealthScoreBanned
	}
	if loginState == WeComLoginOffline {
		score -= 50
	}
	// 配额与成功率都是「越差扣得越多」的三档递减分档。档位全部从参数中心读，
	// 递减关系由 runtimeWeComQuotaTiers / runtimeWeComSuccessRateTiers 强制，
	// 默认值与原先写死的 0.7/0.9/0.95 与 50/80/95 逐格相同 ⇒ 行为不变。
	quotaMinRate, quotaDegrade, quotaCriticalRate := runtimeWeComQuotaTiers(context.Background())
	if quotaRate > quotaCriticalRate {
		score -= 25
	} else if quotaRate > quotaDegrade {
		score -= 15
	} else if quotaRate > quotaMinRate {
		score -= 5
	}
	successCritical, successDegrade, successWarn := runtimeWeComSuccessRateTiers(context.Background())
	if successRate < successCritical {
		score -= 30
	} else if successRate < successDegrade {
		score -= 15
	} else if successRate < successWarn {
		score -= 5
	}
	if errorCount > 50 {
		score -= 35
	} else if errorCount > 20 {
		score -= 15
	} else if errorCount > 5 {
		score -= 5
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	return score
}

func computeRiskLevel(score int, loginState string) string {
	if loginState == WeComLoginBanned {
		return WeComRiskBanned
	}
	switch {
	case score >= WeComHealthScoreNormal:
		return WeComRiskNormal
	case score >= WeComHealthScoreWarning:
		return WeComRiskWarning
	case score >= WeComHealthScoreCritical:
		return WeComRiskCritical
	default:
		return WeComRiskCritical
	}
}

func (s *AdapterAccountHealthService) syncAccountState(ctx context.Context, accountID uint, loginState string, score int, risk string, quotaRate float64, lastErr string) {
	if s.accountRepo == nil {
		return
	}
	updates := map[string]any{
		"login_state":    loginState,
		"risk_level":     risk,
		"weight":         score,
		"last_active_at": time.Now(),
	}
	if lastErr != "" {
		updates["last_error_at"] = time.Now()
		updates["last_error_msg"] = lastErr
		updates["error_count"] = gorm.Expr("error_count + 1")
	}
	if quotaRate > runtimeWeComQuotaDegrade(ctx) && risk == WeComRiskNormal {
		updates["risk_level"] = WeComRiskWarning
	}
	_ = s.accountRepo.UpdateFields(ctx, accountID, updates)
}

func accountHealthFromModel(a *model.AdapterAccount) int {
	if a == nil {
		return 0
	}
	return a.Weight
}

var (
	wecomHealthOnce     sync.Once
	wecomHealthInstance *AdapterAccountHealthService
)

// GetAdapterAccountHealthService 获取账号健康度服务
//
// 当全局实例尚未初始化时（如：单元测试、嵌入式使用），自动以 nil db 兜底构造一个实例
// 避免 panic。生产路径仍应在启动时调用 InitAdapterAccountHealthService(db) 注入真实 db。
func GetAdapterAccountHealthService() *AdapterAccountHealthService {
	if wecomHealthInstance == nil {
		wecomHealthInstance = &AdapterAccountHealthService{}
	}
	return wecomHealthInstance
}

// InitAdapterAccountHealthService 初始化账号健康度服务（全局单例）
func InitAdapterAccountHealthService() *AdapterAccountHealthService {
	wecomHealthOnce.Do(func() {
		wecomHealthInstance = NewAdapterAccountHealthService()
	})
	return wecomHealthInstance
}
