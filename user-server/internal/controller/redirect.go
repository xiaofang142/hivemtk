package controller

import (
	"context"
	"errors"
	"fmt"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils/logger"
	cardsvc "hivemtk-user/internal/service/cards"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// RedirectController 短链重定向控制器
//
// 私域部署（升级）：
//   - 抖音 / 快手 / 小红书 / 闲鱼 四个平台的卡片短链统一跳转到「卡片聊天页」
//   - 卡片聊天页包含卡片信息 + 联系客服按钮，点击按钮打开 /chat/embed/{platform}_card
//   - 不再直接 302 跳转到外部 redirect_url，避免跳出客服域
//
// 五层架构修复：所有 service 由 router 注入，controller 不再直接访问数据库
type RedirectController struct {
	shortLinkService            cardsvc.ShortLinkService
	douyinCardService           cardsvc.DouyinCardService
	kuaishouCardService         cardsvc.KuaishouCardService
	xiaohongshuCardService      cardsvc.XiaohongshuCardService
	xianyuCardService           cardsvc.XianyuCardService
	douyinCardStatsService      cardsvc.DouyinCardStatsService
	kuaishouCardStatsService    *cardsvc.KuaishouCardStatsService
	xiaohongshuCardStatsService cardsvc.XiaohongshuCardStatsService
	xianyuCardStatsService      cardsvc.XianyuCardStatsService
	tiktokCardService           cardsvc.TikTokCardService
}

// NewRedirectController 创建短链重定向控制器（service 由 router 注入）
func NewRedirectController(
	shortLinkService cardsvc.ShortLinkService,
	douyinCardService cardsvc.DouyinCardService,
	kuaishouCardService cardsvc.KuaishouCardService,
	xiaohongshuCardService cardsvc.XiaohongshuCardService,
	xianyuCardService cardsvc.XianyuCardService,
	douyinCardStatsService cardsvc.DouyinCardStatsService,
	kuaishouCardStatsService *cardsvc.KuaishouCardStatsService,
	xiaohongshuCardStatsService cardsvc.XiaohongshuCardStatsService,
	xianyuCardStatsService cardsvc.XianyuCardStatsService,
	tiktokCardService cardsvc.TikTokCardService,
) *RedirectController {
	return &RedirectController{
		shortLinkService:            shortLinkService,
		douyinCardService:           douyinCardService,
		kuaishouCardService:         kuaishouCardService,
		xiaohongshuCardService:      xiaohongshuCardService,
		xianyuCardService:           xianyuCardService,
		douyinCardStatsService:      douyinCardStatsService,
		kuaishouCardStatsService:    kuaishouCardStatsService,
		xiaohongshuCardStatsService: xiaohongshuCardStatsService,
		xianyuCardStatsService:      xianyuCardStatsService,
		tiktokCardService:           tiktokCardService,
	}
}

// @Summary      重定向短链
// @Tags      redirect
// @Router    /api/s/{code} [get]
// RedirectShortLink 重定向短链
func (ctrl *RedirectController) RedirectShortLink(ctx *gin.Context) {
	code := ctx.Param("code")
	if code == "" {
		ctx.String(http.StatusBadRequest, "无效的短链")
		return
	}

	// F-S107-01：密码校验、过期/禁用判定和访问记录必须在任何渲染/跳转之前完成。
	//
	// 这里唯一可信的目标地址是 AccessShortLink 校验通过后返回的 OriginalURL；
	// 不再先 GetByShortCode 拿一份"未鉴权"的 original_url 再用它跳转——那种写法
	// 正是本次缺陷的成因：认证错误被当成 telemetry 记日志后继续放行。
	accessResp, err := ctrl.shortLinkService.AccessShortLink(ctx.Request.Context(), &dto.AccessShortLinkRequest{
		ShortCode: code,
		Password:  shortLinkRequestPassword(ctx),
		UserAgent: ctx.GetHeader("User-Agent"),
		IP:        ctx.ClientIP(),
		Referer:   ctx.GetHeader("Referer"),
	})
	if err != nil {
		writeShortLinkAccessError(ctx, code, err)
		return
	}

	baseURL := buildBaseURL(ctx)

	originalURL := accessResp.OriginalURL

	if id, ok := extractCardID(originalURL, "/douyin/card/"); ok {
		renderCardChatPage(ctx, ctrl.douyinCardService.GenerateCardChatPage, id, baseURL,
			func() { ctrl.recordCardView("douyin", id, ctx) })
		return
	}

	if id, ok := extractCardID(originalURL, "/kuaishou/card/"); ok {
		renderCardChatPage(ctx, ctrl.kuaishouCardService.GenerateCardChatPage, id, baseURL,
			func() { ctrl.recordCardView("kuaishou", id, ctx) })
		return
	}

	if id, ok := extractCardID(originalURL, "/xiaohongshu/card/"); ok {
		renderCardChatPage(ctx, ctrl.xiaohongshuCardService.GenerateCardChatPage, id, baseURL,
			func() { ctrl.recordCardView("xiaohongshu", id, ctx) })
		return
	}

	if id, ok := extractCardID(originalURL, "/xianyu/card/"); ok {
		renderCardChatPage(ctx, ctrl.xianyuCardService.GenerateCardChatPage, id, baseURL,
			func() { ctrl.recordCardView("xianyu", id, ctx) })
		return
	}

	if id, ok := extractCardID(originalURL, "/tiktok/card/"); ok {
		ctrl.renderTiktokCard(ctx, id)
		return
	}

	target := originalURL
	if u, err := url.Parse(target); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		ctx.String(http.StatusBadRequest, "非法的跳转地址")
		return
	}
	ctx.Redirect(http.StatusFound, target)
}

