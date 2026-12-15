package controller

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"hivemtk-user/internal/channelbot/onebot"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
	"hivemtk-user/internal/service/translation"
)

// WebhookController 多渠道 Webhook 控制器
// 对应 多渠道 Webhook
// 通用路由 /api/webhook/:channel[/:account_id] 只受理 service.webhookInboundCapable
// 里那些确有入站适配器的渠道；钉钉/微信公众号各有专用回调入口，不走通用路由。
type WebhookController struct {
	svc          *service.WebhookService
	waCloudSvc   *service.WhatsAppCloudService
	dtAppSvc     *service.DingTalkAppService
	feishuSvc    *service.FeishuService
	langResolver *translation.LangConfigResolver
}

// NewWebhookController 创建 Webhook 控制器
func NewWebhookController(svc *service.WebhookService) *WebhookController {
	return &WebhookController{
		svc: svc,
	}
}

// SetWhatsAppCloudService 注入 WhatsApp Cloud 账号服务（用于回调 URL 验证）
func (c *WebhookController) SetWhatsAppCloudService(svc *service.WhatsAppCloudService) {
	c.waCloudSvc = svc
}

// SetDingTalkAppService 注入钉钉应用账号服务（用于回调验签 + 入站收消息）
func (c *WebhookController) SetDingTalkAppService(svc *service.DingTalkAppService) {
	c.dtAppSvc = svc
}

// SetFeishuService 注入飞书账号服务（用于回调 URL 验证：比对 VerifyToken）
func (c *WebhookController) SetFeishuService(svc *service.FeishuService) {
	c.feishuSvc = svc
}

// SetLangResolver 注入多语言解析器（v1.2 出海方案）。
// 未注入时仍可正常工作，ctx 中语言走默认 zh 兜底。
func (c *WebhookController) SetLangResolver(r *translation.LangConfigResolver) {
	c.langResolver = r
}

// Stop 关闭后台 worker（用于测试或优雅退出）
func (c *WebhookController) Stop() {
	if c.svc != nil {
		c.svc.Stop(context.Background())
	}
}

// RegisterRoutes 注册路由（公开，不需要鉴权）
func (c *WebhookController) RegisterRoutes(r *gin.Engine) {
	wh := r.Group("/api/webhook")
	if c.svc != nil {
		wh.Use(middleware.WebhookTenantBinding(c.svc.ResolveWebhookAccountTenant))
	}
	{
		wh.POST("/:channel/:account_id", c.Receive)
		wh.POST("/:channel", c.ReceiveWithoutAccount)
		// 队列水位（待处理事件数、积压长度）是运营内部指标，不属于渠道回调面：
		// /health 留给外部探活（只有一个 ok），stats 改到超管可读——
		// 判据是"这条口的读者是谁"：渠道方与监控脚本只读健康位，水位是给后台看板用的。
		// TenantMiddleware 不能省：uni_webhook_events 是租户表，on 模式下没有租户绑定
		// 的 Count 会被隔离 callback 拒绝，而 PendingCount 把错误丢进返回值外，
		// 于是这条口在超管面前永远报 0（看着"没有积压"的库其实堵满了）。
		wh.GET("/stats", middleware.JWTAuthMiddleware(), middleware.TenantMiddleware(), middleware.AdminAuthMiddleware(), c.Stats)
		wh.GET("/health", c.Health)
		wh.GET("/wecom/:account_id", c.WeComVerify)
		wh.GET("/wecomcs/:account_id", c.WeComCSVerify)
		wh.GET("/feishu/:account_id", c.FeishuVerify)
		wh.GET("/whatsapp/:account_id", c.WhatsAppVerify)
		wh.GET("/dingtalk/:account_id", c.DingTalkVerify)
		wh.POST("/dingtalk/:account_id", c.DingTalkReceive)
	}
	// OneBot 反向 WS 是协议端到服务端的长连接，路径按协议独立在根上
	// （/ws/onebot/:account_id），不套 webhook 租户中间件：鉴权靠 access_token。
	r.GET("/ws/onebot/:account_id", c.OneBotWS)
}

