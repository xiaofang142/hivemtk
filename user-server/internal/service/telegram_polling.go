package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tgbot"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// TelegramPollingEnvKey 显式启用 / 禁用 polling 的环境变量
//   - "1"/"true"/"yes" → 强制启用
//   - "0"/"false"/"no" → 强制禁用
//   - 未设置 → 自动判定（无 public_base_url 时启用）
const TelegramPollingEnvKey = "TELEGRAM_POLLING_ENABLED"

const (
	tgPollingTimeoutSeconds = 25
	tgPollingLimit          = 100
	tgPollingBackoffMin     = 1 * time.Second
	tgPollingBackoffMax     = 30 * time.Second
)

type telegramPollingState struct {
	cancel   context.CancelFunc
	done     chan struct{}
	lockHeld bool
	// identifyCode 该 polling 任务对应的渠道账号识别码（channel_accounts.identify_code）。
	// 统一渠道消息总线要求「任务编排携带渠道识别信息」：poller 把自身 update 回投
	// /api/webhook/telegram/:id 时带上它，由 bindCallbackTenant 用同一套识别码链
	// 解析租户/账号并与路径账号交叉校验（冲突 fail-closed）。解析不到时留空，
	// 回落到既有「按渠道账号表主键自证」路径，不阻断存量部署。
	identifyCode string
	// tenantID 账号行归属租户（specs/001-saas-multi-tenant T027 行自证）。
	// 锁的三条 UPDATE 打的是租户表 telegram_accounts（有 tenant_id 列），而关停
	// 路径（stopTelegramPollingLocked / StopTelegramPolling / StopAll）手里往往
	// 只剩 accountID —— 关停时靠这里恢复租户 ctx，否则 TENANT_MODE=on 下释放锁
	// 被隔离 callback fail-closed 拒绝，重启后要等 60s 心跳陈旧窗口才能再抢占。
	// 0 = 未登记（off 模式或测试构造）：WithTenantID 原样返回，行为与旧版本等价。
	tenantID uint
}

var (
	telegramPollingMu     sync.Mutex
	telegramPollingStates = make(map[uint]*telegramPollingState)
)

// StopAllTelegramPolling 停掉所有 Telegram 账号的 polling 协程
//
// 启动期对账（ReconcileTelegramWebhooks）必须先调用本函数，避免 webhook 和 polling
// 同时工作导致消息被消费两次。
//
// 同步语义（修复 S2-2）：本函数会等待每个 polling worker 的 done 通道关闭后再返回，
// 确保 ctx 真正退出后才允许调用方继续 setWebhook。否则 worker 内部 GetUpdates
// 长轮询可能在 cancel 后 0-25s 才响应，期间与新 webhook 产生双消费。
//
// S3-6：worker 全部退出后，遍历释放本进程持有的所有 polling 锁（仅当 owner 是本进程时）。
//
// 超时：默认无超时（与 SessionTTLCron.Stop 同模式）；调用方可用 select+time.After 自行限时。
func StopAllTelegramPolling() {
	telegramPollingMu.Lock()
	type stateWithID struct {
		id    uint
		state *telegramPollingState
	}
	states := make([]stateWithID, 0, len(telegramPollingStates))
	for id, s := range telegramPollingStates {
		states = append(states, stateWithID{id: id, state: s})
	}
	telegramPollingStates = make(map[uint]*telegramPollingState)
	telegramPollingMu.Unlock()
	for _, sw := range states {
		if sw.state != nil && sw.state.cancel != nil {
			sw.state.cancel()
		}
	}
	for _, sw := range states {
		if sw.state != nil && sw.state.done != nil {
			<-sw.state.done
		}
	}
	for _, sw := range states {
		if sw.state != nil && sw.state.lockHeld {
			// 行自证（T027）：释放锁 UPDATE 打租户表 telegram_accounts，停全部路径
			// 只有 accountID，租户靠 state.tenantID 恢复；裸背景 ctx 在 on 模式 fail-closed。
			if rerr := ReleasePollingLock(tenant.WithTenantID(context.Background(), sw.state.tenantID), nil, sw.id); rerr != nil {
				logger.Warnf("[TG-Polling] 账号 %d 释放锁失败: %v", sw.id, rerr)
			}
		}
	}
}

