package controller

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"hivemtk-user/internal/browser_automation/service"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// platformConfigKV 只声明 Host token 需要的 KV 能力。
// 装配点传 repository 实现；controller 不 import repository。
type platformConfigKV interface {
	Available() bool
	Get(ctx context.Context, key string) (string, error)
	Upsert(ctx context.Context, key, value string) (string, error)
	EnsureTable(ctx context.Context) error
}

// HostController NM Host 状态（admin 全量 / 登录用户读自己）+ Host WS 入口
type HostController struct {
	registry *service.HostRegistry
	kvRepo   platformConfigKV
}

func NewHostController(registry *service.HostRegistry, kvRepo platformConfigKV) *HostController {
	return &HostController{registry: registry, kvRepo: kvRepo}
}

// hostHandshakeReadDeadline register 帧握手读时限（A6）：Host 连上后 10s 内必须报
// register 帧，否则判僵尸连接关闭——与 service/timeouts.go 同族，跨包不引私有常量。
const hostHandshakeReadDeadline = 10 * time.Second

// platformOperatorCtxKey 路由层在 PlatformOperatorMiddleware 通过后写入的标记。
// 控制器自己不能只靠 role=="admin" 区分「平台运营方」与「租户管理员」——SaaS 模式下
// 两者都是 admin（见 middleware/platform_operator.go 的设计注释）。Host token 是实例级
// 凭证，必须知道调用者到底属于哪一档，才能拒绝「租户 admin 轮换平台 Host」。
const platformOperatorCtxKey = "platform_operator"

// GetStatus GET /browser-automation/host/status
// admin 看全量、其他登录用户只看自己，但响应形状一致（count/hosts 恒在，见 StatusFor）。
func (c *HostController) GetStatus(ctx *gin.Context) {
	isAdmin := false
	if role, _ := ctx.Get("role"); role == "admin" {
		isAdmin = true
	}
	response.Success(ctx, c.registry.StatusFor(ctx.GetUint("user_id"), isAdmin), "ok")
}

// ResetToken POST /browser-automation/host/token/reset
// 生成新 token 并写入 KV（旧值滚入 _prev，双 token 轮换，参照 bridge token 机制）。
//
// F-S058-01 授权收口：这条路由是**平台运营方档**（router 层挂 PlatformOperatorMiddleware），
// 且控制器在这里再做一次归属判定——路由档位是权限边界的第一道，不是唯一一道：
//   - 新 token 一律绑定当前登录账号。旧实现沿用旧 token 的 userID（缺省 1），
//     于是调用方会收到一条属于别人的通道凭证；拿到它就等于成为那个用户的 Host。
//   - 存量 token 归属他人且调用方不是平台运营方 → 403。租户 admin 不能靠一次重置
//     把平台唯一 Host 的归属换到自己的租户，也不能读到那条 token。
//   - 响应标 Cache-Control: no-store，token 只在这一次响应里展示，不写日志、不复述。
func (c *HostController) ResetToken(ctx *gin.Context) {
	caller := ctx.GetUint("user_id")
	if caller == 0 {
		response.Error(ctx, http.StatusUnauthorized, "缺少登录身份，无法重置 Host token")
		return
	}
	owner, err := service.HostTokenOwner(ctx.Request.Context(), c.kvRepo)
	if err != nil {
		logger.Errorf("[BrowserHost] 读取 Host token 归属失败（拒绝轮换，避免按默认身份生成）: %v", err)
		response.Error(ctx, http.StatusInternalServerError, "重置 token 失败：无法判定现有 token 归属，请查看服务端日志")
		return
	}
	operator := ctx.GetBool(platformOperatorCtxKey)
	if owner != 0 && owner != caller && !operator {
		logger.Warnf("[BrowserHost] 拒绝非平台运营方轮换他人 Host token caller=%d owner=%d", caller, owner)
		response.Error(ctx, http.StatusForbidden, "Host token 归属于其他账号，只有平台运营方可以重置")
		return
	}
	if owner == 0 && !operator {
		// 无存量 token 的首次生成同样只给平台运营方/管理员：这是「谁来当 Host」的初始化，
		// 不是普通登录用户可以代劳的动作。
		if role, _ := ctx.Get("role"); role != "admin" {
			response.Error(ctx, http.StatusForbidden, "权限不足，需要平台运营方权限")
			return
		}
	}
	token, err := service.RotateHostTokenFor(ctx.Request.Context(), c.kvRepo, caller)
	if err != nil {
		logger.Errorf("[BrowserHost] 重置 Host token 失败 user=%d: %v", caller, err)
		response.Error(ctx, http.StatusInternalServerError, "重置 token 失败，请查看服务端日志")
		return
	}
	// 文案只说实现真做的事：ValidateHostToken 对 _prev 没有时限（全仓 bridge/webhook 的
	// 灰度位同此形状），旧 token 活到下一次重置为止。原先写「24h 内仍可用」——那是一个
	// 没人实现的承诺，运维按它以为泄露的 token 一天后自动失效，实际不会。
	// 要真撤销：重置之后再重置一次（把旧值挤出 _prev）。改这句话前先改 host_token.go 的语义，
	// 二者由 controller/host_loopback_b19f_test.go 钉成一条锁的两半。
	// F-S058-01：归属随调用方走，文案必须写明「绑给谁」与「只展示一次」。
	ctx.Header("Cache-Control", "no-store")
	response.Success(ctx, gin.H{"token": token, "user_id": caller},
		"已重置并绑定到当前登录账号；新 token 只在此响应中展示一次，旧 token 仍可用，直到下一次重置")
}