// bindCallbackTenant 在所有部署模式下按识别码验证渠道账号，并返回权威账号 ID。
//
// 返回值里的 accountID 是**平台表主键**（下游 dispatch* 用它取 AppSecret/BotToken/
// AESKey），不是 channel_accounts.id。两者混淆过一次：识别码解析出 channel_accounts.id
// 后直接当平台 ID 用，只有在两表 ID 恰好相等时才跑通，错位就用别人的凭据验签。
// 现在统一经 platformMappings 换算，换算不出来就拒绝，不猜同号账号。
func (c *WebhookController) bindCallbackTenant(ctx *gin.Context, reqCtx context.Context, channel service.WebhookChannel, accountID string) (context.Context, string, bool) {
	if c.svc == nil {
		response.Envelope(ctx, http.StatusServiceUnavailable, gin.H{"accepted": false, "reason": "webhook service unavailable"})
		return reqCtx, "", false
	}
	// T059：TG hook / 三方上报可在 query（或 X-Channel-Identify-Code 头）携带渠道识别码，
	// 由 ChannelResolver 全局唯一反查租户/账号；歧义/未命中 fail-closed，不回落默认租户。
	code := strings.TrimSpace(ctx.Query("identify_code"))
	if code == "" {
		code = strings.TrimSpace(ctx.GetHeader("X-Channel-Identify-Code"))
	}
	if code != "" {
		resolved, rerr := c.svc.ResolveByIdentifyCode(reqCtx, code)
		if rerr != nil || resolved == nil || resolved.TenantID == 0 || resolved.AccountID == 0 {
			logger.Errorf("[SECURITY] webhook 识别码解析失败 channel=%s ip=%s", channel, ctx.ClientIP())
			response.Envelope(ctx, http.StatusNotFound, gin.H{"accepted": false, "reason": "unknown identify code"})
			return reqCtx, "", false
		}
		if !strings.EqualFold(strings.TrimSpace(resolved.ChannelCode), strings.TrimSpace(string(channel))) {
			logger.Errorf("[SECURITY] webhook 识别码与渠道冲突 channel=%s ip=%s", channel, ctx.ClientIP())
			response.Envelope(ctx, http.StatusNotFound, gin.H{"accepted": false, "reason": "identify code/channel mismatch"})
			return reqCtx, "", false
		}
		boundCtx := tenant.WithTenantID(reqCtx, resolved.TenantID)
		platformAccountID, convErr := c.svc.CallbackAccountID(boundCtx, channel, resolved.AccountID)
		if convErr != nil {
			logger.Errorf("[SECURITY] webhook 渠道账号无平台账号映射 channel=%s channel_account=%d ip=%s: %v",
				channel, resolved.AccountID, ctx.ClientIP(), convErr)
			response.Envelope(ctx, http.StatusNotFound, gin.H{
				"accepted": false,
				"reason":   "渠道账号未关联平台账号（请在渠道专用页重建该账号，或执行存量回填迁移）",
			})
			return reqCtx, "", false
		}
		// CH-07：显式账号引用必须指向同一个账号。回调 URL 里的数字可能是平台表主键
		// （渠道专用页生成），也可能是 channel_accounts.id（渠道账号页生成），
		// 两者只要有一个对得上即视为一致；都不对上才拒绝，绝不换号。
		if ref := strings.TrimSpace(accountID); ref != "" {
			n, perr := strconv.ParseUint(ref, 10, 64)
			if perr != nil || n == 0 || (uint(n) != platformAccountID && uint(n) != resolved.AccountID) {
				logger.Errorf("[SECURITY] webhook 识别码与路径账号冲突 channel=%s path=%s platform=%d channel_account=%d ip=%s",
					channel, ref, platformAccountID, resolved.AccountID, ctx.ClientIP())
				response.Envelope(ctx, http.StatusNotFound, gin.H{"accepted": false, "reason": "identify code/account mismatch"})
				return reqCtx, "", false
			}
		}
		return boundCtx, strconv.FormatUint(uint64(platformAccountID), 10), true
	}
	// 无识别码即拒绝：四条链路统一只用渠道识别码识别账号，
	// 表主键自证 / integration_accounts 反查 / 全表单租户 这三条 legacy 回落全部下线。
	//
	// 这样做的代价是存量对接方必须补识别码；收益是「同一个渠道不同调用方走不同鉴权路径」
	// 的隐式行为消失，运维看配置就能知道走哪套。自用部署下这个取舍是值得的。
	logger.Errorf("[SECURITY] webhook 缺少渠道识别码，拒绝 channel=%s account=%s ip=%s",
		channel, accountID, ctx.ClientIP())
	response.Envelope(ctx, http.StatusUnauthorized, gin.H{
		"accepted": false,
		"reason":   "缺少渠道识别码（?identify_code= 或 X-Channel-Identify-Code）",
	})
	return reqCtx, "", false
}