// StartTelegramPolling 为单个 Telegram 账号启动 polling 协程
//
// 入参 acc 必须 BotToken 非空；若该账号已有 polling 协程在运行，先停旧的再启新的（避免泄漏）。
// 启动失败仅记录日志，不返回 error（polling 失败不该阻断其他账号 / 启动流程）。
//
// S3-6 分布式锁：启动前先抢占 telegram_accounts.polling_owner 锁（DB 行级原子 UPDATE）。
// 抢占失败（被其他实例持有且心跳未过期）→ 不启动 polling，避免多实例重复消费触发 TG 409。
// 抢占成功 → 启动 worker + 30s 心跳协程；worker 退出时自动释放锁。
func StartTelegramPolling(acc *model.TelegramAccount) {
	if acc == nil || acc.BotToken == "" {
		return
	}
	stopTelegramPollingLocked(acc.ID)

	// 行自证（specs/001-saas-multi-tenant T027）：抢占锁是一条 telegram_accounts 的
	// UPDATE，而 telegram_accounts 带 tenant_id 列 —— 账号行就在手上，直接按行租户
	// 恢复 ctx。裸 context.Background() 在 TENANT_MODE=on 下会被隔离 callback
	// fail-closed 拒绝（表现为抢锁失败 ⇒ polling 永不启动）。off 模式 acc.TenantID
	// 常为 0，WithTenantID 原样返回，行为与旧版本等价。
	lockCtx := tenant.WithTenantID(context.Background(), acc.TenantID)
	acquired, owner, lastHB, lockErr := TryAcquirePollingLock(lockCtx, nil, acc.ID)
	if lockErr != nil {
		logger.Warnf("[TG-Polling] 账号 %d(%s) 抢占锁失败: %v", acc.ID, acc.AccountName, lockErr)
		return
	}
	if !acquired {
		hbStr := "<nil>"
		if lastHB != nil {
			hbStr = lastHB.Format(time.RFC3339)
		}
		logger.Infof("[TG-Polling] 账号 %d(%s) 锁被其他实例持有 (owner=%s, last_heartbeat=%s)，本进程不启动 polling", acc.ID, acc.AccountName, owner, hbStr)
		return
	}
	logger.Infof("[TG-Polling] 账号 %d(%s) 分布式锁抢占成功 (worker=%s)", acc.ID, acc.AccountName, GetPollingWorkerID())

	// worker ctx 顺带钉上账号行租户：心跳协程（HeartbeatPollingLock）同样是对
	// telegram_accounts 的 UPDATE，随 ctx 继承租户，on 模式下才不会每 30s fail-closed
	// （心跳一直失败 ⇒ 锁永不续约 ⇒ 60s 后被别的实例抢走 ⇒ 409 Conflict）。
	ctx, cancel := context.WithCancel(tenant.WithTenantID(context.Background(), acc.TenantID))
	state := &telegramPollingState{cancel: cancel, done: make(chan struct{}), lockHeld: true, tenantID: acc.TenantID}
	// 任务编排携带渠道识别信息：只在 channel_accounts 里能按同一账号 ID 唯一解析出
	// 识别码时才带；查不到（老数据/未建渠道账号行）不阻断 polling，回落路径账号自证。
	state.identifyCode = telegramPollingIdentifyCode(ctx, acc.ID)
	telegramPollingMu.Lock()
	telegramPollingStates[acc.ID] = state
	telegramPollingMu.Unlock()

	accountID := acc.ID
	botToken := acc.BotToken
	accountName := acc.AccountName

	// SafeGo：polling worker 长跑解析 Telegram 外部更新，panic 不能击穿进程
	// （worker 终止可经 StartPolling 重启恢复，进程崩溃则全部账号断流）
	utils.SafeGo(ctx, "telegram.polling_worker", func(_ context.Context) {
		runTelegramPollingWorker(ctx, accountID, botToken, accountName, acc.WebhookSecret, state.done, state)
	})
	logger.Infof("[TG-Polling] 账号 %d(%s) polling 协程已启动", accountID, accountName)
}

