package controller

import (
	"context"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// platformAccountLinkerFn 惰性构造关联器。
//
// 不能包级 `var x = service.NewPlatformAccountLinker()`：那会在包初始化时抓一次全局
// DB 句柄，而测试是先 import、后 db.SetTestDB —— 初始化早于换库，抓到的就是空句柄，
// 表现成「channels: 未装配数据库句柄」。每次调用现取，句柄才是当前的。
var platformAccountLinkerOverride *service.PlatformAccountLinker

func platformAccountLinker() *service.PlatformAccountLinker {
	if platformAccountLinkerOverride != nil {
		return platformAccountLinkerOverride
	}
	return service.NewPlatformAccountLinker()
}

// setPlatformAccountLinkerForTest 替换关联器（仅测试用）。
func setPlatformAccountLinkerForTest(linker *service.PlatformAccountLinker) {
	if linker != nil {
		platformAccountLinkerOverride = linker
	}
}

// channelIdentityFor 读某平台账号对应的渠道账号 ID 与识别码（列表/详情回填用）。
//
// 读不到不算错误：存量账号可能尚未回填映射，页面显示空识别码即可；但错误一律
// 只记调试日志，不让「某一行缺映射」把整个列表打成 500。
func channelIdentityFor(ctx context.Context, platform string, tenantID, platformAccountID uint) (uint, string) {
	if tenantID == 0 || platformAccountID == 0 {
		return 0, ""
	}
	return platformAccountLinker().IdentityFor(ctx, tenantID, platform, platformAccountID)
}

// tenantForLink 取关联用的租户 ID，不写响应。
//
// 与 channelTenantID 的区别：那个函数在缺租户时会写 403 并返回 false，适合「这条请求
// 根本不该继续」的场景。关联是建账号的后续步骤，此时账号已经落库，再写一次 403 会把
// 成功响应覆盖成错误码；而单租户部署（TENANT_MODE=off）下请求本来就可能没有显式
// 租户上下文。这里只解析，不表态。
func tenantForLink(ctx *gin.Context) uint {
	if tid, ok := tenant.FromContext(ctx.Request.Context()); ok && tid != 0 {
		return tid
	}
	if !tenant.IsMultiTenant() {
		return tenant.DefaultTenantID
	}
	return 0
}

// linkPlatformAccountOnCreate 在平台账号建好后，同步建出渠道账号与识别码。
//
// 返回的 identifyCode 供前端直接展示「回调地址 + 识别码」；失败时返回空串与错误，
// 调用方必须让建账号整体失败 —— 留下「有凭据、无识别码」的账号，回调必然 401，
// 而报错只出现在服务端日志里，运营在前端看不出任何异常。
func linkPlatformAccountOnCreate(ctx context.Context, tenantID uint, platform, accountName string, platformAccountID uint) (uint, string, error) {
	if platformAccountLinker() == nil {
		return 0, "", service.ErrPlatformAccountLink
	}
	result, err := platformAccountLinker().LinkOnCreate(ctx, tenantID, platform, accountName, platformAccountID)
	if err != nil {
		return 0, "", err
	}
	return result.ChannelAccountID, result.IdentifyCode, nil
}

// unlinkPlatformAccountOnDelete 平台账号删除时停用渠道账号并清理映射。
//
// 失败只记日志不阻断删除：平台账号已经删了，拦住删除会让运营卡在一个永远删不掉的
// 账号上。残留的映射/启用行是「脏但可修」—— 下次建号会覆盖映射，渠道账号页也能手工停用。
func unlinkPlatformAccountOnDelete(ctx context.Context, tenantID uint, platform string, platformAccountID uint) {
	if platformAccountLinker() == nil {
		return
	}
	if err := platformAccountLinker().UnlinkOnDelete(ctx, tenantID, platform, platformAccountID); err != nil {
		logger.Warnf("[channel] 清理 %s 平台账号 %d 的渠道账号关联失败（不阻断删除）: %v",
			platform, platformAccountID, err)
	}
}