// Receive godoc
// @Summary      接收渠道 Webhook 回调
// @Description  通用渠道回调入口，按 channel 路由到不同处理逻辑
// @Tags         Webhook
// @Accept       json
// @Produce      json
// @Param        channel     path   string  true   "渠道：wecom/whatsapp/telegram/qq/feishu/douyin/tiktok（其余渠道有专用入口或无服务端回调，通用路由返回 400）"
// @Param        account_id  path   string  true   "账号 ID"
// @Param        body        body   object  true   "渠道原始 payload"
// @Success      200  {object}  response.Response  "处理成功"
// @Failure      400  {object}  response.Response  "参数错误"
// @Router       /api/webhook/{channel}/{account_id} [post]
func (c *WebhookController) Receive(ctx *gin.Context) {
	channel := service.WebhookChannel(strings.ToLower(ctx.Param("channel")))
	accountID := ctx.Param("account_id")

	body, err := service.ReadAll(ctx.Request.Body)
	if err != nil {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{
			"accepted": false,
			"reason":   "read body: " + err.Error(),
		})
		return
	}

	reqCtx := middleware.InjectLangToCtx(ctx.Request.Context(), c.langResolver, "", 0)

	// 识别码同时证明租户、渠道和账号，校验成功后使用权威账号 ID。
	reqCtx, accountID, bound := c.bindCallbackTenant(ctx, reqCtx, channel, accountID)
	if !bound {
		return
	}

	// QQ 开放平台 Op13 回调地址验证：需同步返回 Ed25519 签名，不走入队流程
	if channel == service.ChannelQQ {
		if handled, payload := c.svc.HandleQQCallbackChallenge(reqCtx, accountID, body); handled {
			response.Envelope(ctx, http.StatusOK, payload)
			return
		}
	}

	// Slack Events API url_verification：先验签再回 challenge，不走入队流程。
	if channel == service.ChannelSlack {
		challenge, handled, verr := c.svc.HandleSlackURLVerification(reqCtx, accountID, body, extractHeaders(ctx))
		if handled {
			if verr != nil {
				ctx.String(http.StatusUnauthorized, "slack url_verification failed: "+verr.Error())
				return
			}
			response.Envelope(ctx, http.StatusOK, gin.H{"challenge": challenge})
			return
		}
	}

	if channel == service.ChannelFeishu {
		challenge, handled, verr := c.svc.HandleFeishuURLVerification(reqCtx, accountID, body)
		if handled {
			if verr != nil {
				ctx.String(http.StatusUnauthorized, "feishu url_verification failed: "+verr.Error())
				return
			}
			response.Envelope(ctx, http.StatusOK, gin.H{"challenge": challenge})
			return
		}
	}

	// 抖音开放平台「保存回调地址」握手：必须把 challenge 原样放进响应体，
	// 否则控制台那一步就过不去，后续 im_receive_msg 一条都收不到（批G-2）。
	// 只挂在 douyin 上：TikTok 是否需要同样的回显尚未取到可引用原文（审计 §16.3），
	// 不拿别家的契约往它身上套。
	if channel == service.ChannelDouyin {
		challenge, handled, verr := c.svc.HandleDouyinURLVerification(reqCtx, accountID, body, extractHeaders(ctx))
		if handled {
			if verr != nil {
				ctx.String(http.StatusUnauthorized, "douyin url_verification failed: "+verr.Error())
				return
			}
			ctx.Data(http.StatusOK, "application/json; charset=utf-8", challenge)
			return
		}
	}

	req := &service.ReceiveRequest{
		Channel:   channel,
		AccountID: accountID,
		Body:      body,
		Headers:   extractHeaders(ctx),
		SourceIP:  ctx.ClientIP(),
		Query:     extractQuery(ctx),
	}

	result, _ := c.svc.Receive(reqCtx, req)
	if (channel == service.ChannelWeComCS || channel == service.ChannelWeCom) && result.Accepted {
		ctx.String(http.StatusOK, "success")
		return
	}
	status := http.StatusOK
	if result.QueueFull {
		ctx.Header("Retry-After", "30")
		response.Envelope(ctx, http.StatusServiceUnavailable, result)
		return
	}
	if !result.Accepted {
		status = http.StatusBadRequest
		if result.VerifyFail {
			status = http.StatusUnauthorized
		}
		if result.RateLimit {
			status = http.StatusTooManyRequests
		}
	}
	response.Envelope(ctx, status, result)
}