func stopTelegramPollingLocked(accountID uint) {
	telegramPollingMu.Lock()
	s, ok := telegramPollingStates[accountID]
	if ok {
		delete(telegramPollingStates, accountID)
	}
	telegramPollingMu.Unlock()
	if !ok {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.done != nil {
		<-s.done
	}
	if s.lockHeld {
		// 行自证（T027）：关停路径手里只有 accountID，租户从登记的 worker 状态恢复
		// （与 StopAllTelegramPolling 同一形态）；裸背景 ctx 在 on 模式释放会被 fail-closed。
		if rerr := ReleasePollingLock(tenant.WithTenantID(context.Background(), s.tenantID), nil, accountID); rerr != nil {
			logger.Warnf("[TG-Polling] 账号 %d 释放锁失败: %v", accountID, rerr)
		} else {
			logger.Infof("[TG-Polling] 账号 %d 分布式锁已释放", accountID)
		}
	}
}

// StopTelegramPolling 停掉指定账号的 polling 协程（公开 API，同步等待 worker 真正退出）
func StopTelegramPolling(accountID uint) {
	telegramPollingMu.Lock()
	s, ok := telegramPollingStates[accountID]
	if ok {
		delete(telegramPollingStates, accountID)
	}
	telegramPollingMu.Unlock()
	if !ok {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.done != nil {
		<-s.done
	}
	if s.lockHeld {
		// 行自证（T027）：关停路径手里只有 accountID，租户从登记的 worker 状态恢复
		// （与 StopAllTelegramPolling 同一形态）；裸背景 ctx 在 on 模式释放会被 fail-closed。
		if rerr := ReleasePollingLock(tenant.WithTenantID(context.Background(), s.tenantID), nil, accountID); rerr != nil {
			logger.Warnf("[TG-Polling] 账号 %d 释放锁失败: %v", accountID, rerr)
		} else {
			logger.Infof("[TG-Polling] 账号 %d 分布式锁已释放", accountID)
		}
	}
}

// IsTelegramPollingActive 检查某账号 polling 是否在运行（用于 status 端点）
func IsTelegramPollingActive(accountID uint) bool {
	telegramPollingMu.Lock()
	defer telegramPollingMu.Unlock()
	_, ok := telegramPollingStates[accountID]
	return ok
}

// IsTelegramPollingEnabled 判定当前部署是否启用 polling
//
// 优先级：
//  1. 环境变量 TELEGRAM_POLLING_ENABLED（"1"/"true"/"yes" → 强制启用；"0"/"false"/"no" → 强制禁用）
//  2. 配置 external.public_base_url 是否设置
//     - 已设置 → 公网域名可用，应走 webhook；polling 禁用
//     - 未设置 → 内网/本地部署，自动启用 polling
//
// 注意：与 webhook 互斥（一个 token 同时只允许一种模式）。
func IsTelegramPollingEnabled() bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv(TelegramPollingEnvKey))); v != "" {
		switch v {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return config.GetPublicBaseURL() == ""
}

// EnsureTelegramMode 根据部署模式自动选择 webhook 或 polling
//
// 决策优先级（从高到低）：
//  1. 账号已显式启用 webhook（WebhookEnabled=true 且 WebhookURL 非空）→ 保留 webhook，跳过
//  2. 环境变量 TELEGRAM_POLLING 显式指定 → 按指定值
//  3. 全局有公网基座 PUBLIC_BASE_URL → 走 webhook
//  4. 以上全无 → 降级 polling（局域网无公网场景）
//
// 核心原则：DB 事实 > env 变量 > 默认值。账号既然配了 webhook，就绝不抢它。
func EnsureTelegramMode(svc *TelegramService) {
	// 平台级启动期判定（与 ReconcileTelegramWebhooks 同一次对账的收尾）：判据是**全实例**
	// 有没有账号配了 webhook，必须看到所有租户的账号，不按租户活跃度过滤 —— 走
	// tenant.WithSystemScope 平台级豁免通道（无 HTTP 请求 ctx 可绑；TENANT_MODE=on 时
	// telegram_accounts 是租户表，无租户 ctx 的列举会被 fail-closed 拒绝）。本函数只读账号行
	// 做模式判定，不写库，没有"按 ctx 填租户"的形状。调用方传了 ctx 也以本函数自建的平台
	// ctx 为准：判定语义本就是跨租户的，绑成某个租户反而会漏看别家的 webhook 配置。
	ctx := tenant.WithSystemScope(context.Background())
	accs, err := svc.ListAccounts(ctx)
	if err != nil {
		logger.Warnf("[TG-Mode] 列举 Telegram 账号失败: %v", err)
		return
	}

	// 先扫一遍：有没有账号已启用 webhook？
	hasWebhookConfigured := false
	for _, acc := range accs {
		if acc.BotToken == "" || acc.Status != 1 {
			continue
		}
		if acc.WebhookEnabled && acc.WebhookURL != "" {
			hasWebhookConfigured = true
			break
		}
	}

	// 全局 env 变量显式指定 → 最高优先级
	if v := strings.ToLower(strings.TrimSpace(os.Getenv(TelegramPollingEnvKey))); v != "" {
		switch v {
		case "0", "false", "no", "off":
			logger.Infof("[TG-Mode] TELEGRAM_POLLING=%s 显式关闭 polling，跳过", v)
			return
		case "1", "true", "yes", "on":
			// 显式开 polling，继续往下走
		}
	} else if hasWebhookConfigured {
		// DB 里有账号配了 webhook → 全自动零配置走 webhook
		logger.Infof("[TG-Mode] 检测到账号已启用 webhook，跳过 polling 启动（全自动零配置）")
		return
	} else if config.GetPublicBaseURL() != "" {
		// 全局公网基座有值 → 走 webhook
		logger.Infof("[TG-Mode] PUBLIC_BASE_URL=%s 存在，跳过 polling 启动", config.GetPublicBaseURL())
		return
	}

	// 只有三个条件都不满足 → 降级 polling
	logger.Infof("[TG-Mode] 无 webhook 配置、无公网域名、无显式指定，降级 polling 模式")
	for _, acc := range accs {
		if acc.BotToken == "" || acc.Status != 1 {
			continue
		}
		// 即使在 polling 模式，也不要碰已启用 webhook 的账号
		if acc.WebhookEnabled && acc.WebhookURL != "" {
			logger.Infof("[TG-Mode] 账号 %d(%s) 已配置 webhook，跳过 polling 启动", acc.ID, acc.AccountName)
			continue
		}
		if err := tgbot.DeleteWebhook(acc.BotToken); err != nil {
			logger.Warnf("[TG-Mode] 账号 %d(%s) 清理 webhook 失败(可忽略): %v", acc.ID, acc.AccountName, err)
		}
		StartTelegramPolling(acc)
	}
}

func runTelegramPollingWorker(ctx context.Context, accountID uint, botToken, accountName, webhookSecret string, done chan struct{}, state *telegramPollingState) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[TG-Polling] 账号 %d(%s) 协程 panic: %v", accountID, accountName, r)
		}
		telegramPollingMu.Lock()
		delete(telegramPollingStates, accountID)
		telegramPollingMu.Unlock()
		if done != nil {
			close(done)
		}
		logger.Infof("[TG-Polling] 账号 %d(%s) polling 协程已退出", accountID, accountName)
	}()

	heartbeatCtx, heartbeatCancel := context.WithCancel(ctx)
	defer heartbeatCancel()
	go runPollingHeartbeat(heartbeatCtx, accountID, accountName, state)

	offset := int64(0)
	backoff := tgPollingBackoffMin

	client := httpclient.Client

	const tgPollingDeliverConcurrency = 16

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		updates, err := tgbot.GetUpdates(ctx, botToken, offset, tgPollingLimit, tgPollingTimeoutSeconds)
		if err != nil {
			if isTelegramConflictError(err) {
				logger.Warnf("[TG-Polling] 账号 %d(%s) 检测到 409 Conflict（同 token 另一实例在 polling），本协程退出: %v", accountID, accountName, err)
				return
			}

			if isTelegramAuthError(err) {
				logger.Errorf("[TG-Polling] 账号 %d(%s) token 鉴权失败(401)，已停止该账号 polling——请在渠道页更换有效 Bot Token 后重新启用: %v", accountID, accountName, err)
				return
			}
			logger.Warnf("[TG-Polling] 账号 %d(%s) getUpdates 失败，%v 后重试: %v", accountID, accountName, backoff, err)
			if sleepCtx(ctx, backoff) {
				return
			}
			backoff *= 2
			if backoff > tgPollingBackoffMax {
				backoff = tgPollingBackoffMax
			}
			continue
		}
		backoff = tgPollingBackoffMin

		maxUID := offset - 1
		sem := make(chan struct{}, tgPollingDeliverConcurrency)
		var wg sync.WaitGroup
		for _, raw := range updates {
			uid := extractUpdateID(raw)
			if uid > maxUID {
				maxUID = uid
			}
			r := raw
			wg.Add(1)
			sem <- struct{}{}

			utils.SafeGo(ctx, "telegram_polling.deliver", func(_ context.Context) {
				defer wg.Done()
				defer func() { <-sem }()
				identifyCode := ""
				if state != nil {
					identifyCode = state.identifyCode
				}
				if err := deliverTelegramUpdateWithIdentity(ctx, client, accountID, webhookSecret, identifyCode, r); err != nil {
					logger.Warnf("[TG-Polling] 账号 %d(%s) 投递 update 失败: %v", accountID, accountName, err)
				}
			})
		}
		wg.Wait()
		offset = maxUID + 1
	}
}