const hostTokenUpgraderBufferSize = 4096

var hostUpgrader = websocket.Upgrader{
	ReadBufferSize:  hostTokenUpgraderBufferSize,
	WriteBufferSize: hostTokenUpgraderBufferSize,
	// Host 是本机进程，无浏览器 Origin；非空 Origin 一律拒绝
	CheckOrigin: func(r *http.Request) bool {
		return r.Header.Get("Origin") == ""
	},
}

// HostWSHandler Host WebSocket 入口（双层防护：token + 本地回环 IP）
type HostWSHandler struct {
	registry *service.HostRegistry
	kvRepo   platformConfigKV
}

func NewHostWSHandler(registry *service.HostRegistry, kvRepo platformConfigKV) *HostWSHandler {
	return &HostWSHandler{registry: registry, kvRepo: kvRepo}
}

// Handle GET /api/browser/host-ws?token=xxx（或 Authorization: Bearer xxx）
// 握手协议：连接后第一条帧必须为 {"type":"register","version":"1.0.0","pid":N}，
// 且 token 必须能解析出归属 user_id（token 形如 "bh_<userID>_<rand>"，admin 生成时绑定）。
func (h *HostWSHandler) Handle(ctx *gin.Context) {
	// 1. IP 门：只认连接的真实对端。这道门守的是「谁能碰到 Host 通道」，
	// 而 X-Real-IP / X-Forwarded-For 是调用方自报的——一行 `X-Real-IP: 127.0.0.1` 就能把
	// 任意远程地址伪成本机（gin 的 ClientIP 恰会顺着头改写，RemoteIP 只看 RemoteAddr）。
	// 本条路径注册在 engine 上、不过 JWT，回环门塌了就只剩 token 单层。
	// 反过来也不许按头判：本机 Host 经 nginx/frp 进来时对端本来就是 127.0.0.1，
	// 头里带的是它的公网地址，采信头就是把真人拦在门外。
	// 取不到对端地址（RemoteAddr 畸形 → RemoteIP 返回空串）一律拒绝：fail-closed。
	if ip := net.ParseIP(ctx.RemoteIP()); ip == nil || !ip.IsLoopback() {
		logger.Warnf("[BrowserHostWS] 拒绝非本地连接 remote=%q", ctx.RemoteIP())
		response.Error(ctx, http.StatusForbidden, "Host 通道仅限本机连接")
		return
	}

	// 2. token 校验（fail-closed：未配置即拒绝）
	token := extractHostToken(ctx)
	userID, ok := service.ValidateHostToken(ctx.Request.Context(), h.kvRepo, token)
	if !ok {
		response.Error(ctx, http.StatusUnauthorized, "Host token 无效")
		return
	}

	conn, err := hostUpgrader.Upgrade(ctx.Writer, ctx.Request, nil)
	if err != nil {
		logger.Warnf("[BrowserHostWS] 协议升级失败: %v", err)
		return
	}

	// 3. 读 register 帧（握手时限：与 service/timeouts.go 同族，A6 收口；
	// 跨包不共享常量——引用另一包的私有预算表收益不抵耦合）
	_ = conn.SetReadDeadline(time.Now().Add(hostHandshakeReadDeadline))
	var reg struct {
		Type    string `json:"type"`
		Version string `json:"version"`
		PID     int    `json:"pid"`
	}
	if err := conn.ReadJSON(&reg); err != nil || reg.Type != "register" {
		logger.Warnf("[BrowserHostWS] register 帧无效 user=%d: %v", userID, err)
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	h.registry.Register(userID, reg.Version, reg.PID, conn)
	// Register 内部启动 readLoop；连接断开时 close() → onDisconnect 钩子清理 running sessions
}

func extractHostToken(ctx *gin.Context) string {
	auth := ctx.GetHeader("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return strings.TrimSpace(ctx.Query("token"))
}