// ReceiveWithoutAccount godoc
// @Summary      接收渠道 Webhook 回调（无 account_id）
// @Description  某些渠道不需要账号上下文，如飞书事件订阅
// @Tags         Webhook
// @Accept       json
// @Produce      json
// @Param        channel  path   string  true  "渠道"
// @Param        body     body   object  true  "原始 payload"
// @Success      200  {object}  response.Response  "成功"
// @Router       /api/webhook/{channel} [post]
func (c *WebhookController) ReceiveWithoutAccount(ctx *gin.Context) {
	channel := service.WebhookChannel(strings.ToLower(ctx.Param("channel")))

	body, err := service.ReadAll(ctx.Request.Body)
	if err != nil {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{
			"accepted": false,
			"reason":   "read body: " + err.Error(),
		})
		return
	}

	accountID := extractAccountID(body)

	reqCtx := middleware.InjectLangToCtx(ctx.Request.Context(), c.langResolver, "", 0)

	// 无路径账号时由识别码补齐；载荷显式指定账号仍须匹配。
	reqCtx, accountID, bound := c.bindCallbackTenant(ctx, reqCtx, channel, accountID)
	if !bound {
		return
	}

	req := &service.ReceiveRequest{
		Channel:   channel,
		AccountID: accountID,
		Body:      body,
		Headers:   extractHeaders(ctx),
		SourceIP:  ctx.ClientIP(),
		Query:     extractQuery(ctx),
	}

	result, _ := c.svc.Receive(reqCtx, req)
	if (channel == service.ChannelWeComCS || channel == service.ChannelWeCom) && result.Accepted {
		ctx.String(http.StatusOK, "success")
		return
	}
	status := http.StatusOK
	if !result.Accepted {
		status = http.StatusBadRequest
		if (channel == service.ChannelWeComCS || channel == service.ChannelWeCom) && result.VerifyFail {
			status = http.StatusUnauthorized
		}
	}
	response.Envelope(ctx, status, result)
}