func runPollingHeartbeat(ctx context.Context, accountID uint, accountName string, state *telegramPollingState) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[TG-Polling] 账号 %d(%s) 心跳协程 panic: %v", accountID, accountName, r)
		}
	}()
	ticker := time.NewTicker(PollingLockHeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			lockLost, err := HeartbeatPollingLock(ctx, nil, accountID)
			if err != nil {
				if !isPollingLockDBNotReadyError(err) {
					logger.Warnf("[TG-Polling] 账号 %d(%s) 心跳失败: %v", accountID, accountName, err)
				}
				continue
			}
			if lockLost {
				logger.Warnf("[TG-Polling] 账号 %d(%s) 锁已丢失（被其他进程抢占），主动停止 worker", accountID, accountName)
				telegramPollingMu.Lock()
				if s, ok := telegramPollingStates[accountID]; ok {
					s.lockHeld = false
				}
				telegramPollingMu.Unlock()
				if state != nil && state.cancel != nil {
					state.cancel()
				}
				return
			}
		}
	}
}

func isPollingLockDBNotReadyError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "db is nil")
}

// telegramPollingIdentifyCode 为 polling 任务解析自身渠道账号识别码。
//
// 走映射表：telegram_accounts.id → platform_channel_accounts → channel_accounts.identify_code。
// 不能用 ResolveByAccountRef（它按「渠道账号 ID/名称」反查），平台账号 ID 与渠道账号 ID
// 不是同一个数字，混用会拿到别人那枚码。
//
// 解析失败返回空串，任务仍按既有 account_id 路径自我证明 —— 不因拿不到识别码就
// 丢消息（fail-open 仅限识别码载荷，不放松租户闸）。
func telegramPollingIdentifyCode(ctx context.Context, accountID uint) string {
	return TelegramIdentifyCodeFor(ctx, accountID)
}