// shortLinkRequestPassword 读取访客提交的访问密码。
//
// 只接受 POST 表单字段和显式请求头：不读 query，避免密码进反向代理 access log、
// 浏览器历史与跨站 Referer。GET 请求没有密码时返回空串，由服务层判定"需要密码"。
func shortLinkRequestPassword(ctx *gin.Context) string {
	if password := ctx.GetHeader("X-ShortLink-Password"); password != "" {
		return password
	}
	if ctx.Request.Method == http.MethodPost {
		return ctx.PostForm("password")
	}
	return ""
}

// writeShortLinkAccessError 把短链访问失败映射成**不含目标地址**的响应。
//
// 密码类失败一律 401 + 重新渲染密码页，绝不设置 Location，也不回显
// original_url / title；限流 429 + Retry-After；过期/禁用 410；不存在 404。
func writeShortLinkAccessError(ctx *gin.Context, code string, err error) {
	var rateLimit *cardsvc.ShortLinkRateLimitError
	switch {
	case errors.As(err, &rateLimit):
		retryAfter := int(rateLimit.RetryAfter.Seconds())
		if retryAfter < 1 {
			retryAfter = 1
		}
		ctx.Header("Retry-After", strconv.Itoa(retryAfter))
		renderShortLinkPasswordPage(ctx, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
	case errors.Is(err, cardsvc.ErrShortLinkPasswordRequired):
		renderShortLinkPasswordPage(ctx, http.StatusUnauthorized, "该短链需要访问密码")
	case errors.Is(err, cardsvc.ErrShortLinkPasswordWrong):
		renderShortLinkPasswordPage(ctx, http.StatusUnauthorized, "密码错误，请重试")
	case errors.Is(err, cardsvc.ErrShortLinkInactive):
		ctx.String(http.StatusGone, "短链已过期或已停用")
	case errors.Is(err, cardsvc.ErrShortLinkNotFound):
		ctx.String(http.StatusNotFound, "短链不存在")
	default:
		logger.Errorf("[RedirectShortLink] 短链访问失败（code=%s）: %v", code, err)
		ctx.String(http.StatusInternalServerError, "短链访问失败")
	}
}

// renderShortLinkPasswordPage 渲染访问密码输入页（同路径 POST 提交）。
func renderShortLinkPasswordPage(ctx *gin.Context, status int, hint string) {
	ctx.Header("Cache-Control", "no-store")
	ctx.Header("Referrer-Policy", "no-referrer")
	ctx.Header("X-Content-Type-Options", "nosniff")
	ctx.Header("Content-Type", "text/html; charset=utf-8")
	ctx.String(status, shortLinkPasswordPageHTML(hint))
}

func shortLinkPasswordPageHTML(hint string) string {
	return `<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1.0">
<meta name="robots" content="noindex,nofollow">
<title>访问密码</title>
<style>
body{font-family:-apple-system,BlinkMacSystemFont,"PingFang SC","Microsoft YaHei",sans-serif;background:#f5f5f7;color:#1d1d1f;
margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;}
form{width:min(360px,88vw);background:#fff;border-radius:14px;padding:28px 24px;box-shadow:0 8px 30px rgba(0,0,0,.08);}
h1{font-size:18px;margin:0 0 8px;}
.hint{font-size:13px;color:#6e6e73;margin:0 0 18px;}
input[type=password]{width:100%;box-sizing:border-box;font-size:16px;padding:11px 12px;border:1px solid #d2d2d7;border-radius:9px;outline:none;}
input[type=password]:focus{border-color:#0071e3;}
button{width:100%;margin-top:14px;font-size:15px;padding:11px 12px;border:0;border-radius:9px;background:#0071e3;color:#fff;cursor:pointer;}
button:hover{background:#0077ed;}
</style></head>
<body><form method="post" action="">
<h1>此短链受密码保护</h1>
<p class="hint">` + html.EscapeString(hint) + `</p>
<input type="password" name="password" autocomplete="off" autofocus required placeholder="请输入访问密码">
<button type="submit">继续访问</button>
</form></body></html>`
}

func (ctrl *RedirectController) recordCardView(platform string, id uint, ctx *gin.Context) {
	bg := ctx.Request.Context()
	ip := ctx.ClientIP()
	ua := ctx.GetHeader("User-Agent")
	ref := ctx.GetHeader("Referer")
	switch platform {
	case "douyin":
		if err := ctrl.douyinCardStatsService.RecordActivity(bg, id, 0, "view", "", ip, ua); err != nil {
			logger.Errorf("[recordCardView] 抖音卡片浏览上报失败(id=%d): %v", id, err)
		}
	case "kuaishou":
		if err := ctrl.kuaishouCardStatsService.RecordActivity(bg, id, "view", ip, ua, ""); err != nil {
			logger.Errorf("[recordCardView] 快手卡片浏览上报失败(id=%d): %v", id, err)
		}
	case "xiaohongshu":
		if err := ctrl.xiaohongshuCardStatsService.RecordActivity(bg, id, 0, "view", "", ip, ua); err != nil {
			logger.Errorf("[recordCardView] 小红书卡片浏览上报失败(id=%d): %v", id, err)
		}
	case "xianyu":
		if err := ctrl.xianyuCardStatsService.RecordView(bg, id, ip, ua, ref); err != nil {
			logger.Errorf("[recordCardView] 闲鱼卡片浏览上报失败(id=%d): %v", id, err)
		}
	}
}

func (ctrl *RedirectController) renderTiktokCard(ctx *gin.Context, id uint) {
	card, err := ctrl.tiktokCardService.GetCardModelByID(ctx.Request.Context(), id)
	if err != nil || card == nil {
		ctx.Header("Content-Type", "text/html; charset=utf-8")
		ctx.String(http.StatusNotFound, fallbackCardHTML())
		return
	}

	if err := ctrl.tiktokCardService.RecordView(ctx.Request.Context(), id, ctx.ClientIP(), ctx.GetHeader("User-Agent")); err != nil {
		logger.Errorf("[renderTiktokCard] TikTok 卡片浏览上报失败(id=%d): %v", id, err)
	}

	target := card.RedirectURL
	if target == "" {
		target = "https://www.tiktok.com"
	}
	if u, err := url.Parse(target); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		ctx.String(http.StatusBadRequest, "非法的跳转地址")
		return
	}
	ctx.Redirect(http.StatusFound, target)
}