// @Summary      企微 URL 验证（GET 挑战）
// @Tags      webhook
// @Router    /api/webhook/wecom/{account_id} [get]
// WeComVerify 企微 URL 验证（GET 挑战）
// 路由: GET /api/webhook/wecom/{account_id}?msg_signature=...&timestamp=...&nonce=...&echostr=...
func (c *WebhookController) WeComVerify(ctx *gin.Context) {
	reqCtx, accountID, bound := c.bindCallbackTenant(ctx, ctx.Request.Context(), service.ChannelWeCom, ctx.Param("account_id"))
	if !bound {
		return
	}
	sig := ctx.Query("msg_signature")
	ts := ctx.Query("timestamp")
	nonce := ctx.Query("nonce")
	echo := ctx.Query("echostr")

	if sig == "" || ts == "" || nonce == "" || echo == "" {
		ctx.String(http.StatusBadRequest, "missing signature params")
		return
	}

	plain, err := c.svc.VerifyWeComApplication(reqCtx, accountID, echo, extractQuery(ctx))
	if err != nil {
		ctx.String(http.StatusUnauthorized, "verify failed")
		return
	}
	ctx.Data(http.StatusOK, "text/plain; charset=utf-8", plain)
}

func (c *WebhookController) WeComCSVerify(ctx *gin.Context) {
	reqCtx, accountID, bound := c.bindCallbackTenant(ctx, ctx.Request.Context(), service.ChannelWeComCS, ctx.Param("account_id"))
	if !bound {
		return
	}
	query := map[string]string{
		"msg_signature": ctx.Query("msg_signature"),
		"timestamp":     ctx.Query("timestamp"),
		"nonce":         ctx.Query("nonce"),
		"echostr":       ctx.Query("echostr"),
	}
	if query["msg_signature"] == "" || query["timestamp"] == "" || query["nonce"] == "" || query["echostr"] == "" {
		ctx.String(http.StatusBadRequest, "missing signature params")
		return
	}
	echo, err := c.svc.HandleWeComCSVerify(reqCtx, accountID, query)
	if err != nil {
		ctx.String(http.StatusUnauthorized, "verify failed")
		return
	}
	ctx.String(http.StatusOK, "%s", echo)
}

// OneBotWS OneBot v11 反向 WebSocket 入口。
// 路由: GET /ws/onebot/{account_id}（Authorization: Bearer <access_token>）
//
// 鉴权必须先于 Upgrade：token 不对直接 401，不建立连接、不登记。
func (c *WebhookController) OneBotWS(ctx *gin.Context) {
	if c.svc == nil {
		ctx.String(http.StatusServiceUnavailable, "webhook service unavailable")
		return
	}
	accountID := ctx.Param("account_id")
	acc := c.svc.OneBotAccountForWS(ctx.Request.Context(), accountID)
	if acc == nil || acc.AccessToken == "" {
		ctx.String(http.StatusUnauthorized, "unknown account or access_token missing")
		return
	}
	if !onebot.VerifyToken(acc.AccessToken, ctx.GetHeader("Authorization"), ctx.Query("access_token")) {
		ctx.String(http.StatusUnauthorized, "invalid access token")
		return
	}
	up := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		// 协议端是服务器到服务器的连接，没有浏览器 Origin；跨域校验不适用。
		CheckOrigin: func(*http.Request) bool { return true },
	}
	conn, err := up.Upgrade(ctx.Writer, ctx.Request, nil)
	if err != nil {
		logger.Warnf("[OneBotWS] upgrade failed account=%s: %v", accountID, err)
		return
	}
	mgr := c.svc.OneBotWSManager()
	wsc := mgr.Register(acc.ID, acc.SelfID, conn)
	mgr.RunReadLoop(acc.ID, wsc)
}