// TelegramIdentifyCodeFor 平台账号 ID → 识别码。未关联/查不到返回空串。
//
// 注册 setWebhook、前端展示回调地址、polling 自投三条路径共用它，
// 保证「贴出去的地址」和「实际回调的地址」带的是同一枚码。
func TelegramIdentifyCodeFor(ctx context.Context, platformAccountID uint) string {
	return PlatformIdentifyCodeFor(ctx, ChannelTelegram, platformAccountID)
}

// PlatformIdentifyCodeFor 任一渠道的平台账号 ID → 识别码。未关联返回空串。
//
// 识别码住在 channel_accounts，平台账号住在各渠道自己的表里，中间靠
// platform_channel_accounts 连起来；任何「拼回调地址」的地方都必须经这里，
// 不能拿平台账号 ID 直接当渠道账号 ID 去查（两者不是同一个数字）。
func PlatformIdentifyCodeFor(ctx context.Context, channel WebhookChannel, platformAccountID uint) string {
	if platformAccountID == 0 {
		return ""
	}
	mappings := repository.NewPlatformChannelAccountRepository()
	channelAccountID, err := mappings.ChannelAccountIDFor(ctx, string(channel), platformAccountID)
	if err != nil || channelAccountID == 0 {
		return ""
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 {
		tenantID = tenant.WriteTenantID(ctx)
	}
	account, err := repository.NewChannelAccountRepository().GetByID(ctx, tenantID, channelAccountID)
	if err != nil || account == nil {
		return ""
	}
	return strings.TrimSpace(account.IdentifyCode)
}

// WithIdentifyCode 给回调地址补上 identify_code（已有则不重复拼）。
//
// 所有「贴到渠道后台的地址」都必须经它 —— 无码地址的回调一律 401，而拒绝只看服务端
// 日志，运营在前端看到的是「配好了却没有消息」。
func WithIdentifyCode(rawURL, identifyCode string) string {
	code := strings.TrimSpace(identifyCode)
	if code == "" || strings.TrimSpace(rawURL) == "" {
		return rawURL
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return rawURL
	}
	query := parsed.Query()
	if strings.TrimSpace(query.Get("identify_code")) != "" {
		return rawURL
	}
	query.Set("identify_code", code)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// buildTelegramPollingWebhookURL 构造 polling → webhook 的自投地址。
// identify_code 走 query（与 webhook 控制器 bindCallbackTenant 的读取口径一致），
// 永不拼进 path；空识别码保持历史 URL 不变。
func buildTelegramPollingWebhookURL(baseURL string, accountID uint, identifyCode string) string {
	u := fmt.Sprintf("%s/api/webhook/telegram/%d", strings.TrimRight(baseURL, "/"), accountID)
	if identifyCode == "" {
		return u
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return u
	}
	q := parsed.Query()
	q.Set("identify_code", identifyCode)
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

// deliverTelegramUpdateWithIdentity 与 deliverTelegramUpdate 同语义，额外携带任务侧识别码。
func deliverTelegramUpdateWithIdentity(ctx context.Context, client *http.Client, accountID uint, webhookSecret, identifyCode string, raw json.RawMessage) error {
	url := buildTelegramPollingWebhookURL(config.UserServerSelfBaseURL(), accountID, identifyCode)
	var lastErr error
	for i := 0; i < 3; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Telegram-Polling-Source", "1")
		if webhookSecret != "" {
			req.Header.Set("X-Telegram-Bot-Api-Secret-Token", webhookSecret)
		}
		req.ContentLength = int64(len(raw))
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			if sleepCtx(ctx, 200*time.Millisecond) {
				return ctx.Err()
			}
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			return fmt.Errorf("polling → webhook 返回 %d（不重试）", resp.StatusCode)
		}
		lastErr = fmt.Errorf("polling → webhook 返回 %d", resp.StatusCode)
		if sleepCtx(ctx, 200*time.Millisecond) {
			return ctx.Err()
		}
	}
	return lastErr
}

func extractUpdateID(raw json.RawMessage) int64 {
	var probe struct {
		UpdateID int64 `json:"update_id"`
	}
	_ = json.Unmarshal(raw, &probe)
	return probe.UpdateID
}

func isTelegramAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "401") || strings.Contains(msg, "Unauthorized")
}

func isTelegramConflictError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "409") || strings.Contains(msg, "conflict") || strings.Contains(msg, "terminated by other getupdates")
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return true
	case <-t.C:
		return false
	}
}