type cardChatPageGenerator func(ctx context.Context, id uint, baseURL string) (string, error)

func renderCardChatPage(ctx *gin.Context, gen cardChatPageGenerator, id uint, baseURL string, onSuccess ...func()) {
	html, err := gen(ctx.Request.Context(), id, baseURL)
	if err != nil {
		ctx.Header("Content-Type", "text/html; charset=utf-8")
		ctx.String(http.StatusNotFound, fallbackCardHTML())
		return
	}
	if len(onSuccess) > 0 && onSuccess[0] != nil {
		onSuccess[0]()
	}
	ctx.Header("Content-Type", "text/html; charset=utf-8")
	ctx.String(http.StatusOK, html)
}

// extractCardID 从短链目标地址的 path 段里解析卡片 ID。
//
// 只能在 path 段里找。早先直接在整条 originalURL 上 strings.Replace(pathPrefix, "", 1)，
// 会把前缀从 URL 中间挖掉：「https://h/douyin/card/60」→「https://h60」，
// 紧接着 IndexAny(idStr, "?#/") 又从 https: 的第一个 '/' 截断成 "https:"，Sscanf 必失败。
// 而短链 original_url 按铁律#24 必须是 https://，所以早先的实现对所有真实短链恒返回
// (0, false) ⇒ redirect.go 里卡片分支永不命中 ⇒ renderCardChatPage 不执行 ⇒
// 它的 onSuccess 回调里的 RecordActivity 永不触发 ⇒ 卡片浏览量永久不落库
// （4 张 *_card_activities 表实测全 0 行，/api/douyin/stats/overall 的 recentActivity 恒 null）。
func extractCardID(originalURL, pathPrefix string) (uint, bool) {
	u, err := url.Parse(originalURL)
	if err != nil {
		return 0, false
	}
	// query/fragment 已由 url.Parse 拆走，这里只可能是相对路径（如 /douyin/card/60）
	path := u.Path
	if !strings.Contains(path, pathPrefix) {
		return 0, false
	}
	idStr := strings.Replace(path, pathPrefix, "", 1)
	if idx := strings.Index(idStr, "/"); idx >= 0 {
		idStr = idStr[:idx]
	}
	var id uint
	if _, err := fmt.Sscanf(idStr, "%d", &id); err != nil || id == 0 {
		return 0, false
	}
	return id, true
}

func buildBaseURL(ctx *gin.Context) string {
	scheme := ctx.GetHeader("X-Forwarded-Proto")
	if scheme == "" {
		if ctx.Request.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	host := ctx.GetHeader("Host")
	if host == "" {
		host = ctx.Request.Host
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

func fallbackCardHTML() string {
	return `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1.0">
<title>卡片不存在</title>
<style>body{font-family:-apple-system,sans-serif;background:#f5f5f7;color:#6e6e73;text-align:center;padding:60px 20px;}
h1{font-size:18px;margin-bottom:8px;color:#1d1d1f;}p{font-size:14px;}</style></head>
<body><h1>卡片不存在或已下线</h1><p>请联系客服获取最新链接</p></body></html>`
}