// FeishuVerify 飞书 URL 验证（GET 挑战）
// 路由: GET /api/webhook/feishu/{account_id}?challenge=...&token=...&type=url_verification
//
// 飞书 URL 验证：先校验 query 的 token 与账号存储的 VerificationToken 一致，
// 一致才回显 challenge（与 WhatsAppVerify / DingTalkVerify 同模式，避免任意第三方
// 伪造挑战完成回调地址绑定）。
// FeishuVerify godoc
// @Summary      飞书回调 URL 验证
// @Description  飞书事件订阅 URL 配置时调用，回显 challenge 完成验证
// @Tags         Webhook
// @Produce      json
// @Param        account_id  path   string  true  "账号 ID"
// @Param        challenge   query  string  true  "飞书 challenge"
// @Param        token       query  string  true  "VerificationToken"
// @Success      200  {object}  map[string]string  "验证通过"
// @Router       /api/webhook/feishu/{account_id} [get]
func (c *WebhookController) FeishuVerify(ctx *gin.Context) {
	accountIDStr := ctx.Param("account_id")
	accountID, err := strconv.ParseUint(accountIDStr, 10, 64)
	if err != nil {
		ctx.String(http.StatusBadRequest, "invalid account_id")
		return
	}
	challenge := ctx.Query("challenge")
	if challenge == "" {
		ctx.String(http.StatusBadRequest, "missing challenge")
		return
	}
	token := ctx.Query("token")
	if token == "" {
		ctx.String(http.StatusBadRequest, "missing token")
		return
	}
	if c.feishuSvc == nil {
		ctx.String(http.StatusServiceUnavailable, "feishu service not configured")
		return
	}
	acc, err := c.feishuSvc.GetAccount(ctx.Request.Context(), uint(accountID))
	if err != nil || acc == nil {
		ctx.String(http.StatusNotFound, "account not found")
		return
	}

	if acc.VerificationToken == "" {
		ctx.String(http.StatusForbidden, "account not configured for verification")
		return
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(acc.VerificationToken)) != 1 {
		ctx.String(http.StatusForbidden, "verification failed")
		return
	}
	response.Envelope(ctx, http.StatusOK, gin.H{"challenge": challenge})
}

// WhatsAppVerify 处理 Meta 回调 URL 验证挑战（GET）
// 路由: GET /api/webhook/whatsapp/{account_id}
// Meta 在「Webhook 配置」中填入回调 URL 后会发送 GET 校验：
//
//	hub.mode=subscribe & hub.verify_token=<配置的 token> & hub.challenge=<随机串>
//
// 仅当 hub.verify_token 与账号存储的 VerifyToken 一致时才回显 hub.challenge。
// WhatsAppVerify godoc
// @Summary      WhatsApp Cloud 回调 URL 验证
// @Description  Meta 配置 Webhook 时调用，校验 verify_token 后回显 challenge
// @Tags         Webhook
// @Produce      plain
// @Param        account_id      path  string  true  "账号 ID"
// @Param        hub.mode        query string true  "固定 subscribe"
// @Param        hub.verify_token query string true  "校验 token"
// @Param        hub.challenge   query string true  "回显 challenge"
// @Success      200  {string}  string  "challenge"
// @Router       /api/webhook/whatsapp/{account_id} [get]
func (c *WebhookController) WhatsAppVerify(ctx *gin.Context) {
	accountIDStr := ctx.Param("account_id")
	accountID, err := strconv.ParseUint(accountIDStr, 10, 64)
	if err != nil {
		ctx.String(http.StatusBadRequest, "invalid account_id")
		return
	}
	if c.waCloudSvc == nil {
		ctx.String(http.StatusServiceUnavailable, "whatsapp cloud service not configured")
		return
	}
	acc, err := c.waCloudSvc.GetAccount(ctx.Request.Context(), uint(accountID))
	if err != nil || acc == nil {
		ctx.String(http.StatusNotFound, "account not found")
		return
	}
	mode := ctx.Query("hub.mode")
	token := ctx.Query("hub.verify_token")
	challenge := ctx.Query("hub.challenge")
	if mode != "subscribe" || subtle.ConstantTimeCompare([]byte(token), []byte(acc.VerifyToken)) != 1 {
		ctx.String(http.StatusForbidden, "verification failed")
		return
	}
	ctx.String(http.StatusOK, challenge)
}

// @Summary      钉钉回调 URL 验证（GET）
// @Tags      webhook
// @Router    /api/webhook/dingtalk/{account_id} [get]
// DingTalkVerify 钉钉回调 URL 验证（GET）
// 路由: GET /api/webhook/dingtalk/{account_id}?signature=...&timestamp=...&nonce=...&echostr=...
// 钉钉对配置的回调地址发起 GET，携带 signature/timestamp/nonce/echostr。
// 本地用 token 计算 signature 比对；一致则回显 echostr（配置了 AESKey 时先解密）。
func (c *WebhookController) DingTalkVerify(ctx *gin.Context) {
	accountIDStr := ctx.Param("account_id")
	accountID, err := strconv.ParseUint(accountIDStr, 10, 64)
	if err != nil {
		ctx.String(http.StatusBadRequest, "invalid account_id")
		return
	}
	if c.dtAppSvc == nil {
		ctx.String(http.StatusServiceUnavailable, "dingtalk app service not configured")
		return
	}
	signature := ctx.Query("signature")
	timestamp := ctx.Query("timestamp")
	nonce := ctx.Query("nonce")
	echostr := ctx.Query("echostr")
	if signature == "" || timestamp == "" || nonce == "" || echostr == "" {
		ctx.String(http.StatusBadRequest, "missing signature params")
		return
	}
	plain, err := c.dtAppSvc.VerifyCallback(ctx.Request.Context(), uint(accountID), signature, timestamp, nonce, echostr)
	if err != nil {
		ctx.String(http.StatusUnauthorized, "verify failed: "+err.Error())
		return
	}
	ctx.String(http.StatusOK, plain)
}

// @Summary      钉钉回调收消息（POST）
// @Tags      webhook
// @Router    /api/webhook/dingtalk/{account_id} [post]
// DingTalkReceive 钉钉回调收消息（POST）
// 路由: POST /api/webhook/dingtalk/{account_id}
// 请求体为 {"encrypt":"..."}（配置 AESKey 时）或明文消息 JSON。
// 解析后入消息中台并经统一 AI 派发管线触发智能体。
func (c *WebhookController) DingTalkReceive(ctx *gin.Context) {
	accountIDStr := ctx.Param("account_id")
	accountID, err := strconv.ParseUint(accountIDStr, 10, 64)
	if err != nil {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{"accepted": false, "reason": "invalid account_id"})
		return
	}
	if c.dtAppSvc == nil {
		response.Envelope(ctx, http.StatusServiceUnavailable, gin.H{"accepted": false, "reason": "dingtalk app service not configured"})
		return
	}
	body, err := service.ReadAll(ctx.Request.Body)
	if err != nil {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{"accepted": false, "reason": "read body: " + err.Error()})
		return
	}
	reqCtx := middleware.InjectLangToCtx(ctx.Request.Context(), c.langResolver, "", 0)
	if err := c.dtAppSvc.ReceiveMessage(reqCtx, uint(accountID), body, extractQuery(ctx), extractHeaders(ctx)); err != nil {
		response.Envelope(ctx, http.StatusBadRequest, gin.H{"accepted": false, "reason": err.Error()})
		return
	}
	response.Envelope(ctx, http.StatusOK, gin.H{"accepted": true})
}

// @Summary      Webhook 队列统计（待处理/队列长度）
// @Tags      webhook
// @Router    /api/webhook/stats [get]
// Stats 统计
func (c *WebhookController) Stats(ctx *gin.Context) {
	pending := c.svc.PendingCount(ctx.Request.Context())
	queueLen := c.svc.QueueLen(ctx.Request.Context())
	response.Success(ctx, gin.H{
		"pending_events": pending,
		"queue_length":   queueLen,
	}, "ok")
}

// @Summary      健康检查
// @Tags      webhook
// @Router    /api/webhook/health [get]
// Health 健康检查
func (c *WebhookController) Health(ctx *gin.Context) {
	response.Success(ctx, gin.H{"status": "ok"}, "ok")
}

func extractHeaders(ctx *gin.Context) map[string]string {
	headers := make(map[string]string)
	for _, k := range []string{
		"X-Signature", "Signature", "X-Hub-Signature-256",
		"X-Douyin-Signature", "X-Lark-Signature",
		// TikTok Business 事件回调（官方把 t=/s= 两段放在同一个头里）。
		// 不列进白名单的话 service 层永远看不到签名，真实回调会以「缺头」被拒，
		// 而 service 单测自己构造 headers 照样全绿 —— 批A 钉钉踩过的同一个洞。
		"TikTok-Signature",
		"X-Wechat-Timestamp", "X-Wechat-Nonce", "X-Wechat-Signature",
		"X-Telegram-Bot-Api-Secret-Token",
		// QQ 开放平台 Ed25519 验签头（webhook 事件推送必带）
		"X-Signature-Ed25519", "X-Signature-Timestamp",
		// 钉钉企业内部机器人明文回调验签头（官方就叫 timestamp / sign）
		"Timestamp", "Sign",
		// 025 平台批：Slack v0 签名、OneBot Bearer token、custom X-Hive-Signature。
		"X-Slack-Signature", "X-Slack-Request-Timestamp",
		"Authorization", "X-Hive-Signature",
	} {
		if v := ctx.GetHeader(k); v != "" {
			headers[k] = v
		}
	}
	return headers
}

func extractQuery(ctx *gin.Context) map[string]string {
	q := make(map[string]string)
	for _, k := range []string{"signature", "msg_signature", "timestamp", "nonce", "echostr", "challenge", "token", "type"} {
		if v := ctx.Query(k); v != "" {
			q[k] = v
		}
	}
	return q
}

func extractAccountID(body []byte) string {
	s := string(body)
	idx := strings.Index(s, "\"account_id\"")
	if idx < 0 {
		idx = strings.Index(s, "\"accountId\"")
	}
	if idx < 0 {
		return ""
	}
	rest := s[idx:]
	colon := strings.Index(rest, ":")
	if colon < 0 {
		return ""
	}
	rest = rest[colon+1:]
	rest = strings.TrimSpace(rest)
	if !strings.HasPrefix(rest, "\"") {
		return ""
	}
	rest = rest[1:]
	end := strings.Index(rest, "\"")
	if end < 0 {
		return ""
	}
	return rest[:end]
}

// SetSalesEngine 注入 智能体引擎（在 main.go 中调用）
func (c *WebhookController) SetSalesEngine(e *service.SalesEngine) {
	if c.svc != nil {
		c.svc.SetSalesEngine(context.Background(), e)
	}
}

// SetSmartOrchestrator 注入智能体统一编排器（在 router 中调用）
// 注入后 Webhook 入站消息会走 SmartCSOrchestrator.HandleIncoming 9 步编排
func (c *WebhookController) SetSmartOrchestrator(o *service.SmartCSOrchestrator) {
	if c.svc != nil {
		c.svc.SetSmartOrchestrator(context.Background(), o)
	}
}

// SetAgentBindingService 注入渠道智能体绑定服务（在 router 中调用）
// 注入后 triggerSalesEngine/triggerSmartOrchestrator 会先按 (channel_type, account_id)
// 加载绑定的智能体上下文，再调用 SalesEngine.HandleWithAgent 按智能体配置执行
func (c *WebhookController) SetAgentBindingService(svc *service.ChannelAgentBindingService) {
	if c.svc != nil {
		c.svc.SetAgentBindingService(context.Background(), svc)
	}
}
